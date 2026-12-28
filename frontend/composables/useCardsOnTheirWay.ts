// The semantic model's canvas while its cards go to their places (components/semantic/SmCanvas.vue): the
// slide of the cards, the view that goes with them on the same clock or on its own, the side of the
// cards the joins leave from meanwhile, and what waits for the end. What moves, and whether the view
// must, is worked out in semanticCanvasMotion.ts; whether anything is to be seen moving is asked by who
// calls: here nothing asks about the keyboard or reduced motion.
import { onUnmounted, shallowRef, type ComputedRef, type Ref } from 'vue'
import type { VueFlowStore } from '@vue-flow/core'
import { easeOutExpo } from '~/composables/flowChain'
import { sidesOf, type CardBox } from '~/composables/semanticCanvasMotion'
import type { SmModel, SmPoint } from '~/composables/semanticDesign'
import { useNodeSlide, VIEW_SLIDE_MS } from '~/composables/useNodeSlide'

/** The room left around the model when it is all in view, as a share of it. */
export const FIT_PADDING = 0.15
/** By `k` of the way from where the view is to where it goes. */
export type ViewStep = (k: number) => void

export function useCardsOnTheirWay(
  flow: Pick<VueFlowStore, 'findNode' | 'getNodes' | 'viewport' | 'setViewport'>, root: Ref<HTMLElement | null>, model: () => SmModel, at: ComputedRef<Record<string, SmPoint>>,
) {
  const { slideTo, slideNodes, finishSlide } = useNodeSlide(flow.findNode)
  /** Where the joins believe the cards are: where they go, but while they slide, where they are seen (as
   * soon as that turns a join to the other side of a card, not at every frame). */
  const facing = shallowRef(at.value)
  let turn = 0 // the slide going on: an older one that is told to end says nothing any more
  let waiting: (() => void)[] | null = null
  let view: ViewStep | null = null
  let viewFrame = 0

  /** Where each card is seen now. */
  const seen = () => new Map(flow.getNodes.value.map((n) => [n.id, { x: n.position.x, y: n.position.y }]))

  /** From the view of now to the one that holds these boxes, as `fitView` would once the cards are there. */
  function viewTo(boxes: CardBox[]): ViewStep | null {
    const pane = root.value?.getBoundingClientRect()
    if (!pane || !boxes.length) return null
    const x = Math.min(...boxes.map((b) => b.x))
    const y = Math.min(...boxes.map((b) => b.y))
    const width = Math.max(...boxes.map((b) => b.x + b.width)) - x
    const height = Math.max(...boxes.map((b) => b.y + b.height)) - y
    const zoom = Math.max(0.2, Math.min(1, pane.width / (width * (1 + FIT_PADDING)), pane.height / (height * (1 + FIT_PADDING))))
    const from = { ...flow.viewport.value }
    const to = { x: pane.width / 2 - (x + width / 2) * zoom, y: pane.height / 2 - (y + height / 2) * zoom, zoom }
    return (k) => void flow.setViewport({ x: from.x + (to.x - from.x) * k, y: from.y + (to.y - from.y) * k, zoom: from.zoom + (to.zoom - from.zoom) * k })
  }
  /** The view stays where it is: the person is moving it, or something else does. */
  function stopView() {
    cancelAnimationFrame(viewFrame)
    view = null
  }
  /** The canvas goes while its view is on its way: it is at once where it was going. */
  function endView() {
    const step = view
    stopView()
    step?.(1)
  }
  /** The view goes there by itself, no card with it. */
  function glideView(step: ViewStep) {
    stopView()
    view = step
    let t0 = 0
    const frame = (now: number) => {
      t0 ||= now
      const k = easeOutExpo((now - t0) / VIEW_SLIDE_MS)
      step(k)
      if (k < 1) viewFrame = requestAnimationFrame(frame)
      else view = null
    }
    viewFrame = requestAnimationFrame(frame)
  }

  /** What a slide does besides moving its cards: `step`, the view's part, if it has one. */
  function along(step: ViewStep | null): ViewStep {
    const mine = ++turn
    stopView()
    view = step
    waiting ??= []
    let sides = sidesOf(model(), facing.value)
    return (k) => {
      if (mine !== turn) return
      view?.(k)
      if (k < 1) {
        const now = Object.fromEntries(seen())
        const next = sidesOf(model(), now)
        if (next === sides) return
        sides = next
        facing.value = now
        return
      }
      view = null
      facing.value = at.value
      const then = waiting
      waiting = null
      for (const f of then ?? []) f()
    }
  }
  /** The places have changed and these cards will go to theirs from where they were seen (`was`). */
  function leaving(ids: string[], was: ReadonlyMap<string, SmPoint>) {
    waiting ??= []
    facing.value = { ...at.value, ...Object.fromEntries(ids.map((id) => [id, was.get(id)!])) }
  }
  /** The places have changed and no card goes anywhere, but for those already on their way. */
  function placed() {
    facing.value = slideTo.size ? { ...at.value, ...facing.value } : at.value
  }
  /** Once the cards are where they go; now, when none is on its way. */
  function onceThere(f: () => void) {
    if (waiting) waiting.push(f)
    else f()
  }
  /** A card is taken by the hand: the others are at once where they were going, and nothing waits any more. */
  function handTakes() {
    stopView()
    if (waiting) waiting = []
    finishSlide()
  }
  onUnmounted(stopView) // after the canvas has told its view, which `endView` brings to its end
  return { slideTo, slideNodes, finishSlide, facing, seen, viewTo, stopView, endView, glideView, along, leaving, placed, onceThere, handTakes }
}
