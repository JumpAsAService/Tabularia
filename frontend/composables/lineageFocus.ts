// What the lineage map brings forward, and what it lets step back: the objects a count is made of,
// the way between two of them, the edges of one kind, and where a stale object's old data begins.
//
// Pure functions: no Vue, no DOM. The state is in lineageEvidence.ts, the drawing in LineageMap.vue.
import type { LineageEdge, LineageGraph, LineageNode } from '~/composables/useApi'
import { lineageEdgeKey } from '~/composables/lineageGraph'
import { runWave } from '~/composables/flowWave'

export type LineageHealthKind = 'failed' | 'stale' | 'neverRun' | 'restricted'
/** Worst first. One object may be in two of them: failed, and with old data. */
export const LINEAGE_HEALTH: Record<LineageHealthKind, (n: LineageNode) => boolean> = {
  failed: (n) => n.meta?.last_run_status === 'FAILURE',
  stale: (n) => !!n.meta?.stale,
  neverRun: (n) => !!n.meta?.never_run,
  restricted: (n) => !!n.restricted,
}
export function lineageHealth(nodes: LineageNode[]): Record<LineageHealthKind, string[]> {
  const ids = (is: (n: LineageNode) => boolean) => nodes.filter(is).map((n) => n.id)
  return {
    failed: ids(LINEAGE_HEALTH.failed), stale: ids(LINEAGE_HEALTH.stale),
    neverRun: ids(LINEAGE_HEALTH.neverRun), restricted: ids(LINEAGE_HEALTH.restricted),
  }
}

/** What one points at, or keeps pressed, beside the map. */
export type LineageItem =
  | { kind: 'health'; of: LineageHealthKind }
  | { kind: 'edges'; of: string }
  | { kind: 'way'; of: string }
  | { kind: 'cause'; of: string }
export const lineageItemKey = (i: LineageItem | null) => (i ? `${i.kind}:${i.of}` : '')

export interface LineageFocus {
  key: string
  /** these stay as they are, the rest steps back */
  nodes: ReadonlySet<string>
  edges: ReadonlySet<string>
  /** these have a ring round them */
  ring: ReadonlySet<string>
  /** the one of them one is at */
  now: string | null
  tone: 'danger' | 'warning' | 'muted' | 'accent'
  /** a light has to reach the rings before they show (LineageMap's `light`) */
  lit: boolean
}
const TONE: Record<LineageHealthKind, LineageFocus['tone']> = { failed: 'danger', stale: 'warning', neverRun: 'muted', restricted: 'danger' }

/** `graph` is what the map draws: what is not drawn is not brought forward. null: nothing to show. */
export function lineageFocusOf(item: LineageItem, graph: LineageGraph, center: string | null, cause: LineageCause | null, now: string | null): LineageFocus | null {
  const make = (nodes: Iterable<string>, edges: Iterable<string>, ring: Iterable<string>, tone: LineageFocus['tone'], lit = false): LineageFocus | null => {
    const kept = new Set(nodes)
    if (!kept.size) return null
    const rings = new Set(ring)
    return { key: lineageItemKey(item), nodes: kept, edges: new Set(edges), ring: rings, now: now && rings.has(now) ? now : null, tone, lit }
  }
  if (item.kind === 'health') {
    const ids = lineageHealth(graph.nodes)[item.of]
    const of = new Set(ids)
    return make(ids, graph.edges.filter((e) => of.has(e.source) && of.has(e.target)).map(lineageEdgeKey), ids, TONE[item.of])
  }
  if (item.kind === 'edges') {
    const edges = graph.edges.filter((e) => e.kind === item.of)
    return make(edges.flatMap((e) => [e.source, e.target]), edges.map(lineageEdgeKey), [], 'accent')
  }
  if (item.kind === 'way') {
    if (!center || !graph.nodes.some((n) => n.id === item.of)) return null
    const edges = graph.edges.filter((e) => (e.source === item.of && e.target === center) || (e.target === item.of && e.source === center))
    return make([item.of, center], edges.map(lineageEdgeKey), [item.of], 'accent')
  }
  if (!cause) return null
  const drawn = new Set(graph.nodes.map((n) => n.id))
  return make(
    [...cause.nodes].filter((id) => drawn.has(id)),
    graph.edges.map(lineageEdgeKey).filter((k) => cause.edges.has(k)),
    cause.runs.map((r) => r.node.id).filter((id) => drawn.has(id)), 'warning', true,
  )
}

// ── where old data begins ──
export interface LineageRerun {
  /** the flow to run again (or the script, the SQL, the model that writes what comes next) */
  node: LineageNode
  /** changed: `sources` were refreshed after its last run, which went well.
   *  failed: that run did not go well, the graph does not say when the last good one was, and
   *  `sources` is everything it reads: one of them at least.
   *  running: it is at work, or in the queue: nothing to say of it until it ends.
   *  after: nothing it reads has changed yet, but it will once those before it have run */
  why: 'changed' | 'failed' | 'running' | 'after'
  /** the newest first */
  sources: LineageNode[]
}
export interface LineageCause {
  /** all that has to run again for the object to be up to date, each after those it waits for */
  runs: LineageRerun[]
  /** from what changed down to the object asked about */
  nodes: Set<string>
  edges: Set<string>
}

/** The edges the gateway passes staleness along (gateway-go/internal/api/lineage_graph.go). */
const DATA = new Set(['read', 'publish', 'write'])
const time = (at: unknown) => (at ? new Date(String(at)).getTime() : 0)

const GOING = new Set(['PENDING', 'STARTED'])

/**
 * Why `id` is stale, and what there is to run again: the flows it began at, and after them every one
 * between them and the object, or it would still be stale. The gateway says «source» of a flow that
 * read something refreshed after its last good run, and «upstream» of all that follows from it: so
 * up through what is stale, to those flows. There may be more than one. In the WHOLE graph, not in
 * what is drawn. null: not stale, or the graph does not say.
 */
export function lineageCause(graph: LineageGraph, id: string): LineageCause | null {
  const byId = new Map(graph.nodes.map((n) => [n.id, n]))
  if (!byId.get(id)?.meta?.stale) return null
  const into = new Map<string, LineageEdge[]>()
  const writes = new Set<string>()
  for (const e of graph.edges) {
    if (!DATA.has(e.kind)) continue
    if (e.kind === 'publish') writes.add(e.source)
    const list = into.get(e.target)
    if (list) list.push(e)
    else into.set(e.target, [e])
  }
  const isItsOwn = (flow: string, read: LineageNode) => !!into.get(read.id)?.some((e) => e.source === flow)
  function origin(n: LineageNode): LineageRerun {
    const status = n.meta?.last_run_status
    if (GOING.has(status)) return { node: n, why: 'running', sources: [] }
    const why = status === 'SUCCESS' ? 'changed' : 'failed'
    const read = (into.get(n.id) ?? []).filter((e) => e.kind === 'read').map((e) => byId.get(e.source))
      .filter((s): s is LineageNode => s?.type === 'datasource' && !!s.meta?.refreshed_at)
      .filter((s) => why === 'failed' || time(s.meta!.refreshed_at) > time(n.meta?.last_run_at))
      .sort((a, b) => time(b.meta!.refreshed_at) - time(a.meta!.refreshed_at))
    // a flow that adds to a table it also reads finds it newer than its own start each time: that is
    // its doing, not the cause, unless there is no other
    const others = read.filter((s) => !isItsOwn(n.id, s))
    return { node: n, why, sources: others.length ? others : read }
  }

  const nodes = new Set([id])
  const edges = new Map<string, LineageEdge>()
  const runs: LineageRerun[] = []
  // up from the object, each once; whether old data comes down from there. An edge that closes a
  // circle is left out: what follows from a flow is not what it waits for
  const from = new Map<string, boolean | 'open'>()
  function climb(at: string): boolean {
    from.set(at, 'open')
    const n = byId.get(at)!
    let old = n.meta?.stale_reason === 'source'
    const run = old ? origin(n) : null
    for (const e of into.get(at) ?? []) {
      const known = from.get(e.source)
      const comes = byId.get(e.source)?.meta?.stale && known !== 'open' && (known ?? climb(e.source))
      if (!comes && (isItsOwn(at, byId.get(e.source)!) || e.kind !== 'read' || !run?.sources.some((s) => s.id === e.source))) continue
      edges.set(lineageEdgeKey(e), e)
      nodes.add(e.source)
      old = true
    }
    if (run) runs.push(run)
    else if (old && (n.type === 'flow' || writes.has(at))) runs.push({ node: n, why: 'after', sources: [] })
    from.set(at, old)
    return old
  }
  if (!climb(id)) return null
  const step = runWave([...edges].map(([key, e]) => ({ id: key, source: e.source, target: e.target }))).nodes
  runs.sort((a, b) => (step.get(a.node.id) ?? 0) - (step.get(b.node.id) ?? 0) || a.node.label.localeCompare(b.node.label))
  return { runs, nodes, edges: new Set(edges.keys()) }
}

/** How many hops from one to the other, whichever way the edges go; null: not joined. */
export function lineageHops(graph: LineageGraph, from: string, to: string): number | null {
  const near = new Map<string, string[]>()
  const join = (a: string, b: string) => { const l = near.get(a); if (l) l.push(b); else near.set(a, [b]) }
  for (const e of graph.edges) { join(e.source, e.target); join(e.target, e.source) }
  const hops = new Map([[from, 0]])
  const queue = [from]
  for (let i = 0; i < queue.length; i++) {
    if (queue[i] === to) return hops.get(to)!
    for (const far of near.get(queue[i]!) ?? []) {
      if (hops.has(far)) continue
      hops.set(far, hops.get(queue[i]!)! + 1)
      queue.push(far)
    }
  }
  return null
}
