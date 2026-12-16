// A dataset that asks a semantic model, in the designers of dashboards and reports (docs/specs/semantic-model-consumers.md,
// «The designer», «Reports» and «When DuckDB on top serves, and when the model is asked»): the source written from the
// question of the model's own wells, a dataset found again when a tile asks the same thing, the roll-up a dragged measure
// takes from its class, and what a tile needs when it adds up what does not add up: the model asked again at the tile's grain
// («Ask the model at this grain») or at no grain at all («Add the total»). Pure functions, tested without a browser
// (tests/semantic-datasets.test.mjs); what the engine refuses the engine says (the live check), this only offers the way out.
import {
  NAME_RE, fieldRef, type DCalculated, type DDataset, type DDefinition, type DField, type DModelFilter, type DModelSort, type DSource,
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

/** What a field dropped on a report's text says: the column itself, and for a measure of a model what adds it up by its class
 *  (`SUM`, `MIN`, `MAX`; a measure that does not add up is the plain column, said by the check where it is read across rows). */
export function textOfField(f: DField): string {
  return f.model?.role === 'measure' ? rolledUp(f) : fieldRef(f.name)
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
 *  underscores: `Ricavi_by_Regione`); the measures alone `Ricavi_total`; the attributes alone by their names. A name with no letter
 *  of ours in it (another script) is a short stable code of its text, so that the name still tells two apart. Never one taken. */
export function nameOfQuestion(s: ModelSource, taken: Iterable<string>): string {
  const code = (n: string) => {
    let h = 5381
    for (const ch of n) h = ((h << 5) + h + ch.codePointAt(0)!) >>> 0
    return `n${h.toString(36).slice(0, 6)}`
  }
  const word = (n: string) => n.normalize('NFD').replace(/[\u0300-\u036f]/g, '').replace(/[^A-Za-z0-9]+/g, '_').replace(/^_+|_+$/g, '') || code(n)
  const measures = (s.measures ?? []).map(word)
  const attributes = (s.attributes ?? []).map(word)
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
export function ensureDataset(doc: DDefinition, source: ModelSource, fields: DField[] = [], calculated: DCalculated[] = []): { dataset: string; created: boolean } | null {
  const same = doc.datasets.find((d) => { const s = sourceOf(d); return !!s && sameQuestion(s, source) && JSON.stringify(d.calculated ?? []) === JSON.stringify(calculated) })
  if (same) return { dataset: same.name, created: false }
  if (doc.datasets.length >= MAX_DATASETS) return null
  const name = nameOfQuestion(source, doc.datasets.map((d) => d.name))
  doc.datasets.push({ name, source: clone(source), fields: clone(fields), calculated: clone(calculated) })
  return { dataset: name, created: true }
}

/** The columns a question has, taken from the fields of a dataset of the same model (the attributes first, then the measures). */
export function fieldsOfQuestion(from: DDataset | undefined, source: ModelSource): DField[] {
  const have = new Map((from?.fields ?? []).map((f) => [f.name, f]))
  return [...(source.attributes ?? []), ...(source.measures ?? [])].flatMap((n) => (have.has(n) ? [clone(have.get(n)!)] : []))
}

/** The datasets nothing reads any more (no tile, no parameter's choices, no expression that names one): what a tile left when it
 *  moved to the dataset of another question. Those of the other kinds are never touched. */
export function unusedModelDatasets(doc: DDefinition): string[] {
  // what a tile, a parameter's list or a calculated field of another dataset (`SUM([m], "x")`, LOOKUP) names
  const text = JSON.stringify([doc.sections, doc.parameters, doc.datasets.map((d) => d.calculated ?? [])])
  return doc.datasets.filter((d) => isModelDataset(d) && !text.includes(`"${d.name}"`) && !text.includes(`\\"${d.name}\\"`)).map((d) => d.name)
}

/** The dataset a tile left, taken out when nothing reads it any more. */
export function dropIfUnused(doc: DDefinition, name: string): boolean {
  if (!unusedModelDatasets(doc).includes(name)) return false
  doc.datasets.splice(doc.datasets.findIndex((d) => d.name === name), 1)
  return true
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
