// The answer of a semantic model as a tree: a value of a hierarchy opens, and the rows of its next level come under it, while
// the row itself stays where it is with its own numbers. The rows of an opened value are an answer of their own, asked of the
// engine as any question is (`openAsk`): an average, a ratio, a distinct count do not add up, so nothing is ever worked out here
// from the rows on screen. Pure: composables/useAnswerTree.ts asks, components/semantic/SmAnswerTable.vue draws.
import {
  answerWarnings, buildAsk, drillAt, hierarchyLevels, totalsBeyond, valueFilter, type DrillValue, type PanelQuestion, type SmAskAs, type SmModel,
} from '~/composables/semanticDesign'
import type { SemanticAnswer, SemanticAnswerColumn, SemanticAsk } from '~/composables/useSemanticModels'

/** What the answer on screen was asked with: whatever is opened under it is asked with the same. */
export interface TreeAsked {
  q: PanelQuestion
  model: SmModel
  columnType: (alias: string, column: string) => string | undefined
  version: 'draft' | 'published'
  as: SmAskAs | null
}

/** One value on the way down: the level, and the value of it as the answer gave it. */
export interface TreeStep { level: string, value: DrillValue, kind: string }

/** A row. For each attribute of «Rows» it has the values from the first level to the one it shows: one for a plain attribute. */
export interface AnswerNode {
  key: string
  /** the attributes gone down on the way here, one after the other: with two hierarchies one group can be reached by two ways */
  way: string
  at: Record<string, TreeStep[]>
  /** the attribute of «Rows» it was opened along, and the opening it is of; null for a row of the answer itself */
  via: string | null
  from: string | null
  row: Record<string, unknown>
  /** the name in `row` of each column (see `columnId`) */
  names: Map<string, string>
}

/** A value opened. `old`: its rows are of the question before, until the new ones are here. */
export interface Opening {
  key: string
  node: AnswerNode
  /** the attribute of «Rows», and the level that comes under it */
  row: string
  level: string
  state: 'waiting' | 'asking' | 'here' | 'failed' | 'stopped'
  answer: SemanticAnswer | null
  nodes: AnswerNode[]
  old: boolean
  error: string
  /** opened by the person, and not only asked again with a question that changed */
  mine: boolean
}
export type Openings = Map<string, Opening>

export interface TreeShape {
  /** the attributes of «Rows», in order */
  rows: string[]
  /** for each, the levels of its hierarchy one can go down (none for a plain attribute) */
  levels: Record<string, string[]>
}

/** A level that is spread in the columns already cannot be in the rows too: a hierarchy ends above it. */
export function treeShape({ q, model }: Pick<TreeAsked, 'q' | 'model'>): TreeShape {
  const levels: TreeShape['levels'] = {}
  for (const row of q.rows) {
    const all = hierarchyLevels(model, drillAt(q, row)?.hierarchy ?? '')
    const cut = all.findIndex((l) => q.columns.includes(l))
    levels[row] = cut < 0 ? all : all.slice(0, cut)
  }
  return { rows: q.rows, levels }
}

/** The level that opens under the value a row has for `row`, or null when there is none below. */
export const levelUnder = (shape: TreeShape, node: AnswerNode, row: string): string | null =>
  (node.at[row] && shape.levels[row]?.[node.at[row].length]) || null

export const openingKey = (node: AnswerNode, row: string): string => JSON.stringify([row, node.key])

// ── the rows ──

/** What tells a column of measures in the answer of a value and in the one above it. */
export const columnId = (c: Pick<SemanticAnswerColumn, 'name' | 'pivot'>): string => (c.pivot ? JSON.stringify([c.pivot.values, c.pivot.measure]) : c.name)

const namesOf = (columns: SemanticAnswerColumn[]) => new Map(columns.map((c) => [columnId(c), c.name]))
const valueOf = (r: Record<string, unknown>, name: string) => (r[name] ?? null) as DrillValue

function nodesOf(shape: TreeShape, rows: Record<string, unknown>[], columns: SemanticAnswerColumn[], from: Pick<AnswerNode, 'via' | 'from' | 'way'>, at: (r: Record<string, unknown>) => AnswerNode['at']): AnswerNode[] {
  const names = namesOf(columns)
  const seen = new Map<string, number>()
  return rows.map((row) => {
    const path = at(row)
    const said = JSON.stringify(shape.rows.map((a) => path[a]!.map((s) => s.value)))
    // two groups a text cannot tell apart (a NaN is written as a NULL) are still two rows
    const n = seen.get(said) ?? 0
    seen.set(said, n + 1)
    const way = n ? `${from.way}~${n}` : from.way
    return { ...from, key: said + way, way, at: path, row, names }
  })
}

const kindIn = (columns: SemanticAnswerColumn[], name: string) => columns.find((c) => c.name === name)?.kind ?? ''

/** The rows of the answer itself. */
export function rootNodes(shape: TreeShape, a: SemanticAnswer): AnswerNode[] {
  const kinds = Object.fromEntries(shape.rows.map((r) => [r, kindIn(a.columns, r)]))
  return nodesOf(shape, a.rows, a.columns, { via: null, from: null, way: '' }, (r) => Object.fromEntries(shape.rows.map((x) => [x, [{ level: x, value: valueOf(r, x), kind: kinds[x]! }]])))
}

/** The rows under an opened value: the value one level down, everything else as in the row above. */
export function nodesUnder(shape: TreeShape, o: Pick<Opening, 'key' | 'node' | 'row' | 'level'>, a: SemanticAnswer): AnswerNode[] {
  const kind = kindIn(a.columns, o.level)
  return nodesOf(shape, a.rows, a.columns, { via: o.row, from: o.key, way: `${o.node.way}/${shape.rows.indexOf(o.row)}` }, (r) => ({ ...o.node.at, [o.row]: [...o.node.at[o.row]!, { level: o.level, value: valueOf(r, o.level), kind }] }))
}

/** What a row has in a column of measures: nothing for a combination its answer does not have. */
export function measureCellAt(node: AnswerNode, id: string): unknown {
  const name = node.names.get(id)
  return name === undefined ? null : node.row[name] ?? null
}

// ── the question ──

/** The levels a row has a value of, each once: what tells its group from the others. */
const levelsOf = (shape: Pick<TreeShape, 'rows'>, node: AnswerNode) => [...new Set(shape.rows.flatMap((r) => node.at[r] ?? []).map((s) => s.level))]

/** The question that opens a value: the level under it, with the person's filters and every value the row has. Those values are
 *  asked for too, not only filtered by: a measure that takes the filters off (`UNFILTERED`) or names a group (`TOTAL(m, "Region")`)
 *  must still know which group it is in. The level opened is the last, so «the group above» of a share or of a running total is
 *  the row opened. The order goes down with it: by the level where the rows are ordered by that hierarchy, by the measure where
 *  they are by a measure. */
export function openAsk(asked: TreeAsked, o: Pick<Opening, 'node' | 'row' | 'level'>, explain = false): SemanticAsk {
  const { q, model, columnType, version, as } = asked
  const sort = !q.sort ? null
    : q.sort.by === o.row ? { ...q.sort, by: o.level }
      : q.values.includes(q.sort.by) && !q.columns.length ? q.sort : null
  const rows = [...levelsOf(q, o.node).filter((l) => l !== o.level), o.level]
  const ask = buildAsk({ ...q, rows, drills: [], sort }, model, columnType, { version, explain, as })
  const values = q.rows.flatMap((r) => o.node.at[r] ?? []).map((s) => valueFilter(model, s.level, s.value, columnType))
  return { ...ask, filters: [...(ask.filters ?? []), ...values] }
}

/** The measures whose total, in the rows under a value, is not the one of the question: it is said under them. */
export const totalsUnder = ({ q, model }: Pick<TreeAsked, 'q' | 'model'>, node: AnswerNode): string[] =>
  q.values.filter((m) => totalsBeyond(model, m, levelsOf(q, node)))

// ── the columns ──

export interface TreeColumn extends SemanticAnswerColumn { id: string }

/** The columns of the table: the answer's own, and after them any combination only an opened value has (its answer may be of a
 *  moment later), which would otherwise be lost without a word. */
export function treeColumns(shape: TreeShape, columns: SemanticAnswerColumn[], openings: Iterable<Opening>): TreeColumn[] {
  const out = columns.map((c) => ({ ...c, id: columnId(c) }))
  const have = new Set(out.map((c) => c.id))
  for (const o of openings) {
    // the rows of a question before are on their way out: no column is made for them
    if (o.old) continue
    // its attributes are in the columns of the hierarchies
    const levels = new Set([...levelsOf(shape, o.node), o.level])
    for (const c of o.answer?.columns ?? []) {
      const id = columnId(c)
      if (levels.has(id) || have.has(id)) continue
      have.add(id)
      out.push({ ...c, id })
    }
  }
  return out
}

/** How many levels of each attribute's hierarchy are on screen: the first, and one more for each opened below another. */
export function levelsOpen(shape: TreeShape, openings: Iterable<Opening>): Record<string, number> {
  const out = Object.fromEntries(shape.rows.map((r) => [r, 1]))
  for (const o of openings) out[o.row] = Math.max(out[o.row] ?? 1, o.node.at[o.row]!.length + 1)
  return out
}

// ── the lines, one under the other ──

export type NoteKind = 'refused' | 'failed' | 'stopped' | 'empty' | 'more' | 'cut' | 'warning'
export type AnswerLine = {
  key: string
  /** the row this one is under */
  under: string | null
  /** all that changes in a line that stays the same one: it is drawn again only for this */
  sig: string
} & (
  | { what: 'row', node: AnswerNode, old: boolean, open: Record<string, Opening['state'] | undefined> }
  | { what: 'note', note: NoteKind, opening: string, node: AnswerNode, row: string, text: string, shown: number, total: number }
)

/** The lines of the table: each row, and under it what was opened of it. A group is shown up to `limit` rows, and says how many it
 *  has: the rows of the answer and those of every value are counted apart, so opening one never pushes a row out of the table.
 *  `refused` is an opening that cannot be asked now, which is said under its row; `told` are the warnings of the answer itself,
 *  not said again; `beyond` is what the rows of an opening do not say of themselves. */
export function answerLines(shape: TreeShape, roots: AnswerNode[], openings: Openings, limit: (group: string) => number, { refused = '', told = [] as string[], beyond = (_: Opening): string => '' } = {}): AnswerLine[] {
  const known = new Set(told)
  const out: AnswerLine[] = []
  const nested = shape.rows.filter((r) => (shape.levels[r]?.length ?? 0) > 1)
  const note = (node: AnswerNode, row: string, note: NoteKind, text = '', shown = 0, total = 0) => {
    const opening = openingKey(node, row)
    out.push({ what: 'note', key: `${note} ${opening}${note === 'warning' ? text : ''}`, under: node.key, sig: `${text}|${shown}|${total}`, note, opening, node, row, text, shown, total })
  }
  const add = (nodes: AnswerNode[], under: string | null, old: boolean) => {
    for (const node of nodes) {
      const open: Record<string, Opening['state'] | undefined> = {}
      const mine = !openings.size ? [] : nested.flatMap((r) => openings.get(openingKey(node, r)) ?? [])
      for (const o of mine) open[o.row] = o.state
      out.push({ what: 'row', key: node.key, under, sig: `${old}|${nested.map((r) => open[r] ?? '').join()}`, node, old, open })
      if (refused) for (const r of nested) if (openingKey(node, r) === refused) note(node, r, 'refused')
      for (const o of mine) {
        const shown = Math.min(limit(o.key), o.nodes.length)
        add(o.nodes.slice(0, shown), node.key, old || o.old)
        // `shown`: it failed for its chain alone, the rows are there
        if (o.state === 'failed' || o.state === 'stopped') note(node, o.row, o.state, o.error, shown, shown)
        if (o.nodes.length > shown) note(node, o.row, 'more', o.answer?.truncated ? '+' : '', shown, o.nodes.length)
        else if (o.answer?.truncated) note(node, o.row, 'cut', '', shown, shown)
        if (o.state === 'here' && !o.nodes.length) note(node, o.row, 'empty')
        if (o.old) continue
        for (const text of [...answerWarnings(o.answer?.warnings).map((w) => w.message ?? w.code), o.nodes.length ? beyond(o) : '']) {
          if (!text || known.has(text)) continue
          known.add(text)
          note(node, o.row, 'warning', text)
        }
      }
    }
  }
  add(roots.slice(0, limit('')), null, false)
  return out
}

/** A row in words: its values from the top, the attributes one after the other. */
export const rowSaid = (shape: TreeShape, node: AnswerNode, text: (s: TreeStep) => string): string =>
  shape.rows.map((r) => (node.at[r] ?? []).map(text).join(' › ')).join(' · ')

// ── what is open ──

/** The openings without `key` and all that was opened under it. */
export function withoutOpening(openings: Openings, key: string): Openings {
  const gone = new Set([key])
  // what is under another one was opened after it
  return new Map([...openings].filter(([k, o]) => {
    if (k !== key && !(o.node.from && gone.has(o.node.from))) return true
    gone.add(k)
    return false
  }))
}

/** What stays open under the rows of a new answer: the values it still has, in the order they are seen, each to be asked again.
 *  Until then the rows they had are `old` (none of them when they are of another version, or another person's). */
export function carriedOver(was: TreeShape, now: TreeShape, roots: AnswerNode[], openings: Openings, keepRows: boolean): Openings {
  const out: Openings = new Map()
  if (JSON.stringify(was.rows) !== JSON.stringify(now.rows)) return out
  const still = (o: Opening) => {
    const path = o.node.at[o.row]!
    const levels = now.levels[o.row] ?? []
    return levels[path.length] === o.level && path.every((s, i) => s.level === levels[i])
  }
  const keep = (o: Opening) => {
    if (!still(o)) return
    const answer = keepRows ? o.answer : null
    const nodes = answer ? o.nodes : []
    out.set(o.key, { ...o, state: 'waiting', answer, nodes, old: !!answer, error: '', mine: o.mine && o.state === 'waiting' && !o.answer })
    walk(nodes)
  }
  const walk = (nodes: AnswerNode[]) => {
    for (const node of nodes) for (const r of now.rows) { const o = openings.get(openingKey(node, r)); if (o) keep(o) }
  }
  if (openings.size) walk(roots)
  // under rows that are not kept, or were never here
  for (const o of openings.values()) if (!out.has(o.key) && o.node.from && out.has(o.node.from)) keep(o)
  return out
}

/** The openings once the rows of one are here. What was open under a row it no longer has is open no more. */
export function withRows(shape: TreeShape, openings: Openings, key: string, answer: SemanticAnswer): Openings {
  const o = openings.get(key)
  if (!o) return openings
  const nodes = nodesUnder(shape, o, answer)
  const have = new Set(nodes.map((n) => n.key))
  let out: Openings = new Map(openings).set(key, { ...o, state: 'here', answer, nodes, old: false, error: '' })
  for (const x of openings.values()) if (x.node.from === key && !have.has(x.node.key)) out = withoutOpening(out, x.key)
  return out
}

/** The next one to ask: the first in line whose own row is certain (it is not of the question before). */
export function nextOpening(openings: Openings): Opening | undefined {
  for (const o of openings.values()) {
    if (o.state !== 'waiting') continue
    const above = o.node.from ? openings.get(o.node.from) : null
    if (above === null || (above?.answer && !above.old)) return o
  }
}

/** «Stop»: what was on its way says so, with nothing of the question before under it. Rows that are right stay. */
export function stoppedOpenings(openings: Openings): Openings {
  return new Map([...openings].map(([k, o]) => [k, o.state !== 'waiting' && o.state !== 'asking' ? o
    : o.answer && !o.old ? { ...o, state: 'here' as const } : { ...o, state: 'stopped' as const, answer: null, nodes: [], old: false }]))
}
