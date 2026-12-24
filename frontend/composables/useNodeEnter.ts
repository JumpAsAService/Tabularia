// Into a node and back. A double click brings the node near, the others stand back, and one writes in its first field
// at once, while the view is still on its way; Esc, from the field or from the canvas, gives back the view there was
// and the focus to the node. From the keyboard Enter on the chosen node goes to the field, and moves the view (without
// an animation) only when the node is out of sight.
//
// The view there was is kept through one node and the next, and through a pan or a zoom by hand; choosing something
// else, or an empty click, stays where one is: nothing to give back any more.
import { computed, nextTick, onBeforeUnmount, shallowRef, watch, type Ref } from 'vue'
import type { VueFlowStore } from '@vue-flow/core'
import { nearZoom, viewOn, viewsApart, type CameraView } from '~/composables/canvasCamera'
import { firstField } from '~/composables/firstField'
import { focusNodeOf } from '~/composables/nodeKeys'
import type { CanvasCamera } from '~/composables/useCanvasCamera'

export const ENTER_MS = 320
export const LEAVE_MS = 260
/** The zoom a node is worked on at; nearer stays nearer. */
const NEAR = 1.1
/** For how long a form still loading may take the focus. */
const FIELD_WAIT_MS = 1500

/** Off at once and soft at the end: it answers a hand. */
const easeOut = (t: number) => 1 - (1 - t) ** 4

export function useNodeEnter(flow: VueFlowStore, root: Ref<HTMLElement | null>, camera: CanvasCamera, act: {
  selected: Ref<string | null>
  /** the panel is on this node, and shows it */
  open: (id: string) => void
  panel: () => HTMLElement | null
}) {
  /** `back`: the view to give back. Null when it was not moved: only the focus goes back. `quick`: from the keyboard, nothing is animated. */
  const entered = shallowRef<{ id: string; back: CameraView | null; quick: boolean } | null>(null)
  let asked = 0
  /** Where one was when the last node was left for another, and the view from before it: a double click on the next one chooses it
      first, and that is no reason to forget the way back. */
  let left: { at: CameraView; back: CameraView } | null = null

  const same = (a: CameraView, b: CameraView) => a.x === b.x && a.y === b.y && a.zoom === b.zoom
  /** The view to give back at the end: this one, or the one from before the node one comes from, if the view is still there. */
  const backFrom = (now: CameraView): CameraView => entered.value?.back ?? (left && same(left.at, now) ? left.back : { ...now })

  function stand(id: string | null) {
    const el = root.value
    if (!el) return
    for (const n of el.querySelectorAll<HTMLElement>('[data-enter-in]')) delete n.dataset.enterIn
    if (!id) { delete el.dataset.enter; return }
    el.dataset.enter = ''
    // the body of a loop is the loop's
    for (const n of flow.getNodes.value) if (n.id === id || n.parentNode === id) { const at = el.querySelector<HTMLElement>(`.vue-flow__node[data-id="${CSS.escape(n.id)}"]`); if (at) at.dataset.enterIn = '' }
  }

  /** A note is written where it is: its double click is its own. */
  const takes = (n: { type?: string } | undefined) => !!n && n.type !== 'comment'

  /** With the mouse: near, alone, and in its first field. */
  function enter(id: string) {
    const box = camera.boxOf(id)
    if (!box) return
    const now = flow.getViewport()
    const pane = flow.dimensions.value
    entered.value = { id, back: backFrom(now), quick: false }
    camera.stay() // a run that was followed goes on without the view
    void camera.goTo(viewOn(box, pane, nearZoom(box, pane, now.zoom, NEAR)), ENTER_MS, easeOut)
    stand(id)
    write(id)
  }
  /** From the keyboard: into the field, and the view only if the node is not in it. */
  function enterByKey(id: string) {
    const box = camera.boxOf(id)
    if (!box) return
    camera.stay()
    const now = flow.getViewport()
    const out = !camera.seen(box)
    entered.value = { id, back: out || entered.value?.back ? backFrom(now) : null, quick: true }
    if (out) void camera.goTo(viewOn(box, flow.dimensions.value, now.zoom), 0)
    write(id)
  }

  /** The focus to the first field of its panel: at once, or as soon as the form is there and if nobody has gone elsewhere meanwhile. */
  function write(id: string) {
    act.open(id)
    const turn = ++asked
    const until = performance.now() + FIELD_WAIT_MS
    let held: Element | null | undefined
    const go = () => {
      if (turn !== asked || entered.value?.id !== id) return
      const at = document.activeElement
      held ??= at
      if (at !== held && at !== document.body) return
      const { field, coming } = firstField(act.panel())
      if ((!field || coming) && performance.now() < until) { setTimeout(go, 60); return }
      // Firefox and Chrome would not draw the ring round a list's button after a click elsewhere: here it says where one writes
      field?.focus({ focusVisible: true } as FocusOptions)
    }
    void nextTick(go)
  }

  /** Back to the view there was, and the focus to the node. */
  function leave() {
    const was = entered.value
    if (!was) return
    forget()
    left = null
    camera.stay()
    if (was.back) void camera.goTo(was.back, was.quick ? 0 : LEAVE_MS, easeOut)
    if (root.value && flow.findNode(was.id)) focusNodeOf(root.value, was.id)
  }
  function forget() {
    asked++
    entered.value = null
    stand(null)
  }
  /** An Esc nobody took: from a field of the panel, from the canvas, the table under it or from nowhere. Whether it was for here. */
  function escape(e: KeyboardEvent, busy: boolean): boolean {
    if (!entered.value || e.defaultPrevented || e.isComposing) return false
    const el = document.activeElement as HTMLElement | null
    if (el?.closest('.nokey, [role="dialog"], [role="menu"], [aria-expanded="true"]')) return false
    const inPanel = !!el && !!act.panel()?.contains(el)
    const onCanvas = !el || el === document.body || !!el.closest('.canvas, .grid') // where Esc also stops a preview: that one first
    if (!inPanel && !(onCanvas && !busy)) return false
    e.preventDefault()
    leave()
    return true
  }

  /** Enter on the node that is chosen and has the focus. Whether it was that. */
  function key(e: KeyboardEvent): boolean {
    const el = e.target as HTMLElement | null
    const id = el?.classList.contains('vue-flow__node') ? el.dataset.id : undefined
    if (e.key !== 'Enter' || e.ctrlKey || e.metaKey || e.altKey || e.shiftKey || e.repeat || !id || id !== act.selected.value || !takes(flow.findNode(id))) return false
    e.preventDefault()
    e.stopPropagation() // Vue Flow would choose it once more
    enterByKey(id)
    return true
  }
  flow.onNodeDoubleClick(({ node, event }) => {
    // what is in the node and does something of its own keeps its double click
    if (takes(node) && !(event.target as HTMLElement | null)?.closest('button, a, input, textarea, select, [contenteditable="true"], .nodrag, .vue-flow__handle')) enter(node.id)
  })

  // what else is chosen, a node taken away, an undo: one is no longer in there
  watch([act.selected, () => !!entered.value && !flow.findNode(entered.value.id)], ([id, gone]) => {
    const was = entered.value
    if (!was || !(gone || id !== was.id)) return
    forget()
    if (was.back) left = { at: { ...flow.getViewport() }, back: was.back }
  })
  /** There is a view to go back to: the one now is another. */
  const away = computed(() => {
    const back = entered.value?.back
    if (!back) return false
    const now = flow.viewport.value
    return Math.abs(now.zoom - back.zoom) > 0.02 || viewsApart(now, back, flow.dimensions.value) > 0.02
  })
  // looking around by hand: the others are looked at too
  flow.onMoveStart(() => { if (entered.value) stand(null) })
  onBeforeUnmount(forget)

  return { entered, away, leave, escape, key }
}
export type NodeEnter = ReturnType<typeof useNodeEnter>
