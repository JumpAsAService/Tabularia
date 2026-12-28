// The semantic model designer's own logic, with no screen in it: the edits of the model's JSON
// (docs/specs/semantic-models.md, «The model»), the question the middle band builds, the problems
// the gateway lists by element and the way each failure of a route is told apart. Every edit
// returns a new model and leaves the old one alone, so the page can hold an undo and compare a
// draft with what was saved.
import { engineFamily } from '~/composables/useClickhouseServers'
import { fieldKind } from '~/composables/reportDesignModel'
import { highlightTokens, ORDER_CALLS } from '~/composables/reportExpressions'
import type {
  SemanticAsk, SemanticChecked, SemanticFilter, SemanticLastCheck, SemanticProblem, SemanticRuleWriters, SemanticWarning,
} from '~/composables/useSemanticModels'

export type SmModel = Record<string, any>
/** `many`: the table has many rows for one key of `from` (a bridge): what is beyond it counts a fact row once in each group. */
export interface SmJoin { from: string, on: [string, string][], many?: boolean }
export interface SmTable { alias: string, datasource_id: number, join?: SmJoin }
export interface SmAttribute {
  name: string
  table: string
  column?: string
  expression?: string
  dates?: boolean
  description?: string
  hidden?: boolean
  /** ordered by another attribute of the same table (or a date level of one): the groups come out in the order of its values */
  sort_by?: string
}
export interface SmMeasure {
  name: string
  expression: string
  format?: string
  description?: string
  certified?: boolean
  hidden?: boolean
  /** the attributes it is not added along, in the author's order (collapsed from the last to the first) */
  semi_additive?: SmSemiItem[]
}
export interface SmSemiItem { attribute: string, take: SmSemiTake }
export type SmSemiTake = 'last' | 'first' | 'min' | 'max' | 'avg' | 'sum'
/** The ways to take a value along an attribute of a semi-additive list, as the model's JSON writes them. */
export const SEMI_TAKES: readonly SmSemiTake[] = ['last', 'first', 'min', 'max', 'avg', 'sum']
/** The longest list a measure may have (the gateway's own limit). */
export const MAX_SEMI_ITEMS = 8
export interface SmHierarchy { name: string, levels: string[] }
/** The model summed at a grain: attributes and date levels (`Date.year`), in the order the author gave them. */
export interface SmAggregate { name: string, grain: string[] }
/** The most aggregates a model may have, and the most names in a grain (the gateway's own limits). */
export const MAX_AGGREGATES = 20
export const MAX_GRAIN = 16
export interface SmRowRule { attribute: string, permissions: { datasource_id: number | null, who: string, value: string } }

/** The stable keys of the levels `dates: true` adds, in the model's JSON. */
export const DATE_LEVELS = ['year', 'quarter', 'month', 'day', 'week'] as const

/** A model with nothing in it, as the gateway starts one. */
export function emptyModel(): SmModel {
  return { format: 1, tables: [], attributes: [], hierarchies: [], measures: [], mode: 'live' }
}

const clone = <T>(v: T): T => JSON.parse(JSON.stringify(v))
const list = (m: SmModel, k: string): any[] => (Array.isArray(m[k]) ? m[k] : [])

export const tablesOf = (m: SmModel): SmTable[] => list(m, 'tables')
export const attributesOf = (m: SmModel): SmAttribute[] => list(m, 'attributes')
export const measuresOf = (m: SmModel): SmMeasure[] => list(m, 'measures')

/** Whether a measure works in the order of the answer (RUNNING or PREVIOUS in its formula, or in a measure it names, however
 *  deep): the answer cannot be sorted by it, because it runs over the order of the sort. */
export function followsSort(model: SmModel, name: string, seen: Set<string> = new Set()): boolean {
  if (seen.has(name)) return false
  seen.add(name)
  const expr = measuresOf(model).find((x) => x.name === name)?.expression ?? ''
  for (const t of highlightTokens(expr)) {
    if (t.kind === 'fn' && ORDER_CALLS.has(t.text.toUpperCase())) return true
    if (t.kind === 'field' && t.text.endsWith(']') && followsSort(model, t.text.slice(1, -1).replaceAll(']]', ']'), seen)) return true
  }
  return false
}
export const hierarchiesOf = (m: SmModel): SmHierarchy[] => list(m, 'hierarchies')
export const rowRulesOf = (m: SmModel): SmRowRule[] => list(m, 'row_rules')
export const aggregatesOf = (m: SmModel): SmAggregate[] => list(m, 'aggregates')

/** Every table of the model, the facts first. */
export function allTables(m: SmModel): SmTable[] {
  return [...(m.facts ? [m.facts as SmTable] : []), ...tablesOf(m)]
}

/** A table that is on the canvas but not in the model: it joins to nothing yet, and neither the engine
 * nor a question sees it (the gateway keeps it in `diagram.loose`, next to where the cards are). */
export interface SmLoose { alias: string, datasource_id: number }

export function looseOf(m: SmModel): SmLoose[] {
  const l = m.diagram?.loose
  return Array.isArray(l) ? l : []
}

export const isLoose = (m: SmModel, alias: string) => looseOf(m).some((t) => t.alias === alias)

/** Every table the canvas draws: the model's (the facts first), then the loose ones. */
export function canvasTables(m: SmModel): SmTable[] {
  return [...allTables(m), ...looseOf(m).map((t) => ({ alias: t.alias, datasource_id: t.datasource_id }))]
}

export function tableDatasource(m: SmModel, alias: string): number | null {
  return canvasTables(m).find((t) => t.alias === alias)?.datasource_id ?? null
}

// ── names ────────────────────────────────────────────────────────────────────

/** A name nobody uses yet among the given ones: `Name`, `Name 2`, `Name 3`. */
export function uniqueName(wanted: string, taken: Iterable<string>): string {
  const used = new Set(taken)
  const base = wanted.trim() || 'Item'
  if (!used.has(base)) return base
  for (let i = 2; ; i++) if (!used.has(`${base} ${i}`)) return `${base} ${i}`
}

/** The names attributes and measures share (they must be unique across both). */
export function itemNames(m: SmModel): string[] {
  return [...attributesOf(m).map((a) => a.name), ...measuresOf(m).map((x) => x.name)]
}

/** An alias made of letters, digits and `_` out of a datasource's name. */
export function aliasFor(name: string, taken: Iterable<string>): string {
  const used = new Set([...taken].map((a) => a.toLowerCase()))
  let base = name.normalize('NFD').replace(/[̀-ͯ]/g, '').toLowerCase().replace(/[^a-z0-9]+/g, '_').replace(/^_+|_+$/g, '').slice(0, 40)
  if (!base) base = 'table'
  if (/^\d/.test(base)) base = `t_${base}`
  if (!used.has(base)) return base
  for (let i = 2; ; i++) if (!used.has(`${base}_${i}`)) return `${base}_${i}`
}

/** A column's name as a first label of an attribute: `order_date` is «Order date». */
export function labelOfColumn(column: string): string {
  const s = column.replace(/[_\s]+/g, ' ').trim()
  return s ? s[0].toUpperCase() + s.slice(1) : column
}

// ── the tables ───────────────────────────────────────────────────────────────

export function setFacts(m: SmModel, datasourceId: number, alias: string): SmModel {
  const next = clone(m)
  const was = next.facts?.alias as string | undefined
  next.facts = { alias, datasource_id: datasourceId }
  if (was && was !== alias) dropPositions(next, [was])
  return next
}

/** Adds a dimension joined from `from` (a table already there). */
export function addTable(m: SmModel, t: { alias: string, datasource_id: number, from: string, on?: [string, string][] }): SmModel {
  const next = clone(m)
  next.tables = [...tablesOf(next), { alias: t.alias, datasource_id: t.datasource_id, join: { from: t.from, on: t.on ?? [] } }]
  return next
}

/** The aliases that hang from `alias` through the joins, itself included: what goes with it. */
export function branchOf(m: SmModel, alias: string): string[] {
  const out = [alias]
  for (let grew = true; grew;) {
    grew = false
    for (const t of tablesOf(m)) if (t.join && out.includes(t.join.from) && !out.includes(t.alias)) { out.push(t.alias); grew = true }
  }
  return out
}

export interface Removal {
  model: SmModel
  tables: string[]
  attributes: string[]
  /** the row rules that filter on one of those attributes: they stay, and stop the saving until changed */
  rules: number
  /** the items of semi-additive lists that name one of those attributes: they stay too, for the same reason */
  semi: number
}

/** Takes a table out with the tables that join from it and the attributes on any of them. The
 * hierarchies that named an attribute that went lose that level, or go; the row rules stay (see
 * `dropAttributeUses`). The
 * measures are left alone: the next check says which of them read a column that is gone. */
export function removeTable(m: SmModel, alias: string, opts: { toLoose?: boolean } = {}): Removal {
  // a loose table is not in the model: it only leaves the canvas
  if (isLoose(m, alias)) return { model: removeLoose(m, alias), tables: [alias], attributes: [], rules: 0, semi: 0 }
  const gone = branchOf(m, alias)
  const next = clone(m)
  next.tables = tablesOf(next).filter((t) => !gone.includes(t.alias))
  const lost = attributesOf(next).filter((a) => gone.includes(a.table)).map((a) => a.name)
  next.attributes = attributesOf(next).filter((a) => !gone.includes(a.table))
  if (opts.toLoose) {
    // they stay on the canvas where they were, with no join: the person may join them again
    const ds = new Map(tablesOf(m).map((t) => [t.alias, t.datasource_id]))
    next.diagram = { ...(next.diagram ?? {}), loose: [...looseOf(next), ...gone.filter((a) => ds.has(a)).map((a) => ({ alias: a, datasource_id: ds.get(a)! }))] }
  } else {
    dropPositions(next, gone)
  }
  const rules = rowRulesOf(m).filter((r) => lost.includes(r.attribute)).length
  const semi = lost.reduce((n, a) => n + semiUses(m, a), 0)
  return { model: dropAttributeUses(next, lost), tables: gone, attributes: lost, rules, semi }
}

export function setJoin(m: SmModel, alias: string, patch: Partial<{ from: string, datasource_id: number, on: [string, string][], many: boolean }>): SmModel {
  const next = clone(m)
  const t = tablesOf(next).find((x) => x.alias === alias)
  if (!t) return next
  if (patch.datasource_id !== undefined) t.datasource_id = patch.datasource_id
  if (patch.from !== undefined || patch.on !== undefined || patch.many !== undefined) {
    // a join that starts from another table is another join: it says «many» again if it is one
    const moved = patch.from !== undefined && patch.from !== t.join?.from
    const many = patch.many ?? (moved ? false : t.join?.many)
    // `many` is written only when it is true: a model that has none keeps the JSON it had
    t.join = { from: patch.from ?? t.join?.from ?? '', on: patch.on ?? t.join?.on ?? [], ...(many ? { many: true } : {}) }
  }
  return next
}

// ── many-to-many: a bridge table ─────────────────────────────────────────────

/** The most joins of a model that may be many-to-many (the gateway's own limit). */
export const MAX_MANY_JOINS = 4

/** Whether a table is reached through a many-to-many join: its own, or one of the tables on its way to the facts. */
export function beyondMany(m: SmModel, alias: string): boolean {
  const byAlias = new Map(tablesOf(m).map((t) => [t.alias, t]))
  let cur = byAlias.get(alias)
  for (let steps = 0; cur?.join && steps <= byAlias.size; steps++) {
    if (cur.join.many) return true
    cur = byAlias.get(cur.join.from)
  }
  return false
}

/** Whether an attribute (or one of its date levels) is beyond a many-to-many join: its rows do not add up to the total. */
export function attributeBeyondMany(m: SmModel, name: string): boolean {
  const a = attributesOf(m).find((x) => x.name === name) ?? attributesOf(m).find((x) => x.dates && name.startsWith(`${x.name}.`))
  return !!a && beyondMany(m, a.table)
}

/** Why a join cannot be made many-to-many (null when it can): the model has as many as it may, or the table it joins
 * from is already beyond one, or one hangs from this table (one bridge on a path). A join that is many already may always be turned off. */
export function manyRefusal(m: SmModel, alias: string): 'full' | 'beyond' | 'below' | null {
  const t = tablesOf(m).find((x) => x.alias === alias)
  if (!t?.join || t.join.many) return null
  if (beyondMany(m, t.join.from)) return 'beyond'
  // a table that hangs from this one is already a bridge: this one would be a bridge before a bridge
  if (branchOf(m, alias).some((a) => a !== alias && tablesOf(m).find((x) => x.alias === a)?.join?.many)) return 'below'
  return tablesOf(m).filter((x) => x.join?.many).length >= MAX_MANY_JOINS ? 'full' : null
}

/** The tables a table may join from: every one but itself and the ones that hang from it (that
 * would close a cycle). */
export function joinableFrom(m: SmModel, alias: string): string[] {
  const below = branchOf(m, alias)
  return allTables(m).map((t) => t.alias).filter((a) => !below.includes(a))
}

/** Renames an alias everywhere it is written: the joins, the attributes and every `[alias.column]`
 * of a formula. Refused (the model unchanged) when the new alias is taken or not letters, digits
 * and `_`. */
export function renameAlias(m: SmModel, from: string, to: string): SmModel {
  if (from === to || !/^[A-Za-z0-9_]+$/.test(to) || canvasTables(m).some((t) => t.alias === to)) return m
  const next = clone(m)
  if (next.facts?.alias === from) next.facts.alias = to
  for (const l of looseOf(next)) if (l.alias === from) l.alias = to
  for (const t of tablesOf(next)) {
    if (t.alias === from) t.alias = to
    if (t.join?.from === from) t.join.from = to
  }
  const rewrite = (e: string) => e.replaceAll(`[${from}.`, `[${to}.`)
  for (const a of attributesOf(next)) {
    if (a.table === from) a.table = to
    if (a.expression) a.expression = rewrite(a.expression)
  }
  for (const x of measuresOf(next)) x.expression = rewrite(x.expression)
  const at = positionsOf(next)[from]
  if (at) {
    const kept = { ...positionsOf(next) }
    delete kept[from]
    next.diagram = { ...(next.diagram ?? {}), positions: { ...kept, [to]: at } }
  }
  return next
}

// ── where the tables are drawn on the canvas ─────────────────────────────────

/** A place on the canvas: the top left corner of a table's card. */
export interface SmPoint { x: number, y: number }

/** The farthest a place may be from the origin: the gateway refuses more (and a browser cannot draw it). */
export const MAX_DIAGRAM_COORD = 1e6

/** `diagram.positions`: where the person put each table. Only layout: the engine ignores it. */
export function positionsOf(m: SmModel): Record<string, SmPoint> {
  const p = m.diagram?.positions
  return p && typeof p === 'object' && !Array.isArray(p) ? p : {}
}

/** The narrowest and the widest a card may be made (the gateway accepts a wider range). */
/** The tables of a model, the facts included, and the loose ones on its canvas: the gateway's limits. */
export const MAX_TABLES = 64
export const MAX_LOOSE = 64
export const MIN_CARD_W = 200
export const MAX_CARD_W = 640

/** `diagram.positions[alias].w`: the width the person gave a card, for those that have one. */
export function widthsOf(m: SmModel): Record<string, number> {
  const out: Record<string, number> = {}
  for (const [a, p] of Object.entries(positionsOf(m))) {
    const w = (p as { w?: unknown }).w
    if (typeof w === 'number' && Number.isFinite(w)) out[a] = w
  }
  return out
}

/** The diagram with whatever is left of it: no empty `positions`, no empty `loose`, and no `diagram` at all
 * when nothing is. */
function tidyDiagram(m: SmModel) {
  const d = m.diagram
  if (!d) return
  if (d.positions && !Object.keys(d.positions).length) delete d.positions
  if (d.loose && !d.loose.length) delete d.loose
  if (!Object.keys(d).length) delete m.diagram
}

function dropPositions(m: SmModel, aliases: string[]) {
  const p = m.diagram?.positions
  if (!p) return
  for (const a of aliases) delete p[a]
  tidyDiagram(m)
}

const fitCoord = (n: number) => Math.max(-MAX_DIAGRAM_COORD, Math.min(MAX_DIAGRAM_COORD, Math.round(Number.isFinite(n) ? n : 0)))
export const fitWidth = (w: number) => Math.max(MIN_CARD_W, Math.min(MAX_CARD_W, Math.round(Number.isFinite(w) ? w : MIN_CARD_W)))

/** Where a table is put (rounded; kept inside what the gateway accepts). Its width, if it has one, stays. */
export function setPosition(m: SmModel, alias: string, at: SmPoint): SmModel {
  const next = clone(m)
  const w = widthsOf(next)[alias]
  next.diagram = { ...(next.diagram ?? {}), positions: { ...positionsOf(next), [alias]: { x: fitCoord(at.x), y: fitCoord(at.y), ...(w !== undefined ? { w } : {}) } } }
  return next
}

/** The width of a table's card (kept between `MIN_CARD_W` and `MAX_CARD_W`). It is kept with the place the
 * card has, `at` when it has none yet. */
export function setWidth(m: SmModel, alias: string, w: number, at?: SmPoint): SmModel {
  const have = positionsOf(m)[alias]
  const spot = have ?? at
  if (!spot) return m
  const next = clone(m)
  next.diagram = { ...(next.diagram ?? {}), positions: { ...positionsOf(next), [alias]: { x: fitCoord(spot.x), y: fitCoord(spot.y), w: fitWidth(w) } } }
  return next
}

/** All the places at once (the «Arrange» button): the old ones are replaced, the widths and the loose tables stay. */
export function setPositions(m: SmModel, at: Record<string, SmPoint>): SmModel {
  const widths = widthsOf(m)
  let next = clone(m)
  const loose = looseOf(m)
  delete next.diagram
  if (loose.length) next.diagram = { loose }
  for (const [alias, p] of Object.entries(at)) next = setPosition(next, alias, p)
  for (const [alias, w] of Object.entries(widths)) if (at[alias]) next = setWidth(next, alias, w)
  return next
}

/** The model without a place for a table that is not on the canvas (the gateway refuses those), without a
 * loose table that is in the model too, and no empty `diagram`. */
export function prunePositions(m: SmModel): SmModel {
  const inModel = new Set(allTables(m).map((t) => t.alias))
  const loose = looseOf(m)
  const doubled = loose.filter((t) => inModel.has(t.alias))
  const have = new Set(canvasTables(m).map((t) => t.alias))
  const stale = Object.keys(positionsOf(m)).filter((a) => !have.has(a))
  const empty = !!m.diagram && ((m.diagram.positions && !Object.keys(m.diagram.positions).length) || (m.diagram.loose && !m.diagram.loose.length) || !Object.keys(m.diagram).length)
  if (!stale.length && !doubled.length && !empty) return m
  const next = clone(m)
  if (doubled.length) next.diagram.loose = loose.filter((t) => !inModel.has(t.alias))
  dropPositions(next, stale)
  tidyDiagram(next)
  return next
}

// ── the tables that are on the canvas and not in the model ───────────────────

/** A table put on the canvas with no join: it stays out of the model until a column is dragged onto it. */
export function addLoose(m: SmModel, t: SmLoose): SmModel {
  const next = clone(m)
  next.diagram = { ...(next.diagram ?? {}), loose: [...looseOf(next), { alias: t.alias, datasource_id: t.datasource_id }] }
  return next
}

/** A loose table taken off the canvas, with its place. */
export function removeLoose(m: SmModel, alias: string): SmModel {
  const next = clone(m)
  if (next.diagram?.loose) next.diagram.loose = looseOf(next).filter((t) => t.alias !== alias)
  dropPositions(next, [alias])
  tidyDiagram(next)
  return next
}

/** The datasource of a loose table changed. */
export function setLooseDatasource(m: SmModel, alias: string, datasourceId: number): SmModel {
  const next = clone(m)
  const t = looseOf(next).find((x) => x.alias === alias)
  if (t) t.datasource_id = datasourceId
  return next
}

/** A loose table joins the model as a dimension that joins from `from`, on the pairs given; it stops being loose. */
export function joinLoose(m: SmModel, alias: string, from: string, on: [string, string][]): SmModel {
  const t = looseOf(m).find((x) => x.alias === alias)
  if (!t) return m
  const next = clone(m)
  next.diagram.loose = looseOf(next).filter((x) => x.alias !== alias)
  tidyDiagram(next)
  return addTable(next, { alias, datasource_id: t.datasource_id, from, on })
}

/** The model without its layout: what a question can tell apart (a table moved is no new question). */
export function withoutDiagram(m: SmModel): SmModel {
  if (!m.diagram) return m
  const next = clone(m)
  delete next.diagram
  return next
}

// ── attributes, measures, hierarchies ────────────────────────────────────────

/** The first name of an attribute made of a column: «Order date», and «Order date (calendar_2)» when the table is a
 * role of a datasource that is on the canvas under another alias too: two roles of one table are told apart by their alias. */
export function defaultAttributeName(m: SmModel, table: string, column: string): string {
  const ds = tableDatasource(m, table)
  const shared = ds !== null && canvasTables(m).some((t) => t.alias !== table && t.datasource_id === ds)
  return shared ? `${labelOfColumn(column)} (${table})` : labelOfColumn(column)
}

export function addAttribute(m: SmModel, a: { table: string, column: string, dates?: boolean, name?: string }): SmModel {
  const next = clone(m)
  const name = uniqueName(a.name ?? defaultAttributeName(next, a.table, a.column), itemNames(next))
  next.attributes = [...attributesOf(next), { name, table: a.table, column: a.column, ...(a.dates ? { dates: true } : {}) }]
  return a.dates ? withDateHierarchy(next, name) : next
}

/** The levels of a date's own hierarchy: from the year down to the day. */
export const DATE_HIERARCHY_LEVELS = ['year', 'month', 'day'] as const
/** The hierarchies a model may have (the gateway's limit). */
export const MAX_HIERARCHIES = 100

/** Whether a date has its hierarchy, year › month › day (whatever it is named). */
export const hasDateHierarchy = (m: SmModel, attribute: string): boolean => {
  const levels = JSON.stringify(DATE_HIERARCHY_LEVELS.map((l) => `${attribute}.${l}`))
  return hierarchiesOf(m).some((h) => JSON.stringify(h.levels) === levels)
}

/** A date comes with its hierarchy, year › month › day, named as the date: the question goes down it at once.
 * Nothing is added when a hierarchy with those levels is there already, or when the model has as many
 * hierarchies as it may. It is an ordinary hierarchy: renamed, changed or removed as any other. */
export function withDateHierarchy(m: SmModel, attribute: string): SmModel {
  const levels = DATE_HIERARCHY_LEVELS.map((l) => `${attribute}.${l}`)
  const have = hierarchiesOf(m)
  if (have.length >= MAX_HIERARCHIES || hasDateHierarchy(m, attribute)) return m
  const next = clone(m)
  next.hierarchies = [...have, { name: uniqueName(attribute, have.map((h) => h.name)), levels }]
  return next
}

export function addCalculatedAttribute(m: SmModel, table: string, name: string): SmModel {
  const next = clone(m)
  next.attributes = [...attributesOf(next), { name: uniqueName(name, itemNames(next)), table, expression: '' }]
  return next
}

export function addMeasure(m: SmModel, name: string, expression = ''): SmModel {
  const next = clone(m)
  next.measures = [...measuresOf(next), { name: uniqueName(name, itemNames(next)), expression }]
  return next
}

/** The names a level may take: every attribute, and for one with dates its levels. */
export function levelChoices(m: SmModel): string[] {
  return attributesOf(m).flatMap((a) => [a.name, ...(a.dates ? DATE_LEVELS.map((l) => `${a.name}.${l}`) : [])])
}

/** The keys an attribute may be ordered by (`sort_by`): the other attributes of its table that have no key of their own (an
 * order does not follow a chain), and the date levels of those that are dates. An attribute that is the key of another has
 * none to choose (it would make a chain), nor has one beyond a many-to-many join, and the key it has stays in the list even when it is no longer a good one, so the
 * person sees it (the check refuses it). */
export function sortByChoices(m: SmModel, name: string): string[] {
  const me = attributesOf(m).find((a) => a.name === name)
  // beyond a many-to-many join a fact row has several values of the name and of its key: no key to choose (one already set stays, to be cleared)
  if (!me || beyondMany(m, me.table) || attributesOf(m).some((a) => a.sort_by && a.name !== name && (a.sort_by === name || a.sort_by.startsWith(`${name}.`)))) {
    return me?.sort_by ? [me.sort_by] : []
  }
  const out = attributesOf(m).filter((a) => a.table === me.table && a.name !== name && !a.sort_by)
    .flatMap((a) => [a.name, ...(a.dates ? DATE_LEVELS.map((l) => `${a.name}.${l}`) : [])])
  return me.sort_by && !out.includes(me.sort_by) ? [me.sort_by, ...out] : out
}

/** Takes out a name's use in hierarchies (its levels, and the hierarchy when none is left) and in
 * row rules (the rule goes). `names` are attribute names; a date level `name.year` goes with it. */
function dropAttributeUses(m: SmModel, names: string[]): SmModel {
  if (!names.length) return m
  const gone = (lvl: string) => names.includes(lvl) || names.some((n) => lvl.startsWith(`${n}.`))
  m.hierarchies = hierarchiesOf(m).map((h) => ({ ...h, levels: h.levels.filter((l) => !gone(l)) })).filter((h) => h.levels.length)
  // an aggregate loses that name from its grain (one left with none is refused by the check, until it is changed or removed)
  if (aggregatesOf(m).length) m.aggregates = aggregatesOf(m).map((a) => ({ ...a, grain: a.grain.filter((g) => !gone(g)) }))
  // the row rules stay: a rule taken out with its attribute would open the rows to everyone. One naming
  // an attribute that is gone is refused by the check, so the person changes it or removes it themselves.
  return m
}

export function removeAttribute(m: SmModel, name: string): SmModel {
  const next = clone(m)
  next.attributes = attributesOf(next).filter((a) => a.name !== name)
  return dropAttributeUses(next, [name])
}

export function removeMeasure(m: SmModel, name: string): SmModel {
  const next = clone(m)
  next.measures = measuresOf(next).filter((x) => x.name !== name)
  return next
}

/** Renames an attribute or a measure, and what names it: the hierarchies' levels, the row rules
 * and every `[Name]` of a formula. Refused (the model unchanged) when the name is taken or empty. */
export function renameItem(m: SmModel, from: string, to: string): SmModel {
  const name = to.trim()
  if (!name || name === from || itemNames(m).includes(name)) return m
  const next = clone(m)
  const rewrite = (e: string) => e.replaceAll(`[${from.replaceAll(']', ']]')}]`, `[${name.replaceAll(']', ']]')}]`)
  for (const a of attributesOf(next)) {
    if (a.name === from) a.name = name
    if (a.expression) a.expression = rewrite(a.expression)
    // the key an attribute is ordered by: its name, or a date level of it
    if (a.sort_by === from) a.sort_by = name
    else if (a.sort_by?.startsWith(`${from}.`)) a.sort_by = `${name}${a.sort_by.slice(from.length)}`
  }
  for (const x of measuresOf(next)) {
    if (x.name === from) x.name = name
    x.expression = rewrite(x.expression)
    for (const i of x.semi_additive ?? []) if (i.attribute === from) i.attribute = name
  }
  for (const h of hierarchiesOf(next)) h.levels = h.levels.map((l) => (l === from ? name : l.startsWith(`${from}.`) ? `${name}${l.slice(from.length)}` : l))
  for (const a of aggregatesOf(next)) a.grain = a.grain.map((l) => (l === from ? name : l.startsWith(`${from}.`) ? `${name}${l.slice(from.length)}` : l))
  for (const r of rowRulesOf(next)) if (r.attribute === from) r.attribute = name
  return next
}

export function patchAttribute(m: SmModel, name: string, patch: Partial<SmAttribute>): SmModel {
  const next = clone(m)
  const a = attributesOf(next).find((x) => x.name === name)
  const was = attributesOf(m).find((x) => x.name === name)
  if (a) Object.assign(a, patch)
  if (a && 'sort_by' in patch && !patch.sort_by) delete a.sort_by // no key: the field goes from the JSON
  // a date's levels are named after it: the ones in use go when it stops being a date (its hierarchy with
  // them), and it gets its hierarchy when it becomes one
  if (patch.dates === false) return dropAttributeUses(next, DATE_LEVELS.map((l) => `${name}.${l}`))
  return patch.dates === true && a && !was?.dates ? withDateHierarchy(next, name) : next
}

// ── semi-additive measures: the list of attributes a measure is not added along ──
// The order of the list is a choice of the author and part of the meaning (the engine collapses from the
// LAST item to the first), so it is edited in place and never sorted. A list that empties goes from the
// JSON (no `semi_additive: []`). An attribute that is renamed is renamed in the lists; one that is removed
// leaves its items where they are, as the row rules stay: dropping them would turn a stock into a sum over
// time without a word, so the model cannot be saved until the person changes or removes the item.
export const semiOf = (m: SmModel, measure: string): SmSemiItem[] => measuresOf(m).find((x) => x.name === measure)?.semi_additive ?? []

function withSemi(m: SmModel, measure: string, change: (items: SmSemiItem[]) => SmSemiItem[] | null): SmModel {
  const cur = semiOf(m, measure)
  const out = change(cur.map((i) => ({ ...i })))
  if (out === null) return m
  const next = clone(m)
  const x = measuresOf(next).find((i) => i.name === measure)
  if (!x) return m
  if (out.length) x.semi_additive = out
  else delete x.semi_additive
  return next
}

/** The attributes of the model a list may still take (the ones it does not name yet), the dates first. */
export function semiChoices(m: SmModel, measure: string): string[] {
  const used = new Set(semiOf(m, measure).map((i) => i.attribute))
  // not the attributes beyond a many-to-many join: a fact row has several values of them, and the check refuses the item
  const free = attributesOf(m).filter((a) => !used.has(a.name) && !beyondMany(m, a.table))
  return [...free.filter((a) => a.dates), ...free.filter((a) => !a.dates)].map((a) => a.name)
}

/** Adds an item at the end of the list: the attribute given, or the first one free (a date first), taking the last value.
 * Unchanged when the list is full or every attribute is in it. */
export function addSemiItem(m: SmModel, measure: string, attribute?: string, take: SmSemiTake = 'last'): SmModel {
  return withSemi(m, measure, (items) => {
    const name = attribute ?? semiChoices(m, measure)[0]
    if (!name || items.length >= MAX_SEMI_ITEMS || items.some((i) => i.attribute === name)) return null
    return [...items, { attribute: name, take }]
  })
}

export function patchSemiItem(m: SmModel, measure: string, index: number, patch: Partial<SmSemiItem>): SmModel {
  return withSemi(m, measure, (items) => {
    if (!items[index]) return null
    // the same attribute twice is a refusal of the check, not something the editor makes
    if (patch.attribute !== undefined && items.some((i, k) => k !== index && i.attribute === patch.attribute)) return null
    items[index] = { ...items[index], ...patch }
    return items
  })
}

export function removeSemiItem(m: SmModel, measure: string, index: number): SmModel {
  return withSemi(m, measure, (items) => (items[index] ? items.filter((_, k) => k !== index) : null))
}

/** Moves an item one place earlier (-1) or later (1): the order is what the list means. */
export function moveSemiItem(m: SmModel, measure: string, index: number, by: -1 | 1): SmModel {
  return withSemi(m, measure, (items) => {
    const to = index + by
    if (!items[index] || to < 0 || to >= items.length) return null
    ;[items[index], items[to]] = [items[to], items[index]]
    return items
  })
}

/** How many items of the measures' lists name the attribute. */
export function semiUses(m: SmModel, attribute: string): number {
  return measuresOf(m).reduce((n, x) => n + (x.semi_additive ?? []).filter((i) => i.attribute === attribute).length, 0)
}

export const isSemiAdditive = (x: SmMeasure | undefined | null) => !!x?.semi_additive?.length

/** The rows of a list are keyed by their attribute (and how many times it came before, for a list the check
 * refuses), not by their place: a row moved is the same element, so the keyboard does not lose it. */
export function semiKeys(items: SmSemiItem[]): string[] {
  return items.map((it, j) => `${it.attribute}#${items.slice(0, j).filter((i) => i.attribute === it.attribute).length}`)
}

/** Where the focus goes after the item at `index` of a list of `length` items was moved one place
 * (`earlier`/`later`) or removed: the row it is on now and its buttons in order of preference (the
 * one pressed, or the other one when it reached an end of the list), the row that took a removed one's
 * place, or «Add an attribute» (`add`) when the list emptied. */
export function semiFocusAfter(what: 'earlier' | 'later' | 'remove', index: number, length: number): { row: number, buttons: string[] } {
  if (what === 'earlier') return { row: index - 1, buttons: ['earlier', 'later'] }
  if (what === 'later') return { row: index + 1, buttons: ['later', 'earlier'] }
  const left = length - 1
  return left > 0 ? { row: Math.min(index, left - 1), buttons: ['remove', 'add'] } : { row: 0, buttons: ['add'] }
}

export function patchMeasure(m: SmModel, name: string, patch: Partial<SmMeasure>): SmModel {
  const next = clone(m)
  const x = measuresOf(next).find((i) => i.name === name)
  if (x) Object.assign(x, patch)
  return next
}

export function addHierarchy(m: SmModel, name: string, levels: string[] = []): SmModel {
  const next = clone(m)
  next.hierarchies = [...hierarchiesOf(next), { name: uniqueName(name, hierarchiesOf(next).map((h) => h.name)), levels }]
  return next
}

export function patchHierarchy(m: SmModel, index: number, patch: Partial<SmHierarchy>): SmModel {
  const next = clone(m)
  const h = hierarchiesOf(next)[index]
  if (h) Object.assign(h, patch)
  return next
}

export function removeHierarchy(m: SmModel, index: number): SmModel {
  const next = clone(m)
  next.hierarchies = hierarchiesOf(next).filter((_, i) => i !== index)
  return next
}

// ── aggregates ───────────────────────────────────────────────────────────────

export function addAggregate(m: SmModel, name: string, grain: string[] = []): SmModel {
  const next = clone(m)
  next.aggregates = [...aggregatesOf(next), { name: uniqueName(name, aggregatesOf(next).map((a) => a.name)), grain }]
  return next
}

export function patchAggregate(m: SmModel, index: number, patch: Partial<SmAggregate>): SmModel {
  const next = clone(m)
  const a = aggregatesOf(next)[index]
  if (a) Object.assign(a, patch)
  return next
}

/** Takes an aggregate out; a model with none has no `aggregates` key. */
export function removeAggregate(m: SmModel, index: number): SmModel {
  const next = clone(m)
  next.aggregates = aggregatesOf(next).filter((_, i) => i !== index)
  if (!next.aggregates.length) delete next.aggregates
  return next
}

/** What the designer says of an aggregate, from the PUBLISHED version (what the runs write) and the runs (newest
 * first), not from the draft on screen: `written` (the published version has it, with this grain, and the latest
 * successful run wrote it for that version, with its rows when it says), `toWrite` (the published version has it and
 * no run wrote it yet: published again since, or never run), `notPublished` (the draft has it and the published
 * version does not), `changed` (the published version has one of that name with another grain) or
 * `needsMaterialized` (the draft is live: nothing writes them). The runs are what the gateway lists, so a list that
 * is short of the one that wrote it says `toWrite`: a hint, never a block. */
export type SmAggregateState =
  | { state: 'written', version: number, rows: number | null }
  | { state: 'toWrite', version: number | null }
  | { state: 'notPublished' }
  | { state: 'changed' }
  | { state: 'needsMaterialized' }

type RunAggregates = { status: string, version: number | null, aggregates?: { name: string, rows: number | null, auto?: boolean }[] }

export const setAutoAggregates = (m: SmModel, on: boolean): SmModel => ({ ...clone(m), auto_aggregates: on })

/** The aggregates the last successful run chose by itself, their names being their grains; null when no run was asked to yet:
 * the published version has the switch off (`asked`), or nothing has written it. */
export function automaticAggregates(publishedVersion: number | null, asked: boolean, runs: RunAggregates[]): { name: string, rows: number | null }[] | null {
  const last = runs.find((r) => r.status === 'SUCCESS')
  if (!asked || !last || publishedVersion == null || last.version !== publishedVersion) return null
  return (last.aggregates ?? []).filter((a) => a.auto)
}

export function aggregateState(
  model: SmModel, publishedVersion: number | null, runs: RunAggregates[],
  aggregate: SmAggregate, published: SmAggregate[],
): SmAggregateState {
  if (model.mode !== 'materialized') return { state: 'needsMaterialized' }
  if (publishedVersion == null) return { state: 'toWrite', version: null }
  const there = published.find((a) => a.name === aggregate.name)
  if (!there) return { state: 'notPublished' }
  if (JSON.stringify([...there.grain].sort()) !== JSON.stringify([...aggregate.grain].sort())) return { state: 'changed' }
  const last = runs.find((r) => r.status === 'SUCCESS')
  const hit = last && last.version === publishedVersion ? (last.aggregates ?? []).find((a) => !a.auto && a.name === aggregate.name) : undefined
  return hit ? { state: 'written', version: publishedVersion, rows: hit.rows } : { state: 'toWrite', version: publishedVersion }
}

// ── row rules ────────────────────────────────────────────────────────────────

export function addRowRule(m: SmModel, attribute = ''): SmModel {
  const next = clone(m)
  next.row_rules = [...rowRulesOf(next), { attribute, permissions: { datasource_id: null, who: '', value: '' } }]
  return next
}

export function patchRowRule(m: SmModel, index: number, patch: { attribute?: string, datasource_id?: number | null, who?: string, value?: string }): SmModel {
  const next = clone(m)
  const r = rowRulesOf(next)[index]
  if (!r) return next
  if (patch.attribute !== undefined) r.attribute = patch.attribute
  if (patch.datasource_id !== undefined) r.permissions.datasource_id = patch.datasource_id
  if (patch.who !== undefined) r.permissions.who = patch.who
  if (patch.value !== undefined) r.permissions.value = patch.value
  return next
}

export function removeRowRule(m: SmModel, index: number): SmModel {
  const next = clone(m)
  next.row_rules = rowRulesOf(next).filter((_, i) => i !== index)
  if (!next.row_rules.length) delete next.row_rules
  return next
}

// ── the output of a materialized model ───────────────────────────────────────

export function setMode(m: SmModel, mode: 'live' | 'materialized', projectId: number | null): SmModel {
  const next = clone(m)
  next.mode = mode
  if (mode === 'materialized') {
    next.materialized = { name: next.materialized?.name ?? '', project_id: next.materialized?.project_id ?? projectId }
    // its run may choose aggregates by itself: on unless the author said no
    next.auto_aggregates ??= true
  } else if (next.auto_aggregates) delete next.auto_aggregates // a live version has no run to write them, and is refused with it
  return next
}

/** The engines a model can be asked on: the SQL ones (Polars answers no model, its formulas are not SQL). */
export const MODEL_ENGINES = ['duckdb', 'chdb', 'clickhouse', 'bigquery']

/** The engine the model is asked and written on; null leaves it to the installation's default. */
export function setEngine(m: SmModel, engine: string | null): SmModel {
  const next = clone(m)
  if (engine) next.engine = engine
  else delete next.engine
  return next
}

/** The choices of the model's engine: the default, the SQL engines the administrator allows and, when the model
 * names one that is no longer allowed, that one too, said so (it is what the model is asked on until changed). */
export function engineChoices(catalog: { id: string, label: string, available: boolean, disabled_by_admin?: boolean }[],
  current: string | null | undefined, words: { byDefault: string, unavailable: (label: string) => string }): { value: string | null, label: string }[] {
  const usable = catalog.filter((e) => MODEL_ENGINES.includes(engineFamily(e.id)) && e.available && !e.disabled_by_admin)
  const out: { value: string | null, label: string }[] = [{ value: null, label: words.byDefault }]
  out.push(...usable.map((e) => ({ value: e.id as string | null, label: e.label })))
  if (current && !usable.some((e) => e.id === current)) {
    const label = catalog.find((e) => e.id === current)?.label ?? current
    out.push({ value: current, label: words.unavailable(label) })
  }
  return out
}

export function setMaterialized(m: SmModel, patch: { name?: string, project_id?: number | null }): SmModel {
  const next = clone(m)
  next.materialized = { ...(next.materialized ?? { name: '', project_id: null }), ...patch }
  return next
}

/** The model's JSON as the gateway wants it: a materialized output with no name or folder yet is
 * left out until it is a whole one (the gateway refuses half of it), the rest goes as it is. */
export function modelForSave(m: SmModel): SmModel {
  const next = clone(prunePositions(m))
  const o = next.materialized
  if (next.mode !== 'materialized' && o && !String(o.name ?? '').trim()) delete next.materialized
  return next
}

/** JSON with the keys in order, so that two models with the same content compare equal whatever
 * order the server kept the keys in. */
export function canonical(v: unknown): string {
  const walk = (x: any): any => (Array.isArray(x) ? x.map(walk) : x && typeof x === 'object'
    ? Object.fromEntries(Object.keys(x).sort().filter((k) => x[k] !== undefined).map((k) => [k, walk(x[k])])) : x)
  return JSON.stringify(walk(v))
}

export const sameModel = (a: SmModel, b: SmModel) => canonical(a) === canonical(b)

// ── what a question can say ──────────────────────────────────────────────────

export type ValueKind = 'text' | 'number' | 'date' | 'boolean' | 'unknown'

/** The kind of an attribute's values, to tell a text from a number in a filter: from the column's
 * type in its datasource (`columnType`), and by the level of a date. A calculated attribute is
 * not known: its text is sent as a number only when it reads as one. */
export function attributeKind(m: SmModel, name: string, columnType: (alias: string, column: string) => string | undefined): ValueKind {
  const known = attributesOf(m).find((a) => a.name === name)
  if (known) {
    if (known.dates) return 'date'
    if (!known.column) return 'unknown'
    const k = fieldKind(columnType(known.table, known.column))
    return k === 'other' ? 'unknown' : k
  }
  const cut = name.lastIndexOf('.')
  const base = cut > 0 ? attributesOf(m).find((a) => a.name === name.slice(0, cut)) : undefined
  if (base?.dates) return ['year', 'quarter', 'month'].includes(name.slice(cut + 1)) ? 'number' : 'date'
  return 'unknown'
}

export const FILTER_OPS: SemanticFilter['op'][] = ['=', '!=', 'in', 'not_in', '<', '<=', '>', '>=', 'between', 'is_null', 'not_null']

/** How many values an operator takes: 0, 1, two (`between`), or a list. */
export function opArity(op: SemanticFilter['op']): 0 | 1 | 2 | 'list' {
  if (op === 'is_null' || op === 'not_null') return 0
  if (op === 'between') return 2
  if (op === 'in' || op === 'not_in') return 'list'
  return 1
}

/** A value typed in a box, as the engine reads a literal of that kind: a number as a number, a
 * truth as a boolean, the rest as the text it is. Null when it cannot be one (an empty box, a
 * number that is not). */
export function coerceValue(text: string, kind: ValueKind): string | number | boolean | null {
  const s = text.trim()
  if (!s) return null
  const numeric = /^[-+]?(\d+\.?\d*|\.\d+)(e[-+]?\d+)?$/i.test(s)
  if (kind === 'number') return numeric ? Number(s) : null
  if (kind === 'boolean') return /^(true|1|yes|sì|si|vero)$/i.test(s) ? true : /^(false|0|no|falso)$/i.test(s) ? false : null
  if (kind === 'unknown' && numeric) return Number(s)
  return s
}

/** A list typed as `a, b, c`. */
export function splitValues(text: string): string[] {
  return text.split(',').map((x) => x.trim()).filter(Boolean)
}

/** A filter of the panel: what is typed, not yet what is sent. */
export interface PanelFilter { attribute: string, op: SemanticFilter['op'], text: string, to?: string }

/** What a drill step remembers of the value clicked: the cell as the answer gave it. */
export type DrillValue = string | number | boolean | null
/** A step down a hierarchy: the level that was open and the value of it that was chosen. */
export interface DrillStep { level: string, value: DrillValue }
/** A hierarchy added to the rows: `level` is the level the rows show now (the one after the steps in
 * `path`), and each step of `path` is a filter `level = value` the question asks besides the person's own. */
export interface PanelDrill { hierarchy: string, level: string, path: DrillStep[] }

/** The question the panel makes. */
export interface PanelQuestion {
  /** attributes, in order: the «Righe» */
  rows: string[]
  /** measures, in order: the «Valori» */
  values: string[]
  /** attributes spread into columns: the «Colonne» (an attribute is in the rows or in the columns, not both) */
  columns: string[]
  filters: PanelFilter[]
  sort: { by: string, direction: 'asc' | 'desc' } | null
  /** the hierarchies added to the rows, each at the level it is drilled to */
  drills: PanelDrill[]
}

export type PanelArea = 'rows' | 'values' | 'columns'

export const emptyQuestion = (): PanelQuestion => ({ rows: [], values: [], columns: [], filters: [], sort: null, drills: [] })

/** Puts a name on one of the areas (at `at`, or last); one name is on a single area once, a measure
 * only among the values and an attribute among the rows or the columns. A sort by a measure goes when
 * columns come (the answer is sorted by the rows' attributes only then). */
export function placeField(q: PanelQuestion, area: PanelArea, name: string, at?: number): PanelQuestion {
  const list = q[area].filter((x) => x !== name)
  const i = at === undefined ? list.length : Math.max(0, Math.min(at, list.length))
  list.splice(i, 0, name)
  const next: PanelQuestion = { ...q, [area]: list }
  if (area === 'rows') next.columns = q.columns.filter((x) => x !== name)
  if (area === 'columns') {
    next.rows = q.rows.filter((x) => x !== name)
    next.drills = q.drills.filter((d) => d.level !== name)
  }
  return next.columns.length && next.sort && !next.rows.includes(next.sort.by) ? { ...next, sort: null } : next
}

export function dropField(q: PanelQuestion, area: PanelArea, name: string): PanelQuestion {
  const next = { ...q, [area]: q[area].filter((x) => x !== name) }
  if (area === 'rows') next.drills = q.drills.filter((d) => d.level !== name)
  return next.sort && next.sort.by === name ? { ...next, sort: null } : next
}

/** Moves a name one place up or down on its area (the keyboard's way of ordering). */
export function moveField(q: PanelQuestion, area: PanelArea, name: string, by: -1 | 1): PanelQuestion {
  const i = q[area].indexOf(name)
  if (i < 0) return q
  return placeField(q, area, name, i + by)
}

/** Keeps only what the model still has: names that were renamed or removed leave the question. */
export function pruneQuestion(q: PanelQuestion, m: SmModel): PanelQuestion {
  const attrs = new Set(levelChoices(m))
  const measures = new Set(measuresOf(m).map((x) => x.name))
  const rows = q.rows.filter((a) => attrs.has(a))
  const values = q.values.filter((x) => measures.has(x))
  const columns = q.columns.filter((a) => attrs.has(a) && !rows.includes(a))
  const filters = q.filters.filter((f) => attrs.has(f.attribute))
  const drills = q.drills.filter((d) => {
    const levels = hierarchyLevels(m, d.hierarchy)
    return rows.includes(d.level) && levels[d.path.length] === d.level && d.path.every((s, i) => s.level === levels[i])
  })
  const sorts = (n: string) => rows.includes(n) || (!columns.length && values.includes(n))
  const sort = q.sort && sorts(q.sort.by) ? q.sort : null
  const same = rows.length === q.rows.length && values.length === q.values.length && columns.length === q.columns.length
    && filters.length === q.filters.length && drills.length === q.drills.length && sort === q.sort
  return same ? q : { rows, values, columns, filters, sort, drills }
}

// ── hierarchies in the question: drilling down ───────────────────────────────

export const hierarchyLevels = (m: SmModel, name: string): string[] => hierarchiesOf(m).find((h) => h.name === name)?.levels ?? []

/** The hierarchy that shows `row` as its current level, if the rows have one. */
export const drillAt = (q: PanelQuestion, row: string): PanelDrill | undefined => q.drills.find((d) => d.level === row)

/** Whether a click on a value of the column `row` goes down: it is a hierarchy's level and not its last. */
export function canDrillDown(q: PanelQuestion, m: SmModel, row: string): boolean {
  const d = drillAt(q, row)
  return !!d && d.path.length + 1 < hierarchyLevels(m, d.hierarchy).length
}

/** Adds a hierarchy to the rows at its first level, drilled to nothing (the first level of another
 * hierarchy, or the hierarchy itself again, is replaced: a row shows one level of one hierarchy). */
export function placeHierarchy(q: PanelQuestion, m: SmModel, name: string, at?: number): PanelQuestion {
  const first = hierarchyLevels(m, name)[0]
  if (!first) return q
  const again = q.drills.find((d) => d.hierarchy === name)
  const base: PanelQuestion = {
    ...q, rows: again ? q.rows.filter((r) => r !== again.level) : q.rows,
    drills: q.drills.filter((d) => d.hierarchy !== name && d.level !== first),
  }
  const placed = placeField(base, 'rows', first, again && at === undefined ? Math.min(q.rows.indexOf(again.level), base.rows.length) : at)
  return { ...placed, drills: [...placed.drills, { hierarchy: name, level: first, path: [] }] }
}

/** Shows another level of a drilled hierarchy in the place of the one on screen, with the steps of `path`. */
function showLevel(q: PanelQuestion, m: SmModel, d: PanelDrill, path: DrillStep[]): PanelQuestion {
  const next = hierarchyLevels(m, d.hierarchy)[path.length]
  const at = q.rows.indexOf(d.level)
  if (!next || at < 0) return q
  const rows = q.rows.map((r) => (r === d.level ? next : r)).filter((r, i) => r !== next || i === at)
  return {
    ...q, rows, columns: q.columns.filter((c) => c !== next),
    sort: q.sort && q.sort.by === d.level ? { ...q.sort, by: next } : q.sort,
    drills: q.drills.filter((x) => x === d || x.level !== next).map((x) => (x === d ? { ...d, level: next, path } : x)),
  }
}

/** A click on `value` in the column of a drilled level: the filter `level = value`, and the next level in its place. */
export function drillDown(q: PanelQuestion, m: SmModel, row: string, value: DrillValue): PanelQuestion {
  const d = drillAt(q, row)
  if (!d || !canDrillDown(q, m, row)) return q
  return showLevel(q, m, d, [...d.path, { level: row, value }])
}

/** Back to `depth` steps (0: the top level, nothing chosen): the filters of the steps below go, that level is shown again. */
export function drillTo(q: PanelQuestion, m: SmModel, hierarchy: string, depth: number): PanelQuestion {
  const d = q.drills.find((x) => x.hierarchy === hierarchy)
  if (!d || depth < 0 || depth >= d.path.length) return q
  return showLevel(q, m, d, d.path.slice(0, depth))
}

/** The path above the answer, one list for each drilled hierarchy: «All» and a step for each value chosen; the
 * last item is where the rows are now (not a button), the ones before it go back. */
export interface DrillCrumb { depth: number, value?: DrillValue, level?: string }
export function drillTrail(d: PanelDrill): DrillCrumb[] {
  return [{ depth: 0 }, ...d.path.map((s, i) => ({ depth: i + 1, value: s.value, level: s.level }))]
}

/** Columns spread the values of a measure: with columns and no measure there is nothing to ask. */
export const isAskable = (q: PanelQuestion) => (q.rows.length > 0 || q.values.length > 0) && !(q.columns.length > 0 && q.values.length === 0)

/** The filters that are whole: an operator that needs a value has it (and between has both). */
export function readyFilters(q: PanelQuestion): PanelFilter[] {
  return q.filters.filter((f) => {
    const n = opArity(f.op)
    if (n === 0) return true
    if (n === 2) return !!f.text.trim() && !!(f.to ?? '').trim()
    if (n === 'list') return splitValues(f.text).length > 0
    return !!f.text.trim()
  })
}

/** The body of the question the panel makes, over the draft or the published version. */
export function buildAsk(
  q: PanelQuestion, m: SmModel, columnType: (alias: string, column: string) => string | undefined,
  opts: { version: 'draft' | 'published', explain?: boolean, limit?: number, as?: SmAskAs | null },
): SemanticAsk {
  const filters: SemanticFilter[] = []
  for (const f of readyFilters(q)) {
    const kind = attributeKind(m, f.attribute, columnType)
    const one = (s: string) => coerceValue(s, kind) ?? s.trim()
    const n = opArity(f.op)
    if (n === 0) filters.push({ attribute: f.attribute, op: f.op })
    else if (n === 1) filters.push({ attribute: f.attribute, op: f.op, value: one(f.text) })
    else if (n === 2) filters.push({ attribute: f.attribute, op: f.op, values: [one(f.text), one(f.to ?? '')] })
    else filters.push({ attribute: f.attribute, op: f.op, values: splitValues(f.text).map(one) })
  }
  // the steps of a drilled hierarchy are filters of their own, after the person's
  for (const d of q.drills ?? []) {
    for (const step of d.path) {
      if (step.value === null) { filters.push({ attribute: step.level, op: 'is_null' }); continue }
      const kind = attributeKind(m, step.level, columnType)
      const v = typeof step.value === 'string' && (kind === 'number' || kind === 'boolean') ? coerceValue(step.value, kind) ?? step.value : step.value
      filters.push({ attribute: step.level, op: '=', value: v })
    }
  }
  // with columns the answer is sorted by the rows' attributes only
  const columns = q.columns ?? []
  const sort = q.sort && (!columns.length || q.rows.includes(q.sort.by)) ? q.sort : null
  const ask: SemanticAsk = {
    measures: q.values, attributes: q.rows, limit: opts.limit ?? 1000, version: opts.version,
    ...(columns.length ? { columns } : {}),
    ...(filters.length ? { filters } : {}),
    ...(sort ? { sort: [sort] } : {}),
  }
  if (opts.explain) ask.explain = true
  if (opts.as) ask.as = opts.as.kind === 'user' ? { user_id: opts.as.id } : { group_id: opts.as.id }
  return ask
}

// ── the answer's header ──────────────────────────────────────────────────────

export interface HeaderCell { text: string, colspan: number, rowspan: number, /** the column a leaf cell names */ column?: string }

/** The header of an answer: one line, or two when columns hold measures for several combinations (the
 * combination over the measure). A column that is not a pivot's spans both lines; with one measure the
 * combination alone is the header. A combination with several attributes reads `a · b`. */
export function answerHeader(columns: { name: string, pivot?: { values: string[], measure: string } }[]): HeaderCell[][] {
  const measures = new Set(columns.filter((c) => c.pivot).map((c) => c.pivot!.measure))
  const two = measures.size > 1
  const top: HeaderCell[] = []
  const bottom: HeaderCell[] = []
  let last = ''
  for (const c of columns) {
    if (!c.pivot) { top.push({ text: c.name, colspan: 1, rowspan: two ? 2 : 1, column: c.name }); last = ''; continue }
    const combo = c.pivot.values.join(' · ')
    if (!two) { top.push({ text: combo, colspan: 1, rowspan: 1, column: c.name }); continue }
    const same = last === c.pivot.values.join('\u0000') && top.length > 0
    if (same) top[top.length - 1].colspan += 1
    else top.push({ text: combo, colspan: 1, rowspan: 1 })
    last = c.pivot.values.join('\u0000')
    bottom.push({ text: c.pivot.measure, colspan: 1, rowspan: 1, column: c.name })
  }
  return two ? [top, bottom] : [top]
}

/** Who a question is asked as in the designer: a person or a group (null: the asker themselves). */
export interface SmAskAs { kind: 'user' | 'group', id: number, label: string }

/** Whether «ask as» is offered: only to whoever edits, and only when the model has row rules to try. */
export function askAsOffered(m: SmModel, editable: boolean): boolean {
  return editable && rowRulesOf(m).length > 0
}

/** The people and groups that can write a permissions datasource, as one line of names (groups first, then
 * people by their name, else their e-mail); `more` counts those the answer did not name. */
export function writersLine(w: Pick<SemanticRuleWriters, 'people' | 'groups' | 'more'>): { names: string[], more: number } {
  return {
    names: [...w.groups.map((g) => g.name), ...w.people.map((p) => p.full_name?.trim() || p.email)],
    more: w.more,
  }
}

/** A refusal (403) of a save, a check or a publication: the person can no longer edit this model, and the page
 * becomes read-only with a message (their edits stay on screen, unsent). */
export function lostEditing(f: SmFailure): boolean {
  return f.kind === 'forbidden'
}

// ── problems by element ──────────────────────────────────────────────────────

/** Where a problem is: a kind of element and its place in the list, or the model as a whole. */
export interface ProblemSpot { kind: 'facts' | 'tables' | 'attributes' | 'measures' | 'hierarchies' | 'row_rules' | 'aggregates' | 'materialized' | 'model', index: number | null, field: string }

/** `tables[1].join.from` is the `join.from` of table 1; `facts.datasource_id` the facts'. */
export function spotOf(path: string): ProblemSpot {
  const m = /^(tables|attributes|measures|hierarchies|row_rules|aggregates)\[(\d+)\]\.?(.*)$/.exec(path)
  if (m) return { kind: m[1] as ProblemSpot['kind'], index: Number(m[2]), field: m[3] }
  const w = /^(facts|materialized)\.?(.*)$/.exec(path)
  if (w) return { kind: w[1] as ProblemSpot['kind'], index: null, field: w[2] }
  return { kind: 'model', index: null, field: path }
}

/** The problems of one element, whole (the field they are on is in `spotOf(p.path).field`). */
export function problemsAt(problems: SemanticProblem[], kind: ProblemSpot['kind'], index: number | null): SemanticProblem[] {
  return problems.filter((p) => {
    const s = spotOf(p.path)
    return s.kind === kind && s.index === index
  })
}

/** The problems of an element's one field (`expression`, `join.from`…), by prefix. */
export function problemOnField(problems: SemanticProblem[], kind: ProblemSpot['kind'], index: number | null, field: string): SemanticProblem | null {
  return problemsAt(problems, kind, index).find((p) => {
    const f = spotOf(p.path).field
    return f === field || f.startsWith(`${field}.`) || f.startsWith(`${field}[`)
  }) ?? null
}

/** What the problems become once the element at `kind`/`index` is edited: its own go, the others
 * stay. A structural edit (an element added or removed) moves every index after it: the caller
 * then drops all of them (`[]`), since they were found on a model that is no more. */
export function withoutProblems(problems: SemanticProblem[], kind: ProblemSpot['kind'], index: number | null): SemanticProblem[] {
  return problems.filter((p) => {
    const s = spotOf(p.path)
    return !(s.kind === kind && s.index === index)
  })
}

/** The number of problems under each element, for the badges of the left band. */
export function problemCounts(problems: SemanticProblem[]): Map<string, number> {
  const out = new Map<string, number>()
  for (const p of problems) {
    const s = spotOf(p.path)
    const k = `${s.kind}:${s.index ?? ''}`
    out.set(k, (out.get(k) ?? 0) + 1)
  }
  return out
}

// ── keys that repeat ─────────────────────────────────────────────────────────

/** The warnings about keys that repeat that hold for what is on screen: the draft's when it is the
 * very draft checked, else the published version's when the draft is that version unedited. */
export function keyWarningsOf(
  last: SemanticLastCheck | null | undefined, draftHash: string, publishedVersion: number | null, state: string, editable = true,
): SemanticWarning[] {
  // who only reads has the published version on screen: the draft's scan is about tables it may not have
  if (editable && last?.draft && last.draft.draft_hash === draftHash) return last.draft.warnings ?? []
  if (last?.published && last.published.version === publishedVersion && (state === 'published' || !editable)) return last.published.warnings ?? []
  return []
}

/** The words of a warning, as the engine says them (English). */
export function warningText(w: SemanticWarning | string): string {
  return typeof w === 'string' ? w : String(w.message ?? w.code ?? '')
}

/** The key warnings by table alias. */
export function keyWarningsByTable(ws: SemanticWarning[]): Map<string, SemanticWarning[]> {
  const out = new Map<string, SemanticWarning[]>()
  for (const w of ws) {
    if (w.code !== 'key_repeats' || !w.table) continue
    out.set(w.table, [...(out.get(w.table) ?? []), w])
  }
  return out
}

/** What a check answers, for the page: its problems and the warnings by table. */
export function readCheck(c: SemanticChecked): { problems: SemanticProblem[], keyWarnings: SemanticWarning[] } {
  return { problems: c.problems ?? [], keyWarnings: c.warnings ?? [] }
}

// ── the failures of a route ──────────────────────────────────────────────────

export type SmFailure =
  | { kind: 'refused', problems: SemanticProblem[], message: string }
  | { kind: 'stale', hash: string, message: string }
  | { kind: 'conflict', message: string }
  | { kind: 'forbidden', message: string }
  | { kind: 'gone', message: string }
  | { kind: 'unavailable', message: string }
  | { kind: 'other', message: string, status: number | null }

export const failureStatus = (e: any): number | null => e?.response?.status ?? e?.statusCode ?? e?.status ?? null

/** Tells a failure of the gateway's routes by what it asks of the page: a 422 with problems shows
 * them on the elements, a 409 with `draft_hash` is a draft saved by someone else, any other 409 is
 * the model that moved (or a newer question: the page reads it again or ignores it), a 403 and a
 * 404 are what they say, and the engine not answering (502, 503, 504) is not the person's fault. */
export function classifyFailure(e: any, said: (e: any) => string): SmFailure {
  const status = failureStatus(e)
  const message = said(e)
  const data = e?.data ?? e?.response?._data
  if (status === 422) {
    const problems = Array.isArray(data?.problems) ? (data.problems as SemanticProblem[]) : []
    return { kind: 'refused', problems, message }
  }
  if (status === 409) {
    return typeof data?.draft_hash === 'string' ? { kind: 'stale', hash: data.draft_hash, message } : { kind: 'conflict', message }
  }
  if (status === 403) return { kind: 'forbidden', message }
  if (status === 404) return { kind: 'gone', message }
  if (status === 502 || status === 503 || status === 504) return { kind: 'unavailable', message }
  return { kind: 'other', message, status }
}

/** What a question that failed asks of the page: nothing (it was aborted, a newer one took its place), to
 * say the words, or to say them and read the model again (it is gone, or its published version moved: a
 * 409 of a question that nobody replaced is the model's, not «a newer question», which was aborted). */
export function askFailureAction(f: SmFailure, aborted: boolean): 'ignore' | 'show' | 'show-and-refresh' {
  if (aborted) return 'ignore'
  return f.kind === 'gone' || f.kind === 'conflict' ? 'show-and-refresh' : 'show'
}

/** A failure that asking again will not mend (the model is gone, or no longer seen): polling stops. */
export function isFinalFailure(e: any): boolean {
  const s = failureStatus(e)
  return s === 403 || s === 404
}

// ── the answer ───────────────────────────────────────────────────────────────

/** An answer with no row because the row rules show the asker nothing, not because the question
 * matched nothing. */
export function noRowsVisible(warnings: SemanticWarning[] | undefined): boolean {
  return !!warnings?.some((w) => w.code === 'no_rows_visible')
}

/** Warnings worth showing above an answer: the keys that repeat are said on the tables already,
 * and «no rows visible» has its own message. */
export function answerWarnings(warnings: SemanticWarning[] | undefined): SemanticWarning[] {
  return (warnings ?? []).filter((w) => w.code !== 'no_rows_visible' && w.code !== 'key_repeats')
}

// ── what the designer shows of the datasources ───────────────────────────────

/** What the designer needs to know of a datasource of the catalog. */
export interface SmDatasource { id: number, name: string, project_id: number, columns: { name: string, dtype: string }[] }

/** What is selected in the left band, for the right one to edit: a table by its alias, an
 * attribute or a measure by its name, a hierarchy or a row rule by its place in the list. */
export type SmSel =
  | { kind: 'table', key: string }
  /** the join of a dimension (an arc of the canvas), by the dimension's alias */
  | { kind: 'join', key: string }
  | { kind: 'attribute', key: string }
  | { kind: 'measure', key: string }
  | { kind: 'hierarchy', key: number }
  | { kind: 'rule', key: number }
  | { kind: 'aggregate', key: number }
  | null

export const sameSel = (a: SmSel, b: SmSel) => !!a && !!b && a.kind === b.kind && a.key === b.key

/** The selection, when what it names is still in the model; null when it is not (a draft read again,
 * a version restored). */
export function selectionIn(m: SmModel, sel: SmSel): SmSel {
  if (!sel) return null
  switch (sel.kind) {
    case 'table': return canvasTables(m).some((t) => t.alias === sel.key) ? sel : null
    case 'join': return tablesOf(m).some((t) => t.alias === sel.key) ? sel : null
    case 'attribute': return attributesOf(m).some((a) => a.name === sel.key) ? sel : null
    case 'measure': return measuresOf(m).some((x) => x.name === sel.key) ? sel : null
    case 'hierarchy': return sel.key >= 0 && sel.key < hierarchiesOf(m).length ? sel : null
    case 'rule': return sel.key >= 0 && sel.key < rowRulesOf(m).length ? sel : null
    case 'aggregate': return sel.key >= 0 && sel.key < aggregatesOf(m).length ? sel : null
  }
  return null
}

/** The rename an edit made, told from the selection before and after it: the same kind of element
 * whose old name is gone from the model and whose new one was not in it. Null for any other edit
 * (a new attribute selected while another one was, say). */
export function renameOf(before: SmModel, after: SmModel, was: SmSel, now: SmSel | undefined):
  { kind: 'table' | 'attribute' | 'measure', from: string, to: string } | null {
  if (!was || !now || was.kind !== now.kind || was.key === now.key) return null
  if (was.kind !== 'table' && was.kind !== 'attribute' && was.kind !== 'measure') return null
  const names = (m: SmModel) => (was.kind === 'table' ? canvasTables(m).map((t) => t.alias)
    : was.kind === 'attribute' ? attributesOf(m).map((a) => a.name) : measuresOf(m).map((x) => x.name))
  const from = String(was.key)
  const to = String(now.key)
  const b = names(before)
  const a = names(after)
  return b.includes(from) && !b.includes(to) && a.includes(to) && !a.includes(from) ? { kind: was.kind, from, to } : null
}

/** The columns of a table of the model, as its datasource has them now (none when the datasource is
 * not in the list: it is gone, or not readable by this person). */
export function columnsOfTable(m: SmModel, datasources: SmDatasource[], alias: string): { name: string, dtype: string }[] {
  const id = tableDatasource(m, alias)
  return datasources.find((d) => d.id === id)?.columns ?? []
}

/** The fields a formula of the model may name: every `[alias.column]` and every measure's name but
 * the one being written (a measure cannot use itself). */
export function formulaFields(m: SmModel, datasources: SmDatasource[], except?: string): { name: string, type: string }[] {
  const cols = allTables(m).flatMap((t) => columnsOfTable(m, datasources, t.alias).map((c) => ({ name: `${t.alias}.${c.name}`, type: c.dtype })))
  const measures = measuresOf(m).filter((x) => x.name !== except).map((x) => ({ name: x.name, type: 'number' }))
  return [...cols, ...measures]
}

/** The type of a column of a table, for `attributeKind`. */
export function columnTypeIn(m: SmModel, datasources: SmDatasource[]) {
  return (alias: string, column: string) => columnsOfTable(m, datasources, alias).find((c) => c.name === column)?.dtype
}

/** What the person sees of a datasource when picking one: its name, and its folder under it. */
export const isDateType = (dtype: string | undefined) => fieldKind(dtype) === 'date'

/** Where the problems of what is selected are listed: the same place `spotOf` reads a path. */
export function spotOfSelection(m: SmModel, sel: SmSel): { kind: ProblemSpot['kind'], index: number } | null {
  if (!sel) return null
  if (sel.kind === 'table' || sel.kind === 'join') {
    const i = tablesOf(m).findIndex((t) => t.alias === sel.key)
    return i < 0 ? null : { kind: 'tables', index: i }
  }
  if (sel.kind === 'attribute') return { kind: 'attributes', index: attributesOf(m).findIndex((a) => a.name === sel.key) }
  if (sel.kind === 'measure') return { kind: 'measures', index: measuresOf(m).findIndex((x) => x.name === sel.key) }
  if (sel.kind === 'hierarchy') return { kind: 'hierarchies', index: sel.key }
  if (sel.kind === 'aggregate') return { kind: 'aggregates', index: sel.key }
  return { kind: 'row_rules', index: sel.key }
}

/** A hierarchy renamed in an edit: the same place, the same levels, another name. */
export function hierarchyRenameOf(was: SmModel, now: SmModel): { from: string, to: string } | null {
  const a = was.hierarchies ?? []
  const b = now.hierarchies ?? []
  if (a.length !== b.length) return null
  for (let i = 0; i < a.length; i++) {
    if (a[i].name !== b[i].name && JSON.stringify(a[i].levels) === JSON.stringify(b[i].levels)) return { from: a[i].name, to: b[i].name }
  }
  return null
}

/** The question after a hierarchy was renamed: the drill down it keeps its path. */
export function renameHierarchyInQuestion(q: PanelQuestion, from: string, to: string): PanelQuestion {
  if (!q.drills.some((d) => d.hierarchy === from)) return q
  return { ...q, drills: q.drills.map((d) => (d.hierarchy === from ? { ...d, hierarchy: to } : d)) }
}

/** The question after an attribute or a measure was renamed: its name (and the levels of a date
 * attribute) are written again where the question had it. */
export function renameInQuestion(q: PanelQuestion, from: string, to: string): PanelQuestion {
  const r = (n: string) => (n === from ? to : n.startsWith(`${from}.`) ? `${to}${n.slice(from.length)}` : n)
  return {
    rows: q.rows.map(r), values: q.values.map(r), columns: q.columns.map(r),
    filters: q.filters.map((f) => ({ ...f, attribute: r(f.attribute) })),
    sort: q.sort ? { ...q.sort, by: r(q.sort.by) } : null,
    drills: q.drills.map((d) => ({ ...d, level: r(d.level), path: d.path.map((s) => ({ ...s, level: r(s.level) })) })),
  }
}
