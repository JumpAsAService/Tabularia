// A node in the hand: it lifts, falls into line with the ones around it, and is put down. The lines are
// flowGuides.ts, what is drawn is components/edges/FlowGuides.vue.
//
// Vue Flow has the node where the pointer is before it tells of the move, works out the next place from
// the pointer again, and writes nothing more when it is let go: so the place in line is simply written
// over its own, and to leave the line is enough to go on.
import { onBeforeUnmount, shallowRef, type Ref } from 'vue'
import type { GraphNode, VueFlowStore } from '@vue-flow/core'
import { guideAround, guideFit, guideReach, type GuideBox, type GuideFit } from '~/composables/flowGuides'

/** Past this many nodes in the hand there are no shadows: each one is a wide surface to paint at every frame. */
const MANY = 20
/** How long a node takes to be put down (components/edges/FlowGuides.vue). */
const DOWN_MS = 160

export type FlowGuideLines = Pick<GuideFit, 'row' | 'column' | 'step'>

/** `back`: the nodes went back to where they were taken from (Esc), with the hand still on them. */
export function useFlowGuides(flow: VueFlowStore, root: Ref<HTMLElement | null>, back: () => void = () => {}) {
  const lines = shallowRef<FlowGuideLines | null>(null)
  let held: GraphNode[] = []
  let raw: { x: number; y: number }[] = [] // where the hand has them
  let from: { x: number; y: number }[] = [] // where it took them
  let gaveUp = false
  let still: GuideBox[] = []
  let seen = '' // the view `still` was made for
  let marked: HTMLElement[] = []
  let down: ReturnType<typeof setTimeout> | undefined

  const boxOf = (n: GraphNode): GuideBox => ({ x: n.position.x, y: n.position.y, width: n.dimensions.width, height: n.dimensions.height })
  const spaceOf = (n: GraphNode) => n.parentNode || '' // the loop it is in
  const lift = (as: 'up' | 'line' | 'down') => { for (const el of marked) if (el.dataset.lift !== as) el.dataset.lift = as }

  /** These are in the hand now. */
  function take(nodes: GraphNode[]) {
    settle()
    held = nodes
    from = nodes.map((n) => ({ ...n.position }))
    gaveUp = false
    marked = nodes.map((n) => root.value?.querySelector<HTMLElement>(`.vue-flow__node[data-id="${CSS.escape(n.id)}"]`)).filter((el) => !!el)
    for (const el of marked) el.toggleAttribute('data-lift-bare', nodes.length > MANY)
    lift('up')
    window.addEventListener('keydown', onAlt, true)
    window.addEventListener('keyup', onAlt, true)
    window.addEventListener('keydown', onEsc, true)
    seen = ''
  }
  /** The nodes to be in line with: those in sight, in the same space (a loop has its own), as they stood when they were last looked at. */
  function look() {
    const { x, y, zoom } = flow.viewport.value
    const view = `${x},${y},${zoom}`
    if (view === seen) return
    seen = view
    const space = spaceOf(held[0]!)
    const mine = new Set(held.map((n) => n.id))
    const at = space ? flow.findNode(space)?.computedPosition : undefined
    const { width, height } = flow.dimensions.value
    const inSight = (b: GuideBox) => {
      const [l, t] = [(b.x + (at?.x ?? 0)) * zoom + x, (b.y + (at?.y ?? 0)) * zoom + y]
      return l < width && t < height && l + b.width * zoom > 0 && t + b.height * zoom > 0
    }
    still = flow.getNodes.value.filter((n) => !mine.has(n.id) && spaceOf(n) === space && n.type !== 'comment').map(boxOf).filter(inSight)
  }
  /** Called at every move, with the nodes where the hand has them; `free` (Alt) leaves them there. */
  function over(free: boolean) {
    if (!held.length) return
    if (gaveUp) return stayBack()
    raw = held.map((n) => ({ x: n.position.x, y: n.position.y }))
    place(free)
  }
  function place(free: boolean) {
    const space = spaceOf(held[0]!)
    const box = guideAround(held.map((n, i) => ({ ...boxOf(n), ...raw[i]! })))
    if (free || !box || held.some((n) => spaceOf(n) !== space)) return put(0, 0, null)
    look()
    const fit = guideFit(box, still, guideReach(flow.viewport.value.zoom))
    const outer = space ? flow.findNode(space) : undefined
    // a step of a loop is not drawn out of its box
    if (outer && (box.x + fit.dx < 0 || box.x + fit.dx + box.width > outer.dimensions.width)) { fit.dx = 0; fit.column = fit.step = null }
    if (outer && (box.y + fit.dy < 0 || box.y + fit.dy + box.height > outer.dimensions.height)) { fit.dy = 0; fit.row = null }
    put(fit.dx, fit.dy, fit, outer?.computedPosition)
  }
  function put(dx: number, dy: number, fit: GuideFit | null, by = { x: 0, y: 0 }) {
    held.forEach((n, i) => {
      const at = { x: raw[i]!.x + dx, y: raw[i]!.y + dy }
      if (n.position.x !== at.x || n.position.y !== at.y) n.position = at
    })
    const shift = (l: GuideFit['row']) => l && { x1: l.x1 + by.x, y1: l.y1 + by.y, x2: l.x2 + by.x, y2: l.y2 + by.y }
    lines.value = fit && (fit.row || fit.column || fit.step) ? { row: shift(fit.row), column: shift(fit.column), step: shift(fit.step) } : null
    // on its row it comes down to it: held above, it would not look in line with the others
    lift(fit?.row ? 'line' : 'up')
  }
  /** Alt pressed or let go with the hand still. Firefox would also open its menu bar for it. */
  function onAlt(e: KeyboardEvent) {
    if (e.key !== 'Alt') return
    e.preventDefault()
    if (raw.length) place(e.type === 'keydown')
  }
  /** Esc gives the drag up, as it does a thread: the nodes are where they were, and what the hand does until it lets go is nothing.
   *  First of all who listen for Esc: what is in the hand is the innermost thing there is. */
  function onEsc(e: KeyboardEvent) {
    if (e.key !== 'Escape' || !held.length) return
    e.preventDefault()
    e.stopPropagation()
    if (gaveUp) return
    gaveUp = true
    raw = []
    lines.value = null
    lift('down')
    back()
    stayBack()
  }
  function stayBack() { held.forEach((n, i) => { n.position = { ...from[i]! } }) }
  /** Let go where they are. */
  function drop() {
    if (!held.length) return
    window.removeEventListener('keydown', onAlt, true)
    window.removeEventListener('keyup', onAlt, true)
    window.removeEventListener('keydown', onEsc, true)
    lines.value = null
    lift('down')
    held = []
    raw = []
    still = []
    clearTimeout(down)
    down = setTimeout(settle, DOWN_MS + 20)
  }
  /** Down: nothing of it is left on the page. */
  function settle() {
    clearTimeout(down)
    down = undefined
    for (const el of marked) { delete el.dataset.lift; el.removeAttribute('data-lift-bare') }
    marked = []
  }
  onBeforeUnmount(() => { drop(); clearTimeout(down) })
  return { lines, take, over, drop }
}
