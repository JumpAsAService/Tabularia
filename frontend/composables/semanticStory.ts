// What a check, a publication and a write of a semantic model have to say on its diagram, worked out on
// the model alone: the order in which the light goes along the joins, which tables the check found in
// order, where the first problem is. It is played by composables/useSemanticStory.ts.
import { runWave, type Wave, type WaveEdge } from '~/composables/flowWave'
import { allTables, attributesOf, canonical, measuresOf, spotOf, tablesOf, type SmModel, type SmSel } from '~/composables/semanticDesign'
import type { SemanticProblem } from '~/composables/useSemanticModels'

/** The joins as they are drawn (the ids of `joinEdges`): one line per pair of columns, from the table a join starts at. */
export function joinLines(m: SmModel): WaveEdge[] {
  const known = new Set(allTables(m).map((t) => t.alias))
  return tablesOf(m).flatMap((t) => (t.join?.from && known.has(t.join.from)
    ? Array.from({ length: Math.max(1, t.join.on?.length ?? 0) }, (_, i) => ({ id: `${t.alias}:${i}`, source: t.join!.from, target: t.alias })) : []))
}

/** From the facts out to the dimensions; `back`, from the dimensions to the facts, the way the tables are put together. */
export function storyWave(m: SmModel, back = false): Wave {
  const way = runWave(joinLines(m))
  if (!way.nodes.size && m.facts?.alias) way.nodes.set(m.facts.alias, 0) // a table alone
  if (!back) return way
  return {
    last: way.last,
    nodes: new Map([...way.nodes].map(([id, at]) => [id, way.last - at])),
    edges: new Map([...way.edges].map(([id, { at }]) => [id, { at: way.last - 1 - at, back: true }])),
  }
}

/** The tables whose key was counted, and what came out. One that is not here was not checked (a many-to-many
 * join, or a model with a problem) and nothing is to be said of it. Read with care: the answer has no type. */
export function checkedOf(keys: unknown): Map<string, 'ok' | 'repeats'> {
  const out = new Map<string, 'ok' | 'repeats'>()
  for (const k of Array.isArray(keys) ? keys : []) {
    const { table, repeated_keys: n } = (k ?? {}) as { table?: unknown, repeated_keys?: unknown }
    if (typeof table === 'string' && typeof n === 'number' && n >= 0) out.set(table, n > 0 || out.get(table) === 'repeats' ? 'repeats' : 'ok')
  }
  return out
}

/** The first problem that is about an element, as what is to be opened; null when they are all about the model as a whole. */
export function firstProblem(m: SmModel, problems: SemanticProblem[]): SmSel {
  for (const p of problems) {
    const { kind, index, field } = spotOf(p.path ?? '')
    if (kind === 'facts' && m.facts?.alias) return { kind: 'table', key: m.facts.alias }
    if (index === null) continue
    const table = kind === 'tables' ? tablesOf(m)[index] : undefined
    if (table) return { kind: field.startsWith('join') ? 'join' : 'table', key: table.alias }
    const named = kind === 'attributes' ? attributesOf(m)[index] : kind === 'measures' ? measuresOf(m)[index] : undefined
    if (named) return { kind: kind === 'attributes' ? 'attribute' : 'measure', key: named.name }
    const listed = kind === 'hierarchies' ? 'hierarchy' : kind === 'aggregates' ? 'aggregate' : kind === 'row_rules' ? 'rule' : null
    if (listed && Array.isArray(m[kind]) && index < m[kind].length) return { kind: listed, key: index }
  }
  return null
}

/** The same facts, tables and joins: what one of them does can be shown on the drawing of the other. */
export function sameTables(a: SmModel | null, b: SmModel | null): boolean {
  if (!a || !b) return false
  const drawn = (m: SmModel) => canonical([m.facts?.alias, m.facts?.datasource_id, tablesOf(m).map((t) => [t.alias, t.datasource_id, t.join?.from, t.join?.on, !!t.join?.many])])
  return drawn(a) === drawn(b)
}

/** When a run began, on the page's clock: the seconds told of one found already going are its own. */
export function runSince(startedAt: string | null | undefined, now: number, today: number): number {
  const at = startedAt ? Date.parse(startedAt) : NaN
  return Number.isFinite(at) ? now - Math.max(0, today - at) : now
}
