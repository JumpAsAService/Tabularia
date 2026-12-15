"""A report on a semantic model, rendered (docs/specs/semantic-model-consumers.md, «Reports»): the PDF, the Excel file and the
body of the e-mail are made from the same read; Excel's SUBTOTAL formulas are written only for columns that add up; a model that
changed, or that has too many rows, stops the render naming the dataset."""
from __future__ import annotations

import email
import re
import shutil
import subprocess
import zipfile
from datetime import datetime, timezone

import pytest

from app.reports import data as rdata
from app.reports import render
from app.reports.errors import ModelUnavailable, OverCap, ReportError
from app.semantic import service
from tests import semantic_fixtures as F
from tests.test_reports_model_additive import ATTRIBUTES, EXTRA, dataset, question, report, table

NOW = datetime(2026, 10, 28, 9, 0, tzinfo=timezone.utc)
MEASURES = ["Ricavi", "Clienti"]


@pytest.fixture
def world(storage, monkeypatch):
    from app.semantic import model as semmodel

    raw = F.model()
    raw["measures"] = [*raw["measures"], *EXTRA]
    w = F.World(storage, model_json=raw)
    monkeypatch.setattr(service, "default_engines", w.engines)
    w.parsed = semmodel.parse(raw)
    return w


def definition(w) -> dict:
    """Grouped by every attribute of the dataset, so that the innermost footer is one row of the model: the total of
    `Clienti` (a distinct count) is allowed there, and it is the case where a SUBTOTAL formula would be wrong anywhere else."""
    t = table("t", ["[Regione]", "[Data ordine.year]"],
              [{"header": "Ricavi", "value": "[Ricavi]", "total": "SUM([Ricavi])"},
               {"header": "Clienti", "value": "[Clienti]", "total": "MAX([Clienti])"}], grand_total=False)
    t["groups"][0]["footer"] = False  # the footer of the outer group would be a total of Region alone
    total = {"id": "k", "type": "kpi", "dataset": "m", "value": "SUM([Ricavi])"}
    return report([dataset(w, "m", ATTRIBUTES, MEASURES)], [t, total])


def specs(w, **extra) -> dict:
    return {"m": {"semantic": w.payload(question(ATTRIBUTES, MEASURES)), **extra}}


def make(w, tmp_path, fmt, **kw):
    return render.render(definition(w), specs(w, **kw.pop("spec", {})), {}, fmt, tmp_path / fmt, title="Model", now=NOW,
                         limits=render.Limits(**kw.pop("limits", {})))


def test_pdf_excel_and_the_mail_body_are_the_same_read(world, tmp_path):
    reads = []
    real = service.query_frame

    def counted(*a, **k):
        reads.append(1)
        return real(*a, **k)

    service_patch = pytest.MonkeyPatch()
    service_patch.setattr(service, "query_frame", counted)
    try:
        pdf, xlsx, html = (make(world, tmp_path, f) for f in ("pdf", "xlsx", "html"))
    finally:
        service_patch.undo()
    assert len(reads) == 3  # one read per dataset per render, and no cache between renders
    assert pdf.path.read_bytes().startswith(b"%PDF-")
    rows = world.rows(question(ATTRIBUTES, MEASURES))
    with zipfile.ZipFile(xlsx.path) as z:
        sheet = z.read("xl/worksheets/sheet1.xml").decode()
    cached = [float(v) for v in re.findall(r"<f>SUBTOTAL\(9,[^<]*</f><v>([^<]*)</v>", sheet)]
    # the footer of each (Regione, year) is one row of the model: Excel's formula holds the very number the model gave
    assert sorted(round(c, 6) for c in cached) == sorted(round(r["Ricavi"], 6) for r in rows if r["Ricavi"] is not None)
    # the e-mail's body and the PDF show the same figures: the model's total, and every row's number
    total = sum(r["Ricavi"] for r in rows if r["Ricavi"] is not None)
    assert total == world.rows(question([], ["Ricavi"]))[0]["Ricavi"]
    message = email.message_from_bytes(html.path.read_bytes())
    plain = next(p for p in message.get_payload() if p.get_content_type() == "text/plain").get_payload(decode=True).decode()
    markup = next(p for p in message.get_payload() if p.get_content_type() == "text/html").get_payload(decode=True).decode()
    for text in (plain, markup):
        assert _figure(total) in _numbers(text)
    if shutil.which("pdftotext"):
        shown = subprocess.run(["pdftotext", "-layout", str(pdf.path), "-"], capture_output=True, text=True, check=True).stdout
        figures = _numbers(shown)
        assert _figure(total) in figures
        assert {_figure(r["Ricavi"]) for r in rows if r["Ricavi"] is not None} <= figures


def _figure(v) -> float:
    return round(float(v), 2)


def _numbers(text: str) -> set[float]:
    """The numbers a text shows, as they are written in English (a comma between thousands)."""
    return {round(float(m.replace(",", "")), 2) for m in re.findall(r"-?\d[\d,]*(?:\.\d+)?", text)}


def test_a_measure_that_does_not_add_up_has_no_subtotal_formula(world, tmp_path):
    xlsx = make(world, tmp_path, "xlsx")
    with zipfile.ZipFile(xlsx.path) as z:
        sheet = z.read("xl/worksheets/sheet1.xml").decode()
    formulas = re.findall(r"<c r=\"([A-Z]+)\d+\"[^>]*><f>(SUBTOTAL\([^<]*)</f>", sheet)
    assert formulas and all(col == "A" for col, _ in formulas)  # Ricavi
    assert not any(f.startswith("SUBTOTAL(4") for _, f in formulas)  # Clienti: its value, never a formula


def test_a_name_the_model_no_longer_has_stops_the_render_with_the_model_sentence(world, tmp_path):
    gone = {"semantic": world.payload(question(ATTRIBUTES, ["Ricavo", "Clienti"])), "model_ref": {"name": "Vendite", "version": 7}}
    with pytest.raises(ModelUnavailable) as stopped:
        render.render(definition(world), {"m": gone}, {}, "pdf", tmp_path / "p", limits=render.Limits())
    assert stopped.value.code == "model"
    assert stopped.value.message == ("The model «Vendite» no longer has the measure «Ricavo» (it was renamed or removed in version 7)."
                                     " The closest name is «Ricavi». Edit the dataset «m».")
    attribute = {"semantic": world.payload(question(["Regioni"], ["Ricavi"])), "model_ref": {"name": "Vendite", "version": 7}}
    with pytest.raises(ModelUnavailable) as stopped:
        rdata.read_semantic("m", attribute["semantic"], 100, ref=attribute["model_ref"])
    assert "no longer has the attribute «Regioni»" in stopped.value.message and "closest name is «Regione»" in stopped.value.message


def test_any_other_failure_of_the_model_names_it_without_saying_a_name_is_gone(world):
    payload = world.payload(question(ATTRIBUTES, ["Ricavi"]), engine="no-such-engine")
    with pytest.raises(ReportError) as stopped:
        rdata.read_semantic("m", payload, 100, ref={"name": "Vendite", "version": 7})
    assert "(the model «Vendite», version 7)" in stopped.value.message
    assert "no longer" not in stopped.value.message and "renamed or removed" not in stopped.value.message


def test_a_dataset_past_the_cap_stops_the_render_naming_it(world, tmp_path, monkeypatch):
    with pytest.raises(OverCap) as stopped:
        make(world, tmp_path, "xlsx", limits={"max_rows": 3})
    assert "«m»" in stopped.value.message and "more than 3 rows" in stopped.value.message
    assert "ask at a coarser grain" in stopped.value.message
    # the model's own bound lowers the report's
    from app.core.config import get_settings

    monkeypatch.setattr(get_settings().semantic, "dataset_max_rows", 2)
    assert rdata.semantic_cap(20_000) == 2
    with pytest.raises(OverCap) as bounded:
        make(world, tmp_path, "pdf")
    assert "«m»" in bounded.value.message and "more than 2 rows" in bounded.value.message


def test_a_scheduled_send_of_a_report_whose_model_changed_sends_nothing(world, monkeypatch):
    from app.ingest import pushmail as pm
    from app.ingest.email_destination import EmailDestinationError, SmtpConnectionSpec

    sent: list = []
    monkeypatch.setattr(pm, "_send", lambda conn, msg, to: sent.append((msg, to)))
    gone = {"semantic": world.payload(question(ATTRIBUTES, ["Ricavo", "Clienti"])), "model_ref": {"name": "Vendite", "version": 7}}
    spec = pm.PushmailSpec(to=["anna@acme.example"], cc=[], subject="Report", body="Ciao", flow="Chiusura", attachments=[], reports=[
        pm.PushmailReport(name="Vendite", definition=definition(world), datasets={"m": gone}, params={}, format="pdf",
                          file_name="vendite", in_body=False, locale="en")])
    with pytest.raises(EmailDestinationError, match="the report «Vendite»: The model «Vendite» no longer has the measure «Ricavo»"):
        pm.send_pushmail(SmtpConnectionSpec(host="smtp.test", from_address="data@acme.example"), spec, now=NOW)
    assert sent == []  # no mail, and no PDF was made for one
