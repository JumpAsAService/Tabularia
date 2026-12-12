// The semantic model canvas's own logic, with no screen in it (docs/specs/semantic-models.md,
// «The designer»): what linking two columns does to the model, how a join is turned round, where
// the tables are drawn when nobody put them anywhere, what a datasource dropped on the canvas
// becomes, and the arcs the joins make. Every edit returns a new model, as semanticDesign.ts's do.
import {
  addMeasure, addTable, aliasFor, allTables, branchOf, guessJoin, guessJoinByType, positionsOf, setFacts, setJoin, tablesOf,
  type SmModel, type SmPoint,
} from '~/composables/semanticDesign'

// ── the size of a card ───────────────────────────────────────────────────────

export const NODE_W = 260
const NODE_HEAD_H = 56
export const ROW_H = 28
/** Rows a card shows before its body scrolls. */
export const CARD_MAX_ROWS = 8
const GAP_X = 120
const GAP_Y = 36

/** The height a card has for that many columns (the body scrolls past `CARD_MAX_ROWS`). */
export const nodeHeight = (columns: number) => NODE_HEAD_H + Math.max(1, Math.min(columns, CARD_MAX_ROWS)) * ROW_H + 4

// ── linking two columns ──────────────────────────────────────────────────────

export interface ConnectEnd { table: string, column: string }
export type ConnectRefusal = 'missing' | 'same' | 'facts' | 'cycle' | 'duplicate'

export type ConnectResult =
  | { ok: true, model: SmModel, table: string, did: 'join' | 'pair' | 'replaced' }
  | { ok: false, reason: ConnectRefusal }
  /** the dimension joins from another table already: it is replaced only when the person says so */
  | { ok: false, reason: 'replace', from: string }

/** Why `from` cannot be linked to `to` (a table joins from a table already in the model, and the facts
 * join from nowhere), or null when it can. */
export function connectRefusal(m: SmModel, from: string, to: string): ConnectRefusal | null {
  const have = allTables(m).map((t) => t.alias)
  if (!have.includes(from) || !have.includes(to)) return 'missing'
  if (from === to) return 'same'
  if (m.facts?.alias === to) return 'facts'
  // the dimension's branch hangs from it: joining it from one of its own would close a circle
  if (branchOf(m, to).includes(from)) return 'cycle'
  return null
}

/** Drops a column on another: the first is the key of the table the join starts from (the facts, or a
 * dimension already linked), the second the key of the dimension. The dimension joins from the first
 * table; when it already does, the pair is added to its key; when it joins from another table with
 * keys, nothing changes until `replace` says the old join may go. */
export function connectColumns(
  m: SmModel, from: ConnectEnd, to: ConnectEnd, opts: { replace?: boolean, guessed?: readonly string[] } = {},
): ConnectResult {
  const refusal = connectRefusal(m, from.table, to.table)
  if (refusal) {
    // dragged the other way round (from the dimension's key to the facts): the link is turned
    if ((refusal === 'facts' || refusal === 'cycle') && !connectRefusal(m, to.table, from.table)) return connectColumns(m, to, from, opts)
    return { ok: false, reason: refusal }
  }
  const dim = tablesOf(m).find((t) => t.alias === to.table)
  if (!dim) return { ok: false, reason: 'missing' }
  const pair: [string, string] = [from.column, to.column]
  // a join guessed when the table was dropped is the person's own as soon as they link a column
  if (opts.guessed?.includes(to.table)) {
    return { ok: true, model: setJoin(m, to.table, { from: from.table, on: [pair] }), table: to.table, did: 'replaced' }
  }
  if (dim.join?.from === from.table) {
    if (dim.join.on.some((p) => p[0] === pair[0] && p[1] === pair[1])) return { ok: false, reason: 'duplicate' }
    return { ok: true, model: setJoin(m, to.table, { on: [...dim.join.on, pair] }), table: to.table, did: dim.join.on.length ? 'pair' : 'join' }
  }
  const keys = dim.join?.on.length ?? 0
  if (dim.join?.from && keys > 0 && !opts.replace) return { ok: false, reason: 'replace', from: dim.join.from }
  const replaced = !!dim.join?.from && keys > 0
  return { ok: true, model: setJoin(m, to.table, { from: from.table, on: [pair] }), table: to.table, did: replaced ? 'replaced' : 'join' }
}

/** Where a column of `from` may be linked to: every column of every dimension the link could be made
 * to, those named as the column first. */
export function joinTargets(m: SmModel, from: ConnectEnd, columnsOf: (alias: string) => string[]): (ConnectEnd & { same: boolean })[] {
  const out: (ConnectEnd & { same: boolean })[] = []
  for (const t of tablesOf(m)) {
    if (connectRefusal(m, from.table, t.alias)) continue
    for (const c of columnsOf(t.alias)) out.push({ table: t.alias, column: c, same: c === from.column })
  }
  return out.sort((a, b) => Number(b.same) - Number(a.same))
}

/** The join turned the other way. `dim` joined from `other`; now `other` joins from `dim`, with the
 * pairs swapped, and `dim` takes the place `other` had (joins from the table `other` joined from,
 * on the same pairs, read from the columns of the same name in `dim`). That is only possible when
 * `other` is not the facts and `dim` has those columns: null otherwise. */
export function reverseJoin(m: SmModel, dim: string, columnsOf: (alias: string) => string[]): SmModel | null {
  const t = tablesOf(m).find((x) => x.alias === dim)
  const other = t?.join ? tablesOf(m).find((x) => x.alias === t.join!.from) : undefined
  if (!t?.join || !other?.join || !t.join.on.length || !other.join.on.length) return null
  const mine = new Set(columnsOf(dim))
  if (!other.join.on.every(([, c]) => mine.has(c))) return null
  // `dim` would join from what `other` joined from: that must not be below `dim` (it never is in a tree)
  if (branchOf(m, dim).includes(other.join.from)) return null
  let next = setJoin(m, dim, { from: other.join.from, on: other.join.on.map(([a, b]) => [a, b] as [string, string]) })
  next = setJoin(next, other.alias, { from: dim, on: t.join.on.map(([a, b]) => [b, a] as [string, string]) })
  return next
}

// ── a datasource dropped on the canvas ───────────────────────────────────────

export interface DroppedDatasource { id: number, name: string, columns: { name: string, dtype?: string }[] }
export interface DropResult { model: SmModel, alias: string, as: 'facts' | 'dimension', guessed: boolean }

/** What a datasource dropped on the canvas becomes: the facts when the model has none, else a
 * dimension that joins from the table it was dropped on (the facts when dropped on the empty
 * canvas), on the pair of columns `guessJoin` finds, or the first of each when none fits: the model
 * stays whole enough to save, and the person is told to look at the pair. */
export function dropDatasource(
  m: SmModel, ds: DroppedDatasource,
  opts: { onto?: string | null, columnsOf: (alias: string) => string[], typedColumnsOf?: (alias: string) => { name: string, dtype?: string }[] },
): DropResult {
  const aliases = allTables(m).map((t) => t.alias)
  if (!m.facts) {
    const alias = aliasFor(ds.name, aliases)
    return { model: setFacts(m, ds.id, alias), alias, as: 'facts', guessed: false }
  }
  const from = opts.onto && aliases.includes(opts.onto) ? opts.onto : String(m.facts.alias)
  const alias = aliasFor(ds.name, aliases)
  const mine = ds.columns.map((c) => c.name)
  const theirs = opts.columnsOf(from)
  let on = guessJoin(theirs, mine, alias)
  if (!on.length && opts.typedColumnsOf) on = guessJoinByType(opts.typedColumnsOf(from), ds.columns)
  if (!on.length && theirs.length && mine.length) on = [[theirs[0], mine[0]]]
  return { model: addTable(m, { alias, datasource_id: ds.id, from, on }), alias, as: 'dimension', guessed: true }
}

// ── a column becomes a measure ───────────────────────────────────────────────

export const QUICK_AGGREGATES = ['SUM', 'AVG', 'MIN', 'MAX', 'COUNTDISTINCT'] as const
export type QuickAggregate = typeof QUICK_AGGREGATES[number]

/** The formula of a quick measure: `SUM([sales.amount])`. */
export const quickFormula = (agg: QuickAggregate, table: string, column: string) => `${agg}([${table}.${column}])`

export function addColumnMeasure(m: SmModel, agg: QuickAggregate, table: string, column: string, name: string): SmModel {
  return addMeasure(m, name, quickFormula(agg, table, column))
}

/** The attributes made of a column. */
export function attributesOfColumn(m: SmModel, table: string, column: string): string[] {
  return ((m.attributes ?? []) as { name: string, table: string, column?: string }[])
    .filter((a) => a.table === table && a.column === column).map((a) => a.name)
}

// ── where the cards are ──────────────────────────────────────────────────────

export interface Rect { x: number, y: number, w: number, h: number }
export const overlaps = (a: Rect, b: Rect, pad = 0) => a.x < b.x + b.w + pad && b.x < a.x + a.w + pad && a.y < b.y + b.h + pad && b.y < a.y + a.h + pad

/** Every table in a place: the facts in the middle, each branch of the facts a column further out, the
 * branches taking turns on the right and on the left, the tables of a column one under the other.
 * Nothing overlaps. `heights` says how tall each card is. */
export function autoLayout(m: SmModel, heights: (alias: string) => number): Record<string, SmPoint> {
  const out: Record<string, SmPoint> = {}
  const dims = tablesOf(m)
  const kids = (alias: string) => dims.filter((t) => t.join?.from === alias).map((t) => t.alias)
  // [side, depth] → the aliases of that column, in the order of a walk from the facts
  const columns = new Map<string, string[]>()
  const seen = new Set<string>()
  const put = (alias: string, side: 1 | -1, depth: number) => {
    seen.add(alias)
    const k = `${side}:${depth}`
    columns.set(k, [...(columns.get(k) ?? []), alias])
    for (const c of kids(alias)) if (!seen.has(c)) put(c, side, depth + 1)
  }
  const root = m.facts?.alias as string | undefined
  if (root) {
    seen.add(root)
    kids(root).forEach((c, i) => { if (!seen.has(c)) put(c, i % 2 === 0 ? 1 : -1, 1) })
  }
  // what the walk did not reach (a join from a table that is not there) goes in the first column
  for (const t of dims) if (!seen.has(t.alias)) put(t.alias, 1, 1)

  const step = NODE_W + GAP_X
  if (root) out[root] = { x: 0, y: -Math.round(heights(root) / 2) }
  for (const [k, list] of columns) {
    const [side, depth] = k.split(':').map(Number)
    const total = list.reduce((n, a) => n + heights(a), 0) + GAP_Y * (list.length - 1)
    let y = -Math.round(total / 2)
    for (const a of list) {
      out[a] = { x: side * depth * step, y }
      y += heights(a) + GAP_Y
    }
  }
  return out
}

/** Where every table is drawn: where the person put it, and the other tables in a place near the table
 * they join from that no card covers (all of them in `autoLayout`'s places when the person has put
 * none anywhere). */
export function positionsFor(m: SmModel, heights: (alias: string) => number): Record<string, SmPoint> {
  const mine = positionsOf(m)
  const tables = allTables(m)
  const auto = autoLayout(m, heights)
  const placed = tables.filter((t) => mine[t.alias])
  if (!placed.length) return auto
  const out: Record<string, SmPoint> = {}
  const taken: Rect[] = []
  for (const t of placed) {
    out[t.alias] = { x: mine[t.alias].x, y: mine[t.alias].y }
    taken.push({ x: mine[t.alias].x, y: mine[t.alias].y, w: NODE_W, h: heights(t.alias) })
  }
  for (const t of tables) {
    if (out[t.alias]) continue
    const parent = t.join?.from
    const near = parent ? out[parent] : undefined
    const wanted = near ? { x: near.x + NODE_W + GAP_X, y: near.y } : auto[t.alias] ?? { x: 0, y: 0 }
    const at = freeSpot(taken, wanted, NODE_W, heights(t.alias))
    out[t.alias] = at
    taken.push({ ...at, w: NODE_W, h: heights(t.alias) })
  }
  return out
}

/** The nearest place under `wanted` where a card of that size touches none of `taken`. */
export function freeSpot(taken: Rect[], wanted: SmPoint, w: number, h: number): SmPoint {
  let y = wanted.y
  for (let guard = 0; guard < 500; guard++) {
    const hit = taken.find((r) => overlaps({ x: wanted.x, y, w, h }, r, GAP_Y / 2))
    if (!hit) break
    y = hit.y + hit.h + GAP_Y
  }
  return { x: wanted.x, y }
}

// ── the arcs ─────────────────────────────────────────────────────────────────

// Vue Flow finds a handle under the pointer with a CSS selector that holds its id between double
// quotes: a `"`, a backslash or a control character of a column's name would break it (the drag then
// throws). Those, and `%` itself, are written as `%XX`; every other character stays as it is.
const HANDLE_UNSAFE = /[%"\\\u0000-\u001f\u007f]/g
const encodeColumn = (c: string) => c.replace(HANDLE_UNSAFE, (ch) => `%${ch.charCodeAt(0).toString(16).toUpperCase().padStart(2, '0')}`)
const decodeColumn = (c: string) => c.replace(/%([0-9A-Fa-f]{2})/g, (_, h: string) => String.fromCharCode(parseInt(h, 16)))

/** A handle's id: the side of the card and the column (`r:customer_id`); the card's own, with no
 * column, is the side alone (`r`), where an arc ends when its column is not there. */
export const handleId = (side: 'l' | 'r', column?: string | null) => (column == null ? side : `${side}:${encodeColumn(column)}`)

export function parseHandle(id: string | null | undefined): { side: 'l' | 'r', column: string | null } | null {
  if (!id) return null
  if (id === 'l' || id === 'r') return { side: id, column: null }
  const m = /^([lr]):(.*)$/s.exec(id)
  return m ? { side: m[1] as 'l' | 'r', column: decodeColumn(m[2]) } : null
}

export interface CanvasEdge {
  /** `<dimension alias>:<position of the pair>` */
  id: string
  /** the dimension the join belongs to */
  table: string
  source: string
  sourceHandle: string
  target: string
  targetHandle: string
  label: string
}

/** The alias a join's arc belongs to. */
export const edgeTable = (id: string) => id.slice(0, Math.max(0, id.lastIndexOf(':')))

/** One arc for each pair of keys of each join, from the table it joins from to the dimension (a join
 * with no pair yet is one arc between the cards), on the side of the cards that face each other. */
export function joinEdges(
  m: SmModel, at: Record<string, SmPoint>, columnsOf: (alias: string) => string[],
): CanvasEdge[] {
  const centre = (alias: string) => (at[alias]?.x ?? 0) + NODE_W / 2
  const out: CanvasEdge[] = []
  for (const t of tablesOf(m)) {
    const j = t.join
    if (!j?.from || !allTables(m).some((x) => x.alias === j.from)) continue
    const right = centre(t.alias) >= centre(j.from)
    const sideFrom = right ? 'r' : 'l'
    const sideTo = right ? 'l' : 'r'
    const fromCols = new Set(columnsOf(j.from))
    const toCols = new Set(columnsOf(t.alias))
    const pairs = j.on.length ? j.on : [null]
    pairs.forEach((p, i) => {
      out.push({
        id: `${t.alias}:${i}`,
        table: t.alias,
        source: j.from,
        sourceHandle: handleId(sideFrom, p && fromCols.has(p[0]) ? p[0] : null),
        target: t.alias,
        targetHandle: handleId(sideTo, p && toCols.has(p[1]) ? p[1] : null),
        label: p ? `${j.from}.${p[0]} = ${t.alias}.${p[1]}` : `${j.from} → ${t.alias}`,
      })
    })
  }
  return out
}
