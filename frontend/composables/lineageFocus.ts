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
    cause.flows.map((f) => f.flow.id).filter((id) => drawn.has(id)), 'warning', true,
  )
}

// ── where old data begins ──
export interface LineageCulprit {
  /** the flow to run again */
  flow: LineageNode
  /** what it reads that changed since, the newest first */
  sources: LineageNode[]
  /** they all changed after its last run. false: that run did not go well, the graph does not say
   *  when the last good one was, and `sources` is everything it reads: one of them at least */
  sure: boolean
}
export interface LineageCause {
  /** each before those that come after it along the data */
  flows: LineageCulprit[]
  /** from what changed down to the object asked about */
  nodes: Set<string>
  edges: Set<string>
}

/** The edges the gateway passes staleness along (gateway-go/internal/api/lineage_graph.go). */
const DATA = new Set(['read', 'publish', 'write'])
const time = (at: unknown) => (at ? new Date(String(at)).getTime() : 0)

/**
 * Why `id` is stale. The gateway says «source» of a flow that read something refreshed after its
 * last good run, and «upstream» of all that follows from it: so up through what is stale, to those
 * flows. There may be more than one. In the WHOLE graph, not in what is drawn. null: not stale, or
 * the graph does not say.
 */
export function lineageCause(graph: LineageGraph, id: string): LineageCause | null {
  const byId = new Map(graph.nodes.map((n) => [n.id, n]))
  if (!byId.get(id)?.meta?.stale) return null
  const into = new Map<string, LineageEdge[]>()
  for (const e of graph.edges) {
    if (!DATA.has(e.kind)) continue
    const list = into.get(e.target)
    if (list) list.push(e)
    else into.set(e.target, [e])
  }
  const nodes = new Set([id])
  const edges = new Map<string, LineageEdge>()
  const found: LineageCulprit[] = []
  const queue = [id]
  const visited = new Set(queue)
  for (let i = 0; i < queue.length; i++) {
    const at = queue[i]!
    const n = byId.get(at)!
    if (n.meta?.stale_reason === 'source') {
      const read = (into.get(at) ?? []).filter((e) => e.kind === 'read').map((e) => byId.get(e.source))
        .filter((s): s is LineageNode => s?.type === 'datasource' && !!s.meta?.refreshed_at)
        .sort((a, b) => time(b.meta!.refreshed_at) - time(a.meta!.refreshed_at))
      const since = read.filter((s) => time(s.meta!.refreshed_at) > time(n.meta?.last_run_at))
      const sure = n.meta?.last_run_status === 'SUCCESS' && since.length > 0
      const sources = sure ? since : read
      found.push({ flow: n, sources, sure })
      for (const s of sources) nodes.add(s.id)
      for (const e of into.get(at) ?? []) if (e.kind === 'read' && sources.some((s) => s.id === e.source)) edges.set(lineageEdgeKey(e), e)
    }
    for (const e of into.get(at) ?? []) {
      if (!byId.get(e.source)?.meta?.stale) continue
      edges.set(lineageEdgeKey(e), e)
      nodes.add(e.source)
      if (visited.has(e.source)) continue
      visited.add(e.source)
      queue.push(e.source)
    }
  }
  if (!found.length) return null
  const step = runWave([...edges].map(([key, e]) => ({ id: key, source: e.source, target: e.target }))).nodes
  found.sort((a, b) => (step.get(a.flow.id) ?? 0) - (step.get(b.flow.id) ?? 0) || a.flow.label.localeCompare(b.flow.label))
  return { flows: found, nodes, edges: new Set(edges.keys()) }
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
