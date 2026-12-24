// The lineage graph in the browser: the gateway builds the whole of it for every request anyway, so
// the page reads it once and cuts it here. A change of centre, direction or depth is then there at
// once, and the nodes that stay can travel to their new place instead of jumping.
//
// Pure functions: no Vue, no DOM.
import type { LineageEdge, LineageGraph, LineageNode } from '~/composables/useApi'

export type LineageDirection = 'both' | 'upstream' | 'downstream'
export interface LineagePoint { x: number; y: number }
export interface LineageView { x: number; y: number; zoom: number }
export interface LineageBox { x: number; y: number; w: number; h: number }

/** Past this many objects a centred view is asked to the gateway, as before. */
export const LINEAGE_LOCAL_MAX = 1500
/** A node's card, as drawn (components/LineageMap.vue). */
export const LINEAGE_NODE_W = 180
export const LINEAGE_NODE_H = 54
/** Distance between the levels and between the nodes of one level. */
export const LINEAGE_COL_W = 224
export const LINEAGE_ROW_H = 80
export const LINEAGE_GAP = 30
/** A tall graph (the whole of it) is drawn with its columns further apart, to use the width of the
 *  canvas and to let the edges and the folders' names breathe; never further than this. */
export const LINEAGE_COL_MAX = 460

export const lineageEdgeKey = (e: LineageEdge) => `${e.source}>${e.target}:${e.kind}`

/** The gateway's `subgraph` (gateway-go/internal/api/lineage.go): what is reachable from `center`
 *  within `depth` hops, following the edges upstream, downstream or both. null: no such object. */
export function lineageSubgraph(full: LineageGraph, center: string, direction: LineageDirection, depth: number): LineageGraph | null {
  if (!full.nodes.some((n) => n.id === center)) return null
  const down = new Map<string, LineageEdge[]>()
  const up = new Map<string, LineageEdge[]>()
  const add = (map: Map<string, LineageEdge[]>, key: string, e: LineageEdge) => {
    const list = map.get(key)
    if (list) list.push(e)
    else map.set(key, [e])
  }
  for (const e of full.edges) {
    add(down, e.source, e)
    add(up, e.target, e)
  }
  const keep = new Set([center])
  const edges = new Map<string, LineageEdge>()
  // breadth first: a node is met first by its shortest way, with the most hops still to spend
  let ring = [center]
  const visited = new Set(ring)
  for (let hop = 0; hop < depth && ring.length; hop++) {
    const next: string[] = []
    const follow = (e: LineageEdge, far: string) => {
      keep.add(far)
      edges.set(lineageEdgeKey(e), e)
      if (!visited.has(far)) {
        visited.add(far)
        next.push(far)
      }
    }
    for (const id of ring) {
      if (direction !== 'upstream') for (const e of down.get(id) ?? []) follow(e, e.target)
      if (direction !== 'downstream') for (const e of up.get(id) ?? []) follow(e, e.source)
    }
    ring = next
  }
  const nodes = full.nodes.filter((n) => keep.has(n.id))
  const present = new Set(nodes.map((n) => n.id))
  return { nodes, edges: [...edges.values()].filter((e) => present.has(e.source) && present.has(e.target)), center }
}

const DATA_KINDS = new Set(['read', 'publish', 'write'])
/** Blast radius: everything downstream of the node along the data's flow, in `graph`. */
export function lineageImpact(id: string, graph: LineageGraph) {
  const down = new Map<string, string[]>()
  for (const e of graph.edges) {
    if (DATA_KINDS.has(e.kind)) down.set(e.source, [...(down.get(e.source) ?? []), e.target])
  }
  const seen = new Set<string>()
  const queue = [...(down.get(id) ?? [])]
  while (queue.length) {
    const next = queue.shift()!
    if (seen.has(next)) continue
    seen.add(next)
    for (const far of down.get(next) ?? []) if (!seen.has(far)) queue.push(far)
  }
  const count = (...types: string[]) => graph.nodes.filter((n) => seen.has(n.id) && types.includes(n.type)).length
  return {
    flows: count('flow'),
    datasources: count('datasource'),
    sinks: count('db_sink', 's3_sink', 'sftp_sink', 'email_sink'),
    total: seen.size,
  }
}

/** The level of each node: the longest way to it from a root. An edge that closes a circle is left
 *  out of the count, and a root stands next to the first thing it feeds, not at the far left. */
function levels(nodes: LineageNode[], edges: LineageEdge[]): Map<string, number> {
  const out = new Map<string, string[]>(nodes.map((n) => [n.id, []]))
  for (const e of edges) out.get(e.source)?.push(e.target)
  const state = new Map<string, 1 | 2>() // 1: on the way down, 2: done
  const order: string[] = [] // every node after all it leads to
  const forward = new Map<string, string[]>(nodes.map((n) => [n.id, []]))
  for (const root of nodes) {
    if (state.has(root.id)) continue
    const stack: [string, number][] = [[root.id, 0]]
    state.set(root.id, 1)
    while (stack.length) {
      const top = stack[stack.length - 1]!
      const far = out.get(top[0])![top[1]++]
      if (far === undefined) {
        state.set(top[0], 2)
        order.push(top[0])
        stack.pop()
      } else if (out.has(far) && state.get(far) !== 1) {
        forward.get(top[0])!.push(far)
        if (!state.has(far)) {
          state.set(far, 1)
          stack.push([far, 0])
        }
      }
    }
  }
  const level = new Map(nodes.map((n) => [n.id, 0]))
  const fed = new Set<string>()
  for (let i = order.length - 1; i >= 0; i--) {
    const id = order[i]!
    for (const far of forward.get(id)!) {
      fed.add(far)
      level.set(far, Math.max(level.get(far)!, level.get(id)! + 1))
    }
  }
  for (const [id, far] of forward) {
    if (!fed.has(id) && far.length) level.set(id, Math.min(...far.map((f) => level.get(f)!)) - 1)
  }
  return level
}

/** Layered layout, left to right. Two barycentre passes (forward, back) untangle the edges; the
 *  nodes of one folder stay together in their column; ties keep the graph's order, so the same
 *  graph is always drawn the same way. */
export function lineageLayout(graph: LineageGraph): Map<string, LineagePoint> {
  const level = levels(graph.nodes, graph.edges)
  const columns: LineageNode[][] = []
  for (const n of graph.nodes) (columns[level.get(n.id)!] ??= []).push(n)
  const before = new Map<string, string[]>()
  const after = new Map<string, string[]>()
  for (const e of graph.edges) {
    const a = level.get(e.source)
    const b = level.get(e.target)
    if (a === undefined || b === undefined || a >= b) continue
    before.set(e.target, [...(before.get(e.target) ?? []), e.source])
    after.set(e.source, [...(after.get(e.source) ?? []), e.target])
  }
  const y = new Map<string, number>()
  // a little air where the folder changes: the lands stand apart, and their names have room
  const place = (column: LineageNode[]) => {
    let at = 0
    const tops = column.map((n, i) => {
      if (i) at += LINEAGE_ROW_H + (n.project_id === column[i - 1]!.project_id ? 0 : LINEAGE_GAP)
      return at
    })
    column.forEach((n, i) => y.set(n.id, tops[i]! - at / 2))
  }
  columns.forEach((c) => c && place(c))

  const sweep = (from: number, step: number, near: Map<string, string[]>) => {
    for (let l = from; l >= 0 && l < columns.length; l += step) {
      const column = columns[l]
      if (!column) continue
      const want = new Map(column.map((n) => {
        const around = near.get(n.id)
        return [n.id, around ? around.reduce((sum, id) => sum + y.get(id)!, 0) / around.length : y.get(n.id)!]
      }))
      // a folder stands where its nodes want to be on the whole
      const folders = new Map<unknown, { sum: number; n: number }>()
      for (const n of column) {
        const f = folders.get(n.project_id ?? n.id) ?? { sum: 0, n: 0 }
        f.sum += want.get(n.id)!
        f.n++
        folders.set(n.project_id ?? n.id, f)
      }
      const mean = (n: LineageNode) => folders.get(n.project_id ?? n.id)!.sum / folders.get(n.project_id ?? n.id)!.n
      const was = new Map(column.map((n, i) => [n.id, i]))
      column.sort((a, b) => mean(a) - mean(b) || (a.project_id ?? 0) - (b.project_id ?? 0) || want.get(a.id)! - want.get(b.id)! || was.get(a.id)! - was.get(b.id)!)
      place(column)
    }
  }
  sweep(1, 1, before)
  sweep(columns.length - 2, -1, after)

  const ys = [...y.values()]
  const tall = ys.length ? Math.max(...ys) - Math.min(...ys) + LINEAGE_ROW_H : 0
  const pitch = Math.round(Math.max(LINEAGE_COL_W, Math.min(LINEAGE_COL_MAX, (tall * 1.4) / Math.max(1, columns.length))))
  const pos = new Map<string, LineagePoint>()
  columns.forEach((column, l) => column?.forEach((n) => pos.set(n.id, { x: l * pitch, y: y.get(n.id)! })))
  return pos
}

/** The view that shows all of `points`, centred in a canvas of w × h. */
export function lineageFit(points: Iterable<LineagePoint>, w: number, h: number, minZoom = 0.2, maxZoom = 1.2): LineageView {
  let x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity
  for (const p of points) {
    x0 = Math.min(x0, p.x)
    y0 = Math.min(y0, p.y)
    x1 = Math.max(x1, p.x + LINEAGE_NODE_W)
    y1 = Math.max(y1, p.y + LINEAGE_NODE_H)
  }
  if (x0 > x1 || w <= 0 || h <= 0) return { x: 0, y: 0, zoom: 1 }
  const zoom = Math.max(minZoom, Math.min(maxZoom, (w * 0.86) / (x1 - x0), (h * 0.82) / (y1 - y0)))
  return { zoom, x: w / 2 - ((x0 + x1) / 2) * zoom, y: h / 2 - ((y0 + y1) / 2) * zoom }
}

/** The view a share `k` of the way from one to another: what is at the centre moves in a straight
 *  line and the zoom by the same ratio at every step, so the camera does not swerve. */
export function lineageViewAt(from: LineageView, to: LineageView, k: number, w: number, h: number): LineageView {
  if (k >= 1) return to
  const zoom = from.zoom * (to.zoom / from.zoom) ** k
  const mid = (v: LineageView) => ({ x: (w / 2 - v.x) / v.zoom, y: (h / 2 - v.y) / v.zoom })
  const a = mid(from)
  const b = mid(to)
  return { zoom, x: w / 2 - (a.x + (b.x - a.x) * k) * zoom, y: h / 2 - (a.y + (b.y - a.y) * k) * zoom }
}

export type LineageLevel = 'far' | 'mid' | 'near'
/** What the zoom lets one read, with some play at the two thresholds so it does not flicker. */
export function lineageLevel(zoom: number, was: LineageLevel): LineageLevel {
  const PLAY = 0.05
  const far = was === 'far' ? 0.45 + PLAY : 0.45
  const near = was === 'near' ? 1.1 - PLAY : 1.1
  return zoom < far ? 'far' : zoom >= near ? 'near' : 'mid'
}

export interface LineageTerritory extends LineageBox { key: string; folder: number; count: number }

/** The folders' lands: a box round nodes of one folder that stand together (three at least), drawn
 *  only if no node of another folder falls inside it. */
export function lineageTerritories(nodes: LineageNode[], pos: Map<string, LineagePoint>): LineageTerritory[] {
  const placed = nodes.filter((n) => pos.has(n.id))
  // the distance between two columns, as this layout drew them
  const xsAll = [...new Set(placed.map((n) => pos.get(n.id)!.x))].sort((a, b) => a - b)
  const pitch = Math.max(LINEAGE_COL_W, Math.min(...xsAll.slice(1).map((x, i) => x - xsAll[i]!)) || 0)
  const reach = Math.min(LINEAGE_COL_MAX, pitch)
  const root = placed.map((_, i) => i)
  const find = (i: number): number => (root[i] === i ? i : (root[i] = find(root[i]!)))
  for (let i = 0; i < placed.length; i++) {
    for (let j = i + 1; j < placed.length; j++) {
      const a = pos.get(placed[i]!.id)!
      const b = pos.get(placed[j]!.id)!
      if (placed[i]!.project_id === placed[j]!.project_id && Math.abs(a.x - b.x) <= reach && Math.abs(a.y - b.y) <= LINEAGE_ROW_H * 1.5) {
        root[find(i)] = find(j)
      }
    }
  }
  const groups = new Map<number, LineageNode[]>()
  placed.forEach((n, i) => groups.set(find(i), [...(groups.get(find(i)) ?? []), n]))
  const PAD = 14
  const lands: LineageTerritory[] = []
  for (const group of groups.values()) {
    const folder = group[0]!.project_id
    if (folder == null || group.length < 3) continue
    const xs = group.map((n) => pos.get(n.id)!.x)
    const ys = group.map((n) => pos.get(n.id)!.y)
    const box = { x: Math.min(...xs) - PAD, y: Math.min(...ys) - PAD, w: 0, h: 0 }
    box.w = Math.max(...xs) + LINEAGE_NODE_W + PAD - box.x
    box.h = Math.max(...ys) + LINEAGE_NODE_H + PAD - box.y
    const foreign = placed.some((n) => {
      const p = pos.get(n.id)!
      return n.project_id !== folder && p.x < box.x + box.w && p.x + LINEAGE_NODE_W > box.x && p.y < box.y + box.h && p.y + LINEAGE_NODE_H > box.y
    })
    if (!foreign) lands.push({ ...box, key: `${folder}:${group[0]!.id}`, folder, count: group.length })
  }
  return lands
}
