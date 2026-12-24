// The nodes of a canvas that make room (a step inserted in a chain) or are put in order («Tidy»,
// «Arrange»): they slide to their places over SLIDE_MS with --ease-out. The position IS the
// transform of Vue Flow's wrapper: a CSS transition there would make every drag rubbery and leave
// the edges, drawn from the positions, a step ahead of their nodes. So the positions themselves
// move, frame by frame, for the nodes of this one slide only; what is saved holds where they are
// going from the start (`settledPosition`).
import { onUnmounted } from 'vue'
import type { GraphNode } from '@vue-flow/core'
import { easeOutExpo } from '~/composables/flowChain'

export const SLIDE_MS = 180
/** A slide the view follows: the whole canvas moves with the nodes, and that asks for more time. */
export const VIEW_SLIDE_MS = 300
export const reducedMotion = () => window.matchMedia('(prefers-reduced-motion: reduce)').matches

interface Move { id: string; x: number; y: number }

export function useNodeSlide(findNode: (id: string) => GraphNode | undefined) {
  const slideTo = new Map<string, { x: number; y: number }>()
  // where the nodes that have only stepped aside are at home (`stepAside`): what is saved has them there
  const home = new Map<string, { x: number; y: number }>()
  let slideFrame = 0
  let follow: ((k: number) => void) | null = null
  function settledPosition(n: { id: string; position: { x: number; y: number } }): { x: number; y: number } {
    // read in any case: whoever watches the saved form keeps watching this node's position
    const { x, y } = n.position
    const to = home.get(n.id) ?? slideTo.get(n.id)
    return to ? { x: to.x, y: to.y } : { x, y }
  }
  /**
   * Nodes make room for a step that is still in the hand, over the place it would take: they are seen
   * there, and in what is saved (and in the history) they have not moved. With other nodes, or none,
   * the ones that were aside go back; `slideNodes` ends it, and what it does not move goes back too.
   */
  function stepAside(moves: Move[]) {
    if (reducedMotion() || (!moves.length && !home.size)) return
    const back = backHome(moves)
    for (const m of moves) {
      const n = findNode(m.id)
      if (n && !home.has(m.id)) home.set(m.id, settledPosition(n))
    }
    slide([...moves, ...back])
  }
  /** The ones aside that `moves` leaves out: on their way home, and no longer held there. */
  function backHome(moves: Move[]): Move[] {
    const stay = new Set(moves.map((m) => m.id))
    const back = [...home].filter(([id]) => !stay.has(id)).map(([id, p]) => ({ id, ...p }))
    for (const { id } of back) home.delete(id)
    return back
  }
  /** `along` moves the view by the same share of the way as the nodes, so that none leaves it on the way. */
  function slideNodes(moves: Move[], along: ((k: number) => void) | null = null) {
    const back = backHome(moves)
    home.clear()
    slide([...moves, ...back], along)
  }
  function slide(moves: Move[], along: ((k: number) => void) | null = null) {
    // one still on its way goes on from where it is seen, never from where it was going
    const seen = moves.map((m) => ({ ...findNode(m.id)?.position }))
    finishSlide()
    moves.forEach((m, i) => { const n = findNode(m.id); if (n && seen[i]!.x !== undefined) n.position = { x: seen[i]!.x!, y: seen[i]!.y! } })
    const from = new Map<string, { x: number; y: number }>()
    for (const m of moves) {
      const n = findNode(m.id)
      if (!n) continue
      if (reducedMotion()) n.position = { x: m.x, y: m.y }
      else {
        from.set(m.id, { x: n.position.x, y: n.position.y })
        slideTo.set(m.id, { x: m.x, y: m.y })
      }
    }
    if (!slideTo.size) return along?.(1)
    follow = along
    const ms = along ? VIEW_SLIDE_MS : SLIDE_MS
    // the clock starts at the second frame, not at the call: the frame that draws the new node
    // is a long one (measured: 170 ms), and --ease-out spends most of its way in its first
    // third — started at once, the slide was all but over when the first frame showed
    let t0 = 0
    let waited = false
    const frame = (now: number) => {
      if (!waited) {
        waited = true
        slideFrame = requestAnimationFrame(frame)
        return
      }
      t0 ||= now
      const k = easeOutExpo((now - t0) / ms)
      if (k >= 1) return finishSlide()
      for (const [id, to] of slideTo) {
        const n = findNode(id)
        const a = from.get(id)
        if (n && a) n.position = { x: a.x + (to.x - a.x) * k, y: a.y + (to.y - a.y) * k }
      }
      follow?.(k)
      slideFrame = requestAnimationFrame(frame)
    }
    slideFrame = requestAnimationFrame(frame)
  }
  /** The slide ends now, every node where it was going (a drag starts, another change comes). */
  function finishSlide() {
    cancelAnimationFrame(slideFrame)
    for (const [id, to] of slideTo) {
      const n = findNode(id)
      if (n) n.position = { ...to }
    }
    slideTo.clear()
    follow?.(1)
    follow = null
  }
  /** The canvas is replaced whole (a load, an undo): nothing of the slide is written on it. */
  function dropSlide() {
    cancelAnimationFrame(slideFrame)
    slideTo.clear()
    home.clear()
    follow = null
  }
  onUnmounted(dropSlide)
  return { slideTo, settledPosition, slideNodes, stepAside, finishSlide, dropSlide }
}
