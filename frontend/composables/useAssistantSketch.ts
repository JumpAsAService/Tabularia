// The assistant at work, on the canvas: what it is trying is drawn over the nodes as its calls come
// (composables/assistantDraft.ts), and when the turn is applied the drawing becomes the nodes, in the
// place where it already is. Drawn by components/ui/AssistantSketch.vue.
//
// Nothing is written on Vue Flow's nodes nor in the flow. What will go is said on the elements, in
// `data-ask` (as `data-run` in useRunSteps.ts); all the rest is drawn over them.
import { computed, nextTick, onBeforeUnmount, ref, shallowRef, watch, type Ref } from 'vue'
import type { VueFlowStore } from '@vue-flow/core'
import { assistantDraft, readCanvas, type AssistantDraft, type DraftCall, type Sketch } from '~/composables/assistantDraft'
import type { CameraBox } from '~/composables/canvasCamera'
import { reducedMotion } from '~/composables/useNodeSlide'

/** A turn of the assistant, as the panel keeps it: read while it changes. */
export interface AssistantTurn {
  /** the canvas it was asked about */
  sent?: string
  steps: DraftCall[]
  streaming: boolean
  outcome?: 'applied' | 'pending' | 'discarded' | 'none'
}

/** A drawing becomes a node in this long, and the next one starts a moment later: one gesture, not a queue. */
const LAND_MS = 180
const LAND_STEP_MS = 45
const LAND_SPREAD_MS = 270
/** Several calls at once: their nodes come one after the other. */
const TOGETHER_MS = 70

export function useAssistantSketch(flow: VueFlowStore, root: Ref<HTMLElement | null>, act: {
  /** something else already says that this node is at work: that sign wins */
  busy: (id: string) => boolean
  slide: (moves: { id: string; x: number; y: number }[]) => void
}) {
  const turn = shallowRef<AssistantTurn | null>(null)
  const sent = computed(() => readCanvas(turn.value?.sent ?? ''))
  /** While it works, and while the person chooses between its version and theirs. */
  const draft = computed<AssistantDraft | null>(() => {
    const now = turn.value
    return now && (now.outcome === 'pending' || (now.streaming && !now.outcome)) ? assistantDraft(sent.value, now.steps) : null
  })
  const working = computed(() => !!draft.value && !!turn.value?.streaming)
  /** The turn is applied: what was drawn, on its way to being the nodes. `on`: they are there, it lets go. */
  const landing = shallowRef<{ draft: AssistantDraft; late: Map<string, number>; on: boolean } | null>(null)
  const drawn = computed(() => landing.value?.draft ?? draft.value)

  /** A line of the assistant's list is pointed at: its node, on the canvas or only drawn. */
  const pointed = ref<string | null>(null)

  /** A turn starts; null: its conversation is closed, or gives way to another. */
  function follow(next: AssistantTurn | null) {
    settle()
    late.clear()
    pointed.value = null
    turn.value = next
  }

  // ── where things are ──
  const sizes = shallowRef(new Map<string, { width: number; height: number }>())
  const sketchOf = (id: string) => drawn.value?.sketches.find((s) => s.id === id && !s.broken)
  function boxOf(id: string): CameraBox | null {
    const s = sketchOf(id)
    if (s) return { ...placeOf(s), ...(sizes.value.get(s.key) ?? { width: 170, height: 68 }) }
    const n = flow.findNode(id)
    return n?.dimensions.width ? { x: n.computedPosition.x, y: n.computedPosition.y, width: n.dimensions.width, height: n.dimensions.height } : null
  }
  /** Once it is a node it goes where that goes. */
  function placeOf(s: Sketch) {
    const n = landing.value ? flow.findNode(s.id) : undefined
    return n ? { x: n.position.x, y: n.position.y } : { x: s.x, y: s.y }
  }

  // ── several at once ──
  const late = new Map<string, number>()
  let lastNew = -Infinity
  let together = 0
  /** How long after the others that came with it this one is drawn. */
  function lateOf(key: string): number {
    const known = late.get(key)
    if (known !== undefined) return known
    const now = performance.now()
    together = now - lastNew < 60 ? together + 1 : 0
    lastNew = now
    late.set(key, together * TOGETHER_MS)
    return together * TOGETHER_MS
  }

  // ── on the canvas' own elements ──
  const cardOf = (id: string) => root.value?.querySelector<HTMLElement>(`.vue-flow__node[data-id="${CSS.escape(id)}"] :is(.node, .foreach-box)`)
  function mark(of: string, ids: ReadonlySet<string> | undefined, as: string, covered: ReadonlySet<string> | undefined) {
    for (const el of root.value?.querySelectorAll<HTMLElement>(`${of}[data-ask]`) ?? []) if (!ids?.has(el.dataset.id ?? '')) delete el.dataset.ask
    for (const id of ids ?? []) {
      const el = root.value?.querySelector<HTMLElement>(`${of}[data-id="${CSS.escape(id)}"]`)
      const now = covered?.has(id) ? 'covered' : as
      if (el && el.dataset.ask !== now) el.dataset.ask = now
    }
  }
  const shaken = new Set<string>()
  watch(draft, (now) => void nextTick(() => {
    mark('.vue-flow__node', now?.gone, 'gone', now?.covered)
    mark('.vue-flow__edge', now?.cut, 'cut', now?.covered)
    if (!now) return shaken.clear()
    for (const [id, beat] of now.beats) {
      if (beat.state !== 'error' || shaken.has(beat.call)) continue
      shaken.add(beat.call)
      if (!reducedMotion()) cardOf(id)?.animate(SHAKE, { duration: 300, easing: 'ease-out' })
    }
  }))

  // ── the drawing becomes the nodes ──
  let cards: Animation[] = []
  let frame = 0
  let bye: ReturnType<typeof setTimeout> | undefined
  let seen: MutationObserver | undefined
  /** Now: what is left of a landing is over, the nodes are whole. */
  function settle() {
    cancelAnimationFrame(frame)
    clearTimeout(bye)
    seen?.disconnect()
    for (const a of cards) a.finish()
    cards = []
    landing.value = null
  }
  /**
   * Called right after the assistant's canvas has taken the place of this one. The nodes that were
   * drawn take the drawing's place, first to last; the others are for who calls. `ms`: how long it takes.
   */
  function land(added: string[]): { ids: Set<string>; ms: number } {
    const from = draft.value
    settle()
    turn.value = null
    const mine = from?.sketches.filter((s) => !s.broken && added.includes(s.id)) ?? []
    if (!from || !mine.length || !root.value || document.hidden || reducedMotion()) return { ids: new Set(mine.map((s) => s.id)), ms: 0 }
    const step = Math.min(LAND_STEP_MS, LAND_SPREAD_MS / mine.length)
    const wait = new Map(mine.map((s, i) => [s.id, i * step]))
    // the place was worked out here with the server's rule: were it another, the node goes there from this one
    const moves: { id: string; x: number; y: number }[] = []
    for (const s of mine) {
      const n = flow.findNode(s.id)
      if (!n || (Math.abs(n.position.x - s.x) < 0.5 && Math.abs(n.position.y - s.y) < 0.5)) continue
      moves.push({ id: s.id, x: n.position.x, y: n.position.y })
      n.position = { x: s.x, y: s.y }
    }
    if (moves.length) act.slide(moves)
    landing.value = {
      draft: { ...from, sketches: mine, links: from.links.filter((l) => l.state !== 'broken'), beats: new Map(), changed: new Set(), warned: new Set(), gone: new Set(), cut: new Set(), covered: new Set(), at: null },
      late: wait, on: false,
    }
    // each card is held as it is drawn, before it has been seen, and let go once Vue Flow has measured them all
    const missing = new Set(mine.map((s) => s.id))
    const take = () => {
      for (const id of missing) {
        const card = cardOf(id)
        if (!card) continue
        missing.delete(id)
        const a = card.animate([{ opacity: 0 }, { opacity: 1 }], { duration: LAND_MS * 0.7, delay: wait.get(id), easing: 'ease-out', fill: 'backwards' })
        a.pause()
        cards.push(a)
      }
      if (!missing.size) seen?.disconnect()
    }
    seen = new MutationObserver(take)
    seen.observe(root.value, { childList: true, subtree: true })
    let frames = 30
    const go = () => {
      const ready = !missing.size && mine.every((s) => (flow.findNode(s.id)?.dimensions.width ?? 0) > 0)
      if (!ready && frames-- > 0) { frame = requestAnimationFrame(go); return }
      for (const a of cards) a.play()
      landing.value = { ...landing.value!, on: true }
      bye = setTimeout(settle, (mine.length - 1) * step + LAND_MS + 60)
    }
    frame = requestAnimationFrame(go)
    return { ids: new Set(mine.map((s) => s.id)), ms: (mine.length - 1) * step + LAND_MS }
  }
  onBeforeUnmount(settle)

  return { drawn, landing, working, pointed, sizes, follow, land, lateOf, boxOf, placeOf, sketchOf, busy: act.busy }
}
export type AssistantOnCanvas = ReturnType<typeof useAssistantSketch>

const SHAKE = [0, -5, 4, -3, 2, 0].map((x) => ({ translate: `${x}px 0` }))
