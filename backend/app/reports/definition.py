"""A report's definition (`v: 1`) as the gateway stores it, read and checked.

docs/specs/reports.md, «The definition». Lengths are millimetres, colours #rrggbb. The
definition is read with pydantic (its shape, its bounds) and then every expression in it
is parsed and checked where it sits — a column's value against the fields of its dataset,
a condition wanting true or false, PAGE() only in a text — so a mistake is named with its
item, the property and the position inside the expression (`problems`). Unknown keys are
ignored: an editor newer than this engine does not break a render.
"""
from __future__ import annotations

import base64
import binascii
import re
from dataclasses import dataclass
from functools import lru_cache
from typing import Annotated, Any, Iterator, Literal, Union

from pydantic import BaseModel, ConfigDict, Field, ValidationError, field_validator, model_validator

from app.core import placeholders as ph
from app.reports import expressions as ex
from app.reports import formats

PAPER = {"A4": (210.0, 297.0), "A3": (297.0, 420.0), "A5": (148.0, 210.0), "Letter": (215.9, 279.4),
         "Legal": (215.9, 355.6)}
MAX_IMAGE_BYTES = 512 * 1024
MAX_MATRIX_COLUMNS = 60
MAX_COMMENT_INSTRUCTION, MAX_COMMENT_READS = 1000, 10  # as the gateway's (services/report_definition.py)
CHART_KINDS = ("bar", "column", "line", "area", "pie", "donut", "combo", "waterfall", "funnel", "treemap", "heatmap",
               "scatter", "gauge", "bullet", "boxplot", "interval", "density", "xy")
# The kinds whose series are the parts of one drawing, each in its place: how many, and which.
# (These three, and `xy`, are the engine's only: the gateway's validator of saved reports and
# dashboards does not list them, so only a definition built by the engine names them.)
SERIES_OF = {
    "boxplot": "exactly five series: the minimum, the first quartile, the median, the third quartile and the maximum",
    "interval": "exactly three series: the value, the low end and the high end of its interval",
    "density": "exactly one series (the height of the curve at each value of its category)",
}
_SERIES_COUNT = {"boxplot": 5, "interval": 3, "density": 1}
# The marks of an `xy` chart (docs/specs/statistical-models.md, «Charts»): its series' `as`. A
# band is a pair, its low edge then its high edge, the area between them filled.
XY_MARKS = ("point", "line", "dashed", "step", "stem", "bar", "band_low", "band_high")
MAX_XY_TARGETS_X = 4  # the vertical lines of an `xy` chart (a cross-validation's two λ)
_NAME = r"^[A-Za-z_][A-Za-z0-9_]{0,63}$"

Mm = Annotated[float, Field(ge=-1000, le=2000, allow_inf_nan=False)]
Length = Annotated[float, Field(gt=0, le=2000, allow_inf_nan=False)]
Color = Annotated[str, Field(pattern=r"^#[0-9a-fA-F]{6}$")]
Expr = Annotated[str, Field(max_length=ex.MAX_EXPRESSION_CHARS)]
Pattern = Annotated[str, Field(max_length=64)]


class _Model(BaseModel):
    model_config = ConfigDict(extra="ignore", populate_by_name=True)


class Border(_Model):
    width: float = Field(0.2, ge=0, le=5, allow_inf_nan=False)
    color: Color = "#1f2933"


class Style(_Model):
    size: float | None = Field(None, ge=4, le=96, allow_inf_nan=False)  # points
    weight: Literal["normal", "semibold", "bold", 400, 600, 700] | None = None
    italic: bool | None = None
    color: Color | None = None
    background: Color | None = None
    align: Literal["left", "center", "right"] | None = None
    valign: Literal["top", "middle", "bottom"] | None = None
    padding: float | None = Field(None, ge=0, le=50, allow_inf_nan=False)
    border: Border | None = None
    radius: float | None = Field(None, ge=0, le=50, allow_inf_nan=False)
    format: Pattern | None = None
    can_grow: bool = False


class PageSize(_Model):
    w: Length
    h: Length


class Page(_Model):
    size: Literal["A4", "A3", "A5", "Letter", "Legal"] | PageSize = "A4"
    orientation: Literal["portrait", "landscape"] = "portrait"
    margins: list[Annotated[float, Field(ge=0, le=200, allow_inf_nan=False)]] = Field(
        default_factory=lambda: [15.0, 12.0, 15.0, 12.0], min_length=4, max_length=4)

    def dimensions(self) -> tuple[float, float]:
        w, h = PAPER[self.size] if isinstance(self.size, str) else (self.size.w, self.size.h)
        return (max(w, h), min(w, h)) if self.orientation == "landscape" else (w, h)


class Theme(_Model):
    font: str = "IBM Plex Sans"
    size: float = Field(9, ge=5, le=24, allow_inf_nan=False)
    color: Color = "#1f2933"
    accent: Color = "#3b5bdb"


class Choices(_Model):
    values: list[Any] | None = Field(None, max_length=1000)
    dataset: str | None = None
    value: Expr | None = None
    label: Expr | None = None


class Parameter(_Model):
    name: str = Field(pattern=_NAME)
    label: str = Field("", max_length=200)
    type: Literal["text", "number", "date", "boolean"] = "text"
    multi: bool = False
    required: bool = False
    default: Any = None
    choices: Choices | None = None

    @field_validator("name")
    @classmethod
    def _not_builtin(cls, v: str) -> str:
        if v in ph.BUILTINS or v in ph.OUTPUT_TEXT or v in ph.OUTPUT_ALIASES:
            raise ValueError(f"«{v}» is a placeholder of Tabularia ({{{v}}}): choose another name")
        return v


class FieldInfo(_Model):
    name: str = Field(min_length=1, max_length=256)
    type: str = Field("", max_length=200)
    # of a dataset that asks a semantic model, what the column is: {"role": "attribute" | "measure", "reagg": "sum" | "min" |
    # "max" | None, "many": bool} (the gateway writes it at every save, docs/specs/semantic-model-consumers.md)
    model: dict | None = None


class Calculated(_Model):
    name: str = Field(min_length=1, max_length=256)
    expr: Expr


class Dataset(_Model):
    name: str = Field(pattern=_NAME)
    source: dict = Field(default_factory=dict)
    fields: list[FieldInfo] = Field(default_factory=list, max_length=2000)
    calculated: list[Calculated] = Field(default_factory=list, max_length=200)


class _Item(_Model):
    id: str = Field(min_length=1, max_length=64)
    x: Mm = 0
    y: Mm = 0
    w: Length = 10
    h: Length = 10
    style: Style = Field(default_factory=Style)
    visible: Expr | None = None
    # the body's row of this item is never the last on a page: it goes to the next page with the block under it (a
    # heading and the words that introduce a table). Set by the engine's own layouts (statistics, models); the
    # designer does not offer it, and a report without it is laid out where its items are
    keep_with_next: bool = False
    # the body's row of this item takes no room when nothing of it is shown (every item of the row hidden and asking for
    # it): a panel of the decomposition's report for an IMF the run did not find. The engine's own layouts only, as
    # keep_with_next; a row a person placed keeps its place, shown or not
    collapse_hidden: bool = False


class TextItem(_Item):
    type: Literal["text"]
    value: str = Field("", max_length=ex.MAX_EXPRESSION_CHARS)
    dataset: str | None = None


class ImageItem(_Item):
    type: Literal["image"]
    asset: str = Field("", max_length=(MAX_IMAGE_BYTES * 4) // 3 + 64)  # empty: nothing is drawn
    fit: Literal["contain", "cover", "stretch"] = "contain"


class LineItem(_Item):
    type: Literal["line"]
    w: Mm = 10  # a line goes from (x, y) to (x + w, y + h): either may be 0 or negative
    h: Mm = 0


class RectItem(_Item):
    type: Literal["rect"]


class Rule(_Model):
    when: Expr
    style: Style = Field(default_factory=Style)


class Column(_Model):
    header: str = Field("", max_length=500)
    # a table's columns need one; a matrix's first column gives only its header, width and
    # style (its rows are the groups' labels), so there it may be left out
    value: Expr | None = None
    width: float | None = Field(None, gt=0, le=2000, allow_inf_nan=False)
    align: Literal["left", "center", "right"] | None = None
    format: Pattern | None = None
    total: Expr | None = None
    style: Style = Field(default_factory=Style)
    rules: list[Rule] = Field(default_factory=list, max_length=20)


class Group(_Model):
    by: Expr
    name: str | None = Field(None, max_length=100)  # how an aggregate names it; a plain [field] is named by the field
    label: Expr | None = None
    header: bool = True
    footer: bool = True
    page_break: Literal["none", "between", "after"] = "none"
    sort: Literal["asc", "desc"] = "asc"
    keep_together: bool = True


class SortKey(_Model):
    by: Expr
    dir: Literal["asc", "desc"] = "asc"


class Matrix(_Model):
    columns_by: Expr | list[Expr]
    value: Expr
    total: bool = True
    format: Pattern | None = None
    width: float | None = Field(None, gt=0, le=500, allow_inf_nan=False)

    @field_validator("columns_by")
    @classmethod
    def _levels(cls, v: str | list[str]) -> str | list[str]:
        if isinstance(v, list) and not 1 <= len(v) <= 3:
            raise ValueError("a matrix has one to three levels of columns")
        return v

    @property
    def levels(self) -> list[str]:
        return self.columns_by if isinstance(self.columns_by, list) else [self.columns_by]


class Interactive(_Model):
    sort: bool = False
    toggle: bool = False


class TableItem(_Item):
    type: Literal["table"]
    dataset: str
    title: str | None = Field(None, max_length=100)
    columns: list[Column] = Field(default_factory=list, max_length=60)
    groups: list[Group] = Field(default_factory=list, max_length=6)
    detail: bool = True
    sort: list[SortKey] = Field(default_factory=list, max_length=10)
    filter: Expr | None = None
    repeat_header: bool = True
    grand_total: bool = False
    zebra: bool = False
    matrix: Matrix | None = None
    interactive: Interactive = Field(default_factory=Interactive)
    # a short table is never split across two pages: when it does not fit what is left of a page, it starts on the next one
    # whole, rather than leave its header and a row or two at the page's foot. Only a table of at most half a page (measured
    # where it is laid out); a longer one breaks as any table. Set by the engine's own layouts on their short tables (the
    # models' GARCH and risk reports), as keep_with_next; the designer does not offer it
    keep_whole: bool = False
    # which outputs hold the table: `pages` (the pdf, the screen and the email: not the Excel file), `sheet` (the Excel file only: its
    # sheet holds what the pages would print in part, as the full posterior summary of a Bayesian model's report). Set by the
    # engine's own layouts; the designer does not offer it, and a table without it is in every output
    only: Literal["pages", "sheet"] | None = None


class Series(_Model):
    value: Expr
    name: str = Field("", max_length=200)
    # bar and line for a combo; the marks of XY_MARKS for an `xy` chart only
    as_: Literal["bar", "line", "point", "dashed", "step", "stem", "band_low", "band_high"] | None = Field(None, alias="as")
    axis: Literal["left", "right"] = "left"
    format: Pattern | None = None  # its values', and its axis's; none: the chart's
    label: Expr | None = None  # `xy` only: the text written beside a point (a row's number), none for most
    color: Color | None = None  # `xy` only: the series' fixed colour (a beeswarm's ramp), none: the palette's
    width: float | None = Field(None, ge=0.3, le=4, allow_inf_nan=False)  # `xy` only: a line's width in px (a thin line among thin ones), none: 1.5


class ChartOptions(_Model):
    stacked: bool = False
    labels: bool = False
    legend: bool | None = None
    sort: Literal["none", "asc", "desc"] = "none"
    # what `sort` compares, worked out on each category's rows (an axis of written months: LAST([date]));
    # none: the first series' value
    sort_by: Expr | None = None
    top: int | None = Field(None, ge=1, le=500)
    min: float | None = Field(None, allow_inf_nan=False)
    max: float | None = Field(None, allow_inf_nan=False)
    target: float | Expr | None = None
    bands: list[Annotated[float, Field(allow_inf_nan=False)]] = Field(default_factory=list, max_length=10)
    format: Pattern | None = None
    # `xy` only: the target's line drawn at −target too (a correlogram's bounds); vertical lines;
    # the line y = x; both axes from 0 to 1 on a square plot (probabilities against rates: the line
    # y = x at 45°); x as days since 1970-01-01, an axis of dates; a logarithmic x axis
    mirror: bool = False
    target_x: list[float | Expr] | float | Expr | None = None
    diagonal: bool = False
    unit_square: bool = False
    x_time: bool = False
    log_x: bool = False
    # `xy` only: the numbers of the x axis in their own pattern (days under a lift in %); none: the chart's `format`
    x_format: Pattern | None = None
    # `xy` only: the y axis shows names: at each whole number j, this expression's value on the first
    # drawn row whose ROUND(y) is j (a beeswarm's predictors); the axis runs from 0.5 to the largest j + 0.5
    y_categories: Expr | None = None
    # `interval`: its value axis on a logarithmic scale (odds and hazard ratios, a line at 1)
    log: bool = False
    # `interval`: the values written above their dots instead of beside them, clear of a target line they are near (a
    # relative error of 1.01 by its line at 1)
    labels_above: bool = False
    # `heatmap`: the colour scale's two ends whatever the cells' values (a probability's map from 0 to 1). The engine's
    # layouts only: not `min` and `max`, which the designer hides for a heatmap but keeps from a gauge it was before
    fixed_scale: list[Annotated[float, Field(allow_inf_nan=False)]] | None = Field(None, min_length=2, max_length=2)

    def targets_x(self) -> list[float | str]:
        t = self.target_x
        return [] if t is None else list(t) if isinstance(t, list) else [t]


class ChartItem(_Item):
    type: Literal["chart"]
    dataset: str
    kind: Literal[CHART_KINDS]  # type: ignore[valid-type]
    category: Expr | None = None
    series: list[Series] = Field(default_factory=list, max_length=12)
    split_by: Expr | None = None
    filter: Expr | None = None  # the rows the chart draws, as a table's
    title: str | None = Field(None, max_length=200)
    options: ChartOptions = Field(default_factory=ChartOptions)


class Sparkline(_Model):
    category: Expr
    value: Expr


class KpiItem(_Item):
    type: Literal["kpi"]
    dataset: str
    label: str = Field("", max_length=200)
    value: Expr
    compare: Expr | None = None
    format: Pattern | None = None
    sparkline: Sparkline | None = None


class CommentItem(_Item):
    """A text the gateway has a model write on the numbers of other items (docs/specs/ai-comment.md):
    here it has no numbers of its own."""
    type: Literal["comment"]
    title: str | None = Field(None, max_length=200)
    instruction: str = Field("", max_length=MAX_COMMENT_INSTRUCTION)
    reads: list[str] = Field(min_length=1, max_length=MAX_COMMENT_READS)


Item = Annotated[Union[TextItem, ImageItem, LineItem, RectItem, TableItem, ChartItem, KpiItem, CommentItem],
                 Field(discriminator="type")]
GROWING = ("table",)  # items that grow with their data and take their row alone
COMMENTED = ("kpi", "chart", "table")  # what a comment reads
MIN_COMMENT_WIDTH = 40  # mm: at the smallest size the template has, 1,500 characters fit a page


class Band(_Model):
    height: float = Field(0, ge=0, le=500, allow_inf_nan=False)
    on_first_page: bool = True
    on_last_page: bool = True
    items: list[Item] = Field(default_factory=list, max_length=200)


class Body(_Model):
    items: list[Item] = Field(default_factory=list, max_length=500)


class Sections(_Model):
    page_header: Band = Field(default_factory=Band)
    body: Body = Field(default_factory=Body)
    page_footer: Band = Field(default_factory=Band)


class Report(_Model):
    v: Literal[1] = 1
    page: Page = Field(default_factory=Page)
    locale: Literal[formats.LOCALES] = "en"  # type: ignore[valid-type]
    timezone: str = "UTC"
    theme: Theme = Field(default_factory=Theme)
    parameters: list[Parameter] = Field(default_factory=list, max_length=50)
    datasets: list[Dataset] = Field(default_factory=list, max_length=20)
    sections: Sections = Field(default_factory=Sections)

    @field_validator("timezone")
    @classmethod
    def _zone(cls, v: str) -> str:
        try:
            ph.zone(v)
        except ph.PlaceholderError as e:
            raise ValueError(str(e)) from None
        return v or "UTC"

    @model_validator(mode="after")
    def _consistent(self) -> "Report":
        for what, names in (("dataset", [d.name for d in self.datasets]),
                            ("parameter", [p.name for p in self.parameters]),
                            ("item", [it.id for _, it in self.items()])):
            seen: set[str] = set()
            for n in names:
                if n in seen:
                    raise ValueError(f"two {what}s are called «{n}»: names must be unique")
                seen.add(n)
        w, h = self.page.dimensions()
        top, right, bottom, left = self.page.margins
        hh, fh = self.sections.page_header.height, self.sections.page_footer.height
        if left + right >= w - 10 or top + bottom + hh + fh >= h - 10:
            raise ValueError("the margins, the page header and the page footer leave no room for the body")
        return self

    def items(self) -> Iterator[tuple[str, Any]]:
        """Every item with the section it is in."""
        for section in ("page_header", "body", "page_footer"):
            for it in getattr(self.sections, section).items:
                yield section, it

    def dataset(self, name: str) -> Dataset | None:
        return next((d for d in self.datasets if d.name == name), None)


# ── problems ─────────────────────────────────────────────────────────────────
@dataclass(frozen=True)
class Problem:
    """A mistake in a definition: the item it is in (None: the report, a dataset, a
    parameter), the property, and for an expression the position (0 = first character)."""

    message: str
    item: str | None = None
    field: str = ""
    pos: int | None = None
    length: int = 0
    code: str = ""  # what a tile says it is when this stops it ("not_additive"); none: the usual one

    def as_dict(self) -> dict:
        out = {"item": self.item, "field": self.field, "pos": self.pos, "length": self.length, "message": self.message}
        if self.code:
            out["code"] = self.code
        return out

    def __str__(self) -> str:
        where = []
        if self.item:
            where.append(f"item «{self.item}»")
        if self.field:
            where.append(self.field)
        at = f" (at character {self.pos + 1})" if self.pos is not None else ""
        return f"{', '.join(where)}: {self.message}{at}" if where else f"{self.message}{at}"


class DefinitionError(ValueError):
    def __init__(self, problems: list[Problem]):
        super().__init__(str(problems[0]) if problems else "the definition is not valid")
        self.problems = problems


def _path(loc: tuple) -> str:
    out = ""
    for part in loc:
        if isinstance(part, int):
            out += f"[{part}]"
        else:
            out += ("." if out else "") + str(part)
    return out


def _structure_problems(raw: dict, e: ValidationError) -> list[Problem]:
    problems = []
    for err in e.errors()[:20]:
        loc = tuple(err.get("loc") or ())
        item = None
        # sections.<band>.items.<i>.<type>.<field>: the item's id, and the property after it
        if len(loc) >= 4 and loc[0] == "sections" and loc[2] == "items" and isinstance(loc[3], int):
            try:
                item = raw["sections"][loc[1]]["items"][loc[3]].get("id")
            except (KeyError, IndexError, TypeError, AttributeError):
                item = None
            rest = loc[5:] if len(loc) > 4 and isinstance(loc[4], str) and loc[4] in (
                "text", "image", "line", "rect", "table", "chart", "kpi", "comment") else loc[4:]
            problems.append(Problem(err["msg"].removeprefix("Value error, "), item, _path(rest)))
            continue
        problems.append(Problem(err["msg"].removeprefix("Value error, "), None, _path(loc)))
    return problems


def load(raw: dict) -> Report:
    """The definition read; DefinitionError with every mistake of shape it has."""
    if not isinstance(raw, dict):
        raise DefinitionError([Problem("the definition is not an object")])
    try:
        return Report.model_validate(raw)
    except ValidationError as e:
        raise DefinitionError(_structure_problems(raw, e)) from None


@lru_cache(maxsize=4096)
def parse(text: str) -> ex.Node:
    """The tree of an expression, parsed once per text (it is immutable). A leading «=», as
    a spreadsheet's formula starts, is allowed (no expression starts with it): it becomes a
    space, so the positions of the mistakes stay those of the text."""
    if text.lstrip().startswith("="):
        text = text.replace("=", " ", 1)
    return ex.parse(text)


def group_names(groups: list[Group]) -> tuple[str | None, ...]:
    """The name of each group of a table: its own, or the field it groups by; a group by an
    expression has none until it is given one."""
    out: list[str | None] = []
    for g in groups:
        name = (g.name or "").strip() or None
        if name is None:
            try:
                node = parse(g.by)
            except ex.ExpressionError:
                node = None
            name = node.name if isinstance(node, ex.Field) else None
        out.append(name)
    return tuple(out)


# ── the additive rules of a dataset made from a model ────────────────────────
# docs/specs/semantic-model-consumers.md, «Additive measures». A dataset of a model is the answer at a grain; an
# aggregate that groups it more coarsely re-aggregates the column, which is exact only for a measure that adds up.
NOT_ADDITIVE = "not_additive"


@dataclass(frozen=True)
class ModelColumn:
    """What a column of a model's dataset is: `role` ("attribute" or "measure"), how a measure rolls up (`reagg`: "sum",
    "min", "max" or None), and whether an attribute is beyond a many-to-many join."""

    role: str
    reagg: str | None = None
    many: bool = False


def _constant(node: ex.Node) -> float | None:
    """The value of a constant made of numeric literals and `+ - * /`; None when it is not one."""
    if isinstance(node, ex.Lit):
        v = node.value
        return None if isinstance(v, bool) or not isinstance(v, (int, float)) else float(v)
    if isinstance(node, ex.Unary) and node.op == "-":
        v = _constant(node.arg)
        return None if v is None else -v
    if isinstance(node, ex.Binary) and node.op in ("+", "-", "*", "/"):
        a, b = _constant(node.left), _constant(node.right)
        if a is None or b is None:
            return None
        if node.op == "/":
            return None if b == 0 else a / b
        return {"+": a + b, "-": a - b, "*": a * b}[node.op]
    return None


def _linear(node: ex.Node, cols: dict[str, ModelColumn]) -> bool:
    """A linear combination, with literal coefficients and no constant term, of columns that are `sum`."""
    if isinstance(node, ex.Field):
        c = cols.get(node.name)
        return c is not None and c.role == "measure" and c.reagg == "sum"
    if isinstance(node, ex.Unary):
        return node.op == "-" and _linear(node.arg, cols)
    if isinstance(node, ex.Binary):
        if node.op in ("+", "-"):
            return _linear(node.left, cols) and _linear(node.right, cols)
        if node.op == "*":
            return (_constant(node.left) is not None and _linear(node.right, cols)) or \
                   (_constant(node.right) is not None and _linear(node.left, cols))
        if node.op == "/":
            d = _constant(node.right)
            return d is not None and d != 0 and _linear(node.left, cols)
    return False


def _has_aggregate(node: ex.Node) -> bool:
    return any(c.name in ex.AGGREGATES or c.name in ("PERCENT", "RUNNING", "LOOKUP") for c in ex.calls_in(node))


def _live_column(c: dict) -> ModelColumn | None:
    role, reagg = c.get("role"), c.get("reagg")
    if role not in ("attribute", "measure"):
        return None
    return ModelColumn(role, reagg if reagg in ("sum", "min", "max") and role == "measure" else None, bool(c.get("many")))


def model_columns(d: Dataset, live: dict[str, dict] | None = None) -> dict[str, ModelColumn]:
    """The columns of a dataset that asks a semantic model, with what the gateway wrote of each and what its calculated
    fields are: one reading a measure column is a measure, `sum` when it is one `sum` column times a literal, the
    class of the column it is when it is only that column, and not additive otherwise. Empty for any other dataset.
    `live`: what the model says of its columns now ({name: {"role", "reagg", "many"}}, app/reports/data.py `live_classes`),
    when the data was read: where it differs from what was saved, the stricter of the two stands."""
    if d.source.get("kind") != "semantic_model":
        return {}
    cols: dict[str, ModelColumn] = {}
    for f in d.fields:
        m = f.model
        if isinstance(m, dict) and m.get("role") in ("attribute", "measure"):
            reagg = m.get("reagg")
            cols[f.name] = ModelColumn(m["role"], reagg if reagg in ("sum", "min", "max") else None, bool(m.get("many")))
    for n, raw in (live or {}).items():
        now = _live_column(raw) if isinstance(raw, dict) else None
        if now is None:
            continue
        kept = cols.get(n)
        if kept is None or kept.role != now.role:
            cols[n] = now
        elif now.role == "measure":
            cols[n] = ModelColumn("measure", kept.reagg if kept.reagg == now.reagg else None)
        else:
            cols[n] = ModelColumn("attribute", None, kept.many or now.many)
    for c in d.calculated:
        try:
            node = parse(c.expr)
        except ex.ExpressionError:
            continue
        reads = [cols[n] for n in ex.fields_of(node) if n in cols]
        if not any(r.role == "measure" for r in reads):
            cols[c.name] = ModelColumn("attribute")
        elif isinstance(node, ex.Field):
            cols[c.name] = ModelColumn("measure", cols[node.name].reagg)
        elif not _has_aggregate(node) and _linear(node, cols) and len({n for n in ex.fields_of(node) if n in cols}) == 1:
            # one column only, scaled: `[Ricavi] - [Costi]` is NULL in a row where either is (a cell with nothing to
            # add), so its sum would lose the other one there (app/semantic/additive.py says the same of the model's)
            cols[c.name] = ModelColumn("measure", "sum")
        else:
            cols[c.name] = ModelColumn("measure", None)
    return cols


def model_attributes(d: Dataset, cols: dict[str, ModelColumn], live: dict[str, dict] | None = None) -> list[str]:
    """The attributes of a model's dataset: what its source lists, what its fields say and what the model answers."""
    named = d.source.get("attributes")
    out = [a for a in named if isinstance(a, str)] if isinstance(named, list) else []
    out += [n for n, c in cols.items() if c.role == "attribute" and n not in out and any(f.name == n for f in d.fields)]
    out += [n for n, c in (live or {}).items() if isinstance(c, dict) and c.get("role") == "attribute" and n not in out]
    return out


def model_aliases(d: Dataset, cols: dict[str, ModelColumn], attrs: list[str]) -> dict[str, str]:
    """The calculated fields of a dataset that are no more than an attribute (`Anno2 = [Anno]`): they key a group as it does."""
    out: dict[str, str] = {}
    for c in d.calculated:
        try:
            node = parse(c.expr)
        except ex.ExpressionError:
            continue
        if isinstance(node, ex.Field):
            base = out.get(node.name, node.name)
            if base in attrs:
                out[c.name] = base
    return out


def not_additive_columns(report: Report, live: dict[str, dict[str, dict]] | None = None) -> dict[str, frozenset[str]]:
    """Per dataset of a model, its measure columns that are never re-aggregated: what the run counts rows of."""
    out: dict[str, frozenset[str]] = {}
    for d in report.datasets:
        bad = frozenset(n for n, c in model_columns(d, (live or {}).get(d.name)).items()
                        if c.role == "measure" and c.reagg is None)
        if bad:
            out[d.name] = bad
    return out


def measure_columns(report: Report, live: dict[str, dict[str, dict]] | None = None) -> dict[str, frozenset[str]]:
    """Per dataset of a model, all its measure columns."""
    out: dict[str, frozenset[str]] = {}
    for d in report.datasets:
        got = frozenset(n for n, c in model_columns(d, (live or {}).get(d.name)).items() if c.role == "measure")
        if got:
            out[d.name] = got
    return out


def model_guards(report: Report, live: dict[str, dict[str, dict]] | None = None) -> dict[str, tuple]:
    """What the run's backstop reads (frames.Family, expressions.additive_net): per dataset of a model, its measures that do
    not add up, its attributes beyond a many-to-many join, and all its measures."""
    bad, many, measures = not_additive_columns(report, live), many_columns(report, live), measure_columns(report, live)
    return {n: (bad.get(n, frozenset()), many.get(n, frozenset()), measures.get(n, frozenset()))
            for n in measures.keys() | many.keys()}


def many_columns(report: Report, live: dict[str, dict[str, dict]] | None = None) -> dict[str, frozenset[str]]:
    """Per dataset of a model, its attributes beyond a many-to-many join: no group of the run may hold two of their values."""
    out: dict[str, frozenset[str]] = {}
    for d in report.datasets:
        many = frozenset(n for n, c in model_columns(d, (live or {}).get(d.name)).items() if c.role == "attribute" and c.many)
        if many:
            out[d.name] = many
    return out


def _aggregates(node: ex.Node, mode: str = "here", ref: ex.Call | str | None = None) -> Iterator[tuple[ex.Call, str, Any]]:
    """The aggregates an expression writes, each with where its rows are (one never holds another): "here", the place it
    is written in; "running", the rows a RUNNING goes over; "up", a PERCENT's denominator (`ref`: the group it names, if
    any); "lookup", the rows of a LOOKUP's key (`ref`: the LOOKUP)."""
    if isinstance(node, ex.Call):
        if node.name in ex.AGGREGATES:
            yield node, mode, ref
        elif node.name == "RUNNING":
            for a in node.args:
                yield from _aggregates(a, "running", None)
        elif node.name == "PERCENT":
            group = node.args[1].value if len(node.args) > 1 and isinstance(node.args[1], ex.Lit) else None
            yield from _aggregates(node.args[0], mode, ref)
            yield from _aggregates(node.args[0], "up", group)
        elif node.name == "LOOKUP":
            yield from _aggregates(node.args[0], mode, ref)
            yield from _aggregates(node.args[2], "lookup", node)
        else:
            for a in node.args:
                yield from _aggregates(a, mode, ref)
    elif isinstance(node, ex.Unary):
        yield from _aggregates(node.arg, mode, ref)
    elif isinstance(node, ex.Binary):
        yield from _aggregates(node.left, mode, ref)
        yield from _aggregates(node.right, mode, ref)


def _bare_fields(node: ex.Node) -> Iterator[ex.Field]:
    """The columns an expression reads outside any aggregate (and outside PERCENT, RUNNING and LOOKUP, whose arguments are
    aggregates): where the rows of a group are reduced to one, what a bare column gives is its first row's."""
    if isinstance(node, ex.Field):
        yield node
    elif isinstance(node, ex.Call):
        if node.name in ex.AGGREGATES or node.name in ("PERCENT", "RUNNING", "LOOKUP"):
            return
        for a in node.args:
            yield from _bare_fields(a)
    elif isinstance(node, ex.Unary):
        yield from _bare_fields(node.arg)
    elif isinstance(node, ex.Binary):
        yield from _bare_fields(node.left)
        yield from _bare_fields(node.right)


def _lookups(node: ex.Node) -> Iterator[ex.Call]:
    """The LOOKUPs an expression writes."""
    if isinstance(node, ex.Call):
        if node.name == "LOOKUP":
            yield node
        for a in node.args:
            yield from _lookups(a)
    elif isinstance(node, ex.Unary):
        yield from _lookups(node.arg)
    elif isinstance(node, ex.Binary):
        yield from _lookups(node.left)
        yield from _lookups(node.right)


_TYPE_NAMES = {ex.NUM: "number", ex.TEXT: "text", ex.DATE: "date", ex.DATETIME: "datetime", ex.BOOL: "boolean"}
_PARAM_TYPES = {"text": ex.TEXT, "number": ex.NUM, "date": ex.DATE, "boolean": ex.BOOL}


class _Checks:
    """Collects the problems of the expressions of a definition."""

    def __init__(self, report: Report, columns: dict[str, dict[str, str]] | None, any_field: bool = False,
                 live: dict[str, dict[str, dict]] | None = None):
        self.report = report
        self.problems: list[Problem] = []
        params = {p.name: (ex.LIST if p.multi else _PARAM_TYPES[p.type]) for p in report.parameters}
        # the fields of every dataset: what the data has (at render time) or what the
        # editor last saw; none listed, or `any_field`, = not known, and any name passes
        self.fields: dict[str, dict[str, str] | None] = {}
        for d in report.datasets:
            if any_field:
                self.fields[d.name] = None
            elif columns is not None and d.name in columns:
                self.fields[d.name] = dict(columns[d.name])
            else:
                self.fields[d.name] = {f.name: f.type for f in d.fields} or None
        self.params = params
        # the datasets that ask a model: their columns, and the attributes their rows are one of each
        live = live or {}
        self.model_cols = {d.name: cols for d in report.datasets if (cols := model_columns(d, live.get(d.name)))}
        self.model_attrs = {d.name: model_attributes(d, self.model_cols[d.name], live.get(d.name)) for d in report.datasets
                            if d.name in self.model_cols}
        self.model_alias = {d.name: model_aliases(d, self.model_cols[d.name], self.model_attrs[d.name])
                            for d in report.datasets if d.name in self.model_cols}
        self._said: set[tuple] = set()
        for d in report.datasets:
            known = self.fields[d.name]
            for i, c in enumerate(d.calculated):
                t = self.expr(c.expr, None, f"datasets[{d.name}].calculated[{i}]", self.env(d.name, running=False))
                if known is not None:
                    known[c.name] = _TYPE_NAMES.get(t or "", "")

    def env(self, dataset: str | None, **kw: Any) -> ex.Env:
        return ex.Env(fields=self.fields.get(dataset) if dataset else {}, dataset=dataset,
                      datasets=self.fields, params=self.params, **kw)

    def expr(self, text: str | None, item: str | None, where: str, env: ex.Env, offset: int = 0,
             points: list[list[str]] | None = None, scopes: tuple[tuple[str | None, str], ...] = (),
             running: list[list[str]] | None = None, up: list[list[str]] | None = None, bare: bool = False) -> str | None:
        """Checks an expression. `bare`: a column read outside an aggregate is read where the rows of a group are reduced to
        one (a KPI, a chart's series, a total, a group's label), so it is judged as an aggregate over it. `points`: where its aggregates are worked out, each as the keys (expressions) of the groups
        whose rows an aggregate reads there (a table's footer of a level, a chart's categories...); none: the whole dataset,
        an empty list: nowhere (a total that is never shown). `scopes`: the (name, key) of the table's groups, outermost
        first, for an aggregate that names one. `running`: where the rows a RUNNING goes over are, `up`: where a PERCENT's
        denominator is, when they are not `points`."""
        if text is None:
            return None
        try:
            node = parse(text)
            t = ex.check(node, env)
        except ex.ExpressionError as e:
            self.problems.append(Problem(e.message, item, where, e.pos + offset, e.length))
            return None
        if self.model_cols and env.aggregates:
            self.additive(node, item, where, env.dataset, offset, [[]] if points is None else points, scopes, running, up, bare)
        return t

    def additive(self, node: ex.Node, item: str | None, where: str, dataset: str | None, offset: int,
                 points: list[list[Any]], scopes: tuple[tuple[str | None, str], ...],
                 running: list[list[Any]] | None = None, up: list[list[Any]] | None = None, bare: bool = False) -> None:
        """The aggregates of an expression over a column of a model's dataset: one over a measure that does not add up is
        allowed only when every group is one row of the dataset; an attribute beyond a many-to-many join stays in the
        grouping (docs/specs/semantic-model-consumers.md, «Additive measures»)."""
        names = [n for n, _ in scopes]
        for call, mode, ref in _aggregates(node):
            target, where_points = dataset, points
            if mode == "running":
                where_points = points if running is None else running
            elif mode == "up":
                if ref is None:
                    where_points = points if up is None else up
                elif ref in names:
                    where_points = [[by for _, by in scopes[:names.index(ref) + 1]]]
                else:
                    continue  # outside the group it names there is no denominator
            elif mode == "lookup":
                lookup = ref
                if len(lookup.args) > 3 and isinstance(lookup.args[3], ex.Lit):
                    target = lookup.args[3].value
                where_points = [[lookup.args[1]]]  # the rows of the key
            if mode in ("here", "running"):
                named = ex.scope_name(call, self.fields, names)
                if named is not None:
                    if named in self.fields:
                        target, where_points = named, [[]]
                    elif named in names:
                        where_points = [[by for _, by in scopes[:names.index(named) + 1]]]
            cols = self.model_cols.get(target or "")
            if not cols:
                continue
            read = sorted(n for a in call.args for n in ex.fields_of(a) if n in cols and cols[n].role == "measure")
            attrs = self.model_attrs.get(target, [])
            alias = self.model_alias.get(target, {})
            many = [a for a in attrs if cols.get(a) is not None and cols[a].many]
            for pt in where_points:
                keys = set()
                for k in pt:
                    n = self._parsed(k) if isinstance(k, str) else k
                    if isinstance(n, ex.Field):
                        keys.add(alias.get(n.name, n.name))
                for name in read:
                    if cols[name].reagg is None and attrs and not set(attrs) <= keys:
                        self._refuse(call, item, where, offset, (
                            f"«{name}» cannot be summed or averaged across rows of the model: add a dataset of the model at the "
                            "grain of this element"))
                    for a in many:
                        if a not in keys:
                            self._refuse(call, item, where, offset, (
                                f"«{a}» of the dataset «{target}» is beyond a many-to-many join, so its rows overlap and «{name}» "
                                f"cannot be added across them: keep «{a}» in the grouping of this element, or ask the model "
                                f"without «{a}»"))

        if bare:
            for f in _bare_fields(node):
                self._bare(f, dataset, points, item, where, offset)
        # what a LOOKUP gives of a key that more than one row has is its first row's
        for lk in _lookups(node):
            if len(lk.args) < 3:
                continue
            target = dataset
            if len(lk.args) > 3 and isinstance(lk.args[3], ex.Lit) and isinstance(lk.args[3].value, str):
                target = lk.args[3].value
            for f in _bare_fields(lk.args[2]):
                self._bare(f, target, [[lk.args[1]]], item, where, offset)

    def _bare(self, f: ex.Field, dataset: str | None, points: list[list[Any]], item: str | None, where: str, offset: int) -> None:
        """A column read where the rows of a group are reduced to one (outside an aggregate): its first row's, so judged as the
        aggregate it stands for."""
        cols = self.model_cols.get(dataset or "")
        if not cols:
            return
        attrs = self.model_attrs.get(dataset, [])
        alias = self.model_alias.get(dataset, {})
        c = cols.get(f.name)
        # only a measure that does not add up: a plain read of one that does is the cell's, always allowed
        if c is None or c.role != "measure" or c.reagg is not None:
            return
        for pt in points:
            keys = set()
            for k in pt:
                n = self._parsed(k) if isinstance(k, str) else k
                if isinstance(n, ex.Field):
                    keys.add(alias.get(n.name, n.name))
            if attrs and not set(attrs) <= keys:
                self._refuse(f, item, where, offset, (
                    f"«{f.name}» cannot be summed or averaged across rows of the model: add a dataset of the model at the "
                    "grain of this element"))

    @staticmethod
    def _parsed(text: str) -> ex.Node | None:
        try:
            return parse(text)
        except ex.ExpressionError:
            return None

    def _refuse(self, call: ex.Call, item: str | None, where: str, offset: int, message: str) -> None:
        key = (item, where, call.pos + offset, message)
        if key not in self._said:
            self._said.add(key)
            self.problems.append(Problem(message, item, where, call.pos + offset, max(call.end - call.pos, 0), NOT_ADDITIVE))

    def pattern(self, pattern: str | None, item: str | None, where: str) -> None:
        if pattern:
            try:
                formats.check_pattern(pattern)
            except formats.FormatError as e:
                self.problems.append(Problem(str(e), item, where))

    def dataset_of(self, item: Any, where: str) -> str | None:
        name = getattr(item, "dataset", None)
        if name is None:
            return self.report.datasets[0].name if len(self.report.datasets) == 1 else None
        if self.report.dataset(name) is None:
            self.problems.append(Problem(f"there is no dataset «{name}»", item.id, where))
            return None
        return name

    def run(self) -> list[Problem]:
        r = self.report
        for i, p in enumerate(r.parameters):
            self.parameter(i, p)
        for section, it in r.items():
            self.item(section, it)
        return self.problems

    def parameter(self, i: int, p: Parameter) -> None:
        where = f"parameters[{p.name}]"
        if isinstance(p.default, str) and "{" in p.default:
            try:
                ph.check(p.default)
            except ph.PlaceholderError as e:
                self.problems.append(Problem(str(e), None, f"{where}.default"))
        c = p.choices
        if c and c.dataset:
            if self.report.dataset(c.dataset) is None:
                self.problems.append(Problem(f"there is no dataset «{c.dataset}»", None, f"{where}.choices.dataset"))
                return
            env = self.env(c.dataset, aggregates=False, lookup=False)
            self.expr(c.value, None, f"{where}.choices.value", env)
            self.expr(c.label, None, f"{where}.choices.label", env)

    def item(self, section: str, it: Any) -> None:
        header = section != "body"
        if header and it.type in ("table", "chart", "kpi", "comment"):
            self.problems.append(Problem("the page header and footer hold texts, images, lines and rectangles",
                                         it.id, "type"))
            return
        ds = self.dataset_of(it, "dataset")
        base = dict(header=header)
        self.expr(it.visible, it.id, "visible", self.env(ds, want=ex.BOOL, **base), bare=True)
        self.pattern(it.style.format, it.id, "style.format")
        if it.type == "text":
            text, is_expr = ex.text_value(it.value)
            if is_expr:
                self.expr(text, it.id, "value", self.env(ds, page=True, **base), offset=1, bare=True)
        elif it.type == "image":
            problem = image_problem(it.asset)
            if problem:
                self.problems.append(Problem(problem, it.id, "asset"))
        elif it.type == "table":
            self.table(it, ds)
        elif it.type == "chart":
            self.chart(it, ds)
        elif it.type == "kpi":
            self.expr(it.value, it.id, "value", self.env(ds), bare=True)
            self.expr(it.compare, it.id, "compare", self.env(ds), bare=True)
            self.pattern(it.format, it.id, "format")
            if it.sparkline:
                self.expr(it.sparkline.category, it.id, "sparkline.category", self.env(ds, aggregates=False))
                self.expr(it.sparkline.value, it.id, "sparkline.value", self.env(ds), points=[[it.sparkline.category]], bare=True)
        elif it.type == "comment":
            self.comment(it)

    def comment(self, it: CommentItem) -> None:
        if it.w < MIN_COMMENT_WIDTH:
            self.problems.append(Problem(f"an AI comment is at least {MIN_COMMENT_WIDTH} mm wide: its text and the line that says "
                                         "who wrote it must fit a page", it.id, "w"))
        kinds = {other.id: other.type for _, other in self.report.items()}
        for i, name in enumerate(it.reads):
            if kinds.get(name) not in COMMENTED:
                self.problems.append(Problem(f"there is no KPI, chart or table «{name[:64]}» to comment on", it.id, f"reads[{i}]"))

    def table(self, it: TableItem, ds: str | None) -> None:
        if ds is None:
            return
        names = group_names(it.groups)
        inner = len(names) - 1
        bys = [g.by for g in it.groups]
        scopes = tuple(zip(names, bys))
        every = [bys]  # the rows of a table's own row are inside all its groups
        before = "the rows are chosen before the groups are made: the group «{}» has no rows yet in «Rows where»"
        self.expr(it.filter, it.id, "filter", self.env(ds, want=ex.BOOL, rownumber=False, groups=names, outside=before))
        for i, g in enumerate(it.groups):
            self.expr(g.by, it.id, f"groups[{i}].by", self.env(ds, aggregates=False, rownumber=False))
            self.expr(g.label, it.id, f"groups[{i}].label", self.env(
                ds, groups=names, reach=i + 1, previous=None if it.matrix else "group",
                no_previous=_NO_PREVIOUS_MATRIX if it.matrix else "",
                outside="the label of a group sees its rows and those of the groups around it: the group «{}» is inside it"),
                points=[bys[:i + 1]], scopes=scopes, running=[bys[:i]], up=[bys[:i]], bare=True)
        for i, s in enumerate(it.sort):
            self.expr(s.by, it.id, f"sort[{i}].by", self.env(ds, aggregates=False, rownumber=False))
        # a table's rows are inside all its groups; its totals, inside those above their own level
        on_row = dict(groups=names, reach=len(names), previous=None if it.matrix else "row",
                      no_previous=_NO_PREVIOUS_MATRIX if it.matrix else "")
        footers = [j for j, g in enumerate(it.groups) if g.footer]
        total = dict(groups=names, reach=footers[0] + 1 if footers else 0,
                     outside=_outside_total(names, footers), previous="group" if it.groups and not it.matrix else None,
                     no_previous=_NO_PREVIOUS_MATRIX if it.matrix else
                     "PREVIOUS in a total compares it with the group before, and this table has no groups")
        # where a total is worked out: the end of each group that has a footer, and the end of the table
        ends = [bys[:j + 1] for j in footers] + ([[]] if it.grand_total else [])
        # a RUNNING there goes over the rows of the group around, and a PERCENT's denominator is those rows
        above = [bys[:j] for j in footers] + ([[]] if it.grand_total else [])
        for i, c in enumerate(it.columns):
            if c.value is None and not it.matrix:
                self.problems.append(Problem("a column of a table needs a value", it.id, f"columns[{i}].value"))
            self.expr(c.value, it.id, f"columns[{i}].value", self.env(ds, **on_row), points=every, scopes=scopes)
            self.expr(c.total, it.id, f"columns[{i}].total", self.env(ds, **total), points=ends, scopes=scopes,
                      running=above, up=above, bare=True)
            self.pattern(c.format, it.id, f"columns[{i}].format")
            for j, rule in enumerate(c.rules):
                self.expr(rule.when, it.id, f"columns[{i}].rules[{j}].when", self.env(ds, want=ex.BOOL, **on_row),
                          points=every, scopes=scopes)
        if it.matrix:
            for i, level in enumerate(it.matrix.levels):
                self.expr(level, it.id, f"matrix.columns_by[{i}]", self.env(ds, aggregates=False, rownumber=False))
            # the rows of a matrix are its innermost groups, its totals those of the groups around them
            levels = [*(j for j in footers if j < inner), inner] if names else []
            # a cell is a group's rows in one column; a total of a row or of a column holds more
            rows = [bys[:j + 1] for j in levels] + ([[]] if it.grand_total or not levels else [])
            seen = [[*pt, *it.matrix.levels] for pt in rows] + (rows if it.matrix.total else [])
            self.expr(it.matrix.value, it.id, "matrix.value", self.env(
                ds, groups=names, reach=levels[0] + 1 if levels else 0, outside=_outside_total(names, levels),
                no_previous=_NO_PREVIOUS_MATRIX), points=seen, scopes=scopes, bare=True)
            self.pattern(it.matrix.format, it.id, "matrix.format")
        elif not it.columns:
            self.problems.append(Problem("a table needs at least one column", it.id, "columns"))

    def chart(self, it: ChartItem, ds: str | None) -> None:
        if ds is None:
            return
        self.expr(it.filter, it.id, "filter", self.env(ds, want=ex.BOOL, rownumber=False))
        self.expr(it.category, it.id, "category", self.env(ds, aggregates=False))
        self.expr(it.split_by, it.id, "split_by", self.env(ds, aggregates=False))
        if not it.series:
            self.problems.append(Problem("a chart needs at least one series (its values)", it.id, "series"))
        elif it.kind in _SERIES_COUNT and len(it.series) != _SERIES_COUNT[it.kind]:
            self.problems.append(Problem(f"a chart of kind {it.kind} reads {SERIES_OF[it.kind]}: this one has {len(it.series)}",
                                         it.id, "series"))
        if it.kind in ("boxplot", "interval") and it.split_by is not None:
            self.problems.append(Problem(f"a chart of kind {it.kind} draws one mark for each category, from its series: "
                                         "it has no «split_by»", it.id, "split_by"))
        # along the axis the category before is known, as long as the order does not come from the
        # series: `sort` alone and `top` choose it by the very values PREVIOUS would be part of
        o = it.options
        by_series = bool(o.top) or (o.sort != "none" and o.sort_by is None)
        along = it.category is not None and it.kind not in ("scatter", "density", "xy", "gauge", "bullet") and not by_series
        reason = ("PREVIOUS follows a chart's axis in the order of the data or of «sort_by»: not with its option «sort» "
                  "by the first series' value, nor with «top»"
                  if it.category is not None and by_series else
                  "PREVIOUS follows the axis of a chart with categories, and this one has none")
        drawn = [k for k in (it.category, it.split_by) if k is not None]
        # where a series is worked out: on the rows of what the chart draws; an xy chart works it out on all of them; a total
        # beyond the categories (a waterfall's, the share of a pie, the «Other» of `top`) is over the rows of many
        places = [[]] if it.kind == "xy" else [drawn]
        if it.kind in ("pie", "donut", "waterfall") or o.top:
            places.append([])
        for i, s in enumerate(it.series):
            self.expr(s.value, it.id, f"series[{i}].value",
                      self.env(ds, previous="group" if along else None, no_previous="" if along else reason), points=places,
                      up=[[]], bare=self._reduces(it, s.value))
        self.expr(o.sort_by, it.id, "options.sort_by", self.env(ds), points=[[it.category]] if it.category else [[]], bare=True)
        if o.sort_by is not None and o.sort == "none":
            self.problems.append(Problem("«sort_by» says what to order by, and «sort» in which direction: asc or desc",
                                         it.id, "options.sort_by"))
        if isinstance(it.options.target, str):
            self.expr(it.options.target, it.id, "options.target", self.env(ds), bare=True)
        if it.kind == "xy":
            self.xy(it, ds)
        else:
            self.not_xy(it)
        self.pattern(it.options.format, it.id, "options.format")
        for i, s in enumerate(it.series):
            self.pattern(s.format, it.id, f"series[{i}].format")
        if it.category is None and it.kind not in ("gauge", "bullet"):
            self.problems.append(Problem(f"a {it.kind} chart needs a category (what goes along its axis)", it.id,
                                         "category"))


    @staticmethod
    def _reduces(it: ChartItem, value: str | None) -> bool:
        """Whether a chart's series reduces the rows of a group to one: not an xy chart, which reads x and y on each row, nor a
        scatter or a density chart whose series is not an aggregate (a mark for each row)."""
        if it.kind == "xy":
            return False
        if it.kind in ("scatter", "density") and value is not None and _parses(value):
            return ex.is_aggregate(parse(value))
        return True

    def xy(self, it: ChartItem, ds: str) -> None:
        """An `xy` chart: a mark for each series, a band's two edges side by side (low, then
        high), at most MAX_XY_TARGETS_X vertical lines; x and y are read on each row."""
        marks = [s.as_ for s in it.series]
        for i, (s, mark) in enumerate(zip(it.series, marks)):
            if mark not in XY_MARKS:
                self.problems.append(Problem(f"a series of an xy chart says how it is drawn («as»): one of {', '.join(XY_MARKS)}",
                                             it.id, f"series[{i}].as"))
            elif mark == "band_low" and (i + 1 >= len(marks) or marks[i + 1] != "band_high"):
                self.problems.append(Problem("a band is two series side by side, its low edge then its high edge: "
                                             "this band_low has no band_high after it", it.id, f"series[{i}].as"))
            elif mark == "band_high" and (i == 0 or marks[i - 1] != "band_low"):
                self.problems.append(Problem("a band is two series side by side, its low edge then its high edge: "
                                             "this band_high has no band_low before it", it.id, f"series[{i}].as"))
            if s.label is not None:
                self.expr(s.label, it.id, f"series[{i}].label", self.env(ds))
        if it.options.y_categories is not None:
            self.expr(it.options.y_categories, it.id, "options.y_categories", self.env(ds))
        if it.category and _parses(it.category) and ex.is_aggregate(parse(it.category)):
            self.problems.append(Problem("the x of an xy chart is read on each row (a column, not a total)", it.id, "category"))
        targets = it.options.targets_x()
        if len(targets) > MAX_XY_TARGETS_X:
            self.problems.append(Problem(f"an xy chart draws at most {MAX_XY_TARGETS_X} vertical lines", it.id, "options.target_x"))
        for i, t in enumerate(targets):
            if isinstance(t, str):
                self.expr(t, it.id, f"options.target_x[{i}]", self.env(ds), bare=True)
        if it.options.x_time and it.options.log_x:
            self.problems.append(Problem("an axis of dates is not logarithmic: x_time or log_x", it.id, "options.log_x"))
        if it.options.x_time and it.options.x_format:
            self.problems.append(Problem("an axis of dates writes dates: x_time or x_format", it.id, "options.x_format"))

    def not_xy(self, it: ChartItem) -> None:
        """What only an `xy` chart reads, refused elsewhere: an option a person would expect to
        change something must not be silently ignored."""
        for i, s in enumerate(it.series):
            if s.as_ in XY_MARKS and s.as_ not in ("line", "bar"):
                self.problems.append(Problem(f"«as»: {s.as_} is a mark of an xy chart; a {it.kind} chart draws bar or line",
                                             it.id, f"series[{i}].as"))
            if s.label is not None:
                self.problems.append(Problem("a series' label is an xy chart's", it.id, f"series[{i}].label"))
            if s.color is not None:
                self.problems.append(Problem("a series' color is an xy chart's", it.id, f"series[{i}].color"))
            if s.width is not None:
                self.problems.append(Problem("a series' width is an xy chart's", it.id, f"series[{i}].width"))
        o = it.options
        for name in ("mirror", "diagonal", "unit_square", "x_time", "log_x"):
            if getattr(o, name):
                self.problems.append(Problem(f"the option «{name}» is an xy chart's", it.id, f"options.{name}"))
        if o.target_x is not None:
            self.problems.append(Problem("the option «target_x» is an xy chart's", it.id, "options.target_x"))
        if o.x_format is not None:
            self.problems.append(Problem("the option «x_format» is an xy chart's", it.id, "options.x_format"))
        if o.y_categories is not None:
            self.problems.append(Problem("the option «y_categories» is an xy chart's", it.id, "options.y_categories"))
        if o.log and it.kind != "interval":
            self.problems.append(Problem("the option «log» is an interval chart's", it.id, "options.log"))


def _parses(text: str) -> bool:
    try:
        parse(text)
    except ex.ExpressionError:
        return False
    return True


_NO_PREVIOUS_MATRIX = "a matrix has no row above in the rows it reads: PREVIOUS goes in the columns of a table"


def _outside_total(names: tuple[str | None, ...], levels: list[int]) -> str:
    """What a total says of a group inside the outermost level it shows at."""
    if not levels:
        return "the only total of this table is the grand total, and it is outside every group: the group «{}» has no rows there"
    outer = names[levels[0]]
    level = f"the group «{outer}»" if outer else f"level {levels[0] + 1}"
    return ("the total of " + level + " is outside the group «{}»: a total reads the group it closes and those around it. "
            "Name one of those, or switch that total off")


def problems(report: Report, columns: dict[str, dict[str, str]] | None = None,
             any_field: bool = False, live: dict[str, dict[str, dict]] | None = None) -> list[Problem]:
    """Every mistake in the expressions and formats of a read definition. `columns`: the
    real columns of the datasets (name → type), when the data has been read; `any_field`:
    before the data is read, every field name passes (a render uses what the data has, not
    the `fields` the editor last saw); `live`: per dataset of a model, what the model says of its columns now
    (`model_columns`)."""
    return _Checks(report, columns, any_field, live).run()


def check(raw: dict, columns: dict[str, dict[str, str]] | None = None, any_field: bool = False) -> list[Problem]:
    """The mistakes of a raw definition: of shape first, then of its expressions."""
    try:
        report = load(raw)
    except DefinitionError as e:
        return e.problems
    return problems(report, columns, any_field)


# ── images ───────────────────────────────────────────────────────────────────
_SVG_EXTERNAL = re.compile(rb"""(?:href|src)\s*=\s*["'](?!#|data:)""", re.I)


def image_bytes(asset: str) -> tuple[bytes, str]:
    """The decoded image and its kind (png, jpg, svg); ValueError when it is none of
    them, too large, or an SVG that reads something outside itself."""
    data = asset.split(",", 1)[1] if asset.startswith("data:") else asset
    try:
        raw = base64.b64decode(data, validate=True)
    except (binascii.Error, ValueError):
        raise ValueError("the image is not valid base64") from None
    if len(raw) > MAX_IMAGE_BYTES:
        raise ValueError(f"the image is larger than {MAX_IMAGE_BYTES // 1024} KiB")
    if raw.startswith(b"\x89PNG\r\n\x1a\n"):
        return raw, "png"
    if raw.startswith(b"\xff\xd8\xff"):
        return raw, "jpg"
    head = raw[:1024].lstrip().lower()
    if head.startswith((b"<svg", b"<?xml")) and b"<svg" in raw[:4096].lower():
        if _SVG_EXTERNAL.search(raw) or b"<!entity" in raw.lower():
            raise ValueError("the SVG image refers to files or addresses outside itself: embed everything in it")
        return raw, "svg"
    raise ValueError("the image is not a PNG, a JPEG or an SVG")


def image_problem(asset: str) -> str | None:
    """What is wrong with an image; nothing for an empty one (the gateway sends the
    definition to be checked with its images emptied: it checks them itself)."""
    if not asset:
        return None
    try:
        image_bytes(asset)
    except ValueError as e:
        return str(e)
    return None
