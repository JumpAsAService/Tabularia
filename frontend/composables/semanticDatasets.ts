// A dataset that asks a semantic model, in the designers of dashboards and reports (docs/specs/semantic-model-consumers.md,
// «The designer», «Reports» and «When DuckDB on top serves, and when the model is asked»): the source written from the
// question of the model's own wells, a dataset found again when a tile asks the same thing, the roll-up a dragged measure
// takes from its class, and what a tile needs when it adds up what does not add up: the model asked again at the tile's grain
// («Ask the model at this grain») or at no grain at all («Add the total»). Pure functions, tested without a browser
// (tests/semantic-datasets.test.mjs); what the engine refuses the engine says (the live check), this only offers the way out.
import { AGGREGATES, highlightTokens, type Token } from '~/composables/reportExpressions'
import {
  NAME_RE, fieldRef, type DDataset, type DDefinition, type DField, type DModelFilter, type DModelSort, type DSource,
} from '~/composables/reportDesignModel'
import {
  buildAsk, emptyQuestion, readyFilters, type PanelFilter, type PanelQuestion, type SmModel,
} from '~/composables/semanticDesign'

/** A dashboard keeps at most this many datasets (the report's own limit): a model dataset counts as one. */
export const MAX_DATASETS = 10

/** An item of a model's list taken to a tile: a hierarchy comes with its first level, which is what a tile asks of it. */
export interface ModelItem { kind: 'attribute' | 'measure' | 'hierarchy'; name: string; firstLevel?: string }

export type ModelSource = Extract<DSource, { kind: 'semantic_model' }>
export type Reagg = 'sum' | 'min' | 'max'

export const isModelSource = (s: DSource | undefined | null): s is ModelSource => s?.kind === 'semantic_model'
export const isModelDataset = (d: DDataset | undefined | null): boolean => isModelSource(d?.source)
export const sourceOf = (d: DDataset | undefined | null): ModelSource | null => (isModelSource(d?.source) ? d!.source as ModelSource : null)

// ── a column and what the model says of it ───────────────────────────────────

export const isMeasureField = (f: DField): boolean => f.model?.role === 'measure'
export const isAttributeField = (f: DField): boolean => f.model?.role === 'attribute'
/** How a measure column rolls up: its class; null for a measure that does not add up. A column of no model has none. */
export const reaggOf = (f: DField): Reagg | null => (f.model?.role === 'measure' ? f.model.reagg ?? null : null)
/** A measure the model says does not add up. A column with no word from the model (its fields not read yet) is not one. */
export const notAdditive = (f: DField): boolean => f.model?.role === 'measure' && !f.model.reagg
export const ROLLUP_FN: Record<Reagg, 'SUM' | 'MIN' | 'MAX'> = { sum: 'SUM', min: 'MIN', max: 'MAX' }

/** What a dropped measure becomes on a tile: the roll-up of its class; a measure that does not add up its plain reference. */
export function rolledUp(f: DField): string {
  const r = reaggOf(f)
  return r ? `${ROLLUP_FN[r]}(${fieldRef(f.name)})` : fieldRef(f.name)
}

// ── the source of a dataset, from the question of the wells ──────────────────

const PARAM = /^\{[A-Za-z_][A-Za-z0-9_]*\}$/
const isParam = (text: string) => PARAM.test(text.trim())

/** The source `{kind: 'semantic_model', …}` of the question the wells make: the same filters and sort as asking the model, the
 *  parameters' `{name}` written as they are (a filter takes a value from the dashboard's or the report's parameters). A hierarchy
 *  drilled in the wells is its steps as filters, as when asking. No columns: a matrix is the element's. */
export function sourceOfQuestion(
  modelId: number, q: PanelQuestion, model: SmModel, columnType: (alias: string, column: string) => string | undefined,
): ModelSource {
  const ask = buildAsk({ ...q, columns: [] }, model, columnType, { version: 'published' })
  const ready: PanelFilter[] = readyFilters(q)
  const filters: DModelFilter[] = (ask.filters ?? []).map((f, i) => {
    const written = ready[i]
    const out: DModelFilter = { attribute: f.attribute, op: f.op }
    if (written && !f.op.endsWith('null') && (isParam(written.text) && (f.op !== 'between' || isParam(written.to ?? '')))) {
      out.value = f.op === 'between' ? [written.text.trim(), (written.to ?? '').trim()] : written.text.trim()
    } else if (f.values) out.value = f.values
    else if (f.value !== undefined) out.value = f.value
    return out
  })
  const sort: DModelSort[] = (ask.sort ?? []).map((s) => ({ by: s.by, direction: s.direction }))
  return {
    kind: 'semantic_model', model_id: modelId, attributes: [...q.rows], measures: [...q.values],
    ...(filters.length ? { filters } : {}), ...(sort.length ? { sort } : {}),
  }
}

const textOf = (v: unknown): string => (Array.isArray(v) ? v.map(String).join(', ') : v == null ? '' : String(v))

/** The question the wells show for a saved source (its filters as text, as they are typed). */
export function questionOfSource(s: ModelSource): PanelQuestion {
  const q = emptyQuestion()
  q.rows = [...(s.attributes ?? [])]
  q.values = [...(s.measures ?? [])]
  q.filters = (s.filters ?? []).map((f) => {
    if (f.op === 'between' && Array.isArray(f.value)) return { attribute: f.attribute, op: 'between', text: textOf(f.value[0]), to: textOf(f.value[1]) } as PanelFilter
    return { attribute: f.attribute, op: f.op as PanelFilter['op'], text: textOf(f.value) }
  })
  const first = s.sort?.[0]
  q.sort = first ? { by: first.by, direction: first.direction ?? 'asc' } : null
  return q
}

/** Whether two sources ask exactly the same of the same model (the order of the names is the display's, not the question's). */
export function sameQuestion(a: ModelSource, b: ModelSource): boolean {
  const set = (v?: string[]) => JSON.stringify([...(v ?? [])].sort())
  const filters = (v?: DModelFilter[]) => JSON.stringify((v ?? []).map((f) => JSON.stringify([f.attribute, f.op, f.value ?? null])).sort())
  return a.model_id === b.model_id && set(a.attributes) === set(b.attributes) && set(a.measures) === set(b.measures)
    && filters(a.filters) === filters(b.filters) && JSON.stringify(a.sort ?? []) === JSON.stringify(b.sort ?? [])
}

/** What a dataset of a question is called: `Ricavi by Regione`, written as a dataset's name may be (letters, digits and
 *  underscores: `Ricavi_by_Regione`); the measures alone `Ricavi_total`; the attributes alone by their names. Not taken. */
export function nameOfQuestion(s: ModelSource, taken: Iterable<string>): string {
  const word = (n: string) => n.normalize('NFD').replace(/[̀-ͯ]/g, '').replace(/[^A-Za-z0-9]+/g, '_').replace(/^_+|_+$/g, '')
  const measures = (s.measures ?? []).map(word).filter(Boolean)
  const attributes = (s.attributes ?? []).map(word).filter(Boolean)
  const parts = measures.length && attributes.length ? [measures.join('_'), 'by', attributes.join('_')]
    : measures.length ? [measures.join('_'), 'total'] : [attributes.join('_')]
  let base = parts.join('_') || 'model'
  if (!/^[A-Za-z_]/.test(base)) base = `m_${base}`
  base = base.slice(0, 56)
  const used = new Set(taken)
  if (!used.has(base) && NAME_RE.test(base)) return base
  for (let i = 2; ; i++) if (!used.has(`${base}_${i}`)) return `${base}_${i}`
}

const clone = <T>(v: T): T => JSON.parse(JSON.stringify(v))

/** The dataset of this question: the one the definition already has when it asks exactly that, else a new one with `fields`
 *  (a dataset of another question keeps its own). Null when the definition has its most datasets already. */
export function ensureDataset(doc: DDefinition, source: ModelSource, fields: DField[] = []): { dataset: string; created: boolean } | null {
  const same = doc.datasets.find((d) => { const s = sourceOf(d); return !!s && sameQuestion(s, source) })
  if (same) return { dataset: same.name, created: false }
  if (doc.datasets.length >= MAX_DATASETS) return null
  const name = nameOfQuestion(source, doc.datasets.map((d) => d.name))
  doc.datasets.push({ name, source: clone(source), fields: clone(fields), calculated: [] })
  return { dataset: name, created: true }
}

/** The columns a question has, taken from the fields of a dataset of the same model (the attributes first, then the measures). */
function fieldsOfQuestion(from: DDataset | undefined, source: ModelSource): DField[] {
  const have = new Map((from?.fields ?? []).map((f) => [f.name, f]))
  return [...(source.attributes ?? []), ...(source.measures ?? [])].flatMap((n) => (have.has(n) ? [clone(have.get(n)!)] : []))
}

// ── what an expression reads ─────────────────────────────────────────────────

const fieldName = (t: Token): string => t.text.slice(1, t.text.endsWith(']') ? -1 : undefined).replaceAll(']]', ']')

export interface AggregateCall {
  fn: string
  /** where the call is in the text: its first character and the one after its closing bracket */
  start: number
  end: number
  /** the columns inside it */
  fields: string[]
  /** the one column that is the whole of its first argument, when it is */
  only: string | null
  /** it names a dataset (a text after the value: `MAX([m], "totals")`), so it reads that one, not the tile's */
  scoped: boolean
}

/** The aggregates of an expression (`SUM([x])`, `MAX([x], "totals")`), outermost first. */
export function aggregateCalls(expr: string): AggregateCall[] {
  const toks = highlightTokens(expr)
  const out: AggregateCall[] = []
  for (let i = 0; i < toks.length; i++) {
    const t = toks[i]
    if (t.kind !== 'fn' || !AGGREGATES.has(t.text.toUpperCase())) continue
    let j = i + 1
    while (toks[j]?.kind === 'space') j++
    if (toks[j]?.kind !== 'punct' || toks[j].text !== '(') continue
    let depth = 0
    let k = j
    for (; k < toks.length; k++) {
      if (toks[k].kind === 'punct' && toks[k].text === '(') depth++
      else if (toks[k].kind === 'punct' && toks[k].text === ')' && --depth === 0) break
    }
    if (k >= toks.length) continue // not closed: it is being written
    const inside = toks.slice(j + 1, k).filter((x) => x.kind !== 'space')
    const first: Token[] = []
    for (const x of inside) { if (x.kind === 'punct' && x.text === ',') break; first.push(x) }
    out.push({
      fn: t.text.toUpperCase(), start: t.pos, end: toks[k].end,
      fields: inside.filter((x) => x.kind === 'field').map(fieldName),
      only: first.length === 1 && first[0].kind === 'field' ? fieldName(first[0]) : null,
      scoped: inside.some((x) => x.kind === 'str'),
    })
  }
  return out
}

/** The columns an expression reads, in the order it names them. */
export const fieldsRead = (expr: string): string[] => highlightTokens(expr).filter((t) => t.kind === 'field').map(fieldName)

/** The column an expression is, when it is nothing else (`[Regione]`). */
export function plainField(expr: string | null | undefined): string | null {
  const toks = highlightTokens(expr ?? '').filter((t) => t.kind !== 'space')
  return toks.length === 1 && toks[0].kind === 'field' && toks[0].text.endsWith(']') ? fieldName(toks[0]) : null
}

// ── a tile and its model dataset ─────────────────────────────────────────────

type Tile = Record<string, any>

/** What a tile reads of its dataset's rows, expression by expression (not its group keys). */
function tileReads(tile: Tile): { expr: string; total: boolean; plainOk: boolean }[] {
  const out: { expr: string; total: boolean; plainOk: boolean }[] = []
  const add = (expr: unknown, total = false, plainOk = false) => { if (typeof expr === 'string' && expr.trim()) out.push({ expr, total, plainOk }) }
  if (tile.type === 'kpi') { add(tile.value, false, true); add(tile.compare) }
  else if (tile.type === 'chart') for (const s of tile.series ?? []) add(s.value, false, true)
  else if (tile.type === 'table') {
    if (tile.matrix) add(tile.matrix.value)
    for (const c of tile.columns ?? []) { add(c.value); add(c.total, true) }
  }
  return out
}

/** The plain fields a tile groups by (a chart's category and split, a table's groups, a matrix's columns); null when one is an
 *  expression, which has no attribute to name. */
export function tileKeys(tile: Tile): string[] | null {
  const raw: (string | null | undefined)[] = tile.type === 'chart' ? [tile.category, tile.split_by]
    : tile.type === 'table' ? [...(tile.groups ?? []).map((g: any) => g.by), tile.matrix?.columns_by] : []
  const keys: string[] = []
  for (const r of raw) {
    if (!r || !r.trim()) continue
    const p = plainField(r)
    if (p == null) return null
    keys.push(p)
  }
  return keys
}

export interface TileNeeds {
  /** the dataset the tile reads */
  dataset: string
  /** measures that do not add up, added up across the rows of a finer grain: the model must be asked at the tile's grain */
  grain: string[]
  /** measures that do not add up, wanted as one number for the whole (a KPI, a grand total): the model must be asked of no attribute */
  total: string[]
}

/** What the engine's check will refuse in a tile over a model dataset (the mirror of `definition.py`'s additive rules, to offer
 *  the way out before the refusal): its measures that do not add up, read across rows of a finer grain, or as a total.
 *  Null when the tile reads no dataset of a model or has nothing to say. */
export function tileNeeds(doc: Pick<DDefinition, 'datasets'>, tile: Tile): TileNeeds | null {
  const ds = doc.datasets.find((d) => d.name === tile.dataset)
  const source = sourceOf(ds)
  if (!ds || !source) return null
  const bad = new Set((ds.fields ?? []).filter(notAdditive).map((f) => f.name))
  if (!bad.size) return null
  const attributes = source.attributes ?? []
  const keys = tileKeys(tile)
  const grain = new Set<string>()
  const total = new Set<string>()
  for (const r of tileReads(tile)) {
    const calls = aggregateCalls(r.expr).filter((c) => !c.scoped)
    const names = new Set(calls.flatMap((c) => c.fields))
    const plain = r.plainOk && plainField(r.expr)
    if (plain && bad.has(plain)) names.add(plain)
    for (const n of names) {
      if (!bad.has(n)) continue
      const wholeFooter = r.total || tile.type === 'kpi'
      if (wholeFooter) { if (attributes.length) total.add(n) }
      else if (keys == null || (attributes.length && !attributes.every((a) => keys.includes(a)))) grain.add(n)
    }
  }
  // a table with a grand total and nothing written for it adds up what each column shows
  if (tile.type === 'table' && tile.grand_total && attributes.length) {
    for (const c of tile.columns ?? []) {
      const p = plainField(c.value)
      if (p && bad.has(p) && !(c.total ?? '').trim()) total.add(p)
    }
  }
  return grain.size || total.size ? { dataset: ds.name, grain: [...grain], total: [...total] } : null
}

/** The names of the measures a tile reads (aggregated or plain), in the order it reads them: what its own dataset needs to hold. */
function measuresRead(ds: DDataset, tile: Tile): string[] {
  const measures = new Set((ds.fields ?? []).filter(isMeasureField).map((f) => f.name))
  const seen: string[] = []
  for (const r of tileReads(tile)) for (const n of fieldsRead(r.expr)) if (measures.has(n) && !seen.includes(n)) seen.push(n)
  return seen
}

/** «Ask the model at this grain»: the dataset with the attributes the tile groups by and the measures it reads, made or found again,
 *  and the tile pointed at it. The dataset keeps the filters of the one it came from. Null when it cannot be made. */
export function askAtThisGrain(doc: DDefinition, tile: Tile): { dataset: string; created: boolean } | null {
  const from = doc.datasets.find((d) => d.name === tile.dataset)
  const source = sourceOf(from)
  const keys = tileKeys(tile)
  if (!from || !source || keys == null) return null
  const attributes = keys.filter((k) => (source.attributes ?? []).includes(k))
  const measures = measuresRead(from, tile)
  if (!measures.length) return null
  const wanted: ModelSource = { ...clone(source), attributes, measures }
  delete wanted.sort
  const got = ensureDataset(doc, wanted, fieldsOfQuestion(from, wanted))
  if (!got) return null
  tile.dataset = got.dataset
  return got
}

/** The expression with each aggregate that is only a measure of `names` read from the dataset of totals: `MAX([m], "totals")`
 *  (one row there, so any aggregate is that row); a plain measure alone is the same. */
export function withTotals(expr: string, names: Set<string>, dataset: string, plainOk = false): string {
  const scoped = (n: string) => `MAX(${fieldRef(n)}, "${dataset.replaceAll('"', '""')}")`
  const calls = aggregateCalls(expr).filter((c) => !c.scoped && c.only && names.has(c.only))
  let out = expr
  for (const c of [...calls].sort((a, b) => b.start - a.start)) out = out.slice(0, c.start) + scoped(c.only!) + out.slice(c.end)
  if (!calls.length && plainOk) {
    const p = plainField(expr)
    if (p && names.has(p)) return scoped(p)
  }
  return out
}

/** «Add the total»: the dataset of the model asked of no attribute, with the measures the tile wants as one number, made or found
 *  again; and the tile reads those from it: a KPI's value, the totals of a table's columns. The tile keeps its own dataset. */
export function addTotals(doc: DDefinition, tile: Tile): { dataset: string; created: boolean; changed: number } | null {
  const needs = tileNeeds(doc, tile)
  const from = doc.datasets.find((d) => d.name === tile.dataset)
  const source = sourceOf(from)
  if (!needs || !from || !source || !needs.total.length) return null
  const wanted: ModelSource = { ...clone(source), attributes: [], measures: needs.total }
  delete wanted.sort
  const got = ensureDataset(doc, wanted, fieldsOfQuestion(from, wanted))
  if (!got) return null
  const names = new Set(needs.total)
  let changed = 0
  const rewrite = <T extends Record<string, any>>(o: T, key: string, plainOk: boolean) => {
    const before = o[key]
    if (typeof before !== 'string') return
    const after = withTotals(before, names, got.dataset, plainOk)
    if (after !== before) { (o as Record<string, any>)[key] = after; changed++ }
  }
  if (tile.type === 'kpi') rewrite(tile, 'value', true)
  else if (tile.type === 'table' && !tile.matrix) {
    for (const c of tile.columns ?? []) {
      rewrite(c, 'total', false)
      const p = plainField(c.value)
      if (tile.grand_total && p && names.has(p) && !(c.total ?? '').trim()) { c.total = `MAX(${fieldRef(p)}, "${got.dataset}")`; changed++ }
    }
  }
  return { ...got, changed }
}

/** The datasets nothing reads any more (no tile, no parameter's choices, no expression that names one): what a tile left when it
 *  moved to the dataset of another question. Those of the other kinds are never touched. */
export function unusedModelDatasets(doc: DDefinition): string[] {
  const text = JSON.stringify([doc.sections, doc.parameters])
  return doc.datasets.filter((d) => isModelDataset(d) && !text.includes(`"${d.name}"`) && !text.includes(`\\"${d.name}\\"`)).map((d) => d.name)
}

// ── a field of the model dropped on a dashboard ──────────────────────────────

/** The question of a tile that takes one more name of the model: its own, with the measure or the attribute (a hierarchy brings
 *  its first level); null when the tile reads no dataset of that model. */
export function questionWith(from: ModelSource | null, modelId: number, item: { kind: 'attribute' | 'measure' | 'hierarchy'; name: string },
  firstLevel?: string): ModelSource {
  const base: ModelSource = from && from.model_id === modelId ? clone(from) : { kind: 'semantic_model', model_id: modelId, attributes: [], measures: [] }
  const add = (list: string[] | undefined, n: string) => (list ?? []).includes(n) ? [...(list ?? [])] : [...(list ?? []), n]
  if (item.kind === 'measure') base.measures = add(base.measures, item.name)
  else base.attributes = add(base.attributes, item.kind === 'hierarchy' ? firstLevel ?? item.name : item.name)
  delete base.sort
  return base
}

// ── the live check's sentences ───────────────────────────────────────────────

/** What the engine says of an element that adds up what does not add up (`definition.py`, code `not_additive`), in the interface's
 *  language: the engine's words are English, and the two shapes it has carry the names that are said again here. Any other problem,
 *  or a sentence of another shape, is said as it came. */
export function problemSentence(p: { message: string; code?: string }, t: (key: string, values?: Record<string, unknown>) => string): string {
  if (p.code && p.code !== 'not_additive') return p.message // the code, when the check sent one; the words are told by their shape
  const grain = /^«(.+?)» cannot be summed or averaged across rows of the model:/s.exec(p.message)
  if (grain) return t('reportDesigner.dataset.notAdditiveSentence', { name: grain[1] })
  const many = /^«(.+?)» of the dataset «(.+?)» is beyond a many-to-many join,.*?«(.+?)» cannot be added across them: keep «.+?» in the grouping/s.exec(p.message)
  if (many) return t('reportDesigner.dataset.manySentence', { attribute: many[1], dataset: many[2], name: many[3] })
  return p.message
}
