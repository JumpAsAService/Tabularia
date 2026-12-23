#!/usr/bin/env python3
"""Sets up Tabularia's «Sample» folder on the sample databases.

Runs in the `sampledb-init` container (compose profile `samples`), once,
after the gateway and the sample databases are healthy. In order, it:

  1. if the databases are empty, fills them at the requested scale (SAMPLES_SCALE)
     with `generate.py`; if they are already filled it leaves them alone and only
     adds the public tables if they are missing;
  2. creates the folders:  Sample / Flows, Private tables, Public tables;
  3. creates the two connections (Postgres ERP, ClickHouse CRM);
  4. imports the tables: the company's in «Private tables», the open reference
     ones in «Public tables» — and describes SOME of them, not all, so that the
     difference shows between a datasource ready for the assistant and one that
     is not;
  5. builds eleven flows in «Flows» — with joins between private and public data,
     a sql node, pivots, calculations — and schedules three of them; with the
     administrator's «Experiments» model group enabled, two more on the web shop's
     A/B tests («Experiment: checkout», «Experiment planning»), never scheduled;
  6. runs them once, so that the tables they produce exist, and saves four views
     on those in the Sample folder;
  7. makes the dashboard «Sales overview» and the reports «Margin review» and
     «Agent scorecard» on those tables, in the Sample folder.

Idempotent: every object is looked up by name before being created, so starting
the container again duplicates nothing. It grants NO permissions: who can see
the folder is up to the administrator.

Only the standard library towards the gateway (urllib): the image already has
what the generator needs, and it is not worth adding anything else to it.
"""
from __future__ import annotations

import json
import os
import sys
import time
import urllib.error
import urllib.request

# scales.py sits next to this file: found whether it runs as a script, is imported from its folder
# or loaded by path, as the suites' tests of the sample reports load it (/sampledb in the CI image)
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import scales  # noqa: E402

GATEWAY = os.getenv("GATEWAY_URL", "http://gateway:8000").rstrip("/")
ADMIN_EMAIL = os.getenv("AUTH__ADMIN_EMAIL", "")
ADMIN_PASSWORD = os.getenv("AUTH__ADMIN_PASSWORD", "")
# with no administrator password (the try-it stack, nothing configured): the start-up
# token the gateway leaves in the shared keys directory, exchanged for a session as the
# administrator once someone has created it at the sign-in page (POST /auth/bootstrap)
BOOTSTRAP_TOKEN_FILE = os.getenv("SAMPLES_BOOTSTRAP_TOKEN_FILE", "/var/lib/tabularia/keys/bootstrap.token")
try:
    SCALE = scales.resolve(os.getenv("SAMPLES_SCALE"))
except ValueError as e:
    sys.exit(str(e))
WAIT_IMPORT = scales.WAIT_IMPORT.get(SCALE, 60)
WAIT_RUN = scales.WAIT_RUN.get(SCALE, 40)
WANTED_ENGINE = (os.getenv("SAMPLES_ENGINE") or "").strip().lower()
RUN_FLOWS = (os.getenv("SAMPLES_RUN_FLOWS") or "true").lower() in ("1", "true", "yes", "si", "sì")

PG = dict(host=os.getenv("PG_HOST", "sampledb-postgres"), port=int(os.getenv("PG_PORT", "5432")),
          dbname=os.getenv("PG_DB", "shop"), user=os.getenv("PG_USER", "shop"), password=os.getenv("PG_PASSWORD", "shop"))
CH = dict(host=os.getenv("CH_HOST", "sampledb-clickhouse"), port=int(os.getenv("CH_PORT", "8123")),
          db=os.getenv("CH_DB", "analytics"), user=os.getenv("CH_USER", "analytics"), password=os.getenv("CH_PASSWORD", "analytics"))

T0 = time.time()


def log(msg: str) -> None:
    print(f"[{int(time.time() - T0):4d}s] {msg}", flush=True)


# ── the gateway ───────────────────────────────────────────────────────────────
class Gateway:
    def __init__(self) -> None:
        self.token: str | None = None

    def call(self, method: str, path: str, body=None, timeout: int = 120):
        req = urllib.request.Request(GATEWAY + path, method=method)
        if self.token:
            req.add_header("Authorization", "Bearer " + self.token)
        data = None
        if body is not None:
            data = json.dumps(body).encode()
            req.add_header("Content-Type", "application/json")
        try:
            with urllib.request.urlopen(req, data, timeout=timeout) as r:
                text = r.read().decode()
                return r.status, (json.loads(text) if text else None)
        except urllib.error.HTTPError as e:
            return e.code, e.read().decode()[:300]

    def wait(self, minutes: int = 10) -> None:
        deadline = time.time() + minutes * 60
        while time.time() < deadline:
            try:
                with urllib.request.urlopen(GATEWAY + "/health", timeout=5) as r:
                    if r.status == 200:
                        return
            except Exception:
                pass
            time.sleep(3)
        sys.exit(f"the gateway does not answer at {GATEWAY} after {minutes} minutes")

    def login(self) -> None:
        if not ADMIN_PASSWORD:
            self.login_with_bootstrap_token()
            return
        if not ADMIN_EMAIL:
            sys.exit("AUTH__ADMIN_EMAIL is needed with AUTH__ADMIN_PASSWORD (the same as the gateway's)")
        s, r = self.call("POST", "/auth/login", {"email": ADMIN_EMAIL, "password": ADMIN_PASSWORD})
        if s != 200:
            sys.exit(f"the administrator's sign-in failed: {s} {r}")
        self.token = r["access_token"]

    def login_with_bootstrap_token(self) -> None:
        """No administrator password: wait for the administrator to be created at the
        sign-in page, then sign in as it with the gateway's start-up token."""
        try:
            token = open(BOOTSTRAP_TOKEN_FILE).read().strip()
        except OSError as e:
            sys.exit(f"no AUTH__ADMIN_PASSWORD and no start-up token ({e}): set AUTH__ADMIN_PASSWORD in "
                     "infrastructure/.env, or mount the gateway's SECURITY__KEYS_DIR here")
        waited = 0
        while True:
            s, r = self.call("POST", "/auth/bootstrap", {"token": token})
            if s == 200:
                self.token = r["access_token"]
                log("signed in as the administrator (start-up token)")
                return
            if s != 409:
                sys.exit(f"the start-up token was refused: {s} {r}")
            if waited % 30 == 0:
                log("waiting for the administrator: open http://localhost:3000 and create it, "
                    "then the sample data is loaded")
            time.sleep(5)
            waited += 5

    def must(self, method: str, path: str, body=None, **kw):
        s, r = self.call(method, path, body, **kw)
        if s >= 400:
            sys.exit(f"{method} {path} → {s}: {r}")
        return r


gw = Gateway()


# ── 1. the sample databases ───────────────────────────────────────────────────
def prepare_databases() -> None:
    import psycopg2

    os.environ["SAMPLES_SCALE"] = SCALE  # as resolved: the generator reads it when imported
    import generate  # noqa: WPS433 — same container, same code

    pg = psycopg2.connect(**PG)
    with pg.cursor() as cur:
        cur.execute("SELECT to_regclass('vendite.ordini')")
        exists = cur.fetchone()[0] is not None
        rows = 0
        if exists:
            cur.execute("SELECT count(*) FROM vendite.ordini")
            rows = cur.fetchone()[0]
        if rows and generate.left_half_way(cur):
            log("the databases were left half way: filling them from the start")
            rows = 0
    if rows == 0:
        log(f"empty databases: generating the data at scale «{SCALE}» (small takes seconds, robust minutes, massive about an hour)")
        pg.close()
        generate.main()
        return
    log(f"databases already filled ({rows:,} orders): nothing to generate")
    if generate.ensure_ref(pg):
        log("added the missing public tables (calendar, regions)")
    if generate.ensure_quotazioni(pg):
        log("added the missing raw materials' prices (the volatility and risk nodes' series)")
    pg.close()
    import clickhouse_connect

    if generate.ensure_experiments(clickhouse_connect.get_client(**generate.CH)):
        log("added the missing experiments tables (the web shop's A/B tests)")


# ── 2. the folders ────────────────────────────────────────────────────────────
def folder(name: str, parent_id: int | None, description: str) -> int:
    for p in gw.must("GET", "/projects"):
        if p["name"] == name and p.get("parent_id") == parent_id:
            return p["id"]
    r = gw.must("POST", "/projects", {"name": name, "description": description, "parent_id": parent_id})
    log(f"folder created: {name}")
    return r["id"]


# ── 3. the connections ────────────────────────────────────────────────────────
def connection(project: int, name: str, body: dict) -> int:
    for c in gw.must("GET", "/connections"):
        if c["name"] == name and c.get("project_id") == project:
            return c["id"]
    r = gw.must("POST", f"/projects/{project}/connections", {"name": name, **body})
    log(f"connection created: {name}")
    return r["id"]


# ── 4. the tables ─────────────────────────────────────────────────────────────
PRIVATE = [  # (name, connection, table, description or None = left undescribed on purpose)
    ("orders", "pg", "vendite.ordini",
     "Order headers: one row per order, with customer, agent, sales channel and dispatching depot."),
    ("order_rows", "pg", "vendite.righe_ordine",
     "Order lines: one per product ordered. The fact table."),
    ("products", "pg", "catalogo.prodotti",
     "Product catalogue: pasta and bakery SKUs, with format and weight."),
    ("price_list", "pg", "catalogo.listino_prezzi",
     "Price list history: for each product, the price and the window it applies to."),
    ("production_costs", "pg", "catalogo.costi_produzione", None),
    ("commercial_costs", "pg", "vendite.costi_commerciali", None),
    ("customers", "ch", "clienti",
     "CRM customer base, with territory, the agent who covers them, the acquisition date and the commercial status."),
    ("sales_network", "ch", "agenti",
     "Sales force: agents, area managers and inspectors, with the reporting line."),
    ("crm_activities", "ch", "attivita_crm", None),
    # the web shop's experiments (generate.py, «The web shop's experiments»)
    ("experiments", "ch", "esperimenti",
     "The web shop's experiments: what was tried, when, on which variants and with which planned split."),
    ("experiment_users", "ch", "esperimenti_utenti",
     "One row per visitor and experiment: the variant it saw, the day it entered, what it did and what it bought, and what it had spent in the 28 days before."),
    ("experiment_history", "ch", "esperimenti_storico",
     "The visitors of the eight weeks before the experiments: the baseline for planning one."),
    ("experiment_daily", "ch", "esperimenti_giornaliero",
     "The experiments' results summed by experiment, variant and day: the aggregated form."),
]
PUBLIC = [
    ("calendar", "pg", "ref.calendario",
     "One row per day: year, quarter, month, ISO week, weekday, weekend and Italian public holidays."),
    ("regions", "pg", "ref.regioni",
     "The twenty Italian regions with macro-area, capital, population and surface."),
    ("commodity_prices", "pg", "ref.quotazioni_materie_prime",
     "The daily prices of three raw materials on the days the market is open: durum wheat, extra virgin olive oil and green coffee."),
]
COLUMNS = {
    "orders": {"id": "Order identifier. Order rows link back to this.", "numero": "Human-readable order number.",
               "data_ordine": "Day the order was entered.", "cliente_id": "Customer who ordered. Refers to customers.id.",
               "agente_id": "Agent who followed the order. Refers to sales_network.id.",
               "canale": "Sales channel: Supermercati, Ristorazione, Ingrosso, Negozi, Online.",
               "stato": "Order state: evaso (fulfilled), in_lavorazione (in progress), annullato (cancelled).",
               "deposito": "Depot the goods ship from."},
    "order_rows": {"id": "Line identifier.", "ordine_id": "Order this line belongs to. Refers to orders.id.",
                   "prodotto_id": "Product ordered. Refers to products.id.",
                   "quantita": "Quantity, in kilos or pieces depending on the product's unit. Stored as text.",
                   "prezzo_unitario": "Price charged, per kilo or per piece. Stored as text.",
                   "sconto_pct": "Discount on the line, in percent."},
    "products": {"id": "Product identifier.", "codice": "SKU code.", "nome": "Commercial name, including the format.",
                 "categoria": "Product family.", "tipo": "Kind of product: secca, fresca, da forno, lievitato.",
                 "formato": "Selling format.", "conservazione_mesi": "Shelf life: the months the product keeps.",
                 "peso_medio_kg": "Average weight of one piece, in kilos.",
                 "unita_misura": "Unit the quantity is expressed in: kg or pz."},
    "price_list": {"id": "Row identifier.", "prodotto_id": "Product the price applies to. Refers to products.id.",
                   "valido_dal": "First day the price is in force.", "valido_al": "Last day; empty means still current.",
                   "prezzo_listino": "List price, per kilo or per piece. Stored as text."},
    "customers": {"id": "Customer identifier.", "ragione_sociale": "Company name.", "partita_iva": "VAT number.",
                  "canale": "Channel the customer belongs to.", "indirizzo": "Street address.", "cap": "Postal code.",
                  "citta": "Town.", "provincia": "Province code.", "regione": "Italian region. Joins to regions.regione.",
                  "agente_id": "Agent covering the customer. Refers to sales_network.id.",
                  "data_acquisizione": "Date the customer was acquired. Before 1 July 2023 for the customers already in the portfolio when the data starts.",
                  "stato": "The CRM's status at the end of the data: attivo (ordered in the last six months), inattivo (did not), nuovo (acquired recently, nothing delivered yet).",
                  "attivo": "0 when the status is inattivo, 1 otherwise."},
    "sales_network": {"id": "Person identifier.", "nome": "First name.", "cognome": "Surname.",
                      "ruolo": "Role: agente, capo area, ispettore.", "responsabile_id": "Person they report to.",
                      "area": "Territory covered.", "provvigione_base_pct": "Base commission rate, in percent.",
                      "data_assunzione": "Date they joined.", "email": "Work email address."},
    "experiments": {"id": "Experiment identifier. Joins to experiment_users.esperimento_id.", "nome": "Name of the experiment.",
                    "descrizione": "What was tried.", "inizio": "First day visitors entered.", "fine": "Last day visitors entered.",
                    "varianti": "The variants, comma separated: the first is the control.",
                    "quote_previste": "The share of visitors planned for each variant, in the same order."},
    "experiment_users": {"esperimento_id": "Experiment the visitor was in. Refers to experiments.id.",
                         "utente_id": "Visitor identifier: a 64-bit number, some above 2^31. A few visitors of the checkout test saw both variants.",
                         "variante": "The variant the visitor saw.", "data_ingresso": "The day the visitor entered the experiment.",
                         "sessioni": "Sessions during the experiment.", "impression": "Banners shown to the visitor.",
                         "click": "Banners clicked.", "convertito": "True when the visitor bought something.",
                         "ricavo": "Revenue of the visitor during the experiment, in euro: 0 without a purchase.",
                         "ricavo_pre_28g": "Revenue in the 28 days before the experiment, in euro: empty for a new visitor.",
                         "sessioni_pre_28g": "Sessions in the 28 days before the experiment: empty for a new visitor."},
    "experiment_history": {"utente_id": "Visitor identifier.", "data_prima_visita": "The day of the visitor's first visit in the eight weeks.",
                           "sessioni": "Sessions.", "impression": "Banners shown.", "click": "Banners clicked.",
                           "convertito": "True when the visitor bought something.", "ricavo": "Revenue in euro: 0 without a purchase.",
                           "ricavo_pre_28g": "Revenue in the 28 days before the first visit, in euro: empty for a new visitor."},
    "experiment_daily": {"esperimento_id": "Experiment. Refers to experiments.id.", "variante": "The variant.", "giorno": "The day.",
                         "utenti": "Visitors who entered that day.", "conversioni": "Of them, the ones who bought.",
                         "ricavo_totale": "Their revenue, in euro.", "ricavo_quadrati": "The sum of the squares of their revenue: what the variance of a revenue needs."},
    "calendar": {"giorno": "The day. Joins to orders.data_ordine.", "anno": "Year.", "trimestre": "Quarter, 1 to 4.",
                 "mese": "Month, 1 to 12.", "anno_mese": "Year and month as YYYYMM, the key reports aggregate on.",
                 "settimana_iso": "ISO week number.", "giorno_settimana": "1 = Monday … 7 = Sunday.",
                 "nome_giorno": "Weekday name, in Italian.", "fine_settimana": "True on Saturday and Sunday.",
                 "festivo": "True on an Italian public holiday.", "nome_festa": "Name of the holiday, when it is one."},
    "commodity_prices": {"data": "The trading day: Monday to Friday, without the holidays the market is closed.",
                         "materia": "The raw material: grano_duro (euro a tonne), olio_evo (euro a kilo), caffe_verde (euro a kilo).",
                         "prezzo": "The price that day, in the unit of the material."},
    "regions": {"regione": "Region name. Joins to customers.regione.", "macroarea": "Nord-Ovest, Nord-Est, Centro, Sud, Isole.",
                "capoluogo": "Regional capital.", "popolazione": "Inhabitants, rounded.", "superficie_kmq": "Surface in km²."},
}


def datasource(project: int, name: str, conn_id: int, table: str, description: str | None) -> int:
    for d in gw.must("GET", "/datasources"):
        if d["name"] == name and d["project_id"] == project:
            return d["id"]
    body = {"name": name, "connection_id": conn_id, "source_type": "table", "source_ref": table}
    if description:
        body["description"] = description
    r = gw.must("POST", f"/projects/{project}/datasources/database", body)
    log(f"table imported: {name} ← {table}")
    return r["id"]


def wait_for_ingest(ids: list[int], minutes: int = 60) -> dict[int, dict]:
    deadline = time.time() + minutes * 60
    while time.time() < deadline:
        by_id = {d["id"]: d for d in gw.must("GET", "/datasources")}
        ready = [i for i in ids if by_id.get(i) and by_id[i].get("rows") is not None and not by_id[i].get("refreshing")]
        if len(ready) == len(ids):
            return by_id
        # no rows and no import running: the first import failed
        for i in ids:
            d = by_id.get(i)
            if d and d.get("rows") is None and not d.get("refreshing"):
                s, runs = gw.call("GET", f"/datasources/{i}/runs")
                last = (runs or [{}])[0] if isinstance(runs, list) else {}
                if last.get("status") == "FAILURE":
                    sys.exit(f"import failed for «{d['name']}»: {last.get('error')}")
        time.sleep(10)
    sys.exit("the tables did not finish importing in time")


def describe(by_name: dict[str, dict]) -> None:
    for name, columns in COLUMNS.items():
        d = by_name.get(name)
        if not d or d.get("column_descriptions"):
            continue
        present = {c["name"] for c in (d.get("columns") or [])}
        gw.must("PATCH", f"/datasources/{d['id']}", {"column_descriptions": {k: v for k, v in columns.items() if k in present}})
    log(f"described {len(COLUMNS)} tables of {len(PRIVATE) + len(PUBLIC)}: the others stay undescribed, on purpose")


# ── 5. the flows ──────────────────────────────────────────────────────────────
def choose_engine() -> str:
    if WANTED_ENGINE:
        return WANTED_ENGINE
    allowed = {e["engine_id"] for e in gw.must("GET", "/engine-policy") if e.get("allowed")}
    for e in scales.ENGINES:
        if e in allowed:
            return e
    return "polars"


class Builder:
    """Nodes and edges as the editor would write them, with the sources taken from the catalogue.

    The join rule, valid on every engine: the right-hand key is renamed like the
    left-hand one BEFORE joining (`id` → `ordine_id`) and the join uses `on`, so ONE
    key column remains (like SQL USING). With `left_on`/`right_on` both remain, and
    a second join on the same key clashes (`prodotto_id_right` already exists):
    ClickHouse puts up with it, Polars does not."""

    def __init__(self, ds: dict[str, dict], outputs_in: int):
        self.ds, self.outputs_in = ds, outputs_in
        self.nodes, self.edges = [], []
        self.output_name = ""

    def source(self, nid, name, x, y):
        d = self.ds[name]
        self.nodes.append({"id": nid, "type": "source", "position": {"x": x, "y": y}, "data": {
            "bucket": d["bucket"], "datasetId": None, "parquetKey": d["key"], "filename": d["name"],
            "rows": d["rows"], "columns": d["columns"], "datasourceId": d["id"], "sample": None}})
        return nid

    def op(self, nid, op_type, params, x, y):
        self.nodes.append({"id": nid, "type": "operation", "position": {"x": x, "y": y},
                           "data": {"opType": op_type, "params": params}})
        return nid

    def table(self, nid, name, columns, rename_map, x, y):
        """Source + select of only the columns needed + rename of the key.
        Returns the last node of the little chain, ready for the right side of a join."""
        last = self.source(f"src-{nid}", name, x, y)
        if columns:
            self.op(f"sel-{nid}", "select", {"columns": columns}, x + 260, y)
            self.edge(last, f"sel-{nid}"); last = f"sel-{nid}"
        if rename_map:
            self.op(f"ren-{nid}", "rename", {"mapping": rename_map}, x + 520, y)
            self.edge(last, f"ren-{nid}"); last = f"ren-{nid}"
        return last

    def output(self, name, x, y):
        self.output_name = name
        self.nodes.append({"id": "out", "type": "output", "position": {"x": x, "y": y}, "data": {
            "destType": "datasource", "mode": "append", "projectId": self.outputs_in, "name": name, "overwrite": True}})
        return "out"

    def edge(self, a, b, handle="left"):
        # a Source node has one output handle, without a name (SourceNode.vue): an edge
        # naming `out` there is drawn from a handle that does not exist, as a loop
        source = next(n for n in self.nodes if n["id"] == a)["type"] == "source"
        self.edges.append({"id": f"e-{a}-{handle}-{b}", "source": a, "target": b,
                           "sourceHandle": None if source else "out", "targetHandle": handle})

    def chain(self, *ids):
        for a, b in zip(ids, ids[1:]):
            self.edge(a, b)

    def definition(self):
        return json.dumps({"nodes": self.nodes, "edges": self.edges})


# the parameters have the shape the editor writes and can show (the sort: ONE
# column and a boolean); the engine would also take lists, but the node's panel
# would show them empty
MONTH = "EXTRACT(YEAR FROM data_ordine) * 100 + EXTRACT(MONTH FROM data_ordine)"
REVENUE = "quantita * prezzo_unitario * (1 - sconto_pct / 100)"
CAST_LINES = {"columns": {"quantita": "float", "prezzo_unitario": "float", "sconto_pct": "float"}}
ORDER = (["id", "data_ordine", "cliente_id", "agente_id", "canale", "stato", "deposito"], {"id": "ordine_id"})
# a key with the same name on both sides → `on` (a single column, like SQL USING);
# `left_on`/`right_on` would keep BOTH columns and they clash at the second join
JOIN = lambda key: {"how": "inner", "on": [key]}  # noqa: E731


def lines_with_revenue(c: Builder, y: int = 260) -> str:
    """The start of almost every flow: order lines, real numbers, net revenue."""
    c.source("src-righe", "order_rows", 40, y)
    c.op("cast", "cast", CAST_LINES, 300, y)
    c.op("riga", "rename", {"mapping": {"id": "riga_id"}}, 560, y)
    c.op("ricavo", "compute", {"columns": [{"name": "ricavo_netto", "expr": REVENUE}]}, 820, y)
    c.chain("src-righe", "cast", "riga", "ricavo")
    return "ricavo"


def model_groups() -> dict[str, dict]:
    """The model groups the palette offers, by id (`GET /models/groups`: enabled, usable, ready).
    Empty when the route says no: the flows that need a group are then left out."""
    s, r = gw.call("GET", "/models/groups")
    if s >= 400 or not isinstance(r, dict):
        return {}
    return {g["id"]: g for g in r.get("groups") or [] if g.get("enabled") and g.get("usable")}


def flows(ds: dict[str, dict], outputs_in: int, groups: dict[str, dict] | None = None) -> list[dict]:
    """Eleven flows that make sense on the pasta and bakery model, and, when the administrator has
    enabled the experiments group (`groups`, from model_groups), the web shop's two. The expressions
    use only portable SQL (EXTRACT, CASE WHEN, ||, round, coalesce), so they run on whichever
    engine the installation allows."""
    out = []

    # 1. margin by category and month: 5 sources, 6 joins, a sql node
    c = Builder(ds, outputs_in)
    lines_with_revenue(c)
    orders = c.table("ordini", "orders", *ORDER, 40, 470)
    c.op("j-ordini", "join", JOIN("ordine_id"), 1080, 260)
    c.op("evasi", "filter", {"column": "stato", "operator": "eq", "value": "evaso"}, 1340, 260)
    products = c.table("prodotti", "products", ["id", "codice", "nome", "categoria", "tipo", "peso_medio_kg", "unita_misura"], {"id": "prodotto_id"}, 40, 660)
    c.op("j-prod", "join", JOIN("prodotto_id"), 1600, 260)
    price_list = c.table("listino", "price_list", ["prodotto_id", "valido_dal", "valido_al", "prezzo_listino"], {"valido_dal": "listino_dal", "valido_al": "listino_al"}, 40, 850)
    c.op("j-list", "join", JOIN("prodotto_id"), 1860, 260)
    # the costs have several periods per product and no end date: the end of a
    # period is the start of the next one of the same product
    costs = c.table("costi", "production_costs", ["prodotto_id", "valido_dal", "costo_materia_prima_kg", "costo_lavorazione_kg", "costo_confezionamento_pz"], {"valido_dal": "costo_dal"}, 40, 1040)
    c.op("cast-costi", "cast", {"columns": {"costo_materia_prima_kg": "float", "costo_lavorazione_kg": "float", "costo_confezionamento_pz": "float"}}, 820, 1040)
    c.op("ultimo", "group_by", {"by": ["prodotto_id"], "aggregations": [{"column": "costo_dal", "func": "max", "alias": "ultimo_periodo"}]}, 1080, 1230)
    c.op("j-ultimo", "join", JOIN("prodotto_id"), 1080, 1040)
    c.op("costo-al", "compute", {"columns": [{"name": "costo_al", "expr": "CASE WHEN costo_dal < ultimo_periodo THEN ultimo_periodo ELSE NULL END"}]}, 1340, 1040)
    c.op("j-costi", "join", JOIN("prodotto_id"), 2120, 260)
    c.op("valido", "sql", {"query": (
        "SELECT * FROM self WHERE data_ordine >= listino_dal AND (listino_al IS NULL OR data_ordine <= listino_al) "
        "AND data_ordine >= costo_dal AND (costo_al IS NULL OR data_ordine < costo_al)")}, 2380, 260)
    c.op("cast-peso", "cast", {"columns": {"peso_medio_kg": "float"}}, 2640, 260)
    c.op("calc", "compute", {"columns": [
        {"name": "chili", "expr": "CASE WHEN unita_misura = 'kg' THEN quantita ELSE quantita * peso_medio_kg END"},
        {"name": "pezzi", "expr": "CASE WHEN unita_misura = 'kg' THEN quantita / peso_medio_kg ELSE quantita END"},
        {"name": "costo_industriale", "expr": "chili * (costo_materia_prima_kg + costo_lavorazione_kg) + pezzi * costo_confezionamento_pz"},
        {"name": "margine", "expr": "ricavo_netto - costo_industriale"},
        {"name": "anno_mese", "expr": MONTH}]}, 2900, 260)
    c.op("agg", "group_by", {"by": ["categoria", "anno_mese"], "aggregations": [
        {"column": "ricavo_netto", "func": "sum", "alias": "ricavo"}, {"column": "costo_industriale", "func": "sum", "alias": "costo"},
        {"column": "margine", "func": "sum", "alias": "margine"}, {"column": "chili", "func": "sum", "alias": "chili"},
        {"column": "ordine_id", "func": "n_unique", "alias": "ordini"}]}, 3160, 260)
    c.op("pct", "compute", {"columns": [{"name": "margine_pct", "expr": "round(margine / ricavo * 100, 2)"}]}, 3420, 260)
    c.op("ord", "sort", {"by": "anno_mese", "descending": False}, 3680, 260)
    c.output("Margin by Category and Month", 3940, 260)
    c.chain("ricavo", "j-ordini", "evasi", "j-prod", "j-list", "j-costi", "valido", "cast-peso", "calc", "agg", "pct", "ord", "out")
    c.edge(orders, "j-ordini", "right"); c.edge(products, "j-prod", "right"); c.edge(price_list, "j-list", "right")
    c.chain(costs, "cast-costi", "j-ultimo", "costo-al"); c.edge("cast-costi", "ultimo"); c.edge("ultimo", "j-ultimo", "right")
    c.edge("costo-al", "j-costi", "right")
    out.append(dict(name="Margin by Category and Month", cron="0 6 1 * *", c=c,
                    description="The real margin per category and month: revenue net of discount minus industrial cost per kilo, using the list price and the production cost in force on the day of the order. Five sources, six joins and a SQL step."))

    # 2. cost to serve by channel and depot
    c = Builder(ds, outputs_in)
    lines_with_revenue(c)
    costs = c.table("costi", "commercial_costs", ["riga_ordine_id", "provvigione_importo", "costo_logistica", "costo_promozionale"], {"riga_ordine_id": "riga_id"}, 40, 560)
    c.op("cast-c", "cast", {"columns": {"provvigione_importo": "float", "costo_logistica": "float", "costo_promozionale": "float"}}, 820, 560)
    c.op("j-costi", "join", JOIN("riga_id"), 1080, 260)
    orders = c.table("ordini", "orders", *ORDER, 40, 800)
    c.op("j-ordini", "join", JOIN("ordine_id"), 1340, 260)
    c.op("evasi", "filter", {"column": "stato", "operator": "eq", "value": "evaso"}, 1600, 260)
    c.op("servizio", "compute", {"columns": [{"name": "costo_servizio", "expr": "provvigione_importo + costo_logistica + costo_promozionale"}]}, 1860, 260)
    c.op("agg", "group_by", {"by": ["canale", "deposito"], "aggregations": [
        {"column": "ricavo_netto", "func": "sum", "alias": "ricavo"}, {"column": "costo_servizio", "func": "sum", "alias": "costo_servizio"},
        {"column": "provvigione_importo", "func": "sum", "alias": "provvigioni"}, {"column": "costo_logistica", "func": "sum", "alias": "logistica"},
        {"column": "costo_promozionale", "func": "sum", "alias": "promozioni"}, {"column": "ordine_id", "func": "n_unique", "alias": "ordini"}]}, 2120, 260)
    c.op("pct", "compute", {"columns": [{"name": "incidenza_pct", "expr": "round(costo_servizio / ricavo * 100, 2)"},
                                        {"name": "costo_per_ordine", "expr": "round(costo_servizio / ordini, 2)"}]}, 2380, 260)
    c.op("ord", "sort", {"by": "incidenza_pct", "descending": True}, 2640, 260)
    c.output("Cost to Serve by Channel", 2900, 260)
    c.chain("ricavo", "j-costi", "j-ordini", "evasi", "servizio", "agg", "pct", "ord", "out")
    c.chain(costs, "cast-c"); c.edge("cast-c", "j-costi", "right"); c.edge(orders, "j-ordini", "right")
    out.append(dict(name="Cost to Serve by Channel", cron="0 7 * * 1", c=c,
                    description="What it costs to serve each channel and depot: commissions, logistics and promotions on the single order line."))

    # 3. RFM segments by region (aggregates BEFORE joining the customer registry)
    c = Builder(ds, outputs_in)
    lines_with_revenue(c)
    orders = c.table("ordini", "orders", *ORDER, 40, 520)
    c.op("j-ordini", "join", JOIN("ordine_id"), 1080, 260)
    c.op("evasi", "filter", {"column": "stato", "operator": "eq", "value": "evaso"}, 1340, 260)
    c.op("per-cliente", "group_by", {"by": ["cliente_id"], "aggregations": [
        {"column": "ricavo_netto", "func": "sum", "alias": "valore"}, {"column": "ordine_id", "func": "n_unique", "alias": "ordini"},
        {"column": "data_ordine", "func": "max", "alias": "ultimo_ordine"}]}, 1600, 260)
    customers = c.table("clienti", "customers", ["id", "ragione_sociale", "canale", "provincia", "regione", "agente_id"], {"id": "cliente_id"}, 40, 780)
    c.op("j-cl", "join", JOIN("cliente_id"), 1860, 260)
    c.op("segmento", "sql", {"query": (
        "SELECT *, CASE WHEN ordini >= 12 AND EXTRACT(YEAR FROM ultimo_ordine) = 2026 AND EXTRACT(MONTH FROM ultimo_ordine) >= 4 THEN 'Champion' "
        "WHEN ordini >= 6 AND EXTRACT(YEAR FROM ultimo_ordine) = 2026 THEN 'Loyal' "
        "WHEN EXTRACT(YEAR FROM ultimo_ordine) < 2025 THEN 'Dormant' ELSE 'At risk' END AS segmento FROM self")}, 2120, 260)
    c.op("agg", "group_by", {"by": ["regione", "segmento"], "aggregations": [
        {"column": "valore", "func": "sum", "alias": "valore"}, {"column": "cliente_id", "func": "n_unique", "alias": "clienti"}]}, 2380, 260)
    c.op("piv", "pivot", {"index": ["regione"], "on": ["segmento"], "values": "valore", "func": "sum"}, 2640, 260)
    c.output("Customer Segments by Region", 2900, 260)
    c.chain("ricavo", "j-ordini", "evasi", "per-cliente", "j-cl", "segmento", "agg", "piv", "out")
    c.edge(orders, "j-ordini", "right"); c.edge(customers, "j-cl", "right")
    out.append(dict(name="Customer Segments by Region (RFM)", cron=None, c=c,
                    description="Recency, frequency and monetary per customer, the segmentation rule written in plain SQL, the result pivoted region × segment."))

    # 4. CRM workload by agent and contact type
    c = Builder(ds, outputs_in)
    c.source("src-crm", "crm_activities", 40, 260)
    c.op("agg", "group_by", {"by": ["agente_id", "tipo"], "aggregations": [{"column": "id", "func": "count", "alias": "contatti"}]}, 300, 260)
    network = c.table("rete", "sales_network", ["id", "nome", "cognome", "ruolo", "area"], {"id": "agente_id"}, 40, 560)
    c.op("j-r", "join", JOIN("agente_id"), 820, 260)
    c.op("nome", "compute", {"columns": [{"name": "agente", "expr": "cognome || ' ' || nome"}]}, 1080, 260)
    c.op("solo-agenti", "filter", {"column": "ruolo", "operator": "eq", "value": "agente"}, 1340, 260)
    c.op("piv", "pivot", {"index": ["area", "agente"], "on": ["tipo"], "values": "contatti", "func": "sum"}, 1600, 260)
    c.op("tot", "compute", {"columns": [{"name": "totale", "expr": "coalesce(email, 0) + coalesce(reclamo, 0) + coalesce(sollecito, 0) + coalesce(telefonata, 0) + coalesce(visita, 0)"},
                                        {"name": "quota_visite_pct", "expr": "round(coalesce(visita, 0) / totale * 100, 1)"}]}, 1860, 260)
    c.op("ord", "sort", {"by": "totale", "descending": True}, 2120, 260)
    c.output("CRM Workload by Agent and Contact Type", 2380, 260)
    c.chain("src-crm", "agg", "j-r", "nome", "solo-agenti", "piv", "tot", "ord", "out"); c.edge(network, "j-r", "right")
    out.append(dict(name="CRM Workload by Agent and Contact Type", cron=None, c=c,
                    description="The CRM contact log reduced to a readable matrix: how many contacts each agent makes, by which means, with the share of field visits."))

    # 5. quantities sold by channel and depot, month by month (pivot)
    c = Builder(ds, outputs_in)
    c.source("src-righe", "order_rows", 40, 260)
    c.op("cast", "cast", CAST_LINES, 300, 260)
    c.op("riga", "rename", {"mapping": {"id": "riga_id"}}, 560, 260)
    orders = c.table("ordini", "orders", *ORDER, 40, 520)
    c.op("j", "join", JOIN("ordine_id"), 820, 260)
    c.op("evasi", "filter", {"column": "stato", "operator": "eq", "value": "evaso"}, 1080, 260)
    c.op("mese", "compute", {"columns": [{"name": "anno_mese", "expr": MONTH}]}, 1340, 260)
    c.op("piv", "pivot", {"index": ["canale", "anno_mese"], "on": ["deposito"], "values": "quantita", "func": "sum"}, 1600, 260)
    c.op("ord", "sort", {"by": "anno_mese", "descending": False}, 1860, 260)
    c.output("Quantities by Channel and Depot", 2120, 260)
    c.chain("src-righe", "cast", "riga", "j", "evasi", "mese", "piv", "ord", "out"); c.edge(orders, "j", "right")
    out.append(dict(name="Quantities by Channel and Depot", cron=None, c=c,
                    description="Fulfilled quantities per channel and month, one column per depot: a pivot straight from the order lines."))

    # 6. the 20 products with the highest revenue
    c = Builder(ds, outputs_in)
    lines_with_revenue(c)
    products = c.table("prodotti", "products", ["id", "codice", "nome", "categoria"], {"id": "prodotto_id"}, 40, 520)
    c.op("j", "join", JOIN("prodotto_id"), 1080, 260)
    c.op("agg", "group_by", {"by": ["codice", "nome", "categoria"], "aggregations": [
        {"column": "ricavo_netto", "func": "sum", "alias": "ricavo"}, {"column": "quantita", "func": "sum", "alias": "quantita"},
        {"column": "ordine_id", "func": "n_unique", "alias": "ordini"}]}, 1340, 260)
    c.op("ord", "sort", {"by": "ricavo", "descending": True}, 1600, 260)
    c.op("top", "limit", {"n": 20}, 1860, 260)
    c.output("Top 20 Products by Revenue", 2120, 260)
    c.chain("ricavo", "j", "agg", "ord", "top", "out"); c.edge(products, "j", "right")
    out.append(dict(name="Top 20 Products by Revenue", cron="30 5 * * *", c=c,
                    description="The twenty products that bring in the most revenue, with quantity and number of orders. A sort and a limit, nothing more."))

    # 7. agent leaderboard
    c = Builder(ds, outputs_in)
    lines_with_revenue(c)
    orders = c.table("ordini", "orders", *ORDER, 40, 520)
    c.op("j-o", "join", JOIN("ordine_id"), 1080, 260)
    c.op("evasi", "filter", {"column": "stato", "operator": "eq", "value": "evaso"}, 1340, 260)
    c.op("agg", "group_by", {"by": ["agente_id"], "aggregations": [
        {"column": "ricavo_netto", "func": "sum", "alias": "ricavo"}, {"column": "ordine_id", "func": "n_unique", "alias": "ordini"},
        {"column": "cliente_id", "func": "n_unique", "alias": "clienti"}]}, 1600, 260)
    network = c.table("rete", "sales_network", ["id", "nome", "cognome", "area"], {"id": "agente_id"}, 40, 780)
    c.op("j-r", "join", JOIN("agente_id"), 1860, 260)
    c.op("nome", "compute", {"columns": [{"name": "agente", "expr": "cognome || ' ' || nome"},
                                         {"name": "ricavo_per_ordine", "expr": "round(ricavo / ordini, 2)"}]}, 2120, 260)
    c.op("sel", "select", {"columns": ["area", "agente", "ricavo", "ordini", "clienti", "ricavo_per_ordine"]}, 2380, 260)
    c.op("ord", "sort", {"by": "ricavo", "descending": True}, 2640, 260)
    c.output("Agent Leaderboard", 2900, 260)
    c.chain("ricavo", "j-o", "evasi", "agg", "j-r", "nome", "sel", "ord", "out")
    c.edge(orders, "j-o", "right"); c.edge(network, "j-r", "right")
    out.append(dict(name="Agent Leaderboard", cron=None, c=c,
                    description="Revenue, orders and customers per agent, best first. The aggregation comes before the join with the sales force, so the join is on hundreds of rows, not millions."))

    # 8. order state month by month
    c = Builder(ds, outputs_in)
    c.source("src-ordini", "orders", 40, 260)
    c.op("mese", "compute", {"columns": [{"name": "anno_mese", "expr": MONTH}]}, 300, 260)
    c.op("agg", "group_by", {"by": ["anno_mese", "stato"], "aggregations": [{"column": "id", "func": "count", "alias": "ordini"}]}, 560, 260)
    c.op("piv", "pivot", {"index": ["anno_mese"], "on": ["stato"], "values": "ordini", "func": "sum"}, 820, 260)
    c.op("ord", "sort", {"by": "anno_mese", "descending": True}, 1080, 260)
    c.output("Order Fulfilment by Month", 1340, 260)
    c.chain("src-ordini", "mese", "agg", "piv", "ord", "out")
    out.append(dict(name="Order Fulfilment by Month", cron=None, c=c,
                    description="How many orders were fulfilled, in progress or cancelled, month by month: the order book's health at a glance."))

    # 9. customers acquired by macro-area and year — PRIVATE ⋈ PUBLIC (regions)
    c = Builder(ds, outputs_in)
    c.source("src-clienti", "customers", 40, 260)
    c.op("anno", "compute", {"columns": [{"name": "anno", "expr": "EXTRACT(YEAR FROM data_acquisizione)"}]}, 300, 260)
    c.source("src-regioni", "regions", 40, 520)
    c.op("j", "join", JOIN("regione"), 560, 260)
    c.op("agg", "group_by", {"by": ["macroarea", "regione", "anno"], "aggregations": [{"column": "id", "func": "count", "alias": "clienti"}]}, 820, 260)
    c.op("piv", "pivot", {"index": ["macroarea", "regione"], "on": ["anno"], "values": "clienti", "func": "sum"}, 1080, 260)
    c.op("ord", "sort", {"by": "regione", "descending": False}, 1340, 260)
    c.output("Customer Acquisition by Region and Year", 1600, 260)
    c.chain("src-clienti", "anno", "j", "agg", "piv", "ord", "out"); c.edge("src-regioni", "j", "right")
    out.append(dict(name="Customer Acquisition by Region and Year", cron=None, c=c,
                    description="New customers per region and year, grouped by macro-area: the CRM's private data joined with the public regions table."))

    # 10. sales by weekday — PRIVATE ⋈ PUBLIC (calendar)
    c = Builder(ds, outputs_in)
    lines_with_revenue(c)
    orders = c.table("ordini", "orders", *ORDER, 40, 520)
    c.op("j-o", "join", JOIN("ordine_id"), 1080, 260)
    cal = c.table("cal", "calendar", ["giorno", "fine_settimana", "festivo", "nome_giorno"], {"giorno": "data_ordine"}, 40, 780)
    c.op("j-cal", "join", JOIN("data_ordine"), 1340, 260)
    c.op("agg", "group_by", {"by": ["canale", "nome_giorno", "fine_settimana"], "aggregations": [
        {"column": "ricavo_netto", "func": "sum", "alias": "ricavo"}, {"column": "ordine_id", "func": "n_unique", "alias": "ordini"}]}, 1600, 260)
    c.op("medio", "compute", {"columns": [{"name": "ricavo_per_ordine", "expr": "round(ricavo / ordini, 2)"}]}, 1860, 260)
    c.op("ord", "sort", {"by": "ricavo", "descending": True}, 2120, 260)
    c.output("Sales by Weekday and Channel", 2380, 260)
    c.chain("ricavo", "j-o", "j-cal", "agg", "medio", "ord", "out")
    c.edge(orders, "j-o", "right"); c.edge(cal, "j-cal", "right")
    out.append(dict(name="Sales by Weekday and Channel", cron=None, c=c,
                    description="Revenue per weekday and channel, with weekend and holiday flags from the public calendar table."))

    # 11. average discount by channel and quarter — PRIVATE ⋈ PUBLIC (calendar)
    c = Builder(ds, outputs_in)
    lines_with_revenue(c)
    orders = c.table("ordini", "orders", *ORDER, 40, 520)
    c.op("j-o", "join", JOIN("ordine_id"), 1080, 260)
    cal = c.table("cal", "calendar", ["giorno", "anno", "trimestre"], {"giorno": "data_ordine"}, 40, 780)
    c.op("j-cal", "join", JOIN("data_ordine"), 1340, 260)
    c.op("agg", "group_by", {"by": ["anno", "trimestre", "canale"], "aggregations": [
        {"column": "sconto_pct", "func": "mean", "alias": "sconto_medio_pct"}, {"column": "ricavo_netto", "func": "sum", "alias": "ricavo"}]}, 1600, 260)
    c.op("arr", "compute", {"columns": [{"name": "sconto_medio_pct", "expr": "round(sconto_medio_pct, 2)"},
                                        {"name": "anno_trimestre", "expr": "anno * 10 + trimestre"}]}, 1860, 260)
    c.op("ord", "sort", {"by": "anno_trimestre", "descending": False}, 2120, 260)
    c.output("Discount by Channel and Quarter", 2380, 260)
    c.chain("ricavo", "j-o", "j-cal", "agg", "arr", "ord", "out")
    c.edge(orders, "j-o", "right"); c.edge(cal, "j-cal", "right")
    out.append(dict(name="Discount by Channel and Quarter", cron=None, c=c,
                    description="Average discount granted per channel and quarter, next to the revenue it bought."))
    if groups and "experiments" in groups:
        out.extend(experiment_flows(ds, outputs_in, groups["experiments"]))
    if groups and "timeseries" in groups:
        out.extend(timeseries_flows(ds, outputs_in, groups["timeseries"]))
        out.extend(risk_flows(ds, outputs_in, groups["timeseries"]))
    if groups and "foundation_forecast" in groups:
        out.extend(foundation_flows(ds, outputs_in, groups["foundation_forecast"]))
    return out


def experiment_flows(ds: dict[str, dict], outputs_in: int, group: dict) -> list[dict]:
    """The web shop's two flows on the A/B test nodes (the experiments group): the checkout test
    on its visitors, and the planning of a next one on the history. Never scheduled."""
    out = []

    # 12. the checkout experiment: B against A on conversion, CUPED on the 28 days before, sequentially
    c = Builder(ds, outputs_in)
    c.source("src", "experiment_users", 40, 200)
    c.op("checkout", "filter", {"column": "esperimento_id", "operator": "eq", "value": "checkout_2026"}, 300, 200)
    c.nodes.append({"id": "ab", "type": "model", "position": {"x": 560, "y": 200}, "data": {
        "label": "A/B test", "model": "ab_test", "timeoutSeconds": 900, "retries": 0, "params": {
            "variant": "variante", "control": "A", "metric_type": "binary", "metric": "convertito", "unit": "utente_id",
            "covariate": "ricavo_pre_28g", "covariate_missing": "fill", "date": "data_ingresso", "sequential": True,
            "secondary_metrics": ["ricavo"], "output": "variants"}}})
    c.output("Experiment: checkout results", 820, 200)
    c.chain("src", "checkout", "ab", "out")
    out.append(dict(name="Experiment: checkout", cron=None, c=c, group=group,
                    description="Did the new checkout convert more? The A/B test node on the checkout experiment's visitors: conversion, "
                                "the 28-day revenue before as CUPED covariate, the sequential look by entry day, and revenue as a secondary metric."))

    # 13. the planning: what the history says about the next experiment
    c = Builder(ds, outputs_in)
    c.source("src", "experiment_history", 40, 200)
    c.nodes.append({"id": "plan", "type": "model", "position": {"x": 300, "y": 200}, "data": {
        "label": "A/B test planning", "model": "ab_plan", "timeoutSeconds": 900, "retries": 0, "params": {
            "metric_type": "continuous", "metric": "ricavo", "unit": "utente_id", "covariate": "ricavo_pre_28g",
            "covariate_missing": "fill", "date": "data_prima_visita", "solve_for": "sample_size", "min_lift": 0.05,
            "output": "plan"}}})
    c.output("Experiment planning results", 560, 200)
    c.chain("src", "plan", "out")
    out.append(dict(name="Experiment planning", cron=None, c=c, group=group,
                    description="How many visitors, and how many days, to see a 5% lift in revenue per visitor? The A/B test planning node on the eight weeks before the experiments."))
    return out


def timeseries_flows(ds: dict[str, dict], outputs_in: int, group: dict) -> list[dict]:
    """The decomposition's flow (the time series group): the orders per day, seen as a trend, a weekly
    and a yearly season. Never scheduled.

    A Group by of the orders has no row for a day without orders, and the node refuses a series
    with gaps, rightly: the calendar (one row per day) is the left side of a Left join, and the
    days without an order get 0 (an empty day means none)."""
    out = []

    # 14. orders per day, decomposed by MSTL: weekly (7) and yearly (365) seasons
    c = Builder(ds, outputs_in)
    c.source("src-ordini", "orders", 40, 460)
    c.op("agg", "group_by", {"by": ["data_ordine"], "aggregations": [{"column": "id", "func": "count", "alias": "ordini"}]}, 300, 460)
    cal = c.table("cal", "calendar", ["giorno"], {"giorno": "data_ordine"}, 40, 200)
    c.op("periodo", "filter", {"column": "data_ordine", "operator": "between", "value": ["2023-07-01", "2026-07-15"]}, 820, 200)
    c.op("j", "join", {"how": "left", "on": ["data_ordine"]}, 1080, 200)
    c.op("zero", "fill_null", {"columns": {"ordini": 0}}, 1340, 200)
    c.nodes.append({"id": "dec", "type": "model", "position": {"x": 1600, "y": 200}, "data": {
        "label": "Decomposition", "model": "decomposition", "timeoutSeconds": 900, "retries": 0, "params": {
            "time": "data_ordine", "value": "ordini", "frequency": "day", "method": "mstl", "periods": [7, 365],
            "robust": True, "output": "components"}}})
    c.output("Orders: weekly and yearly seasons results", 1860, 200)
    c.chain("src-ordini", "agg")
    c.chain(cal, "periodo", "j", "zero", "dec", "out")
    c.edge("agg", "j", "right")
    out.append(dict(name="Orders: weekly and yearly seasons", cron=None, c=c, group=group,
                    description="What is left of the orders per day once the weekly and the yearly cycles are taken out? The Decomposition node (MSTL, "
                                "periods 7 and 365) on the orders of the calendar's days: a calendar Left join and Fill nulls with 0 make the days without an order a 0, "
                                "because the node refuses a series with gaps."))
    return out


DURUM_VOLATILITY = "Durum wheat: volatility"
DURUM_RISK = "Durum wheat: risk of the next month"
ORDERS_RISK = "Orders: will next month's orders exceed 1,000?"
# 10 % below the last durum wheat price of the sample data (generate.py: 419.9064 at the seed's default), to the euro
DURUM_THRESHOLD = 378.0


def risk_flows(ds: dict[str, dict], outputs_in: int, group: dict) -> list[dict]:
    """The volatility and risk nodes' three flows (the time series group; docs/specs/garch-risk.md, «Sample data»), never
    scheduled: the durum wheat's prices on the trading days, which have no gaps to fill (the time is only an order:
    `frequency = index`), and the orders per day, which need the calendar as the decomposition's flow does."""
    out = []

    def durum(c: Builder) -> None:
        c.source("src", "commodity_prices", 40, 200)
        c.op("grano", "filter", {"column": "materia", "operator": "eq", "value": "grano_duro"}, 300, 200)
        c.op("num", "cast", {"columns": {"prezzo": "float"}}, 560, 200)
        c.op("ord", "sort", {"by": "data", "descending": False}, 820, 200)

    # 15. the durum wheat's volatility: a GJR-GARCH(1,1) with skewed t errors on the prices, the last 250 days held out
    c = Builder(ds, outputs_in)
    durum(c)
    c.nodes.append({"id": "garch", "type": "model", "position": {"x": 1080, "y": 200}, "data": {
        "label": "Volatility (GARCH)", "model": "garch", "timeoutSeconds": 900, "retries": 0, "params": {
            "time": "data", "value": "prezzo", "frequency": "index", "input_kind": "prices", "returns_type": "log",
            "variance_model": "gjr", "arch_order": 1, "garch_order": 1, "distribution": "sstd", "holdout": 250,
            "output": "volatility"}}})
    c.output(f"{DURUM_VOLATILITY} results", 1340, 200)
    c.chain("src", "grano", "num", "ord", "garch", "out")
    out.append(dict(name=DURUM_VOLATILITY, cron=None, c=c, group=group,
                    description="How agitated is the price of durum wheat, and for how long does an agitation last? The Volatility (GARCH) node on the daily "
                                "prices: a GJR-GARCH(1,1) with skewed Student t errors, the persistence and half-life of a shock, whether falls agitate more than "
                                "rises, the shape of the tails, and a backtest of the 1-day VaR on the last 250 days held out."))

    # 16. the durum wheat's risk over the next month: the same model, simulated forward
    c = Builder(ds, outputs_in)
    durum(c)
    c.nodes.append({"id": "risk", "type": "model", "position": {"x": 1080, "y": 200}, "data": {
        "label": "Risk simulation", "model": "risk_simulation", "timeoutSeconds": 900, "retries": 0, "params": {
            "time": "data", "value": "prezzo", "frequency": "index", "model": "garch", "input_kind": "prices", "returns_type": "log",
            "variance_model": "gjr", "arch_order": 1, "garch_order": 1, "distribution": "sstd", "paths": 10000, "horizon": 21,
            "position": 100000, "threshold": DURUM_THRESHOLD, "holdout": 250, "output": "risk_summary"}}})
    c.output(f"{DURUM_RISK} results", 1340, 200)
    c.chain("src", "grano", "num", "ord", "risk", "out")
    out.append(dict(name=DURUM_RISK, cron=None, c=c, group=group,
                    description="How much could a 100,000 euro stock of durum wheat lose in the next 21 trading days? The Risk simulation node fits the "
                                "same GJR-GARCH(1,1) and simulates 10,000 paths of the price: the VaR and the expected shortfall with their Monte Carlo "
                                "intervals, in money, the chance that the price crosses a level 10 % below today's, the worst drawdown, and the fan of "
                                "the prices to come."))

    # 17. the orders next month: an ARIMA on the orders per day, simulated, the upper tail (too many orders to ship)
    c = Builder(ds, outputs_in)
    c.source("src-ordini", "orders", 40, 460)
    c.op("agg", "group_by", {"by": ["data_ordine"], "aggregations": [{"column": "id", "func": "count", "alias": "ordini"}]}, 300, 460)
    cal = c.table("cal", "calendar", ["giorno"], {"giorno": "data_ordine"}, 40, 200)
    c.op("periodo", "filter", {"column": "data_ordine", "operator": "between", "value": ["2023-07-01", "2026-07-15"]}, 820, 200)
    c.op("j", "join", {"how": "left", "on": ["data_ordine"]}, 1080, 200)
    c.op("zero", "fill_null", {"columns": {"ordini": 0}}, 1340, 200)
    c.nodes.append({"id": "risk", "type": "model", "position": {"x": 1600, "y": 200}, "data": {
        "label": "Risk simulation", "model": "risk_simulation", "timeoutSeconds": 900, "retries": 0, "params": {
            "time": "data_ordine", "value": "ordini", "frequency": "day", "model": "arima", "s": 7, "p": 1, "d": 0, "q": 1,
            "P": 0, "D": 1, "Q": 1, "aggregate": "sum", "tail": "upper", "threshold": 1000, "paths": 10000, "horizon": 30,
            "output": "risk_summary"}}})
    c.output(f"{ORDERS_RISK} results", 1860, 200)
    c.chain("src-ordini", "agg")
    c.chain(cal, "periodo", "j", "zero", "risk", "out")
    c.edge("agg", "j", "right")
    out.append(dict(name=ORDERS_RISK, cron=None, c=c, group=group,
                    description="What is the chance that the next 30 days bring more than 1,000 orders? The Risk simulation node on a business series, not a "
                                "market one: an ARIMA(1,0,1)(0,1,1)[7] on the orders per day (the calendar fills the empty days with 0), 10,000 simulated "
                                "months summed, the upper tail as the risk, and the probability of exceeding 1,000 with its interval."))
    return out


FORECAST_FLOW = "Orders by channel: four weeks ahead"


def foundation_size(group: dict) -> str:
    """The size of the pre-trained model the sample flow asks for: 28M when the version in use holds it, otherwise the
    smallest it holds (`sizes` of `GET /models/groups`, as «5m», «28m»…). A group that does not say keeps 28M."""
    sizes = [x for x in (group.get("sizes") or []) if isinstance(x, str) and x[:-1].isdigit() and x.endswith("m")]
    if not sizes or "28m" in sizes:
        return "28m"
    return min(sizes, key=lambda x: int(x[:-1]))


def foundation_flows(ds: dict[str, dict], outputs_in: int, group: dict) -> list[dict]:
    """The pre-trained forecast's flow (the foundation_forecast group): the orders per day of each of the five channels, four
    weeks ahead, with the public holidays as a covariate known in the future. Never scheduled.

    The calendar (to 2026-08-12, 28 days past the data) is crossed with the channels; the orders per day and channel are
    left-joined to it; a day up to 2026-07-15 without an order is a 0, the 28 days after are left empty: they are the future
    rows, and the calendar's `festivo` is what the model knows about them."""
    c = Builder(ds, outputs_in)
    cal = c.table("cal", "calendar", ["giorno", "festivo"], {"giorno": "data_ordine"}, 40, 200)
    c.op("periodo", "filter", {"column": "data_ordine", "operator": "between", "value": ["2023-07-01", "2026-08-12"]}, 820, 200)
    ordini = c.table("ord", "orders", ["data_ordine", "canale", "id"], {}, 40, 460)
    c.op("canali-sel", "select", {"columns": ["canale"]}, 300, 640)
    c.op("canali", "unique", {"subset": ["canale"]}, 560, 640)
    c.op("agg", "group_by", {"by": ["data_ordine", "canale"], "aggregations": [{"column": "id", "func": "count", "alias": "ordini"}]}, 300, 460)
    c.op("x", "join", {"how": "cross"}, 1080, 200)
    c.op("j", "join", {"how": "left", "on": ["data_ordine", "canale"]}, 1340, 200)
    c.op("zero", "compute", {"columns": [{"name": "ordini",
                                          "expr": "CASE WHEN data_ordine > DATE '2026-07-15' THEN NULL ELSE COALESCE(ordini, 0) END"}]}, 1600, 200)
    c.nodes.append({"id": "ts", "type": "model", "position": {"x": 1860, "y": 200}, "data": {
        "label": "Forecast (Timestral)", "model": "timestral", "timeoutSeconds": 1800, "retries": 0, "params": {
            "time": "data_ordine", "value": "ordini", "series": "canale", "frequency": "day", "size": foundation_size(group),
            "holdout": 28, "known_covariates": ["festivo"], "output": "quantile_forecast"}}})
    c.output("Orders by channel: four weeks ahead results", 2120, 200)
    c.chain(cal, "periodo", "x", "j", "zero", "ts", "out")
    c.chain(ordini, "agg")
    c.chain(ordini, "canali-sel", "canali")
    c.edge("canali", "x", "right")
    c.edge("agg", "j", "right")
    return [dict(name=FORECAST_FLOW, cron=None, c=c, group=group,
                 description="How many orders will each channel take in the next four weeks? The Forecast (Timestral) node, a pre-trained model that "
                             "is not fitted on the data, reads the orders per day of the five channels and the public holidays it knows in advance; "
                             "the last 28 days of the history are held out to measure it against the same-weekday forecast. The weights are under "
                             "a licence an administrator accepted when enabling the group.")]


def create_flows(project: int, engine: str, ds: dict[str, dict], outputs_in: int, groups: dict[str, dict] | None = None) -> list[dict]:
    existing = {f["name"]: f for f in gw.must("GET", "/flows") if f["project_id"] == project}
    created = []
    for spec in flows(ds, outputs_in, groups):
        flow = existing.get(spec["name"])
        if flow is None:
            flow = gw.must("POST", f"/projects/{project}/flows", {
                "name": spec["name"], "description": spec["description"],
                "definition": spec["c"].definition(), "engine": engine})
            log(f"flow created: {spec['name']}")
        # what runs is the published version: one already published is left as it is, schedule included
        if flow.get("published_version") is None:
            gw.must("POST", f"/flows/{flow['id']}/publish", {"message": "Sample data"})
            if spec["cron"]:
                s, err = gw.call("PUT", f"/flows/{flow['id']}/schedule", {"cron": spec["cron"], "production_engine": engine})
                if s >= 400:
                    log(f"  schedule not set ({s}): {err}")
                else:
                    log(f"  scheduled: {spec['cron']}")
        created.append({**spec, "id": flow["id"]})
    return created


# ── 6. the runs and the views ─────────────────────────────────────────────────
def run_once(created_flows: list[dict], outputs_in: int) -> list[str]:
    """Runs once the flows whose produced table does not exist yet. Returns the
    names of the ones that failed: starting the container again retries only those."""
    present = {d["name"] for d in gw.must("GET", "/datasources") if d["project_id"] == outputs_in}
    failed = []
    for f in created_flows:
        if f["c"].output_name in present:
            continue
        if f.get("group") and not f["group"].get("ready"):
            log(f"«{f['name']}» not run: the group of its nodes has no version ready yet (starting the container again runs it)")
            continue
        s, r = gw.call("POST", f"/flows/{f['id']}/run-now", {})
        if s >= 400:
            log(f"run not started for «{f['name']}» ({s}): {r}")
            failed.append(f["name"])
            continue
        run_id = r.get("run_id")
        deadline = time.time() + WAIT_RUN * 60
        status = "?"
        while time.time() < deadline:
            s2, run = gw.call("GET", f"/runs/{run_id}")
            status = run.get("status", "?") if isinstance(run, dict) else "?"
            if status in ("SUCCESS", "FAILURE"):
                break
            time.sleep(6)
        if status == "SUCCESS":
            log(f"ran: {f['name']}")
        else:
            error = (run.get("error") or "")[:300] if isinstance(run, dict) else ""
            log(f"FAILED: {f['name']} — {status} {error}")
            failed.append(f["name"])
    return failed


VIEWS = [
    ("Margin watch — categories under 30%", "Margin by Category and Month",
     "The categories whose margin dips under 30%: the list the sales team should go back to.",
     {"filters": [{"column": "margine_pct", "operator": "lt", "value": "30", "value2": ""}]}),
    ("Margin by category — month by month", "Margin by Category and Month",
     "The margin turned into a matrix: categories in rows, months in columns.",
     {"pivotOn": True, "pivot": {"index": ["categoria"], "on": ["anno_mese"], "values": "margine", "func": "sum"}}),
    ("Cost to serve — where it hurts", "Cost to Serve by Channel",
     "Channels and depots where serving costs more than 6% of revenue.",
     {"filters": [{"column": "incidenza_pct", "operator": "gt", "value": "6", "value2": ""}]}),
    ("Top agents — Nord-Ovest", "Agent Leaderboard",
     "The leaderboard restricted to one area.",
     {"filters": [{"column": "area", "operator": "eq", "value": "Nord-Ovest", "value2": ""}]}),
]


def create_views(project: int, engine: str, outputs_in: int) -> None:
    outputs = {d["name"]: d for d in gw.must("GET", "/datasources") if d["project_id"] == outputs_in}
    existing = {v["name"] for v in gw.must("GET", f"/projects/{project}/saved-views")}
    for name, source, descr, extra in VIEWS:
        if name in existing:
            continue
        d = outputs.get(source)
        if not d:
            log(f"view «{name}» skipped: table «{source}» is missing (did its flow run?)")
            continue
        spec = {"engine": engine, "filters": [], "computedFields": [], "pivotOn": False,
                "pivot": {"index": [""], "on": [""], "values": "", "func": "sum"}, "outline": False}
        spec.update(extra)
        gw.must("POST", f"/projects/{project}/saved-views",
                {"name": name, "description": descr, "datasource_id": d["id"], "spec": json.dumps(spec)})
        log(f"view saved: {name}")


# ── 7. the dashboard ──────────────────────────────────────────────────────────
DASHBOARD = "Sales overview"
# the two tables it reads, with the flows' names: a dataset on a datasource reads its parquet, the same
# whichever engine wrote it, so no engine is named here and the columns are taken from what this one wrote
DASHBOARD_TABLES = {"agents": "Agent Leaderboard", "months": "Margin by Category and Month"}


def field_type(dtype: str) -> str:
    d = dtype.lower()
    return "integer" if d.startswith(("int", "uint")) else "float" if d.startswith(("float", "double", "decimal")) else "string"


def fields_of(d: dict) -> list[dict]:
    return [{"name": c["name"], "type": field_type(c.get("dtype", ""))} for c in d["columns"]]


def sales_overview(agents: dict, months: dict) -> dict:
    """KPIs and charts on the agents, a table of them by area, and the months by category.

    A click filters the tiles of its own dataset. The Agent list follows the Area because both filter
    one dataset, in the order of the form: docs/capabilities/reports.md, «A parameter that filters the data»."""
    def grid(x: int, y: int, w: int, h: int) -> dict:
        return {"x": x, "y": y, "w": w, "h": h}

    def kpi(tid: str, label: str, value: str, fmt: str, x: int) -> dict:
        return {"id": tid, "type": "kpi", "dataset": "agents", "title": label, "label": label, "value": value, "format": fmt,
                "grid": grid(x, 0, 3, 3)}

    def choices(dataset: str, field: str) -> dict:
        return {"dataset": dataset, "value": f"[{field}]"}

    money, whole = "€ #,##0", "#,##0"
    return {
        "v": 1, "locale": "en", "timezone": "Europe/Rome", "refresh_seconds": 300,
        "parameters": [
            {"name": "area", "label": "Area", "type": "text", "required": False, "choices": choices("agents", "area")},
            {"name": "agent", "label": "Agent", "type": "text", "required": False, "choices": choices("agents", "agente")},
            {"name": "category", "label": "Category", "type": "text", "required": False, "choices": choices("months", "categoria")},
        ],
        "datasets": [
            {"name": "agents", "fields": fields_of(agents),
             "source": {"kind": "datasource", "datasource_id": agents["id"], "filters": [
                 {"column": "area", "op": "=", "value": "{area}"}, {"column": "agente", "op": "=", "value": "{agent}"}]}},
            {"name": "months", "fields": fields_of(months),
             "calculated": [{"name": "Month", "expr": "DATE(FLOOR([anno_mese] / 100), [anno_mese] - FLOOR([anno_mese] / 100) * 100, 1)"}],
             "source": {"kind": "datasource", "datasource_id": months["id"], "filters": [
                 {"column": "categoria", "op": "=", "value": "{category}"}]}},
        ],
        "tiles": [
            kpi("revenue", "Revenue", "SUM([ricavo])", money, 0),
            kpi("orders", "Orders", "SUM([ordini])", whole, 3),
            kpi("per_order", "Revenue per order", "SUM([ricavo]) / SUM([ordini])", "€ #,##0.00", 6),
            kpi("agents", "Agents", "COUNT()", whole, 9),
            {"id": "by_area", "type": "chart", "kind": "column", "dataset": "agents", "title": "Revenue by area", "grid": grid(0, 3, 5, 8),
             "category": "[area]", "series": [{"name": "Revenue", "value": "SUM([ricavo])"}], "options": {"format": money, "sort": "desc"}},
            {"id": "orders_by_area", "type": "chart", "kind": "combo", "dataset": "agents", "title": "Orders and revenue per order", "grid": grid(5, 3, 7, 8),
             "category": "[area]", "series": [{"name": "Orders", "value": "SUM([ordini])", "as": "bar", "format": whole},
                                              {"name": "Revenue per order", "value": "SUM([ricavo]) / SUM([ordini])", "as": "line", "axis": "right", "format": "€ #,##0.00"}],
             "options": {"format": whole, "legend": True}},
            {"id": "table", "type": "table", "dataset": "agents", "title": "Agents by area", "grid": grid(0, 11, 12, 10),
             "groups": [{"by": "[area]", "header": True, "footer": True}], "sort": [{"by": "[ricavo]", "dir": "desc"}],
             "columns": [
                 {"header": "Agent", "value": "[agente]"},
                 {"header": "Revenue", "value": "[ricavo]", "format": money, "align": "right", "total": "SUM([ricavo])"},
                 {"header": "Orders", "value": "[ordini]", "format": whole, "align": "right", "total": "SUM([ordini])"},
                 {"header": "Customers", "value": "[clienti]", "format": whole, "align": "right"},
                 {"header": "Revenue per order", "value": "[ricavo_per_ordine]", "format": "€ #,##0.00", "align": "right",
                  "total": "SUM([ricavo]) / SUM([ordini])"}],
             "grand_total": True, "interactive": {"sort": True, "toggle": True}},
            {"id": "margin", "type": "kpi", "dataset": "months", "title": "Margin", "label": "Margin", "grid": grid(0, 21, 3, 8),
             "value": "SUM([margine]) / SUM([ricavo])", "format": "0.0%",
             "sparkline": {"category": 'FORMAT([Month], "MMM yy")', "value": "SUM([margine]) / SUM([ricavo])"}},
            {"id": "by_category", "type": "chart", "kind": "donut", "dataset": "months", "title": "Revenue by category", "grid": grid(3, 21, 5, 8),
             "category": "[categoria]", "series": [{"name": "Revenue", "value": "SUM([ricavo])"}], "options": {"format": money, "sort": "desc"}},
            {"id": "by_month", "type": "chart", "kind": "line", "dataset": "months", "title": "Revenue and margin by month", "grid": grid(8, 21, 4, 8),
             "category": 'FORMAT([Month], "MMM yy")', "series": [{"name": "Revenue", "value": "SUM([ricavo])"}, {"name": "Margin", "value": "SUM([margine])"}],
             "options": {"format": money, "legend": True}},
        ],
    }


def create_dashboard(project: int, outputs_in: int) -> None:
    if any(d["name"] == DASHBOARD for d in gw.must("GET", f"/projects/{project}/dashboards")):
        return
    outputs = {d["name"]: d for d in gw.must("GET", "/datasources") if d["project_id"] == outputs_in}
    tables = {k: outputs.get(name) for k, name in DASHBOARD_TABLES.items()}
    missing = [DASHBOARD_TABLES[k] for k, d in tables.items() if not d]
    if missing:
        log(f"dashboard «{DASHBOARD}» skipped: {', '.join(missing)} missing (did the flows run?)")
        return
    gw.must("POST", f"/projects/{project}/dashboards", {
        "name": DASHBOARD, "content": sales_overview(tables["agents"], tables["months"]),
        "description": "Revenue by area and agent, margin by category and month. Choose an area and the agents follow it; "
                       "a click on a chart filters the tiles on the same data."})
    log(f"dashboard created: {DASHBOARD}")


# ── 8. the reports ────────────────────────────────────────────────────────────
INK, MUTED, RULE, ACCENT, RED, GREEN = "#1f2933", "#52606d", "#cbd2d9", "#2f4b8f", "#c92a2a", "#2b8a3e"
MONTH_DATE = "DATE(FLOOR({0} / 100), {0} - FLOOR({0} / 100) * 100, 1)"  # 202503 is the 1st of March 2025
EURO, WHOLE, SIGNED = "€ #,##0", "#,##0", "+0.0%;-0.0%;0.0%"


def report_page(items: list[dict], parameters: list[dict], datasets: list[dict], title: str, subtitle: str) -> dict:
    """A4 upright, in the language of the sample data's other texts: the title and what it is about on every
    page, the name and the page number at the foot; the rest is `items`, in the body."""
    def small(item_id: str, x: float, y: float, w: float, value: str, **style: object) -> dict:
        return {"id": item_id, "type": "text", "x": x, "y": y, "w": w, "h": 5, "value": value,
                "style": {"size": 7.5, "color": MUTED, **style}}

    return {
        "v": 1,
        "page": {"size": "A4", "orientation": "portrait", "margins": [15, 12, 14, 12]},
        "locale": "en", "timezone": "Europe/Rome",
        "theme": {"font": "IBM Plex Sans", "size": 8, "color": INK, "accent": ACCENT},
        "parameters": parameters,
        "datasets": datasets,
        "sections": {
            "page_header": {"height": 18, "on_first_page": True, "items": [
                {"id": "title", "type": "text", "x": 0, "y": 0, "w": 186, "h": 8.5, "value": title, "style": {"size": 15, "weight": "bold"}},
                small("subtitle", 0, 9, 150, subtitle, size=8),
                small("printed", 146, 9, 40, '="Printed " & FORMAT(NOW(), "d MMM yyyy")', align="right"),
                {"id": "rule", "type": "line", "x": 0, "y": 15.5, "w": 186, "h": 0, "style": {"border": {"width": 0.5, "color": ACCENT}}},
            ]},
            "body": {"items": items},
            "page_footer": {"height": 8, "on_last_page": True, "items": [
                {"id": "foot_rule", "type": "line", "x": 0, "y": 1, "w": 186, "h": 0, "style": {"border": {"width": 0.2, "color": RULE}}},
                small("foot_name", 0, 2.5, 130, '=REPORT() & " · sample data, generated"', size=7),
                small("foot_page", 136, 2.5, 50, '="Page " & PAGE() & " of " & PAGES()', size=7, align="right"),
            ]},
        },
    }


def heading(item_id: str, y: float, text: str, **kw: object) -> dict:
    return {"id": item_id, "type": "text", "x": 0, "y": y, "w": 186, "h": 6, "value": text,
            "style": {"size": 10, "weight": "bold"}, **kw}


def margin_review(months: dict) -> dict:
    """For the directors: where the revenue and the margin of a period stand, against the same months a year
    earlier. `months` reads what the form chooses, `history` the same table for the comparison, with only
    the category: a period before the first whole one has no comparison, rather than half of one."""
    a_year_earlier = 'PARAM("first_month") - 100 >= MIN([anno_mese], "history")'

    def earlier(value: str) -> str:
        return f'SUMIF([anno_mese] >= PARAM("first_month") - 100 AND [anno_mese] <= PARAM("last_month") - 100, {value}, "history")'

    def before(value: str) -> str:
        return f"IF({a_year_earlier}, {earlier(value)})"

    def kpi(item_id: str, x: float, label: str, value: str, fmt: str, compare: str | None = None) -> dict:
        card = {"id": item_id, "type": "kpi", "dataset": "months", "x": x, "y": 14, "w": 43.5, "h": 27, "label": label, "value": value,
                "format": fmt, "sparkline": {"category": "[anno_mese]", "value": value}}
        return {**card, "compare": compare} if compare else card

    def month_list(name: str, label: str, default: int) -> dict:
        return {"name": name, "label": label, "type": "number", "required": True, "default": default,
                "choices": {"dataset": "months", "value": "[anno_mese]", "label": 'FORMAT([Month], "MMMM yyyy")'}}

    def month_of(name: str) -> str:
        return "FORMAT(" + MONTH_DATE.format(f'PARAM("{name}")') + ', "MMM yyyy")'

    fields = fields_of(months)
    by_category = [{"column": "categoria", "op": "=", "value": "{category}"}]
    margin_share = "SUM([margine]) / SUM([ricavo])"
    return report_page(
        title='=REPORT() & IF(ISNULL(PARAM("category")), "", " — " & PARAM("category"))',
        subtitle=f'={month_of("first_month")} & " to " & {month_of("last_month")} & " · fulfilled orders, net of discount"',
        parameters=[
            {"name": "category", "label": "Category", "type": "text", "required": False,
             "choices": {"dataset": "months", "value": "[categoria]"}},
            month_list("first_month", "From", 202501),
            month_list("last_month", "To", 202512),
        ],
        datasets=[
            {"name": "months", "fields": fields,
             "calculated": [{"name": "Month", "expr": MONTH_DATE.format("[anno_mese]")},
                            {"name": "MarginPct", "expr": "IF([ricavo] = 0, NULL, [margine] / [ricavo])"}],
             "source": {"kind": "datasource", "datasource_id": months["id"], "filters": by_category + [
                 {"column": "anno_mese", "op": ">=", "value": "{first_month}"},
                 {"column": "anno_mese", "op": "<=", "value": "{last_month}"}]}},
            {"name": "history", "fields": fields,
             "source": {"kind": "datasource", "datasource_id": months["id"], "filters": by_category}},
        ],
        items=[
            {"id": "headline", "type": "text", "dataset": "months", "x": 0, "y": 0, "w": 186, "h": 11, "style": {"size": 11, "can_grow": True},
             "value": f'="Revenue of " & FORMAT(SUM([ricavo]), "{EURO}") & " at a margin of " & FORMAT({margin_share}, "0.0%")'
                      f' & IF({a_year_earlier}, ", against " & FORMAT({earlier("[ricavo]")}, "{EURO}") & " and "'
                      f' & FORMAT({earlier("[margine]")} / {earlier("[ricavo]")}, "0.0%") & " in the same months a year earlier", "") & "."'},
            kpi("kpi_revenue", 0, "Revenue", "SUM([ricavo])", EURO, before("[ricavo]")),
            kpi("kpi_margin", 47.5, "Margin", "SUM([margine])", EURO, before("[margine]")),
            kpi("kpi_margin_pct", 95, "Margin %", margin_share, "0.0%"),
            kpi("kpi_kilos", 142.5, "Kilos sold", "SUM([chili])", "#,##0 kg", before("[chili]")),
            {"id": "by_month", "type": "chart", "kind": "combo", "dataset": "months", "x": 0, "y": 44, "w": 118, "h": 62,
             "title": "Revenue and margin % by month", "category": 'FORMAT([Month], "MMM yy")',
             "series": [{"name": "Revenue", "value": "SUM([ricavo])", "as": "bar", "format": EURO},
                        {"name": "Margin %", "value": margin_share, "as": "line", "axis": "right", "format": "0%"}],
             "options": {"legend": True, "format": EURO}},
            {"id": "by_category", "type": "chart", "kind": "bar", "dataset": "months", "x": 122, "y": 44, "w": 64, "h": 62,
             "title": "Margin % by category", "category": "[categoria]", "series": [{"name": "Margin %", "value": margin_share}],
             "options": {"sort": "desc", "labels": True, "max": 0.5, "format": "0%"}},
            heading("table_title", 109, "By category and month"),
            {"id": "detail", "type": "table", "dataset": "months", "x": 0, "y": 116, "w": 186, "h": 30, "title": "By category and month",
             "groups": [{"by": "[categoria]", "header": True, "footer": True, "keep_together": True}],
             "sort": [{"by": "[anno_mese]", "dir": "asc"}], "repeat_header": True, "grand_total": True, "zebra": True,
             "interactive": {"sort": True, "toggle": True},
             "columns": [
                 {"header": "Month", "value": "[Month]", "format": "MMMM yyyy", "width": 46},
                 {"header": "Revenue", "value": "[ricavo]", "format": EURO, "align": "right", "width": 30, "total": "SUM([ricavo])"},
                 {"header": "Margin", "value": "[margine]", "format": EURO, "align": "right", "width": 30, "total": "SUM([margine])"},
                 {"header": "Margin %", "value": "[MarginPct]", "format": "0.0%", "align": "right", "width": 22, "total": margin_share},
                 {"header": "Share", "value": 'PERCENT(SUM([ricavo]), "categoria")', "format": "0.0%", "align": "right", "width": 24,
                  "total": "PERCENT(SUM([ricavo]))"},
                 {"header": "vs month before", "value": "[ricavo] / PREVIOUS([ricavo]) - 1", "format": SIGNED, "align": "right", "width": 34,
                  "rules": [{"when": "[ricavo] < PREVIOUS([ricavo])", "style": {"color": RED}}]},
             ]},
            {"id": "note", "type": "text", "x": 0, "y": 149, "w": 186, "h": 8,
             "value": "Share: a month's part of the revenue of its category; on a total, the category's part of all those shown. "
                      "The arrows on the cards compare with the same months a year earlier, when the data goes back that far.",
             "style": {"size": 7, "color": MUTED, "can_grow": True}},
        ])


def agent_scorecard(agents: dict, crm: dict) -> dict:
    """For a sales manager: how the agents of an area stand, on revenue and on the contacts of the CRM. The
    Agent list follows the Area because both filter one dataset, in the order of the form; `crm` is a table
    of its own, read by LOOKUP. Two agents may share a name in two areas, so the key holds both."""
    def contacts(field: str) -> str:
        return f'LOOKUP([area] & [agente], [area] & [agente], [{field}], "crm")'

    def kpi(item_id: str, x: float, label: str, value: str, fmt: str) -> dict:
        return {"id": item_id, "type": "kpi", "dataset": "agents", "x": x, "y": 0, "w": 43.5, "h": 20, "label": label, "value": value, "format": fmt}

    filters = [{"column": "area", "op": "=", "value": "{area}"}, {"column": "agente", "op": "=", "value": "{agent}"}]
    per_order, visits = "SUM([ricavo]) / SUM([ordini])", "SUM([Visits]) / SUM([Contacts])"
    several = "COUNT() > 1"
    return report_page(
        title='=REPORT() & IF(ISNULL(PARAM("agent")), IF(ISNULL(PARAM("area")), "", " — " & PARAM("area")), " — " & PARAM("agent"))',
        subtitle="All fulfilled orders, net of discount, and the contacts logged in the CRM",
        parameters=[
            {"name": "area", "label": "Area", "type": "text", "required": False, "choices": {"dataset": "agents", "value": "[area]"}},
            {"name": "agent", "label": "Agent", "type": "text", "required": False, "choices": {"dataset": "agents", "value": "[agente]"}},
        ],
        datasets=[
            {"name": "agents", "fields": fields_of(agents),
             "calculated": [
                 {"name": "Visits", "expr": contacts("visita")},
                 {"name": "Contacts", "expr": contacts("totale")},
                 {"name": "VisitShare", "expr": "IF([Contacts] = 0, NULL, [Visits] / [Contacts])"},
                 {"name": "Size", "expr": 'IFS([ricavo] >= 1.2 * AVG([ricavo]), "Over 120%", '
                                          '[ricavo] >= 0.8 * AVG([ricavo]), "80% to 120%", "Under 80%")'}],
             "source": {"kind": "datasource", "datasource_id": agents["id"], "filters": filters}},
            {"name": "crm", "fields": fields_of(crm), "source": {"kind": "datasource", "datasource_id": crm["id"], "filters": filters}},
        ],
        items=[
            kpi("kpi_revenue", 0, "Revenue", "SUM([ricavo])", EURO),
            kpi("kpi_orders", 47.5, "Orders", "SUM([ordini])", WHOLE),
            kpi("kpi_per_order", 95, "Revenue per order", per_order, "€ #,##0.00"),
            kpi("kpi_visits", 142.5, "Field visits among contacts", visits, "0.0%"),
            {"id": "revenue_visits", "type": "chart", "kind": "scatter", "dataset": "agents", "x": 0, "y": 23, "w": 92, "h": 66,
             "title": "Revenue against field visits, a point per agent", "category": "[Visits]", "split_by": "[area]",
             "series": [{"name": "Revenue", "value": "[ricavo]"}], "options": {"legend": True, "format": EURO}},
            {"id": "contacts", "type": "chart", "kind": "column", "dataset": "crm", "x": 96, "y": 23, "w": 90, "h": 66,
             "title": "Contacts by area and kind", "category": "[area]",
             "series": [{"name": "Visits", "value": "SUM([visita])"}, {"name": "Calls", "value": "SUM([telefonata])"},
                        {"name": "Emails", "value": "SUM([email])"}, {"name": "Reminders", "value": "SUM([sollecito])"},
                        {"name": "Complaints", "value": "SUM([reclamo])"}],
             "options": {"stacked": True, "legend": True, "format": WHOLE}},
            heading("table_title", 92, "Agents by area"),
            {"id": "agents", "type": "table", "dataset": "agents", "x": 0, "y": 99, "w": 186, "h": 30, "title": "Agents by area",
             "groups": [{"by": "[area]", "header": True, "footer": True, "keep_together": True}],
             "sort": [{"by": "[ricavo]", "dir": "desc"}], "repeat_header": True, "grand_total": True, "zebra": True,
             "interactive": {"sort": True, "toggle": True},
             "columns": [
                 {"header": "Agent", "value": "[agente]", "width": 50},
                 {"header": "Revenue", "value": "[ricavo]", "format": EURO, "align": "right", "width": 26, "total": "SUM([ricavo])"},
                 {"header": "Of the area", "value": '[ricavo] / SUM([ricavo], "area")', "format": "0.0%", "align": "right", "width": 19,
                  "total": 'SUM([ricavo]) / SUM([ricavo], "area")'},
                 {"header": "Orders", "value": "[ordini]", "format": WHOLE, "align": "right", "width": 16, "total": "SUM([ordini])"},
                 {"header": "Customers", "value": "[clienti]", "format": WHOLE, "align": "right", "width": 17},
                 {"header": "Per order", "value": "[ricavo_per_ordine]", "format": "€ #,##0.00", "align": "right", "width": 22, "total": per_order},
                 {"header": "Visits", "value": "[Visits]", "format": WHOLE, "align": "right", "width": 14, "total": "SUM([Visits])"},
                 {"header": "Of contacts", "value": "[VisitShare]", "format": "0.0%", "align": "right", "width": 22, "total": visits,
                  "rules": [{"when": "[VisitShare] < 0.18", "style": {"color": RED, "weight": "bold"}},
                            {"when": "[VisitShare] >= 0.22", "style": {"color": GREEN, "weight": "bold"}}]},
             ]},
            {"id": "note", "type": "text", "x": 0, "y": 132, "w": 186, "h": 5,
             "value": "Of contacts: field visits among all the contacts in the CRM, in red under 18%, in green from 22%.",
             "style": {"size": 7, "color": MUTED}},
            heading("matrix_title", 140, "Revenue by area and size of the agent, against the average of those shown", visible=several, dataset="agents"),
            {"id": "by_size", "type": "table", "dataset": "agents", "x": 0, "y": 147, "w": 186, "h": 20, "title": "By area and size",
             "visible": several, "groups": [{"by": "[area]"}], "sort": [{"by": "[ricavo]", "dir": "desc"}], "grand_total": True,
             "columns": [{"header": "Area", "width": 42}],
             "matrix": {"columns_by": "[Size]", "value": "SUM([ricavo])", "total": True, "format": EURO}},
        ])


REPORTS = {  # name: what it builds, the tables it reads with the flows' names, what it is for
    "Margin review": (margin_review, ["Margin by Category and Month"],
                      "For the directors: revenue and margin of a period against the same months a year earlier."),
    "Agent scorecard": (agent_scorecard, ["Agent Leaderboard", "CRM Workload by Agent and Contact Type"],
                        "For a sales manager: revenue and field visits of the agents of an area. Choose an area and the agents follow it."),
}


def create_reports(project: int, outputs_in: int) -> None:
    existing = {r["name"] for r in gw.must("GET", f"/projects/{project}/reports")}
    outputs = {d["name"]: d for d in gw.must("GET", "/datasources") if d["project_id"] == outputs_in}
    for name, (build, tables, description) in REPORTS.items():
        if name in existing:
            continue
        missing = [t for t in tables if t not in outputs]
        if missing:
            log(f"report «{name}» skipped: {', '.join(missing)} missing (did the flows run?)")
            continue
        gw.must("POST", f"/projects/{project}/reports", {"name": name, "description": description, "content": build(*(outputs[t] for t in tables))})
        log(f"report created: {name}")


# ── all together ──────────────────────────────────────────────────────────────
READY = ("DONE. The «Sample» folder is ready: Flows, Private tables, Public tables, connections, views, "
         f"the reports {' and '.join(f'«{name}»' for name in REPORTS)} and the dashboard «{DASHBOARD}». "
         "No permission granted: that is the administrator's call.")


def main() -> None:
    log(f"setting up the sample data (scale «{SCALE}»)")
    prepare_databases()
    gw.wait()
    gw.login()

    sample = folder("Sample", None,
                    "Sample data: a pasta and bakery company's ERP (Postgres) and CRM (ClickHouse), plus public reference tables. "
                    "Everything here is generated. Who can see it is up to the administrator.")
    flows_dir = folder("Flows", sample, "The sample pipelines. Three of them are scheduled.")
    private = folder("Private tables", sample, "The company's own data from the ERP and the CRM, and what the flows derive from it.")
    public = folder("Public tables", sample, "Reference data anyone could publish: a calendar with Italian holidays, the twenty regions, the prices of three raw materials.")

    conn_pg = connection(sample, "Sample ERP (Postgres)", {
        "description": "The order management system: orders, order lines, products, prices, costs. Fake data.",
        "db_type": "postgresql", "host": PG["host"], "port": PG["port"], "username": PG["user"],
        "password": PG["password"], "database": PG["dbname"], "db_schema": "vendite"})
    conn_ch = connection(sample, "Sample CRM (ClickHouse)", {
        "description": "The customer relationship system: customers, sales force, contact log. Fake data.",
        "db_type": "clickhouse", "host": CH["host"], "port": CH["port"], "username": CH["user"],
        "password": CH["password"], "database": CH["db"]})

    ids = []
    for name, conn, table, descr in PRIVATE:
        ids.append(datasource(private, name, conn_pg if conn == "pg" else conn_ch, table, descr))
    for name, conn, table, descr in PUBLIC:
        ids.append(datasource(public, name, conn_pg, table, descr))
    log("waiting for the tables to finish importing…")
    by_id = wait_for_ingest(ids, WAIT_IMPORT)
    by_name = {d["name"]: d for d in by_id.values() if d["project_id"] in (private, public)}
    describe(by_name)

    engine = choose_engine()
    log(f"engine for the flows: {engine}")
    created = create_flows(flows_dir, engine, by_name, private, model_groups())
    failed = []
    if RUN_FLOWS:
        log("running the flows once, so the tables they produce exist…")
        failed = run_once(created, private)
    create_views(sample, engine, private)
    create_dashboard(sample, private)
    create_reports(sample, private)
    log(READY)
    if failed:
        sys.exit(f"{len(failed)} flows did not succeed ({', '.join(failed)}): see Runs; "
                 "starting the container again retries only those")


if __name__ == "__main__":
    main()
