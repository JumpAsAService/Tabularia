// Where the lineage page's graph comes from: the whole graph, read once and cut here, or, past
// LINEAGE_LOCAL_MAX objects, one cut at a time asked to the gateway. The two keep their own state:
// what one says (its age, its refusal) is never said of what the other shows.
import { ref, shallowRef, computed, watch, type Ref } from 'vue'
import type { LineageGraph } from '~/composables/useApi'
import { lastSeen, readSeen } from '~/composables/lastSeen'
import { lineageSubgraph, LINEAGE_LOCAL_MAX, type LineageDirection } from '~/composables/lineageGraph'

/** Older than this, an action reads again behind what it shows. */
export const LINEAGE_STALE_MS = 30_000

type CutRequest = { type: any; id: number; direction: LineageDirection; depth: number }
type Kept = { graph: LineageGraph; at: number }
/** What is shown, with the view it answers: the two change together. */
type Source = { graph: LineageGraph; key: string }

export function useLineageReading(o: {
  read: (cut?: CutRequest) => Promise<LineageGraph>
  message: (error: unknown) => string
  centerType: Ref<string | null>
  centerId: Ref<number | null>
  center: Ref<string | null>
  direction: Ref<LineageDirection>
  depth: Ref<number>
  showingAll: Ref<boolean>
}) {
  const EMPTY: LineageGraph = { nodes: [], edges: [] }
  const asked = computed(() => !!o.center.value || o.showingAll.value)

  // ── the whole graph ──
  const full = shallowRef<LineageGraph | null>(null)
  const fullAt = ref(0)
  const fullError = ref('')
  const fullReading = ref(false)
  let run: Promise<void> | null = null
  function readFull(): Promise<void> {
    if (run) return run
    fullReading.value = true
    // through readSeen: an answer asked before a sign-out or a change is not remembered
    run = readSeen<Kept>('lineage', async () => {
      const at = Date.now() // as old as the question, not as the answer
      return { graph: await o.read(), at }
    })
      .then((kept) => {
        full.value = kept.graph
        fullAt.value = kept.at
        fullError.value = ''
      })
      .catch((e) => { fullError.value = o.message(e) })
      .finally(() => {
        fullReading.value = false
        run = null
      })
    return run
  }
  /** The first picture: what this tab read last. In the browser, once mounted. */
  function recall() {
    const kept = lastSeen<Kept>('lineage')
    if (!kept) return
    full.value = kept.graph
    fullAt.value = kept.at
  }

  // ── one cut at a time, for a graph too big to be kept here ──
  const remote = computed(() => !!o.center.value && (full.value?.nodes.length ?? 0) > LINEAGE_LOCAL_MAX)
  const wanted = computed(() => `${o.center.value}|${o.direction.value}|${o.depth.value}`)
  const cut = shallowRef<(Source & { at: number }) | null>(null)
  const cutError = ref('')
  const cutReading = ref(false)
  let seq = 0
  async function readCut() {
    const mine = ++seq
    cutError.value = ''
    if (!remote.value || !o.centerType.value || o.centerId.value == null) {
      cutReading.value = false
      // the whole graph is on screen: the last centre's cut is nobody's business any more
      if (!o.center.value) cut.value = null
      return
    }
    const key = wanted.value
    const at = Date.now()
    cutReading.value = true
    try {
      const graph = await o.read({ type: o.centerType.value, id: o.centerId.value, direction: o.direction.value, depth: o.depth.value })
      if (mine === seq) cut.value = { graph, key, at }
    } catch (e) {
      if (mine === seq) cutError.value = o.message(e)
    } finally {
      if (mine === seq) cutReading.value = false
    }
  }
  watch([remote, o.center, o.direction, o.depth], readCut)

  const source = computed<Source>((before) => {
    if (!asked.value) return { graph: EMPTY, key: '' }
    // until the gateway answers, what was there stays (and is marked: «behind»)
    if (remote.value) return cut.value ?? before ?? { graph: EMPTY, key: '' }
    const g = full.value
    if (!g) return { graph: EMPTY, key: '' }
    if (!o.center.value) return { graph: g, key: 'all' }
    return { graph: lineageSubgraph(g, o.center.value, o.direction.value, o.depth.value) ?? EMPTY, key: wanted.value }
  })
  /** What is on screen is not what was asked for: the answer is on its way, or was refused. */
  const behind = computed(() => remote.value && source.value.key !== wanted.value)
  const reading = computed(() => (remote.value ? cutReading.value : fullReading.value))
  const error = computed(() => (remote.value ? cutError.value : fullError.value))
  /** When what is on screen was read; 0 while it is not what was asked for. */
  const readAt = computed(() => (!remote.value ? fullAt.value : behind.value ? 0 : cut.value?.at ?? 0))
  const readAgain = () => (remote.value ? readCut() : readFull())

  watch([o.center, o.showingAll, o.direction, o.depth], () => {
    if (!asked.value) return
    const c = o.center.value
    // an object made since the last reading is read for
    if (!full.value || (c && !full.value.nodes.some((n) => n.id === c)) || Date.now() - fullAt.value > LINEAGE_STALE_MS) readFull()
  })
  /** Back on the tab: freshness and errors grow old. */
  function readIfOld() {
    if (asked.value && Date.now() - readAt.value > LINEAGE_STALE_MS) readAgain()
  }

  return { full, source, asked, remote, behind, reading, error, readAt, readAgain, readIfOld, recall }
}
