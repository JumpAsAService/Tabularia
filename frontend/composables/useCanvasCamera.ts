// The one that moves the view of the canvas by itself: it follows a run from step to step when the
// person asks, and stops the moment a hand is on the canvas. It never starts by itself, and what is
// in sight already does not move it.
//
// The way is Vue Flow's own (d3): a wheel or a drag takes it over from where it is. A press on a node
// does not reach d3, and the node would slip from under the hand: it is stopped here (`handOn`).
import { onBeforeUnmount, onMounted, ref, type Ref } from 'vue'
import type { VueFlowStore } from '@vue-flow/core'
import { boxInView, followMs, stripFoot, viewOn, viewsApart, type CameraBox, type CameraView } from '~/composables/canvasCamera'
import { reducedMotion } from '~/composables/useNodeSlide'

/** Leaves gently and lands gently: one watches it go. */
const easeInOut = (t: number) => (t < 0.5 ? 4 * t ** 3 : 1 - (-2 * t + 2) ** 3 / 2)

export function useCanvasCamera(flow: VueFlowStore, root: Ref<HTMLElement | null>) {
  /** The person asked to be taken along, and has not touched the canvas since. */
  const following = ref(false)

  const boxOf = (id: string): CameraBox | null => {
    const n = flow.findNode(id)
    return n?.dimensions.width ? { x: n.computedPosition.x, y: n.computedPosition.y, width: n.dimensions.width, height: n.dimensions.height } : null
  }
  const seen = (box: CameraBox) => boxInView(box, flow.viewport.value, flow.dimensions.value)

  /** Every move of the view by itself goes through here. A straight way when it is near: no zoom out and in to cross half a screen. */
  function goTo(view: CameraView, ms: number, ease: (t: number) => number = easeInOut) {
    const near = view.zoom === flow.getViewport().zoom && viewsApart(flow.getViewport(), view, flow.dimensions.value) < 1.2
    return flow.setViewport(view, { duration: reducedMotion() ? 0 : ms, ease, interpolate: near ? 'linear' : 'smooth' })
  }

  /** To a step of the run, when it is not in sight: a little left of the middle, where the next one shows too. */
  function show(id: string) {
    const box = boxOf(id)
    const { width, height } = flow.dimensions.value
    if (!box || boxInView(box, flow.viewport.value, { width, height: height - stripFoot({ width, height }) })) return
    const view = viewOn(box, { width, height }, flow.getViewport().zoom, { x: 0.4, y: 0.46 })
    void goTo(view, followMs(viewsApart(flow.getViewport(), view, { width, height })))
  }
  function follow(id: string | null) {
    following.value = true
    if (id) show(id)
  }

  /** The view stays where it is, a move on its way too: something is in the person's hand, or has just opened over the canvas at a point of it. */
  function stay() {
    following.value = false
    flow.d3Selection.value?.interrupt()
  }
  function handOn(e: Event) {
    if ((e.target as Element | null)?.closest?.('[data-camera]')) return // what asks the camera something
    stay()
  }
  onMounted(() => {
    root.value?.addEventListener('pointerdown', handOn, { capture: true, passive: true })
    root.value?.addEventListener('wheel', handOn, { capture: true, passive: true })
    root.value?.addEventListener('dragenter', handOn, { capture: true, passive: true }) // a step of the palette, a file: no press here
  })
  onBeforeUnmount(() => {
    root.value?.removeEventListener('pointerdown', handOn, { capture: true })
    root.value?.removeEventListener('wheel', handOn, { capture: true })
    root.value?.removeEventListener('dragenter', handOn, { capture: true })
  })

  return { following, boxOf, seen, goTo, show, follow, stay }
}
export type CanvasCamera = ReturnType<typeof useCanvasCamera>
