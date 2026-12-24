// The gesture that links two steps of a flow, whole: a thread pulled from a handle (or clicked out of
// it, or the end of an edge taken elsewhere, or a target chosen from the keyboard), the nodes that
// may take it lit and the others back, the magnet, and what is meant by letting it go.
//
// Vue Flow says when it starts and ends and where the pointer is; its own idea of the nearest handle
// is not asked (`connection-radius` 0): it also counts the handles nothing can end at, and with a
// node beside another those are often the nearer ones. The rules are in flowLinks.ts, worked out once
// as the gesture starts. What is lit is said on the elements themselves, in `data-link`: Vue writes a
// node's classes again when it likes, and never touches an attribute it does not know.
import { computed, onBeforeUnmount, shallowRef, watch, type Ref } from 'vue'
import type { VueFlowStore } from '@vue-flow/core'
import { LINK_STEP_PX, linkAim, linkEnds, linkPlan, type LinkAim, type LinkEdge, type LinkFrom, type LinkNode, type LinkPlan, type LinkPoint, type LinkSpot } from '~/composables/flowLinks'
import { reducedMotion } from '~/composables/useNodeSlide'

/** `moving`: the edge whose end was taken elsewhere (none: a new edge). */
export type LinkMade = ReturnType<typeof linkEnds> & { moving?: string }
/** A thread let go in the void: the step is wanted `at` (canvas) and its menu at `screen`. */
export interface LinkDrop { from: LinkFrom; at: LinkPoint; screen: LinkPoint }
/**
 * `hand`: it follows the pointer; `wait`: let go in the void, it waits for the step to be chosen or
 * drawn; `back`: it goes back where it came from; `peek`: drawn still, to a target the keyboard is on.
 */
export type LinkPhase = '' | 'hand' | 'wait' | 'back' | 'peek'

/** How near a handle the thread is taken, on the screen; far out it is never less than this on the canvas. */
const MAGNET_PX = 34
const MAGNET_MIN = 26
/** What only moves the view: the zoom, the map, following a run. */
const LOOKS = '.vue-flow__controls-zoomin, .vue-flow__controls-zoomout, .vue-flow__controls-fitview, .vue-flow__minimap, [data-camera]'

export function linkNodesOf(flow: Pick<VueFlowStore, 'getNodes'>): LinkNode[] {
  return flow.getNodes.value.map((n) => {
    const { x, y } = n.computedPosition
    const ends = (type: 'source' | 'target') => (n.handleBounds?.[type] ?? []).map((h) => ({ id: h.id ?? null, type, x: x + h.x + h.width / 2, y: y + h.y + h.height / 2 }))
    return { id: n.id, type: n.type, parentNode: n.parentNode, x, y, width: n.dimensions.width, height: n.dimensions.height, handles: [...ends('target'), ...ends('source')] }
  })
}
export const linkEdgesOf = (flow: Pick<VueFlowStore, 'getEdges'>) => flow.getEdges.value as unknown as LinkEdge[]

export function useFlowLink(flow: VueFlowStore, root: Ref<HTMLElement | null>, act: {
  /** The thread is taken: what the person was doing before is over. */
  begin: () => void
  link: (made: LinkMade) => void
  /** Whether a step can be chosen where the thread was let go: then it stays there, and waits. */
  step: (drop: LinkDrop) => boolean
}) {
  const plan = shallowRef<LinkPlan | null>(null)
  const phase = shallowRef<LinkPhase>('')
  const aim = shallowRef<LinkAim>({ kind: 'home' })
  const start = shallowRef<LinkPoint>({ x: 0, y: 0 }) // the end that stays
  const loose = shallowRef<LinkPoint>({ x: 0, y: 0 }) // the pointer, on the canvas
  const far = shallowRef(false) // far enough for the void to mean a new step
  const end = computed<LinkPoint>(() => (aim.value.kind === 'spot' ? aim.value.spot : loose.value))
  const home = shallowRef<LinkPoint>({ x: 0, y: 0 }) // where the free end goes back to

  let marked: HTMLElement[] = []
  let went = 0 // how far the pointer got, in pixels of the screen
  let clicked = false // a handle clicked, not pulled: the thread follows until the next click
  const ends = new AbortController()

  const nodeEl = (id: string) => root.value?.querySelector<HTMLElement>(`.vue-flow__node[data-id="${CSS.escape(id)}"]`)
  const edgeEl = (id: string) => root.value?.querySelector<HTMLElement>(`.vue-flow__edge[data-id="${CSS.escape(id)}"]`)
  const handleEl = (node: string, handle: string | null, type: 'source' | 'target') =>
    [...(nodeEl(node)?.querySelectorAll<HTMLElement>(`.vue-flow__handle.${type}`) ?? [])].find((h) => (h.dataset.handleid ?? null) === handle || (handle === null && !h.dataset.handleid))
  function mark(el: HTMLElement | null | undefined, as: string) {
    if (!el) return
    el.dataset.link = as
    marked.push(el)
  }

  /** Lights where the thread may go. Once: 60 nodes, 60 attributes, one pass of styles. */
  function light(p: LinkPlan) {
    const other = p.from.type === 'source' ? 'target' : 'source'
    const open = new Set(p.spots.map((s) => s.node))
    for (const el of root.value?.querySelectorAll<HTMLElement>('.vue-flow__node') ?? []) {
      const id = el.dataset.id ?? ''
      if (id === p.from.node) continue
      mark(el, open.has(id) ? 'ok' : 'no')
      if (!open.has(id)) continue
      for (const h of el.querySelectorAll<HTMLElement>(`.vue-flow__handle.${other}`)) {
        if (p.spots.some((s) => s.node === id && (s.handle ?? undefined) === (h.dataset.handleid || undefined))) mark(h, 'ok')
      }
    }
    mark(handleEl(p.from.node, p.from.handle, p.from.type), 'from')
    if (p.from.moving) mark(edgeEl(p.from.moving), 'moving')
    root.value?.classList.add('linking')
    root.value?.classList.toggle('linking-seq', p.seq)
  }
  function unlight(keep?: string) {
    for (const el of marked) if (el.dataset.link !== keep) delete el.dataset.link
    marked = keep ? marked.filter((el) => el.dataset.link) : []
    root.value?.classList.remove('linking', 'linking-seq')
  }
  /** The one aimed at now, and the edge it would take the place of. */
  function point(from: LinkAim, to: LinkAim) {
    const p = plan.value
    if (!p) return
    const type = p.from.type === 'source' ? 'target' : 'source'
    if (from.kind === 'spot') {
      const h = handleEl(from.spot.node, from.spot.handle, type)
      if (h) h.dataset.link = 'ok'
      const n = nodeEl(from.spot.node)
      if (n) n.dataset.link = 'ok'
      const e = from.spot.replaces && edgeEl(from.spot.replaces)
      if (e) delete e.dataset.link
    }
    if (to.kind === 'spot') {
      mark(handleEl(to.spot.node, to.spot.handle, type), 'aim')
      mark(nodeEl(to.spot.node), 'aim')
      if (to.spot.replaces) mark(edgeEl(to.spot.replaces), 'out')
    }
  }

  function take(from: LinkFrom, as: LinkPhase): LinkPlan | null {
    end_()
    const nodes = linkNodesOf(flow)
    const at = nodes.find((n) => n.id === from.node)?.handles.find((h) => h.type === from.type && h.id === from.handle)
    if (!at) return null
    start.value = { x: at.x, y: at.y }
    aim.value = { kind: 'home' }
    far.value = false
    went = 0
    const p = plan.value = linkPlan(nodes, linkEdgesOf(flow), from)
    home.value = loose.value = p.spots.find((s) => s.same) ?? start.value
    phase.value = as
    return p
  }
  function pull(from: LinkFrom) {
    act.begin()
    const p = take(from, 'hand')
    if (p) light(p)
  }

  /** The pointer is at `pos`, in pixels from the canvas' corner. */
  function follow(pos: LinkPoint) {
    if (phase.value !== 'hand' || !plan.value || Number.isNaN(pos.x)) return
    const { x, y, zoom } = flow.viewport.value
    loose.value = { x: (pos.x - x) / zoom, y: (pos.y - y) / zoom }
    const away = Math.hypot(loose.value.x - start.value.x, loose.value.y - start.value.y) * zoom
    went = Math.max(went, away)
    far.value = away >= LINK_STEP_PX
    const was = aim.value
    const next = linkAim(plan.value, loose.value, Math.max(MAGNET_MIN, MAGNET_PX / zoom), was.kind === 'spot' ? was.spot : null)
    if (next.kind === was.kind && (next.kind !== 'spot' || next.spot === (was as typeof next).spot) && (next.kind !== 'refused' || next.node === (was as typeof next).node)) return
    point(was, next)
    aim.value = next
  }
  // the view goes on by itself with the pointer still at the border: the thread's end moves on the canvas
  watch([flow.connectionPosition, flow.viewport], ([pos]) => { if (!clicked) follow(pos); else if (last) follow(last) })

  /** Let go: a handle or a node takes it, the void asks for a step, anywhere else it goes back. */
  function letGo(screen: LinkPoint) {
    const p = plan.value
    if (!p || phase.value !== 'hand') return
    const to = aim.value
    unclick()
    if (to.kind === 'spot') {
      end_()
      if (!to.spot.same) act.link({ ...linkEnds(p.from, to.spot), ...(p.from.moving ? { moving: p.from.moving } : {}) })
      return
    }
    const wanted = to.kind === 'void' && far.value && !p.seq && !p.from.moving
    if (wanted && act.step({ from: p.from, at: loose.value, screen })) {
      unlight()
      phase.value = 'wait'
      return
    }
    back()
  }
  /** It goes back where it came from (LinkThread.vue draws it, and says when it is there). */
  function back() {
    if (!plan.value || phase.value === 'back') return
    unclick()
    // a thread that never left has nowhere to go back from; the edge being moved shows again as it lands
    if (went < 8 || reducedMotion() || document.hidden) return end_()
    unlight('moving')
    loose.value = end.value
    aim.value = { kind: 'void' }
    phase.value = 'back'
  }
  function end_() {
    unclick()
    unlight()
    phase.value = ''
    plan.value = null
  }
  /** The step was chosen: the thread stays until the edge that takes its place is drawn (its node is measured first). */
  function landed(node: string, then: () => void, frames = 40) {
    const was = plan.value
    const look = (left: number) => {
      if (plan.value !== was || phase.value !== 'wait') return
      const drawn = flow.getEdges.value.some((e) => (e.target === node || e.source === node) && edgeEl(e.id)?.querySelector('path'))
      if (left > 0 && !drawn) return void requestAnimationFrame(() => look(left - 1))
      end_()
      then()
    }
    look(frames)
  }

  // ── pulled from a handle, or an edge taken by one of its ends ──
  let taken: { id: string } | null = null
  flow.onEdgeUpdateStart(({ edge }) => { taken = { id: edge.id } })
  flow.onEdgeUpdateEnd(() => { taken = null })
  flow.onConnectStart(({ nodeId, handleId, handleType }) => {
    if (!nodeId || !handleType) return
    pull({ node: nodeId, handle: handleId ?? null, type: handleType, ...(taken ? { moving: taken.id } : {}) })
  })
  flow.onConnectEnd((ev) => {
    if (clicked) return
    // the click the browser makes of a drag that ends on the canvas would leave the chosen node, and
    // one that ends where it began would take the thread again: a drag is no click
    if (went > 6) {
      const spare = (e: MouseEvent) => { e.stopPropagation(); e.preventDefault() }
      window.addEventListener('click', spare, { capture: true, once: true })
      setTimeout(() => window.removeEventListener('click', spare, true))
    }
    const at = ev && 'clientX' in ev ? ev : (ev as TouchEvent | undefined)?.changedTouches?.[0]
    letGo({ x: at?.clientX ?? 0, y: at?.clientY ?? 0 })
  })

  // ── a handle clicked: the thread follows the pointer until the next click (no button to keep down) ──
  let box: DOMRect | null = null
  let last: LinkPoint | null = null // where the pointer was on the canvas
  const move = (e: PointerEvent) => { if (box) follow(last = { x: e.clientX - box.left, y: e.clientY - box.top }) }
  const choose = (e: MouseEvent) => {
    const on = e.target as Element
    if (!root.value?.contains(on)) return back()
    // the canvas' own buttons are pressed as ever: looking elsewhere keeps the thread, the others give it up
    if (on.closest(LOOKS)) return
    if (on.closest('.vue-flow__panel, .canvas-keys')) return back()
    e.stopPropagation()
    e.preventDefault()
    letGo({ x: e.clientX, y: e.clientY })
  }
  flow.onClickConnectStart(({ event, nodeId, handleId }) => {
    const el = (event as MouseEvent | undefined)?.target as HTMLElement | null
    const type = el?.classList.contains('target') ? 'target' : 'source'
    if (!nodeId) return
    pull({ node: nodeId, handle: handleId ?? null, type })
    clicked = true
    last = null
    box = root.value?.querySelector('.vue-flow')?.getBoundingClientRect() ?? null
    window.addEventListener('pointermove', move)
    // from the next click on: this one is still on its way up
    setTimeout(() => { if (clicked) window.addEventListener('click', choose, true) })
  })
  function unclick() {
    if (!clicked) return
    clicked = false
    window.removeEventListener('pointermove', move)
    window.removeEventListener('click', choose, true)
    flow.endConnection(undefined, true)
  }

  // Esc gives the thread up, with the button still down too: letting go then does nothing
  window.addEventListener('keydown', (e) => {
    if (e.key !== 'Escape' || phase.value !== 'hand') return
    e.preventDefault()
    e.stopPropagation()
    back()
  }, { capture: true, signal: ends.signal })

  // ── from the keyboard: the targets are a list (LinkPicker.vue), the one it is on is shown ──
  function peek(from: LinkFrom, spot: LinkSpot) {
    const p = plan.value && phase.value === 'peek' && plan.value.from === from ? plan.value : take(from, 'peek')
    if (!p) return
    if (!marked.length) light(p)
    const next: LinkAim = { kind: 'spot', spot }
    point(aim.value, next)
    aim.value = next
  }

  onBeforeUnmount(() => { ends.abort(); unclick() })
  return { plan, phase, aim, start, home, loose, end, far, back, done: end_, landed, peek, handleEl }
}
export type FlowLink = ReturnType<typeof useFlowLink>
