// What the lineage page brings forward on its map, in one place and in one order: what the pointer
// rests on, then what is kept pressed, then the chosen node's path (LineageMap's own). Esc takes
// away the pressed thing first, then the choice.
import { ref, shallowRef, computed, watch, nextTick, onBeforeUnmount, type Ref } from 'vue'
import type { LineageGraph, LineageNode } from '~/composables/useApi'
import { LINEAGE_LOCAL_MAX } from '~/composables/lineageGraph'
import { lineageCause, lineageFocusOf, lineageHealth, lineageItemKey, type LineageItem } from '~/composables/lineageFocus'

/** The pointer has to rest this long, and may leave for as long: on its way from one count to the
 *  next the map does not blink. */
export const LINEAGE_REST_MS = 80

/** What the map does when it is asked (components/LineageMap.vue). */
export interface LineageCamera {
  /** the camera goes where all of them are seen; true once it is there, false if it was stopped */
  goTo: (ids: string[], o?: { ms?: number; ifHidden?: boolean }) => Promise<boolean>
  /** the light that goes along what is in focus, and leaves its rings */
  light: (travel: boolean) => void
  /** whether all of them are in view now */
  holds: (ids: string[]) => boolean
  /** left to right and down, as one reads the map */
  inOrder: (ids: string[]) => string[]
  settled: () => Promise<boolean>
}

export function useLineageEvidence(o: {
  /** what the map draws, and the view it answers */
  shown: Ref<{ graph: LineageGraph; key: string }>
  full: Ref<LineageGraph | null>
  center: Ref<string | null>
  selected: Ref<LineageNode | null>
  camera: Ref<LineageCamera | null>
  /** the panel, if it is open, goes along with the steps */
  follow: (node: LineageNode) => void
}) {
  const graph = computed(() => o.shown.value.graph)
  const health = computed(() => lineageHealth(graph.value.nodes))

  /** Too many objects to be kept here: where old data begins is not known, and it is said. */
  const tooBig = computed(() => (o.full.value?.nodes.length ?? 0) > LINEAGE_LOCAL_MAX)
  const cause = computed(() => {
    const n = o.selected.value
    return n?.meta?.stale && o.full.value && !tooBig.value ? lineageCause(o.full.value, n.id) : null
  })

  const pointed = shallowRef<LineageItem | null>(null)
  const pressed = shallowRef<LineageItem | null>(null)
  /** the one of them one is at, and all of them in reading order */
  const now = ref<string | null>(null)
  const order = ref<string[]>([])
  const focusOf = (i: LineageItem | null) => i && lineageFocusOf(i, graph.value, o.center.value, cause.value, now.value)
  const focus = computed(() => {
    const over = pointed.value && lineageItemKey(pointed.value) !== lineageItemKey(pressed.value) ? focusOf(pointed.value) : null
    return over ?? focusOf(pressed.value)
  })

  let rest: ReturnType<typeof setTimeout> | undefined
  // What is let go may take buttons away, and another comes under a pointer that has not moved: the
  // browser says it has entered it. It is pointed at only once the pointer moves.
  let entered: { item: LineageItem | null; x?: number; y?: number } | null = null
  function stand() {
    if (!entered) document.addEventListener('pointermove', onMove, true)
    entered = { item: null }
  }
  function onMove(e: PointerEvent) {
    // some browsers say «moved» too, at the same place
    if (!entered || (entered.item && e.clientX === entered.x && e.clientY === entered.y)) return
    const { item } = entered
    walk()
    if (item) point(item, e)
  }
  function walk() {
    entered = null
    document.removeEventListener('pointermove', onMove, true)
  }
  /** The pointer came over something, or left (null). A finger does not rest: it presses. */
  function point(item: LineageItem | null, e?: PointerEvent) {
    clearTimeout(rest)
    if (e?.pointerType === 'touch') return
    if (entered) { entered = { item, x: e?.clientX, y: e?.clientY }; return }
    rest = setTimeout(() => { pointed.value = item }, LINEAGE_REST_MS)
  }
  function unpoint() {
    clearTimeout(rest)
    pointed.value = null
  }

  /** What the camera has to show of it. */
  function idsOf(item: LineageItem): string[] {
    if (item.kind === 'health') return health.value[item.of]
    return [...(focusOf(item)?.nodes ?? [])]
  }
  /** Presses it, or takes it away. Resolves once the map has shown it. */
  async function press(item: LineageItem) {
    if (lineageItemKey(item) === lineageItemKey(pressed.value)) return release()
    now.value = null
    pressed.value = item
    unpoint()
    const ids = idsOf(item)
    order.value = item.kind === 'health' ? o.camera.value?.inOrder(ids) ?? ids : []
    const there = await o.camera.value?.goTo(ids, { ifHidden: item.kind === 'cause' })
    // the camera first, then the light: what is out of sight may not even be drawn
    if (pressed.value === item && item.kind === 'cause') o.camera.value?.light(!!there)
  }
  function release() {
    unpoint()
    if (pressed.value) stand()
    pressed.value = null
    now.value = null
  }
  /** To the next of them, or the one before; from «all of them», to the first or the last. */
  function step(by: 1 | -1): LineageNode | null {
    if (pressed.value?.kind !== 'health' || !order.value.length) return null
    const at = now.value ? order.value.indexOf(now.value) : -1
    const n = order.value.length
    const id = order.value[at < 0 ? (by > 0 ? 0 : n - 1) : (at + by + n) % n]!
    now.value = id
    const node = graph.value.nodes.find((x) => x.id === id) ?? null
    if (node && o.selected.value) o.follow(node)
    o.camera.value?.goTo([id], { ms: 260 })
    return node
  }
  const place = computed(() => ({ at: now.value ? order.value.indexOf(now.value) + 1 : 0, of: order.value.length }))

  // a node chosen on the map: one of the pressed ones is where one is now, any other is a new question
  watch(() => o.selected.value?.id ?? null, (id) => {
    const p = pressed.value
    if (!p) return
    if (p.kind === 'cause') { if (id !== p.of) release() }
    else if (id && p.kind === 'health' && order.value.includes(id)) now.value = id
    else if (id) release()
  }, { flush: 'sync' })
  // another centre is another question too; where old data comes from goes on being asked
  watch(o.center, () => { if (pressed.value && pressed.value.kind !== 'cause') release() }, { flush: 'sync' })

  // the map is another: what is pressed is read from it again, and what it no longer holds is let go
  watch(() => o.shown.value, async (is, was) => {
    const p = pressed.value
    if (!p) return
    if (!focusOf(p)) return release()
    if (p.kind === 'health') {
      await nextTick()
      order.value = o.camera.value?.inOrder(health.value[p.of]) ?? health.value[p.of]
      if (now.value && !order.value.includes(now.value)) now.value = null
    } else if (p.kind === 'cause' && is.key !== was.key) {
      const there = await o.camera.value?.settled()
      if (pressed.value === p) o.camera.value?.light(!!there)
    }
  }, { flush: 'post' })

  onBeforeUnmount(() => { clearTimeout(rest); if (entered) walk() })
  /** The kinds of edges there are to show. */
  const kinds = computed(() => new Set<string>(graph.value.edges.map((e) => e.kind)))
  return { health, cause, tooBig, focus, pressed, place, kinds, point, unpoint, press, release, step }
}
