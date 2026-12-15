"""A cache of the parquet files on the local disk of the pod, for what someone waits for.

DuckDB reads the sources in place on the object storage, by ranges (storage_direct). That is the
right thing for a file read once, but every preview opens a new connection, so nothing DuckDB
remembers survives it: a question asked twice reads the same columns from the storage twice.
Measured on a 42 M rows table in kind, ~95% of a question's time was that read (~40 MB/s).

With `ENGINE__PARQUET_CACHE_DIR` and `ENGINE__PARQUET_CACHE_MAX_BYTES` set, the previews, counts
and profiles (the readers that wait) take the whole file once, keep it here, and read it from the
disk. The runs of the flows do not: they read their source once and a copy of it would only push
out what the next question needs.

- The key is bucket + key + ETag (size and date when the storage sends no ETag), checked with a
  HEAD at every read: a file rewritten has another name here and the old copy is never served.
- A file is downloaded to a temporary name and renamed, under a lock of its own (flock), so two
  threads or two worker processes of the pod ask the storage once and never read half a file.
- When the cache is over its cap, the files used least recently go first. A file larger than the
  cap does not enter: it is read in place, as with the cache off.
- Anything that goes wrong here (no disk, a HEAD that fails) is a miss: the caller reads in place.

The last use of a file is its modification time, touched at every hit. The cap is a real one: room
is made (and reserved, with a file of the size to come) before a download starts, counting every file
there, those in the grace period and the downloads in flight of other processes, and when there is
no room the file is read in place. The disk is a volume with a limit past which the pod is evicted.

A reader is given a hard link of the file (`.ref-…`), not the file: DuckDB opens the files by their
path when the query runs, not when it is planned, and an eviction between the two would fail it.
A file that has a link is not evicted; the link goes with the request's temporary files.
"""
from __future__ import annotations

import contextlib
import fcntl
import hashlib
import logging
import os
import threading
import time
import uuid

from app.core.config import get_settings
from app.engine.query_tag import was_interrupted

logger = logging.getLogger(__name__)

SUFFIX = ".parquet"
# a file used more recently than this is left alone by the eviction (see the module's docstring)
GRACE_SECONDS = 60.0
# a download that left its temporary file behind (a killed process) is cleaned after this
STALE_PART_SECONDS = 6 * 3600.0
# the parts of a request may take at most this share of the cap: the cache holds other files too, and
# a request needing most of it would evict everything and still not fit beside a second one
REQUEST_SHARE = 0.5


def _digest(text: str) -> str:
    return hashlib.sha256(text.encode("utf-8")).hexdigest()


class ParquetCache:
    def __init__(self, directory: str, max_bytes: int):
        self.directory = directory
        self.max_bytes = max_bytes
        self.hits = 0
        self.misses = 0
        self.bytes_downloaded = 0
        self.bytes_served = 0
        self._counters = threading.Lock()

    # ── names ────────────────────────────────────────────────────────────────
    def _stem_of(self, bucket: str, key: str) -> str:
        return _digest(f"{bucket}\0{key}")[:32]

    def _path(self, bucket: str, key: str, version: str) -> str:
        # the object's own part first: a new version replaces the old ones of the same object
        return os.path.join(self.directory, f"{self._stem_of(bucket, key)}-{_digest(version)[:32]}{SUFFIX}")

    @staticmethod
    def _version_of(head: dict) -> str:
        etag = str(head.get("etag") or "").strip('"')
        size = head.get("content_length")
        if etag:
            return f"etag:{etag}:{size}"
        return f"stat:{size}:{head.get('last_modified')}"

    # ── the one entry point ──────────────────────────────────────────────────
    def head(self, storage, bucket: str, key: str) -> dict | None:
        """The object's metadata, or None when it cannot be asked (a missing object is the reader's
        to say, in its own words)."""
        try:
            return storage.head_object(bucket, key)  # ms: what makes a rewritten file never served old
        except Exception as e:  # noqa: BLE001
            if was_interrupted(e):
                raise
            logger.debug("parquet cache: %s/%s not asked (%s)", bucket, key, str(e)[:160])
            return None

    def fetch(self, storage, bucket: str, key: str, head: dict | None = None) -> str | None:
        """The local path of the object's current version, downloading it if this pod has not got it;
        None when it cannot be kept here (too large, no room, no disk, the storage does not answer):
        the caller then reads it as it would without a cache. The path is the cache's own file: see
        `link` for what a reader is given."""
        head = head or self.head(storage, bucket, key)
        if head is None:
            return None
        size = int(head.get("content_length") or 0)
        if size <= 0 or size > self.max_bytes:
            return None
        try:
            os.makedirs(self.directory, exist_ok=True)
            path = self._path(bucket, key, self._version_of(head))
            if self._hit(path):
                return path
            return self._download(storage, bucket, key, path, size, str(head.get("etag") or ""))
        except Exception as e:  # noqa: BLE001
            if was_interrupted(e):
                raise
            logger.warning("parquet cache: %s/%s read in place (%s)", bucket, key, str(e)[:200])
            return None

    def link(self, path: str) -> str | None:
        """A hard link of a cached file, for one reader. The file cannot be evicted while it has one,
        and a link survives the file's replacement."""
        ref = os.path.join(self.directory, f".ref-{uuid.uuid4().hex}{SUFFIX}")
        try:
            os.link(path, ref)
        except OSError:  # evicted a moment ago (or a filesystem without links): read in place
            return None
        return ref

    def _hit(self, path: str) -> bool:
        try:
            size = os.path.getsize(path)
            os.utime(path)  # its last use
        except OSError:
            return False
        self._count(hit=True, size=size)
        logger.debug("parquet cache: hit %s (%d bytes)", os.path.basename(path), size)
        return True

    def _count(self, hit: bool, size: int) -> None:
        with self._counters:
            if hit:
                self.hits += 1
                self.bytes_served += size
            else:
                self.misses += 1
                self.bytes_downloaded += size

    def _download(self, storage, bucket: str, key: str, path: str, size: int, etag: str) -> str | None:
        with self._locked(path + ".lock"):
            if self._hit(path):  # another thread or process brought it while this one waited
                return path
            part = f"{path}.part-{os.getpid()}-{uuid.uuid4().hex[:8]}"
            if not self._reserve(part, size):
                logger.debug("parquet cache: no room for %s/%s (%d bytes), read in place", bucket, key, size)
                return None
            try:
                try:
                    storage.download_file(bucket, key, part, etag=etag) if etag else storage.download_file(bucket, key, part)
                except Exception as e:  # noqa: BLE001
                    if was_interrupted(e):
                        raise
                    # the object was rewritten after the HEAD (precondition failed), or the storage failed
                    logger.info("parquet cache: %s/%s not kept (%s)", bucket, key, str(e)[:160])
                    return None
                if os.path.getsize(part) != size:  # rewritten between the HEAD and the download
                    logger.info("parquet cache: %s/%s changed while downloading, read in place", bucket, key)
                    return None
                os.replace(part, path)  # atomic: a reader sees all of the file or none
            finally:
                with contextlib.suppress(OSError):
                    os.remove(part)
            # the older versions of this same object are of no use any more (unless a reader holds one)
            stem = os.path.basename(path).split("-", 1)[0] + "-"
            for name in self._entries():
                if name.startswith(stem) and os.path.join(self.directory, name) != path:
                    self._remove(os.path.join(self.directory, name), only_unused=True)
        self._count(hit=False, size=size)
        logger.debug("parquet cache: miss %s/%s (%d bytes)", bucket, key, size)
        return path

    @contextlib.contextmanager
    def _locked(self, lock_path: str):
        """An exclusive lock on a file of its own, held by this open file description: it holds
        between threads and between processes alike."""
        fd = os.open(lock_path, os.O_CREAT | os.O_RDWR, 0o600)
        try:
            fcntl.flock(fd, fcntl.LOCK_EX)
            yield
        finally:
            os.close(fd)  # releases the lock

    # ── room ─────────────────────────────────────────────────────────────────
    def _entries(self) -> list[str]:
        try:
            return [n for n in os.listdir(self.directory) if n.endswith(SUFFIX) and ".ref-" not in n]
        except OSError:
            return []

    def _remove(self, path: str, only_unused: bool = False) -> bool:
        try:
            if only_unused and os.stat(path).st_nlink > 1:
                return False  # a reader holds it
            os.remove(path)
        except OSError:
            return False
        with contextlib.suppress(OSError):
            os.remove(path + ".lock")
        return True

    def _reserve(self, part: str, size: int) -> bool:
        """Makes room for `size` more bytes and takes it: a file of that size is created, which the
        other processes count. True when it fits under the cap without anything being passed."""
        try:
            with self._locked(os.path.join(self.directory, ".evict.lock")):
                now = time.time()
                total, files = 0, []
                for name in os.listdir(self.directory):
                    full = os.path.join(self.directory, name)
                    try:
                        st = os.stat(full)
                    except OSError:
                        continue
                    if ".ref-" in name:  # a reader's link: the same bytes as its file, counted there
                        if now - st.st_mtime > STALE_PART_SECONDS and st.st_nlink > 1:
                            # a link whose process was killed: it would keep an evicted file's bytes forever
                            self._remove(full)
                        continue
                    if ".part-" in name:  # a download in flight (or its reservation), or a killed one's
                        if now - st.st_mtime > STALE_PART_SECONDS:
                            self._remove(full)
                        else:
                            total += st.st_size
                        continue
                    if name.endswith(SUFFIX):
                        total += st.st_size
                        files.append((st.st_mtime, st.st_size, full, st.st_nlink))
                for mtime, fsize, full, nlink in sorted(files):
                    if total + size <= self.max_bytes:
                        break
                    if nlink > 1 or now - mtime < GRACE_SECONDS:
                        continue  # a reader holds it, or was just handed it
                    if self._remove(full, only_unused=True):
                        total -= fsize
                        logger.debug("parquet cache: evicted %s (%d bytes)", os.path.basename(full), fsize)
                if total + size > self.max_bytes:
                    return False
                with open(part, "wb") as f:
                    f.truncate(size)  # counted at its full size from now on
                return True
        except OSError as e:
            logger.warning("parquet cache: no room made (%s)", str(e)[:200])
            return False

    def stats(self) -> dict[str, int]:
        return {"hits": self.hits, "misses": self.misses,
                "bytes_downloaded": self.bytes_downloaded, "bytes_served": self.bytes_served}


# ── the process's cache, from the settings ───────────────────────────────────
_instance: ParquetCache | None = None
_instance_for: tuple[str, int] | None = None
_guard = threading.Lock()


def get_cache() -> ParquetCache | None:
    """The cache the settings ask for, or None when it is off (no directory, or a cap of 0)."""
    global _instance, _instance_for
    engine = get_settings().engine
    wanted = (engine.parquet_cache_dir.strip(), int(engine.parquet_cache_max_bytes))
    if not wanted[0] or wanted[1] <= 0:
        return None
    with _guard:
        if _instance is None or _instance_for != wanted:
            _instance, _instance_for = ParquetCache(*wanted), wanted
        return _instance


def local_paths(storage, bucket: str, keys: list[str], tmp: list[str]) -> list[str] | None:
    """Links to the local copies of ALL of `keys` (the parts of a datasource), appended to `tmp` to be
    removed with the request's temporary files; None when the cache is off or the source cannot be kept
    (too large, no room): it is then read as without a cache, whole.

    Every part is asked about first: a source that is more than a share of the cache is not started, or
    its last part would push out the first, which the query has not opened yet."""
    cache = get_cache()
    if cache is None or not hasattr(storage, "head_object"):
        return None
    heads = []
    for key in keys:
        head = cache.head(storage, bucket, key)
        if head is None:
            return None
        heads.append(head)
    if sum(int(h.get("content_length") or 0) for h in heads) > cache.max_bytes * REQUEST_SHARE:
        return None
    made: list[str] = []
    try:
        for key, head in zip(keys, heads):
            path = cache.fetch(storage, bucket, key, head)
            ref = cache.link(path) if path else None
            if ref is None:
                raise _NotKept
            made.append(ref)
    except _NotKept:
        for ref in made:
            with contextlib.suppress(OSError):
                os.remove(ref)
        return None
    except BaseException:
        for ref in made:
            with contextlib.suppress(OSError):
                os.remove(ref)
        raise
    tmp.extend(made)
    return made


class _NotKept(Exception):
    pass


def warm(storage, bucket: str, keys: list[str]) -> dict[str, int]:
    """Brings `keys` into the cache before anyone asks (the table a semantic model's run has just written and its
    aggregates), so the first question after the run reads the disk instead of paying the download.
    Does nothing when the cache is off. Never raises: a file that cannot be kept is skipped (it is read in place, as
    without a cache). Returns how many were kept, already there, and skipped."""
    cache = get_cache()
    counts = {"kept": 0, "present": 0, "skipped": 0}
    if cache is None or not hasattr(storage, "head_object"):
        counts["skipped"] = len(keys)
        return counts
    for key in dict.fromkeys(keys):
        try:
            head = cache.head(storage, bucket, key)
            if head is None:
                counts["skipped"] += 1
                continue
            present = os.path.exists(cache._path(bucket, key, cache._version_of(head)))
            if cache.fetch(storage, bucket, key, head=head) is None:
                counts["skipped"] += 1
            else:
                counts["present" if present else "kept"] += 1
        except Exception as e:  # noqa: BLE001 - a warm-up is an optimisation: it never fails what called it
            if was_interrupted(e):
                raise
            logger.warning("parquet cache: %s/%s not warmed (%s)", bucket, key, str(e)[:160])
            counts["skipped"] += 1
    return counts
