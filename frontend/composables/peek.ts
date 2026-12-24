// The quick look of a list (components/explore/PeekPanel.vue): the plain calculations.

/** How long a row is rested on before anything is asked about it: an arrow held down asks nothing. */
export const PEEK_REST_MS = 150
/** The first rows of a datasource cost a query on the engine: a longer rest. */
export const PEEK_ROWS_MS = 400

export const PEEK_WIDTH = 560
export const PEEK_MIN = 380
export const PEEK_MAX = 760
/** What stays of the list beside the panel, at least. */
export const PEEK_LIST = 360
/** Under this width the panel covers the list and is a dialog. */
export const PEEK_NARROW = 900

export function clampPeek(width: number, viewport: number): number {
  const most = Math.max(PEEK_MIN, Math.min(PEEK_MAX, viewport - PEEK_LIST))
  return Math.round(Math.min(most, Math.max(PEEK_MIN, Number.isFinite(width) ? width : PEEK_WIDTH)))
}

export function isPeekKey(e: { key: string; ctrlKey?: boolean; metaKey?: boolean; altKey?: boolean; shiftKey?: boolean }): boolean {
  return e.key === ' ' && !e.ctrlKey && !e.metaKey && !e.altKey && !e.shiftKey
}

/** Shift+Space on a row steps into its panel, and from the panel back to the row. */
export function isPeekStepKey(e: { key: string; ctrlKey?: boolean; metaKey?: boolean; altKey?: boolean; shiftKey?: boolean }): boolean {
  return e.key === ' ' && !!e.shiftKey && !e.ctrlKey && !e.metaKey && !e.altKey
}

export type SketchKind = 'source' | 'output' | 'box' | 'step'
export interface SketchNode { id: string; kind: SketchKind; label: string; x: number; y: number; w: number; h: number; delay: number }
export interface Sketch { width: number; height: number; steps: number; nodes: SketchNode[]; edges: { id: string; d: string }[] }

const W = 180
const H = 60
const pixels = (v: unknown, or: number) => {
  const n = parseFloat(String(v ?? ''))
  return n > 0 ? n : or
}

/** A definition written by hand or imported may say no positions: each node a column after its sources. */
function columns(nodes: any[], edges: any[]): any[] {
  if (nodes.every((n) => n.position)) return nodes
  const depth = new Map<string, number>(nodes.map((n) => [String(n.id), 0]))
  // the longest way in: as many passes as nodes at most, so that a loop ends too
  for (let pass = 0; pass < nodes.length; pass++) {
    let moved = false
    for (const e of edges) {
      const from = depth.get(String(e.source))
      const to = depth.get(String(e.target))
      if (from == null || to == null || to > from || from + 1 >= nodes.length) continue
      depth.set(String(e.target), from + 1)
      moved = true
    }
    if (!moved) break
  }
  const rows = new Map<number, number>()
  return nodes.map((n) => {
    const column = depth.get(String(n.id))!
    const row = rows.get(column) ?? 0
    rows.set(column, row + 1)
    return { ...n, parentNode: undefined, position: { x: column * 260, y: row * 110 } }
  })
}

/** A flow's saved definition as boxes and lines: a container's children sit where it is. Notes are left out. */
export function flowSketch(definition: string): Sketch {
  const empty: Sketch = { width: 0, height: 0, steps: 0, nodes: [], edges: [] }
  let raw: { nodes?: any[]; edges?: any[] }
  try { raw = JSON.parse(definition) ?? {} } catch { return empty }
  const all = columns((raw.nodes ?? []).filter((n) => n && n.type !== 'comment'), raw.edges ?? [])
  if (!all.length) return empty
  const byId = new Map(all.map((n) => [String(n.id), n]))
  const at = (n: any, seen = 0): { x: number; y: number } => {
    const parent = n.parentNode ? byId.get(String(n.parentNode)) : undefined
    const base = parent && seen < 8 ? at(parent, seen + 1) : { x: 0, y: 0 }
    return { x: base.x + Number(n.position.x || 0), y: base.y + Number(n.position.y || 0) }
  }
  const placed = all.map((n) => {
    const box = n.type === 'foreach'
    const kind: SketchKind = box ? 'box' : n.type === 'source' ? 'source' : n.type === 'output' ? 'output' : 'step'
    return {
      id: String(n.id), kind, label: String(n.data?.label || n.data?.opType || n.type || ''),
      ...at(n), w: box ? pixels(n.style?.width, 460) : W, h: box ? pixels(n.style?.height, 280) : H, delay: 0,
    }
  })
  const left = Math.min(...placed.map((n) => n.x))
  const top = Math.min(...placed.map((n) => n.y))
  for (const n of placed) { n.x -= left; n.y -= top }
  // they come in from left to right, 20 ms apart, all there within 240
  ;[...placed].sort((a, b) => a.x - b.x || a.y - b.y).forEach((n, i) => { n.delay = Math.min(240, i * 20) })
  const where = new Map(placed.map((n) => [n.id, n]))
  const edges: Sketch['edges'] = []
  for (const e of raw.edges ?? []) {
    const a = where.get(String(e.source))
    const b = where.get(String(e.target))
    if (!a || !b) continue
    const x1 = a.x + a.w, y1 = a.y + a.h / 2, x2 = b.x, y2 = b.y + b.h / 2
    const bend = Math.max(30, Math.abs(x2 - x1) / 2)
    edges.push({ id: String(e.id ?? `${a.id}-${b.id}`), d: `M${x1} ${y1} C${x1 + bend} ${y1} ${x2 - bend} ${y2} ${x2} ${y2}` })
  }
  // the containers first: what they hold is drawn over them
  placed.sort((a, b) => Number(b.kind === 'box') - Number(a.kind === 'box'))
  return {
    width: Math.max(...placed.map((n) => n.x + n.w)),
    height: Math.max(...placed.map((n) => n.y + n.h)),
    steps: placed.length, nodes: placed, edges,
  }
}

export interface RunBar { id: number; tone: 'ok' | 'bad' | 'wip'; height: number; seconds: number | null; at: string | null }

/** The last runs as bars, the oldest first; a bar's height is its duration against the longest. */
export function runBars(runs: { id: number | null; status: string; created_at?: string | null; started_at?: string | null; finished_at?: string | null }[], most = 16): RunBar[] {
  const last = runs.slice(0, most).map((r) => {
    const from = Date.parse(r.started_at ?? r.created_at ?? '')
    const to = Date.parse(r.finished_at ?? '')
    const seconds = Number.isFinite(from) && Number.isFinite(to) ? Math.max(0, (to - from) / 1000) : null
    return { id: r.id ?? 0, tone: (r.status === 'SUCCESS' ? 'ok' : r.status === 'FAILURE' ? 'bad' : 'wip') as RunBar['tone'], seconds, at: r.created_at ?? r.started_at ?? null }
  })
  const longest = Math.max(1e-9, ...last.map((r) => r.seconds ?? 0))
  return last.reverse().map((r) => ({ ...r, height: 0.25 + 0.75 * ((r.seconds ?? 0) / longest) }))
}

/** The neighbour of `key` in a list, held at the ends. */
export function peekStep(keys: string[], key: string | null, dir: 1 | -1): string | null {
  if (!keys.length) return null
  const at = key == null ? -1 : keys.indexOf(key)
  if (at < 0) return keys[0]
  return keys[Math.min(keys.length - 1, Math.max(0, at + dir))]
}
