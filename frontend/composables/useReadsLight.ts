// What the element chosen in a semantic model reads, shown on its canvas (components/semantic/SmCanvas.vue):
// its rows brought in sight, then a light from their tables up to the facts, once. What stays lit is the
// canvas' own drawing (semanticReads.ts says what); this is only the motion of a choice made by hand.
import { nextTick, onBeforeUnmount, shallowRef, watch, type Ref } from 'vue'
import { playWave, takeLight, type WaveEdge } from '~/composables/flowWave'
import { byHand } from '~/composables/lastPress'
import { sameSel, selectionIn, type SmModel, type SmSel } from '~/composables/semanticDesign'
import { readsWave, type SmReads } from '~/composables/semanticReads'

/** The rows are lit first, then the light leaves. */
const AFTER_MS = 120
/** The chosen things are in the accent already: a light of the same colour would not be seen on them. */
export const LIGHT = 'color-mix(in srgb, var(--accent) 25%, var(--text))'

export function useReadsLight(root: Ref<HTMLElement | null>, act: {
  model: () => SmModel
  selection: () => SmSel
  reads: () => SmReads | null
  edges: () => (WaveEdge & { table: string })[]
  /** Brings what is read in sight; done when the cards have scrolled there. */
  show: (reads: SmReads, smooth: boolean) => Promise<void>
  /** Once no card is on its way. */
  onceThere: (f: () => void) => void
}) {
  /** The choice was made with the pointer: its rows are lit one after the other. */
  const hand = shallowRef(false)
  let wave: ReturnType<typeof playWave> | null = null
  let timer: ReturnType<typeof setTimeout> | undefined
  let turn = 0
  let given = 0 // the choice whose light has given way to another's (a check that ends): its rows are brought in sight all the same
  let dragging = false

  /** The light goes out: what it runs along has moved. One about to leave still does. */
  function dim() {
    wave?.stop()
    wave = null
  }
  function stop() {
    turn++
    clearTimeout(timer)
    dim()
  }
  function giveWay() {
    given = turn
    clearTimeout(timer)
    dim()
  }
  watch(act.selection, async (sel, was) => {
    if (sameSel(sel, was)) return
    stop()
    const mine = turn
    // a new name for the same thing: what it reads has not changed
    const renamed = !!sel && was?.kind === sel.kind && !selectionIn(act.model(), was)
    const reads = act.reads()
    hand.value = byHand() && !dragging
    if (!reads || renamed) return
    if (hand.value && root.value) takeLight(root.value, giveWay)
    await nextTick()
    if (mine !== turn || dragging) return
    await act.show(reads, hand.value)
    if (mine !== turn || mine === given || !hand.value || !reads.joins.length) return
    timer = setTimeout(() => act.onceThere(() => {
      if (mine === turn && mine !== given && root.value && !document.hidden) wave = playWave(root.value, readsWave(reads, act.edges()), LIGHT)
    }), AFTER_MS)
  })
  onBeforeUnmount(stop)
  return {
    hand, dim, stop,
    /** A card is taken by its head, which chooses it too: that is no question about it. */
    drag: (on: boolean) => { dragging = on; if (on) stop() },
  }
}
