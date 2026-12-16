"""Numbers and dates as a report shows them, in its five languages.

The server formats every value once, for the PDF, the pages on screen and the email;
Excel gets the raw value and the same pattern as a number format instead, so its cells
stay numbers. A pattern is spreadsheet-like and read by a small parser of our own:

  numbers  0  0.00  #,##0  #,##0.00  0%  0.0%  — text before or after the digits
           (`€ #,##0.00`, `#,##0 pcs`, "text in double quotes"), and up to three
           sections, positive;negative;zero (`#,##0;(#,##0)`: negatives in brackets);
           by the exponent, as a spreadsheet's `0.00E+0` (`e` writes a small e, `E-0`
           the exponent's sign only when it is negative, `E+00` two digits at least);
           `General`, as a spreadsheet's: the number as it is (ten decimals at most, no
           separator), by its exponent below 1e-6 or from 1e15 (Excel: its own General)
  dates    yyyy yy MMMM MMM MM M dd d EEEE EEE HH H mm m ss s — `M` is the month, `m`
           the minute; 'text in single quotes' ('' is an apostrophe)

`,` and `.` in a pattern are the places of the grouping and decimal separators: the
characters written are the locale's (1.234,50 in Italian, 1 234,50 in French).
"""
from __future__ import annotations

import math
import re
from dataclasses import dataclass, field
from datetime import date, datetime
from decimal import ROUND_HALF_UP, Context, Decimal, InvalidOperation
from functools import lru_cache
from typing import Any

from app.core import calendar_names

LOCALES = calendar_names.LANGUAGES
# Python's default of 28 digits raises on a number longer than that: what holds every digit of
# the longest number a report has (an int of POWER, 1e308) and a pattern's decimals
MAX_PLACES = 400
PRECISE = Context(prec=2 * MAX_PLACES + 800, rounding=ROUND_HALF_UP)


@dataclass(frozen=True)
class Locale:
    code: str
    decimal: str
    group: str
    # CLDR's minimum grouping digits: Spanish writes 1234 but 12.345
    min_grouping: int
    months: tuple[str, ...]
    months_short: tuple[str, ...]
    days: tuple[str, ...]  # Monday first
    days_short: tuple[str, ...]
    date: str  # the pattern of a date with no format of its own
    datetime: str
    # the texts the renderer writes itself; {page} {pages} {n} are filled in by the code
    texts: dict[str, str] = field(default_factory=dict)


_LOCALES = {
    "en": Locale(
        "en", ".", ",", 1,
        *calendar_names.names("en"),
        "d MMM yyyy", "d MMM yyyy HH:mm",
        {"page": "Page {page} of {pages}", "total": "Total", "true": "Yes", "false": "No", "other": "Other",
         "parameters": "Parameters", "parameter": "Parameter", "value": "Value",
         "more": "… and {n} more: the whole report is attached", "no_rows": "You do not see any row of this data: the model's row rules leave none to you", "empty": "No data", "blank": "(blank)",
         "more_column": "{n} more column is in the attached report",
         "more_columns": "{n} more columns are in the attached report",
         "more_table": "{n} more table is in the attached report",
         "more_tables": "{n} more tables are in the attached report",
         "comment_by": "Written by AI · {model} · numbers of {time}",
         "comment_wrong": "It may be wrong: check it against the numbers.",
         "comment_off": "The AI comment is not available."},
    ),
    "it": Locale(
        "it", ",", ".", 1,
        *calendar_names.names("it"),
        "dd/MM/yyyy", "dd/MM/yyyy HH:mm",
        {"page": "Pagina {page} di {pages}", "total": "Totale", "true": "Sì", "false": "No", "other": "Altro",
         "parameters": "Parametri", "parameter": "Parametro", "value": "Valore",
         "more": "… e altri {n}: il report completo è in allegato", "no_rows": "Non vedi alcuna riga di questi dati: le regole di riga del modello non te ne lasciano", "empty": "Nessun dato", "blank": "(vuoto)",
         "more_column": "un'altra colonna è nel report allegato",
         "more_columns": "altre {n} colonne sono nel report allegato",
         "more_table": "un'altra tabella è nel report allegato",
         "more_tables": "altre {n} tabelle sono nel report allegato",
         "comment_by": "Scritto dall'AI · {model} · numeri delle {time}",
         "comment_wrong": "Può sbagliare: controllalo sui numeri.",
         "comment_off": "Il commento AI non è disponibile."},
    ),
    "de": Locale(
        "de", ",", ".", 1,
        *calendar_names.names("de"),
        "dd.MM.yyyy", "dd.MM.yyyy HH:mm",
        {"page": "Seite {page} von {pages}", "total": "Summe", "true": "Ja", "false": "Nein", "other": "Sonstige",
         "parameters": "Parameter", "parameter": "Parameter", "value": "Wert",
         "more": "… und {n} weitere: der vollständige Bericht ist angehängt", "no_rows": "Sie sehen keine Zeile dieser Daten: die Zeilenregeln des Modells lassen Ihnen keine", "empty": "Keine Daten", "blank": "(leer)",
         "more_column": "eine weitere Spalte steht im angehängten Bericht",
         "more_columns": "{n} weitere Spalten stehen im angehängten Bericht",
         "more_table": "eine weitere Tabelle steht im angehängten Bericht",
         "more_tables": "{n} weitere Tabellen stehen im angehängten Bericht",
         "comment_by": "Von KI geschrieben · {model} · Zahlen von {time}",
         "comment_wrong": "Er kann falsch sein: Prüfen Sie ihn anhand der Zahlen.",
         "comment_off": "Der KI-Kommentar ist nicht verfügbar."},
    ),
    "es": Locale(
        "es", ",", ".", 2,
        *calendar_names.names("es"),
        "dd/MM/yyyy", "dd/MM/yyyy HH:mm",
        {"page": "Página {page} de {pages}", "total": "Total", "true": "Sí", "false": "No", "other": "Otros",
         "parameters": "Parámetros", "parameter": "Parámetro", "value": "Valor",
         "more": "… y {n} más: el informe completo va adjunto", "no_rows": "No ves ninguna fila de estos datos: las reglas de fila del modelo no te dejan ninguna", "empty": "Sin datos", "blank": "(vacío)",
         "more_column": "una columna más está en el informe adjunto",
         "more_columns": "{n} columnas más están en el informe adjunto",
         "more_table": "una tabla más está en el informe adjunto",
         "more_tables": "{n} tablas más están en el informe adjunto",
         "comment_by": "Escrito por IA · {model} · números de {time}",
         "comment_wrong": "Puede equivocarse: compruébalo con los números.",
         "comment_off": "El comentario de IA no está disponible."},
    ),
    "fr": Locale(
        "fr", ",", " ", 1,
        *calendar_names.names("fr"),
        "dd/MM/yyyy", "dd/MM/yyyy HH:mm",
        {"page": "Page {page} sur {pages}", "total": "Total", "true": "Oui", "false": "Non", "other": "Autres",
         "parameters": "Paramètres", "parameter": "Paramètre", "value": "Valeur",
         "more": "… et {n} de plus : le rapport complet est en pièce jointe",
         "no_rows": "Vous ne voyez aucune ligne de ces données : les règles de ligne du modèle ne vous en laissent aucune", "empty": "Aucune donnée", "blank": "(vide)",
         "more_column": "une colonne de plus est dans le rapport joint",
         "more_columns": "{n} colonnes de plus sont dans le rapport joint",
         "more_table": "un tableau de plus est dans le rapport joint",
         "more_tables": "{n} tableaux de plus sont dans le rapport joint",
         "comment_by": "Écrit par l'IA · {model} · chiffres de {time}",
         "comment_wrong": "Il peut se tromper : vérifiez-le avec les chiffres.",
         "comment_off": "Le commentaire IA n'est pas disponible."},
    ),
}


def locale(code: str | None) -> Locale:
    """The locale by its code; English for anything else."""
    return _LOCALES.get((code or "en").lower()[:2], _LOCALES["en"])


class FormatError(ValueError):
    """A pattern that cannot be read: the message names it."""


# ── numbers ──────────────────────────────────────────────────────────────────
@dataclass(frozen=True)
class _Section:
    prefix: str
    suffix: str
    min_int: int
    min_frac: int
    max_frac: int
    grouping: bool
    percent: bool
    digits: bool = True  # False: a section of text only (`#,##0;(#,##0);-` writes zero as -)
    exponent: str = ""  # «E+00», «e-0»: the number written by its exponent, as a spreadsheet's


_NUMBER_CORE = re.compile(r"[0#,]*[0#](?:\.[0#]*)?|\.[0#]+")
_EXPONENT = re.compile(r"[Ee][+-]0+")
GENERAL = "General"


def is_general(pattern: str | None) -> bool:
    """The spreadsheet's `General` (any case): the number as it is, by its exponent when very
    small or very large."""
    return isinstance(pattern, str) and pattern.strip().lower() == "general"


def _exponent_text(value: float, mantissa_digits: int, letter: str, signed: bool, places: int, loc: "Locale",
                   exp_digits: int = 1) -> str:
    """m·10^e as «5.1687e-12»: the mantissa rounded to `mantissa_digits` decimals (trailing
    zeros dropped past `places`), the language's decimal mark; the exponent's sign always
    (`signed`) or only when negative, and `exp_digits` digits at least."""
    if value == 0:
        e, m = 0, 0.0
    else:
        e = math.floor(math.log10(abs(value)))
        m = abs(value) / 10.0 ** e if e > -300 else abs(value) * 10.0 ** -e
        if m < 1.0:  # log10 a hair low
            m, e = m * 10.0, e - 1
        if round(m, mantissa_digits) >= 10.0:
            m, e = m / 10.0, e + 1
    whole, _, frac = f"{m:.{mantissa_digits}f}".partition(".")
    frac = frac.rstrip("0")
    if len(frac) < places:
        frac += "0" * (places - len(frac))
    sign = "-" if value < 0 else ""
    exp_sign = "-" if e < 0 else ("+" if signed else "")
    return f"{sign}{whole}{loc.decimal + frac if frac else ''}{letter}{exp_sign}{str(abs(e)).rjust(exp_digits, '0')}"


def format_general(value: float | int, loc: "Locale") -> str:
    """A number as a spreadsheet's General writes it, all its digits that count: a whole
    number as it is; another with ten decimals at most, none it does not have, no separator
    of thousands; by its exponent, ten significant digits («5.168702726e-12»), below 1e-6 —
    which ten decimals would write 0 — or from 1e15."""
    if isinstance(value, bool) or not isinstance(value, (int, float)):
        return str(value)
    if isinstance(value, int):
        return format_number(value, "0", loc)
    if not math.isfinite(value):
        return ""
    if value == 0:
        return "0"
    if abs(value) < 1e-6 or abs(value) >= 1e15:
        return _exponent_text(value, 9, "e", False, 0, loc)
    return format_number(value, "0.##########", loc)


def _literal_parts(section: str) -> list[tuple[bool, str]]:
    """The section as (is_literal, text) parts: "quoted text" and \\x are literal."""
    parts: list[tuple[bool, str]] = []
    i = 0
    while i < len(section):
        c = section[i]
        if c == '"':
            j = section.find('"', i + 1)
            if j < 0:
                raise FormatError(f"a quote is not closed in the format «{section}»")
            parts.append((True, section[i + 1:j]))
            i = j + 1
        elif c == "\\" and i + 1 < len(section):
            parts.append((True, section[i + 1]))
            i += 2
        else:
            j = i
            while j < len(section) and section[j] not in '"\\':
                j += 1
            parts.append((False, section[i:j]))
            i = j
    return parts


_BRACKETS = re.compile(r"\[[^\]]*\]")


def _section(text: str) -> _Section:
    prefix, suffix, core = [], [], None
    percent = False
    exponent = ""
    for literal, part in _literal_parts(text):
        if literal:
            (suffix if core is not None else prefix).append(part)
            continue
        bracket = _BRACKETS.search(part)
        if bracket:  # a spreadsheet's colour or condition would print as it is
            raise FormatError(f"«{bracket.group(0)}» is not part of a format: a colour goes in a column's rule "
                              "(Excel writes negatives in red by itself), and text in double quotes")
        percent = percent or "%" in part
        if core is None:
            m = _NUMBER_CORE.search(part)
            if m:
                if part[m.end():].startswith(","):
                    # a spreadsheet's scaling (#,##0,, = millions) printed «1,234,567.0,,»
                    raise FormatError("a comma after the digits (scaling by thousands) is not part of a format: "
                                      "divide in the expression, e.g. [amount] / 1000000, and write the unit "
                                      'in double quotes, e.g. #,##0.0 "M"')
                core = m.group(0)
                prefix.append(part[:m.start()])
                after = part[m.end():]
                e = _EXPONENT.match(after)
                if e:  # 0.00E+0: by the exponent
                    exponent = e.group(0)
                    after = after[e.end():]
                suffix.append(after)
                continue
        (suffix if core is not None else prefix).append(part)
    if core is None:
        return _Section("".join(prefix), "", 0, 0, 0, False, percent, digits=False)
    whole, _, frac = core.partition(".")
    return _Section("".join(prefix), "".join(suffix), whole.count("0"), frac.count("0"), len(frac),
                    "," in whole and not exponent, percent, exponent=exponent)


def is_number_pattern(pattern: str) -> bool:
    """True when the pattern formats numbers (it has 0 or # outside quotes, or is `General`)."""
    if is_general(pattern):
        return True
    plain = "".join(p for literal, p in _safe_parts(pattern) if not literal)
    return "0" in plain or "#" in plain


def _safe_parts(pattern: str) -> list[tuple[bool, str]]:
    try:
        return _literal_parts(pattern)
    except FormatError:
        return [(False, pattern)]


@lru_cache(maxsize=512)
def number_pattern(pattern: str) -> tuple[_Section, ...]:
    """The pattern's sections (positive, negative, zero); FormatError says what is wrong."""
    sections = pattern.split(";")
    if len(sections) > 3:
        raise FormatError(f"the format «{pattern}» has more than three sections (positive;negative;zero)")
    parsed = tuple(_section(s) for s in sections)
    if not parsed[0].digits:
        raise FormatError(f"the format «{pattern}» has no digits: write 0 or # where the number goes")
    return parsed


def _digits(value: float, sec: _Section) -> tuple[str, str]:
    """The integer and decimal digits of |value|, rounded half away from zero."""
    try:
        # an int as it is: through a float an id of 19 digits prints others
        d = Decimal(abs(value)) if isinstance(value, int) else Decimal(repr(abs(float(value))))
        if sec.percent:
            d = PRECISE.multiply(d, 100)
        d = d.quantize(Decimal(1).scaleb(-sec.max_frac), rounding=ROUND_HALF_UP, context=PRECISE)
    except (InvalidOperation, ValueError, OverflowError):
        return "0", ""
    text = format(d, "f")
    whole, _, frac = text.partition(".")
    frac = frac.rstrip("0")
    if len(frac) < sec.min_frac:
        frac = frac + "0" * (sec.min_frac - len(frac))
    if whole == "0" and sec.min_int == 0:
        whole = ""
    if len(whole) < sec.min_int:
        whole = "0" * (sec.min_int - len(whole)) + whole
    return whole, frac


def _group(whole: str, loc: Locale) -> str:
    if len(whole) < 3 + loc.min_grouping:
        return whole
    head = len(whole) % 3 or 3
    out = [whole[:head]]
    out.extend(whole[i:i + 3] for i in range(head, len(whole), 3))
    return loc.group.join(out)


def format_number(value: float | int, pattern: str, loc: Locale) -> str:
    if is_general(pattern):
        return format_general(value, loc)
    sections = number_pattern(pattern)
    if isinstance(value, float) and not math.isfinite(value):
        return ""
    negative = value < 0
    sec = sections[0]
    if negative and len(sections) > 1:
        sec = sections[1]
    if sec.exponent:
        shown = _exponent_text(abs(float(value)) * (100.0 if sec.percent else 1.0), sec.max_frac, sec.exponent[0],
                               sec.exponent[1] == "+", sec.min_frac, loc, len(sec.exponent) - 2)
        sign = "-" if negative and len(sections) == 1 and float(value) != 0 else ""
        return f"{sign}{sec.prefix}{shown}{sec.suffix}"
    whole, frac = _digits(value, sec)
    if len(sections) > 2 and not whole.strip("0") and not frac.strip("0"):
        sec = sections[2]
        whole, frac = _digits(0, sec)
    if not sec.digits:
        return sec.prefix
    if sec.grouping:
        whole = _group(whole, loc)
    number = whole + (loc.decimal + frac if frac else "")
    zero = not any(c.isdigit() and c != "0" for c in whole + frac)
    sign = "-" if negative and len(sections) == 1 and not zero else ""
    return f"{sign}{sec.prefix}{number}{sec.suffix}"


# ── dates ────────────────────────────────────────────────────────────────────
_DATE_TOKEN = re.compile(r"''|'(?:[^']|'')*'|yyyy|yy|MMMM|MMM|MM|M|dd|d|EEEE|EEE|HH|H|mm|m|ss|s|[^'yMdEHms]+|[yMdEHms]")
_DATE_LETTERS = frozenset("yMdEHms")


@lru_cache(maxsize=512)
def date_tokens(pattern: str) -> tuple[str, ...]:
    tokens = tuple(_DATE_TOKEN.findall(pattern))
    # a lone quote matches no token: findall skips it, so the tokens fall short of the pattern
    if "".join(tokens) != pattern or any(t.startswith("'") and t != "''" and (len(t) < 2 or not t.endswith("'"))
                                         for t in tokens):
        raise FormatError(f"a quote is not closed in the format «{pattern}»: text goes between 'quotes'")
    return tokens


def is_date_pattern(pattern: str) -> bool:
    try:
        tokens = date_tokens(pattern)
    except FormatError:
        return False
    return any(t[0] in _DATE_LETTERS for t in tokens)


def format_date(value: date, pattern: str, loc: Locale) -> str:
    out: list[str] = []
    has_time = isinstance(value, datetime)
    for t in date_tokens(pattern):
        if t == "''":
            out.append("'")
        elif t.startswith("'"):
            out.append(t[1:-1].replace("''", "'"))
        elif t == "yyyy":
            out.append(f"{value.year:04d}")
        elif t == "yy":
            out.append(f"{value.year % 100:02d}")
        elif t == "MMMM":
            out.append(loc.months[value.month - 1])
        elif t == "MMM":
            out.append(loc.months_short[value.month - 1])
        elif t == "MM":
            out.append(f"{value.month:02d}")
        elif t == "M":
            out.append(str(value.month))
        elif t == "dd":
            out.append(f"{value.day:02d}")
        elif t == "d":
            out.append(str(value.day))
        elif t == "EEEE":
            out.append(loc.days[value.weekday()])
        elif t == "EEE":
            out.append(loc.days_short[value.weekday()])
        elif t in ("HH", "H", "mm", "m", "ss", "s"):
            n = {"H": value.hour, "m": value.minute, "s": value.second}[t[0]] if has_time else 0  # type: ignore[union-attr]
            out.append(f"{n:02d}" if len(t) == 2 else str(n))
        else:
            out.append(t)
    return "".join(out)


# ── any value ────────────────────────────────────────────────────────────────
def display(value: Any, pattern: str | None, loc: Locale) -> str:
    """A value as the report writes it: with its pattern when it fits the value, the
    locale's way otherwise. NULL is empty."""
    if value is None:
        return ""
    if isinstance(value, bool):
        return loc.texts["true" if value else "false"]
    if isinstance(value, (list, tuple)):
        return ", ".join(display(v, pattern, loc) for v in value)
    if isinstance(value, (int, float)):
        if pattern and is_number_pattern(pattern):
            try:
                return format_number(value, pattern, loc)
            except FormatError:
                pass
        if isinstance(value, float) and not math.isfinite(value):
            return ""
        if isinstance(value, int):
            # as a spreadsheet's General: a year, a month code, an id are never «2,026»
            return format_number(value, "0", loc)
        return format_number(value, "#,##0" if float(value).is_integer() else "#,##0.##", loc)
    if isinstance(value, date):
        if pattern and is_date_pattern(pattern) and not is_number_pattern(pattern):
            return format_date(value, pattern, loc)
        return format_date(value, loc.datetime if isinstance(value, datetime) else loc.date, loc)
    return str(value)


def check_pattern(pattern: str) -> None:
    """FormatError when a pattern can be read neither as a number's nor as a date's."""
    if is_general(pattern):
        return
    if is_number_pattern(pattern):
        number_pattern(pattern)
    elif not any(t[0] in _DATE_LETTERS for t in date_tokens(pattern)):  # a quote left open is said as such
        raise FormatError(f"«{pattern}» is not a format: use e.g. #,##0.00, 0.0%, dd/MM/yyyy or MMMM yyyy")


# ── Excel ────────────────────────────────────────────────────────────────────
def _xl_text(text: str) -> str:
    return '"' + text.replace('"', '""') + '"' if text else ""


def _no_decimals_left(value: float, sec: _Section) -> bool:
    """The value, written with this section, has no decimal left to write: Excel would still
    write the point of a format with optional decimals, «1,200.»."""
    return not sec.min_frac and not _digits(value, sec)[1]


def excel_number_format(pattern: str | None, whole: bool = False, value: float | None = None) -> str:
    """The pattern as an Excel number format: the text quoted, negatives in red when the
    pattern does not say how to write them. Excel uses its own user's separators. With no
    pattern a whole number (`whole`) has no separators, as `display` writes it.
    `value`: the float this cell holds, whose optional decimals may come to nothing."""
    if is_general(pattern):
        return "General"
    if not pattern or not is_number_pattern(pattern):
        if whole:
            return "0;[Red]-0"
        plain = number_pattern("#,##0.##")[0]
        return "#,##0;[Red]-#,##0" if value is not None and _no_decimals_left(value, plain) \
            else "#,##0.##;[Red]-#,##0.##"
    out = []
    for sec in number_pattern(pattern):
        if not sec.digits:
            out.append(_xl_text(sec.prefix))
            continue
        core = ("#,##0" if sec.grouping else "0" if sec.min_int else "#")
        if sec.grouping and sec.min_int == 0:
            core = "#,##"
        if sec.max_frac and (sec.exponent or not (value is not None and _no_decimals_left(value, sec))):
            core += "." + "0" * sec.min_frac + "#" * (sec.max_frac - sec.min_frac)
        core += sec.exponent
        prefix, suffix = sec.prefix.replace("%", ""), sec.suffix.replace("%", "")
        out.append(f"{_xl_text(prefix)}{core}{'%' if sec.percent else ''}{_xl_text(suffix)}")
    if len(out) == 1:
        out.append("[Red]-" + out[0])
    return ";".join(out)


_EXCEL_DATE = {"yyyy": "yyyy", "yy": "yy", "MMMM": "mmmm", "MMM": "mmm", "MM": "mm", "M": "m", "dd": "dd",
               "d": "d", "EEEE": "dddd", "EEE": "ddd", "HH": "hh", "H": "h", "mm": "mm", "m": "m", "ss": "ss",
               "s": "s"}


_EXCEL_PLAIN = frozenset(" /:-.,()")  # what a date format of Excel writes as it is


def excel_date_format(pattern: str | None, loc: Locale, with_time: bool) -> str:
    """The pattern as an Excel date format (Excel reads `mm` after hours as minutes)."""
    if not pattern or not is_date_pattern(pattern):
        pattern = loc.datetime if with_time else loc.date
    out = []
    for t in date_tokens(pattern):
        if t in _EXCEL_DATE:
            out.append(_EXCEL_DATE[t])
            continue
        text = "'" if t == "''" else t[1:-1].replace("''", "'") if t.startswith("'") else t
        out.append(text if set(text) <= _EXCEL_PLAIN else _xl_text(text))
    return "".join(out)
