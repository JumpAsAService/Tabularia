"""A datasource kept in parts: several Parquet files and the manifest that lists them.

An incremental datasource is not one file. Its key is the key of a MANIFEST, a small JSON
object written once and never changed, which names the Parquet files that together are
the table (docs/specs/incremental-parts-format.md). This module is the ONLY place that
reads a manifest: every reader of a source asks here for the files, and a reader that can
take exactly one file asks `one_file`, which refuses a manifest with a sentence instead of
letting it be opened as Parquet.

A manifest is recognised by its key alone (under `datasets/`, ending in `.parts.json`): no
request to the storage, no look at the content. Only the engine writes one, at a key the
gateway made, so what is found at such a key is trusted to be the engine's; its content is
checked all the same, rule by rule, because a broken list must be said, not read.

The parts of one manifest have the same columns, names and types: the writer guarantees
it, the readers do not reconcile.
"""
from __future__ import annotations

import functools
import json
import os
import re
import threading
import time
from collections import OrderedDict
from concurrent.futures import ThreadPoolExecutor
from dataclasses import dataclass
from typing import Any

from app.engine.exceptions import EngineError, SourceNotFoundError

MANIFEST_SUFFIX = ".parts.json"
FORMAT = "tabularia.parts"
VERSION = 1
# a manifest of the most parts a reader takes is a few hundred KB
MAX_BYTES = 1024 * 1024
# what a READER takes. The writers stop at the installation's ceiling (`max_parts()`), far
# lower: lowering that setting must never make a datasource that exists unreadable
READ_MAX_PARTS = 1024
# where a part may be: the datasets' folder, and `out/`, where a script's result that
# became a datasource still is when the first part is added to it
_PART_PREFIXES = ("datasets/", "out/")
# no character an engine would read as a pattern, a quote or a space: the keys go as they
# are into `read_parquet([...])` and into the braces of `s3()`
_PART_KEY = re.compile(r"[A-Za-z0-9._/-]+")
_NOT_FOUND_CODES = {"404", "NoSuchKey", "NotFound", "NoSuchBucket"}
_REMEMBERED = 256


class ManifestError(EngineError):
    """A manifest that breaks one of its rules: the sentence names the rule."""

    def __init__(self, key: str, rule: str):
        self.key = key
        self.rule = rule
        self._said = f"The list of parts of this datasource ({key}) cannot be read: {rule}."
        super().__init__(self._said)
        self.args = (key, rule)  # see PartsNotSupportedError

    def __str__(self) -> str:
        return self._said


class PartsNotSupportedError(EngineError):
    """A reader of exactly one file was given a datasource in parts."""

    def __init__(self, what: str):
        self.what = what
        self._said = f"This datasource is kept in parts: {what} cannot read it yet. Compact it first."
        super().__init__(self._said)
        # what a task's result backend rebuilds the exception from (`cls(*args)`): the
        # arguments, not the sentence, or the sentence would come back inside itself
        self.args = (what,)

    def __str__(self) -> str:
        return self._said


class PartMissingError(EngineError):
    """A file a manifest lists is not in the storage: the datasource is broken, not absent.
    `part` is None when the engine that met it does not say which."""

    def __init__(self, key: str, part: str | None = None):
        self.key = key
        self.part = part
        which = f"its part {part}" if part else "one of its parts"
        self._said = (f"This datasource ({key}) cannot be read: {which} is no longer in the storage. "
                      "Run a sync to build it again.")
        super().__init__(self._said)
        self.args = (key, part)  # see PartsNotSupportedError

    def __str__(self) -> str:
        return self._said


def missing(source, keys: list[str], part: str | None = None, detail: str = "") -> EngineError:
    """What to raise when a file of `source` is not there: the source that is not there for a
    datasource of one file (as always), a broken datasource for one in parts. The part is the
    one given, or the one an engine's own message (`detail`) names."""
    if not is_manifest(source.key):
        return SourceNotFoundError(source.bucket, source.key)
    if part is None:
        # the longest first: a key may be the beginning of another
        part = next((key for key in sorted(keys, key=len, reverse=True) if key in detail), None)
    return PartMissingError(source.key, part)


@dataclass(frozen=True)
class Part:
    key: str
    rows: int
    bytes: int


@dataclass(frozen=True)
class Manifest:
    key: str
    rows: int
    columns: tuple[dict[str, Any], ...]
    parts: tuple[Part, ...]
    # the writers' own (the highest value read so far): carried, never read here
    cursor: dict[str, Any] | None = None

    @property
    def keys(self) -> list[str]:
        return [part.key for part in self.parts]


class TooManyPartsError(EngineError):
    """A writer would leave a datasource in more parts than the installation allows."""

    def __init__(self, parts: int, ceiling: int):
        self.parts = parts
        self.ceiling = ceiling
        self._said = (f"This datasource would be kept in {parts} parts, more than the {ceiling} allowed "
                      "(Administration → Settings). Compact it first.")
        super().__init__(self._said)
        self.args = (parts, ceiling)  # see PartsNotSupportedError

    def __str__(self) -> str:
        return self._said


def is_manifest(key: str) -> bool:
    """Whether `key` is a manifest's: told by the key alone."""
    return key.startswith("datasets/") and key.endswith(MANIFEST_SUFFIX)


def max_parts() -> int:
    """The most parts a WRITER leaves in a datasource (Administration → Settings, live)."""
    from app.core.config import get_settings

    return int(get_settings().ingest.max_parts)


def _count(value: Any) -> bool:
    # a JSON true is an int in Python: it is not a count
    return isinstance(value, int) and not isinstance(value, bool) and value >= 0


def parse(key: str, raw: bytes) -> Manifest:
    """The manifest in `raw`, checked rule by rule."""
    if len(raw) > MAX_BYTES:
        raise ManifestError(key, f"it is larger than {MAX_BYTES // 1024} KB")
    try:
        doc = json.loads(raw.decode("utf-8"))
    except (UnicodeDecodeError, ValueError):
        raise ManifestError(key, "it is not a JSON document") from None
    if not isinstance(doc, dict) or doc.get("format") != FORMAT:
        raise ManifestError(key, f"it is not a list of parts (its format is not '{FORMAT}')")
    version = doc.get("version")
    if not _count(version) or version < 1:
        raise ManifestError(key, "it carries no version")
    if version > VERSION:
        raise ManifestError(key, f"it was written by a newer Tabularia (version {version}, this one reads {VERSION})")

    columns = doc.get("columns")
    if not isinstance(columns, list) or not columns or not all(isinstance(c, dict) and isinstance(c.get("name"), str) for c in columns):
        raise ManifestError(key, "it names no columns")

    listed = doc.get("parts")
    if not isinstance(listed, list) or not listed:
        raise ManifestError(key, "it lists no parts")
    if len(listed) > READ_MAX_PARTS:
        raise ManifestError(key, f"it lists {len(listed)} parts, more than the {READ_MAX_PARTS} that can be read: compact the datasource")
    parts: list[Part] = []
    seen: set[str] = set()
    for i, item in enumerate(listed, start=1):
        part_key = item.get("key") if isinstance(item, dict) else None
        if not isinstance(part_key, str) or not _PART_KEY.fullmatch(part_key):
            raise ManifestError(key, f"part {i} has no key, or a key with characters that are not allowed")
        if not part_key.startswith(_PART_PREFIXES) or not part_key.endswith(".parquet") or ".." in part_key.split("/"):
            raise ManifestError(key, f"part {i} ({part_key}) is not a Parquet file of the datasets")
        if part_key in seen:
            raise ManifestError(key, f"part {i} ({part_key}) is listed twice")
        if not _count(item.get("rows")) or not _count(item.get("bytes")):
            raise ManifestError(key, f"part {i} ({part_key}) does not say its rows and its size")
        seen.add(part_key)
        parts.append(Part(part_key, item["rows"], item["bytes"]))

    rows = doc.get("rows")
    if not _count(rows) or rows != sum(part.rows for part in parts):
        raise ManifestError(key, "its rows are not the sum of its parts' rows")
    cursor = doc.get("cursor")
    return Manifest(key=key, rows=rows, columns=tuple(columns), parts=tuple(parts),
                    cursor=cursor if isinstance(cursor, dict) else None)


# A manifest never changes (a new version is a new key), so a process remembers the last ones
# it read: a preview with a join asks for the same list several times.
_remembered: OrderedDict[tuple[str, str], Manifest] = OrderedDict()
# the manifests whose parts were all there (require_all), and until when that is taken as said
_found: dict[tuple[str, str], float] = {}
_FOUND_SECONDS = 60.0
_lock = threading.Lock()


def forget() -> None:
    """Empties what the process remembers (the tests')."""
    with _lock:
        _remembered.clear()
        _found.clear()


def forget_one(bucket: str, key: str) -> None:
    """Drops one manifest from what the process remembers: it is being deleted."""
    with _lock:
        _remembered.pop((bucket, key), None)
        _found.pop((bucket, key), None)


def not_found(error: Exception) -> bool:
    """Whether `error` is the storage saying «no such object» (and not any other fault)."""
    if isinstance(error, FileNotFoundError):  # the tests' storage
        return True
    return _code(error) in _NOT_FOUND_CODES


def _code(error: Exception) -> str:
    """The object store's own code of an error (botocore's ClientError), "" for any other."""
    response = getattr(error, "response", None)
    return str((response or {}).get("Error", {}).get("Code", "")) if isinstance(response, dict) else ""


def load(storage, bucket: str, key: str) -> Manifest:
    """The manifest at `bucket/key`, checked. One that is not there is the source that is
    not there, as for a datasource of one file."""
    with _lock:
        known = _remembered.get((bucket, key))
        if known is not None:
            _remembered.move_to_end((bucket, key))
            return known
    try:
        # the end of the object and its whole size in one request: an object that large is
        # refused without being read
        raw, size = storage.read_tail(bucket, key, MAX_BYTES + 1)
    except Exception as e:  # noqa: BLE001 — told apart just below
        if not_found(e):
            raise SourceNotFoundError(bucket, key) from e
        if _code(e) in ("InvalidRange", "416"):  # an object of no bytes has no end to read
            raise ManifestError(key, "it is not a JSON document") from e
        raise
    if size > MAX_BYTES:
        raise ManifestError(key, f"it is larger than {MAX_BYTES // 1024} KB")
    manifest = parse(key, raw)
    with _lock:
        _remembered[(bucket, key)] = manifest
        while len(_remembered) > _REMEMBERED:
            _remembered.popitem(last=False)
    return manifest


def document(key: str, listed: list[Part], columns: list[dict[str, Any]],
             cursor: dict[str, Any] | None = None) -> tuple[bytes, Manifest]:
    """The manifest of `listed` as the bytes to store at `key`, and as a reader sees it.

    The one place that knows a manifest's shape, beside `parse`: what is written is first read
    by the reader's own rules, so a writer can never leave a list a reader refuses. A list
    longer than the installation's ceiling is refused here, for every writer. Nothing is
    stored: a writer asks this before it uploads a part, so that a list it could not write
    leaves no part behind."""
    if not is_manifest(key):
        raise ValueError(f"not a manifest's key: {key}")
    ceiling = max_parts()
    if len(listed) > ceiling:
        raise TooManyPartsError(len(listed), ceiling)
    doc: dict[str, Any] = {
        "format": FORMAT,
        "version": VERSION,
        "rows": sum(part.rows for part in listed),
        "columns": [dict(column) for column in columns],
        "parts": [{"key": part.key, "rows": part.rows, "bytes": part.bytes} for part in listed],
    }
    if cursor is not None:
        doc["cursor"] = cursor
    raw = json.dumps(doc, ensure_ascii=False, separators=(",", ":")).encode("utf-8")
    return raw, parse(key, raw)


def write(storage, bucket: str, key: str, listed: list[Part], columns: list[dict[str, Any]],
          cursor: dict[str, Any] | None = None) -> Manifest:
    """Writes the manifest of `listed` at `bucket/key` and gives it back as a reader sees it
    (`document`: checked by the reader's rules and against the ceiling before it is stored)."""
    import os
    import tempfile

    raw, manifest = document(key, listed, columns, cursor)
    fd, path = tempfile.mkstemp(suffix=MANIFEST_SUFFIX, prefix="parts_")
    try:
        with os.fdopen(fd, "wb") as out:
            out.write(raw)
        storage.upload_file(path, bucket, key)
    finally:
        try:
            os.remove(path)
        except OSError:
            pass
    return manifest


def explain_missing(error: Exception, storage=None) -> PartMissingError | None:
    """`error` as a broken datasource, when it is an object store's «no such object» about a
    part of a manifest this process has read; None for anything else.

    The engines open the files of a list as a query reaches them, not all at once: a part that
    is gone is met while the query runs (and not at all by a query that stops before it), far
    from the place that opened the source. The part's key is in every engine's message.

    An engine's message may name a part and say «404» for a reason that is not this one (a
    plan printed with its sources beside a filter on the value 404): with a `storage` that can
    be asked, the part is asked for, and only one that is really gone is a broken datasource."""
    text = str(error)
    if "404" not in text and "not found" not in text.lower() and "NoSuchKey" not in text:
        return None
    with _lock:
        known = list(_remembered.items())
    # the list read last first: a part stays in the lists that follow the one that added it,
    # and the datasource points at the newest
    for (bucket, _), manifest in reversed(known):
        # the longest first: a key may be the beginning of another
        for key in sorted(manifest.keys, key=len, reverse=True):
            if key in text:
                if _still_there(storage, bucket, key):
                    return None
                return PartMissingError(manifest.key, key)
    return None


def _still_there(storage, bucket: str, key: str) -> bool:
    """Whether the storage, asked, says the part is there. Without a storage that can be asked,
    or when asking fails, the engine's word stands."""
    asks = getattr(storage, "object_exists", None)
    if asks is None:
        return False
    try:
        return bool(asks(bucket, key))
    except Exception:  # noqa: BLE001 — the question could not be put: the engine's word stands
        return False


def require_all(storage, source, keys: list[str]) -> None:
    """Asks the storage whether every part is there and says the first that is not: one listing of their
    folder, then a HEAD for each part it does not show (past its first thousand, or a storage that may
    be read and not listed). For the first rows of a datasource: they come from the first parts, its count from the
    manifest, and nobody would say that a part is gone until a run. What was found is remembered for a
    minute: parts never change."""
    asks = getattr(storage, "object_exists", None)
    if asks is None or not is_manifest(source.key):
        return
    now = time.monotonic()
    known = (source.bucket, source.key)
    with _lock:
        if _found.get(known, 0.0) > now:
            return
    listed = _listed(storage, source.bucket, keys)
    unseen = [key for key in keys if key not in listed]
    if unseen:
        with ThreadPoolExecutor(max_workers=min(8, len(unseen)), thread_name_prefix="parts") as pool:
            there = list(pool.map(lambda key: _may_be_there(asks, source.bucket, key), unseen))
        for key, found in zip(unseen, there):
            if not found:
                raise PartMissingError(source.key, key)
    with _lock:
        if len(_found) >= _REMEMBERED:
            _found.clear()
        _found[known] = now + _FOUND_SECONDS


def _listed(storage, bucket: str, keys: list[str]) -> set[str]:
    """The keys of the folder the parts share, its first thousand. None of them, on any doubt."""
    folder = os.path.commonprefix(keys).rpartition("/")[0]
    lists = getattr(storage, "list_objects", None)
    if not folder or lists is None:
        return set()
    try:
        return {found["Key"] for found in lists(bucket, folder + "/")}
    except Exception:  # noqa: BLE001 — each part is asked for instead
        return set()


def _may_be_there(asks, bucket: str, key: str) -> bool:
    try:
        return bool(asks(bucket, key))
    except Exception:  # noqa: BLE001 — the question could not be put: the query that follows says what is wrong
        return True


def said_when_a_part_is_gone(method):
    """For an engine's entry points: what they raise for a part that is gone is said as the
    broken datasource it is (`explain_missing`). Every other error passes as it is."""

    @functools.wraps(method)
    def wrapped(*args, **kwargs):
        try:
            return method(*args, **kwargs)
        except (ManifestError, PartMissingError, PartsNotSupportedError, SourceNotFoundError):
            raise  # already said
        # an engine wraps what its query raised («Error while running the flow: …») and keeps
        # the storage's words in its own: those are read too
        except Exception as e:  # noqa: BLE001 — told apart just below, the rest is raised again
            # an engine's entry point is a method: its engine has the storage to ask
            broken = explain_missing(e, getattr(args[0], "storage", None) if args else None)
            if broken is None:
                raise
            raise broken from e

    return wrapped


def keys_of(storage, source) -> list[str]:
    """The Parquet files that are `source`: its parts, or its own key when it is one file."""
    if not is_manifest(source.key):
        return [source.key]
    return load(storage, source.bucket, source.key).keys


def refusal(key: str, what: str) -> str | None:
    """The sentence a reader of exactly one file says of `key` when it is a manifest; None for
    a datasource that is one file."""
    return str(PartsNotSupportedError(what)) if is_manifest(key) else None


def one_file(source, what: str) -> str:
    """For a reader of exactly one file: the key of a datasource that is one file, and the
    refusal for one in parts. `what` is the reader, as the sentence names it («a notebook»)."""
    if is_manifest(source.key):
        raise PartsNotSupportedError(what)
    return source.key
