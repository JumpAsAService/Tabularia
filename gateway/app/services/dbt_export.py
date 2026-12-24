"""Prepares a flow's dbt export payload: what the engine compiles into a dbt project
(models, sources, seeds, schema.yml, tests).

What the gateway decides HERE (it knows the catalog) and what the engine does (it
knows the SQL):
· every Output node → a MODEL, materialized by its writing mode (`table`;
  `incremental` in append for the DB tables in append);
· the steps several outputs have in common → an INTERMEDIATE model (`ephemeral`)
  referenced with `ref()`: one definition, as in the editor;
· a source from a TABLE → `source()` (sources.yml, with the columns' descriptions);
  from a SQL QUERY → an ephemeral model with the query; the output of ANOTHER flow
  → that flow's models, included in the project (the dependencies' closure); a FILE
  (uploaded in the editor, imported) → a CSV SEED;
· the published datasource's columns and descriptions → schema.yml; the rules of
  its DATA CONTRACT → dbt tests (generic on the columns, singular for the rest).

Two modes: `duckdb` (dbt-duckdb FEDERATES the origin DBs: postgresql/mysql) and
`native` (dbt runs in the origin warehouse, every source on the same connection;
SQL translated through sqlglot by the engine).
"""
from __future__ import annotations

import asyncio
import hashlib
import json
import logging
import re
import unicodedata
from typing import Any, Callable, Literal, Optional

import httpx
from pydantic import BaseModel, ConfigDict, Field
from sqlmodel import Session, func, select

from app.core.config import get_settings
from app.core.engine_client import get_engine_client
from app.models import Connection, Datasource, Flow, FlowVersion, Project, User
from app.services import contracts as contract_service
from app.services import db_tls, protected
from app.services.flow_resolver import FlowResolveError, resolve_output_chains

logger = logging.getLogger(__name__)

# the db_types DuckDB can federate (official scanners) + default port + the remote query function
_FEDERABLE = {"postgresql": (5432, "postgres_query"), "mysql": (3306, "mysql_query"), "mariadb": (3306, "mysql_query")}
# default port of each database dbt or ClickHouse connects to
_PORT = {"postgresql": 5432, "mysql": 3306, "mariadb": 3306, "clickhouse": 8123}
# db_type with a NATIVE dbt adapter (SQL translated by sqlglot). Not MySQL/MariaDB: the only dbt-mysql
# release needs dbt-core 1.7, which silently drops the project's tests; the federated and the ClickHouse
# targets read them live.
_NATIVE = ("postgresql", "clickhouse")
# what the ClickHouse target reads: Postgres/MySQL live through a table engine, and its own server's tables
_CLICKHOUSE_READS = ("postgresql", "mysql", "mariadb", "clickhouse")
# what some dbt target reads live: the other types (Oracle, SQL Server, Trino…) are sources for Tabularia, not for dbt
_READABLE = frozenset(_FEDERABLE) | frozenset(_NATIVE) | frozenset(_CLICKHOUSE_READS)
# the engine's cap on a seed (SEED_MAX_ROWS in backend/app/engine/dbt_export.py): the plan says it before
# the download, instead of the engine refusing after fetching the whole file
SEED_MAX_ROWS = 50_000
# the flow's engine → the dialect of its free text (compute expressions, sql nodes): the engine translates from it
_DIALECT = {"polars": "polars", "duckdb": "duckdb", "chdb": "clickhouse", "clickhouse": "clickhouse", "bigquery": "bigquery"}
# model names: Postgres cuts identifiers at 63 bytes and dbt-postgres refuses a longer relation name. The
# dialog's prefix (at most 20 characters) goes in front of a name capped without it, so the dialog's
# preview `prefix + name` is exact; an ephemeral model becomes a CTE named `__dbt__cte__<name>`.
MAX_IDENTIFIER = 63
_MAX_PREFIX = 20
_CTE = len("__dbt__cte__")
MAX_UPSTREAM_DEPTH = 8          # upstream flows included, at most
# what a dbt adapter cannot have in a name, by where the name is (the engine's _NOT_QUOTABLE, same
# roles): dbt writes `<quote>name<quote>` without escaping (BaseRelation.quoted), and ClickHouse reads
# backslash escapes between backticks — every role. A model's OWN table (relation) and schema are also
# written between `'`, unescaped, in the queries that list a schema's relations and a table's columns,
# and dbt-postgres compares the schema with ILIKE, where a backslash escapes; a source name with
# a ' is refused too, as the engine does. The plan says it, instead of the download's 422 (or the
# team's `dbt run`).
_NOT_QUOTABLE = {
    "dbt-postgres": {"source": "\"'", "relation": "\"'", "schema": "\"'\\"},
    "dbt-duckdb": {"source": "\"'", "relation": '"', "schema": '"'},
    "dbt-clickhouse": {"source": "`\\'", "relation": "`\\'", "schema": "`\\'"},
}
# contract rules → dbt tests
_COLUMN_TESTS = {"not_null", "unique", "accepted_values"}
_MODEL_TESTS = {"range", "pattern", "row_count", "expression"}


class DbtExportError(ValueError):
    """The export refused. The English text stays in the logs; `code` and `params`
    say it in the reader's language (services/dbt_messages.py)."""

    # the sources a target needs declared by the team's own project (folder package) to work: the plan offers it there
    to_declare: tuple[str, ...] = ()

    def __init__(self, message: str, code: str = "internal", **params):
        super().__init__(message)
        self.code = code
        self.params = params


def _slug(s: str) -> str:
    out = "".join(c if (c.isalnum() or c == "_") else "_" for c in str(s).lower()).strip("_")
    out = out or "x"
    return out if not out[0].isdigit() else f"m_{out}"


def _within(name: str, cap: int) -> str:
    """`name` within `cap` bytes: a longer one keeps its start and ends with a short
    hash of the whole, so two long names stay two names."""
    if len(name.encode()) <= cap:
        return name
    fingerprint = hashlib.sha256(name.encode()).hexdigest()[:8]
    head = name.encode()[: cap - len(fingerprint) - 1].decode("utf-8", "ignore").rstrip("_")
    return f"{head}_{fingerprint}"


def _default_folder(name: str) -> str:
    """The folder of the existing-project package when the dialog leaves it empty: one
    DbtOptions.folder accepts (ASCII a-z0-9_, at most 40), accents transliterated."""
    ascii_ = unicodedata.normalize("NFKD", name).encode("ascii", "ignore").decode().lower()
    return re.sub(r"[^a-z0-9]+", "_", ascii_).strip("_")[:40].rstrip("_") or "tabularia"


def _default_schema(conn: Connection) -> str:
    """The schema of a one-part table name, as Tabularia reads and writes it
    (ingest/db_source.build_query, ingest/db_destination._qualified_table): the
    connection's schema, else the server's default."""
    return conn.db_schema or (conn.database if conn.db_type in ("clickhouse", "mysql", "mariadb") else "public")


def _as_postgres(name: str) -> str:
    """The identifier Postgres keeps of `name`: its first 63 bytes, whole characters. A
    longer table name is created that way when Tabularia writes it, and dbt-postgres
    refuses a longer model relation."""
    return name.encode()[:MAX_IDENTIFIER].decode("utf-8", "ignore")


def _rebuildable(alias: str) -> bool:
    """Whether dbt-postgres can rebuild a table named `alias` (a 63-byte name at most). It
    builds `<alias>__dbt_tmp` and keeps `<alias>__dbt_backup`, cutting the alias to fit 63
    CHARACTERS, and Postgres cuts names to 63 BYTES: with multibyte characters the suffix
    is cut away and the temporary table is the table itself («already exists», seen with
    real dbt-postgres 1.11)."""
    return all(len((alias[: MAX_IDENTIFIER - len(s)] + s).encode()) <= MAX_IDENTIFIER for s in ("__dbt_tmp", "__dbt_backup"))


def _quotable(name: str, adapter: str, where: str) -> None:
    """Refuses a name `adapter` would write into SQL its database rejects (seen with real
    dbt: «Cannot parse escape sequence» on ClickHouse, «zero-length delimited identifier»
    on DuckDB, an unclosed `'` in dbt's own queries): the plan says it, not the team's
    `dbt run`. `where` is source (a source's schema or table), relation (a model's own
    table) or schema (a model's own schema), as in `_NOT_QUOTABLE`."""
    for char in _NOT_QUOTABLE[adapter][where]:
        if char in name:
            raise DbtExportError(f"the name «{name}» has the character {char}, which {adapter} cannot quote in a relation name",
                                 "name_not_quotable", name=name, character=char, adapter=adapter)


def _parse_ref(source_ref: str, default_schema: str) -> tuple[str, str]:
    """`schema.table` → (schema, table); `table` → (default_schema, table)."""
    parts = (source_ref or "").split(".")
    if len(parts) >= 2:
        return parts[-2], parts[-1]
    return default_schema, parts[-1] if parts else source_ref


def _columns(ds: Datasource | None) -> list[str]:
    if ds is None:
        return []
    return [c.get("name") for c in json.loads(ds.columns or "[]") if c.get("name")]


def _dtypes(ds: Datasource | None) -> dict[str, str]:
    """{column: Polars dtype} Tabularia read the datasource with: the dbt project will see
    it with these types, as the flow does."""
    if ds is None:
        return {}
    return {c.get("name"): c.get("dtype") for c in json.loads(ds.columns or "[]") if c.get("name")}


def _descriptions(ds: Datasource | None) -> dict[str, str]:
    if ds is None:
        return {}
    try:
        d = json.loads(ds.column_descriptions or "{}")
    except ValueError:
        return {}
    return {k: str(v) for k, v in d.items() if v}


class SourceOption(BaseModel):
    """A source (connection, schema) as the data team's project wants it."""
    name: Optional[str] = Field(None, pattern=r"^[a-z_][a-z0-9_]{0,62}$")
    declared: bool = False       # in their sources.yml already: no entry in ours (dbt refuses duplicates)


class DbtOptions(BaseModel):
    """The download dialog's choices (administrators only). Every free value ends up in a
    YAML, SQL or Jinja file: strict forms, nothing to inject. The default values give
    the same project as the download without options."""
    model_config = ConfigDict(populate_by_name=True, extra="forbid")

    target: Literal["clickhouse", "duckdb", "native"] = "duckdb"
    package: Literal["project", "folder"] = "project"     # complete project | folder for an existing project
    folder: str = Field("", pattern=r"^[a-z0-9_]{0,40}$")
    prefix: str = Field("", pattern=r"^([a-z][a-z0-9_]{0,19})?$")
    layers: bool = False                                  # staging / intermediate / marts
    sources: dict[str, SourceOption] = {}              # "<connection>:<schema>" → name, declared already
    schema_: Optional[str] = Field(None, alias="schema", pattern=r"^[A-Za-z_][A-Za-z0-9_]{0,62}$")
    materializations: dict[str, Literal["table", "view", "incremental"]] = {}   # "<flow>:<node>" → materialization
    tests: bool = True                                    # the tests that come from the data contract
    emails: bool = True                                   # who built and exported the flow, in the meta
    ai_descriptions: bool = False                         # descriptions the AI wrote where they are missing (services/dbt_ai.py)
    ai_translations: bool = False                         # the AI's proposal where sqlglot does not translate, checked


def source_key(conn_id: int, schema: str) -> str:
    return f"{conn_id}:{schema}"


def output_key(flow_id: int, node_id: str) -> str:
    return f"{flow_id}:{node_id}"


class _Names:
    """Model names unique in the project (dbt wants them unique). The dialog's prefix
    (`tab_`) holds for models and seeds: it keeps the names away from the team's.
    The name is made (slug, uniqueness, length cap) WITHOUT the prefix, which then goes
    in front: a prefixed name is always the prefix plus the name the plan shows."""

    def __init__(self, prefix: str = ""):
        self.used: set[str] = set()
        self.prefix = prefix

    def new(self, base: str, suffix: str = "", ephemeral: bool = False) -> str:
        cap = MAX_IDENTIFIER - _MAX_PREFIX - (_CTE if ephemeral else 0)
        name = _within(_slug(base), cap)
        if name in self.used and suffix:
            name = _within(_slug(f"{base}_{suffix}"), cap)
        n, cand = 2, name
        while cand in self.used:
            cand = _within(f"{name}_{n}", cap)
            n += 1
        self.used.add(cand)
        return f"{self.prefix}{cand}"


class _Project:
    """The export's state while walking the flow and the upstream flows."""

    def __init__(self, session: Session, default_bucket: str, target: str,
                 exported_by: str | None = None, options: DbtOptions | None = None):
        self.session = session
        self.bucket = default_bucket
        self.target = target
        self.options = _by_package(options or DbtOptions(target=target))
        self.outputs: list[dict] = []          # for the dialog: every output, its key and the possible materializations
        # who exports: in the README (and not in the models, which stay the same from one export to the next)
        self.exported_by = exported_by if (options is None or options.emails) else None
        self.names = _Names(self.options.prefix)
        self.models: list[dict] = []          # in dependency order
        self.seeds: list[dict] = []
        self.tables: dict[str, tuple[Datasource, Connection, str, str]] = {}   # key → (ds, conn, schema, table)
        self.flows_seen: set[int] = set()
        self.note: list[str] = []
        self.file_names: dict[str, str] = {}   # the parquet key of an uploaded file → the file's name (from the node)
        self.file_rows: dict[str, Any] = {}    # the parquet key of an uploaded file → the rows its node says it has
        # a source's key → how it is referenced: {"key"} (table), {"model"} (query/upstream flow), {"seed"}
        self.references: dict[str, dict] = {}
        self.root: int | None = None        # the exported flow
        # model → the database table an output of the exported flow writes: the native target decides
        # where the model lands once it knows the warehouse dbt runs on (_native_payload)
        self.destinations: dict[str, dict] = {}
        # outputs, by (flow id, node id): an upstream flow brings in only the outputs read downstream,
        # one at a time, so the cycle check is on outputs, not on flows
        self._contexts: dict[int, dict] = {}
        self._running: set[tuple[int, str]] = set()    # their sources are being resolved
        self._waiting: dict[tuple[int, str], dict] = {}   # sources resolved, model not written yet
        self._done: dict[tuple[int, str], str] = {}    # → the model's name
        # one-part table names on a Postgres connection without Schema, by connection: dbt names them in
        # `public`, Tabularia resolves them through the role's search_path (_note_senza_schema)
        self.without_schema: dict[int, tuple[Connection, list[str]]] = {}
        # (connection, schema) → the default source name before a collision moves it aside (`_2`): the
        # dialog names untyped sources from it, as _source_names does
        self.source_bases: dict[tuple[int, str], str] = {}

    def layout(self) -> dict:
        o = self.options
        return {"package": o.package, "folder": o.folder, "layers": o.layers}

    # ── tracciabilità ────────────────────────────────────────────────────────
    def _origin(self, flow: Flow) -> dict:
        """Which flow a model comes from: the data team, in front of a model, goes back to the
        flow in the app (id, exported version, folder, author)."""
        # the version that runs (the published one: docs/specs/flow-publish.md), the latest for a
        # flow never published
        which = select(FlowVersion).where(FlowVersion.flow_id == flow.id)
        if flow.published_version is not None:
            which = which.where(FlowVersion.version == flow.published_version)
        last_one = self.session.exec(which.order_by(FlowVersion.version.desc()).limit(1)).first()
        folder = self.session.get(Project, flow.project_id)
        author = self.session.get(User, flow.owner_id) if flow.owner_id else None
        return {"flow": flow.name, "flow_id": flow.id, "flow_version": last_one.version if last_one else None,
                "version_saved_at": last_one.created_at.strftime("%Y-%m-%d %H:%M UTC") if last_one and last_one.created_at else None,
                "folder": folder.name if folder else None, "owner": author.email if author else None}

    def _trace(self, model: dict, origin: dict, **extra) -> dict:
        # only facts of the FLOW (version, when it was saved, author): exporting the same
        # version again gives the same files. Who exports is in the README only.
        model["meta"] = {**origin, **{k: v for k, v in extra.items() if v}}
        if not self.options.emails:
            model["meta"].pop("owner", None)
        model["tags"] = ["tabularia", _slug(origin["flow"])] if origin.get("flow") else ["tabularia"]
        return model

    # ── sources ──────────────────────────────────────────────────────────────
    def source(self, key: str, depth: int) -> dict:
        """Classifies a parquet key: DB table, SQL query, another flow's output or a file →
        and returns the reference to use in the models."""
        if key in self.references:
            return self.references[key]
        ds = self.session.exec(select(Datasource).where(Datasource.key == key)).first()
        # the table of a model with row rules: this service has nobody to ask for «*», and an export
        # writes the rows into files
        held = protected.protected_name_of_key(self.session, key)
        if held is not None:
            name = ds.name if ds is not None else held
            raise DbtExportError(f"the datasource «{name}» is the table of a semantic model whose rows depend on who looks: it is not exported",
                                 "source_protected", source=name)
        if ds is not None and ds.kind == "database" and ds.source_type in ("sharepoint", "sftp", "api", "s3", "gsheets"):
            # files (Excel on SharePoint, a folder on an SFTP server or in a bucket), an
            # HTTP API or a Google Sheets tab: for dbt there is no database to read them from → seed
            source_ref = {"seed": self._seed(ds, key)}
        elif ds is not None and ds.kind == "database":
            conn = self.session.get(Connection, ds.connection_id) if ds.connection_id else None
            if conn is None:
                raise DbtExportError(f"the source «{ds.name}» has no valid connection", "source_no_connection", source=ds.name)
            if ds.source_type == "sql":
                source_ref = {"model": self._query_model(ds, conn)}
            else:
                schema, table = _parse_ref(ds.source_ref, _default_schema(conn))
                if "." not in (ds.source_ref or ""):
                    self.without_schema_of(conn, table)
                self.tables[key] = (ds, conn, schema, table)
                source_ref = {"key": key}
        elif ds is not None and ds.kind == "flow" and ds.flow_id:
            source_ref = {"model": self._upstream_flow(ds, depth)}
        else:
            source_ref = {"seed": self._seed(ds, key)}
        self.references[key] = source_ref
        return source_ref

    def without_schema_of(self, conn: Connection, table: str) -> None:
        """A one-part table name: on Postgres, with no Schema on the connection, it is
        `public.<table>` for dbt but what the role's search_path finds for Tabularia."""
        if conn.db_type == "postgresql" and not conn.db_schema:
            tables = self.without_schema.setdefault(conn.id, (conn, []))[1]
            if table not in tables:
                tables.append(table)

    def notes_without_schema(self) -> None:
        for conn, tables in self.without_schema.values():
            listing = ", ".join(f"`{t}`" for t in tables)
            self.note.append(
                f"The connection «{conn.name}» has no Schema: Tabularia reads and writes {listing} through the search_path of "
                "the database role (by default a schema named like the role, when there is one, then `public`), while this "
                "project names them in `public`. They are the same tables unless the role has a schema of its own or another "
                "search_path: then set the Schema of the connection in Tabularia and export again.")

    def _query_model(self, ds: Datasource, conn: Connection) -> str:
        """A datasource from a QUERY: an ephemeral model with the query. In federation the
        query runs in the origin DB through DuckDB's remote query function; in native it is
        in the warehouse's dialect already."""
        name = self.names.new(f"src_{ds.name}", ephemeral=True)
        if self.target == "duckdb":
            if conn.db_type not in _FEDERABLE:
                raise _not_federable(conn)
            self.tables.setdefault(f"__conn_{conn.id}", (ds, conn, "", ""))   # the ATTACH is needed even without tables
            function = _FEDERABLE[conn.db_type][1]
            query = (ds.source_ref or "").strip().rstrip(";").replace("'", "''")
            sql = f"SELECT * FROM {function}('db_{conn.id}', '{query}')"
        else:
            self.tables.setdefault(f"__conn_{conn.id}", (ds, conn, "", ""))
            sql = (ds.source_ref or "").strip().rstrip(";")
            if self.target == "native":
                self.note.append(f"The model `{name}` is the SQL query of the datasource «{ds.name}», as written: its table references are not `source()` macros.")
        # ClickHouse target: the query is written for the origin, the engine translates it into ClickHouse
        to_translate = {"connection_id": conn.id, "label": ds.name} if self.target == "clickhouse" else None
        self.models.append(self._trace({
            "name": name, "kind": "raw", "materialized": "ephemeral", "raw_sql": sql, "translate": to_translate,
            "columns": [{"name": c, "description": _descriptions(ds).get(c, ""), "dtype": _dtypes(ds).get(c)} for c in _columns(ds)],
            "description": f"Datasource «{ds.name}»: a SQL query on {conn.name}.",
            "tests": [],
        }, {"datasource": ds.name, "datasource_id": ds.id}))
        return name

    def _upstream_flow(self, ds: Datasource, depth: int) -> str:
        """Another flow's output: only the branch read here enters the project — the model of
        THAT flow's Output that publishes this datasource, with its chain upstream.
        The flow's other outputs stay out: exporting a flow never writes
        into another flow's tables (decision of 2026-10-16)."""
        flow = self.session.get(Flow, ds.flow_id)
        if flow is None:
            raise DbtExportError(f"the source «{ds.name}» is the output of a flow that no longer exists", "upstream_missing", source=ds.name)
        if depth >= MAX_UPSTREAM_DEPTH:
            raise DbtExportError(f"too many upstream flows in a chain (more than {MAX_UPSTREAM_DEPTH}): the source «{ds.name}» cannot be included",
                                 "upstream_too_deep", max=MAX_UPSTREAM_DEPTH, source=ds.name)
        ctx = self._context(flow)
        published = ctx["published"]
        node = published.get((ds.name, ds.project_id))
        if node is None:
            # renamed or moved after the flow published it (the Output still writes the old name), or the
            # Output changed: running the flow again would not fix it
            listing = ", ".join(dict.fromkeys(f"«{name}»" for name, _ in published)) or "—"
            raise DbtExportError(f"the flow «{flow.name}» has no output that publishes «{ds.name}» (it publishes {listing}): the datasource "
                                 "was renamed or moved after the flow published it, or the flow's Output changed",
                                 "upstream_no_output", flow=flow.name, source=ds.name, published=listing)
        if (ds.name, ds.project_id) in ctx["duplicates"]:
            # which one wrote it last depends on the order they ran in: the project would carry one of the
            # two branches, maybe not the one whose data the downstream flow read
            raise DbtExportError(f"in the flow «{flow.name}» more than one Output publishes «{ds.name}»", "upstream_output_ambiguous",
                                 flow=flow.name, source=ds.name)
        slot_key = (flow.id, node)
        if slot_key in self._done:
            return self._done[slot_key]
        if slot_key in self._running:
            raise DbtExportError(f"cycle between flows: «{flow.name}» depends on itself through «{ds.name}»", "flow_cycle", flow=flow.name, source=ds.name)
        if slot_key in self._waiting:
            # its sources are resolved, its flow is still being included: its model is written now,
            # before the model that reads it (B: X1 and Y → X2, C: X1 → Y is not a cycle)
            self._write_models(flow, [self._waiting[slot_key]])
        else:
            self._include(flow, depth + 1, [node])
        return self._done[slot_key]

    def _seed(self, ds: Datasource | None, key: str) -> str:
        rows = self.file_rows.get(key) if ds is None else ds.rows
        if isinstance(rows, (int, float)) and not isinstance(rows, bool) and rows > SEED_MAX_ROWS:
            # a datasource, or a file loaded in the editor (the rows its node says it has: the plan
            # offered the targets and the download failed, when the engine counted them)
            source = ds.name if ds is not None else self.file_names.get(key) or key
            raise DbtExportError(
                f"the source «{source}» has {int(rows):,} rows: too many for a dbt seed (at most {SEED_MAX_ROWS:,}). "
                "Import it into a database and use that as the source.",
                "seed_too_large", source=source, rows=f"{int(rows):,}", max=f"{SEED_MAX_ROWS:,}",
            )
        base = ds.name if ds is not None else (self.file_names.get(key) or key.rsplit("/", 1)[-1]).rsplit(".", 1)[0]
        name = self.names.new(f"seed_{base}")
        self.seeds.append({
            "name": name, "bucket": (ds.bucket if ds is not None and ds.bucket else self.bucket), "key": key,
            "datasource_id": ds.id if ds is not None else None,
            "description": (f"Datasource «{ds.name}»" if ds is not None else f"File {self.file_names.get(key) or key}") + ", exported as a CSV seed: the data is a snapshot, not a live source.",
            "columns": [{"name": c, "description": _descriptions(ds).get(c, "")} for c in _columns(ds)],
        })
        self.note.append(f"The seed `{name}` is a copy of the data at export time: reload it (`dbt seed`) when it changes.")
        return name

    # ── flows ────────────────────────────────────────────────────────────────
    def include_flow(self, flow: Flow, depth: int = 0) -> None:
        """The exported flow: one model per Output, plus the shared intermediates."""
        if self.root is None:
            self.root = flow.id
        self._include(flow, depth, None)

    def _context(self, flow: Flow) -> dict:
        """What the export needs of a flow, read once: its definition and nodes, where
        it comes from, the dialect of its free text, and which Output publishes each
        (datasource name, folder)."""
        if flow.id not in self._contexts:
            try:
                # what runs: the published version, the draft of a flow never published
                definition = json.loads(flow.published_definition or flow.definition or "{}")
                by_id = {n["id"]: n for n in definition.get("nodes") or []}
                published: dict[tuple, str] = {}
                duplicates: set[tuple] = set()      # published by two Outputs or more
                for n in by_id.values():
                    data = n.get("data") or {}
                    if n.get("type") == "source" and data.get("parquetKey") and data.get("filename"):
                        self.file_names[data["parquetKey"]] = str(data["filename"])
                        self.file_rows[data["parquetKey"]] = data.get("rows")
                    if n.get("type") == "output" and (data.get("destType") or "datasource") == "datasource" and (data.get("name") or "").strip():
                        slot_key = ((data.get("name") or "").strip(), data.get("projectId"))
                        if slot_key in published:
                            duplicates.add(slot_key)
                        published.setdefault(slot_key, n["id"])
            except (KeyError, TypeError, ValueError, AttributeError) as e:
                raise _invalid_definition(flow, e) from e
            self._contexts[flow.id] = {"definition": definition, "by_id": by_id, "published": published, "duplicates": duplicates,
                                       "suffix": _slug(flow.name), "origin": self._origin(flow),
                                       "dialect": _DIALECT.get(flow.production_engine or flow.engine)}
        return self._contexts[flow.id]

    def _include(self, flow: Flow, depth: int, only_nodes: list[str] | None) -> None:
        """The models of the flow's Outputs (every one, or only `nodes`): first their
        sources, then one model per Output plus the steps they share."""
        self.flows_seen.add(flow.id)
        ctx = self._context(flow)
        self._without_script(flow, ctx["definition"], only_nodes)

        def resolve_ds(ds_id: int) -> Optional[tuple[str, str]]:
            try:
                ds = self.session.get(Datasource, int(ds_id))
            except (TypeError, ValueError):
                return None
            return (ds.bucket, ds.key) if ds and ds.key else None

        # an email has no model: its chain is not resolved (it may read what a script writes)
        outputs_def = [n for n in ctx["definition"].get("nodes") or [] if isinstance(n, dict) and n.get("type") == "output"]
        to_resolve = only_nodes
        if any((n.get("data") or {}).get("destType") == "email" for n in outputs_def):
            to_resolve = [n["id"] for n in outputs_def if (n.get("data") or {}).get("destType") != "email"
                            and (only_nodes is None or n["id"] in only_nodes)]
        try:
            chains = resolve_output_chains(ctx["definition"], resolve_ds, self.bucket, node_ids=to_resolve)
        except FlowResolveError as e:
            raise _read_error(flow, e)
        except (KeyError, TypeError, ValueError, AttributeError) as e:
            raise _invalid_definition(flow, e) from e

        outputs, exportable = [], 0
        for c in chains:
            req, node = c["body"], c["node"]
            dest = req.get("destination") or {}
            if req.get("email") or dest.get("type") not in (None, "database", "s3", "sftp"):
                continue   # an email is not a dataset: no model
            exportable += 1
            slot_key = (flow.id, (node or {}).get("id"))
            if slot_key in self._done or slot_key in self._waiting or slot_key in self._running:
                continue   # already in the project, or on its way there
            key = req["input_key"]
            self._running.add(slot_key)
            source_ref = self.source(key, depth)
            # the sources of the right branches (join/union) must be resolved too
            self._nested_sources(req.get("operations") or [], depth)
            self._running.discard(slot_key)
            ops = list(req.get("operations") or [])
            ids = list(c["op_ids"])
            pub_keys = [k.strip() for k in ((req.get("publish") or {}).get("sort_keys") or []) if k and k.strip()]
            if pub_keys:
                # the gateway injects the publish's ORDER BY at launch: without it, the dbt table
                # would be physically different from the one the app publishes
                ops.append({"type": "sort", "params": {"by": pub_keys, "ignore_missing": True}})
                ids.append(None)
            u = {"req": req, "node": node, "rif": source_ref, "key": key, "ops": ops, "ids": ids}
            self._waiting[slot_key] = u
            outputs.append(u)
        if only_nodes is None and not exportable:
            raise DbtExportError(f"the flow «{flow.name}» has no exportable outputs (only email?)", "no_outputs", flow=flow.name)
        # an output another flow needed meanwhile already has its model
        self._write_models(flow, [u for u in outputs if (flow.id, (u["node"] or {}).get("id")) in self._waiting])

    def _without_script(self, flow: Flow, definition: dict, only_nodes: list[str] | None) -> None:
        """Python, R, images and models are not dbt: an Output that reads what a Script, a
        Container or a model node writes, however far down, refuses the export, saying which. One
        no exported Output reads from (a step that runs something elsewhere) is left
        out, with a note."""
        from app.services.flow_resolver import MODEL_NODE_TYPES, STEP_NODE_TYPES, _scripts_upstream

        nodes = {n["id"]: n for n in definition.get("nodes") or [] if isinstance(n, dict) and "id" in n}
        scripts = {i for i, n in nodes.items() if n.get("type") in STEP_NODE_TYPES}
        if not scripts:
            return
        edges = definition.get("edges") or []
        # an email is not exported (no model), so what it reads does not matter here
        outputs = [n for n in nodes.values() if n.get("type") == "output" and (only_nodes is None or n["id"] in only_nodes)
                   and (n.get("data") or {}).get("destType") != "email"]
        feeding: set[str] = set()
        for out in outputs:
            upstream = _scripts_upstream(out["id"], nodes, edges)
            if upstream:
                script = nodes[sorted(upstream)[0]]
                label = str((script.get("data") or {}).get("label") or script["id"])
                d = out.get("data") or {}
                name = str(d.get("table") or d.get("name") or d.get("s3Key") or d.get("sftpFileName") or out["id"])
                if script.get("type") == "container":
                    raise DbtExportError(f"the output «{name}» of the flow «{flow.name}» reads what the Container node "
                                         f"«{label}» writes: an image runs on Tabularia's cluster, not in dbt",
                                         "container_not_exportable", flow=flow.name, output=name, container=label)
                if script.get("type") in MODEL_NODE_TYPES:
                    raise DbtExportError(f"the output «{name}» of the flow «{flow.name}» reads what the model node "
                                         f"«{label}» writes: a statistical model runs on Tabularia's cluster, not in dbt",
                                         "model_not_exportable", flow=flow.name, output=name, model=label)
                raise DbtExportError(f"the output «{name}» of the flow «{flow.name}» reads what the Script node "
                                     f"«{label}» writes: Python or R runs on Tabularia's cluster, not in dbt",
                                     "script_not_exportable", flow=flow.name, output=name, script=label)
            feeding |= upstream
        if only_nodes is None:
            for i in sorted(scripts - feeding):
                label = str((nodes[i].get("data") or {}).get("label") or i)
                what, runs = "Script node", "Python or R"
                if nodes[i].get("type") == "container":
                    what, runs = "Container node", "an image"
                elif nodes[i].get("type") in MODEL_NODE_TYPES:
                    what, runs = "model node", "a statistical model"
                self.note.append(f"The flow «{flow.name}» also runs the {what} «{label}» ({runs}): it is not "
                                 "part of this dbt project, and Tabularia keeps running it with the flow.")

    def _write_models(self, flow: Flow, outputs: list[dict]) -> None:
        """The models of outputs whose sources are resolved: the steps two or more of
        them share become one intermediate model, then one model per output. Each
        carries the dialect of its flow's free text (compute, sql), for the engine."""
        if not outputs:
            return
        ctx = self._context(flow)
        by_id, suffix, origin, dialect = ctx["by_id"], ctx["suffix"], ctx["origin"], ctx["dialect"]
        for u in outputs:
            self._waiting.pop((flow.id, (u["node"] or {}).get("id")), None)
        cuts = self._cuts(outputs)   # shared prefixes → intermediate models
        intermediates: dict[tuple, str] = {}
        for prefix in sorted(cuts, key=lambda t: (len(t[1]), t)):
            u = next(u for u in outputs if tuple(u["ids"][: len(prefix[1])]) == prefix[1] and u["key"] == prefix[0])
            last = by_id.get(prefix[1][-1].split("#")[0], {})
            label = (last.get("data") or {}).get("label") or last.get("id") or "step"
            name = self.names.new(f"int_{label}", suffix, ephemeral=True)
            base, ops_rest = self._base(u, prefix[1], intermediates)
            intermediates[prefix] = name
            self.models.append(self._trace({
                "name": name, "kind": "intermediate", "materialized": "ephemeral", "source": base, "operations": ops_rest,
                "description": f"Shared steps of the flow «{flow.name}», up to the node «{label}».", "columns": [], "tests": [],
                "dialect": dialect,
            }, origin, output=f"shared steps up to the node «{label}»"))

        for u in outputs:
            model = self._output_model(flow, u, intermediates, suffix)
            model["dialect"] = dialect
            self._materialization(flow, u, model)
            self.models.append(self._trace(model, origin, output=model.pop("_output", None),
                                             node=(u["node"] or {}).get("id")))
            self._done[(flow.id, (u["node"] or {}).get("id"))] = model["name"]

    def _materialization(self, flow: Flow, u: dict, model: dict) -> None:
        """The materialization chosen in the dialog for this output, when allowed:
        `incremental` only for an output in append (the others replace the data)."""
        slot_key = output_key(flow.id, (u["node"] or {}).get("id"))
        allowed_ones = ["incremental", "table", "view"] if model["materialized"] == "incremental" else ["table", "view"]
        self.outputs.append({"key": slot_key, "model": model["name"], "flow": flow.name, "label": model.get("_output"),
                            "materialized": model["materialized"], "materializations": allowed_ones})
        choice = self.options.materializations.get(slot_key)
        if choice is None:
            return
        if choice not in allowed_ones:
            raise DbtExportError(f"the output «{model['name']}» cannot be «{choice}»: choose among {', '.join(allowed_ones)}",
                                 "materialization_not_allowed", model=model["name"], choice=choice, allowed=", ".join(allowed_ones))
        model["materialized"] = choice

    def _nested_sources(self, operations: list, depth: int) -> None:
        """The sources of the right branches (join/union): they are classified as the root and,
        when they are not tables, the reference in the branch becomes {seed}/{model} — the
        engine could not map the parquet's key."""
        for op in operations or []:
            params = op.get("params") or {}
            for nested in ("right", "driver"):
                ref = params.get(nested)
                if isinstance(ref, dict) and isinstance(ref.get("source"), dict) and ref["source"].get("key"):
                    source_ref = self.source(ref["source"]["key"], depth)
                    if "key" not in source_ref:
                        ref["source"] = dict(source_ref)
                    self._nested_sources(ref.get("operations") or [], depth)
            self._nested_sources(params.get("body") or [], depth)

    @staticmethod
    def _cuts(outputs: list[dict]) -> list[tuple]:
        """The prefixes (source, node ids) shared by at least two outputs, at the point where
        their roads part — each becomes an intermediate model."""
        count: dict[tuple, int] = {}
        for u in outputs:
            for k in range(1, len(u["ids"]) + 1):
                if u["ids"][k - 1] is None:
                    break
                sig = (u["key"], tuple(u["ids"][:k]))
                count[sig] = count.get(sig, 0) + 1
        cuts = []   # a LIST, in flow order: the export must be the same in every process
        for sig, n in count.items():
            if n < 2:
                continue
            # do the outputs sharing `sig` all go on the same way? then the cut is further on
            children = [m for s2, m in count.items() if s2[0] == sig[0] and len(s2[1]) == len(sig[1]) + 1 and s2[1][: len(sig[1])] == sig[1]]
            ends_here = any(tuple(u["ids"]) == sig[1] and u["key"] == sig[0] for u in outputs)
            if ends_here or not any(m == n for m in children):
                cuts.append(sig)
        return cuts

    @staticmethod
    def _base(u: dict, prefix_ids: tuple, intermediates: dict[tuple, str]) -> tuple[dict, list]:
        """Where a model starts from: the longest intermediate model that is a prefix of its
        chain (if any), otherwise the source; and the remaining operations."""
        best = None
        for (key, ids), name in intermediates.items():
            if key == u["key"] and len(ids) < len(prefix_ids) and tuple(prefix_ids[: len(ids)]) == ids:
                if best is None or len(ids) > len(best[0]):
                    best = (ids, name)
        if best is None:
            return dict(u["rif"]), list(u["ops"][: len(prefix_ids)])
        return {"model": best[1]}, list(u["ops"][len(best[0]): len(prefix_ids)])

    def _output_model(self, flow: Flow, u: dict, intermediates: dict, suffix: str) -> dict:
        req, node = u["req"], u["node"]
        pub, dest = req.get("publish") or {}, req.get("destination") or {}
        # the whole chain: is the prefix an intermediate? (the output may sit EXACTLY on a shared node)
        base, ops_rest = self._base(u, tuple(u["ids"]), {**intermediates, **({(u["key"], tuple(u["ids"])): intermediates[(u["key"], tuple(u["ids"]))]} if (u["key"], tuple(u["ids"])) in intermediates else {})})
        if (u["key"], tuple(u["ids"])) in intermediates:
            base, ops_rest = {"model": intermediates[(u["key"], tuple(u["ids"]))]}, []
        model: dict = {"kind": "output", "source": base, "operations": ops_rest, "tests": [], "columns": []}
        if pub:
            ds_name, project_id = pub.get("name") or "model", pub.get("project_id")
            model["name"] = self.names.new(ds_name, suffix)
            model["materialized"] = "table"
            model["publishes"] = (ds_name, project_id)
            model["description"] = f"Output «{ds_name}» of the flow «{flow.name}»." + (f" {flow.description}" if flow.description else "")
            model["_output"] = f"output «{ds_name}» (datasource)"
            ds = self.session.exec(select(Datasource).where(Datasource.name == ds_name, Datasource.project_id == project_id)).first()
            if ds is not None:
                self._schema_and_contract(model, ds)
        elif dest.get("type") == "database":
            table = (dest.get("table") or "").strip()
            _, table_name = _parse_ref(table, "")
            model["name"] = self.names.new(table_name or "model", suffix)
            model["materialized"] = "incremental" if (dest.get("mode") or "append") == "append" else "table"
            if flow.id == self.root:
                # on the native target the model MAY be the destination table itself, when it is on the
                # warehouse dbt runs on: _native_payload decides, knowing that warehouse
                self.destinations[model["name"]] = {"connection_id": dest.get("connection_id"), "table": table,
                                                      "mode": dest.get("mode") or "append"}
            model["description"] = f"Output table `{table}` of the flow «{flow.name}» ({dest.get('mode') or 'append'})."
            model["_output"] = f"output table `{table}` ({dest.get('mode') or 'append'})"
            if dest.get("post_sql"):
                self.note.append(f"The output `{table}` runs a post-SQL after each write in Tabularia; dbt does not: add it as a `post-hook` on the model `{model['name']}` if you need it.")
        elif dest.get("type") == "sftp":
            file_stem = re.sub(r"\{[^{}]*\}", "", dest.get("file_name") or "model").split(".")[0].strip("_- ") or "model"
            model["name"] = self.names.new(file_stem, suffix)
            model["materialized"] = "table"
            model["description"] = (f"Output file `{dest.get('file_name')}` written to an SFTP server by the flow «{flow.name}»: "
                                      "in dbt it is a table (export it from the warehouse).")
            model["_output"] = f"output file `{dest.get('file_name')}` (SFTP)"
        else:   # s3
            # a key with placeholders: the model is named after its fixed text
            file_stem = (dest.get("key") or "model").rsplit("/", 1)[-1].split(".")[0]
            if "{" in (dest.get("key") or ""):
                file_stem = re.sub(r"\{[^{}]*\}", "", (dest.get("key") or "").rsplit("/", 1)[-1]).split(".")[0].strip("_- ") or "model"
            model["name"] = self.names.new(file_stem, suffix)
            model["materialized"] = "table"
            model["description"] = f"Output file `{dest.get('key')}` of the flow «{flow.name}»: in dbt it is a table (export it from the warehouse)."
            model["_output"] = f"output file `{dest.get('key')}`"
        return model

    def _schema_and_contract(self, model: dict, ds: Datasource) -> None:
        model["datasource_id"] = ds.id   # for the AI descriptions (the columns are the published datasource's)
        descr = _descriptions(ds)
        columns = {c: {"name": c, "description": descr.get(c, ""), "tests": []} for c in _columns(ds)}
        doc = contract_service.active_document(self.session, ds.id)
        rules = (doc or {}).get("rules") or []
        if not self.options.tests:
            rules = [r for r in rules if r.get("kind") == "column"]   # without tests: the declared types stay, in the descriptions
        for r in rules:
            kind, sev = r.get("kind"), ("warn" if r.get("severity") == "warning" else "error")
            col = r.get("column")
            if kind == "unique":
                # in the contract `unique` carries a LIST of columns: one → a generic test; more than
                # one → a singular test on the combination (dbt has none ready)
                cols = [c for c in (r.get("columns") or ([col] if col else [])) if c]
                if len(cols) == 1:
                    col = cols[0]
                elif cols:
                    model["tests"].append({"id": r.get("id"), "kind": "unique_combination", "columns": cols, "severity": sev})
                    continue
                else:
                    continue
            if kind in _COLUMN_TESTS and col:
                item = columns.setdefault(col, {"name": col, "description": descr.get(col, ""), "tests": []})
                t = {"kind": kind, "severity": sev}
                if kind == "accepted_values":
                    t["values"] = list(r.get("values") or [])
                item["tests"].append(t)
            elif kind == "column" and col:
                item = columns.setdefault(col, {"name": col, "description": descr.get(col, ""), "tests": []})
                if r.get("dtype"):
                    item["description"] = (item["description"] + " " if item["description"] else "") + f"Contract: declared as {r['dtype']}."
            elif kind in _MODEL_TESTS:
                model["tests"].append({k: r.get(k) for k in ("id", "kind", "column", "min", "max", "regex", "sql") if r.get(k) is not None} | {"severity": sev})
            elif kind == "freshness":
                self.note.append(f"The contract of «{ds.name}» has a freshness rule ({r.get('max_age_hours')} h): dbt checks freshness on sources, not on models — schedule the run accordingly.")
        model["columns"] = list(columns.values())
        if doc and doc.get("description"):
            model["description"] += f" Contract: {doc['description']}"


def build_export_payload(session: Session, flow: Flow, default_bucket: str, target: str = "duckdb",
                         exported_by: str | None = None, options: DbtOptions | None = None) -> dict:
    """The payload for the engine. Without options: the usual project for that target."""
    return _build(session, flow, default_bucket, target, exported_by, options)[0]


def _build(session: Session, flow: Flow, default_bucket: str, target: str = "duckdb",
                exported_by: str | None = None, options: DbtOptions | None = None) -> tuple[dict, _Project]:
    if options is not None:
        target = options.target
    if target not in ("duckdb", "native", "clickhouse"):
        raise DbtExportError(f"unknown target: '{target}'", "unknown_target", target=target)
    p = _Project(session, default_bucket, target, exported_by=exported_by, options=options)
    p.include_flow(flow)

    conns: dict[int, Connection] = {}   # the connections the SOURCES are on
    for key, (ds, conn, schema, table) in p.tables.items():
        conns[conn.id] = conn
    if target == "native":
        payload = _native_payload(flow, p, conns)
    elif target == "clickhouse":
        payload = _clickhouse_payload(flow, p, conns)
    else:
        payload = _duckdb_payload(flow, p, conns)
    p.notes_without_schema()   # payload["notes"] is p.note: after the native outputs, which add their tables
    refusal = _known_refusal(payload["models"], target)
    if refusal:
        raise refusal
    return payload, p


def _operations(ops: list):
    """The operations, the right branches' too (join/union)."""
    for op in ops or []:
        yield op
        right = ((op.get("params") or {}).get("right") or {}) if isinstance(op, dict) else {}
        yield from _operations(right.get("operations") or [])


def _known_refusal(models: list[dict], target: str) -> DbtExportError | None:
    """What the engine would refuse anyway, said earlier: the dialog shows it next to the
    target instead of finding it out at download."""
    kinds = {op.get("type") for m in models for op in _operations(m.get("operations") or []) if isinstance(op, dict)}
    if "foreach" in kinds:
        return DbtExportError("the «foreach» node cannot be exported: dbt has no loop at runtime", "foreach_not_exportable")
    if "pivot" in kinds and target in ("native", "clickhouse"):
        return DbtExportError("the «pivot» node produces columns decided by the data: it exports only with the federated target (dbt-duckdb), "
                              "or use in its place an sql node that lists the columns", "pivot_not_portable")
    for m in models:
        for op in _operations(m.get("operations") or []):
            error = _incomplete_step(op) if isinstance(op, dict) else None
            if error:
                return error
    return None


# The parameters without which the exporter cannot write a step: the `_require` calls of
# backend/app/engine/dbt_export.py `_compile_ops`, which refuses them with step_invalid
_REQUIRED = {
    "select": ("columns",), "reorder": ("columns",), "drop": ("columns",), "rename": ("mapping",), "cast": ("columns",),
    "filter": ("column",), "sort": ("by",), "limit": ("n",), "fill_null": ("columns",), "group_by": ("by", "aggregations"),
    "compute": ("columns",), "sql": ("query",), "join": ("right",), "union": ("right",), "pivot": ("values",),
}
_EMPTY = (None, "", [])


def _incomplete_step(op: dict) -> DbtExportError | None:
    """A step saved half done (a join without its right input or its keys, a filter
    without a column or a value, an aggregation without a column…), refused as the
    engine refuses it — step_invalid, filter_value_missing — so the plan shows it next
    to every target instead of the download (#11)."""
    kind, params = str(op.get("type")), op.get("params") or {}

    def no(detail: str) -> DbtExportError:
        return DbtExportError(f"{kind}: the step is incomplete or not valid ({detail})",
                              "step_invalid", step=kind, detail=detail)

    for k in _REQUIRED.get(kind, ()):
        if params.get(k) in _EMPTY:
            return no(f"required parameter missing: '{k}'")
    if kind == "join" and params.get("how", "inner") != "cross" and params.get("on") in _EMPTY:
        left, right = params.get("left_on"), params.get("right_on")
        if left in _EMPTY or right in _EMPTY:
            return no("required parameter missing: 'on', or 'left_on' and 'right_on'")
        if len(left if isinstance(left, list) else [left]) != len(right if isinstance(right, list) else [right]):
            return no("join: left_on and right_on must have the same number of columns")
    if kind == "pivot" and params.get("index") in _EMPTY and params.get("on") in _EMPTY:
        # the row keys, the columns to spread, or both (the engine's operations.pivot_params)
        return no("required parameter missing: 'index' or 'on'")
    if kind == "group_by" and isinstance(params["aggregations"], list):
        if any(not isinstance(a, dict) or a.get("column") in _EMPTY for a in params["aggregations"]):
            return no("an aggregation has no column")
    if kind == "filter":
        # the engines' own check (operations.check_filter_value): compared with NULL a filter keeps no row
        operator, value = params.get("operator", "eq"), params.get("value")
        if operator not in ("is_null", "is_not_null") and (
                value is None or (operator in ("in", "not_in") and value == [])
                or (operator == "between" and (not isinstance(value, list) or len(value) != 2))):
            return DbtExportError(f"filter on «{params['column']}»: no value for the operator '{operator}'",
                                  "filter_value_missing", column=str(params["column"]), operator=str(operator))
    return None


async def engine_export(payload: dict) -> httpx.Response:
    """POST /dbt/export to the engine, bounded by ENGINE__DBT_EXPORT_TIMEOUT_SECONDS. The
    engine compiles in the request, and the shared client has no timeout (uploads of
    gigabytes go through it): an engine that hangs held the download until the ingress
    cut it with a bare 504, and an engine that cannot be reached was a 500. Both are
    refusals with a code now: `engine_timeout` (the route answers 504) and
    `engine_unreachable` (502). Any HTTP answer, an error included, is returned as it is."""
    limit = get_settings().engine.dbt_export_timeout_seconds
    try:
        # one bound for the whole call (connect, send, the compile, the zip): httpx's own
        # timeouts are per operation
        return await asyncio.wait_for(get_engine_client().post("/dbt/export", json=payload), timeout=limit)
    except (TimeoutError, httpx.TimeoutException) as e:
        logger.warning("dbt export: the engine did not answer within %g s (%s)", limit, type(e).__name__)
        raise DbtExportError(f"the engine did not build the dbt project within {limit:g} s", "engine_timeout",
                             seconds=f"{limit:g}") from e
    except httpx.TransportError as e:
        detail = (str(e) or type(e).__name__)[:200]
        logger.warning("dbt export: the engine cannot be reached: %s", detail)
        raise DbtExportError(f"the engine cannot be reached ({detail})", "engine_unreachable", detail=detail) from e


def export_plan(session: Session, flow: Flow, default_bucket: str, language: str = "en") -> dict:
    """What the download dialog needs: for each target whether it is possible (and why
    not), its sources with the default name; the outputs with the allowed
    materializations. It does not call the engine: what only the engine knows (a
    ClickHouse that is not its own) the download says."""
    from app.services.dbt_messages import error_message

    targets, outputs, outputs_if_declared = [], None, None
    for target in ("clickhouse", "duckdb", "native"):
        try:
            payload, p = _build(session, flow, default_bucket, target)
        except DbtExportError as e:
            item = {"id": target, "available": False, "reason": error_message(e, language), "sources": []}
            if_declared = _if_declared(session, flow, default_bucket, target, list(e.to_declare)) if e.to_declare else None
            if if_declared is not None:
                item.update(requires=if_declared[0], sources=_plan_sources(if_declared[1], if_declared[2]))
                outputs_if_declared = outputs_if_declared or if_declared[2].outputs
            targets.append(item)
            continue
        targets.append({"id": target, "available": True, "reason": None, "sources": _plan_sources(payload, p)})
        if outputs is None:
            outputs = p.outputs
    return {"flow": flow.name, "default_folder": _default_folder(flow.name), "targets": targets,
            "outputs": outputs or outputs_if_declared or []}


def _plan_sources(payload: dict, p: _Project) -> list[dict]:
    """The sources of a target for the dialog: `default_name` is the name with nothing
    typed, `default_base` the default it was made from before a collision moved it aside."""
    return [{"key": s["key"], "connection": s["connection"], "schema": s["schema"], "default_name": s["name"],
             "default_base": p.source_bases.get((s["connection_id"], s["schema"]), s["name"]),
             "tables": sorted(t["name"] for t in s["tables"])} for s in payload["sources"]]


def _if_declared(session: Session, flow: Flow, default_bucket: str, target: str,
                   keys: list[str]) -> tuple[dict, dict, _Project] | None:
    """A target that works only in the folder package, with these sources declared by the
    team's own project (ClickHouse with an Oracle source): what it requires, and the
    payload and project it would have, so the dialog can offer it there (its sources, the
    outputs' materializations). None when something else stops it too: the reason stands."""
    options = DbtOptions(target=target, package="folder", sources={k: SourceOption(declared=True) for k in keys})
    try:
        payload, p = _build(session, flow, default_bucket, target, options=options)
    except DbtExportError:
        return None
    return {"package": "folder", "declared": keys}, payload, p


def _by_package(o: DbtOptions) -> DbtOptions:
    """What the package makes meaningless is dropped: the folder package has no
    profiles.yml, so no schema; «already declared» sources exist only in the team's own
    project, so only in the folder package."""
    if o.package == "folder" and o.schema_ is not None:
        o = o.model_copy(update={"schema_": None})
    if o.package == "project" and any(s.declared for s in o.sources.values()):
        o = o.model_copy(update={"sources": {k: s.model_copy(update={"declared": False}) for k, s in o.sources.items()}})
    return o


def _read_error(flow: Flow, e: FlowResolveError) -> DbtExportError:
    """A flow the resolver cannot read, said with the flow's name (it may be an
    upstream flow) and in the reader's language."""
    if e.code == "no_outputs":
        return DbtExportError(f"the flow «{flow.name}» has no exportable outputs: {e}", "no_outputs", flow=flow.name)
    if e.code == "output_no_source":
        return DbtExportError(f"the flow «{flow.name}»: {e}", "output_no_source", flow=flow.name, output=e.params.get("output", ""))
    if e.code == "flow_loop":
        return DbtExportError(f"the flow «{flow.name}»: {e}", "flow_loop", flow=flow.name, node=e.params.get("node", ""))
    return DbtExportError(f"the flow «{flow.name}» cannot be read: {e}", "flow_resolve", flow=flow.name, detail=str(e))


def _not_exportable(conn: Connection) -> DbtExportError:
    """A database no dbt target reads live (Oracle, SQL Server, Trino…)."""
    return DbtExportError(f"the connection «{conn.name}» is {conn.db_type}, which no dbt target reads", "source_not_exportable",
                          connection=conn.name, db_type=conn.db_type)


def _not_federable(conn: Connection) -> DbtExportError:
    """Why the federated target cannot attach `conn`: a ClickHouse goes to the ClickHouse or
    the native target; what no target reads is said as such, never «use another target»."""
    if conn.db_type not in _READABLE:
        return _not_exportable(conn)
    return DbtExportError(f"the connection «{conn.name}» is {conn.db_type}: DuckDB cannot federate it (federation: postgresql/mysql/mariadb)",
                          "not_federable", connection=conn.name, db_type=conn.db_type)


def _invalid_definition(flow: Flow, e: Exception) -> DbtExportError:
    """A definition the editor would never save (written through the API: a node without
    an id, a node or its data that is not an object, text that is not JSON): a reason in
    the plan and a 422 at the download, not a 500."""
    logger.warning("dbt export: the definition of the flow %s is not valid", flow.id, exc_info=True)
    detail = f"its definition is not valid ({type(e).__name__}: {str(e)[:120]})"
    return DbtExportError(f"the flow «{flow.name}» cannot be read: {detail}", "flow_resolve", flow=flow.name, detail=detail)


def _source_names(p: _Project, default: Callable[[Connection, str], str]) -> Callable[[Connection, str], str]:
    """The name of each source (connection, schema) in sources.yml: the one chosen in
    the dialog, else the default — with a suffix when two defaults collide (`Sales`
    and `sales` slug alike). Two sources may share a name only with no table in
    common: otherwise dbt refuses the project, and `source()` could not tell them apart."""
    pairs: dict[tuple[int, str], tuple[Connection, list[str]]] = {}
    for ds, conn, schema, table in p.tables.values():
        if table:
            tables = pairs.setdefault((conn.id, schema), (conn, []))[1]
            if table not in tables:
                tables.append(table)
    names: dict[tuple[int, str], str] = {}
    for (conn_id, schema) in pairs:
        choice = p.options.sources.get(source_key(conn_id, schema))
        if choice and choice.name:
            names[(conn_id, schema)] = choice.name
    used = set(names.values())
    for (conn_id, schema), (conn, _) in pairs.items():
        p.source_bases[(conn_id, schema)] = default(conn, schema)
        if (conn_id, schema) not in names:
            base = cand = default(conn, schema)
            n = 2
            while cand in used:
                cand, n = f"{base}_{n}", n + 1
            names[(conn_id, schema)] = cand
            used.add(cand)
    views: dict[tuple[str, str], tuple[int, str]] = {}
    for k, (conn, tables) in pairs.items():
        for t in tables:
            other_one = views.setdefault((names[k], t), k)
            if other_one != k:
                before = f"{pairs[other_one][0].name}.{other_one[1]}"
                raise DbtExportError(f"two sources are both named «{names[k]}» and both have a table «{t}» ({before}, {conn.name}.{k[1]})",
                                     "source_name_duplicate", name=names[k], table=t, sources=f"{before}, {conn.name}.{k[1]}")
    return lambda conn, schema: names[(conn.id, schema)]


def _macro_source(name: str, table: str) -> str:
    """`{{ source('<name>', '<table>') }}` that dbt reads with the exact names: a quote or
    a backslash in a table name ended the Jinja string, and dbt could not parse the model."""
    return "{{ source(%s, %s) }}" % (_jinja_string(name), _jinja_string(table))


def _jinja_string(s: str) -> str:
    """`s` as a Jinja expression that dbt reads back exactly. A plain name keeps its
    `'…'`; with a quote only, `"…"`. dbt's static parser takes a string literal as
    written, escapes included, so a name that needs an escape (a backslash, or both
    quotes) is written as pieces joined with `~`: the static parser leaves it to Jinja,
    which reads `'\\\\'` as one backslash."""
    if "\\" not in s and "'" not in s:
        return f"'{s}'"
    if "\\" not in s and '"' not in s:
        return f'"{s}"'
    pieces = [{"'": '"\'"', "\\": "'\\\\'"}.get(x, f"'{x}'") for x in re.split(r"(['\\\\])", s) if x]
    return " ~ ".join(pieces + ([] if len(pieces) > 1 else ["''"]))


def _quotable_sources(p: _Project, adapter: Callable[[Connection], str], with_schema: Callable[[Connection], bool]) -> None:
    """The schema (where the project uses it as it is) and the table of every source the
    project declares must be names the adapter can quote. A source the team's own
    project declares is theirs."""
    for _, conn, schema, table in p.tables.values():
        choice = p.options.sources.get(source_key(conn.id, schema))
        if not table or (choice and choice.declared):
            continue
        for name in ([schema] if with_schema(conn) else []) + [table]:
            _quotable(name, adapter(conn), "source")


def _sources_yaml(p: _Project, name_for: callable, database_for: callable) -> list[dict]:
    """sources.yml: one entry per (connection, schema), tables with columns and descriptions.
    The name is the one chosen in the dialog, if any; a source «declared already» in the
    team's project stays in the list (its name is needed) but the engine does not write
    it."""
    sources: dict[tuple, dict] = {}
    for key, (ds, conn, schema, table) in p.tables.items():
        if not table:
            continue
        choice = p.options.sources.get(source_key(conn.id, schema))
        s = sources.setdefault((conn.id, schema), {"name": name_for(conn, schema), "database": database_for(conn), "schema": schema,
                                                   "connection_id": conn.id, "key": source_key(conn.id, schema),
                                                   "connection": conn.name, "declared": bool(choice and choice.declared), "tables": []})
        if not any(t["name"] == table for t in s["tables"]):
            s["tables"].append({"name": table, "datasource_id": ds.id, "description": f"Datasource «{ds.name}»" + (f": {ds.description}" if ds.description else ""),
                                "columns": [{"name": c, "description": _descriptions(ds).get(c, "")} for c in _columns(ds)]})
    return list(sources.values())


_PG_SSLMODE = {"verify": "verify-full", "trust": "require"}


def _federated_tls_note(conn: Connection, reader: str) -> Optional[str]:
    """What the project does not carry of an encrypted connection read through federation:
    the profile names host, port, database and user only."""
    mode = db_tls.mode(conn.db_type, conn.extra)
    if mode not in ("verify", "trust"):
        return None
    how = "verifying its certificate" if mode == "verify" else "without verifying its certificate"
    if reader == "duckdb" and conn.db_type == "postgresql":
        env = f"`PGSSLMODE={_PG_SSLMODE[mode]}`" + (" with `PGSSLROOTCERT` naming the company authority's certificate"
                                                    if db_tls.engine_options(conn.db_type, conn.extra).get("ca_cert") else "")
        return (f"Tabularia reaches «{conn.name}» encrypted, {how}. DuckDB reads it through libpq: run dbt with {env} "
                "to do the same (the secret above does not say it).")
    if reader == "duckdb":
        return (f"Tabularia reaches «{conn.name}» encrypted, {how}: the DuckDB secret above does not say it, "
                "add the encryption to it as DuckDB's MySQL extension documents.")
    return (f"Tabularia reaches «{conn.name}» encrypted, {how}. ClickHouse reads it itself, through its "
            f"{conn.db_type} table engine: that encryption is the ClickHouse server's setting, not this project's.")


def _duckdb_payload(flow: Flow, p: _Project, conns: dict[int, Connection]) -> dict:
    attachments = {}
    for conn in conns.values():
        if conn.db_type not in _FEDERABLE:
            raise _not_federable(conn)
        note = _federated_tls_note(conn, "duckdb")
        if note:
            p.note.append(note)
        attachments[conn.id] = {
            "alias": f"db_{conn.id}", "db_type": conn.db_type, "pw_env": f"TABULARIA_DB_{conn.id}_PASSWORD",
            "conn": {"host": conn.host, "port": conn.port or _FEDERABLE[conn.db_type][0], "database": conn.database, "username": conn.username},
        }
    _quotable_sources(p, lambda c: "dbt-duckdb", lambda c: True)
    name = _source_names(p, lambda conn, schema: _slug(f"db_{conn.id}_{schema}"))
    sources = _sources_yaml(p, name, lambda conn: f"db_{conn.id}")
    source_map = {}
    for key, (ds, conn, schema, table) in p.tables.items():
        if table:
            source_map[key] = {"ref": _macro_source(name(conn, schema), table), "columns": _columns(ds), "types": _dtypes(ds), "label": table}
    return {
        "flow_name": flow.name, "flow_description": flow.description or "", "mode": "duckdb",
        "models": p.models, "seeds": p.seeds, "source_map": source_map,
        "attachments": list(attachments.values()), "sources": sources, "notes": p.note,
        "layout": p.layout(), "schema": p.options.schema_, "exported_by": p.exported_by,
    }


def _native_destinations(p: _Project, conn: Connection) -> None:
    """Where the database outputs of the exported flow land on the native target, whose
    profile is the SOURCE connection `conn`. An output Tabularia writes on `conn` keeps
    its real table (schema and alias; a one-part name in the schema Tabularia writes
    to). One written on ANOTHER connection is an ordinary model in the project's
    schema: dbt must never create or replace tables of the source warehouse that the
    flow does not write, and loading it into the other database is the data team's job.
    So is one materialized otherwise than Tabularia writes it (`table` or `view` over an
    append, `view` over a replace): dbt would rebuild the accumulated table with the last
    batch only, or drop it for a view."""
    for m in p.models:
        dest = p.destinations.get(m["name"])
        if dest is None:
            continue
        try:
            cid = int(dest.get("connection_id"))
        except (TypeError, ValueError):
            cid = None
        parts = [x.strip() for x in (dest.get("table") or "").split(".") if x.strip()]
        if cid == conn.id and parts:
            own = "incremental" if dest["mode"] == "append" else "table"
            if m["materialized"] != own:
                p.note.append(f"The model `{m['name']}` is the output table `{dest.get('table')}` ({dest['mode']}) of the flow, materialized "
                              f"as `{m['materialized']}`: dbt builds it in the project's schema, so that it never replaces the table "
                              "Tabularia writes.")
                continue
            schema, alias = (parts[-2] if len(parts) >= 2 else _default_schema(conn)), parts[-1]
            if conn.db_type == "postgresql":
                schema, alias = _as_postgres(schema), _as_postgres(alias)
                if own == "table" and not _rebuildable(alias):
                    p.note.append(f"The model `{m['name']}` is the output table `{dest.get('table')}` of the flow, a name dbt-postgres cannot "
                                  "rebuild: it cuts the names of its temporary tables (`__dbt_tmp`, `__dbt_backup`) to 63 characters, "
                                  "Postgres cuts names to 63 bytes, and with accented letters they collide. dbt builds it in the "
                                  "project's schema.")
                    continue
            _quotable(schema, _native_adapter(conn), "schema")
            _quotable(alias, _native_adapter(conn), "relation")
            m["schema"], m["alias"] = schema, alias
            if len(parts) == 1:
                p.without_schema_of(conn, parts[-1])
        elif cid != conn.id:
            other_one = p.session.get(Connection, cid) if cid is not None else None
            where = f"«{other_one.name}»" if other_one else "another connection"
            p.note.append(f"The model `{m['name']}` is the output table `{dest.get('table')}` that Tabularia writes on {where}, not on the "
                          f"warehouse dbt runs on: dbt builds it in the project's schema, and loading it into {where} is the data team's job.")


def _native_adapter(conn: Connection) -> str:
    return "dbt-clickhouse" if conn.db_type == "clickhouse" else "dbt-postgres"


def _native_payload(flow: Flow, p: _Project, conns: dict[int, Connection]) -> dict:
    for c in conns.values():
        if c.db_type not in _READABLE:
            raise _not_exportable(c)   # before «one connection only»: that would be no way out either
    if len(conns) > 1:
        raise DbtExportError(
            "the native export requires all sources to be on the SAME connection "
            "(a single warehouse). This flow uses more than one — use the «federated» export.",
            "native_one_connection",
        )
    if not conns:
        raise DbtExportError("the native export needs at least one database source: this flow reads only files", "native_needs_database")
    conn = next(iter(conns.values()))
    if conn.db_type not in _NATIVE:
        raise DbtExportError(f"no native dbt adapter for '{conn.db_type}'", "no_native_adapter", db_type=conn.db_type)
    _quotable_sources(p, _native_adapter, lambda c: True)
    _native_destinations(p, conn)
    name = _source_names(p, lambda c, schema: _slug(f"src_{schema}"))
    sources = _sources_yaml(p, name, lambda c: c.database)
    source_map = {}
    for i, (key, (ds, c, schema, table)) in enumerate(p.tables.items()):
        if table:
            source_map[key] = {"ident": f"__s_{i}", "macro": _macro_source(name(c, schema), table), "columns": _columns(ds), "types": _dtypes(ds), "label": table}
    native = {
        "db_type": conn.db_type, "pw_env": f"TABULARIA_DB_{conn.id}_PASSWORD", "target_schema": p.options.schema_ or "dbt_tabularia",
        "conn": {"host": conn.host, "port": conn.port or db_tls.default_port(conn.db_type, conn.extra, _PORT[conn.db_type]),
                 "database": conn.database, "username": conn.username,
                 # the encryption Tabularia uses, into the profile (absent: saved before the choice)
                 **db_tls.engine_options(conn.db_type, conn.extra)},
    }
    return {
        "flow_name": flow.name, "flow_description": flow.description or "", "mode": "native",
        "models": p.models, "seeds": p.seeds, "source_map": source_map, "native": native, "sources": sources, "notes": p.note,
        "layout": p.layout(), "exported_by": p.exported_by,
    }


def _clickhouse_payload(flow: Flow, p: _Project, conns: dict[int, Connection]) -> dict:
    """dbt-clickhouse on the customer's ClickHouse. The sources may sit on several
    connections: ClickHouse reads Postgres/MySQL live with one federated database per
    (connection, schema). The engine decides those databases' names, the refusals
    (another ClickHouse, a type ClickHouse does not read) and the queries' translation,
    since it knows the ClickHouse it runs on. What ClickHouse cannot read at all (Oracle, SQL
    Server, Trino…) is refused here already, so the plan disables the target — and says
    when declaring those sources in the team's own project would make it work."""
    unreadable = [(c, schema, table) for _, c, schema, table in p.tables.values() if c.db_type not in _CLICKHOUSE_READS]
    for c, _, table in unreadable:
        if not table:
            raise _not_exportable(c)   # a SQL query on it: nothing a project can declare
    # a source the team's own project declares (folder package) is theirs to read: the engine skips it too
    missing = [c for c, schema, _ in unreadable if not (p.options.sources.get(source_key(c.id, schema)) or SourceOption()).declared]
    if missing:
        c = missing[0]
        e = DbtExportError(f"the connection «{c.name}» is {c.db_type}: ClickHouse can read it only if it is PostgreSQL, MySQL or MariaDB",
                           "clickhouse_cannot_read", connection=c.name, db_type=c.db_type)
        e.to_declare = tuple(dict.fromkeys(source_key(c.id, schema) for c, schema, _ in unreadable))
        raise e
    # the schema of a Postgres/MySQL source becomes a database the engine names; a ClickHouse one is used as it is
    _quotable_sources(p, lambda c: "dbt-clickhouse", lambda c: c.db_type == "clickhouse")
    name = _source_names(p, lambda c, schema: _slug(f"db_{c.id}_{schema}"))
    sources = _sources_yaml(p, name, lambda c: None)
    source_map = {}
    for i, (key, (ds, c, schema, table)) in enumerate(p.tables.items()):
        if table:
            source_map[key] = {"ident": f"__s_{i}", "macro": _macro_source(name(c, schema), table),
                               "columns": _columns(ds), "types": _dtypes(ds), "label": table}
    connections = [{
        "id": c.id, "name": c.name, "db_type": c.db_type, "host": c.host, "port": c.port or _PORT.get(c.db_type),
        "database": c.database, "username": c.username, "pw_env": f"TABULARIA_DB_{c.id}_PASSWORD",
    } for c in conns.values()]
    for c in conns.values():
        note = _federated_tls_note(c, "clickhouse") if c.db_type != "clickhouse" else None
        if note:
            p.note.append(note)
    return {
        "flow_name": flow.name, "flow_description": flow.description or "", "mode": "clickhouse",
        "models": p.models, "seeds": p.seeds, "source_map": source_map, "sources": sources, "notes": p.note,
        "clickhouse": {"connections": connections, "target_schema": p.options.schema_ or "dbt_tabularia"},
        "layout": p.layout(), "exported_by": p.exported_by,
    }
