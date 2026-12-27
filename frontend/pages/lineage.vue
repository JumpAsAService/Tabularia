<script setup lang="ts">
// Lineage tab: the provenance/impact graph among flows, datasources, connections,
// external destinations, saved scripts, SQL scripts, notebooks, flow groups, data APIs and semantic models. One chooses an object to centre on (or sees everything);
// nothing loads until the user searches an object and applies it, or asks for the
// whole graph: with many objects the whole graph is the heavy case, not the start.
// The graph shows upstream (where the data comes from) and downstream (who breaks if I
// touch it). The whole graph is read once and cut in the browser (composables/lineageGraph.ts),
// and drawn as a map (components/LineageMap.vue).
import { ref, shallowRef, computed, watch, nextTick, onMounted, onBeforeUnmount } from 'vue'
import {
  Share2, Workflow, Database, Plug, CloudUpload, HardDriveDownload, Search,
  AlertTriangle, Clock, ExternalLink, X, Crosshair, Server, FileCode2, DatabaseSearch, NotebookPen, Rows3,
  Container as ContainerIcon, Mail, Braces, RadioReceiver, Cuboid, RefreshCw, ArrowLeft,
} from 'lucide-vue-next'
import { useApi, errMessage, type LineageGraph, type LineageNode } from '~/composables/useApi'
import { useSearch, type SearchHit } from '~/composables/useSearch'
import { useFolderPaths } from '~/composables/useFolderPaths'
import { useI18n } from 'vue-i18n'
import { useFormat } from '~/composables/useFormat'
import { useLineageReading } from '~/composables/lineageReading'
import { lineageSubgraph, lineageImpact, LINEAGE_LOCAL_MAX, type LineageView } from '~/composables/lineageGraph'
import { useLineageEvidence, type LineageCamera } from '~/composables/lineageEvidence'
import { lineageHops, type LineageItem } from '~/composables/lineageFocus'
import { byHand } from '~/composables/lastPress'

definePageMeta({ layout: 'shell', fluid: true })

const api = useApi()
const searchApi = useSearch()
const folderPaths = useFolderPaths()
const { t } = useI18n()
const fmtx = useFormat()

// selection: central object + walking parameters
type CenterType = 'flow' | 'datasource' | 'connection' | 'script' | 'sql' | 'notebook' | 'group' | 'dataapi' | 'semantic'
const centerType = ref<CenterType | null>(null)
const centerId = ref<number | null>(null)
const direction = ref<'both' | 'upstream' | 'downstream'>('both')
const depth = ref(3)
const q = ref('') // search in the picker
const selected = ref<LineageNode | null>(null) // node open in the detail panel

// filters by node kind (all on by default)
const ALL_TYPES = [
  'flow', 'datasource', 'connection', 'script', 'sql_script', 'notebook', 'flow_group', 'data_api', 'stream_consumer', 'semantic_model', 'container',
  'db_sink', 's3_sink', 'sftp_sink', 'email_sink',
] as const
const enabledTypes = ref<Set<string>>(new Set(ALL_TYPES))
function toggleType(t: string) {
  const s = new Set(enabledTypes.value)
  s.has(t) ? s.delete(t) : s.add(t)
  enabledTypes.value = s
}

// ── labels/colours by node kind and edge kind ─────────────────────────
const NODE_META = computed<Record<string, { label: string; icon: any; color: string }>>(() => ({
  flow: { label: t('lineage.nodeFlow'), icon: Workflow, color: '#4f8cff' },
  datasource: { label: t('lineage.nodeDatasource'), icon: Database, color: '#6ee7b7' },
  connection: { label: t('lineage.nodeConnection'), icon: Plug, color: '#a78bfa' },
  script: { label: t('lineage.nodeScript'), icon: FileCode2, color: '#34d399' },
  sql_script: { label: t('lineage.nodeSqlScript'), icon: DatabaseSearch, color: '#2dd4bf' },
  notebook: { label: t('lineage.nodeNotebook'), icon: NotebookPen, color: '#fb923c' },
  flow_group: { label: t('lineage.nodeFlowGroup'), icon: Rows3, color: '#818cf8' },
  data_api: { label: t('lineage.nodeDataApi'), icon: Braces, color: '#e879f9' },
  stream_consumer: { label: t('lineage.nodeStreamConsumer'), icon: RadioReceiver, color: '#22d3ee' },
  semantic_model: { label: t('lineage.nodeSemanticModel'), icon: Cuboid, color: '#8b5cf6' },
  container: { label: t('lineage.nodeContainer'), icon: ContainerIcon, color: '#94a3b8' },
  db_sink: { label: t('lineage.nodeDbSink'), icon: HardDriveDownload, color: '#fbbf24' },
  s3_sink: { label: t('lineage.nodeS3Sink'), icon: CloudUpload, color: '#38bdf8' },
  sftp_sink: { label: t('sftp.lineageNode'), icon: Server, color: '#f472b6' },
  email_sink: { label: t('lineage.nodeEmail'), icon: Mail, color: '#f87171' },
}))
const EDGE_META = computed<Record<string, { label: string; color: string; dashed?: boolean }>>(() => ({
  read: { label: t('lineage.edgeRead'), color: '#4f8cff' },
  publish: { label: t('lineage.edgePublish'), color: '#6ee7b7' },
  ingest: { label: t('lineage.edgeIngest'), color: '#a78bfa' },
  write: { label: t('lineage.edgeWrite'), color: '#fbbf24' },
  refresh: { label: t('lineage.edgeRefresh'), color: '#8b93a7', dashed: true },
  orchestrate: { label: t('lineage.edgeOrchestrate'), color: '#c084fc', dashed: true },
}))

// ── picker: search the catalog, choose, then Apply ───────────────────────────
// the search's kinds (useSearch) → the centre's type; the node types they are drawn as
const CENTER_OF_KIND: Record<string, CenterType> = {
  flow: 'flow', datasource: 'datasource', connection: 'connection', script: 'script', sql: 'sql', notebook: 'notebook', group: 'group',
  dataapi: 'dataapi', semantic_model: 'semantic',
}
const NODE_TYPE_OF_KIND: Record<string, string> = { sql: 'sql_script', group: 'flow_group', dataapi: 'data_api', semantic_model: 'semantic_model' }
const NODE_PREFIX: Record<CenterType, string> = {
  flow: 'flow', datasource: 'ds', connection: 'conn', script: 'script', sql: 'sql', notebook: 'notebook', group: 'group',
  dataapi: 'dataapi', semantic: 'semantic',
}
const hits = ref<SearchHit[]>([])
const searching = ref(false)
const chosen = ref<{ type: CenterType; id: number } | null>(null)
const showingAll = ref(false)
let searchTimer: ReturnType<typeof setTimeout> | null = null
let searchSeq = 0

watch(q, (text) => {
  if (searchTimer) clearTimeout(searchTimer)
  if (!text.trim()) {
    searchSeq++
    hits.value = []
    searching.value = false
    return
  }
  searchTimer = setTimeout(runSearch, 250)
})
async function runSearch() {
  const seq = ++searchSeq
  searching.value = true
  try {
    const res = await searchApi.query(q.value.trim(), { limit: 100 })
    if (seq === searchSeq) hits.value = res.items.filter((h) => h.kind in CENTER_OF_KIND)
  } catch {
    if (seq === searchSeq) hits.value = []
  } finally {
    if (seq === searchSeq) searching.value = false
  }
}
function choose(h: SearchHit) {
  chosen.value = { type: CENTER_OF_KIND[h.kind]!, id: h.id }
}
const isChosen = (h: SearchHit) => chosen.value?.type === CENTER_OF_KIND[h.kind] && chosen.value?.id === h.id
function apply() {
  if (!chosen.value) return
  showingAll.value = false
  selected.value = null
  trail.value = []
  restore.value = null
  centerType.value = chosen.value.type
  centerId.value = chosen.value.id
}
const hitType = (h: SearchHit) =>
  h.kind === 'flow' ? t('lineage.typeFlow') : h.kind === 'datasource' ? t('lineage.typeDatasource')
    : h.kind === 'connection' ? t('lineage.typeConnection')
      : NODE_META.value[NODE_TYPE_OF_KIND[h.kind] ?? h.kind]?.label ?? h.kind

const centerNodeId = computed(() =>
  centerType.value && centerId.value != null ? `${NODE_PREFIX[centerType.value]}:${centerId.value}` : null,
)

// ── "upstream / downstream" lists relative to the centre (from the graph shown) ─────────
function neighbors(dir: 'up' | 'down'): LineageNode[] {
  const c = centerNodeId.value
  if (!c) return []
  const ids = new Set<string>()
  for (const e of graph.value.edges) {
    if (dir === 'up' && e.target === c) ids.add(e.source)
    if (dir === 'down' && e.source === c) ids.add(e.target)
  }
  return graph.value.nodes.filter((n) => ids.has(n.id))
}
const upstream = computed(() => neighbors('up'))
const downstream = computed(() => neighbors('down'))

// ── nodes/edges really shown (after the kind filters) ──────────────
const shownNodes = computed(() => graph.value.nodes.filter((n) => enabledTypes.value.has(n.type)))
const shownEdges = computed(() => {
  const ids = new Set(shownNodes.value.map((n) => n.id))
  return graph.value.edges.filter((e) => ids.has(e.source) && ids.has(e.target))
})

/** The graph as drawn, after the kind filters, and the view it is for. */
const shown = computed(() => ({
  graph: { nodes: shownNodes.value, edges: shownEdges.value },
  key: `${source.value.key}|${[...enabledTypes.value].sort().join()}`,
  view: restore.value,
  refit: refit.value,
}))
/** The view to land on again (the way back to the whole graph), and a count of «show it all again». */
const restore = shallowRef<LineageView | null>(null)
const refit = ref(0)
const folderName = (folder: number) => folderPaths.pathOf(folder)?.split(' › ').pop()


// ── the graph (composables/lineageReading.ts) ──
// What is shown answers at once, from the last reading; how old it is, is said on the canvas.
const { full, source, asked, remote, behind, reading, error: readError, readAt, readAgain, readIfOld, recall } = useLineageReading({
  read: (cut) => api.lineage(cut),
  message: errMessage,
  centerType, centerId, center: centerNodeId, direction, depth, showingAll,
})
const graph = computed(() => source.value.graph)
const loading = computed(() => asked.value && reading.value && !graph.value.nodes.length)
const error = computed(() => {
  if (!asked.value || loading.value) return ''
  if ((!graph.value.nodes.length || behind.value) && readError.value) return readError.value
  // picked from the search, and not in the graph even read again
  if (full.value && centerNodeId.value && !remote.value && !graph.value.nodes.length) return t('lineageMap.notFound')
  return ''
})
const onVisible = () => { if (!document.hidden) readIfOld() }
onMounted(() => {
  recall()
  document.addEventListener('visibilitychange', onVisible)
})
onBeforeUnmount(() => document.removeEventListener('visibilitychange', onVisible))

// ── moving the centre, and going back ──
const map = ref<(LineageCamera & { viewNow: () => LineageView; focusNode: (id: string) => boolean }) | null>(null)
const readButton = ref<HTMLButtonElement | null>(null)
/** A step back: an object, or (type null) the whole graph as it was looked at. */
type Step = ({ type: CenterType; id: number; label: string } | { type: null; view?: LineageView }) & { set?: () => void }
const trail = ref<Step[]>([])
const stepName = (s: Step) => (s.type ? s.label : t('lineage.wholeGraph'))
function pick(n: LineageNode) {
  const prefix = n.id.split(':')[0]
  const type = (Object.keys(NODE_PREFIX) as CenterType[]).find((k) => NODE_PREFIX[k] === prefix)
  if (!type || n.id === centerNodeId.value) return
  const from: Step | null = centerType.value && centerId.value != null
    ? { type: centerType.value, id: centerId.value, label: centerLabel.value ?? '' }
    : showingAll.value ? { type: null, view: map.value?.viewNow() } : null
  if (from) trail.value = [...trail.value.slice(-19), from]
  restore.value = null
  showingAll.value = false
  centerType.value = type
  centerId.value = Number(n.id.split(':')[1])
}
async function goBack(e: MouseEvent) {
  const last = trail.value.pop()
  if (!last) return
  selected.value = null
  last.set?.()
  restore.value = last.type ? null : last.view ?? null
  showingAll.value = !last.type
  centerType.value = last.type
  centerId.value = last.type ? last.id : null
  // from the keyboard, when the button leaves with the last step, the focus goes to the centre
  if (e.detail || trail.value.length) return
  await nextTick()
  await nextTick()
  if (!centerNodeId.value || !map.value?.focusNode(centerNodeId.value)) readButton.value?.focus()
}
function showAll() {
  const again = showingAll.value
  centerType.value = null
  centerId.value = null
  selected.value = null
  trail.value = []
  restore.value = null
  showingAll.value = true
  if (again) {
    refit.value++
    readAgain()
  }
}

// ── the panel ──
const detail = ref<HTMLElement | null>(null)
let openedAt = 0
/** A motion is for the pointer: after a key the panel is there, or gone, at once. */
const panelMoves = ref(false)
/** What opened the panel from beside the map: the focus goes back there. */
let opener: HTMLElement | null = null
async function onSelect(n: LineageNode, byKey: boolean, from: HTMLElement | null = null) {
  opener = from
  panelMoves.value = !byKey
  selected.value = n
  openedAt = byKey ? 0 : performance.now()
  if (!byKey) return
  await nextTick()
  detail.value?.focus({ preventScroll: true })
}
function closeDetail() {
  const id = selected.value?.id
  const inside = detail.value?.contains(document.activeElement)
  panelMoves.value = byHand()
  selected.value = null
  if (!inside) return
  if (opener?.isConnected) opener.focus()
  else if (id) map.value?.focusNode(id)
}
/** A slow double click: the panel is there by the second one, which still means the node under it. */
function onPanelClick(e: MouseEvent) {
  if (e.detail < 2 || !selected.value || performance.now() - openedAt > 600) return
  e.stopPropagation()
  onRecenter(selected.value)
}

// ── from a count, a name or a line of the legend to its place on the map (composables/lineageEvidence.ts) ──
const { health, cause, tooBig, focus, pressed, place, kinds, point, unpoint, press, release, step } = useLineageEvidence({
  shown, full, center: centerNodeId, selected, camera: map,
  follow: (n) => { selected.value = n },
})
const drawn = computed(() => new Set(shownNodes.value.map((n) => n.id)))
async function onPress(item: LineageItem) {
  await press(item)
  if (pressed.value !== item || place.value.at) return // let go, or an arrow has said where one is
  if (item.kind === 'health') {
    const ids = health.value[item.of]
    const what = t(`lineageWhy.${item.of}`, { n: ids.length }, ids.length)
    // too many for the farthest zoom, or a hand has stopped the camera: what is not in view is not said to be
    said.value = map.value?.holds(ids) ? t('lineageWhy.saidAll', { what }) : ids.length > 1 ? t('lineageWhy.saidMany', { what }) : what
  } else if (item.kind === 'cause' && cause.value) {
    said.value = t('lineageWhy.saidCause', { names: cause.value.runs.filter((r) => r.why !== 'after').map((r) => r.node.label).join(', ') })
  }
}
function onStep(by: 1 | -1) {
  const n = step(by)
  if (n) said.value = t('lineageWhy.saidStep', { i: place.value.at, n: place.value.of, name: n.label })
}
/** A neighbour's name: its place on the map, or why it has none there. */
const hiddenWhy = (n: LineageNode) => (drawn.value.has(n.id) ? ''
  : t('lineageWhy.hidden', { name: n.label, type: NODE_META.value[n.type]?.label ?? n.type, show: t('lineage.show') }))
function onNeighbour(n: LineageNode, e: MouseEvent) {
  if (!drawn.value.has(n.id)) { said.value = hiddenWhy(n); return }
  unpoint()
  release()
  onSelect(n, !byHand(), e.currentTarget as HTMLElement)
  map.value?.goTo([n.id], { ifHidden: true })
}
/** The culprit is not on the map: the map goes to it, wide enough to hold also what was asked about. */
function onCenterCause(n: LineageNode) {
  const asked = selected.value
  const hops = asked && full.value ? lineageHops(full.value, n.id, asked.id) : null
  const was = { direction: direction.value, depth: depth.value, types: enabledTypes.value }
  const before = trail.value.length
  pick(n)
  if (trail.value.length === before) return
  // the button leaves once its flow is in sight
  if (!byHand()) detail.value?.focus({ preventScroll: true })
  if (!enabledTypes.value.has(n.type)) toggleType(n.type)
  if (direction.value === 'upstream') direction.value = 'both'
  if (hops && hops > depth.value) depth.value = Math.min(8, hops)
  // the way back finds the map as it was
  trail.value[trail.value.length - 1]!.set = () => { direction.value = was.direction; depth.value = was.depth; enabledTypes.value = was.types }
}
/** Esc, wherever one is on the page: first what is pressed, then the choice. */
function onEsc(e: KeyboardEvent) {
  if (e.key !== 'Escape' || e.defaultPrevented) return
  const at = e.target as HTMLElement
  if (at !== document.body && !page.value?.contains(at)) return
  if (at instanceof HTMLInputElement && at.type === 'text') return
  if (pressed.value) release()
  else if (selected.value) closeDetail()
}
const page = ref<HTMLElement | null>(null)
onMounted(() => document.addEventListener('keydown', onEsc))
onBeforeUnmount(() => document.removeEventListener('keydown', onEsc))
/** A press on the empty canvas lets everything go. */
function onDeselect() {
  release()
  panelMoves.value = byHand()
  selected.value = null
}

// what a screen reader is told when the view or its reading changes
const said = ref('')
const viewSaid = computed(() => {
  if (!asked.value || behind.value || !graph.value.nodes.length) return ''
  const n = shownNodes.value.length
  return centerNodeId.value
    ? t('lineageMap.saidCentre', { name: centerLabel.value ?? '', n }, n)
    : t('lineageMap.saidAll', { n }, n)
})
watch(viewSaid, (text) => { if (text) said.value = text })
const readText = computed(() => (!readAt.value
  ? t('lineageMap.refresh')
  : t(readError.value ? 'lineageMap.failed' : 'lineageMap.readAt', { time: fmtx.dateTime(readAt.value) })))
async function onReadAgain() {
  if (reading.value) return
  said.value = ''
  await readAgain()
  said.value = readError.value ? `${readText.value}. ${readError.value}` : readText.value
}

// the panel's actions: recentre on the node, or open it in its tool
function recenterOn(n: LineageNode) {
  pick(n)
}
// a double click on the map does the same, and leaves the map clear
function onRecenter(n: LineageNode) {
  if (!canRecenter(n)) return
  selected.value = null
  pick(n)
}
function openNode(n: LineageNode) {
  const id = Number(n.id.split(':')[1])
  if (n.type === 'flow') navigateTo(`/editor?flow=${id}`)
  // with its name as search, as the global search opens it: the list is paginated
  else if (n.type === 'datasource') navigateTo(`/datasources?q=${encodeURIComponent(n.label)}&ds=${id}`)
  else if (n.type === 'script') navigateTo(`/script?id=${id}`)
  else if (n.type === 'sql_script') navigateTo(`/sql-script?id=${id}`)
  else if (n.type === 'notebook') navigateTo(`/notebook?id=${id}`)
  else if (n.type === 'flow_group') navigateTo(`/flow-group?id=${id}`)
  else if (n.type === 'data_api') navigateTo(`/data-api?id=${id}`)
  else if (n.type === 'stream_consumer') navigateTo(`/stream-consumer?id=${id}`)
  else if (n.type === 'semantic_model') navigateTo(`/semantic-models/${id}`)
}
const OPENABLE = new Set(['flow', 'datasource', 'script', 'sql_script', 'notebook', 'flow_group', 'data_api', 'stream_consumer', 'semantic_model'])
// a stream consumer is opened, not recentred on: the graph's centres are the search's kinds
const canRecenter = (n: LineageNode | null) =>
  !!n && ((OPENABLE.has(n.type) && n.type !== 'stream_consumer') || n.type === 'connection') && !n.restricted
const canOpen = (n: LineageNode | null) => !!n && OPENABLE.has(n.type) && !n.restricted

function fmtDate(iso?: string | null) {
  return fmtx.dateTime(iso)
}

// the reason of an unresolved reference
function restrictedLabel(n: LineageNode) {
  return n.meta?.reason === 'removed' ? t('lineage.reasonRemoved') : t('lineage.reasonNotAccessible')
}

// blast radius: everything DOWNSTREAM of the node along the data's flow
// (read/publish/write), not limited to the current view: cut from the whole graph (8 hops, the
// most the gateway gives), or asked for when the graph is too big to be kept here
const impactGraph = shallowRef<LineageGraph | null>(null)
watch([selected, full], async ([n]) => {
  impactGraph.value = null
  const prefix = n?.id.split(':')[0]
  const type = (Object.keys(NODE_PREFIX) as CenterType[]).find((k) => NODE_PREFIX[k] === prefix)
  if (!n || n.restricted || !type) return
  if (full.value && full.value.nodes.length <= LINEAGE_LOCAL_MAX) {
    impactGraph.value = lineageSubgraph(full.value, n.id, 'downstream', 8)
    return
  }
  try {
    const g = await api.lineage({ type, id: Number(n.id.split(':')[1]), direction: 'downstream', depth: 8 })
    if (selected.value?.id === n.id) impactGraph.value = g
  } catch { /* the panel shows no impact */ }
})
const impact = computed(() => (selected.value && impactGraph.value ? lineageImpact(selected.value.id, impactGraph.value) : null))

// a new reading: what is open in the panel is read from it
watch(full, (g) => {
  if (selected.value && g) selected.value = g.nodes.find((n) => n.id === selected.value!.id) ?? null
})

const centerLabel = computed(() =>
  (graph.value.nodes.find((n) => n.id === centerNodeId.value) ?? full.value?.nodes.find((n) => n.id === centerNodeId.value))?.label ?? null,
)
const RUN_WORDS: Record<string, string> = { SUCCESS: 'lineageMap.runOk', FAILURE: 'lineageMap.runFailed', PENDING: 'lineageMap.runGoing', STARTED: 'lineageMap.runGoing' }
const runWord = (status: string) => (RUN_WORDS[status] ? t(RUN_WORDS[status]!) : status)
function nodeIcon(t: string) {
  return NODE_META.value[t]?.icon ?? Database
}
</script>

<template>
  <div ref="page" class="lineage">
    <div class="page-head">
      <h1><Share2 :size="18" /> {{ $t('lineage.title') }}</h1>
      <span class="muted sub">{{ $t('lineage.subtitle') }}</span>
    </div>

    <div class="ln-body">
      <!-- sidebar: picker + parameters + upstream/downstream lists -->
      <aside class="ln-side" data-tour="lineage-side">
        <div class="ln-block">
          <label class="ln-label">{{ $t('lineage.centerOn') }}</label>
          <div class="searchbox"><Search :size="14" /><input v-model="q" type="text" :placeholder="$t('lineage.searchPlaceholder')" :aria-label="$t('lineage.searchPlaceholder')" /></div>
          <div v-if="q.trim()" class="ln-picklist" role="listbox" :aria-label="$t('lineage.centerOn')">
            <button
              v-for="h in hits"
              :key="`${h.kind}-${h.id}`"
              class="ln-pick"
              :class="{ on: isChosen(h) }"
              role="option"
              :aria-selected="isChosen(h)"
              @click="choose(h)"
              @dblclick="choose(h); apply()"
            >
              <component :is="nodeIcon(NODE_TYPE_OF_KIND[h.kind] ?? h.kind)" :size="13" />
              <span class="ln-pick-text">
                <span class="ln-pick-label">{{ h.name }}</span>
                <span v-if="folderPaths.pathOf(h.project_id) || h.project_name" class="ln-pick-path">{{ folderPaths.pathOf(h.project_id) || h.project_name }}</span>
              </span>
              <span class="ln-pick-type">{{ hitType(h) }}</span>
            </button>
            <p v-if="!hits.length && !searching" class="muted empty">{{ $t('lineage.noObjects') }}</p>
          </div>
          <div class="ln-apply-row">
            <button class="primary" :disabled="!chosen" @click="apply">{{ $t('lineage.apply') }}</button>
            <button class="ln-all" :class="{ on: showingAll }" @click="showAll">{{ $t('lineage.wholeGraph') }}</button>
          </div>
        </div>

        <div v-if="centerNodeId" class="ln-block">
          <label class="ln-label">{{ $t('lineage.direction') }}</label>
          <div v-roving.main.slide class="ln-seg" role="radiogroup" :aria-label="$t('lineage.direction')">
            <button role="radio" :aria-checked="direction === 'upstream'" :class="{ on: direction === 'upstream' }" @click="direction = 'upstream'">{{ $t('lineage.upstream') }}</button>
            <button role="radio" :aria-checked="direction === 'both'" :class="{ on: direction === 'both' }" @click="direction = 'both'">{{ $t('lineage.both') }}</button>
            <button role="radio" :aria-checked="direction === 'downstream'" :class="{ on: direction === 'downstream' }" @click="direction = 'downstream'">{{ $t('lineage.downstream') }}</button>
          </div>
          <label class="ln-label" style="margin-top: 10px">{{ $t('lineage.depth', { n: depth }) }}</label>
          <input v-model.number="depth" type="range" min="1" max="8" class="ln-range" />
        </div>

        <div v-if="centerNodeId && !behind" class="ln-block">
          <label class="ln-label">{{ $t('lineage.upstream') }} <span class="muted">({{ upstream.length }})</span></label>
          <div class="ln-neigh">
            <button
              v-for="n in upstream" :key="n.id" class="ln-chip" :class="`c-${n.type}`"
              :aria-disabled="!drawn.has(n.id)" :title="hiddenWhy(n) || undefined"
              @pointerenter="drawn.has(n.id) && point({ kind: 'way', of: n.id }, $event)" @pointerleave="point(null, $event)" @click="onNeighbour(n, $event)"
            >
              <component :is="nodeIcon(n.type)" :size="11" /> <span>{{ n.label }}</span>
            </button>
            <span v-if="!upstream.length" class="muted empty">{{ $t('lineage.none') }}</span>
          </div>
          <label class="ln-label" style="margin-top: 10px">{{ $t('lineage.downstream') }} <span class="muted">({{ downstream.length }})</span></label>
          <div class="ln-neigh">
            <button
              v-for="n in downstream" :key="n.id" class="ln-chip" :class="`c-${n.type}`"
              :aria-disabled="!drawn.has(n.id)" :title="hiddenWhy(n) || undefined"
              @pointerenter="drawn.has(n.id) && point({ kind: 'way', of: n.id }, $event)" @pointerleave="point(null, $event)" @click="onNeighbour(n, $event)"
            >
              <component :is="nodeIcon(n.type)" :size="11" /> <span>{{ n.label }}</span>
            </button>
            <span v-if="!downstream.length" class="muted empty">{{ $t('lineage.none') }}</span>
          </div>
        </div>

        <!-- the health of the graph shown -->
        <LineageHealth v-if="!behind" :health="health" :pressed="pressed" :place="place" @point="point" @press="onPress" @step="onStep" />

        <!-- filters by kind -->
        <div class="ln-block">
          <label class="ln-label">{{ $t('lineage.show') }}</label>
          <div class="ln-filters">
            <button
              v-for="t in ALL_TYPES"
              :key="t"
              class="ln-filter"
              :class="{ off: !enabledTypes.has(t) }"
              :style="{ '--c': NODE_META[t].color }"
              @click="toggleType(t)"
            >
              <i :style="{ background: NODE_META[t].color }" /> {{ NODE_META[t].label }}
            </button>
          </div>
        </div>

        <!-- edge legend -->
        <div class="ln-block">
          <label class="ln-label">{{ $t('lineage.relationships') }}</label>
          <div class="ln-legend">
            <button
              v-for="(m, k) in EDGE_META" :key="k" class="ln-leg" :class="{ none: graph.nodes.length && !kinds.has(String(k)), on: pressed?.kind === 'edges' && pressed.of === k }"
              :aria-pressed="pressed?.kind === 'edges' && pressed.of === k" :aria-disabled="!kinds.has(String(k))"
              :title="kinds.has(String(k)) || !graph.nodes.length ? undefined : $t('lineageWhy.noEdges', { name: m.label })"
              @pointerenter="kinds.has(String(k)) && point({ kind: 'edges', of: String(k) }, $event)" @pointerleave="point(null, $event)"
              @click="kinds.has(String(k)) && onPress({ kind: 'edges', of: String(k) })"
            >
              <i class="edge" :style="{ background: m.color, borderTop: m.dashed ? `2px dashed ${m.color}` : 'none' }" /> {{ m.label }}
            </button>
          </div>
        </div>
      </aside>

      <!-- canvas -->
      <div class="ln-canvas" :class="{ behind }">
        <div v-if="error" class="ln-msg err" role="alert">{{ error }}</div>
        <div v-else-if="loading || (behind && reading)" class="ln-msg muted" :class="{ late: behind }">{{ $t('lineage.computingGraph') }}</div>
        <div v-else-if="!centerNodeId && !showingAll" class="ln-msg muted">{{ $t('lineage.pickHint') }}</div>
        <div v-else-if="!graph.nodes.length && !reading" class="ln-msg muted">{{ $t('lineage.noElements') }}</div>
        <LineageMap
          ref="map"
          :shown="shown"
          :center-id="centerNodeId"
          :selected="selected"
          :focus="focus"
          :node-meta="NODE_META"
          :edge-meta="EDGE_META"
          :folder-name="folderName"
          @select="onSelect"
          @deselect="onDeselect"
          @recenter="onRecenter"
        />

        <div v-if="asked && (readAt || behind)" class="ln-bar" :class="{ beside: selected }">
          <Transition name="ln-back">
            <button v-if="trail.length" class="ln-back" :title="$t('lineageMap.back', { name: stepName(trail[trail.length - 1]) })" :aria-label="$t('lineageMap.back', { name: stepName(trail[trail.length - 1]) })" @click="goBack">
              <ArrowLeft :size="13" /> <span>{{ stepName(trail[trail.length - 1]) }}</span>
            </button>
          </Transition>
          <!-- aria-disabled, not disabled: a disabled button drops the focus -->
          <button ref="readButton" class="ln-read" :class="{ failed: readError }" :aria-disabled="reading" :title="readError ? `${readText} · ${readError}` : `${readText} · ${$t('lineageMap.refresh')}`" :aria-label="`${readText} · ${$t('lineageMap.refresh')}`" @click="onReadAgain">
            <span>{{ readText }}</span>
            <RefreshCw :size="12" :class="{ 'ln-spin': reading }" />
          </button>
        </div>
        <p class="ln-said" role="status">{{ said }}</p>

        <!-- the selected node's detail panel -->
        <Transition name="ln-panel" :css="panelMoves">
        <div v-if="selected" ref="detail" class="ln-detail" role="region" tabindex="-1" :aria-label="selected.label" @click.capture="onPanelClick">
          <button class="ln-detail-x" :title="$t('lineage.close')" :aria-label="$t('lineage.close')" @click="closeDetail"><X :size="14" /></button>
          <div class="ln-detail-head">
            <component :is="nodeIcon(selected.type)" :size="16" :style="{ color: NODE_META[selected.type]?.color }" />
            <div>
              <div class="ln-detail-name">{{ selected.label }}</div>
              <div class="ln-detail-type">{{ NODE_META[selected.type]?.label }}<template v-if="selected.kind"> · {{ selected.kind }}</template></div>
            </div>
          </div>

          <div v-if="selected.meta?.stale" class="ln-detail-warn stale">
            <Clock :size="13" />
            <span v-if="cause">{{ $t('lineageWhy.old') }}</span>
            <span v-else-if="selected.meta?.stale_reason === 'upstream'">{{ $t('lineage.staleInheritedDetail') }}</span>
            <span v-else>{{ $t('lineage.staleDetail') }}</span>
          </div>
          <LineageCause
            v-if="selected.meta?.stale" :node="selected" :cause="cause" :too-big="tooBig" :drawn="drawn"
            :node-meta="NODE_META" :pressed="pressed?.kind === 'cause'" @show="onPress({ kind: 'cause', of: selected.id })" @open="openNode" @center="onCenterCause"
          />
          <div v-else-if="selected.meta?.never_run" class="ln-detail-warn never"><AlertTriangle :size="13" /> {{ $t('lineage.neverRun') }}</div>
          <div v-else-if="selected.restricted" class="ln-detail-warn restr"><AlertTriangle :size="13" /> {{ $t('lineage.unresolvedRef') }} · {{ restrictedLabel(selected) }}</div>

          <dl class="ln-detail-meta">
            <template v-if="selected.type === 'flow'">
              <dt>{{ $t('lineage.engine') }}</dt><dd>{{ selected.meta?.engine ?? '—' }}</dd>
              <dt>{{ $t('lineage.lastRun') }}</dt><dd>{{ selected.meta?.last_run_status ? runWord(selected.meta.last_run_status) : $t('lineage.never') }} · {{ fmtDate(selected.meta?.last_run_at) }}</dd>
              <dt>{{ $t('lineage.scheduled') }}</dt><dd>{{ selected.meta?.scheduled ? $t('lineage.yes') : $t('lineage.no') }}</dd>
            </template>
            <template v-else-if="selected.type === 'datasource'">
              <dt>{{ $t('lineage.rows') }}</dt><dd>{{ selected.meta?.rows ?? '—' }}</dd>
              <dt>{{ $t('lineage.refreshed') }}</dt><dd>{{ fmtDate(selected.meta?.refreshed_at) }}</dd>
            </template>
            <template v-else-if="selected.type === 'script'">
              <dt>{{ $t('lineage.version') }}</dt><dd>v{{ selected.meta?.version ?? '—' }}</dd>
              <dt>{{ $t('lineage.scheduled') }}</dt><dd>{{ selected.meta?.scheduled ? $t('lineage.yes') : $t('lineage.no') }}</dd>
            </template>
            <template v-else-if="selected.type === 'sql_script'">
              <dt>{{ $t('lineage.version') }}</dt><dd>v{{ selected.meta?.version ?? '—' }}</dd>
              <dt>{{ $t('lineage.engine') }}</dt><dd>{{ selected.meta?.engine ?? '—' }}</dd>
              <dt>{{ $t('lineage.scheduled') }}</dt><dd>{{ selected.meta?.scheduled ? $t('lineage.yes') : $t('lineage.no') }}</dd>
            </template>
            <template v-else-if="selected.type === 'notebook'">
              <dt>{{ $t('lineage.version') }}</dt><dd>v{{ selected.meta?.version ?? '—' }}</dd>
            </template>
            <template v-else-if="selected.type === 'data_api'">
              <dt>{{ $t('lineage.dataApiPath') }}</dt><dd class="mono">{{ selected.meta?.path ?? '—' }}</dd>
              <dt>{{ $t('lineage.dataApiState') }}</dt><dd>{{ selected.meta?.state ? $t(`dataApi.state_${selected.meta.state}`) : '—' }}</dd>
              <dt>{{ $t('lineage.version') }}</dt><dd>v{{ selected.meta?.version ?? '—' }}</dd>
            </template>
            <template v-else-if="selected.type === 'stream_consumer'">
              <dt>{{ $t('lineage.streamTopic') }}</dt><dd class="mono">{{ selected.meta?.topic ?? '—' }}</dd>
              <dt>{{ $t('lineage.streamState') }}</dt><dd>{{ selected.meta?.state ? $t(`streamConsumer.state_${selected.meta.state}`) : '—' }}</dd>
            </template>
            <template v-else-if="selected.type === 'semantic_model'">
              <dt>{{ $t('lineage.version') }}</dt><dd>{{ selected.meta?.version != null ? `v${selected.meta.version}` : $t('lineage.semanticNotPublished') }}</dd>
              <dt>{{ $t('lineage.mode') }}</dt><dd>{{ selected.meta?.mode ? $t(`lineage.semanticMode_${selected.meta.mode}`) : '—' }}</dd>
              <dt>{{ $t('lineage.semanticTables') }}</dt><dd>{{ selected.meta?.tables ?? '—' }}</dd>
              <dt>{{ $t('lineage.scheduled') }}</dt><dd>{{ selected.meta?.scheduled ? $t('lineage.yes') : $t('lineage.no') }}</dd>
            </template>
            <template v-else-if="selected.type === 'flow_group'">
              <dt>{{ $t('lineage.cells') }}</dt><dd>{{ selected.meta?.cells ?? '—' }}</dd>
              <dt>{{ $t('lineage.scheduled') }}</dt><dd>{{ selected.meta?.scheduled ? $t('lineage.yes') : $t('lineage.no') }}</dd>
            </template>
            <template v-else-if="selected.type === 'container'">
              <dt>{{ $t('lineage.tag') }}</dt><dd>{{ selected.meta?.tag ?? '—' }}</dd>
            </template>
            <template v-else-if="selected.type === 'email_sink'">
              <dt>{{ $t('lineage.nodeConnection') }}</dt><dd>{{ selected.meta?.connection_name ?? '—' }}</dd>
              <dt>{{ $t('lineage.recipients') }}</dt><dd>{{ selected.meta?.recipients ?? '—' }}</dd>
              <dt>{{ $t('lineage.attachments') }}</dt><dd>{{ selected.meta?.attachments ?? '—' }}</dd>
            </template>
            <template v-else-if="selected.type === 'connection'">
              <dt>{{ $t('lineage.type') }}</dt><dd>{{ selected.meta?.db_type ?? '—' }}</dd>
              <dt>{{ $t('lineage.database') }}</dt><dd>{{ selected.meta?.database || '—' }}</dd>
            </template>
            <template v-else-if="selected.type === 'db_sink'">
              <dt>{{ $t('lineage.nodeConnection') }}</dt><dd>{{ selected.meta?.connection_name ?? '—' }}</dd>
              <dt>{{ $t('lineage.mode') }}</dt><dd>{{ selected.meta?.mode ?? '—' }}</dd>
            </template>
            <template v-else-if="selected.type === 's3_sink'">
              <dt>{{ $t('lineage.bucket') }}</dt><dd>{{ selected.meta?.bucket || '—' }}</dd>
              <dt>{{ $t('lineage.format') }}</dt><dd>{{ selected.meta?.format ?? '—' }}</dd>
            </template>
            <template v-else-if="selected.type === 'sftp_sink'">
              <dt>{{ $t('lineage.nodeConnection') }}</dt><dd>{{ selected.meta?.connection_name ?? '—' }}</dd>
              <dt>{{ $t('sftp.outFolderLabel') }}</dt><dd>{{ selected.meta?.folder || '—' }}</dd>
              <dt>{{ $t('lineage.format') }}</dt><dd>{{ selected.meta?.format ?? '—' }}</dd>
            </template>
          </dl>

          <!-- blast radius: what is touched downstream if I change this node -->
          <div v-if="impact && impact.total" class="ln-impact">
            <span class="ln-impact-h">{{ $t('lineage.downstreamImpact') }}</span>
            <div class="ln-impact-row">
              <span v-if="impact.flows"><Workflow :size="11" /> {{ $t('lineage.impactFlows', { n: impact.flows }) }}</span>
              <span v-if="impact.datasources"><Database :size="11" /> {{ $t('lineage.impactDatasources', { n: impact.datasources }) }}</span>
              <span v-if="impact.sinks"><HardDriveDownload :size="11" /> {{ $t('lineage.impactSinks', { n: impact.sinks }) }}</span>
            </div>
          </div>

          <div class="ln-detail-actions">
            <button v-if="canRecenter(selected)" @click="recenterOn(selected)"><Crosshair :size="13" /> {{ $t('lineage.centerHere') }}</button>
            <button v-if="canOpen(selected)" class="primary" @click="openNode(selected)"><ExternalLink :size="13" /> {{ $t('lineage.open') }}</button>
          </div>
        </div>
        </Transition>
      </div>
    </div>
  </div>
</template>

<style scoped>
.lineage { display: flex; flex-direction: column; flex: 1; min-height: 0; gap: 12px; }
.page-head { display: flex; align-items: baseline; gap: 12px; }
.sub { font-size: 12.5px; }

.ln-body { display: flex; gap: 12px; flex: 1; min-height: 460px; }
.ln-side {
  width: 290px;
  flex-shrink: 0;
  display: flex;
  flex-direction: column;
  gap: 12px;
  overflow-y: auto;
  /* the column scrolls inside itself: however long its lists, the map keeps the window's height */
  contain: size;
}
.ln-block {
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  padding: 12px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.ln-label { font-size: 11px; color: var(--muted); text-transform: uppercase; letter-spacing: 0.03em; }
.searchbox { display: flex; align-items: center; gap: 6px; background: var(--bg-soft); border: 1px solid var(--border); border-radius: var(--radius-control); padding: 0 8px; }
.searchbox input { border: none; background: transparent; padding: 6px 0; }
.searchbox input:focus { box-shadow: none; }

.ln-all { justify-content: flex-start; font-size: 12.5px; }
.ln-all.on { border-color: var(--accent); background: var(--tint-accent); color: var(--text); }
.ln-picklist { display: flex; flex-direction: column; gap: 3px; max-height: 260px; overflow-y: auto; }
.ln-pick {
  display: flex; align-items: center; gap: 7px;
  justify-content: flex-start; text-align: left;
  padding: 6px 8px; font-size: 12.5px; width: 100%;
  background: transparent; border: 1px solid transparent;
}
.ln-pick:hover { background: var(--panel-2); border-color: var(--border); }
.ln-pick.on { border-color: var(--accent); background: var(--tint-accent); }
.ln-pick-text { flex: 1; min-width: 0; display: flex; flex-direction: column; text-align: left; }
/* the name is never cut short: two objects may differ only at its end */
.ln-pick-label { overflow-wrap: anywhere; }
.ln-pick-path { font-size: 11px; color: var(--muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.ln-apply-row { display: flex; gap: 6px; margin-top: 6px; }
.ln-apply-row .ln-all { flex: 1; }
.ln-pick-type { font-size: 10px; color: var(--muted); text-transform: uppercase; letter-spacing: 0.03em; }

.ln-seg { display: flex; gap: 4px; }
.ln-seg button { flex: 1; font-size: 11.5px; padding: 5px 6px; }
.ln-seg button.on { border-color: var(--accent); background: var(--tint-accent); color: var(--text); }
.ln-range { width: 100%; }

.ln-neigh { display: flex; flex-wrap: wrap; gap: 5px; }
.ln-chip {
  display: inline-flex; align-items: center; gap: 4px; max-width: 100%;
  font-size: 11px; padding: 2px 8px; border-radius: 999px;
  background: var(--panel-2); border: 1px solid var(--border);
}
.ln-chip svg { flex-shrink: 0; }
.ln-chip span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.ln-side .ln-chip:not([aria-disabled='true']):hover { border-color: var(--accent); }
.ln-chip[aria-disabled='true'] { opacity: 0.5; border-style: dashed; cursor: default; box-shadow: none; }
.ln-chip.c-flow { border-color: rgba(79, 140, 255, 0.4); }
.ln-chip.c-datasource { border-color: rgba(110, 231, 183, 0.4); }
.ln-chip.c-connection { border-color: rgba(167, 139, 250, 0.4); }
.ln-chip.c-script { border-color: rgba(52, 211, 153, 0.4); }
.ln-chip.c-db_sink { border-color: rgba(251, 191, 36, 0.4); }
.ln-chip.c-s3_sink { border-color: rgba(56, 189, 248, 0.4); }
.ln-chip.c-sftp_sink { border-color: rgba(244, 114, 182, 0.4); }
.ln-chip.c-sql_script { border-color: rgba(45, 212, 191, 0.4); }
.ln-chip.c-notebook { border-color: rgba(251, 146, 60, 0.4); }
.ln-chip.c-semantic_model { border-color: rgba(139, 92, 246, 0.4); }
.ln-chip.c-flow_group { border-color: rgba(129, 140, 248, 0.4); }
.ln-chip.c-container { border-color: rgba(148, 163, 184, 0.4); }
.ln-chip.c-email_sink { border-color: rgba(248, 113, 113, 0.4); }
.empty { font-size: 12px; }

.ln-legend { display: flex; flex-direction: column; margin: 0 -6px; }
.ln-leg {
  justify-content: flex-start; gap: 7px; padding: 3px 6px; font-size: 11.5px; color: var(--muted);
  background: transparent; border-color: transparent;
}
.ln-leg:not([aria-disabled='true']):hover { background: var(--panel-2); color: var(--text); border-color: transparent; box-shadow: none; }
.ln-leg.on { background: var(--tint-accent); color: var(--text); }
.ln-leg:active { transform: none; }
.ln-leg[aria-disabled='true'] { cursor: default; border-color: transparent; box-shadow: none; }
.ln-leg.none { opacity: 0.5; }
.ln-leg i { width: 10px; height: 10px; border-radius: 3px; display: inline-block; }
.ln-leg i.edge { width: 16px; height: 2px; border-radius: 0; }

/* filters by kind */
.ln-filters { display: flex; flex-wrap: wrap; gap: 5px; }
.ln-filter {
  display: inline-flex; align-items: center; gap: 5px;
  font-size: 11.5px; padding: 4px 9px; border-radius: 999px;
}
.ln-filter i { width: 9px; height: 9px; border-radius: 3px; display: inline-block; }
.ln-filter.off { opacity: 0.4; text-decoration: line-through; }

/* detail panel */
.ln-detail {
  position: absolute; top: 12px; right: 12px; z-index: 8;
  width: 260px;
  background: var(--panel); border: 1px solid var(--border);
  border-radius: 11px; box-shadow: var(--shadow-2);
  padding: 14px; display: flex; flex-direction: column; gap: 10px;
  max-height: calc(100% - 24px); overflow-y: auto;
}
.ln-panel-enter-active { transition: opacity 180ms ease-out, transform 180ms var(--ease-out); }
.ln-panel-leave-active { transition: opacity 120ms ease-out, transform 120ms ease-out; pointer-events: none; }
.ln-panel-enter-from, .ln-panel-leave-to { opacity: 0; transform: translateX(12px); }
.ln-detail-x { position: absolute; top: 8px; right: 8px; padding: 4px 6px; }
.ln-detail-head { display: flex; align-items: flex-start; gap: 9px; padding-right: 20px; }
.ln-detail-name { font-size: 13.5px; font-weight: 700; line-height: 1.25; }
.ln-detail-type { font-size: 10.5px; color: var(--muted); text-transform: uppercase; letter-spacing: 0.03em; margin-top: 2px; }
.ln-detail-warn {
  display: flex; align-items: center; gap: 7px;
  font-size: 11.5px; padding: 7px 9px; border-radius: var(--radius-control); line-height: 1.3;
}
.ln-detail-warn svg { flex-shrink: 0; }
.ln-detail-warn.stale { color: color-mix(in srgb, #d97706 var(--enc-text-mix), var(--text)); background: rgba(217, 119, 6, 0.12); }
.ln-detail-warn.never { color: var(--muted); background: var(--panel-2); }
.ln-detail-warn.restr { color: var(--danger); background: rgba(255, 107, 107, 0.12); }
.ln-detail-meta { display: grid; grid-template-columns: auto 1fr; gap: 4px 12px; margin: 0; }
.ln-detail-meta dt { font-size: 11px; color: var(--muted); }
.ln-detail-meta dd { font-size: 12px; margin: 0; text-align: right; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.ln-impact { display: flex; flex-direction: column; gap: 5px; padding: 8px 9px; background: var(--panel-2); border-radius: var(--radius-control); }
.ln-impact-h { font-size: 10.5px; color: var(--muted); text-transform: uppercase; letter-spacing: 0.03em; }
.ln-impact-row { display: flex; flex-wrap: wrap; gap: 4px 10px; }
.ln-impact-row span { display: inline-flex; align-items: center; gap: 4px; font-size: 12px; }
.ln-detail-actions { display: flex; gap: 6px; }
.ln-detail-actions button { flex: 1; font-size: 12px; padding: 6px 8px; }

.ln-canvas {
  flex: 1;
  min-width: 0;
  position: relative;
  background: var(--bg-soft);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  overflow: hidden;
  container-type: inline-size;
}
.ln-msg { position: absolute; inset: 0; display: flex; align-items: center; justify-content: center; z-index: 5; pointer-events: none; }
.ln-msg.err { color: var(--danger); }

/* over the map: the way back, and how old what one sees is */
.ln-bar { position: absolute; top: 12px; left: 12px; z-index: 6; display: flex; gap: 6px; max-width: calc(100% - 24px); }
.ln-bar.beside { max-width: calc(100% - 300px); }
.ln-bar button { display: inline-flex; align-items: center; gap: 6px; font-size: 11.5px; padding: 4px 10px; border-radius: 999px; box-shadow: var(--shadow-1); min-width: 34px; white-space: nowrap; }
.ln-bar span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.ln-bar svg { flex-shrink: 0; }
.ln-back span { max-width: 200px; }
.ln-read { color: var(--muted); }
.ln-read[aria-disabled='true'] { cursor: default; }
.ln-read.failed { color: var(--danger); border-color: var(--danger); }
/* a narrow map: the icons alone, their words in the title and for a screen reader */
@container (max-width: 520px) {
  .ln-bar span { display: none; }
}
.ln-said { position: absolute; width: 1px; height: 1px; margin: -1px; overflow: hidden; clip-path: inset(50%); }
/* not what was asked for: it steps back, after a moment so a quick answer does not blink */
.ln-canvas :deep(.ln-map) { transition: opacity var(--dur-2) ease-out; }
.ln-canvas.behind :deep(.ln-map) { opacity: 0.3; transition-delay: 150ms; }
.ln-msg.late { animation: ln-late var(--dur-2) ease-out 150ms backwards; }
@keyframes ln-late { from { opacity: 0; } }
.ln-spin { animation: ln-spin 900ms linear infinite; }
@keyframes ln-spin { to { transform: rotate(360deg); } }
.ln-back-enter-active { transition: opacity var(--dur-2) ease-out, transform var(--dur-2) var(--ease-out); }
.ln-back-leave-active { transition: opacity 100ms ease-out; }
.ln-back-enter-from { opacity: 0; transform: translateX(8px); }
.ln-back-leave-to { opacity: 0; }
@media (prefers-reduced-motion: reduce) {
  .ln-spin { animation: none; }
  .ln-back-enter-from, .ln-panel-enter-from, .ln-panel-leave-to { transform: none; }
}
</style>
