// What the flow editor's assistant has done so far, worked out from its calls while its turn goes on.
// The canvas it changes is on the server and comes back whole at the end: here the same calls are
// replayed on the canvas that was sent, with the rules of the tools (gateway/app/services/
// ai_flow_agent.py), so that a step is seen as it is tried, and already in the place it will have.
//
// Pure, and outside Vue Flow on purpose: what is only being tried must never be in the nodes, or it
// would be in what is saved, in the history, and in the check that the person has changed nothing
// meanwhile. What draws it is components/ui/AssistantSketch.vue.

import type { CameraBox, CameraPane, CameraView } from '~/composables/canvasCamera'

/** One call of the assistant, as the panel lists it (components/FlowAssistant.vue). */
export interface DraftCall {
  id: string
  name: string
  args: Record<string, any>
  state: 'run' | 'ok' | 'warn' | 'error'
  /** the node it made or changed, once it has answered */
  node?: string
}
interface CanvasNode { id: string; type?: string; position?: { x?: number; y?: number }; parentNode?: string; data?: any }
interface CanvasEdge { id: string; source: string; target: string; sourceHandle?: string | null; targetHandle?: string | null }
export interface SentCanvas { nodes: CanvasNode[]; edges: CanvasEdge[] }

export type SketchSide = 'left' | 'right'
/** A node that is not on the canvas yet. */
export interface Sketch {
  /** the call that made it: the same before and after its node has a name */
  key: string
  id: string
  kind: 'source' | 'step' | 'output'
  /** the operation as the assistant calls it: `filter`, `stat_…`, `model_linear`, `model_predict` */
  op: string
  params: Record<string, any>
  /** an Output's datasource; a source's comes from its number (`datasource`) */
  name?: string
  datasource?: number
  x: number
  y: number
  /** its call was refused: it takes no place and nothing reads it */
  broken: boolean
}
export interface SketchLink { key: string; source: string; target: string; side: SketchSide; state: 'try' | 'ok' | 'broken' }
/** The last thing done on a node, drawn or real. */
export interface SketchBeat { call: string; state: DraftCall['state'] }
export interface AssistantDraft {
  sketches: Sketch[]
  links: SketchLink[]
  beats: Map<string, SketchBeat>
  /** nodes of the canvas whose settings or inputs will be others */
  changed: Set<string>
  /** their preview fails as they are now */
  warned: Set<string>
  /** nodes and edges of the canvas that will go */
  gone: Set<string>
  cut: Set<string>
  /** of those that will go, the nodes a drawn step already stands on, and their edges */
  covered: Set<string>
  /** where it is working, or was a moment ago */
  at: string | null
}

const STEP_X = 230
const STEP_Y = 150
/** Nearer than this two cards touch. */
const CARD = { width: 200, height: 90 }

/** (x, y), moved down until no top-level node sits there: `free_position` of the gateway. */
export function freePlace(taken: { x: number; y: number }[], x: number, y: number): { x: number; y: number } {
  while (taken.some((p) => Math.abs(p.x - x) < 120 && Math.abs(p.y - y) < 90)) y += STEP_Y
  return { x, y }
}

export function readCanvas(text: string): SentCanvas {
  try {
    const def = JSON.parse(text)
    return { nodes: def?.nodes ?? [], edges: def?.edges ?? [] }
  } catch {
    return { nodes: [], edges: [] }
  }
}

export function assistantDraft(canvas: SentCanvas, calls: readonly DraftCall[]): AssistantDraft {
  const out: AssistantDraft = {
    sketches: [], links: [], beats: new Map(), changed: new Set(), warned: new Set(), gone: new Set(), cut: new Set(), covered: new Set(), at: null,
  }
  const nodes = canvas.nodes.map((n) => ({ ...n }))
  const real = new Set(nodes.map((n) => n.id))
  let edges = canvas.edges.map((e) => ({ id: e.id, source: e.source, target: e.target, side: e.targetHandle || 'left', order: e.targetHandle === 'seq-in' || e.sourceHandle === 'seq-out' }))
  const has = (id: unknown): id is string => typeof id === 'string' && nodes.some((n) => n.id === id)
  const sketchOf = (id: string) => out.sketches.find((s) => s.id === id && !s.broken)
  const taken = () => nodes.filter((n) => !n.parentNode).map((n) => ({ x: n.position?.x ?? 0, y: n.position?.y ?? 0 }))

  function cut(gone: (e: (typeof edges)[number]) => boolean) {
    for (const e of edges) if (gone(e)) out.cut.add(e.id)
    edges = edges.filter((e) => !gone(e))
    out.links = out.links.filter((l) => l.state === 'broken' || edges.some((e) => e.id === l.key))
  }
  const idOf = (call: DraftCall) => call.node ?? `call ${call.id}`
  // the same before and after the node it leads to has a name: it goes on being drawn, and is not drawn again
  const linkKey = (call: DraftCall, target: string, side: SketchSide) => `${call.id} ${side}${target === idOf(call) ? '' : ` ${target}`}`
  function link(call: DraftCall, source: string, target: string, side: SketchSide) {
    if (edges.some((e) => e.source === source && e.target === target && e.side === side)) return
    cut((e) => e.target === target && e.side === side)
    const key = linkKey(call, target, side)
    edges.push({ id: key, source, target, side, order: false })
    out.links.push({ key, source, target, side, state: call.state === 'run' ? 'try' : 'ok' })
  }
  function beat(call: DraftCall, id: string) {
    out.beats.set(id, { call: call.id, state: call.state })
    out.at = id
  }
  function told(call: DraftCall, id: string) {
    if (call.state === 'warn') out.warned.add(id)
    else if (call.state === 'ok') out.warned.delete(id)
  }
  /** A node that comes after `after`, or a source under all the others. */
  function add(call: DraftCall, made: Pick<Sketch, 'kind' | 'op' | 'params' | 'name' | 'datasource'>, x: number, y: number, reads: [string, SketchSide][]) {
    const id = idOf(call)
    const broken = call.state === 'error'
    const place = freePlace(taken(), x, y)
    out.sketches.push({ key: call.id, id, ...made, ...place, broken })
    if (broken) {
      for (const [source, side] of reads) out.links.push({ key: linkKey(call, id, side), source, target: id, side, state: 'broken' })
      return
    }
    nodes.push({ id, type: made.kind, position: place })
    for (const [source, side] of reads) link(call, source, id, side)
    beat(call, id)
    told(call, id)
  }
  const beside = (id: string) => {
    const p = nodes.find((n) => n.id === id)?.position
    return [(p?.x ?? 60) + STEP_X, p?.y ?? 140] as const
  }

  for (const call of calls) {
    const a = call.args ?? {}
    const refused = call.state === 'error'
    switch (call.name) {
      case 'add_source': {
        // the empty source a new flow starts with is filled, not left beside another
        const empty = nodes.find((n) => real.has(n.id) && n.type === 'source' && !n.parentNode && n.data?.datasourceId == null && !n.data?.parquetKey
          && !edges.some((e) => e.source === n.id && e.side !== 'seq-in'))
        if (empty) {
          beat(call, empty.id)
          if (!refused) { empty.data = { datasourceId: a.datasource_id ?? 0 }; out.changed.add(empty.id) }
          break
        }
        const lowest = Math.max(...taken().map((p) => p.y), nodes.some((n) => !n.parentNode) ? -Infinity : -STEP_Y)
        add(call, { kind: 'source', op: '', params: {}, datasource: a.datasource_id }, 60, lowest + STEP_Y, [])
        break
      }
      case 'add_step':
        if (!has(a.after)) break
        add(call, { kind: 'step', op: String(a.operation ?? ''), params: a.params ?? {} }, ...beside(a.after),
          [[a.after, 'left'], ...(has(a.right) ? [[a.right, 'right'] as [string, SketchSide]] : [])])
        break
      case 'add_output':
        if (!has(a.after)) break
        add(call, { kind: 'output', op: '', params: {}, name: String(a.datasource_name ?? '') }, ...beside(a.after), [[a.after, 'left']])
        break
      case 'change_step': {
        if (!has(a.node)) break
        beat(call, a.node)
        if (refused) break
        told(call, a.node)
        const drawn = sketchOf(a.node)
        if (drawn) Object.assign(drawn, { params: a.params ?? {}, op: a.operation || drawn.op })
        else out.changed.add(a.node)
        break
      }
      case 'connect':
        if (!has(a.from_node) || !has(a.to_node)) break
        beat(call, a.to_node)
        if (refused) break
        link(call, a.from_node, a.to_node, a.input === 'right' ? 'right' : 'left')
        if (real.has(a.to_node)) out.changed.add(a.to_node)
        break
      case 'preview':
        if (!has(a.node)) break
        beat(call, a.node)
        if (refused) out.warned.add(a.node)
        else told(call, a.node)
        break
      case 'remove_node': {
        if (!has(a.node)) break
        const id: string = a.node
        beat(call, id)
        if (call.state === 'run' || refused) break // it is still there, until it is known to be gone
        const above = edges.find((e) => e.target === id && e.side === 'left' && !e.order)?.source
        const readers = edges.filter((e) => e.source === id && e.side !== 'seq-in')
        nodes.splice(nodes.findIndex((n) => n.id === id), 1)
        cut((e) => e.source === id || e.target === id)
        if (above) for (const e of readers) link(call, above, e.target, e.side === 'right' ? 'right' : 'left')
        out.sketches = out.sketches.filter((s) => s.id !== id)
        out.changed.delete(id)
        out.warned.delete(id)
        if (real.has(id)) out.gone.add(id)
        else out.beats.delete(id)
        if (!real.has(id)) out.at = above ?? null
      }
    }
  }
  // a step taken away and another put in its place: the two cannot be read one over the other
  for (const n of canvas.nodes) {
    if (!out.gone.has(n.id) || n.parentNode) continue
    const { x = 0, y = 0 } = n.position ?? {}
    if (!out.sketches.some((s) => !s.broken && Math.abs(s.x - x) < CARD.width && Math.abs(s.y - y) < CARD.height)) continue
    out.covered.add(n.id)
    for (const e of canvas.edges) if (e.source === n.id || e.target === n.id) out.covered.add(e.id)
  }
  return out
}

/** What a node is, to tell it from another that has taken its name: a turn that was not applied leaves its names to the next. */
export const canvasNodeKind = (n: { type?: string; data?: any }) => `${n.type ?? ''} ${n.data?.opType ?? ''}`

/** The nodes of a canvas, each with what it is. */
export const canvasKinds = (definition: string) => new Map(readCanvas(definition).nodes.map((n) => [n.id, canvasNodeKind(n)]))

/** The node a line of the assistant's list speaks of. */
export function nodeOfCall(call: Pick<DraftCall, 'name' | 'args' | 'node'>): string | null {
  const id = call.node ?? (call.name === 'connect' ? call.args?.to_node : call.args?.node)
  return typeof id === 'string' && id ? id : null
}

/** Where on the edge of the pane to say that the box is beyond it: clear of the buttons on the left and of the minimap.
 *  Null while its middle is there: half of it says enough, and the nod would lie over it. */
export function awayAt(box: CameraBox, view: CameraView, pane: CameraPane): { x: number; y: number; side: 'left' | 'right' | 'middle' } | null {
  const px = (box.x + box.width / 2) * view.zoom + view.x
  const py = (box.y + box.height / 2) * view.zoom + view.y
  if (!pane.width || (px >= 0 && px <= pane.width && py >= 0 && py <= pane.height)) return null
  const side = px > pane.width - 150 ? 'right' : px < 200 ? 'left' : 'middle'
  const x = side === 'right' ? pane.width - 12 : side === 'left' ? 52 : px
  const low = pane.height - (side === 'right' || px > pane.width - 340 ? 154 : 28)
  // under the box' own line: the row it is on is where the other nodes are
  return { x, y: Math.round(Math.max(56, Math.min(low, py + (box.height / 2) * view.zoom + 26))), side }
}
