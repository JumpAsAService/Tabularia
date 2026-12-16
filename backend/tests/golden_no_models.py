"""What a report and a dashboard that use NO semantic model give, written as one JSON document.

The owner's rule is that a report or a dashboard over ordinary datasets stays exactly as it was in release 1.5.3. This module
makes the document that pins it: the tiles of a dashboard (KPI, charts, a table with its totals and its group footers, a matrix,
a click between tiles, a parameter, on both ways of computing), the model of a report and the file it renders (the PDF's hash,
the Excel sheet's formulas) and the body of a Pushmail email. It uses nothing that came after 1.5.3, so the SAME file runs on the
release and on HEAD:

    cd backend && python -m tests.golden_no_models ../tests-out.json

`tests/fixtures/no_models_golden.json` was written with it from the code of 6a32e79b (release 1.5.3);
tests/test_no_models_golden.py compares HEAD with it. A difference there is a change of what people who do not use the
models see: look at it, and do not update the file to make the test pass.
"""
from __future__ import annotations

import copy
import hashlib
import json
import re
import tempfile
import threading
import zipfile
from contextlib import contextmanager
from datetime import datetime, timezone
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from typing import Any

from tests import report_samples as samples

NOW = datetime(2026, 10, 31, 12, 0, tzinfo=timezone.utc)
TARGETS = [{"region": r, "target": 1000.0 * (i + 1)} for i, r in enumerate(samples.REGIONS)]
TARGET_COLUMNS = [{"name": "region", "type": "String"}, {"name": "target", "type": "Float64"}]


# ── a dashboard over two plain datasets ─────────────────────────────────────────────────────────────
def _item(tile_id: str, type_: str, y: int, **props) -> dict:
    return {"id": tile_id, "type": type_, "x": 0, "y": y, "w": 100, "h": 10, **props}


def dashboard_definition() -> dict:
    items = [
        _item("kpi", "kpi", 0, dataset="orders", value="SUM([amount])", format="#,##0.00", label="Revenue",
              compare="SUM([amount]) * 0.8", sparkline={"category": "MONTH([day])", "value": "SUM([amount])"}),
        _item("count", "kpi", 11, dataset="orders", value="COUNT()"),
        _item("param", "kpi", 22, dataset="orders", value='SUM(IF([region] = PARAM("region"), [amount], 0))'),
        _item("bars", "chart", 33, dataset="orders", kind="column", category="[region]",
              series=[{"value": "SUM([amount])", "name": "Amount"}], options={"format": "#,##0"}),
        _item("lines", "chart", 44, dataset="orders", kind="line", category="MONTH([day])", split_by="[region]",
              series=[{"value": "SUM([double])", "name": "Double"}]),
        _item("targets", "chart", 55, dataset="targets", kind="bar", category="[region]",
              series=[{"value": "SUM([target])", "name": "Target"}]),
        _item("target_kpi", "kpi", 66, dataset="targets", value="SUM([target])"),
        _item("grouped", "table", 77, dataset="orders",
              columns=[{"header": "Order", "value": "[order]"},
                       {"header": "Qty", "value": "[qty]", "total": "SUM([qty])", "format": "0"},
                       {"header": "Amount", "value": "[amount]", "total": "SUM([amount])", "format": "#,##0.00"}],
              groups=[{"by": "[region]", "page_break": "between"}, {"by": "[product]"}],
              grand_total=True, zebra=True, sort=[{"by": "[order]"}], interactive={"sort": True, "toggle": True}),
        _item("plain", "table", 88, dataset="orders",
              columns=[{"header": "Order", "value": "[order]"}, {"header": "Amount", "value": "[amount]", "total": "SUM([amount])"}],
              grand_total=True),
        _item("matrix", "table", 99, dataset="orders", columns=[{"header": "Region"}], groups=[{"by": "[region]"}], grand_total=True,
              matrix={"columns_by": "[product]", "value": "SUM([amount])", "format": "0.00"}),
        _item("text", "text", 110, dataset="orders", value='="Rows: " & COUNT()'),
        _item("broken", "kpi", 121, dataset="orders", value="SUM([nope])", label="Margin"),
    ]
    return {"v": 1, "locale": "en", "timezone": "UTC", "page": {"size": {"w": 2000, "h": 2000}, "margins": [0, 0, 0, 0]},
            "parameters": [{"name": "region", "type": "text"}],
            "datasets": [{"name": "orders", "source": {"kind": "sql", "sql": "SELECT 1"},
                          "calculated": [{"name": "double", "expr": "[amount] * 2"}]},
                         {"name": "targets", "source": {"kind": "sql", "sql": "SELECT 2"}}],
            "sections": {"body": {"items": items}}}


def _round(node: Any) -> Any:
    """Floats to 12 significant digits: the last digits of a sum belong to the library that made it, not to Tabularia."""
    if isinstance(node, float):
        return float(f"{node:.12g}")
    if isinstance(node, list):
        return [_round(v) for v in node]
    if isinstance(node, dict):
        return {k: _round(v) for k, v in node.items()}
    return node


def _clean(node: Any) -> Any:
    return _round(json.loads(json.dumps(node, default=str, sort_keys=True)))


def pdf_text(path: Path) -> str | None:
    """The words of a PDF as pdftotext reads them (None where it is not installed): a difference of the hash says where."""
    import shutil
    import subprocess

    if not shutil.which("pdftotext"):
        return None
    return subprocess.run(["pdftotext", "-layout", str(path), "-"], capture_output=True, text=True, check=True).stdout


def dashboard_tiles() -> dict:
    from app.reports import frames, tiles

    out: dict = {}
    scenarios = {
        "plain": dict(),
        "parameter": dict(params={"region": "Sud"}),
        "click_on_a_chart": dict(clicks=[{"tile": "bars", "values": ["Nord-Est", "Sud"]}]),
        "click_on_a_group_row": dict(clicks=[{"tile": "grouped", "on": "rows", "values": ["Centro"]}]),
        "click_and_parameter": dict(params={"region": "Centro"}, clicks=[{"tile": "bars", "values": ["Centro"]}]),
        "second_page": dict(pages={"grouped": 1, "plain": 2}),
        "last_page": dict(pages={"grouped": 7, "plain": 6}),  # where the grand totals are
        "collapsed_and_sorted": dict(state={"items": {"grouped": {"collapsed": [["Sud"]]}, "plain": {"sort": {"column": 1, "dir": "desc"}}}}),
    }
    datasets = {"orders": {"rows": samples.orders(300), "columns": samples.COLUMNS},
                "targets": {"rows": TARGETS, "columns": TARGET_COLUMNS}}
    for way, columns in (("interpreter", False), ("columns", None)):
        previous, frames.COLUMNS = frames.COLUMNS, columns
        try:
            for name, kw in scenarios.items():
                out[f"{way}/{name}"] = _clean(tiles.compute(dashboard_definition(), copy.deepcopy(datasets), now=NOW, **kw))
        finally:
            frames.COLUMNS = previous
    return out


# ── a report ─────────────────────────────────────────────────────────────────────────────────────────
def report_with_matrix() -> dict:
    """The sample report with, besides its detail, a table with group footers and totals and a matrix."""
    d = samples.definition()
    items = d["sections"]["body"]["items"]
    y = max(it["y"] + it["h"] for it in items) + 4
    items.append({"id": "footers", "type": "table", "dataset": "orders", "x": 0, "y": y, "w": 186, "h": 30,
                  "columns": [{"header": "Product", "value": "[product]"},
                              {"header": "Qty", "value": "[qty]", "total": "SUM([qty])", "format": "#,##0"},
                              {"header": "Amount", "value": "[amount]", "total": "SUM([amount])", "format": "#,##0.00"}],
                  "groups": [{"by": "[region]", "label": '="Region: " & [region]'}], "grand_total": True})
    items.append({"id": "matrix", "type": "table", "dataset": "orders", "x": 0, "y": y + 34, "w": 186, "h": 30,
                  "columns": [{"header": "Region"}], "groups": [{"by": "[region]"}], "grand_total": True,
                  "matrix": {"columns_by": "[product]", "value": "SUM([qty])", "format": "#,##0"}})
    return d


@contextmanager
def chart_service():
    """A chart service that answers every chart with a rectangle of its size."""
    class Handler(BaseHTTPRequestHandler):
        def do_POST(self):  # noqa: N802
            spec = json.loads(self.rfile.read(int(self.headers["content-length"])))
            w, h = spec["width"], spec["height"]
            body = (f'<svg xmlns="http://www.w3.org/2000/svg" width="{w}" height="{h}" viewBox="0 0 {w} {h}">'
                    f'<rect x="0" y="0" width="{w}" height="{h}" fill="#3b5bdb"/></svg>').encode()
            self.send_response(200)
            self.send_header("content-type", "image/svg+xml")
            self.send_header("content-length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def log_message(self, *args):
            pass

    server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    try:
        yield f"http://127.0.0.1:{server.server_address[1]}"
    finally:
        server.shutdown()


def _model_doc(definition: dict, interactive: bool = False) -> Any:
    from app.reports import data as rdata
    from app.reports import definition as rd
    from app.reports import expressions as ex
    from app.reports import formats, model as rmodel
    from app.core import placeholders as ph
    from app.reports.data import DataSet

    r = rd.load(copy.deepcopy(definition))
    tz = ph.zone(r.timezone)
    now = NOW.astimezone(tz)
    pctx = ph.Context(now=now, tz=tz)
    values = rdata.parameters(r, {"since": "2026-01-01"}, pctx)
    ctx = ex.Context(loc=formats.locale(r.locale), now=now, params=values, ph_context=pctx)
    rows = samples.orders(300)
    data = {d.name: DataSet(d.name, {c["name"]: c["type"] for c in samples.COLUMNS}, [dict(x) for x in rows]) for d in r.datasets}
    rdata.add_calculated(r, data, ctx, ex.Evaluator())
    ctx.datasets = {n: d.rows for n, d in data.items()}
    m = rmodel.build(r, data, values, ctx, state=None, title="Vendite", interactive=interactive)
    return _clean(m.doc)


def reports(url: str) -> dict:
    from app.reports import render

    out: dict = {}
    for name, definition in (("sample", samples.definition()), ("matrix_and_footers", report_with_matrix())):
        entry: dict = {"model": _model_doc(definition), "model_on_screen": _model_doc(definition, interactive=True)}
        with tempfile.TemporaryDirectory() as tmp:
            limits = render.Limits(chart_url=url)
            pdf = render.render(copy.deepcopy(definition), samples.datasets(300), {}, "pdf", Path(tmp) / "pdf", title="Vendite",
                                limits=limits, now=NOW)
            entry["pdf_sha256"], entry["pdf_pages"], entry["pdf_warnings"] = hashlib.sha256(pdf.path.read_bytes()).hexdigest(), pdf.pages, pdf.warnings
            entry["pdf_text"] = pdf_text(pdf.path)
            xlsx = render.render(copy.deepcopy(definition), samples.datasets(300), {}, "xlsx", Path(tmp) / "xlsx", title="Vendite",
                                 limits=limits, now=NOW)
            z = zipfile.ZipFile(xlsx.path)
            book = z.read("xl/workbook.xml").decode()
            sheets = {n: z.read(n).decode() for n in z.namelist() if n.startswith("xl/worksheets/sheet")}
            entry["xlsx"] = {
                "sheet_names": re.findall(r'<sheet name="([^"]+)"', book),
                "formulas": {n: re.findall(r"<f>([^<]+)</f>", s) for n, s in sorted(sheets.items())},
                "sheets_sha256": {n: hashlib.sha256(s.encode()).hexdigest() for n, s in sorted(sheets.items())},
            }
        out[name] = entry
    return out


# ── datasets read as the engine reads them, the choices of a parameter ────────────────────────────────
def dashboard_read() -> dict:
    """The same dashboard over datasets that are READ (`rdata.read_dataset`): a datasource's parquet on Polars, a sql node on
    DuckDB, the rows of a second one given as they are; with a click between the two."""
    import os

    import polars as pl

    from app import engine as engines
    from app.engine.base import DataSource
    from app.engine.cache import StepCache
    from app.engine.duckdb_engine import DuckDBEngine
    from app.engine.polars_engine import PolarsEngine
    from app.reports import tiles
    from tests.fakes import FakeRedis, FakeStorage

    storage = FakeStorage()
    fd, path = tempfile.mkstemp(suffix=".parquet")
    os.close(fd)
    pl.DataFrame(samples.orders(120)).write_parquet(path)
    storage.upload_file(path, "data-prep", "datasets/golden_orders.parquet")
    os.unlink(path)
    made = {"polars": PolarsEngine(storage=storage, cache=StepCache(storage, redis_client=FakeRedis())),
            "duckdb": DuckDBEngine(storage=storage, cache=StepCache(storage, redis_client=FakeRedis()))}
    original, out = engines.get_engine, {}
    engines.get_engine = lambda name: made[name]
    try:
        for name, operations in (("polars", [{"type": "filter", "params": {"column": "qty", "operator": "gt", "value": 10}}]),
                                 ("duckdb", [{"type": "sql", "params": {"query": "SELECT * FROM self WHERE amount > 0"}}]),
                                 ("polars-as-is", [])):
            spec = {"bucket": "data-prep", "input_key": "datasets/golden_orders.parquet", "operations": operations,
                    "engine": name.split("-")[0]}
            datasets = {"orders": spec, "targets": {"rows": TARGETS, "columns": TARGET_COLUMNS}}
            for scenario, kw in (("plain", {}), ("click", {"clicks": [{"tile": "bars", "values": ["Sud"]}]})):
                out[f"{name}/{scenario}"] = _clean(tiles.compute(dashboard_definition(), copy.deepcopy(datasets), now=NOW, **kw))
        # a dataset over its cap says so in its tiles, and the others work
        capped = {"orders": {"bucket": "data-prep", "input_key": "datasets/golden_orders.parquet", "operations": [], "engine": "polars"},
                  "targets": {"rows": TARGETS, "columns": TARGET_COLUMNS}}
        out["over_the_cap"] = _clean(tiles.compute(dashboard_definition(), capped, now=NOW, cap=50))
        try:
            out["a_dataset_that_is_gone"] = _clean(tiles.compute(
                dashboard_definition(), {**capped, "orders": {**capped["orders"], "input_key": "datasets/gone.parquet"}}, now=NOW))
        except Exception as e:  # noqa: BLE001 - what comes out of it, whatever it is, is what is kept
            out["a_dataset_that_is_gone"] = {"raised": type(e).__name__, "message": str(e)[:200]}
    finally:
        engines.get_engine = original
    return out


def parameter_choices() -> dict:
    from app.reports import render

    definition = dashboard_definition()
    datasets = {"orders": {"rows": samples.orders(120), "columns": samples.COLUMNS}}
    return {"values": _clean(render.choices(definition, "orders", datasets, {}, "[region]", now=NOW)),
            "labelled_and_limited": _clean(render.choices(definition, "orders", datasets, {}, "[customer]", '[region] & ": " & [customer]',
                                                          limit=4, now=NOW)),
            "a_broken_value": _failure(lambda: render.choices(definition, "orders", datasets, {}, "[nope]", now=NOW))}


def _failure(fn) -> Any:
    from app.reports.errors import ReportError

    try:
        return _clean(fn())
    except ReportError as e:
        return {"error": str(e), "tag": e.tag}


# ── the body of a Pushmail email that holds reports ──────────────────────────────────────────────────
def pushmail(url: str) -> dict:
    from app.ingest import pushmail as pm
    from app.ingest.email_destination import SmtpConnectionSpec
    from app.reports import render

    sent: list = []
    original_send, original_limits = pm._send, render.Limits.from_settings
    pm._send = lambda conn, msg, to: sent.append((msg, to))
    render.Limits.from_settings = classmethod(lambda cls: cls(chart_url=url))
    try:
        def report(fmt, in_body):
            return pm.PushmailReport(name="Vendite", definition=copy.deepcopy(samples.DEFINITION), datasets=samples.datasets(300),
                                     params={"since": "2026-01-01"}, format=fmt, file_name=f"v_{fmt}", in_body=in_body, locale="it")

        spec = pm.PushmailSpec(to=["anna@acme.example"], cc=["bruno@acme.example"], subject="Report {today:yyyy-MM-dd}",
                               body="Ciao,\nin allegato i dati.", attachments=[], flow="Chiusura",
                               reports=[report("pdf", True), report("xlsx", False)])
        result = pm.send_pushmail(SmtpConnectionSpec(host="smtp.test", from_address="data@acme.example"), spec, now=NOW)
    finally:
        pm._send, render.Limits.from_settings = original_send, original_limits
    (msg, to), = sent
    html = msg.get_body(("html",)).get_content()
    cids = re.findall(r'src="cid:([^"]+)"', html)
    for i, cid in enumerate(cids):
        html = html.replace(cid, f"cid{i}")
    return {"to": to, "subject": msg["Subject"], "html": html, "plain": msg.get_body(("plain",)).get_content(),
            "attachments": [p.get_filename() for p in msg.iter_attachments()], "cids": len(cids),
            "result_attachments": [a["name"] for a in result["attachments"]]}


def pushmail_dashboard(url: str) -> dict:
    """A Pushmail cell with a dashboard (a PDF), and one whose tile failed, which sends nothing and says which."""
    from app.ingest import pushmail as pm
    from app.ingest.email_destination import EmailDestinationError, SmtpConnectionSpec
    from app.reports import render

    sent: list = []
    original_send, original_limits = pm._send, render.Limits.from_settings
    pm._send = lambda conn, msg, to: sent.append((msg, to))
    render.Limits.from_settings = classmethod(lambda cls: cls(chart_url=url))
    try:
        def board(drop_broken: bool):
            d = dashboard_definition()
            items = [it for it in d["sections"]["body"]["items"] if not (drop_broken and it["id"] == "broken")]
            d["sections"]["body"]["items"] = items
            return pm.PushmailDashboard(
                name="Board", definition=d, tiles=[{"id": it["id"], "title": "", "grid": {"x": 0, "y": 0, "w": 3, "h": 3}} for it in items],
                datasets={"orders": samples.datasets(60)["orders"], "targets": {"rows": TARGETS, "columns": TARGET_COLUMNS}},
                params={}, format="pdf", file_name="board", locale="it")

        conn = SmtpConnectionSpec(host="smtp.test", from_address="data@acme.example")
        mk = lambda dash: pm.PushmailSpec(to=["anna@acme.example"], subject="Board", body="Ciao", dashboards=[dash], flow="Chiusura")  # noqa: E731
        result = pm.send_pushmail(conn, mk(board(True)), now=NOW)
        (msg, to), = sent
        (att,) = list(msg.iter_attachments())
        with tempfile.TemporaryDirectory() as tmp:
            f = Path(tmp) / "b.pdf"
            f.write_bytes(att.get_content())
            text = pdf_text(f)
        out = {"to": to, "subject": msg["Subject"], "attachments": [a["name"] for a in result["attachments"]],
               "pdf_sha256": hashlib.sha256(att.get_content()).hexdigest(), "pdf_text": text, "plain": msg.get_body(("plain",)).get_content()}
        sent.clear()
        try:
            pm.send_pushmail(conn, mk(board(False)), now=NOW)
            out["with_a_broken_tile"] = "sent"
        except EmailDestinationError as e:
            out["with_a_broken_tile"] = str(e)
        out["sent_after_the_failure"] = len(sent)
    finally:
        pm._send, render.Limits.from_settings = original_send, original_limits
    return out


def generate() -> dict:
    with chart_service() as url:
        return {"dashboard": dashboard_tiles(), "dashboard_read": dashboard_read(), "choices": parameter_choices(),
                "reports": reports(url), "pushmail": pushmail(url), "pushmail_dashboard": pushmail_dashboard(url)}


if __name__ == "__main__":
    import sys

    with open(sys.argv[1], "w", encoding="utf-8") as f:
        f.write(json.dumps(generate(), ensure_ascii=False, indent=1, sort_keys=True) + "\n")
