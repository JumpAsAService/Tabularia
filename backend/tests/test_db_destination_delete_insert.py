"""«Delete and insert» on the database destinations, without a database: the key is checked,
and each dialect stages the new rows, deletes the held rows of their keys NULL-safely and
inserts from the staging, all in the one transaction it already had (docs/specs/delete-insert.md).

The statements of MySQL, SQL Server, Oracle and Trino are checked as text here; PostgreSQL and
ClickHouse are run for real in their own files (test_db_destination_postgresql.py and
test_db_destination_clickhouse.py)."""
import pyarrow as pa
import pytest

import app.ingest.db_destination as mod
from app.ingest.db_destination import DbDestinationError, DbDestinationSpec, _key_columns, _qualified_table
from app.ingest.db_source import DbConnectionSpec

SCHEMA = pa.schema([pa.field("id", pa.int64()), pa.field("region", pa.string()), pa.field("amount", pa.float64())])
BATCH = pa.record_batch([pa.array([1, 2, 2]), pa.array(["n", None, None]), pa.array([1.0, 2.0, 3.0])], schema=SCHEMA)


def _conn(db_type, db_schema=""):
    return DbConnectionSpec(db_type=db_type, host="h", username="u", password="p", database="d", db_schema=db_schema)


def _di(keys):
    return DbDestinationSpec(table="sales", mode="delete_insert", keys=keys)


# ── the key ─────────────────────────────────────────────────────────────────────────────────
def test_the_key_is_only_read_with_delete_insert():
    assert _key_columns(DbDestinationSpec(table="t", mode="append", keys=["id"]), SCHEMA) == []
    assert _key_columns(DbDestinationSpec(table="t", mode="replace", keys=["id"]), SCHEMA) == []
    assert _key_columns(_di([" id ", "region"]), SCHEMA) == ["id", "region"]


@pytest.mark.parametrize("keys, said", [
    ([], "needs the key's columns"),
    (["", "  "], "needs the key's columns"),
    (["id", "id"], "names id more than once"),
    (["id", "nope"], "nope are not columns of the output"),
    (["amount"], "amount cannot be part of a key"),
    ([f"c{i}" for i in range(21)], "at most 20 columns"),
])
def test_a_key_that_cannot_be_is_refused_with_a_sentence(keys, said):
    with pytest.raises(DbDestinationError, match=said):
        _key_columns(_di(keys), SCHEMA)


def test_a_list_column_is_no_key():
    schema = pa.schema([pa.field("tags", pa.list_(pa.string()))])
    with pytest.raises(DbDestinationError, match="tags cannot be part of a key"):
        _key_columns(_di(["tags"]), schema)


def test_the_null_safe_match_of_each_dialect():
    assert mod._null_safe("mysql", "t.a", "s.a") == "t.a <=> s.a"
    assert mod._null_safe("mariadb", "t.a", "s.a") == "t.a <=> s.a"
    assert mod._null_safe("postgresql", "t.a", "s.a") == "t.a IS NOT DISTINCT FROM s.a"
    assert mod._null_safe("trino", "t.a", "s.a") == "t.a IS NOT DISTINCT FROM s.a"
    for db in ("oracle", "sqlserver"):
        assert mod._null_safe(db, "t.a", "s.a") == "(t.a = s.a OR (t.a IS NULL AND s.a IS NULL))"


# ── a recording connection, one per dialect's driver ───────────────────────────────────────
class _Cursor:
    def __init__(self, log, answers):
        self.log, self.answers, self.rowcount = log, answers, -1

    def __enter__(self): return self
    def __exit__(self, *a): return False

    def execute(self, sql, *a):
        self.log.append(sql)
        self.rowcount = 4 if str(sql).lstrip().upper().startswith("DELETE") else -1

    def executemany(self, sql, rows): self.log.append(("many", sql, len(rows)))
    def setinputsizes(self, *a): pass

    def fetchone(self):
        sql = self.log[-1]
        if "HAVING COUNT(*) > 1" in sql:
            return (1,)
        return self.answers.get("fetchone", (None,))

    def fetchall(self):
        sql = self.log[-1] if self.log else ""
        if "HAVING COUNT(*) > 1" in str(sql):
            return [(1,)]
        return self.answers.get("fetchall", [])


class _Conn:
    def __init__(self, log, answers=None):
        self.log, self.answers, self.autocommit, self.transaction_in_progress = log, answers or {}, True, True
        self._cur = _Cursor(log, self.answers)

    def cursor(self): return self._cur
    def commit(self): self.log.append("COMMIT")
    def rollback(self): self.log.append("ROLLBACK")
    def close(self): pass
    def __enter__(self): return self
    def __exit__(self, *a): return False


def _statements(log):
    return [e if isinstance(e, str) else e[1] for e in log if e not in ("COMMIT", "ROLLBACK")]


def _index(log, start):
    return next(i for i, e in enumerate(log) if isinstance(e, str) and e.startswith(start))


def test_mysql_stages_deletes_null_safely_and_inserts_in_one_transaction(monkeypatch):
    log: list = []
    monkeypatch.setattr(mod, "_mysql_connect", lambda conn, **kw: _Conn(log))
    conn = _conn("mysql")
    qualified, parts = _qualified_table(conn, "sales")
    report: dict = {}
    rows = mod._write_mysql(conn, _di(["id", "region"]), qualified, parts, SCHEMA, iter([BATCH]), report=report)

    assert rows == 3
    staging = log[1].split("`")[1]
    # the table's own columns, types and collations: a copy of none of its rows
    assert log[1] == f"CREATE TEMPORARY TABLE `{staging}` SELECT `id`, `region`, `amount` FROM `sales` LIMIT 0"
    assert log[2] == ("many", f"INSERT INTO `{staging}` (`id`, `region`, `amount`) VALUES (%s, %s, %s)", 3)
    assert log[3] == (f"DELETE t FROM `sales` AS t JOIN `{staging}` AS s ON t.`id` <=> s.`id` AND t.`region` <=> s.`region`")
    assert log[5] == f"INSERT INTO `sales` (`id`, `region`, `amount`) SELECT `id`, `region`, `amount` FROM `{staging}`"
    # no DROP inside the transaction (refused with GTIDs): it goes with the connection
    assert not any(str(e).startswith("DROP") for e in log)
    assert log[-1] == "COMMIT" and log.count("COMMIT") == 1
    assert report == {"keys": ["id", "region"], "rows_deleted": 4, "duplicate_keys": 1}


def test_mysql_append_and_replace_write_straight_into_the_table(monkeypatch):
    for mode in ("append", "replace"):
        log: list = []
        monkeypatch.setattr(mod, "_mysql_connect", lambda conn, **kw: _Conn(log))
        conn = _conn("mysql")
        qualified, parts = _qualified_table(conn, "sales")
        mod._write_mysql(conn, DbDestinationSpec(table="sales", mode=mode, keys=["id"]), qualified, parts, SCHEMA, iter([BATCH]))
        assert not any("TEMPORARY" in s for s in _statements(log))


def test_a_bad_key_stops_before_connecting(monkeypatch):
    def connect(*a, **kw):
        raise AssertionError("connected")

    monkeypatch.setattr(mod, "_mysql_connect", connect)
    conn = _conn("mysql")
    qualified, parts = _qualified_table(conn, "sales")
    with pytest.raises(DbDestinationError, match="needs the key's columns"):
        mod._write_mysql(conn, _di([]), qualified, parts, SCHEMA, iter([BATCH]))


def test_sqlserver_stages_in_a_local_temporary_table_with_the_databases_collation(monkeypatch):
    log: list = []
    monkeypatch.setattr(mod, "_sqlserver_connect", lambda conn: _Conn(log, {"fetchone": (7,)}))
    conn = _conn("sqlserver", "dbo")
    qualified, parts = _qualified_table(conn, "sales")
    report: dict = {}
    mod._write_sqlserver(conn, _di(["region"]), qualified, parts, SCHEMA, iter([BATCH]), report=report)

    created = next(s for s in _statements(log) if s.startswith("SELECT TOP 0"))
    staging = created.split(" INTO ")[1].split()[0]
    assert staging.startswith("#tabularia_stg_") and not staging.startswith("##")  # this session's alone
    # the table's own columns, types and collations
    assert created == f"SELECT TOP 0 [id], [region], [amount] INTO {staging} FROM [dbo].[sales]"
    delete = next(s for s in _statements(log) if s.startswith("DELETE"))
    assert delete == (f"DELETE t FROM [dbo].[sales] AS t WHERE EXISTS (SELECT 1 FROM {staging} AS s WHERE "
                      "(t.[region] = s.[region] OR (t.[region] IS NULL AND s.[region] IS NULL)))")
    statements = _statements(log)
    assert statements.index(delete) < statements.index(f"INSERT INTO [dbo].[sales] ([id], [region], [amount]) SELECT [id], [region], [amount] FROM {staging}")
    assert log[-1] == "COMMIT" and report["duplicate_keys"] == 1 and report["rows_deleted"] == 4


def test_oracle_stages_in_a_table_next_to_the_target_and_drops_it(monkeypatch):
    pytest.importorskip("oracledb")  # the writer imports the driver (it is in the image)
    log: list = []
    monkeypatch.setattr(mod, "_oracle_connect", lambda conn: _Conn(log))
    monkeypatch.setattr(mod, "_oracle_existing_columns", lambda cur, parts: ["ID", "REGION", "AMOUNT"])
    conn = _conn("oracle", "SALESAPP")
    qualified, parts = _qualified_table(conn, "sales")
    mod._write_oracle(conn, _di(["id"]), qualified, parts, SCHEMA, iter([BATCH]))

    statements = _statements(log)
    created = next(s for s in statements if s.startswith("CREATE TABLE"))
    staging = created.split()[2]
    # in the user's own schema (no grant on the target's needed), with the table's own types and names
    assert staging.startswith('"TAB_STG_') and "." not in staging
    assert created.endswith(' AS SELECT "ID", "REGION", "AMOUNT" FROM "SALESAPP"."SALES" WHERE 1 = 0')
    assert (f'DELETE FROM "SALESAPP"."SALES" t WHERE EXISTS (SELECT 1 FROM {staging} s WHERE '
            '(t."ID" = s."ID" OR (t."ID" IS NULL AND s."ID" IS NULL)))') in statements
    assert statements[-1] == f"DROP TABLE {staging} PURGE"
    assert log.index("COMMIT") < len(log) - 1  # the staging goes after the data's commit


def test_oracle_drops_the_staging_after_a_failure(monkeypatch):
    pytest.importorskip("oracledb")
    log: list = []
    conn_obj = _Conn(log)

    def boom(sql, rows):
        raise RuntimeError("ORA-01438")

    conn_obj._cur.executemany = boom
    monkeypatch.setattr(mod, "_oracle_connect", lambda conn: conn_obj)
    monkeypatch.setattr(mod, "_oracle_existing_columns", lambda cur, parts: ["ID", "REGION", "AMOUNT"])
    conn = _conn("oracle")
    qualified, parts = _qualified_table(conn, "sales")
    with pytest.raises(RuntimeError):
        mod._write_oracle(conn, _di(["id"]), qualified, parts, SCHEMA, iter([BATCH]))
    assert "ROLLBACK" in log and log[-1].startswith("DROP TABLE") and log[-1].endswith(" PURGE")


def _trino(monkeypatch, conn_obj):
    monkeypatch.setattr(mod, "_trino_connect", lambda conn, **kw: (kw == {} or pytest.fail(f"options {kw}")) and conn_obj)


@pytest.mark.parametrize("mode, between", [
    ("append", []),
    ("replace", ['DELETE FROM "lake"."sales"']),
])
def test_trino_writes_in_autocommit_through_a_staging_table(monkeypatch, mode, between):
    """Iceberg and Delta Lake write only in autocommit: no transaction is asked for, the rows go
    into a staging table first and reach the table in one INSERT … SELECT."""
    log: list = []
    _trino(monkeypatch, _Conn(log))
    conn = _conn("trino", "lake")
    qualified, parts = _qualified_table(conn, "sales")
    mod._write_trino(conn, DbDestinationSpec(table="sales", mode=mode), qualified, parts, SCHEMA, iter([BATCH]))
    statements = _statements(log)
    staging = next(s for s in statements if "__tab_stg_" in s and s.startswith("CREATE")).split()[2]
    load = [s for s in statements if s.startswith("INSERT INTO")]
    assert load[0].startswith(f"INSERT INTO {staging} ") and load[-1].startswith(f'INSERT INTO "lake"."sales" ')
    middle = statements[statements.index(load[-2]) + 1: statements.index(load[-1])]
    assert middle == between
    assert statements[-1] == f"DROP TABLE IF EXISTS {staging}"
    assert "COMMIT" not in log and "ROLLBACK" not in log


def test_trino_deletes_by_the_tables_own_name_and_drops_the_staging(monkeypatch):
    log: list = []
    _trino(monkeypatch, _Conn(log))
    conn = _conn("trino", "lake")
    qualified, parts = _qualified_table(conn, "sales")
    mod._write_trino(conn, _di(["id", "region"]), qualified, parts, SCHEMA, iter([BATCH]))

    statements = _statements(log)
    staging = next(s for s in statements if "__tab_stg_" in s and s.startswith("CREATE")).split()[2]
    assert staging.startswith('"lake"."sales__tab_stg_')
    assert (f'DELETE FROM "lake"."sales" WHERE EXISTS (SELECT 1 FROM {staging} AS tabularia_stg WHERE '
            '"sales"."id" IS NOT DISTINCT FROM tabularia_stg."id" AND "sales"."region" IS NOT DISTINCT FROM tabularia_stg."region")') in statements
    assert f'CREATE TABLE {staging} AS SELECT "id", "region", "amount" FROM "lake"."sales" WITH NO DATA' in statements
    assert any(s.startswith(f"INSERT INTO {staging} ") for s in statements)
    assert statements[-1] == f"DROP TABLE IF EXISTS {staging}"


def test_trino_says_when_the_connector_does_not_delete(monkeypatch):
    log: list = []
    conn_obj = _Conn(log)
    real = conn_obj._cur.execute

    def execute(sql, *a):
        real(sql, *a)
        if sql.startswith("DELETE"):
            raise RuntimeError("This connector does not support modifying table rows (DELETE)")

    conn_obj._cur.execute = execute
    _trino(monkeypatch, conn_obj)
    conn = _conn("trino", "hive")
    qualified, parts = _qualified_table(conn, "sales")
    with pytest.raises(DbDestinationError, match="does not delete rows"):
        mod._write_trino(conn, _di(["id"]), qualified, parts, SCHEMA, iter([BATCH]))
    assert _statements(log)[-1].startswith("DROP TABLE IF EXISTS")


def test_trino_says_the_keys_are_deleted_when_the_insert_fails_after_them(monkeypatch):
    log: list = []
    conn_obj = _Conn(log)
    real = conn_obj._cur.execute

    def execute(sql, *a):
        real(sql, *a)
        if sql.startswith('INSERT INTO "hive"."sales"'):
            raise RuntimeError("Query exceeded per-node memory limit")

    conn_obj._cur.execute = execute
    _trino(monkeypatch, conn_obj)
    conn = _conn("trino", "hive")
    qualified, parts = _qualified_table(conn, "sales")
    with pytest.raises(DbDestinationError, match="keys that arrived were deleted.*Run the flow again"):
        mod._write_trino(conn, _di(["id"]), qualified, parts, SCHEMA, iter([BATCH]))
    assert _statements(log)[-1].startswith("DROP TABLE IF EXISTS")


def test_the_post_sql_sentence_of_a_delete_insert_says_running_again_is_safe():
    said = mod._post_sql_failed(3, "t", "delete_insert", "boom")
    assert "deletes and inserts the same keys again, so it is safe" in said


class _ChResult:
    def __init__(self, rows): self.result_rows = rows


class _ChClient:
    """ClickHouse's client, for the one thing a real server cannot be made to do on cue: fail
    between the DELETE and the INSERT."""
    def __init__(self, log): self.log = log

    def query(self, sql, parameters=None):
        if "system.columns" in sql:
            return _ChResult([("id",), ("region",), ("amount",)])
        if "system.tables" in sql:
            return _ChResult([("MergeTree",)])
        return _ChResult([(0,)])

    def insert_arrow(self, table, data): self.log.append(("insert_arrow", table))

    def command(self, sql, settings=None):
        self.log.append(sql)
        if sql.startswith("INSERT INTO `sales`"):
            raise RuntimeError("Code: 241. Memory limit exceeded")


def test_clickhouse_says_the_keys_are_deleted_and_running_again_puts_it_right():
    log: list = []
    conn = _conn("clickhouse")
    qualified, parts = _qualified_table(conn, "sales")
    with pytest.raises(DbDestinationError, match="were deleted from `sales`, but the new rows could not be inserted.*Run the flow again"):
        mod._write_clickhouse_with(_ChClient(log), conn, _di(["id", "region"]), qualified, parts, SCHEMA, iter([BATCH]))
    delete = next(s for s in log if isinstance(s, str) and s.startswith("DELETE"))
    assert "(isNull(`id`), assumeNotNull(`id`), isNull(`region`), assumeNotNull(`region`)) IN (SELECT" in delete
    assert log[-1].startswith("DROP TABLE IF EXISTS `sales__tab_stg_")  # the staging goes all the same
