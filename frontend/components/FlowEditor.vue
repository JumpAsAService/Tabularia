<script setup lang="ts">
import { ref, reactive, computed, watch, nextTick, onBeforeUnmount, onMounted, onUnmounted, provide, shallowRef, toRaw, defineAsyncComponent } from 'vue'
import { VueFlow, useVueFlow } from '@vue-flow/core'
import type { Node } from '@vue-flow/core'
import { Background } from '@vue-flow/background'
import { Controls, ControlButton } from '@vue-flow/controls'
import { MiniMap } from '@vue-flow/minimap'
import { opMeta } from '~/composables/useOpIcons'

import { Table2, BarChart3, FileChartColumn, ClipboardCheck, XCircle, Wand2, Users, Undo2, Redo2, Sparkles, SlidersHorizontal, ShieldAlert, FlaskConical, X, RotateCw, RefreshCw, MoreHorizontal, Plus, Minus, Maximize, Lock, LockOpen, GitBranch, LoaderCircle } from 'lucide-vue-next'
import { readFlowOptions, writeFlowOptions } from '~/composables/flowOptions'
import { importMissingResolved, runsDraft } from '~/composables/flowEditorRules'
import { publishRefusal, rowsAsArrays, ruleSummary, swapSources, MAX_TEST_ROWS } from '~/composables/flowTests'
import { useAi, type AiStatus } from '~/composables/useAi'
import { useApi, errMessage } from '~/composables/useApi'
import { useTicks } from '~/composables/useTicks'
import { removedByDeleteKey, focusNodeOf, focusOnCanvas } from '~/composables/nodeKeys'
import { createLooks } from '~/composables/waits'
import { knownError } from '~/composables/knownErrors'
import { failedNodeId } from '~/composables/failedStep'
import { failureLed, liveRuns } from '~/composables/runsInFlight'
import { useAuth } from '~/composables/useAuth'
import { usePreviewSlots, isSuperseded } from '~/composables/usePreviewSlots'
import { useFlowPresence } from '~/composables/useFlowPresence'
import { useAppInfo } from '~/composables/useAppInfo'
import type { NodeStats } from '~/composables/useNodeStats'
// explicit import: in the container new components are not scanned
import FlowEdge from '~/components/edges/FlowEdge.vue'
import LinkThread from '~/components/edges/LinkThread.vue'
import SpliceThread from '~/components/edges/SpliceThread.vue'
import FlowGuides from '~/components/edges/FlowGuides.vue'
import LinkPicker from '~/components/ui/LinkPicker.vue'
import ScriptNode from '~/components/nodes/ScriptNode.vue'
import RunSteps from '~/components/ui/RunSteps.vue'
import RunFollow from '~/components/ui/RunFollow.vue'
import AssistantSketch from '~/components/ui/AssistantSketch.vue'
import AssistantAway from '~/components/ui/AssistantAway.vue'
import NodeEnterBack from '~/components/ui/NodeEnterBack.vue'
import ContainerNode from '~/components/nodes/ContainerNode.vue'
import ModelNode from '~/components/nodes/ModelNode.vue'
import PredictNode from '~/components/nodes/PredictNode.vue'
import BayesModelNode from '~/components/nodes/BayesModelNode.vue'
import { MODEL_COLOR, MODEL_NODE_TYPE, modelCodeTitle, modelColumnsAfterStep, modelFromKind, modelNameKey, modelNodeData, modelOf, modelOutputColumns, modelRiskFrom, predictNodeData } from '~/composables/modelCatalog'
import { bayesNodeData } from '~/composables/bayesNode'
import { modelActionsOf, type ModelActionId } from '~/composables/modelIcons'
import { useModelGroups } from '~/composables/useModelGroups'
import { useScriptingEditor, type ScriptOutputs } from '~/composables/useScripting'
import { useRegistriesEditor } from '~/composables/useRegistries'
import { useFormat } from '~/composables/useFormat'
import type { PreviewResult, ColumnInfo, Operation, IngestResult, ProfileResult, TopValuesResult, HistogramResult } from '~/composables/useApi'
import type { DetailAsk } from '~/components/ui/DataGrid.vue'
import GridKeys from '~/components/ui/GridKeys.vue'
import { useKeyGroups, useKeyHelp } from '~/composables/useKeyHelp'
import { SOURCE_ID, buildIncoming, resolveChain, leafNodeId, defaultParams, sampleLabel } from '~/composables/useFlowModel'
import { editorMemory, forgetEditorMemory, previewFresh as fresh, takeFlow, type FlowChanges, type FlowKept } from '~/composables/flowCache'
import { createFlowOpening, passingError } from '~/composables/flowOpening'
import { boxStyle } from '~/composables/flowBox'
import { flowSeenInLists, whenIdle } from '~/composables/flowAhead'
import { createNodeWork, NODE_WORK_KEY } from '~/composables/nodeWork'
import { lastSeen, readSeen } from '~/composables/lastSeen'
import CanvasGhost from '~/components/ui/CanvasGhost.vue'
import { Recent, previewKey, columnChanges, consumedColumns, nodeRowsPhrase, rowsPhrase, suggestSample, type RowCount } from '~/composables/previewGrid'
import { rangeStep, type SketchRange } from '~/composables/columnSketch'
import { opSubject } from '~/composables/opSummary'
import { statIsOp, statIsUnset } from '~/composables/statTests'
import {
  STAT_REPORT_REMEMBERED, statModelReportOf, type StatModelRuns, type StatModelView, type StatReportChain, type StatReportShown,
} from '~/composables/statReport'
import { profileOpen, profileStart } from '~/composables/profileAsk'
import { usePopover } from '~/composables/usePopover'
import { computeAutoLayout } from '~/composables/useFlowLayout'
import { useRunSteps } from '~/composables/useRunSteps'
import { nodeOfRun } from '~/composables/flowRunSteps'
import { useAssistantSketch } from '~/composables/useAssistantSketch'
import { canvasNodeKind } from '~/composables/assistantDraft'
import TestMarks from '~/components/ui/TestMarks.vue'
import { useTestMarks } from '~/composables/useTestMarks'
import { useSketchWords } from '~/composables/useSketchWords'
import { useCanvasCamera } from '~/composables/useCanvasCamera'
import { viewOn } from '~/composables/canvasCamera'
import { useNodeEnter } from '~/composables/useNodeEnter'
import { edgeCacheClass, edgeCacheKey, withEdgeCacheClass } from '~/composables/edgeCache'
import { buildFlow, playWave, runWave } from '~/composables/flowWave'
import { byHand, motionPress } from '~/composables/lastPress'
import { reducedMotion, useNodeSlide } from '~/composables/useNodeSlide'
import { planStep, chainNeighbour, upstreamEdgeIds, readsFrom, flowEndIds, openingViewport, FLOW_STEP_X, type ChainNode, type ChainEdge, type StepOptions, type Walk } from '~/composables/flowChain'
import { createFlowHistory } from '~/composables/useFlowHistory'
import { linkReplaces, isSequenceHandle } from '~/composables/flowLinks'
import { useFlowLink, type LinkDrop, type LinkMade } from '~/composables/useFlowLink'
import { spliceOut, spliceSides } from '~/composables/flowSplice'
import { spliceKind, useFlowSplice } from '~/composables/useFlowSplice'
import { useFlowGuides } from '~/composables/useFlowGuides'
import { onBeforeRouteLeave, onBeforeRouteUpdate } from 'vue-router'
import { opensAnotherFlow } from '~/composables/editorAddress'
import { createFileLoads, FILE_LOADS_KEY } from '~/composables/fileLoads'
import { useFileDrop } from '~/composables/useFileDrop'
import { FILE_NODE } from '~/composables/fileDrop'
import { columnsCome } from '~/composables/columnsCome'
import FileGhost from '~/components/ui/FileGhost.vue'
import ChainStrip from '~/components/ChainStrip.vue'
import { chainAlong, nearestFirst } from '~/composables/chainStrip'
import { createPreviewAhead } from '~/composables/previewAhead'
import Modal from '~/components/ui/Modal.vue'
import FlowQuickMenu from '~/components/ui/FlowQuickMenu.vue'
import FlowShortcutsDialog from '~/components/ui/FlowShortcutsDialog.vue'
import { flowShortcutsShown } from '~/composables/flowShortcuts'
import SheetPickerDialog from '~/components/ui/SheetPickerDialog.vue'
import { buildClip, instantiateClip, readClip, writeClip, type ClipNode, type FlowClip } from '~/composables/useFlowClipboard'
import { useFlows, type FlowDetail, type PublishRefusal, type FlowTestOut, type TestSourceRows, type TestExpected } from '~/composables/useFlows'
import { useProjects } from '~/composables/useProjects'
import { useRuns, type PublishSpec, type DestinationSpec, type MirrorSpec } from '~/composables/useRuns'
import { useDatasources, type DatasourceInfo } from '~/composables/useDatasources'
import { useConnections, type ConnectionInfo } from '~/composables/useConnections'
import { skeletonPad } from '~/composables/useSkeleton'
import { useI18n } from 'vue-i18n'
import CopyMark from '~/components/ui/CopyMark.vue'
import { useSaved } from '~/composables/useSaved'

// What most visits never look at travels by itself (the charts alone are half a megabyte), and is
// fetched once the flow is there and the page is quiet: by the time its tab is chosen it is here.
const LATER = {
  chart: () => import('~/components/ui/ChartPanel.vue'),
  tests: () => import('~/components/FlowTestsPanel.vue'),
  report: () => import('~/components/ui/StatReportView.vue'),
  assistant: () => import('~/components/FlowAssistant.vue'),
}
const ChartPanel = defineAsyncComponent(LATER.chart)
const FlowTestsPanel = defineAsyncComponent(LATER.tests)
const StatReportView = defineAsyncComponent(LATER.report)
const FlowAssistant = defineAsyncComponent(LATER.assistant)

const api = useApi()
const { t } = useI18n()
const flowsApi = useFlows()
const projectsApi = useProjects()
const runsApi = useRuns()
const dsApi = useDatasources()
const connApi = useConnections()
const route = useRoute()
const router = useRouter()
const bucket = useRuntimeConfig().public.bucket as string

const flowStore = useVueFlow()
const {
  getNodes,
  getEdges,
  addNodes: addNodesNow,
  addEdges,
  setNodes,
  setEdges,
  removeNodes,
  removeEdges,
  updateNodeData,
  findNode,
  onNodeClick,
  onNodeMouseEnter,
  onNodeMouseLeave,
  onPaneClick,
  onPaneContextMenu,
  onNodeContextMenu,
  onMoveStart,
  onEdgeMouseEnter,
  onEdgeMouseLeave,
  getSelectedEdges,
  getSelectedNodes,
  addSelectedNodes,
  removeSelectedNodes,
  screenToFlowCoordinate,
  fitView,
  fitBounds,
  setViewport,
  getViewport,
  viewport,
  dimensions: paneSize,
  minZoom,
  maxZoom,
  zoomIn,
  zoomOut,
  setInteractive,
  nodesDraggable,
  nodesConnectable,
  elementsSelectable,
  onNodeDragStart,
  onNodeDrag,
  onNodeDragStop,
  onNodesInitialized,
} = flowStore

// A node someone adds arrives (`.node-new` in main.css: a short fade and growth, once); a
// flow that loads is set whole with setNodes and stands there at once. The class is not
// saved with the flow.
const addNodes: typeof addNodesNow = (nodes) =>
  addNodesNow(typeof nodes === 'function' ? nodes : (Array.isArray(nodes) ? nodes : [nodes]).map((n) => ({ ...n, class: 'node-new' })))

// what this tab kept of the flows it had open, and of their previews (composables/flowCache.ts)
const memory = editorMemory()
const openedAt = Date.now()
// a new flow starts from an empty source; a saved one from nothing, never from something it does not hold
const initialNodes: Node[] = route.query.flow ? [] : [
  {
    id: SOURCE_ID,
    type: 'source',
    position: { x: 60, y: 140 },
    data: { bucket, datasetId: null, parquetKey: null, filename: null, rows: null, columns: [] },
  },
]

// ── UI state ────────────────────────────────────────────────────────────
const selectedId = ref<string | null>(route.query.flow ? null : SOURCE_ID)
const operations = ref<string[]>(memory.operations)
const operationsLost = ref(false) // the server did not give them
const inputColumns = ref<ColumnInfo[]>([])
const rightColumns = ref<ColumnInfo[]>([])
const columnsLoading = ref(false) // resolving the selected node's columns in progress
// {{column}} placeholders available to a node INSIDE a foreach container
const placeholders = ref<string[]>([])
const nodeColumns = reactive<Record<string, ColumnInfo[]>>({}) // output cache per node

let opCounter = 0
let sourceCounter = 0
let outputCounter = 0
let commentCounter = 0

const viewTab = ref<'table' | 'chart' | 'report' | 'tests'>('table') // view under the canvas (Report: a statistics node's)

// ── Observer in the editor ────────────────────────────────────────────────
// An observer comes in, adds TRANSFORMATION nodes and looks at their preview. They do
// not save, run, upload files, add sources, controls or outputs: not because the server
// would let them — /flows, /files and /tasks/transform-data refuse it — but because
// offering it only to answer 403 is rude. `is_observer` from /auth/me is EFFECTIVE: true
// for admins too, so `is_superuser` is looked at as well.
const { user: signedIn, fetchMe, logout } = useAuth()
// Until who signed in is known, the gate stays CLOSED: a moment without «Save» for an
// administrator is nothing, a moment with «Run» for an observer is a 403 in the face.
// The editor does not go through AppShell, the only place that loads the user: it is
// loaded here at mount.
const observerOnly = computed(() =>
  signedIn.value === null || (!!signedIn.value.is_observer && !signedIn.value.is_superuser))
const TRANSFORMATION = (kind: string) => kind.startsWith('op:') && kind !== 'op:foreach'
function deniedToObserver(): boolean {
  if (!observerOnly.value) return false
  setStatus(t('flowEditor.readOnlyNodes'), 'error')
  return true
}
// A flow from Git is changed in the repository: nothing is added, removed or linked here.
// Nor before a saved flow is here, or while the version of its copy is being checked: the changes
// would be made on what is about to be replaced.
let toldClosed: string | null = null // what was answered while it was closed: it goes as that changes
function deniedToGit(): boolean {
  if (opening.value !== 'ready') {
    setStatus(loadBlocked.value || t(check.value && check.value !== 'running' ? 'flowOpening.closed' : 'flowOpening.wait'), 'info')
    toldClosed = status.value
    return true
  }
  if (!gitManaged.value) return false
  setStatus(t('flowEditor.gitReadOnly'), 'error')
  return true
}

// ── Resizable right panel and data view (sizes remembered) ──────────────
const PANEL_MIN = 280
const PANEL_MAX = 640
const panelWidth = ref(
  Math.min(PANEL_MAX, Math.max(PANEL_MIN, Number(localStorage.getItem('tabularia.panelWidth')) || 340)),
)

// The table under the canvas: whoever looks at the data decides how tall it is. The cap
// is not a fixed number but «what is left»: the canvas must always keep enough pixels to
// see the nodes being connected.
const GRID_MIN = 120
const CANVAS_MIN = 220
// the toolbar sits in the same column of rows: unless it is taken out of the count, the
// canvas ends up under the minimum exactly when the table is pulled up
const gridMax = () => {
  const toolbar = document.querySelector('.app > .toolbar')?.getBoundingClientRect().height ?? 0
  return Math.max(GRID_MIN, window.innerHeight - toolbar - CANVAS_MIN)
}
const gridHeight = ref(
  Number(localStorage.getItem('tabularia.gridHeight')) || Math.round(window.innerHeight * 0.34),
)
function clampGrid(px: number) {
  return Math.min(gridMax(), Math.max(GRID_MIN, Math.round(px)))
}
gridHeight.value = clampGrid(gridHeight.value)
// a window made smaller must not leave the table taller than the screen
const fallBack = () => { gridHeight.value = clampGrid(gridHeight.value) }
onMounted(() => window.addEventListener('resize', fallBack))
onUnmounted(() => window.removeEventListener('resize', fallBack))

// minmax(0,1fr) as in main.css: wide previews (pivot) must not push the panel off screen
const appStyle = computed(() => ({
  gridTemplateColumns: `200px minmax(0, 1fr) ${panelWidth.value}px`,
  gridTemplateRows: `auto minmax(0, 1fr) ${gridHeight.value}px`,
}))

/**
 * A handle: drag with the mouse, and with the arrow keys (it is a `separator`, not a
 * decoration: whoever does not use the mouse must be able to move it).
 */
function drag(
  ev: MouseEvent,
  cursor: 'col-resize' | 'row-resize',
  onMove: (e: MouseEvent) => void,
  remember: () => void,
) {
  ev.preventDefault()
  const onUp = () => {
    window.removeEventListener('mousemove', onMove)
    window.removeEventListener('mouseup', onUp)
    document.body.style.cursor = ''
    document.body.style.userSelect = ''
    remember()
  }
  window.addEventListener('mousemove', onMove)
  window.addEventListener('mouseup', onUp)
  document.body.style.cursor = cursor
  document.body.style.userSelect = 'none'
}

function startPanelResize(ev: MouseEvent) {
  drag(
    ev, 'col-resize',
    (e) => { panelWidth.value = Math.min(PANEL_MAX, Math.max(PANEL_MIN, window.innerWidth - e.clientX)) },
    () => localStorage.setItem('tabularia.panelWidth', String(panelWidth.value)),
  )
}

function startGridResize(ev: MouseEvent) {
  drag(
    ev, 'row-resize',
    (e) => { gridHeight.value = clampGrid(window.innerHeight - e.clientY) },
    () => localStorage.setItem('tabularia.gridHeight', String(gridHeight.value)),
  )
}

const STEP = 24  // pixels per press; with Shift ten times faster
function panelKeys(e: KeyboardEvent) {
  const d = e.key === 'ArrowLeft' ? STEP : e.key === 'ArrowRight' ? -STEP : 0
  if (!d) return
  e.preventDefault()
  panelWidth.value = Math.min(PANEL_MAX, Math.max(PANEL_MIN, panelWidth.value + d * (e.shiftKey ? 10 : 1)))
  localStorage.setItem('tabularia.panelWidth', String(panelWidth.value))
}
function viewKeys(e: KeyboardEvent) {
  const d = e.key === 'ArrowUp' ? STEP : e.key === 'ArrowDown' ? -STEP : 0
  if (!d) return
  e.preventDefault()
  gridHeight.value = clampGrid(gridHeight.value + d * (e.shiftKey ? 10 : 1))
  localStorage.setItem('tabularia.gridHeight', String(gridHeight.value))
}
// «Expand» of the Report tab: the preview to its largest height (the resizer's own limit),
// and back to the height it had. Not remembered: the next visit opens at the kept height.
const gridBefore = ref<number | null>(null)
// the height grows there, for this change alone: under the hand that drags it, it follows the hand
const gridGrows = ref(false)
const gridExpanded = computed(() => gridBefore.value !== null && gridHeight.value >= gridMax() - 1)
function toggleGridExpanded() {
  if (motionPress()) {
    gridGrows.value = true
    setTimeout(() => { gridGrows.value = false }, 260)
  }
  if (gridExpanded.value) {
    gridHeight.value = clampGrid(gridBefore.value ?? Math.round(window.innerHeight * 0.34))
    gridBefore.value = null
  } else {
    gridBefore.value = gridHeight.value
    gridHeight.value = gridMax()
  }
}
// null = nothing has happened yet: an empty canvas says how to begin, one with data says nothing.
const status = ref<string | null>(null)
const idleStatus = computed(() =>
  // nor does one still waiting for its flow
  opening.value === 'asked' || getNodes.value.some((n) => n.type === 'source' && (n.data?.datasourceId != null || !!n.data?.parquetKey))
    ? ''
    : t('flowEditor.statusInitial'),
)
// kind of state → icon in the toolbar (spinner / check / error)
const statusKind = ref<'info' | 'ok' | 'error' | 'busy'>('info')
const toast = useToast()
// An outcome that went well is said for a few seconds, then it goes: «Flow "…" loaded» stayed there in green for the whole session. An error stays
// until something else is said, and so does what is still going on.
const STATUS_OK_MS = 4000
let statusTimer: ReturnType<typeof setTimeout> | undefined
/** `quiet`: in the bar only, for a fact the canvas shows by itself (a flow that loaded). */
function setStatus(msg: string, kind: 'info' | 'ok' | 'error' | 'busy' = 'info', quiet = false) {
  status.value = msg
  statusKind.value = kind
  clearTimeout(statusTimer)
  if (kind === 'ok') {
    statusTimer = setTimeout(() => {
      status.value = null
      statusKind.value = 'info'
    }, STATUS_OK_MS)
  }
  if (quiet) return
  // successes and errors as toasts too: they show with the bar full/ignored too
  if (kind === 'ok') toast.success(msg)
  else if (kind === 'error') toast.error(msg)
}
onUnmounted(() => clearTimeout(statusTimer))
const busy = ref(false)
// The known rows and columns of each node, from the LAST preview that touched it: no
// extra query, and never saved in the flow (provide → node components).
// `rows` is missing when only the columns are known (`cols` request, limit 1).
const nodeStats = reactive<Record<string, NodeStats>>({})
provide('nodeStats', nodeStats)

// ── Which nodes have their result in the step cache (a halo on the node) ────────
// Asked of the server, which computes the fingerprints previews use, for the
// editor's engine. Guessing from previews would show haloes that are not true: a
// copy can give way to previews, expire after a day, or come from another user.
const cachedNodes = reactive(new Set<string>())
provide('nodeCached', cachedNodes)

// ── A tick on the node, for as long as the bar says an outcome that went well: an Output whose
// run has succeeded, a step whose copy a preview has just put in the cache ──
const { ticked: tickedNodes, tick } = useTicks(STATUS_OK_MS)
provide('nodeTicked', tickedNodes)
// The step the last run stopped at, with what the engine said of it: marked until the next run, or
// until the step itself changes
const failedNodes = reactive(new Map<string, string>())
provide('nodeFailed', failedNodes)
// The files on their way into a source (composables/fileLoads.ts), said on the source itself. One made for a
// file is part of the flow (what is saved, the history) from when the file is there
const fileLoads = createFileLoads({
  remove: (id) => {
    removeNodes(id, true)
    if (selectedId.value === id) selectedId.value = null
  },
})
provide(FILE_LOADS_KEY, fileLoads.at)
watch(() => (fileLoads.at.size ? getNodes.value.map((n) => n.id).join() : ''), () => fileLoads.keep((id) => !!findNode(id)))
onBeforeUnmount(() => fileLoads.dispose())
let cacheAsked = ''
let cacheTimer: number | undefined
let cacheLateTimer: number | undefined

function cacheChains() {
  const nodes = getNodes.value
  const edges = getEdges.value
  const chains: { node_id: string; bucket: string; input_key: string; operations: Operation[] }[] = []
  for (const n of nodes) {
    if (n.type !== 'operation' || n.parentNode) continue // a foreach body runs per iteration
    const { sourceNode, operations } = resolveChain(nodes, edges, n.id, scriptSources.value)
    if (!sourceNode?.data?.parquetKey || !operations.length) continue
    chains.push({ node_id: n.id, bucket: sourceNode.data.bucket ?? bucket, input_key: sourceNode.data.parquetKey, operations })
  }
  return chains
}

/** Marks the data edges that leave a cached node (`edge-cached`: dots passing, main.css). */
function syncCachedEdges() {
  for (const e of getEdges.value) {
    const on = edgeCacheClass(e.source, cachedNodes, {
      seq: (e.targetHandle as string) === 'seq-in',
      animated: !!e.animated,
    }) !== ''
    if ((typeof e.class === 'string' && e.class.split(/\s+/).includes('edge-cached')) !== on) {
      e.class = withEdgeCacheClass(e.class, on)
    }
  }
}
// An edge added or removed, or one that starts or stops being worked along, changes the marks; so
// does the set of cached nodes. The mark itself is in the key: an undo rebuilds the edges with the
// same ids and no class, and nothing else would say they are to be marked again.
watch(() => edgeCacheKey(getEdges.value, cachedNodes), syncCachedEdges)

// The first answer about a flow says how things stand, not what has just happened; and only the
// check after a preview may tick: an undo that brings back a step cached before has copied nothing.
let cacheKnown = false
let cachedAs = new Map<string, string>() // each cached node → the chain its copy is of: a step changed and computed again has a new one
async function refreshCacheStatus(force = false, afterPreview = false) {
  const chains = cacheChains()
  const asked = JSON.stringify([flowEngine.value, chains])
  if (!force && asked === cacheAsked) return
  cacheAsked = asked
  if (!chains.length) {
    cachedNodes.clear()
    cachedAs.clear()
    return
  }
  try {
    const res = await api.cacheStatus({ engine: flowEngine.value, chains })
    if (asked !== cacheAsked) return // the flow changed meanwhile: a newer answer is coming
    const chainOf = new Map(chains.map((c) => [c.node_id, JSON.stringify(c)]))
    if (afterPreview && (cacheKnown || flowId.value === null)) tick(res.cached.filter((id) => cachedAs.get(id) !== chainOf.get(id)))
    cachedAs = new Map(res.cached.map((id) => [id, chainOf.get(id) ?? '']))
    cacheKnown = true
    cachedNodes.clear()
    for (const id of res.cached) cachedNodes.add(id)
    syncCachedEdges()
  } catch {
    /* the halo is a hint: without an answer the nodes simply have none */
  }
}

function scheduleCacheStatus(delay = 600, force = false, afterPreview = false) {
  window.clearTimeout(cacheTimer)
  cacheTimer = window.setTimeout(() => refreshCacheStatus(force, afterPreview), delay)
}

// a preview's copy runs after its answer, at the lowest priority: ask again a little
// later, and once more after a while for a busy worker
function cacheCheckAfterPreview() {
  scheduleCacheStatus(1500, true, true)
  window.clearTimeout(cacheLateTimer)
  cacheLateTimer = window.setTimeout(() => refreshCacheStatus(true, true), 8000)
}
onUnmounted(() => {
  window.clearTimeout(cacheTimer)
  window.clearTimeout(cacheLateTimer)
})
// edge under the pointer: its component shows the removal «×»
const hoveredEdgeId = ref<string | null>(null)
provide('flowEdgeHovered', hoveredEdgeId)
// from the stroke to the «×» the pointer leaves the edge a moment before entering the
// button: without a tolerance the «×» would vanish under the cursor
let edgeLeaveTimer: number | undefined
onEdgeMouseEnter(({ edge }) => {
  window.clearTimeout(edgeLeaveTimer)
  hoveredEdgeId.value = edge.id
})
onEdgeMouseLeave(({ edge }) => {
  window.clearTimeout(edgeLeaveTimer)
  edgeLeaveTimer = window.setTimeout(() => {
    if (hoveredEdgeId.value === edge.id) hoveredEdgeId.value = null
  }, 250)
})

const preview = ref<PreviewResult | null>(null)
const previewLoading = ref(false)
const previewError = ref('')
// why there is no preview when it is not an error (the nodes after a Script node)
const previewNote = ref('')
// Whose rows `preview` holds, and the node being computed now (null: nothing in flight). The
// grid never passes a node's rows off as another's: from the click on, the rows of the node
// before are dimmed and the summary names the node being computed (critique of 2026-11-08:
// Group by selected, the Pivot's table on screen for a second and a half).
const previewNodeId = ref<string | null>(null)
const computingNodeId = ref<string | null>(null)
const computeStartedAt = ref(0)
const clock = ref(0) // ticks while something computes: the elapsed seconds
let clockTimer: ReturnType<typeof setInterval> | undefined
const previewMs = ref(0) // how long the preview on screen took (0: from this page's memory)
const rowCount = ref<RowCount>({ state: 'none' })
// «Computing…» said only past a short wait: a quick answer does not flash it (the rows
// before dim at once all the same)
const COMPUTING_WORD_MS = 300
const computingWord = ref(false)
let computingWordTimer: ReturnType<typeof setTimeout> | undefined
// the node whose preview was cancelled: «Compute again» in the grid's place
const cancelledNodeId = ref<string | null>(null)
// The step's column profile (nulls, distinct values, min and max): asked after the rows and
// their count, dropped as soon as the person looks elsewhere, like the count
const profile = ref<ProfileResult | null>(null)
const profileState = ref<'none' | 'loading' | 'done' | 'failed'>('none')
const profileError = ref('') // why the whole profile was not made, said in its place
// The previews and counts this tab has seen: a step opened again shows at once, without
// asking the server (whose step cache would still recompute the last step). Same engine,
// source, chain and limit, same answer; kept a few minutes, also when the editor is left.
const { previews: previewMemo, counts: countMemo, profiles: profileMemo, tops: topMemo } = memory
// when the rows on screen were read, if that was in a visit before this one: it is said beside them
const previewSeenAt = ref<number | null>(null)

// the nodes that run outside the engine and hand their output to the nodes after them
const STEP_TYPES = new Set(['script', 'container', 'model', 'model_predict', 'bayes_model'])
// the nodes only a run of the flow carries out (an orchestration on the server)
const CONTROL_TYPES = new Set(['refresh', 'runflow', 'script', 'container', 'model', 'model_predict', 'bayes_model'])
const selectedNode = computed(() => (selectedId.value ? findNode(selectedId.value) ?? null : null))
// a data edge leaves the selected node (not a sequence edge): a Script node must write its output
const selectedHasDataOut = computed(() => !!selectedId.value
  && getEdges.value.some((e) => e.source === selectedId.value && !String(e.sourceHandle ?? '').startsWith('seq')))
const firstSource = computed(() => getNodes.value.find((n) => n.type === 'source'))
const canRun = computed(
  () =>
    !!firstSource.value?.data?.parquetKey ||
    getNodes.value.some((n) => CONTROL_TYPES.has(n.type ?? '')),
)

// ── Saved flow (persisted in the gateway) ───────────────────────────────
const flowId = ref<number | null>(route.query.flow ? Number(route.query.flow) : null)
// What the editor asks first, before its other questions stand in the browser's queue: the flow
// (asked at the click already, when a click led here) and the catalog its sources are read from
const kept = flowId.value === null ? undefined : memory.flows.get(`${flowId.value}`)
const askFlow = () => flowsApi.get(flowId.value!)
let flowAsked: Promise<FlowDetail> | null = flowId.value === null ? null : takeFlow(flowId.value, askFlow)
flowAsked?.catch(() => { /* said when it is read, below */ })
const datasources = ref<DatasourceInfo[]>(memory.datasources)
const catalogAsked = refreshDatasources()
// who ELSE has this flow open: whoever saves last overwrites, so a warning
const { others: alsoOpenBy } = useFlowPresence(flowId)
// Script nodes: the environments this person may write them for (the palette offers
// the node only when there is one)
const scriptingEditor = useScriptingEditor()
const scriptingAvailable = scriptingEditor.available
onMounted(() => { scriptingEditor.load(true) })
// Container nodes: the registries this person may take images from (the palette offers
// the node only when there is one)
const registriesEditor = useRegistriesEditor()
const containersAvailable = registriesEditor.available
onMounted(() => { registriesEditor.load(true) })
// Model nodes: the groups the administrator turned on and this person may use (the palette offers
// the Models group only for those; the nodes of the others are greyed out with the reason)
const modelGroups = useModelGroups()
onMounted(() => { modelGroups.load(true) })
// the texts of the preview after a step node, by its kind
function stepTexts(nodeId: string): string {
  const type = findNode(nodeId)?.type
  return type === 'container' ? 'containers.node' : type === 'model' || type === 'model_predict' || type === 'bayes_model' ? 'models.node' : 'scripting.node'
}

// What each Script or Container node wrote last (a run of the flow, or «Run» in its panel): the
// nodes after it preview from that. Read when the flow opens, after a save, after a
// trial.
const scriptOutputs = ref<ScriptOutputs>({})
const fmt = useFormat()
const fmtWhen = fmt.dateTime
const scriptSources = computed(() => Object.fromEntries(Object.entries(scriptOutputs.value)
  .filter(([, v]) => v.output).map(([k, v]) => [k, { bucket: v.output!.bucket, key: v.output!.key }])))
async function loadScriptOutputs() {
  if (flowId.value === null || !getNodes.value.some((n) => STEP_TYPES.has(n.type ?? ''))) return
  try {
    scriptOutputs.value = await scriptingEditor.outputs(flowId.value)
    refreshIfMoved()
  } catch { /* the nodes after a script just have no preview */ }
}

// «Run» of a Script or Container node: the SAVED flow runs it on the sample (saved first if there
// are changes), and the run is followed until it ends
// `check`: a Bayesian model node's prior predictive check, a trial of its own
interface ScriptTrial { runId: number | null; status: string; startedAt: number; error: string; check?: 'prior_predictive' }
const scriptTrials = reactive<Record<string, ScriptTrial>>({})
// a Bayesian model node's Report tab: the sampling's report or its prior predictive check's (per node, for this visit)
const reportViews = reactive<Record<string, StatModelView>>({})
async function runScriptNode(nodeId: string, check?: 'prior_predictive') {
  if (deniedToObserver()) return
  const live = scriptTrials[nodeId]
  if (live && (live.status === 'PENDING' || live.status === 'STARTED')) return // a second click while it starts
  scriptTrials[nodeId] = { runId: null, status: 'PENDING', startedAt: Date.now(), error: '', ...(check ? { check } : {}) }
  // a change made a moment ago (a field, a script picked) counts: the history settles
  // a change after a short quiet, and «Run» must not run the flow saved before it
  history.flush()
  if (dirty.value || flowId.value === null) await saveFlow()
  if (edited.value || flowId.value === null) { // not saved: saveFlow said why
    delete scriptTrials[nodeId]
    return
  }
  try {
    const { run_id } = await scriptingEditor.runNode(flowId.value, nodeId, check)
    scriptTrials[nodeId]!.runId = run_id
    // a network hiccup or a gateway restarting does not end the trial: a few failed
    // reads in a row do, and then the run page still has the truth
    let misses = 0
    const looks = createLooks({ cap: 2000 })
    while (!editorGone && await looks.next()) {
      let run
      try {
        run = await runsApi.get(run_id)
        misses = 0
      } catch (e) {
        if (++misses < 5) continue
        throw e
      }
      scriptTrials[nodeId]!.status = run.status
      if (run.status === 'SUCCESS' || run.status === 'FAILURE') {
        scriptTrials[nodeId]!.error = run.status === 'FAILURE' ? (run.error ?? '') : ''
        break
      }
    }
  } catch (e) {
    scriptTrials[nodeId] = { ...scriptTrials[nodeId]!, status: 'FAILURE', error: errMessage(e) }
  }
  if (editorGone) return
  await loadScriptOutputs()
  // the Report tab of a Bayesian model shows what was run last: the sampling, or the prior predictive check
  if (findNode(nodeId)?.type === 'bayes_model' && scriptTrials[nodeId]?.status === 'SUCCESS') reportViews[nodeId] = check ? 'prior' : 'posterior'
  invalidateColumns()
  invalidateStats(nodeId)
  if (selectedId.value) refreshForNode(selectedId.value)
}
const alsoOpenLabel = computed(() => {
  const mails = [...new Set(alsoOpenBy.value.map((o) => o.email))]
  return mails.length <= 2 ? mails.join(', ') : `${mails.slice(0, 2).join(', ')} +${mails.length - 2}`
})
const projectId = ref<number | null>(route.query.project ? Number(route.query.project) : null)
const flowName = ref(flowId.value === null ? t('flowEditor.unnamedFlow') : '')
// the flow's engine: chosen at creation (?engine=… from the Flows page) for a new flow,
// or loaded from flow.engine. Opening the editor without an explicit choice uses the
// user's FAVOURITE engine. Passed to preview/run and saved.
const { preferredEngine } = usePreferredEngine()
const flowEngine = ref<string>(route.query.engine ? String(route.query.engine) : preferredEngine.value)
// PRODUCTION engine (scheduled runs): informative only in the editor (badge); set from
// the Flows page or from the schedule dialog
const flowProductionEngine = ref<string | null>(null)
// the flow's options («save memory»): part of its definition, so of saves and of the history
const saveMemory = ref(false)
let otherOptions: Record<string, unknown> = {}

// preview/transform ALWAYS inject the current flow's engine. (`dataApi` alias: avoids the
// wrappers referencing themselves in the calls' replacements.)
const dataApi = api
// Four slots per editor — preview, columns, distinct values, chart: in each a new
// request knocks down the previous one (see usePreviewSlots).
const previewSlots = usePreviewSlots('ed')
onUnmounted(() => {
  // a refresh held in the 180 ms wait must not start any more either
  previewSeq++
  columnsSeq++
  previewSlots.cancelAll()
})
const apiPreview = (body: Parameters<typeof api.preview>[0], slot?: 'preview' | 'ahead' | 'cols' | 'chart' | `values:${string}`) =>
  previewSlots.preview({ ...body, engine: flowEngine.value }, slot)
const apiTransform = (body: Parameters<typeof api.transform>[0]) =>
  dataApi.transform({ ...body, engine: flowEngine.value })
const projectsList = ref<{ id: number; name: string }[]>(lastSeen('projects') ?? [])

// ── Nodes that make room (a step inserted in a chain), or are put in order (autoLayout) ──
// What follows an inserted step moves one step on (composables/useNodeSlide.ts). The saved form
// (and so the history: ONE step) holds where the nodes are going from the start.
const { settledPosition, slideNodes, stepAside, finishSlide, dropSlide } = useNodeSlide(findNode)
onNodeDragStart(finishSlide)
/** The canvas as the chain's rules read it (composables/flowChain.ts). */
function chainNodes(): ChainNode[] {
  return getNodes.value.map((n) => ({
    id: n.id, type: n.type, position: settledPosition(n), parentNode: n.parentNode,
    width: n.dimensions?.width || undefined, height: n.dimensions?.height || undefined,
  }))
}
const chainEdges = () => getEdges.value as unknown as ChainEdge[]

// serializes ONLY what is needed to rebuild the canvas (no internal Vue Flow state)
function serializeCanvas(): string {
  return JSON.stringify({
    nodes: getNodes.value.filter((n) => !fileLoads.unborn.has(n.id)).map((n) => ({
      id: n.id,
      type: n.type,
      position: settledPosition(n),
      data: n.data,
      // foreach container: its children say so (parentNode); a loop and a note keep their size
      ...(n.parentNode ? { parentNode: n.parentNode } : {}),
      ...((style) => style && { style })(boxStyle(n)),
    })),
    edges: getEdges.value.filter((e) => !fileLoads.unborn.has(e.source) && !fileLoads.unborn.has(e.target)).map((e) => ({
      id: e.id,
      source: e.source,
      target: e.target,
      sourceHandle: e.sourceHandle ?? null,
      targetHandle: e.targetHandle ?? null,
    })),
    options: writeFlowOptions({ saveMemory: saveMemory.value, others: otherOptions }),
  })
}

// ── Opening a saved flow (composables/flowOpening.ts) ──────────────────────
// Asked, then drawn; or, one this tab has had open, drawn at once as it was left and closed to
// changes until the server says that version is still the one.
let editorGone = false // the page was left: what is on its way has nowhere to go
onUnmounted(() => { editorGone = true })
let serverFlow: FlowDetail | null = kept?.flow ?? null // as the server gave it last
const { opening, check, ask: openFlow, again: openAgain } = createFlowOpening({
  kept,
  saved: flowId.value !== null,
  read: () => {
    const going = flowAsked ?? askFlow()
    flowAsked = null // «Try again» asks anew
    return going
  },
  dirty: () => { history.flush(); return dirty.value },
  gone: () => editorGone,
  draw: drawFlow,
  confirm: (f) => { adoptHead(f); loadScriptOutputs() },
  replace: replaceFlow,
  refuse: refuseFlow,
})
watch([opening, check], () => {
  if (toldClosed && status.value === toldClosed) status.value = null
  toldClosed = null
})
/** The canvas holds a copy whose version is not confirmed: to look at, not to change. */
const held = computed(() => opening.value === 'kept')
/** The version on the canvas is known, or cannot be: nothing is computed on one about to change. */
const versionSettled = () => new Promise<void>((done) => {
  if (opening.value === 'ready' || (held.value && check.value !== 'running')) return done()
  const stop = watch([opening, check], () => {
    if (opening.value !== 'ready' && check.value === 'running') return
    stop()
    done()
  })
})

/** What is said of a flow around its canvas: the name, the folder, the engines, whether it is published. */
function adoptHead(f: Omit<FlowDetail, 'definition'>) {
  flowName.value = f.name
  projectId.value = f.project_id
  flowEngine.value = f.engine || 'polars'
  flowProductionEngine.value = f.production_engine ?? null
  adoptPublishState(f)
  savedName.value = f.name
  if ('definition' in f) serverFlow = f as FlowDetail
}
/** The first time in this tab: the whole flow at once, in the place of the shape that waited for it. */
function drawFlow(f: FlowDetail) {
  loadBlocked.value = ''
  adoptHead(f)
  adoptReference = true
  fitView_ = true
  arriving.value = 'placing'
  applyDefinition(JSON.parse(f.definition || '{}'))
  selectedId.value = null
  history.reset() // a flow just loaded has nothing to undo
  setStatus(t('flowEditor.flowLoaded', { name: f.name }), 'ok', true)
  loadScriptOutputs()
  if (!getNodes.value.length) arriving.value = ''
  else setTimeout(flowArrived, 700) // a node that is never measured does not keep the others hidden
}
/** As it was left: no motion, nothing asked. Its preview is there too, when it was seen a short while ago. */
function drawKept(k: FlowKept) {
  adoptHead(flowSeenInLists(k.flow.id, window.history.state?.back) ?? k.flow)
  scriptOutputs.value = k.outputs
  adoptReference = true
  applyDefinition(JSON.parse(k.flow.definition || '{}'))
  history.reset()
  Object.assign(nodeColumns, k.columns)
  Object.assign(nodeStats, k.stats)
  for (const id of k.cached ?? []) cachedNodes.add(id)
  if (k.selected && findNode(k.selected)) {
    selectedId.value = k.selected
    selectOnCanvas(k.selected)
    refreshForNode(k.selected)
  }
}
/** It was changed elsewhere since it was left: what moved slides to its place, what is different glows. */
function replaceFlow(f: FlowDetail, { touched, moved }: FlowChanges) {
  adoptHead(f)
  adoptReference = true
  applyDefinition(JSON.parse(f.definition || '{}'))
  if (!reducedMotion()) {
    for (const m of moved) {
      const n = findNode(m.id)
      if (n) n.position = { ...m.from }
    }
  }
  slideNodes(moved.map((m) => ({ id: m.id, ...m.to })))
  glowOn(touched.filter((id) => findNode(id)))
  history.reset()
  cachedNodes.clear()
  for (const k of Object.keys(nodeColumns)) delete nodeColumns[k]
  invalidateStats()
  loadScriptOutputs()
  if (selectedId.value && findNode(selectedId.value)) {
    selectOnCanvas(selectedId.value)
    refreshForNode(selectedId.value)
  } else {
    selectedId.value = null
    clearPreview()
  }
  setStatus(t('flowOpening.changedMeanwhile'), 'info')
  toast.info(t('flowOpening.changedMeanwhile'), { key: 'flow-changed' }) // the bar has no room for it on most screens
}
/** It cannot be opened: nothing of it is shown, nor kept when it is gone or closed to this person. */
function refuseFlow(e: unknown) {
  if (!passingError(e)) forgetEditorMemory()
  loadBlocked.value = errMessage(e)
  retryOpen.value = passingError(e)
  setStatus(t('flowEditor.flowLoadFailed', { error: loadBlocked.value }), 'error')
  // nothing on the canvas: it is not a new flow, and nothing of this one is shown
  applyDefinition({ nodes: [], edges: [] })
  selectedId.value = null
  clearPreview()
}
const retryOpen = ref(false) // no answer came: the same question may have one
function openRefused() {
  loadBlocked.value = ''
  setStatus('', 'info')
  void openFlow()
}
// `placing`: on the canvas, not yet where it is looked at (its nodes are being measured); then it comes in, once
const arriving = ref<'' | 'placing' | 'in'>('')
function flowArrived() {
  if (arriving.value !== 'placing') return
  arriving.value = 'in'
  setTimeout(() => { arriving.value = '' }, 320)
}
/** What the next visit starts from. */
function keepFlow() {
  if (flowId.value === null || !serverFlow || loadBlocked.value || opening.value === 'asked') return
  history.flush()
  // left with changes that were not saved: what was known of the nodes is of those, not of the flow
  const asSaved = currentSnap.value === savedSnap.value
  memory.flows.set(`${flowId.value}`, {
    flow: serverFlow, view: getViewport(), selected: selectedId.value, outputs: scriptOutputs.value,
    ...(asSaved ? { columns: { ...nodeColumns }, stats: { ...nodeStats }, cached: [...cachedNodes] } : {}),
  })
}
onBeforeUnmount(keepFlow)

// Puts a definition on the canvas (the saved one, or a snapshot of the history).
// `keepCounters`: the ids' counters NEVER go back — after an undo a new node must not
// take again the id of one just gone, or it would inherit its cached columns and counts.
function applyDefinition(def: any, keepCounters = false) {
  dropSlide()
  // normalize: sources saved without a bucket (old/external flows) get the default one,
  // otherwise preview/run would start without a bucket (422)
  let nodes = (def.nodes ?? []).map((n: any) => {
    if (n.type === 'source') {
      const data = { ...n.data, bucket: n.data?.bucket ?? bucket }
      // source = catalog datasource: the saved key may be STALE (every refresh replaces the
      // snapshot and deletes the old blob) → it is always reattached to the catalog's current
      // snapshot
      const ds =
        data.datasourceId != null ? datasources.value.find((d) => d.id === data.datasourceId) : null
      if (ds && ds.key) {
        data.bucket = ds.bucket
        data.parquetKey = ds.key
        data.rows = ds.rows
        data.columns = ds.columns
        data.filename = ds.name
      }
      return { ...n, data }
    }
    if (n.parentNode) return { ...n, extent: 'parent' } // the children stay in the container
    return n
  })
  // Vue Flow wants the parents BEFORE the children in the array
  nodes = [...nodes.filter((n: any) => !n.parentNode), ...nodes.filter((n: any) => n.parentNode)]
  setNodes(nodes)
  const options = readFlowOptions(def) // none means off: nothing stays of the flow before
  saveMemory.value = options.saveMemory
  otherOptions = options.others
  // the SEQUENCE edges (targetHandle seq-in) get a class of their own to tell them apart
  // visually from the DATA flow (now they are all horizontal)
  setEdges((def.edges ?? []).map((e: any) => ({
    ...e,
    class: (e.targetHandle as string) === 'seq-in' ? 'edge-seq' : undefined,
  })))
  // realigns the counters to the loaded ids to avoid collisions on new nodes
  const maxN = (prefix: string) =>
    Math.max(0, ...(def.nodes ?? [])
      .filter((n: any) => String(n.id).startsWith(prefix))
      .map((n: any) => Number(String(n.id).slice(prefix.length)) || 0))
  const base = (current: number) => (keepCounters ? current : 0)
  opCounter = Math.max(base(opCounter), maxN('op-'))
  sourceCounter = Math.max(base(sourceCounter), maxN('src-'))
  outputCounter = Math.max(base(outputCounter), maxN('out-'), maxN('ctl-')) // out- and ctl- share the counter
  commentCounter = Math.max(base(commentCounter), maxN('cmt-'))
}

// ── Undo / redo ─────────────────────────────────────────────────────────
// The history sees the canvas in the same shape it is saved in: every change that
// changes `serializeCanvas()` becomes a step of its own (see useFlowHistory). It is not
// saved: it lives while the editor stays open.
const canUndo = ref(false)
const canRedo = ref(false)

// ── Unsaved changes ──────────────────────────────────────────────────────
// Before, one left the editor (Projects, Sign out, closing the tab) and the work
// vanished without a warning (audit 2026-10-11, F3). The comparison is between the
// history's still state and that of the last load or save; plus the name. An observer
// does not save: no warnings for them.
const savedSnap = ref<string | null>(null)
const currentSnap = ref<string | null>(null)
const savedName = ref('')
let adoptReference = true
// A NEW flow (never saved) also counts as unsaved as soon as it holds work: a
// source with data, a step, a link. Its reference state is adopted when the
// canvas first settles, and a choice made before that moment (a datasource picked
// right after the page appears, on a slow connection or by a script) became part
// of the reference: leaving then lost the work without a word (1.2.0
// getting-started run).
const newFlowHasWork = computed(() =>
  flowId.value === null &&
  (getEdges.value.length > 0 ||
    getNodes.value.some((n) => n.type !== 'source' || n.data?.datasourceId != null || !!n.data?.parquetKey)))
/** The flow, as it would be saved now, is not the one saved. */
const edited = computed(() =>
  !observerOnly.value && !gitManaged.value &&
  (newFlowHasWork.value ||
    (savedSnap.value !== null &&
      (currentSnap.value !== savedSnap.value || flowName.value.trim() !== savedName.value))))
// a file that is not there is no part of it yet: a save leaves it out, and says so
const filesOut = computed(() => fileLoads.missing())
const dirty = computed(() => edited.value || fileLoads.unborn.size > 0 || filesOut.value.coming.length > 0)
/** What a save has left out, in words; '' when it holds all there is on the canvas. */
function leftOut(): string {
  const { coming, refused } = filesOut.value
  if (refused.length) return t('flowFiles.savedWithout', { names: someNames(refused) }, refused.length)
  return coming.length ? t('flowFiles.savedBefore', { names: someNames(coming) }, coming.length) : ''
}
const someNames = (names: string[]) => names.slice(0, 3).join(', ') + (names.length > 3 ? ` +${names.length - 3}` : '')

const history = createFlowHistory({
  serialize: serializeCanvas,
  restore: restoreSnapshot,
  onChange: () => {
    canUndo.value = history.canUndo()
    canRedo.value = history.canRedo()
    currentSnap.value = history.current()
    // the first still state after a load (or a new flow) is the «saved» one: the sizes the
    // canvas takes after drawing the nodes are not changes
    if (adoptReference && currentSnap.value !== null) {
      savedSnap.value = currentSnap.value
      adoptReference = false
    }
  },
})
// under the hand that drags a node it changes with every pointer event and no step may close: it is not even written
const inHand = ref(false)
watch(() => inHand.value || serializeCanvas(), () => history.touch())
// a settled change of the flow (or of its engine) may change which nodes are cached
watch([currentSnap, flowEngine], () => scheduleCacheStatus())
// a key or a click of the person inside the settle window after an undo is a step of its own (see adoptSettled)
const adoptSettled = () => history.adoptSettled()
onMounted(() => {
  window.addEventListener('keydown', adoptSettled, true)
  window.addEventListener('pointerdown', adoptSettled, true)
})
onUnmounted(() => {
  window.removeEventListener('keydown', adoptSettled, true)
  window.removeEventListener('pointerdown', adoptSettled, true)
  history.dispose()
})

function restoreSnapshot(snapshot: string) {
  // preview and columns in flight concern a canvas that is no longer there
  previewSeq++
  columnsSeq++
  previewSlots.cancel('preview')
  previewSlots.cancel('cols')
  const def = JSON.parse(snapshot)
  // the sources whose file is still coming: no step knows them yet, they stay
  for (const { id, type, position, data } of getNodes.value) if (fileLoads.unborn.has(id)) def.nodes.push({ id, type, position, data })
  applyDefinition(def, true)
  for (const k of Object.keys(nodeColumns)) delete nodeColumns[k]
  invalidateStats()
  if (selectedId.value && !findNode(selectedId.value)) selectedId.value = null
  if (selectedId.value) {
    refreshForNode(selectedId.value)
  } else {
    clearPreview()
    inputColumns.value = []
    rightColumns.value = []
  }
}

function undo() {
  if (fileLoads.unborn.size && serializeCanvas() === filesLetGoOn) return fileLoads.forgetUnborn() // nothing done since: it is they that are called off
  if (history.undo()) setStatus(t('flowEditor.undone'), 'info')
}
function redo() {
  if (history.redo()) setStatus(t('flowEditor.redone'), 'info')
}

// the flow could not be opened (not found, or it runs images of a container registry
// this person has no access to): an empty canvas is never saved over it
const loadBlocked = ref('')

// Draft and published version: what the server says after a load or a save (a save answers with
// the flow, so «changes not published» follows every save without another call)
// A flow from Git is changed in the repository: here it opens, runs a preview, and does not save.
const gitManaged = ref(false)
const gitBranch = ref<string | null>(null) // the branch it follows
const publishedVersion = ref<number | null>(null)
const hasUnpublished = ref(true)
function adoptPublishState<F extends { published_version?: number | null; has_unpublished_changes?: boolean; git_managed?: boolean; git_branch?: string | null }>(f: F): F {
  gitManaged.value = !!f.git_managed
  gitBranch.value = f.git_managed ? (f.git_branch ?? null) : null
  publishedVersion.value = f.published_version ?? null
  hasUnpublished.value = f.has_unpublished_changes ?? true
  return f
}

// Returns whether the draft is saved (the publication waits for it). A save under way is not started
// twice: a second click (or Ctrl+S) gets the same answer, so a new flow is not created two times.
const saving = ref(false)
const { saved, tellSaved } = useSaved()
let savingNow: Promise<boolean> | null = null
function saveFlow(): Promise<boolean> {
  if (savingNow) return savingNow
  saving.value = true
  savingNow = saveFlowNow().finally(() => {
    saving.value = false
    savingNow = null
  })
  return savingNow
}
async function saveFlowNow(): Promise<boolean> {
  if (deniedToObserver()) return false
  if (gitManaged.value) return false
  // over a copy not confirmed yet, or an empty canvas waiting for its flow, nothing is ever written
  if (opening.value !== 'ready' && !loadBlocked.value) {
    deniedToGit()
    return false
  }
  if (loadBlocked.value) {
    setStatus(t('flowEditor.cannotSaveUnopened', { error: loadBlocked.value }), 'error')
    return false
  }
  if (projectId.value === null) {
    setStatus(t('flowEditor.chooseProjectToSave'), 'error')
    return false
  }
  if (!flowName.value.trim()) {
    setStatus(t('flowEditor.nameFlowPrompt'), 'error')
    return false
  }
  history.flush() // a change still «hot» is part of what is saved
  const definition = serializeCanvas()
  try {
    if (flowId.value !== null) {
      serverFlow = adoptPublishState(await flowsApi.update(flowId.value, { name: flowName.value.trim(), definition: definition }))
    } else {
      const f = await flowsApi.create(projectId.value, {
        name: flowName.value.trim(),
        definition: definition,
        engine: flowEngine.value,
      })
      flowId.value = f.id
      serverFlow = f
      adoptPublishState(f)
      router.replace({ query: { flow: String(f.id) } }) // the URL now points at the saved flow
    }
    savedSnap.value = currentSnap.value = definition
    savedName.value = flowName.value.trim()
    const without = leftOut()
    if (without) {
      setStatus(without, 'info')
      toast.warning(without, 'flow-files')
    } else {
      tellSaved()
      setStatus(t('flowEditor.flowSaved', { name: flowName.value.trim() }), 'ok')
    }
    loadScriptOutputs() // a saved change of code makes the scripts' outputs stale
    return true
  } catch (e) {
    setStatus(t('flowEditor.saveFailed', { error: errMessage(e) }), 'error')
    return false
  }
}

// ── Tests of the flow (the «Tests» tab) ─────────────────────────────────────
// The tests run on the SAVED draft, while their rows and expected result are taken from the canvas:
// what the canvas holds is saved first, and nothing goes on when that fails. A flow from Git is not saved.
async function saveBeforeTests(): Promise<boolean> {
  if (gitManaged.value || observerOnly.value) return true
  history.flush()
  if (flowId.value === null) return false
  if (dirty.value) return await saveFlow()
  return true
}
// The nodes a test may check (every step of the canvas, not its comments) and the sources it brings
// rows for (those with data: a source with no file has no row to take).
const testNodes = computed(() =>
  getNodes.value.filter((n) => n.type !== 'comment' && !n.parentNode).map((n) => ({ id: n.id, label: nodeName(n.id) })))
const testSources = computed(() =>
  getNodes.value.filter((n) => n.type === 'source' && n.data?.parquetKey).map((n) => ({ id: n.id, label: nodeName(n.id) })))
/** The first rows of a source node, read as its preview reads them, with the columns' types. */
async function readTestSource(nodeId: string, limit: number): Promise<TestSourceRows> {
  const node = findNode(nodeId)
  if (!node?.data?.parquetKey) throw new Error(t('flowTests.sourceNoData', { name: nodeName(nodeId) }))
  const res = await apiPreview({
    bucket: node.data.bucket ?? bucket,
    input_key: node.data.parquetKey,
    operations: [],
    limit: Math.min(limit, MAX_TEST_ROWS),
  }, 'cols')
  return {
    columns: res.columns.map((c) => ({ name: c.name, dtype: c.dtype })),
    rows: rowsAsArrays(res.columns, res.rows, MAX_TEST_ROWS),
  }
}
/** The node's result over the test's rows (its sources' files swapped for them), as the expected result. */
async function readTestResult(nodeId: string, test: FlowTestOut, limit: number): Promise<TestExpected> {
  // as the gateway runs a test: the sources' filters apply (the test rows are taken before them),
  // the editor's sample does not
  const unsampled = getNodes.value.map((n) => (n.type === 'source' ? { ...n, data: { ...n.data, sample: { mode: 'off' } } } : n))
  const { sourceNode, operations } = resolveChain(unsampled, getEdges.value, nodeId, scriptSources.value)
  if (!sourceNode?.data?.parquetKey) throw new Error(t('flowTests.sourceNoData', { name: nodeName(nodeId) }))
  const byKey: Record<string, { bucket: string; key: string }> = {}
  for (const n of getNodes.value) {
    const s = test.sources[n.id]
    if (n.type === 'source' && n.data?.parquetKey && s) byKey[n.data.parquetKey as string] = { bucket: s.bucket, key: s.key }
  }
  const own = byKey[sourceNode.data.parquetKey as string]
  if (!own) throw new Error(t('flowTests.noTestRows', { name: nodeName(sourceNode.id) }))
  const res = await apiPreview({
    bucket: own.bucket,
    input_key: own.key,
    operations: swapSources(operations, byKey),
    limit: MAX_TEST_ROWS,
  }, 'cols')
  if (res.truncated || res.row_count > limit) throw new Error(t('flowTests.resultTooBig', { n: limit }))
  return { columns: res.columns.map((c) => c.name), rows: rowsAsArrays(res.columns, res.rows, limit) }
}

// «Publish»: the draft (saved first when it has unsaved changes) becomes what the schedule runs.
const publishOpen = ref(false)
const publishing = ref(false)
const publishMessage = ref('')
// its tick, beside the name, for a moment: a flow found published wears none
const justPublished = ref(false)
// the tests that stopped the publication (409), and the reason an administrator gives to publish all the same
const publishRefused = ref<PublishRefusal | null>(null)
// a publication runs every test: the Tests panel reads their outcomes again after one
const testsRefresh = ref(0)
const forceReason = ref('')
const canPublish = computed(() => !observerOnly.value && flowId.value !== null)
// nothing to publish: the draft is the published version (the server would answer 200 all the same)
const nothingToPublish = computed(() => publishedVersion.value !== null && !hasUnpublished.value && !dirty.value)
async function startPublish() {
  if (!canPublish.value || nothingToPublish.value || saving.value || opening.value !== 'ready') return
  history.flush()
  if (dirty.value && !(await saveFlow())) return // not saved: saveFlow said why, nothing is published
  if (publishedVersion.value !== null && !hasUnpublished.value) { setStatus(t('flowPublish.nothingToPublish'), 'info'); return }
  publishMessage.value = ''
  publishRefused.value = null
  forceReason.value = ''
  publishOpen.value = true
}
async function confirmPublish(force = false) {
  if (flowId.value === null || publishing.value) return
  if (force && !forceReason.value.trim()) return
  publishing.value = true
  const draft = savedSnap.value // what the tests run on
  try {
    const f = await flowsApi.publishFlow(flowId.value, publishMessage.value, force ? forceReason.value : '')
    testsRefresh.value++
    testsOnCanvas.published(force)
    serverFlow = f
    adoptPublishState(f)
    publishOpen.value = false
    justPublished.value = true
    setTimeout(() => { justPublished.value = false }, 4000)
    waveAlong(getEdges.value, 'var(--accent)')
    toast.success(t('flowPublish.published', { n: f.published_version ?? '' }))
  } catch (e) {
    const refusal = publishRefusal(e)
    if (refusal) {
      publishRefused.value = refusal // the window stays open and says what failed
      testsRefresh.value++
      void testsOnCanvas.refused(refusal.tests, draft, () => publishOpen.value)
    }
    else toast.error(errMessage(e))
  } finally {
    publishing.value = false
  }
}

// Leaving with unsaved changes asks what to do: stay, leave without saving, save and
// leave. It holds for every navigation of the app; closing the tab or reloading goes
// through the browser's warning.
const leaveOpen = ref(false)
let decideLeaving: ((leave: boolean) => void) | null = null
let leaveConfirmed = false
function askToLeave(): Promise<boolean> {
  history.flush()
  if (!dirty.value) return Promise.resolve(true)
  leaveOpen.value = true
  return new Promise((resolve) => { decideLeaving = resolve })
}
function answerLeaving(leave: boolean) {
  leaveOpen.value = leaveWaits.value = false
  if (leave) leaveConfirmed = true
  decideLeaving?.(leave)
  decideLeaving = null
}
// «Save and leave» with files on their way waits for them, in its window; one that is refused meanwhile
// is said there, and leaving without it is asked again
const leaveWaits = ref(false)
async function saveAndLeave() {
  if (filesOut.value.coming.length) {
    leaveWaits.value = true
    await new Promise<void>((done) => {
      const stop = watch([() => filesOut.value.coming.length, leaveWaits], ([coming, waits]) => { if (!coming || !waits) { stop(); done() } })
    })
    if (!leaveWaits.value || editorGone) return // closed meanwhile
    leaveWaits.value = false
    if (filesOut.value.refused.length) return
  }
  history.flush()
  if (edited.value) await saveFlow()
  answerLeaving(!edited.value) // when the save did not succeed one stays, with the message in sight
}
// a sign-out the account wanted (for inactivity) does not ask about the changes: the
// session is closed already, and the dialog would hang on a save answering 401. A
// session lost for another reason (expired, revoked) still asks.
const wantedLeave = useLeaving()
onBeforeRouteLeave(() => (leaveConfirmed || wantedLeave.value ? true : askToLeave()))
// another flow opened from here replaces this editor (pages/editor.vue): the same question
onBeforeRouteUpdate((to, from) =>
  !opensAnotherFlow(to.query, from.query, flowId.value) || leaveConfirmed || wantedLeave.value ? true : askToLeave())
// which flow is open, for pages/editor.vue to tell a first save from another flow
const shownFlow = useState<number | null>('editor.shownFlow', () => null)
watch(flowId, (id) => { shownFlow.value = id }, { immediate: true })
// signing out of the account goes through here BEFORE removing the session: a «stay»
// after the logout would leave the editor open without a session
async function leave() {
  if (!(await askToLeave())) return
  leaveConfirmed = true
  logout()
}
function browserWarning(e: BeforeUnloadEvent) {
  history.flush()
  if (!dirty.value) return
  e.preventDefault()
  e.returnValue = ''
}
onMounted(() => window.addEventListener('beforeunload', browserWarning))
onUnmounted(() => window.removeEventListener('beforeunload', browserWarning))

// The view fits when the loaded nodes have their sizes: fitting it at start (before the
// flow arrives from the server) zoomed to 2× on emptiness. `maxZoom: 1`: a small flow
// stays at natural size.
let fitView_ = false
onNodesInitialized(() => {
  if (!fitView_) return
  fitView_ = false
  fitReadable()
  flowArrived()
})
// A flow too long to be read whole does not open as a row of unreadable rectangles (twelve
// nodes fitted at 0.35): it opens at the zoom nodes are read at, on its END — the outputs,
// where the result is and the next step goes — and the rest is in the minimap. A flow that
// fits at a legible zoom is fitted whole, as before. The Controls' «fit view» button still
// shows everything.
function fitReadable(duration = 0) {
  const rects = getNodes.value
    .filter((n) => !n.parentNode && !n.hidden && (n.dimensions?.width ?? 0) > 0)
    .map((n) => ({ id: n.id, x: n.position.x, y: n.position.y, width: n.dimensions.width, height: n.dimensions.height }))
  const ends = new Set(flowEndIds(chainNodes(), chainEdges()))
  const pane = paneSize.value
  // the minimap sits bottom right: on a pane wide enough the flow's end stops at its left
  const at = openingViewport(rects, rects.filter((r) => ends.has(r.id)), pane, { marginRight: pane.width > 760 ? 220 : 48 })
  if (reducedMotion()) duration = 0
  if (at) setViewport(at, { duration })
  else fitView({ padding: 0.15, maxZoom: 1, duration })
}

// ── The assistant beside the node panel ───────────────────────────────────
// A second tab of the right panel, when the installation has an AI model and the
// user may change flows. What it builds comes back as a whole canvas, applied here
// as one Undo step; the nodes it touched glow for a moment.
const aiStatus = ref<AiStatus | null>(null)
const aiReady = computed(() => !!aiStatus.value?.enabled && !!aiStatus.value.models.length && !observerOnly.value && !gitManaged.value)
const rightTab = ref<'node' | 'assistant'>('node')
// the node the user is pointing the assistant at: not the empty source a new flow starts with
const assistantSelection = computed(() => {
  const n = selectedNode.value
  if (!n) return null
  if (n.type === 'source' && n.data?.datasourceId == null && !n.data?.parquetKey) return null
  return n.id
})
onMounted(async () => {
  try {
    aiStatus.value = await useAi().status()
  } catch {
    aiStatus.value = null // no assistant: the panel stays as it was
  }
})

// the ids this editor has handed out: the assistant numbers its nodes after them
const assistantCounters = () => ({ 'op-': opCounter, 'src-': sourceCounter, 'out-': outputCounter })

/** These nodes glow for a moment, `after` so many ms: something else than this hand changed them. */
function glowOn(ids: string[], after = 0) {
  const glow = (on: boolean) => {
    for (const id of ids) {
      const n = findNode(id)
      if (n && (on || n.class === 'ai-touched')) n.class = on ? 'ai-touched' : undefined
    }
  }
  setTimeout(() => glow(true), after)
  setTimeout(() => glow(false), after + 2600)
}

function applyAssistant(change: { definition: string; touched: string[] }) {
  if (held.value) return
  let def: any
  try {
    def = JSON.parse(change.definition)
  } catch {
    return
  }
  history.flush() // what the user was doing stays a step of its own
  const existing = new Set(getNodes.value.map((n) => n.id))
  const linked = new Set(getEdges.value.map((e) => e.id))
  // the assistant does not change the options: they are the canvas's, switched meanwhile or not
  def.options = writeFlowOptions({ saveMemory: saveMemory.value, others: otherOptions })
  applyDefinition(def, true)
  invalidateColumns()
  invalidateStats()
  const touched = change.touched.filter((id) => findNode(id))
  const added = touched.filter((id) => !existing.has(id))
  // what was drawn while the assistant worked becomes its nodes where it is; what is new and was
  // not is built in front of the person, from its first step to its last; then all that was touched glows
  const drawn = assistantSketch.land(added)
  const rest = added.filter((id) => !drawn.ids.has(id))
  let built = drawn.ms
  if (rest.length && canvasEl.value && !reducedMotion()) {
    const fresh = getEdges.value.filter((e) => !linked.has(e.id) && !drawn.ids.has(e.target))
    built = Math.max(built, buildFlow(canvasEl.value, runWave(fresh), { nodes: rest, edges: fresh.map((e) => e.id) }))
  }
  glowOn(touched, built)
  const last = touched[touched.length - 1]
  if (last) {
    // as a click on it would: its settings in the panel, its rows in the grid
    selectedId.value = last
    refreshForNode(last)
  }
  // new nodes are placed beside the ones they read, possibly out of view: show the flow
  // whole once they are measured (fitView leaves out a node it cannot measure yet)
  if (added.length) fitWhenMeasured(added)
}

function fitWhenMeasured(ids: string[], frames = 30) {
  const measured = ids.every((id) => (findNode(id)?.dimensions?.width ?? 0) > 0)
  if (measured || frames <= 0) fitReadable(300)
  else requestAnimationFrame(() => fitWhenMeasured(ids, frames - 1))
}

// what a preview needs before it is asked: the development sample, and the catalog's current files
let settle: () => void
const settledIn = new Promise<void>((done) => { settle = done })
onMounted(async () => {
  if (kept) drawKept(kept)
  else if (flowId.value !== null) {
    const known = flowSeenInLists(flowId.value, window.history.state?.back)
    if (known) adoptHead(known)
  }
  void openFlow().then(() => { refreshIfMoved(); pointAtFailure(); void takeUpRuns() })
  // side by side, one round trip instead of five in a row: the app's settings (the
  // automatic development sample must be known BEFORE the first preview), the operations,
  // the projects' list (the toolbar's selector AND the run dialog), the catalog, who is here
  const [, ops] = await Promise.all([
    useAppInfo().load(),
    api.operations().then((o) => ({ ok: true as const, o }), (e) => ({ ok: false as const, e })),
    readSeen('projects', () => projectsApi.list()).then((p) => { projectsList.value = p }, () => { projectsList.value = [] }),
    catalogAsked,
    signedIn.value ? null : fetchMe(),
  ])
  settle()
  if (!ops.ok) {
    operationsLost.value = true
    setStatus(t('flowEditor.backendUnreachable', { error: errMessage(ops.e) }), 'error')
    return
  }
  operations.value = memory.operations = ops.o
  refreshConnections() // for the Output node: may come later, does not block the load
  refreshFlows() // for the "Run flow" node
  if (editorGone) return
  whenIdle(() => { if (!editorGone) for (const get of Object.values(LATER)) get().catch(() => { /* asked again when it is chosen */ }) })
  if (flowId.value === null && route.query.ds) {
    // «New flow from here» (Explore's datasource panel, ?ds=<id>): the source starts on that
    // datasource, as if picked in its panel — part of the starting canvas, not a change
    const fromDs = Number(route.query.ds)
    const ds = Number.isInteger(fromDs) && fromDs > 0 ? datasources.value.find((d) => d.id === fromDs) : undefined
    if (ds) {
      updateNodeData(SOURCE_ID, {
        datasourceId: ds.id, datasetId: null, bucket: ds.bucket, parquetKey: ds.key,
        filename: ds.name, sheet: null, rows: ds.rows, columns: ds.columns,
      })
    }
  }
  if (flowId.value === null) {
    // new flow: it starts from the initial canvas, which is also the «saved» reference,
    // and so is its starting name (before: '' against «Untitled flow», and leaving an
    // untouched new flow asked about «unsaved changes»)
    savedName.value = flowName.value.trim()
    adoptReference = true
    fitView_ = true
    history.reset()
  }
})

// ── Datasource catalog (for the source node's picker) ────────────────
// (`datasources`, declared where it is first asked)
// the data contract state of each datasource, for the icon on the source nodes
provide('datasourceContracts', computed(() => new Map(datasources.value.filter((d) => d.contract).map((d) => [d.id, d.contract!] as const))))

// Reattaches the datasource sources already on the canvas to the catalog's CURRENT
// snapshot: the key in the node may be STALE (a refresh/overwrite replaces the snapshot
// and deletes the old blob) and the preview would use it → 404. It does it by id, as the
// server-side scheduler. It covers the nested sources too (join/foreach): they are all
// 'source' nodes. While the canvas is empty it does nothing, and applyDefinition sees to
// it; then every refresh of the catalog synchronizes again.
function syncSourceKeys() {
  let changed = false
  for (const n of getNodes.value) {
    if (n.type !== 'source' || n.data?.datasourceId == null) continue
    const ds = datasources.value.find((d) => d.id === n.data.datasourceId)
    if (ds && ds.key && (n.data.parquetKey !== ds.key || n.data.bucket !== ds.bucket)) {
      updateNodeData(n.id, { bucket: ds.bucket, parquetKey: ds.key, rows: ds.rows, columns: ds.columns })
      changed = true
    }
  }
  if (changed) { invalidateColumns(); invalidateStats() } // the chains downstream must be recomputed on the new snapshot
}

async function refreshDatasources() {
  try {
    datasources.value = memory.datasources = await dsApi.list()
    // a flow just put on the canvas: its first still state is yet to come, and takes the new keys in
    // (closed now, it would be the canvas before its nodes were measured)
    if (adoptReference) {
      syncSourceKeys()
      refreshIfMoved()
      return
    }
    // reattaching a source to its new snapshot is not a user's change: undoing it would
    // bring back a key that no longer exists, and it leaves nothing to save
    history.flush()
    const clean = currentSnap.value === savedSnap.value
    const before = serializeCanvas()
    history.quietly(syncSourceKeys)
    if (clean && serializeCanvas() !== before) adoptReference = true
    refreshIfMoved()
  } catch { /* the list read before stays, if there is one */ }
}

// ── Usable connections (for the Output node towards a database) ──────────
const connectionsList = ref<ConnectionInfo[]>(lastSeen('editor connections') ?? [])
async function refreshConnections() {
  try {
    connectionsList.value = await readSeen('editor connections', () => connApi.list())
  } catch {
    connectionsList.value = []
  }
}

// ── Flows (for the "Run flow" node's picker) ─────────────────────────────
const flowsList = ref<{ id: number; name: string; project_id: number }[]>([])
async function refreshFlows() {
  try {
    flowsList.value = (await readSeen('editor flows', () => flowsApi.list())).map((f) => ({ id: f.id, name: f.name, project_id: f.project_id }))
  } catch {
    flowsList.value = []
  }
}

// ── Canvas events ─────────────────────────────────────────────────────────
// Nodes downstream of `fromId` along the DATA edges (fromId included): their counts no
// longer hold when the chain upstream changes.
function invalidateStats(fromId?: string, columnsToo = false) {
  if (!fromId) {
    for (const k of Object.keys(nodeStats)) if (findNode(k)?.type !== 'source') delete nodeStats[k]
    return
  }
  const seen = new Set<string>()
  const queue = [fromId]
  while (queue.length) {
    const id = queue.shift()!
    if (seen.has(id)) continue
    seen.add(id)
    delete nodeStats[id]
    if (columnsToo && findNode(id)?.type !== 'source') delete nodeColumns[id]
    for (const e of getEdges.value) {
      if (e.source === id && (e.targetHandle as string) !== 'seq-in') queue.push(e.target)
    }
  }
}

function removeEdgeById(id: string) {
  if (deniedToGit()) return
  const edge = getEdges.value.find((e) => e.id === id)
  if (!edge) return
  const isSeq = (edge.targetHandle as string) === 'seq-in'
  removeEdges([id])
  if (hoveredEdgeId.value === id) hoveredEdgeId.value = null
  if (isSeq) return
  // without that edge the node downstream (and all that follows) has another input
  invalidateColumns()
  invalidateStats(edge.target)
  if (selectedId.value) refreshForNode(selectedId.value)
}
provide('flowEdgeRemove', removeEdgeById)

// ── Linking two steps by hand ─────────────────────────────────────────────
// The gesture (what may be linked, the lights, the magnet, the thread) is composables/useFlowLink.ts
// and components/edges/LinkThread.vue; here is what it comes to.
const canvasEl = ref<HTMLElement | null>(null)
const link = useFlowLink(flowStore, canvasEl, { begin: () => history.flush(), link: linkNodes, step: openMenuOnThread })

/** An edge drawn, or one whose end was taken elsewhere (`moving`): one change, one step of the history. */
function linkNodes({ source, target, sourceHandle, targetHandle, moving }: LinkMade) {
  if (deniedToGit()) return
  const seq = isSequenceHandle(targetHandle)
  const old = getEdges.value.find((e) => e.id === moving)
  const id = `e-${source}-${targetHandle || 'left'}-${target}`
  // data: one edge per input. Sequence: several predecessors are valid, only a twin is removed
  const gone = new Set([...linkReplaces(chainEdges(), { source, target, targetHandle }), ...(old ? [old.id] : [])])
  if (gone.size) removeEdges([...gone])
  addEdges({ id, source, target, sourceHandle: sourceHandle ?? undefined, targetHandle: targetHandle ?? undefined, class: seq ? 'edge-seq' : undefined })
  // the two are joined: the input takes the thread, and a light goes along the new edge once it is drawn
  requestAnimationFrame(() => {
    waveAlong(getEdges.value.filter((e) => e.id === id), 'var(--accent)', [source])
    beat(target, targetHandle)
  })
  if (seq) return autolinkRefreshToSource(source, target)
  // only the DATA edges change the columns downstream; the sequence does not
  invalidateColumns()
  invalidateStats(target)
  if (old && old.target !== target) invalidateStats(old.target)
  // what is on screen after it is the node that was linked: its settings, its rows, the canvas' selection
  if (selectedId.value !== target) {
    selectedId.value = target
    selectOnCanvas(target)
  }
  refreshForNode(target)
}
/** The handle that has just taken an edge, once. */
function beat(nodeId: string, handle: string | null) {
  if (reducedMotion()) return
  link.handleEl(nodeId, handle, 'target')?.animate(
    [{ scale: 1.75, boxShadow: '0 0 0 4px color-mix(in srgb, var(--accent) 45%, transparent)' }, { scale: 1, boxShadow: '0 0 0 9px transparent' }],
    { duration: 260, easing: 'cubic-bezier(0.16, 1, 0.3, 1)' },
  )
}

// A thread let go on the empty canvas: the menu of steps opens there, with the thread still held, and
// the step chosen is born at its end, linked already.
let threadDrop: LinkDrop | null = null
function openMenuOnThread(drop: LinkDrop): boolean {
  if (loadBlocked.value || !shortcutItems.value.length || !canvasEl.value || deniedToGit()) return false
  setQuickActions(null)
  threadDrop = drop
  quickMenu.value?.show(drop.screen, canvasBounds())
  return true
}
// about half a node's height: its handle comes to stand where the thread ends
const NODE_HALF = 34
const NODE_WIDE = 176
function addStepOnThread(opType: string, { from, at }: LinkDrop) {
  const near = findNode(from.node)
  if (!near) return link.done()
  const box = near.parentNode ? findNode(near.parentNode) : undefined
  const forward = from.type === 'source'
  const place = { x: at.x - (forward ? 0 : NODE_WIDE) - (box?.position.x ?? 0), y: at.y - NODE_HALF - (box?.position.y ?? 0) }
  // let go nearly in line with the step it comes from: in line
  if (Math.abs(place.y - near.position.y) < 20) place.y = near.position.y
  if (box) { // a step of a loop stands in its box, under its title
    place.x = Math.max(8, Math.min(place.x, box.dimensions.width - NODE_WIDE - 8))
    place.y = Math.max(44, Math.min(place.y, box.dimensions.height - 2 * NODE_HALF - 8))
  }
  let id: string | null
  if (forward) id = addStep(near.id, opType, defaultParams(opType), { branch: true, at: place })
  else {
    // pulled out of an input: the step is one more before it, reading what the input read
    const read = getEdges.value.find((e) => e.target === near.id && (e.targetHandle || 'left') === (from.handle || 'left'))
    if (read) id = addStep(read.source, opType, defaultParams(opType), { edgeId: read.id, at: place })
    else {
      history.flush()
      id = `op-${++opCounter}`
      addNodes({ id, type: 'operation', position: place, ...(box ? { parentNode: box.id, extent: 'parent' as const } : {}), data: { opType, params: defaultParams(opType) } })
      addEdges({ id: `e-${id}-${from.handle || 'left'}-${near.id}`, source: id, target: near.id, sourceHandle: 'out', targetHandle: from.handle ?? undefined })
      invalidateStats(near.id, true)
      selectedId.value = id
      refreshForNode(id)
      nextTick(() => selectOnCanvas(id!))
    }
  }
  if (!id) return link.back()
  link.landed(id, () => beat(forward ? id! : near.id, forward ? 'left' : from.handle))
}

// The same from the keyboard («c»): the steps the selected one may be linked to, in a list; the one
// the list is on is lit on the canvas, with its thread drawn.
const linkPicker = ref<InstanceType<typeof LinkPicker> | null>(null)
function openLinkPicker() {
  const id = selectedId.value
  if (!id || !findNode(id) || opening.value !== 'ready' || gitManaged.value) { if (id) deniedToGit(); return }
  camera.stay()
  if (!linkPicker.value?.show(id)) setStatus(t('flowLink.nowhere', { name: nodeName(id) }), 'info')
}
/** Which words name a node's two inputs (`flowLink.input`). */
const inputKind = (id: string) => {
  const n = findNode(id)
  return n?.type === 'foreach' ? 'foreach' : n?.data?.opType === 'union' ? 'union' : 'join'
}

// ── A step taken over a link goes into it ─────────────────────────────────
// The links that open and the nodes that make room are composables/useFlowSplice.ts; here is what it
// comes to. A drag is ONE step of the history with what it made: nothing is recorded under the hand.
const splice = useFlowSplice(flowStore, canvasEl, {
  plan: (edgeId, id, at) => {
    const edge = getEdges.value.find((e) => e.id === edgeId)
    return edge ? planStep(chainNodes(), chainEdges(), edge.source, id ?? ' ', { edgeId, at: id ? { ...findNode(id)!.position } : inSpaceOf(edge.source, at), snap: true }) : null
  },
  aside: (plan) => {
    const box = plan?.resize && findNode(plan.resize.id)
    if (!plan || !box) return stepAside(plan?.moves ?? [])
    // a loop widens once the step is in: until then they move as far as its border
    const over = plan.resize!.width - box.dimensions.width - 12
    stepAside(plan.moves.filter((m) => findNode(m.id)?.parentNode === box.id && m.x - over > findNode(m.id)!.position.x).map((m) => ({ ...m, x: m.x - over })))
  },
})
/** A point of the canvas in the coordinates of the loop a node is in, if it is in one. */
function inSpaceOf(nodeId: string, { x, y }: { x: number; y: number }) {
  const box = findNode(findNode(nodeId)?.parentNode ?? '')?.position
  return { x: x - (box?.x ?? 0), y: y - (box?.y ?? 0) }
}
const boxOf = (n: { computedPosition: { x: number; y: number }; dimensions: { width: number; height: number } }) =>
  ({ x: n.computedPosition.x, y: n.computedPosition.y, width: n.dimensions.width, height: n.dimensions.height })
// in the hand it lifts, and falls into line with the nodes around it (composables/useFlowGuides.ts)
const guides = useFlowGuides(flowStore, canvasEl, () => splice.cancel())
onNodeDragStart(({ node, nodes }) => {
  takeInHand()
  guides.take(nodes)
  if (nodes.length === 1 && !gitManaged.value) splice.take(node.id, boxOf(node))
})
onNodeDrag(({ event, node }) => {
  guides.over(event.altKey)
  const { width, height } = node.dimensions
  const outer = node.parentNode ? findNode(node.parentNode)?.computedPosition : undefined
  splice.over({ x: node.position.x + (outer?.x ?? 0), y: node.position.y + (outer?.y ?? 0), width, height })
})
onNodeDragStop(({ node }) => {
  guides.drop()
  const edge = splice.drop()
  if (edge) spliceInto(node.id, edge)
  outOfHand()
})
let handEnds: AbortController | null = null // the listeners that wait for the hand to let go
function takeInHand() {
  history.hold()
  inHand.value = true
  // a drag whose end is never told (its node went away) must not leave the history closed
  handEnds?.abort()
  const ends = handEnds = new AbortController()
  const let_ = () => {
    ends.abort()
    setTimeout(() => { guides.drop(); if (splice.taken()) splice.cancel(); outOfHand() }, 60)
  }
  for (const up of ['pointerup', 'pointercancel']) window.addEventListener(up, let_, { capture: true, signal: ends.signal })
}
onBeforeUnmount(() => { handEnds?.abort(); handStill?.abort() })
function outOfHand() {
  inHand.value = false
  history.release()
}
/** The step let go on a link goes in there: before it what was before, after it what was after. */
function spliceInto(id: string, edgeId: string) {
  const edge = getEdges.value.find((e) => e.id === edgeId)
  const node = findNode(id)
  const plan = edge && node && !deniedToGit() ? planStep(chainNodes(), chainEdges(), edge.source, id, { edgeId, at: { ...node.position }, snap: true }) : null
  if (!plan?.inserted) return stepAside([])
  removeEdges(plan.removeEdgeIds)
  addEdges(plan.addEdges.map((e) => ({ ...e, sourceHandle: e.sourceHandle ?? 'out', targetHandle: e.targetHandle ?? undefined })))
  widen(plan.resize)
  slideNodes([...plan.moves, { id, ...plan.position }])
  invalidateColumns()
  invalidateStats(id)
  selectedId.value = id
  selectOnCanvas(id)
  refreshForNode(id)
  stillHand()
  const made = new Set(plan.addEdges.map((e) => e.id))
  requestAnimationFrame(() => {
    waveAlong(getEdges.value.filter((e) => made.has(e.id)), 'var(--accent)', [edge!.source, id])
    beat(id, 'left')
  })
}

// «Remove and reconnect»: the step goes, and the steps that read it read what it read. A command of its
// own (the node's menu, its panel, Shift+Delete): Delete goes on taking a step away with its links.
const canJoin = computed(() => !gitManaged.value && !!selectedId.value && !!spliceSides(findNode(selectedId.value), chainEdges()))
let joined: { toast: number; before: string | null; snap: string | null } | null = null
/** False when the step does not stand between two others. */
function takeOut(id: string): boolean {
  if (deniedToGit()) return false
  finishSlide()
  const plan = spliceOut(chainNodes(), chainEdges(), id)
  if (!plan) return false
  const said = { name: nodeName(id), from: nodeName(plan.from), to: nodeName(plan.to[0]!), n: plan.to.length }
  const seen = byHand() && !document.hidden
  history.flush()
  if (seen) leaveShape(id)
  deleteNodes([id])
  // the flow is whole again from the first frame; what moves comes after
  addEdges(plan.addEdges.map((e) => ({ ...e, sourceHandle: e.sourceHandle ?? undefined, targetHandle: e.targetHandle ?? undefined })))
  slideNodes(plan.moves)
  if (!seen) finishSlide()
  requestAnimationFrame(() => plan.addEdges.forEach((e) => showMade(e.id, seen)))
  const next = plan.to[0]!
  selectedId.value = next
  refreshForNode(next)
  nextTick(() => { selectOnCanvas(next); focusNodeOf(canvasEl.value, next) })
  joined = {
    before: history.current(), snap: null,
    toast: toast.success(t(plan.to.length > 1 ? 'flowSplice.doneMany' : 'flowSplice.done', said), { key: 'flow-splice', action: { label: t('flowSplice.undo'), keys: 'mod+z', run: undo } }),
  }
  return true
}
// its «Undo» is the history's: with anything done since it would take that back instead, so it goes
watch(currentSnap, (now) => {
  if (!joined) return
  if (joined.snap === null) { if (now !== joined.before) joined.snap = now; return }
  toast.dismiss(joined.toast)
  joined = null
})
/** What is seen of a node that is no longer there: it draws back a little and fades. */
function leaveShape(id: string) {
  const el = canvasEl.value?.querySelector<HTMLElement>(`.vue-flow__node[data-id="${CSS.escape(id)}"]`)
  if (!el?.parentElement) return
  const shape = el.cloneNode(true) as HTMLElement
  shape.removeAttribute('data-id')
  shape.removeAttribute('id')
  shape.removeAttribute('tabindex')
  shape.className = 'splice-gone'
  shape.setAttribute('aria-hidden', 'true')
  el.parentElement.append(shape)
  shape.firstElementChild?.animate([{}, { opacity: 0, transform: 'scale(0.85)' }], { duration: 140, easing: 'cubic-bezier(0.16, 1, 0.3, 1)', fill: 'forwards' })
  setTimeout(() => shape.remove(), 140)
}
/** The link that joins what is left: in the accent for a moment, drawn from its beginning. */
function showMade(id: string, drawn: boolean) {
  const el = canvasEl.value?.querySelector<HTMLElement>(`.vue-flow__edge[data-id="${CSS.escape(id)}"]`)
  const path = el?.querySelector<SVGPathElement>('.vue-flow__edge-path')
  if (!el || !path) return
  el.dataset.splice = 'made'
  setTimeout(() => { if (el.dataset.splice === 'made') delete el.dataset.splice }, 1200)
  if (!drawn) return
  const long = path.getTotalLength()
  path.animate([{ strokeDasharray: `0 ${long}` }, { strokeDasharray: `${long} 0` }], { duration: 260, easing: 'cubic-bezier(0.23, 1, 0.32, 1)' })
}
/** The step has gone to its place from under the hand, and one of its links has come there: until the hand moves, that is not
 *  pointed at (its «×» would be lit under a pointer that asked for nothing). */
let handStill: AbortController | null = null
function stillHand() {
  handStill?.abort()
  const until = handStill = new AbortController()
  const from = { x: 0, y: 0, known: false }
  canvasEl.value?.classList.add('splice-still')
  const moved = (e: PointerEvent) => {
    if (!from.known) return void Object.assign(from, { x: e.clientX, y: e.clientY, known: true })
    if (Math.hypot(e.clientX - from.x, e.clientY - from.y) < 6) return
    canvasEl.value?.classList.remove('splice-still')
    until.abort()
  }
  window.addEventListener('pointermove', moved, { capture: true, signal: until.signal })
}
function widen(to: { id: string; width: number } | undefined) {
  const box = to && findNode(to.id)
  if (box) box.style = { ...(box.style as object), width: `${to.width}px` }
}

// Connecting «Refresh datasource → Source» sets the source's datasource on the Refresh
// (only when it is a DATABASE datasource, the only refreshable ones), so the edge really
// means "update THIS source's datasource".
function autolinkRefreshToSource(sourceId: string, targetId: string) {
  const refresh = findNode(sourceId)
  const src = findNode(targetId)
  if (refresh?.type !== 'refresh' || src?.type !== 'source') return
  const dsId = src.data?.datasourceId
  if (dsId == null) return
  const ds = datasources.value.find((d) => d.id === dsId)
  if (!ds || ds.kind !== 'database') return
  updateNodeData(refresh.id, { datasourceId: ds.id, dsName: ds.name })
  setStatus(t('flowEditor.refreshLinked', { name: ds.name }), 'ok')
}

onNodeClick(({ node }) => {
  selectedId.value = node.id
  refreshForNode(node.id)
})
// The panel and the preview follow the canvas' own selection when it is ONE node, however it
// was made: Tab and Enter on a node selected it on the canvas and left the panel on the node
// before (critique of 2026-11-10). Through the click's own path — the pause that lets a
// person run over the nodes, the page's memory — so it asks the engine nothing a click
// would not. A click has set `selectedId` already when this runs: nothing is asked twice.
watch(() => (getSelectedNodes.value.length === 1 ? getSelectedNodes.value[0]!.id : null), (id) => {
  if (!id || id === selectedId.value || !findNode(id)) return
  selectedId.value = id
  refreshForNode(id)
})

// ── Walking the graph from the keyboard ───────────────────────────────────
// Alt+← and Alt+→: the step before and the step after; Alt+↑ and Alt+↓: the sibling branch
// above and below (composables/flowChain.ts). The node reached is selected as a click
// selects it, takes the focus, and is brought into view.
const WALKS: Record<string, Walk> = { ArrowLeft: 'upstream', ArrowRight: 'downstream', ArrowUp: 'above', ArrowDown: 'below' }
function walkGraph(way: Walk, passing = false) {
  const focused = (document.activeElement as HTMLElement | null)?.closest?.('.vue-flow__node') as HTMLElement | null
  const from = focused?.dataset.id ?? selectedId.value
  // nowhere yet: the walk starts at the flow's first source
  const to = from && findNode(from) ? chainNeighbour(chainNodes(), chainEdges(), from, way) : firstSource.value?.id ?? null
  if (!to) return
  if (selectedId.value !== to) {
    selectedId.value = to
    refreshForNode(to, passing)
  }
  selectOnCanvas(to)
  nextTick(() => {
    focusNodeOf(canvasEl.value, to)
    revealNode(to, true)
  })
}

// A node just added from the palette (a click, Enter, a drop) takes the focus, as a node reached
// with Alt+arrow does: Delete and Backspace remove it at once. The focus stayed on the palette's
// item, outside the canvas, and the keys did nothing (focusOnCanvas). Vue Flow draws a new node
// hidden until it has measured it: the focus is tried again on the next frames, a few at most,
// and not when the person has meanwhile chosen something else.
function focusNewNode(id: string, frames = 10) {
  nextTick(() => {
    const again = (left: number) => {
      if (selectedId.value !== id || focusNodeOf(canvasEl.value, id) || left <= 0) return
      requestAnimationFrame(() => again(left - 1))
    }
    again(frames)
  })
}
// On the canvas, before Vue Flow sees the key: an arrow on a selected node moved it by a few
// pixels (Vue Flow's own keyboard), so that walking the nodes with the arrows left the flow
// «unsaved» and its nodes out of line. A bare arrow moves nothing now; Shift+arrow still
// moves the node, for whoever lays a flow out without a mouse; Alt+arrow walks the graph.
function onCanvasKeys(e: KeyboardEvent) {
  if (nodeEnter.key(e)) return
  const way = WALKS[e.key]
  const el = e.target as HTMLElement | null
  if (!way || !el || el.closest('input, textarea, select, [contenteditable="true"], .nokey')) return
  if (e.altKey && !e.ctrlKey && !e.metaKey) {
    e.preventDefault() // Alt+← is the browser's «back»
    e.stopPropagation()
    walkGraph(way, e.repeat)
  } else if (!e.shiftKey && el.closest('.vue-flow__node, .vue-flow__nodesselection-rect')) {
    e.preventDefault()
    e.stopPropagation()
  } else if (e.shiftKey) camera.stay() // it moves a node: the view does not go
}

onPaneClick(() => {
  selectedId.value = null
})

// ── Actions ─────────────────────────────────────────────────────────────
function targetSourceId(): string {
  const sel = selectedNode.value
  return sel?.type === 'source' ? sel.id : (firstSource.value?.id ?? SOURCE_ID)
}

// «Upload file»: into the source selected (or the first one), and the others chosen with it under it
async function onUpload([file, ...others]: File[]) {
  if (deniedToObserver()) return
  if (deniedToGit()) return
  const sid = findNode(targetSourceId())?.id ?? addSource()
  selectedId.value = sid
  nextTick(() => selectOnCanvas(sid))
  await new Promise<void>((left) => { void bringFile(sid, file!, left).finally(left) })
  const at = findNode(sid)?.position
  if (others.length && at) await fileDrag.take(others, fileDrag.under(at, others.length), fitIfOut)
}
/** A file into a source; `left`: the next one may go. */
const bringFile = (sid: string, file: File, left: () => void) => loadFile(sid, file, undefined, (res) => {
  left()
  // a workbook with several sheets: which ones, while the first one converts (two workbooks: one after the other)
  if ((res.sheets?.length ?? 0) > 1) {
    const choice = { file, sid, sheets: res.sheets!, hidden: res.hidden_sheets ?? [], read: res.sheet ?? res.sheets![0] }
    if (sheetChoice.value) sheetsNext.push(choice)
    else sheetChoice.value = choice
  }
})

// ── Files carried from the desktop onto the canvas (composables/useFileDrop.ts) ──
let filesLetGoOn = '' // the flow as it was then
const fileDrag = useFileDrop(canvasEl, flowStore, {
  why: () => (observerOnly.value ? t('flowEditor.readOnlyNodes') : gitManaged.value ? t('flowEditor.gitReadOnly')
    : opening.value !== 'ready' || loadBlocked.value ? loadBlocked.value || t('flowOpening.wait') : ''),
  say: (message) => setStatus(message, 'error'),
  source: (at, file) => {
    fitView_ = false // the node goes where it was let go
    filesLetGoOn = serializeCanvas()
    const id = addSource(at)
    fileLoads.wait(id, file)
    return id
  },
  slide: slideNodes,
  show: (ids) => {
    selectedId.value = ids[0]!
    nextTick(() => {
      selectOnCanvas(ids[0]!)
      if (ids.length > 1) fitIfOut(ids)
    })
  },
  waits: (id) => fileLoads.unborn.has(id),
  send: bringFile,
  light: lightDrop,
})
/** A column of new sources longer than what is seen: the whole canvas in view. */
function fitIfOut(ids: string[]) {
  const last = findNode(ids.at(-1)!)
  const { y, zoom } = getViewport()
  if (last && (settledPosition(last).y + FILE_NODE.height) * zoom + y > paneSize.value.height - 8) setTimeout(() => fitReadable(300), 200)
}

// ── Sheets of a workbook ─────────────────────────────────────────────────
interface SheetChoice { file: File; sid: string; sheets: string[]; hidden: string[]; read: string }
const sheetChoice = ref<SheetChoice | null>(null)
const sheetsNext: SheetChoice[] = []

// every sheet ticked is a source, read from the same file again; the sheet already
// read stays on its source when it is ticked, or that source takes the first one
async function importSheets(names: string[]) {
  const c = sheetChoice.value
  sheetChoice.value = sheetsNext.shift() ?? null
  if (!c || !names.length) return
  const rest = names.filter((n) => n !== c.read)
  if (!names.includes(c.read) && findNode(c.sid)) await loadFile(c.sid, c.file, rest.shift())
  const at = findNode(c.sid)?.position
  const places = at ? fileDrag.under(at, rest.length) : []
  const ids = rest.map((name, i) => {
    const id = addSource(places[i])
    if (id) fileLoads.wait(id, { name: `${c.file.name} · ${name}`, size: c.file.size })
    return id
  })
  // the new sources stand below the others: the whole canvas in view
  if (ids.length) nextTick(() => fitIfOut(ids))
  for (const [i, id] of ids.entries()) {
    // a sheet that cannot be read (empty, say) leaves no empty source behind: the status says why
    if (fileLoads.unborn.has(id) && !(await loadFile(id, c.file, rest[i]))) fileLoads.forget(id)
  }
}

// uploads a file into a source (a workbook: `sheet`, or the first visible one);
// `uploaded` sees the answer before a big file's conversion is waited for
async function loadFile(sid: string, file: File, sheet?: string, uploaded?: (res: IngestResult) => void): Promise<boolean> {
  busy.value = true
  const name = sheet ? `${file.name} · ${sheet}` : file.name
  setStatus(t('flowEditor.uploading', { name }), 'busy')
  const born = fileLoads.unborn.has(sid)
  const going = fileLoads.send(sid, { name, size: file.size }, () => { void loadFile(sid, file, sheet, uploaded) })
  try {
    const res = await api.uploadFile(file, undefined, sheet, going)
    invalidateStats(sid, true) // what follows a source that had other data
    updateNodeData(sid, {
      datasetId: res.dataset_id,
      datasourceId: null, // the upload detaches the datasource chosen earlier, if any
      importMissing: undefined, // a file asked for again by an imported flow is now here
      parquetKey: res.parquet_key,
      filename: file.name,
      sheet: res.sheet ?? null,
      rows: res.dataset?.rows ?? null,
      columns: res.dataset?.columns ?? [],
    })
    fileLoads.taken(sid)
    if (born && emptyStart.value) removeNodes(SOURCE_ID, true)
    uploaded?.(res)

    if (res.status === 'ready') {
      // small file: conversion done synchronously already
      nodeColumns[sid] = res.dataset?.columns ?? []
      setStatus(t('flowEditor.ready', { rows: res.dataset?.rows }, res.dataset?.rows ?? 2), 'ok', true) // its node says so
      await openFile(sid)
    } else {
      // big file: async conversion on Celery → wait for it to complete
      setStatus(t('flowEditor.convertingTask', { id: res.task_id }), 'busy')
      // the rows on screen are of the file before: not under this one's name
      const at = lookedAt(sid)
      if (at) {
        clearPreview()
        void refreshForNode(at)
      }
      await pollConversion(sid, res.task_id!, res.parquet_key)
    }
    return true
  } catch (e) {
    if (isSuperseded(e)) { // stopped by the person, or its node is gone
      setStatus(t('fileDrop.stopped', { name }), 'info')
      return false
    }
    const why = (e as { cut?: boolean }).cut ? t('fileDrop.cut') : errMessage(e)
    fileLoads.fail(sid, why.replace(`${file.name}: `, ''))
    setStatus(t('flowEditor.uploadFailed', { error: why }), 'error', !(sheet && born)) // its node says so, if it stays
    return false
  } finally {
    busy.value = fileLoads.busy()
  }
}
/** The node whose rows one is looking at, when it is this source or reads from it. */
function lookedAt(sid: string): string | null {
  const at = selectedId.value ?? previewNodeId.value
  return at && findNode(at) && readsFrom(chainNodes(), chainEdges(), at, sid) ? at : null
}
/** The file is there: its node says so, and the table opens if it is what one is looking at. */
async function openFile(sid: string) {
  fileLoads.done(sid)
  // a step linked to it while it was on its way had nothing to show either
  const at = lookedAt(sid)
  if (!at) return
  const opened = refreshForNode(at)
  if (at === sid) nextTick(() => columnsCome(document.querySelector('.viewbody .datagrid')))
  await opened
}
/** The server had it, and no table came of it. */
function fileFailed(sid: string, why: string) {
  fileLoads.fail(sid, why)
  if (!lookedAt(sid) || preview.value) return
  previewLoading.value = false
  previewError.value = why
}
/** The empty source a new flow starts from, which nothing reads yet: it gives its place to one that comes with a file. */
const emptyStart = computed(() => {
  const n = findNode(SOURCE_ID)
  return n?.type === 'source' && n.data?.datasourceId == null && !n.data?.parquetKey && !n.data?.importMissing && !fileLoads.at.has(SOURCE_ID)
    && !getEdges.value.some((e) => e.source === SOURCE_ID || e.target === SOURCE_ID)
})

const AN_HOUR = 3_600_000 // the task_time_limit the backend comes with

// Waits for a big file's async conversion, then fills the source.
async function pollConversion(sid: string, taskId: string, parquetKey: string) {
  const looks = createLooks({ cap: 2000, limit: AN_HOUR })
  while (await looks.next()) {
    if (editorGone) return // the page was left: the next visit finds the file in the catalog
    let st
    try {
      st = await api.taskStatus(taskId)
    } catch {
      continue
    }
    // the source has taken another file or sheet meanwhile: this conversion is not its
    if (findNode(sid)?.data?.parquetKey !== parquetKey) return
    if (st.status === 'SUCCESS') {
      const info: any = st.result ?? {}
      // the end of the conversion completes the upload: it is not a step of its own
      history.quietly(() => updateNodeData(sid, { rows: info.rows ?? null, columns: info.columns ?? [] }))
      nodeColumns[sid] = info.columns ?? []
      setStatus(t('flowEditor.ready', { rows: info.rows }, info.rows ?? 2), 'ok')
      await openFile(sid)
      return
    }
    if (st.status === 'FAILURE') {
      fileFailed(sid, st.error ?? '')
      setStatus(t('flowEditor.conversionFailed', { error: st.error }), 'error')
      return
    }
    setStatus(t('flowEditor.convertingStatus', { status: st.status }), 'busy')
  }
  // nobody waits any longer: the node gives the ways out, and what waited for it opens again
  if (editorGone || findNode(sid)?.data?.parquetKey !== parquetKey) return
  fileFailed(sid, t('flowFiles.tooLong'))
  setStatus(t('flowEditor.conversionTimeout'), 'error')
}

function addSource(at?: { x: number; y: number }): string {
  if (deniedToObserver()) return ''
  if (deniedToGit()) return ''
  const id = `src-${++sourceCounter}`
  addNodes({
    id,
    type: 'source',
    position: at ?? { x: 60, y: 140 + sourceCounter * 150 },
    data: { bucket, datasetId: null, parquetKey: null, filename: null, rows: null, columns: [] },
  })
  if (!at) selectedId.value = id // with a place it is for a file: who brings it says which one is looked at
  return id
}

// ── Adding a step ───────────────────────────────────────────────────────
// One rule for every way of adding a transformation to a node (the right-click menu by
// mouse and by keyboard, «+ Operation», a drop from the palette on a node or on an edge,
// a value of a column's profile): composables/flowChain.ts. A node that feeds one node
// takes the step BETWEEN the two, and what follows moves one step on; at the end of a
// chain it is appended; a node that forks already, or Shift, takes one more branch.
// Before, the three ways gave three outcomes, and always a branch (critique of 2026-11-10).
// Everything happens in one go: ONE step of the history undoes the whole insertion.
function addStep(parentId: string, opType: string, params: Record<string, any>, opts: StepOptions & { reveal?: boolean; step?: { type: string; data: Record<string, any> } } = {}): string | null {
  if (deniedToGit()) return null
  finishSlide() // a slide still going: the plan is made on where the nodes end up
  // a step node (a model, a prediction) is the same step with a node of its own kind: its ids are the control nodes'
  const id = opts.step ? `ctl-${outputCounter + 1}` : `op-${opCounter + 1}`
  const plan = planStep(chainNodes(), chainEdges(), parentId, id, opts)
  if (!plan) return null
  if (opts.step) outputCounter++
  else opCounter++
  fitView_ = false // the node goes where it was put: a new flow's pending fit must not move the view
  history.flush() // what the person was doing stays a step of its own
  addNodes({
    id, type: opts.step?.type ?? 'operation', position: plan.position,
    ...(plan.parentNode ? { parentNode: plan.parentNode, extent: 'parent' as const } : {}),
    data: opts.step?.data ?? { opType, params },
  })
  if (plan.removeEdgeIds.length) removeEdges(plan.removeEdgeIds)
  addEdges(plan.addEdges.map((e) => ({ ...e, sourceHandle: e.sourceHandle ?? undefined, targetHandle: e.targetHandle ?? undefined })))
  widen(plan.resize)
  slideNodes(plan.moves)
  if (plan.inserted) {
    // what follows reads the new step from now on: its columns and counts no longer hold.
    // Only what follows: the columns of the nodes BEFORE are what the new step's panel
    // needs, and forgetting them too cost a request to read them again (counted on kind)
    invalidateStats(plan.addEdges[1]!.target, true)
  }
  selectedId.value = id
  refreshForNode(id)
  nextTick(() => {
    selectOnCanvas(id)
    if (opts.reveal) revealNode(id)
  })
  return id
}

/**
 * Brings a node into view when it is not whole on the canvas, at the zoom there is: over 300ms
 * after a pointer action, at once when the keyboard walks the graph (a key pressed again and
 * again must not wait for the view) and under reduced motion.
 */
function revealNode(id: string, instant = false) {
  const n = findNode(id)
  if (!n) return
  const { x, y, zoom } = getViewport()
  const w = n.dimensions?.width || 170
  const h = n.dimensions?.height || 70
  const left = n.computedPosition.x * zoom + x
  const top = n.computedPosition.y * zoom + y
  const pane = paneSize.value
  camera.stay() // the person has gone somewhere: the run is no longer followed
  if (left >= 8 && top >= 8 && left + w * zoom <= pane.width - 8 && top + h * zoom <= pane.height - 8) return
  void camera.goTo(viewOn({ x: n.computedPosition.x, y: n.computedPosition.y, width: w, height: h }, pane, zoom), instant ? 0 : 300)
}
const camera = useCanvasCamera(flowStore, canvasEl)
// A double click goes into a node, Enter on the chosen one to its first field; Esc comes back
const nodeEnter = useNodeEnter(flowStore, canvasEl, camera, {
  selected: selectedId,
  open: () => { rightTab.value = 'node' },
  panel: () => canvasEl.value?.parentElement?.querySelector<HTMLElement>('.panel .nodepanel') ?? null,
})

/** The node a Models palette item makes («model:linear», «model:arima:sarima», «model_predict»), or null. */
function modelStepOf(kind: string): { type: string; data: Record<string, any> } | null {
  if (kind === 'model_predict') return { type: 'model_predict', data: predictNodeData() }
  // a Bayesian model: its seed is drawn here, once, and written into the node (the same seed gives the same numbers)
  if (kind === 'bayes_model') return { type: 'bayes_model', data: bayesNodeData() }
  const pick = modelFromKind(kind)
  if (!pick) return null
  return { type: 'model', data: modelNodeData(pick.model, pick.preset) }
}

// A test of the palette's Statistics group chosen without dragging (Enter on its item): a
// step after the selected node, or after the flow's last one, as «+ Operation» places it.
function addFromPalette(opType: string) {
  if (loadBlocked.value) return
  // a model, a preset of ARIMA or a prediction of the Models group: a step node of its own kind
  const step = modelStepOf(opType)
  if (step) {
    if (deniedToObserver()) return
    const parents = [selectedId.value, leafNodeId(getNodes.value, getEdges.value)]
    for (const parentId of parents) {
      const id = parentId && findNode(parentId) ? addStep(parentId, opType, {}, { reveal: true, step }) : null
      if (id) return focusNewNode(id)
    }
    return
  }
  if (!operations.value.includes(opType)) return
  const leaf = leafNodeId(getNodes.value, getEdges.value)
  for (const parentId of [selectedId.value, leaf]) {
    const id = parentId && findNode(parentId) ? addStep(parentId, opType, defaultParams(opType), { reveal: true }) : null
    if (id) return focusNewNode(id)
  }
}

// «+ Operation»: the same menu the right click opens, beside the node the step is for
// (the selected one, or the flow's last). Before, it always made the first transformation
// of the list, on top of the next node.
function addOperation() {
  if (loadBlocked.value || !operations.value.length) return
  const parentId = selectedId.value ?? leafNodeId(getNodes.value, getEdges.value)
  if (!findNode(parentId)) return
  if (shortcutItems.value.length) openQuickMenuBeside(parentId)
  // a person who emptied their menu still gets a step: the first of the list, by the same rule
  else addStep(parentId, operations.value[0]!, defaultParams(operations.value[0]!), { reveal: true })
}

// ── Right-click menu: the person's transformations around the click ──────
// Right-click on the canvas opens the ring (components/ui/FlowQuickMenu.vue) where the
// click was; on a node, it selects that node first. A choice creates the operation AT the
// click, linked from the selected node as «+» links it. The choices are the person's
// (GET/PUT /users/me/flow-shortcuts), the defaults until they choose.
const quickMenu = ref<InstanceType<typeof FlowQuickMenu> | null>(null)
const savedShortcuts = ref<string[] | null>(null)
const shortcutsOpen = ref(false)
const shortcutsSaving = ref(false)
const shortcutItems = computed(() => flowShortcutsShown(savedShortcuts.value, operations.value))
let quickAt: { x: number; y: number } | null = null // the click, in flow coordinates
// the node the step is for, and whether the step stands beside it (a right click ON a
// node, the keyboard, «+ Operation») or at the click (a right click on the empty canvas)
let quickParent: string | null = null
let quickBeside = false
// what the node the menu is opened on can do besides a step after it (an ARIMA or a GARCH node: «Simulate risk from this model»), and which node
const quickActions = ref<(ModelActionId | 'join')[]>([])
let quickActionNode: string | null = null
function setQuickActions(nodeId: string | null | undefined) {
  const node = nodeId ? findNode(nodeId) : undefined
  quickActions.value = node ? [...modelActionsOf(node), ...(!gitManaged.value && spliceSides(node, chainEdges()) ? ['join' as const] : [])] : []
  quickActionNode = quickActions.value.length ? node!.id : null
}
// node types whose data output an operation can read (the «out» handle)
const DATA_PARENTS = new Set(['source', 'operation', 'foreach', 'script', 'container', 'model', 'model_predict', 'bayes_model'])

onMounted(() => {
  api.myFlowShortcuts().then((s) => { savedShortcuts.value = s }, () => { /* the defaults */ })
})

function canvasBounds() {
  const r = canvasEl.value!.getBoundingClientRect()
  return { left: r.left, top: r.top, right: r.right, bottom: r.bottom }
}
function openQuickMenu(ev: MouseEvent, onNode?: string) {
  ev.preventDefault()
  if (loadBlocked.value || !operations.value.length || !canvasEl.value) return
  quickAt = screenToFlowCoordinate({ x: ev.clientX, y: ev.clientY })
  // on a node: the step is for THAT node and stands beside it, never on top of it (a foreach
  // container is a place to put a node in: there the click is a place, as on the canvas)
  const beside = onNode && findNode(onNode)?.type !== 'foreach' ? onNode : null
  quickParent = beside ?? selectedId.value
  quickBeside = !!beside
  setQuickActions(beside)
  threadDrop = null
  quickMenu.value?.show({ x: ev.clientX, y: ev.clientY }, canvasBounds())
}
// Without a pointer on the canvas (the Menu key, Shift+F10, «+ Operation») the menu opens
// beside the node the step is for, where the step will stand; with no such node, in the
// canvas' middle, and the node is born there.
function openQuickMenuBeside(parentId: string | null, keyboard = false) {
  if (loadBlocked.value || !operations.value.length || !canvasEl.value) return
  camera.stay() // the ring opens at a point of the canvas
  const pane = (canvasEl.value.querySelector('.vue-flow') as HTMLElement | null) ?? canvasEl.value
  const p = pane.getBoundingClientRect()
  const { x, y, zoom } = getViewport()
  const parent = parentId ? findNode(parentId) : undefined
  quickAt = parent
    ? { x: parent.computedPosition.x + FLOW_STEP_X, y: parent.computedPosition.y }
    : screenToFlowCoordinate({ x: p.left + p.width / 2, y: p.top + p.height / 2 })
  quickParent = parent?.id ?? null
  quickBeside = !!parent
  setQuickActions(parent?.id)
  threadDrop = null
  quickMenu.value?.show({ x: p.left + x + quickAt.x * zoom, y: p.top + y + quickAt.y * zoom }, canvasBounds(), keyboard)
}
function openQuickMenuFromKeyboard() {
  openQuickMenuBeside(selectedId.value, true)
}
// a right button (button 2) opens it at the pointer; the keyboard's contextmenu reaches
// onCanvasContextMenu
onPaneContextMenu((ev) => { if ((ev as MouseEvent).button === 2) openQuickMenu(ev as MouseEvent) })
// the canvas' own selection follows, as after a click
function selectOnCanvas(id: string) {
  const n = findNode(id)
  if (!n) return
  removeSelectedNodes(getSelectedNodes.value)
  addSelectedNodes([n])
}
onNodeContextMenu(({ event, node }) => {
  if ((event as MouseEvent).button !== 2) return
  if (selectedId.value !== node.id) {
    selectedId.value = node.id
    refreshForNode(node.id)
  }
  selectOnCanvas(node.id)
  openQuickMenu(event as MouseEvent, node.id)
})
onMoveStart(() => quickMenu.value?.hide())

// the browser's own menu has nothing to do on the canvas, except in a field of a node
function onCanvasContextMenu(ev: MouseEvent) {
  const el = ev.target as HTMLElement | null
  if (el?.closest('input, textarea, [contenteditable="true"]')) return
  ev.preventDefault()
  if (ev.button === 2) return // the pointer's: the pane and the nodes open it
  // the keyboard's, on the focused node (it becomes the selected one) or on the canvas
  const id = (el?.closest('.vue-flow__node') as HTMLElement | null)?.dataset.id
  if (id && findNode(id)) {
    if (selectedId.value !== id) {
      selectedId.value = id
      refreshForNode(id)
    }
    selectOnCanvas(id)
  }
  openQuickMenuFromKeyboard()
}

/** A choice of the node's own actions on the ring. «Simulate risk from this model» drops a Risk simulation node on the same input as
 *  the ARIMA or GARCH node, a branch of its own, with the options of the model copied (`modelRiskFrom`). */
function onQuickAction(id: ModelActionId | 'join') {
  if (id === 'join') return void (quickActionNode && takeOut(quickActionNode))
  const source = quickActionNode ? findNode(quickActionNode) : undefined
  if (id !== 'simulate_risk' || !source || loadBlocked.value || deniedToObserver()) return
  const made = modelRiskFrom(source.data)
  if ('refused' in made) {
    setStatus(t(`models.actions.simulateRiskRefused.${made.refused}`), 'error')
    return
  }
  const input = chainNeighbour(chainNodes(), chainEdges(), source.id, 'upstream')
  if (!input || !findNode(input)) {
    setStatus(t('models.actions.simulateRiskNoInput'), 'error')
    return
  }
  const node = addStep(input, 'model:risk_simulation', {}, { branch: true, reveal: true, step: { type: MODEL_NODE_TYPE, data: made.data } })
  if (node) focusNewNode(node)
}

function onQuickMenuClose(reason: string) {
  threadDrop = null
  link.back() // nothing was chosen for it: the thread goes back
  if (reason === 'escape') canvasEl.value?.focus()
}

/** The foreach container a point of the canvas falls in. */
function containerAt(position: { x: number; y: number }) {
  return getNodes.value.find(
    (n) =>
      n.type === 'foreach' &&
      position.x > n.position.x &&
      position.x < n.position.x + (n.dimensions?.width ?? 0) &&
      position.y > n.position.y &&
      position.y < n.position.y + (n.dimensions?.height ?? 0),
  )
}

// A choice of the menu: a step for the node the menu was opened for, by the chain's rule
// (`branch`: Shift was held); a free node at the click when there is no such node.
function addOperationAt(opType: string, branch = false) {
  const drop = threadDrop
  threadDrop = null
  if (drop) return addStepOnThread(opType, drop)
  if (!quickAt) return
  const position = quickAt
  const parent = quickParent ? findNode(quickParent) : undefined
  const container = containerAt(position)
  // at a click INSIDE a foreach container the node is its child, as a drop there: a step of
  // a node of that body, otherwise free in it
  const inBody = !quickBeside && !!container && container.id !== parent?.parentNode
  if (parent && DATA_PARENTS.has(parent.type ?? '') && !inBody) {
    // the place the person pointed at, in the coordinates of the parent's container
    const box = parent.parentNode ? findNode(parent.parentNode) : undefined
    const at = quickBeside ? undefined : { x: position.x - (box?.position.x ?? 0), y: position.y - (box?.position.y ?? 0) }
    if (addStep(parent.id, opType, defaultParams(opType), { branch, at, reveal: quickBeside })) return
  }
  fitView_ = false // the node goes where the person put it: a new flow's pending fit must not move the view
  const id = `op-${++opCounter}`
  if (container) {
    addNodes({
      id, type: 'operation', parentNode: container.id, extent: 'parent',
      position: { x: position.x - container.position.x, y: position.y - container.position.y },
      data: { opType, params: defaultParams(opType) },
    })
  } else {
    addNodes({ id, type: 'operation', position, data: { opType, params: defaultParams(opType) } })
  }
  selectedId.value = id
  refreshForNode(id)
  nextTick(() => selectOnCanvas(id))
}

async function saveShortcuts(list: string[] | null) {
  shortcutsSaving.value = true
  try {
    savedShortcuts.value = await api.setMyFlowShortcuts(list)
    shortcutsOpen.value = false
    setStatus(t('quickMenu.saved'), 'ok')
  } catch (e) {
    setStatus(t('quickMenu.saveFailed', { err: errMessage(e) }), 'error')
  } finally {
    shortcutsSaving.value = false
  }
}

// ── The editor's keys, listed ─────────────────────────────────────────────
// A keyboard button in the canvas' top right corner (always there, whatever is selected)
// opens the list of EVERY key that works here, in groups; «?» opens it too. The same quiet
// button and panel as the data grid's (components/ui/GridKeys.vue), and the same list as
// the top bar's on the other pages (composables/useKeyHelp.ts): the editor DECLARES its
// groups, the keys of everywhere and of the table on screen come with them. Each line is a
// key some handler of the editor really takes (`onKeydown`, `onCanvasKeys`, the quick menu,
// Vue Flow's own, the dividers): a key added there is added here. Every action has a way
// with no function key and no Home, End, Del nor Menu key (a Mac has none of them). The
// quick menu's CHOICES are another thing (FlowShortcutsDialog, «Customize» in the ring).
const canvasKeys = ref<InstanceType<typeof GridKeys> | null>(null)
const canvasLocked = computed(() => !(nodesDraggable.value || nodesConnectable.value || elementsSelectable.value))
const keyHelp = useKeyHelp()
keyHelp.host(() => canvasKeys.value?.toggle())
useKeyGroups(() => {
  const k = keyHelp.names
  const nodes: [string, string][] = [
    [`Tab · ${k.enter}`, t('canvasKeys.tabEnter')],
    [k.enter, t('nodeEnter.enter')],
    ['Esc', t('nodeEnter.leave')],
    [`${k.chord(k.alt, '←')} · ${k.chord(k.alt, '→')}`, t('canvasKeys.walk')],
    [`${k.chord(k.alt, '↑')} · ${k.chord(k.alt, '↓')}`, t('canvasKeys.branches')],
    [k.chord(k.shift, '← ↑ → ↓'), t('canvasKeys.move')],
    [k.alt, t('flowGuides.key')],
    ['Esc', t('flowGuides.back')],
    ['c', t('flowLink.key')],
    [k.ways({ pc: ['Del'], any: [k.backspace] }), t('canvasKeys.remove')],
    [k.ways({ pc: [k.chord(k.shift, 'Del')], any: [k.chord(k.shift, k.backspace)] }), t('flowSplice.key')],
    [['C', 'X', 'V'].map((c) => k.chord(k.mod, c)).join(' · '), t('canvasKeys.clipboard')],
    [k.chord(k.mod, 'D'), t('canvasKeys.duplicate')],
    [k.chord(k.mod, 'Z'), t('canvasKeys.undo')],
    // ⌘Y is the browser's history on a Mac
    [k.ways({ pc: ['Ctrl+Y'], any: [k.chord(k.mod, k.shift, 'Z')] }), t('canvasKeys.redo')],
  ]
  const steps: [string, string][] = [
    [k.ways({ pc: ['Shift+F10'], any: ['m'] }), t('canvasKeys.menu')],
    [`← → · ${k.enter}`, t('canvasKeys.menuPick')],
    [k.chord(k.shift, k.enter), t('canvasKeys.branch')],
    ['Tab · Esc', t('canvasKeys.menuOther')],
  ]
  const running: [string, string][] = [
    ...(observerOnly.value ? [] : [[k.chord(k.mod, k.enter), t('canvasKeys.run')] as [string, string]]),
    ['Esc', t('canvasKeys.stop')],
    [k.chord(k.mod, k.enter), t('canvasKeys.sqlPreview')],
  ]
  const rest: [string, string][] = [
    ...(observerOnly.value || gitManaged.value ? [] : [[k.chord(k.mod, 'S'), t('canvasKeys.save')] as [string, string]]),
    ['← → · ↑ ↓', t('canvasKeys.dividers')],
  ]
  return [
    { title: t('canvasKeys.groupNodes'), keys: nodes },
    { title: t('canvasKeys.groupSteps'), keys: steps },
    // the two Ctrl+Enter are told apart by their words: the flow's, and the SQL field's
    { title: t('canvasKeys.groupRun'), keys: running },
    { title: t('canvasKeys.groupRest'), keys: rest },
  ]
})

// ── Minimap: each node in the colour of its edge on the canvas ────────────
const NODE_TYPE_COLOR: Record<string, string> = {
  source: 'var(--accent-2)',
  output: '#fbbf24',
  refresh: '#38bdf8',
  runflow: '#c084fc',
  script: '#34d399',
  container: '#818cf8',
  model: MODEL_COLOR,
  model_predict: MODEL_COLOR,
  bayes_model: MODEL_COLOR,
  foreach: '#f472b6',
  comment: 'var(--border)',
}
function miniMapColor(node: { type?: string; data?: any }): string {
  if (node.type === 'operation') return opMeta(node.data?.opType ?? '').color
  return NODE_TYPE_COLOR[node.type ?? ''] ?? 'var(--muted)'
}

// ── Auto-layout ("Tidy the flow", a button in the canvas Controls) ────
function autoLayout() {
  if (opening.value !== 'ready' && deniedToGit()) return
  finishSlide()
  const { positions, childPositions, containerSizes } = computeAutoLayout(getNodes.value, getEdges.value)
  for (const [id, size] of containerSizes) {
    const n = findNode(id)
    if (n) n.style = { ...(n.style as object), width: `${size.width}px`, height: `${size.height}px` }
  }
  slideNodes([...positions, ...childPositions].map(([id, { x, y }]) => ({ id, x, y })))
  // the view goes where the nodes are going: `fitView` would frame the places they are leaving
  const boxes = getNodes.value.filter((n) => !n.parentNode && !n.hidden && n.dimensions?.width).map((n) => ({
    ...settledPosition(n),
    width: containerSizes.get(n.id)?.width ?? n.dimensions.width,
    height: containerSizes.get(n.id)?.height ?? n.dimensions.height,
  }))
  if (!boxes.length) return
  const x = Math.min(...boxes.map((b) => b.x))
  const y = Math.min(...boxes.map((b) => b.y))
  const width = Math.max(...boxes.map((b) => b.x + b.width)) - x
  const height = Math.max(...boxes.map((b) => b.y + b.height)) - y
  nextTick(() => fitBounds({ x, y, width, height }, { padding: 0.15, duration: reducedMotion() ? 0 : 300 }))
}

// ── Drag & drop from the components' sidebar ─────────────────────────────
// A transformation dragged from the palette: over an edge it will go IN there, over a node
// it will be that node's next step (the chain's rule), over the empty canvas it stays a
// free node. What it is over is lit while it is dragged, so the drop is no surprise. The
// payload cannot be read before the drop: every drag of ours lights its target, and the
// drop decides (a Source or an Output dropped on a node still lands free, as before).
let dropLit: Element | null = null
function dropTarget(ev: DragEvent): { edge?: string; node?: string; el: Element } | null {
  const el = ev.target as Element | null
  const edgeEl = el?.closest?.('.vue-flow__edge')
  const edgeId = edgeEl?.getAttribute('data-id')
  if (edgeEl && edgeId && !edgeEl.classList.contains('edge-seq')) return { edge: edgeId, el: edgeEl }
  const nodeEl = el?.closest?.('.vue-flow__node')
  const node = nodeEl ? findNode(nodeEl.getAttribute('data-id') ?? '') : undefined
  // a foreach container takes the node INSIDE; a comment is paper on the canvas
  if (nodeEl && node && node.type !== 'foreach' && DATA_PARENTS.has(node.type ?? '')) return { node: node.id, el: nodeEl }
  return null
}
function lightDrop(el: Element | null) {
  if (dropLit === el) {
    // the same link, but its classes were written again meanwhile (its cache mark changed): the hint goes back on
    if (el && !el.classList.contains('drop-into')) el.classList.add('drop-into')
    return
  }
  dropLit?.classList.remove('drop-into')
  dropLit = el
  dropLit?.classList.add('drop-into')
}
/** What the palette is dragging would go into a link (a Source, a loop, a note would not). */
const stepInHand = computed(() => {
  const kind = spliceKind.value
  if (!kind || gitManaged.value) return false
  return kind.startsWith('op:') ? kind !== 'op:foreach' : !observerOnly.value && !!modelStepOf(kind)
})
function onCanvasDragOver(ev: DragEvent) {
  if (fileDrag.over(ev)) return
  ev.preventDefault()
  if (ev.dataTransfer) ev.dataTransfer.dropEffect = 'move'
  canvasEl.value?.classList.add('dropping')
  const over = ev.dataTransfer?.types.includes('application/tabularia') ? dropTarget(ev) : null
  // a step that would go into a link opens it (composables/useFlowSplice.ts); the others only light what they are over
  const step = stepInHand.value
  if (step && !splice.taken()) splice.take(null)
  if (step) {
    const at = screenToFlowCoordinate({ x: ev.clientX, y: ev.clientY })
    splice.over(over?.node ? null : { x: at.x - DROP_REACH, y: at.y - DROP_REACH, width: 2 * DROP_REACH, height: 2 * DROP_REACH })
  }
  lightDrop(step && !over?.node ? null : over?.el ?? null)
}
const DROP_REACH = 22 // how near the pointer a link is taken, dragging from the palette
function endDropHint() {
  canvasEl.value?.classList.remove('dropping')
  lightDrop(null)
  splice.cancel()
}
function onCanvasDragLeave(ev: DragEvent) {
  // leaving the canvas, not passing from one of its elements to another
  if (!canvasEl.value?.contains(ev.relatedTarget as globalThis.Node | null)) endDropHint()
}

function onCanvasDrop(ev: DragEvent) {
  if (fileDrag.drop(ev)) return
  const before = new Set(getNodes.value.map((n) => n.id))
  dropOnCanvas(ev)
  // the node the drop made, selected: it takes the focus (focusNewNode)
  const made = selectedId.value
  if (made && !before.has(made) && findNode(made)) focusNewNode(made)
}
function dropOnCanvas(ev: DragEvent) {
  const link_ = splice.drop() // the link that opened, wherever it has gone since
  const over = link_ ? { edge: link_ } : dropTarget(ev)
  endDropHint()
  putOnCanvas(ev, over)
  stepAside([]) // what made room for a step that did not go in there
}
function putOnCanvas(ev: DragEvent, over: { edge?: string; node?: string } | null) {
  const kind = ev.dataTransfer?.getData('application/tabularia')
  if (!kind || loadBlocked.value) return // a flow that cannot be opened takes nothing under its notice
  if (deniedToGit()) return
  if (!TRANSFORMATION(kind) && deniedToObserver()) return
  const position = screenToFlowCoordinate({ x: ev.clientX, y: ev.clientY })
  fitView_ = false // the node goes where it was dropped: a new flow's pending fit must not move the view

  if (kind === 'source') {
    const id = `src-${++sourceCounter}`
    addNodes({
      id,
      type: 'source',
      position,
      data: { bucket, datasetId: null, parquetKey: null, filename: null, rows: null, columns: [] },
    })
    selectedId.value = id
    return
  }

  if (kind === 'output') {
    // terminal node: where the result ends up (datasource or database table)
    const id = `out-${++outputCounter}`
    addNodes({
      id,
      type: 'output',
      position,
      data: { destType: 'datasource', mode: 'append' },
    })
    selectedId.value = id
    refreshForNode(id)
    return
  }

  if (kind === 'script') {
    // code run by the gateway as a Kubernetes Job: its environment, then its code,
    // are chosen in the node panel; input and output come from its edges
    const id = `ctl-${++outputCounter}`
    addNodes({
      id, type: 'script', position,
      data: { label: t('scripting.node.title'), files: [], entrypoint: '', timeoutSeconds: 900, retries: 0, retryDelaySeconds: 60 },
    })
    selectedId.value = id
    return
  }

  const modelStep = modelStepOf(kind)
  if (modelStep) {
    // a statistical model fitted by the gateway as a Kubernetes Job (or a prediction by one of its
    // fitted models): its model, then its columns, are chosen in the node panel; input and output
    // come from its edges
    if (deniedToObserver()) return
    // as a transformation: on an edge it goes in there, on a node it is that node's next step (Shift: a branch)
    if (over?.edge) {
      const edge = getEdges.value.find((e) => e.id === over.edge)
      const box = edge && findNode(edge.source)?.parentNode ? findNode(findNode(edge.source)!.parentNode!) : undefined
      const at = { x: position.x - (box?.position.x ?? 0), y: position.y - (box?.position.y ?? 0) }
      if (edge && addStep(edge.source, kind, {}, { edgeId: edge.id, at, snap: true, step: modelStep })) return
    } else if (over?.node) {
      if (addStep(over.node, kind, {}, { branch: ev.shiftKey, step: modelStep })) return
    }
    const id = `ctl-${++outputCounter}`
    addNodes({ id, type: modelStep.type, position, data: modelStep.data })
    selectedId.value = id
    return
  }

  if (kind === 'container') {
    // an image of a registry, run by the gateway as a Kubernetes Job: the registry and
    // the image are chosen in the node panel; input and output come from its edges
    const id = `ctl-${++outputCounter}`
    addNodes({
      id, type: 'container', position,
      data: { label: t('containers.node.title'), registryId: null, repository: '', tag: '', command: [], args: [],
              variables: [], cpu: '1', memory: '1Gi', timeoutSeconds: 900, retries: 0, retryDelaySeconds: 60 },
    })
    selectedId.value = id
    return
  }

  if (kind === 'comment') {
    // free note: an annotation on the canvas, ignored by the run
    const id = `cmt-${++commentCounter}`
    addNodes({
      id,
      type: 'comment',
      position,
      style: { width: '220px', height: '120px' },
      data: { text: '' },
    })
    selectedId.value = id
    return
  }

  if (kind === 'op:foreach') {
    // the loop's container: a big node, the children are dragged into it
    const id = `op-${++opCounter}`
    addNodes({
      id,
      type: 'foreach',
      position,
      style: { width: '460px', height: '280px' },
      data: { opType: 'foreach', params: defaultParams('foreach') },
    })
    selectedId.value = id
    return
  }

  if (kind.startsWith('op:')) {
    const opType = kind.slice(3)
    // on an edge: in there; on a node: its next step, by the chain's rule (Shift: a branch)
    if (over?.edge) {
      const edge = getEdges.value.find((e) => e.id === over.edge)
      const box = edge && findNode(edge.source)?.parentNode ? findNode(findNode(edge.source)!.parentNode!) : undefined
      const at = { x: position.x - (box?.position.x ?? 0), y: position.y - (box?.position.y ?? 0) }
      if (edge && addStep(edge.source, opType, defaultParams(opType), { edgeId: edge.id, at, snap: true })) return
    } else if (over?.node) {
      if (addStep(over.node, opType, defaultParams(opType), { branch: ev.shiftKey })) return
    }
    const id = `op-${++opCounter}`

    // drop INSIDE a foreach container → it becomes a child (relative position)
    const container = containerAt(position)
    if (container) {
      addNodes({
        id,
        type: 'operation',
        position: { x: position.x - container.position.x, y: position.y - container.position.y },
        parentNode: container.id,
        extent: 'parent',
        data: { opType, params: defaultParams(opType) },
      })
    } else {
      addNodes({ id, type: 'operation', position, data: { opType, params: defaultParams(opType) } })
    }
    selectedId.value = id
    refreshForNode(id)
  }
}

// What replaces an imported flow's missing reference: choosing one of these in the panel
// clears the node's «to fix» warning (importMissing)
// (a node can lack several: the warning goes away when all the empty ones are filled)
function patchSelected(patch: Record<string, any>) {
  if (!selectedId.value || opening.value !== 'ready') return
  const current = findNode(selectedId.value)?.data
  if (current?.importMissing && importMissingResolved(current, patch)) {
    patch = { ...patch, importMissing: undefined }
  }
  updateNodeData(selectedId.value, patch)
  failedNodes.delete(selectedId.value)
  runSteps.forget(selectedId.value)
  const step = findNode(selectedId.value)
  if (STEP_TYPES.has(step?.type ?? '')) {
    // a Script, Container or model node's settings change nothing before it: its columns and those
    // after it only. It previews its last output, which they change nothing of until it runs; a model
    // that has not run shows the columns its options make, which change with them (no request: its
    // input's columns are known)
    invalidateStats(selectedId.value, true)
    if (step?.type === MODEL_NODE_TYPE && !scriptSources.value[selectedId.value]) void runPreview(selectedId.value)
    return
  }
  invalidateColumns()
  invalidateStats(selectedId.value)
  // the SQL node does NOT run the preview at every change: a query may be heavy and
  // trying it again at every key/blur is wasteful. The preview is on command («Preview»
  // button or Cmd/Ctrl+Enter → previewSelected).
  if (findNode(selectedId.value)?.data?.opType === 'sql') return
  refreshForNode(selectedId.value)
}

// preview on command of the selected node (used by the SQL node)
function previewSelected() {
  if (selectedId.value) refreshForNode(selectedId.value)
}

function deleteSelected() {
  if (selectedId.value) deleteNodes([selectedId.value])
}

function deleteNodes(ids: string[]) {
  if (!ids.length) return
  if (deniedToGit()) return
  finishSlide()
  // the preview and the columns of the nodes going away must no longer write anything
  previewSeq++
  columnsSeq++
  previewSlots.cancel('preview')
  previewSlots.cancel('cols')
  for (const id of ids) {
    // a foreach container takes the children away too (the loop's body)
    const node = findNode(id)
    if (!node) continue // gone already with its container
    if (node.type === 'foreach') {
      const children = getNodes.value.filter((n) => n.parentNode === id).map((n) => n.id)
      if (children.length) removeNodes(children, true)
      children.forEach((c) => delete nodeColumns[c])
    }
    invalidateStats(id) // the node and all that followed it
    removeNodes(id, true) // removes the connected edges too
    delete nodeColumns[id]
  }
  selectedId.value = null
  clearPreview()
  inputColumns.value = []
  rightColumns.value = []
  invalidateColumns()
}

// ── Copy / cut / paste / duplicate ───────────────────────────────────
// The nodes they act on: the canvas's multiple selection (a box with Shift, or
// Ctrl/Cmd+click) if there is one, otherwise the node open in the panel.
function selectedIds(): string[] {
  const multi = getSelectedNodes.value.map((n) => n.id)
  if (multi.length > 1) return multi
  return selectedId.value ? [selectedId.value] : multi
}

function clipOfSelection(): FlowClip | null {
  const canvas = JSON.parse(serializeCanvas())
  return buildClip(canvas.nodes, canvas.edges, selectedIds())
}

let pasteCount = 0 // every paste of the same piece lands a bit further than the previous one

function copySelection(): boolean {
  const clip = clipOfSelection()
  if (!clip) return false
  writeClip(clip)
  pasteCount = 0
  setStatus(t('flowEditor.nodesCopied', { n: clip.nodes.length }), 'ok')
  return true
}

function newNodeId(n: ClipNode): string {
  if (n.type === 'source') return `src-${++sourceCounter}`
  if (n.type === 'output') return `out-${++outputCounter}`
  if (CONTROL_TYPES.has(n.type ?? '')) return `ctl-${++outputCounter}`
  if (n.type === 'comment') return `cmt-${++commentCounter}`
  return `op-${++opCounter}` // operation e foreach
}

function pasteClip(clip: FlowClip) {
  if (loadBlocked.value) return
  if (deniedToGit()) return
  const step = 40 * ++pasteCount
  // an observer pastes what they could add by hand too: the transformations
  const allowed = (n: ClipNode) => !observerOnly.value || n.type === 'operation'
  const { nodes, edges } = instantiateClip(clip, newNodeId, { x: step, y: step }, allowed)
  if (!nodes.length) {
    deniedToObserver()
    return
  }
  addNodes(nodes.map((n) => (n.parentNode ? { ...n, extent: 'parent' as const } : n)))
  addEdges(edges.map((e) => ({
    ...e,
    sourceHandle: e.sourceHandle ?? undefined,
    targetHandle: e.targetHandle ?? undefined,
    class: e.targetHandle === 'seq-in' ? 'edge-seq' : undefined,
  })))
  invalidateColumns()
  // the pasted nodes stay selected: they move together, are copied again, are removed
  const newOnes = new Set(nodes.map((n) => n.id))
  selectedId.value = nodes[0].id
  nextTick(() => {
    removeSelectedNodes(getSelectedNodes.value)
    addSelectedNodes(getNodes.value.filter((n) => newOnes.has(n.id)))
  })
  refreshForNode(nodes[0].id)
  setStatus(t('flowEditor.nodesPasted', { n: nodes.length }), 'ok')
}

function duplicateSelection() {
  const clip = clipOfSelection()
  if (!clip) return
  pasteCount = 0 // next to the original; it does not touch what had been copied
  pasteClip(clip)
}

function cutSelection() {
  const ids = selectedIds()
  if (copySelection()) deleteNodes(ids)
}

// In the fields the browser's shortcuts hold: there Ctrl+Z undoes the text, Ctrl+C
// copies the text, Del deletes a character. Also inside a dialog and inside
// `.nokey` (the code editor): on Chrome and Edge Monaco types through EditContext, a
// div that is none of the above, and Ctrl+X there cut the Script node off the flow.
function typingInAField(): boolean {
  const el = document.activeElement as HTMLElement | null
  return ['INPUT', 'TEXTAREA', 'SELECT'].includes((el?.tagName ?? '').toUpperCase()) || !!el?.isContentEditable
    || !!el?.closest('.nokey, [role="dialog"]')
}

// Whether the keys that remove nodes (Delete, Backspace, Ctrl/Cmd+X) are meant for the canvas: the focus is on it (a node,
// the pane, a handle) or on nothing (the page's body, after a click on empty space). With the focus on a button of the node's
// panel (a Select's trigger, a checkbox, a chip), of the toolbar or of the preview, Backspace is the key a Mac calls «delete»
// and the one a ThinkPad has for erasing: it must never take the node being edited away.
const onCanvas = (): boolean => focusOnCanvas(document.activeElement, canvasEl.value, document.body)

// The canvas's shortcuts: undo/redo, copy/cut/paste/duplicate, and Del / Backspace
// deleting what is selected.
function onKeydown(e: KeyboardEvent) {
  // Ctrl/Cmd+S saves the flow, even while typing in a field (before, it opened the
  // browser's «Save page»)
  if ((e.ctrlKey || e.metaKey) && !e.altKey && e.key.toLowerCase() === 's') {
    e.preventDefault()
    if (runDialogOpen.value || observerOnly.value) return
    if (gitManaged.value) {
      setStatus(t('flowEditor.gitSaveHint'), 'info')
      return
    }
    // a field of the node's panel records its value on «change», which fires when it loses
    // the focus: saved at once, the flow kept the value from before the one just typed (and
    // nothing said it was not saved). The field gives its value, then takes the focus back.
    const field = document.activeElement as HTMLElement | null
    if (field && ['INPUT', 'TEXTAREA', 'SELECT'].includes(field.tagName.toUpperCase())) {
      field.blur()
      field.focus()
    }
    nextTick(() => saveFlow())
    return
  }
  // Esc, from a field of the node one went into: back to the canvas (a preview being computed there is stopped first)
  if (e.key === 'Escape' && !runDialogOpen.value && nodeEnter.escape(e, !!computingNodeId.value)) return
  if (typingInAField() || runDialogOpen.value) return
  // Esc stops a preview being computed, from the preview, the canvas or the columns being put in
  // order (the radial menu, a dialog, a popover and an open Select take their own Esc first)
  if (e.key === 'Escape') {
    if (e.defaultPrevented || !computingNodeId.value) return
    const el = document.activeElement as HTMLElement | null
    if (el && el !== document.body && !el.closest('.grid, .canvas, .reorder')) return
    e.preventDefault()
    cancelPreview()
    return
  }
  // in the preview's grid Delete and Ctrl+C belong to its cells, never to the nodes selected
  const inGrid = !!(document.activeElement as HTMLElement | null)?.closest?.('.datagrid')
  // Alt+arrows walk the graph from wherever the focus is, but a cell of the grid (on the
  // canvas itself `onCanvasKeys` took the key already)
  if (e.altKey && !e.ctrlKey && !e.metaKey && WALKS[e.key] && !inGrid && !e.defaultPrevented) {
    e.preventDefault()
    walkGraph(WALKS[e.key]!, e.repeat)
    return
  }
  // «m» opens the menu of steps beside the selected node, as Shift+F10 and the Menu key do:
  // the way of a keyboard without them, or whose function keys are its media keys. («?»,
  // the list of keys, is the whole app's: components/ui/AppKeys.vue.)
  if (e.key === 'm' && !e.ctrlKey && !e.metaKey && !e.altKey && !e.shiftKey && !inGrid && !e.defaultPrevented) {
    e.preventDefault()
    openQuickMenuFromKeyboard()
    return
  }
  // «c» links the selected node to another, chosen in a list
  if (e.key === 'c' && !e.ctrlKey && !e.metaKey && !e.altKey && !e.shiftKey && !e.repeat && !inGrid && !e.defaultPrevented && selectedId.value) {
    e.preventDefault()
    openLinkPicker()
    return
  }
  if ((e.ctrlKey || e.metaKey) && !e.altKey) {
    const key_ = e.key.toLowerCase()
    if (inGrid && key_ !== 'z' && key_ !== 'y') return
    // Ctrl/Cmd+Enter runs the flow: the Run button's own way (its dialog, its checks)
    if (e.key === 'Enter') {
      e.preventDefault()
      if (!observerOnly.value && canRun.value && !busy.value) run()
      return
    }
    if (key_ === 'z' || key_ === 'y') {
      e.preventDefault()
      if (key_ === 'y' || e.shiftKey) redo()
      else undo()
    } else if (key_ === 'c' || key_ === 'x') {
      // with highlighted text (a cell of the preview) the text is copied
      if (window.getSelection()?.toString()) return
      if (!selectedIds().length) return
      if (key_ === 'x' && !onCanvas()) return
      e.preventDefault()
      if (key_ === 'x') cutSelection()
      else copySelection()
    } else if (key_ === 'v') {
      const clip = readClip()
      if (!clip) return
      e.preventDefault()
      pasteClip(clip)
    } else if (key_ === 'd') {
      if (!selectedIds().length) return
      e.preventDefault() // otherwise the browser opens «add to bookmarks»
      duplicateSelection()
    }
    return
  }
  if (e.key !== 'Delete' && e.key !== 'Backspace') return
  if (inGrid || !onCanvas()) return
  // a selected edge (click on the stroke) is removed with the same key as the node; a box selects
  // nodes and their edges, and the nodes go too (removedByDeleteKey)
  const gone = removedByDeleteKey(getSelectedNodes.value.map((n) => n.id), getSelectedEdges.value, selectedId.value)
  if (!gone.nodes.length && !gone.edges.length) return
  e.preventDefault()
  // with Shift the neighbours are joined again; a step at an end of the flow has none to join, and just goes
  if (e.shiftKey && !gone.edges.length && gone.nodes.length === 1 && (e.repeat || takeOut(gone.nodes[0]!))) return
  gone.edges.forEach((id) => removeEdgeById(id))
  deleteNodes(gone.nodes)
}
onMounted(() => window.addEventListener('keydown', onKeydown))
onUnmounted(() => window.removeEventListener('keydown', onKeydown))

// the pickers (connections for the Output, datasources for source/refresh, flows for
// runflow) are loaded once at mount: when you create a connection/datasource/flow in
// another tab and come back here, we refresh them on becoming visible again
function onVisible() {
  if (document.visibilityState !== 'visible') return
  refreshConnections()
  refreshDatasources()
  refreshFlows()
}
onMounted(() => document.addEventListener('visibilitychange', onVisible))
onUnmounted(() => document.removeEventListener('visibilitychange', onVisible))

// ── Columns / preview ───────────────────────────────────────────────────
function invalidateColumns() {
  for (const k of Object.keys(nodeColumns)) if (findNode(k)?.type !== 'source') delete nodeColumns[k]
}

async function ensureColumns(nodeId: string): Promise<ColumnInfo[]> {
  const node = findNode(nodeId)
  if (!node) return []
  if (node.type === 'source') return (node.data.columns as ColumnInfo[]) ?? []
  if (nodeColumns[nodeId]) return nodeColumns[nodeId]
  const { sourceNode, operations: ops, afterScript } = resolveChain(getNodes.value, getEdges.value, nodeId, scriptSources.value)
  if (!sourceNode?.data?.parquetKey) {
    // after a model that has not run: the columns its options make, when the steps between say them
    const expected = afterScript && findNode(afterScript)?.type === MODEL_NODE_TYPE ? await expectedColumns(nodeId) : null
    if (expected) nodeColumns[nodeId] = expected.columns
    return expected?.columns ?? []
  }
  if (fileLoads.converting(sourceNode.id)) return [] // asked again once the file is read
  const res = await apiPreview({
    bucket: sourceNode.data.bucket ?? bucket,
    input_key: sourceNode.data.parquetKey,
    operations: ops,
    limit: 1,
  }, 'cols')
  nodeColumns[nodeId] = res.columns
  if (!nodeStats[nodeId]) nodeStats[nodeId] = { cols: res.columns.length }
  return res.columns
}

// ── A model that has not run: the columns it will hand on ─────────────────────
// A model is a Job: no rows until it runs (Run in its panel, or a run of the flow). Its columns,
// though, are known from the catalogue and its options: the node and the steps after it that only
// keep, drop, order, rename, cast or filter columns show them before any Run, in the panel's fields
// and in the Table's header, without rows. A name the data fill (a probability per class) waits for
// the Run. null: not known this way (another step between, a Script, a model that has run already,
// whose own output is read instead).
interface ExpectedColumns { columns: ColumnInfo[]; later: string[]; modelId: string }
async function expectedColumns(nodeId: string): Promise<ExpectedColumns | null> {
  const inc = buildIncoming(getEdges.value)
  const steps: Node[] = []
  const seen = new Set<string>()
  let cur: string | undefined = nodeId
  while (cur && !seen.has(cur)) {
    seen.add(cur)
    const node = findNode(cur)
    if (!node || node.type === MODEL_NODE_TYPE) break
    if (node.type !== 'operation' || node.parentNode) return null
    steps.unshift(node)
    cur = inc.get(cur)?.left
  }
  const model = cur ? findNode(cur) : undefined
  const def = model?.type === MODEL_NODE_TYPE && !scriptSources.value[model.id] ? modelOf(model.data?.model) : null
  if (!model || !def) return null
  // the rows output starts with the input's columns: the step before's, as for any node (edges
  // that close a loop through the model say none: asking would never end)
  const inputId = leftOf(model.id)
  for (let up = inputId, n = 0; up; up = inc.get(up)?.left, n++) if (up === model.id || n > getNodes.value.length) return null
  const input = inputId ? await ensureColumns(inputId) : []
  let { columns, later } = modelOutputColumns(def, model.data?.params, input)
  for (const step of steps) {
    const next = modelColumnsAfterStep(String(step.data?.opType ?? ''), step.data?.params, columns)
    if (!next) return null
    columns = next
  }
  return { columns, later, modelId: model.id }
}

const CLICK_SETTLE_MS = 180
/** Its rows are one read away: a copy in the server's step cache, a source's file as it is, or an Output (its input's). */
function oneRead(nodeId: string): boolean {
  const id = findNode(nodeId)?.type === 'output' ? leftOf(nodeId) ?? nodeId : nodeId
  return cachedNodes.has(id) || (findNode(id)?.type === 'source' && previewBody(id).body?.operations.length === 0)
}
let columnsNodeId: string | null = null // whose fields the panel shows
function leftOf(nodeId: string): string | undefined {
  const inc = buildIncoming(getEdges.value)
  const node = findNode(nodeId)
  return inc.get(nodeId)?.left ?? (node?.parentNode ? inc.get(node.parentNode)?.left : undefined)
}
/** A node's output columns when known without asking (a source's, or a preview's). */
function knownColumns(id: string | undefined): ColumnInfo[] | null {
  const n = id ? findNode(id) : null
  if (!n) return id ? null : []
  if (n.type === 'source') return (n.data.columns as ColumnInfo[]) ?? []
  return nodeColumns[n.id] ?? null
}
let columnsSeq = 0 // as previewSeq: only the last resolution turns the skeleton off
/** `passing`: on the way to another node (an arrow held down, a finger along the strip of steps). */
async function refreshForNode(nodeId: string, passing = false) {
  ahead.stop(nodeId)
  const inc = buildIncoming(getEdges.value)
  const node = findNode(nodeId)
  columnsLoading.value = true
  const colSeq = ++columnsSeq
  const t0 = performance.now()
  // the panel's fields are the new node's from the click on: its input columns at once when
  // they are known, otherwise none (the fields' skeleton), never the node before's
  if (nodeId !== columnsNodeId) {
    columnsNodeId = nodeId
    const known = knownColumns(leftOf(nodeId))
    inputColumns.value = known ?? []
    rightColumns.value = []
  }
  // A step seen already in this page shows at once: no wait, no request. Otherwise the
  // rows on screen are dimmed NOW and the summary names this node, then whoever goes
  // through the nodes one after another gets a moment before anything starts: if
  // another click arrives meanwhile this one does not even start. Not for rows that are one
  // read away: there is nothing to spare the server, and the pause was felt at every click.
  const shown = showFromMemory(nodeId, passing)
  if (!shown) {
    beginCompute(nodeId)
    // nor before what it is computed from is known: the flow's version, the sources' files
    const now = !passing && oneRead(nodeId)
    await Promise.all([now || new Promise((r) => setTimeout(r, CLICK_SETTLE_MS)), settledIn, versionSettled()])
    if (colSeq !== columnsSeq) return
    // The rows first, then the input columns when they are not known already: side by side
    // they computed the same upstream chain twice at once (measured on kind: a worker at
    // 2.7 GB instead of 1.7 on a Group by after a 42M x 12M join), and the rows matter more.
    // Cancelled in the pause itself (Esc right after the click): no preview, and «Compute
    // again» stays; the panel's columns come all the same.
    if (cancelledNodeId.value !== nodeId) {
      if (knownColumns(leftOf(nodeId)) !== null) void runPreview(nodeId)
      else await runPreview(nodeId)
      if (colSeq !== columnsSeq) return
    }
  } else if (passing) {
    await new Promise((r) => setTimeout(r, CLICK_SETTLE_MS))
    if (colSeq !== columnsSeq) return
  }

  // input columns (the left parent's output); the FIRST node of a foreach body has no
  // internal edges → its input is the container's
  const leftId =
    inc.get(nodeId)?.left ?? (node?.parentNode ? inc.get(node.parentNode)?.left : undefined)
  // as previewSeq in runPreview: an OLDER resolution must not overwrite the columns of the
  // node selected afterwards (the panel would show another node's columns). The guard
  // holds for EVERY state write.
  try {
    const cols = leftId ? await ensureColumns(leftId) : []
    if (colSeq === columnsSeq) inputColumns.value = cols
  } catch (e) {
    // "overtaken" = a newer refresh cancelled this request: it is not "no column", it is
    // "no longer my turn"
    if (colSeq === columnsSeq && !isSuperseded(e)) inputColumns.value = []
  }
  // Overtaken while waiting: STOP. Every extra request of this old refresh would cancel
  // (same slot) the new refresh's, which would stay without columns.
  if (colSeq !== columnsSeq) return

  // placeholders available to the nodes inside a container: the driver's columns (the
  // container's top input) or the keys of the first static iteration
  if (node?.parentNode) {
    const container = findNode(node.parentNode)
    const drvId = inc.get(node.parentNode)?.right
    try {
      if (drvId) {
        const ph = (await ensureColumns(drvId)).map((c) => c.name)
        if (colSeq !== columnsSeq) return
        placeholders.value = ph
      } else {
        const items = container?.data?.params?.items ?? []
        if (colSeq === columnsSeq) placeholders.value = Object.keys(items[0] ?? {})
      }
    } catch (e) {
      if (colSeq === columnsSeq && !isSuperseded(e)) placeholders.value = []
    }
    if (colSeq !== columnsSeq) return
  } else if (colSeq === columnsSeq) {
    placeholders.value = []
  }

  // right side's columns = the right branch of join/union, or the foreach's driver (for
  // the foreach they are the {{column}} placeholders available in the body)
  if (node?.data?.opType === 'join' || node?.data?.opType === 'union' || node?.type === 'foreach') {
    const rightId = inc.get(nodeId)?.right
    try {
      const right = rightId ? await ensureColumns(rightId) : []
      if (colSeq === columnsSeq) rightColumns.value = right
    } catch (e) {
      if (colSeq === columnsSeq && !isSuperseded(e)) rightColumns.value = []
    }
    if (colSeq !== columnsSeq) return
  } else if (colSeq === columnsSeq) {
    rightColumns.value = []
  }

  // turns the columns' skeleton off after the minimum visibility
  skeletonPad(t0).then(() => {
    if (colSeq === columnsSeq) columnsLoading.value = false
  })
}

// ── The preview on screen: whose it is, how long it takes, how many rows ─────────────
/** The name a person knows a node by: the label given to it, else its operation and what it
 *  works on («Group by regione, segmento», «Join on ordine_id»: two Group by nodes are told
 *  apart), a source's file. Cut at NODE_NAME_MAX characters, whole in the summary's tooltip. */
const NODE_NAME_MAX = 44
function clipName(s: string): string {
  return s.length > NODE_NAME_MAX ? `${s.slice(0, NODE_NAME_MAX - 1).trimEnd()}…` : s
}
function nodeFullName(id: string | null): string {
  const n = id ? findNode(id) : null
  if (!n) return ''
  const given = String(n.data?.label ?? '').trim()
  if (n.type === 'operation') {
    if (given) return given
    const op = String(n.data?.opType ?? '')
    const m = opMeta(op)
    const name = m.label !== op ? t(m.label) : op
    const what = opSubject(op, n.data?.params)
    if (!what) return name
    return op === 'join' ? t('dataGrid.joinOn', { name, keys: what }) : `${name} ${what}`
  }
  if (n.type === 'source') return String(n.data?.filename || n.data?.dsName || t('dataGrid.sourceNode'))
  if (n.type === 'model' && !given) {
    const model = modelOf(n.data?.model)
    if (model) return modelCodeTitle(model.id, n.data?.params) ?? t(modelNameKey(model.id))
  }
  if (n.type === 'model_predict' && !given) return t('models.predict.title')
  if (n.type === 'bayes_model' && !given) return t('models.bayes_model.name')
  return String(given || n.data?.name || n.type || '')
}
function nodeName(id: string | null): string {
  return clipName(nodeFullName(id))
}

/** The request a node's preview is, or null when the node has no data to read. */
function previewBody(nodeId: string) {
  const chain = resolveChain(getNodes.value, getEdges.value, nodeId, scriptSources.value)
  if (!chain.sourceNode?.data?.parquetKey || fileLoads.converting(chain.sourceNode.id)) return { chain, body: null }
  const body = {
    bucket: chain.sourceNode.data.bucket ?? bucket,
    input_key: chain.sourceNode.data.parquetKey as string,
    operations: chain.operations,
    limit: 100,
  }
  return { chain, body, key: previewKey({ ...body, engine: flowEngine.value }) }
}

function tickClock() {
  clock.value = performance.now()
}
/** From the click on: the rows on screen are not this node's. */
function beginCompute(nodeId: string) {
  stopCount()
  stopProfile()
  // the input columns still being asked for the node before are no one's now: stopped on
  // the server, or they take a worker from this preview
  if (previewSlots.busy('cols')) previewSlots.stop('cols')
  // a preview still in flight for the node before no longer writes (its answer is kept in
  // memory all the same; the next preview on the slot knocks it down on the server)
  previewSeq++
  cancelledNodeId.value = null
  computingNodeId.value = nodeId
  computeStartedAt.value = performance.now()
  tickClock()
  clearInterval(clockTimer)
  clockTimer = setInterval(tickClock, 500)
  computingWord.value = false
  clearTimeout(computingWordTimer)
  computingWordTimer = setTimeout(() => { computingWord.value = true }, COMPUTING_WORD_MS)
  // nothing on screen yet: the skeleton (never «select a node» with a node selected)
  if (!preview.value) previewLoading.value = true
  previewError.value = ''
}
// The node being computed says so itself, where it was clicked (components/nodes/NodeWork.vue). As its rows come
// the sign closes; over another node, an error or a Cancel it just goes.
const nodeWork = createNodeWork()
provide(NODE_WORK_KEY, nodeWork.at)
watch([computingNodeId, computeStartedAt], ([now, since], [was]) => {
  if (was && was !== now) nodeWork.end(was, !now && previewNodeId.value === was && !!preview.value)
  if (was && !now && previewNodeId.value === was && previewError.value) nodeWork.fail(was, previewError.value, previewBody(was).key)
  if (now) nodeWork.start(now, since, cancelPreview)
})
// a step changed, or one before it, is not the one that failed any more
watch(currentSnap, () => nodeWork.keep((id, of) => !!findNode(id) && previewBody(id).key === of))
/** Nothing on screen: the node shown went away. */
function clearPreview() {
  endCompute()
  stopCount()
  stopProfile()
  preview.value = null
  previewNodeId.value = null
  previewLoading.value = false
  inputShownFor.value = null
}
function endCompute() {
  computingNodeId.value = null
  previewSeenAt.value = null
  clearInterval(clockTimer)
  clockTimer = undefined
  clearTimeout(computingWordTimer)
  computingWord.value = false
}
onUnmounted(() => { clearInterval(clockTimer); clearTimeout(computingWordTimer); stopCount(); stopProfile() })

/** A node's preview this page has seen already: on screen at once, with its count. */
function showFromMemory(nodeId: string, passing = false): boolean {
  const { chain, body, key } = previewBody(nodeId)
  const hit = body && key ? fresh(previewMemo.get(key)) : undefined
  if (!body || !key || !hit) return false
  previewSeq++ // a preview still in flight for another node no longer writes
  previewSlots.cancel('preview')
  endCompute()
  previewSeenAt.value = hit.at < openedAt ? hit.at : null
  // the line over the rows is this node's: not the hint left by a step not set yet
  previewNote.value = scriptNote(chain.afterScript)
  showPreview(nodeId, hit.res, key, body, 0, passing)
  previewLoading.value = false
  return true
}

/** The rows on screen are of files that are not the current ones any more (a datasource refreshed, a script run again
 *  while one was elsewhere): the node is computed again. */
let shownKey = ''
function refreshIfMoved() {
  const id = selectedId.value
  if (!id || editorGone || opening.value !== 'ready' || previewNodeId.value !== id || computingNodeId.value || inputShownFor.value) return
  const { key } = previewBody(id)
  if (key && shownKey && key !== shownKey) refreshForNode(id)
}
/** «Compute again» on rows seen in a visit before this one. */
function previewAgain() {
  const id = previewNodeId.value
  if (!id || computingNodeId.value) return
  for (const memo of [previewMemo, countMemo, profileMemo]) memo.delete(shownKey)
  refreshForNode(id)
}

/** The data come from a script's last run: which, and whether its code changed since. */
function scriptNote(afterScript: string | undefined): string {
  const fromScript = afterScript ? scriptOutputs.value[afterScript]?.output : null
  if (!fromScript || !afterScript) return ''
  return t(`${stepTexts(afterScript)}.${fromScript.trial ? 'previewFromTrial' : 'previewFromRun'}`, { when: fmtWhen(fromScript.finished_at) })
    + (fromScript.stale ? ` ${t(`${stepTexts(afterScript)}.previewStale`)}` : '')
}

// A step just added and not set yet has no rows of its own, and used to blank the table: the
// person was asked to pick a column and a value with nothing to look at (critique of
// 2026-11-10). Its INPUT's rows are shown instead, with a line saying whose they are — only
// when this page holds them already (the step before was looked at): nothing is asked of the
// engine for it, neither the rows, nor their count, nor their profile. Without them in
// memory the hint stays alone, as before.
const inputShownFor = ref<string | null>(null) // the node whose input is on screen
function showInputInstead(nodeId: string) {
  previewNote.value = t('flowEditor.completeNodeHint')
  const leftId = leftOf(nodeId)
  const { body, key } = leftId ? previewBody(leftId) : { body: null, key: undefined }
  const hit = body && key ? fresh(previewMemo.get(key)) : undefined
  if (!leftId || !body || !key || !hit) return
  preview.value = hit.res
  previewNodeId.value = leftId
  previewMs.value = 0
  inputShownFor.value = nodeId
  const counted = hit.res.truncated ? fresh(countMemo.get(key)) : undefined
  rowCount.value = !hit.res.truncated
    ? { state: 'done', rows: hit.res.rows.length, over: false }
    : counted ? { state: 'done', rows: counted.rows, over: counted.over } : { state: 'none' }
  // the profile this page remembers; a column opened by hand asks its own, as on that step
  const known = fresh(profileMemo.get(key)) ?? fresh(profileMemo.get(`${key}\u0001footer`))
  profileAsk = { key, body, columns: hit.res.columns }
  if (known) {
    profile.value = known.res
    profileState.value = 'done'
  }
  previewNote.value = t('flowEditor.inputOfStep')
}

function showPreview(nodeId: string, res: PreviewResult, key: string, body: NonNullable<ReturnType<typeof previewBody>['body']>, ms: number, passing = false) {
  stopCount()
  stopProfile()
  cancelledNodeId.value = null
  inputShownFor.value = null
  preview.value = res
  previewNodeId.value = nodeId
  shownKey = key
  previewError.value = ''
  previewMs.value = ms
  nodeColumns[nodeId] = res.columns
  const counted = res.truncated ? fresh(countMemo.get(key)) : undefined
  rowCount.value = !res.truncated
    ? { state: 'done', rows: res.rows.length, over: false }
    : counted ? { state: 'done', rows: counted.rows, over: counted.over } : { state: 'none' }
  nodeStats[nodeId] = {
    rows: res.row_count, truncated: res.truncated, cols: res.columns.length,
    cacheState: res.cache_state ?? null, cacheCap: res.cache_cap_rows ?? null,
    count: rowCount.value,
  }
  const count = () => { if (res.truncated && !counted) void startCount(nodeId, key, body); else queueProfile(key, body, res.columns) }
  if (passing) passingTimer = setTimeout(count, PROFILE_SETTLE_MS) // nobody counts what is only gone past
  else count()
  ahead.start()
}
let passingTimer: ReturnType<typeof setTimeout> | undefined

// The real count comes after the rows, apart, and is dropped as soon as the person looks
// elsewhere: a click on another node stops it on the server too (it would take a worker
// the next preview needs).
let countSeq = 0
const countError = ref('') // why the rows were not counted: the bar's tooltip
let countAsk: { nodeId: string; key: string; body: NonNullable<ReturnType<typeof previewBody>['body']> } | null = null
async function startCount(nodeId: string, key: string, body: NonNullable<ReturnType<typeof previewBody>['body']>) {
  const seq = ++countSeq
  countAsk = { nodeId, key, body }
  countError.value = ''
  rowCount.value = { state: 'counting' }
  try {
    const c = await previewSlots.count({ bucket: body.bucket, input_key: body.input_key, operations: body.operations, engine: flowEngine.value }, 'count')
    countMemo.set(key, { at: Date.now(), rows: c.rows, over: c.over })
    if (seq !== countSeq) return
    rowCount.value = { state: 'done', rows: c.rows, over: c.over }
    if (nodeStats[nodeId]) nodeStats[nodeId] = { ...nodeStats[nodeId], count: rowCount.value }
  } catch (e) {
    if (seq !== countSeq || isSuperseded(e)) return
    const status = (e as any)?.response?.status ?? (e as any)?.statusCode
    countError.value = whyNot(e, 'count')
    rowCount.value = { state: 'failed', slow: status === 504 }
  }
  // the profile after the count, whatever it said: never beside it on the worker
  if (seq === countSeq && preview.value) queueProfile(key, body, preview.value.columns)
}
/** «Try again» on a count that failed: the same step, counted again. */
function countRetry() {
  const a = countAsk
  if (!a || a.nodeId !== previewNodeId.value || computingNodeId.value) return
  void startCount(a.nodeId, a.key, a.body)
}
function stopCount() {
  countSeq++
  clearTimeout(passingTimer)
  if (previewSlots.busy('count')) previewSlots.stop('count')
  if (rowCount.value.state === 'counting') rowCount.value = { state: 'none' }
}

// The column profile comes last, after a short pause (whoever goes through the nodes one
// after another never starts one), on its own slot, and is stopped on the server as soon
// as another node is clicked: it never shares the worker with the next preview.
// In the editor a step's profile costs a query on rows that may be billions: by itself it
// asks only what the parquet footer says (the nulls, a number's range: no query), and the
// whole profile is made when a column is opened (`profileWhole`). The Viewer profiles whole.
const PROFILE_SETTLE_MS = 250
let profileSeq = 0
let profileTimer: ReturnType<typeof setTimeout> | undefined
let wholeAsked = -1 // the profileSeq whose whole profile was asked
let wholeWanted = false // a column opened before the step's profile was asked (composables/profileAsk.ts)
let profileAsk: { key: string; body: NonNullable<ReturnType<typeof previewBody>['body']>; columns: ColumnInfo[] } | null = null
function queueProfile(key: string, body: NonNullable<ReturnType<typeof previewBody>['body']>, columns: ColumnInfo[]) {
  const wanted = wholeWanted
  stopProfile()
  if (!columns.length) return
  profileAsk = { key, body, columns }
  const seq = profileSeq
  const known = fresh(profileMemo.get(key)) ?? fresh(profileMemo.get(`${key}\u0001footer`))
  const start = profileStart(known?.res, wanted)
  if (known) profile.value = known.res
  if (start === 'known') {
    profileState.value = 'done'
    return
  }
  profileState.value = 'loading'
  if (start === 'whole') {
    wholeAsked = seq
    void askProfile(seq, false)
    return
  }
  profileTimer = setTimeout(() => { void askProfile(seq, true) }, PROFILE_SETTLE_MS)
}
async function askProfile(seq: number, footerOnly: boolean) {
  const ask = profileAsk
  if (seq !== profileSeq || !ask) return
  try {
    const res = await previewSlots.profile({
      bucket: ask.body.bucket, input_key: ask.body.input_key, operations: ask.body.operations, engine: flowEngine.value,
      columns: ask.columns.map((c) => ({ name: c.name, dtype: c.dtype })),
      ...(footerOnly ? { footer_only: true } : {}),
    }, 'profile')
    profileMemo.set(res.partial ? `${ask.key}\u0001footer` : ask.key, { at: Date.now(), res })
    // a footer-only answer that comes after the whole was asked does not stand for it
    if (seq !== profileSeq || (footerOnly && wholeAsked === seq)) return
    profile.value = res
    profileState.value = 'done'
  } catch (e) {
    if (seq !== profileSeq || isSuperseded(e) || (footerOnly && wholeAsked === seq)) return
    // a whole profile that failed leaves what the footer said on screen, with the reason
    profileError.value = whyNot(e, 'profile')
    profileState.value = footerOnly && profile.value ? 'done' : 'failed'
  }
}
/** Why a count or a profile was not made, in words: too slow (the cap), the worker's memory,
 *  or the server's own reason. */
function whyNot(e: unknown, what: 'count' | 'profile'): string {
  const status = (e as any)?.response?.status ?? (e as any)?.statusCode
  if (status === 504) return t(what === 'count' ? 'dataGrid.countSlowWhy' : 'dataGrid.profileSlowWhy')
  if (status === 503) return t('dataGrid.workerBusyWhy')
  return errMessage(e)
}
/** «Try again» on a whole profile that failed. */
function profileRetry() {
  if (!profileAsk) return
  wholeAsked = -1
  profileError.value = ''
  profileWhole()
}
/** A column opened in the grid: the step's whole profile (one query for every column). */
function profileWhole() {
  const next = profileOpen(!!profileAsk, profile.value, wholeAsked === profileSeq)
  if (next === 'remember') wholeWanted = true // asked as soon as the count is done
  if (next !== 'ask') return
  wholeAsked = profileSeq
  clearTimeout(profileTimer)
  profileError.value = ''
  profileState.value = 'loading'
  // on the same slot: a footer-only request still out is knocked down by this one
  void askProfile(profileSeq, false)
}
function stopProfile() {
  profileSeq++
  wholeWanted = false
  clearTimeout(profileTimer)
  if (previewSlots.busy('profile')) previewSlots.stop('profile')
  if (previewSlots.busy('top')) previewSlots.stop('top')
  profile.value = null
  profileState.value = 'none'
  profileError.value = ''
  profileAsk = null
}
// a column's most frequent values or a number's histogram, when the column is opened in the
// grid (after the whole profile): one query a column
async function columnDetail(column: string, ask: DetailAsk): Promise<TopValuesResult | HistogramResult> {
  const id = previewNodeId.value
  const { body, key } = id ? previewBody(id) : { body: null, key: null }
  if (!body || !key) throw new Error('no step')
  const histogram = ask.kind === 'histogram' ? { lo: ask.lo, hi: ask.hi, bins: ask.bins } : undefined
  const mk = `${key}\u0001${column}\u0001${JSON.stringify(histogram ?? null)}`
  const known = fresh(topMemo.get(mk))
  if (known) return known.res
  const res = await previewSlots.profile<TopValuesResult | HistogramResult>({
    bucket: body.bucket, input_key: body.input_key, operations: body.operations, engine: flowEngine.value, column,
    ...(histogram ? { histogram } : {}),
  }, 'top')
  topMemo.set(mk, { at: Date.now(), res })
  return res
}
// What a value of the profile can do in the editor: a Filter step after the node on screen
// (keep it, or leave it out), a Fill nulls step for its nulls, added through `addStep` by
// the rule of every added step: into the chain when the node already feeds another, at
// its end otherwise (it used to branch aside, alone among the ways to add a step).
function addStepAfter(parentId: string, opType: string, params: Record<string, any>) {
  // a transformation: an observer may add one too, as from the palette
  addStep(parentId, opType, params, { reveal: true })
}
const valueActions = computed(() => {
  const id = previewNodeId.value
  // the rows of a step's input, shown while the step is not set: they are not the place to
  // start another step from; a flow kept in Git takes no step here at all
  if (!id || loadBlocked.value || inputShownFor.value || previewIsExpected.value || gitManaged.value) return null
  return {
    filter: (column: string, value: unknown, exclude: boolean) => {
      const params = value === null || value === undefined
        ? { column, operator: exclude ? 'is_not_null' : 'is_null' }
        : { column, operator: exclude ? 'ne' : 'eq', value }
      addStepAfter(id, 'filter', params)
    },
    // a stretch of a column's shape, dragged under its name
    range: (column: string, r: SketchRange) => addStepAfter(id, 'filter', rangeStep(column, r)),
    fillNulls: (column: string) => addStepAfter(id, 'fill_null', { columns: { [column]: null } }),
  }
})

/** «Cancel» on a slow preview (or Esc): stopped on the server too, nothing of another node
 *  shown, and the way back in the grid's place, with the focus on it. */
function cancelPreview() {
  const id = computingNodeId.value
  if (!id) return
  const name = nodeName(id)
  previewSeq++
  previewSlots.stop('preview')
  endCompute()
  stopProfile()
  preview.value = null
  previewNodeId.value = null
  inputShownFor.value = null
  previewLoading.value = false
  previewError.value = ''
  previewNote.value = t('dataGrid.cancelled', { name })
  cancelledNodeId.value = id
  nextTick(() => (document.querySelector('.pv-again') as HTMLElement | null)?.focus())
}
/** «Compute again» after a Cancel: the same node, from the start. */
function computeAgain() {
  const id = cancelledNodeId.value
  cancelledNodeId.value = null
  if (!id || !findNode(id)) return
  previewNote.value = ''
  refreshForNode(id)
  // the button goes with the note: the focus to the preview's region, not to the page
  nextTick(() => (document.querySelector('.viewbody .datagrid') as HTMLElement | null)?.focus())
}

/** The columns a model that has not run will hand on, as a table without rows: the node's own, or a
 *  step's after it; the line over it says that the rows come with the model's Run, and which names
 *  wait for it. No count, no profile, no value to filter on: there is no row. */
const expectedPreview = shallowRef<PreviewResult | null>(null)
const previewIsExpected = computed(() => !!preview.value && toRaw(preview.value) === expectedPreview.value)
function showExpected(nodeId: string, expected: ExpectedColumns) {
  endCompute()
  stopCount()
  stopProfile()
  cancelledNodeId.value = null
  inputShownFor.value = null
  nodeColumns[nodeId] = expected.columns
  const res: PreviewResult = { columns: expected.columns, rows: [], row_count: 0, truncated: false }
  expectedPreview.value = res
  preview.value = res
  previewNodeId.value = nodeId
  previewError.value = ''
  previewMs.value = 0
  rowCount.value = { state: 'none' }
  const parts = [nodeId === expected.modelId
    ? t('models.node.previewColumnsBeforeRun')
    : t('models.node.previewColumnsAfterModel', { model: nodeName(expected.modelId) })]
  if (expected.later.length) parts.push(t('models.node.previewColumnsLater', { names: expected.later.join(', ') }))
  previewNote.value = parts.join(' ')
  previewLoading.value = false
}

let previewSeq = 0 // only the LAST preview launched writes the result and turns the skeleton off
async function runPreview(nodeId: string) {
  const { chain, body, key } = previewBody(nodeId)
  const { sourceNode, afterScript } = chain
  if (body && key && !fresh(previewMemo.get(key)) && computingNodeId.value !== nodeId) beginCompute(nodeId)
  // the seq ALWAYS moves on: a preview that does not start must invalidate the old one
  // still in flight too, or that one would write its result on the new node
  const seq = ++previewSeq
  if (!sourceNode?.data?.parquetKey || !body || !key) {
    previewSlots.cancel('preview')
    // after a model that has not run: the columns it will hand on, without rows
    if (afterScript && findNode(afterScript)?.type === MODEL_NODE_TYPE) {
      let expected: ExpectedColumns | null = null
      try {
        expected = await expectedColumns(nodeId)
      } catch { /* the input's columns did not come: the sentence alone, below */ }
      if (seq !== previewSeq) return
      if (expected) {
        showExpected(nodeId, expected)
        return
      }
    }
    endCompute()
    stopCount()
    preview.value = null
    previewNodeId.value = nodeId
    inputShownFor.value = null
    previewLoading.value = !!sourceNode && fileLoads.converting(sourceNode.id) // its rows are on their way (openFile)
    // what a script writes exists only during a run: the editor cannot preview it
    previewError.value = ''
    previewNote.value = afterScript ? t(`${stepTexts(afterScript)}.previewAfterRun`) : ''
    return
  }
  previewError.value = ''
  // the data come from a script's last run: say which, and whether its code changed since.
  // While the input of a step not set yet is on screen its line stays until the answer.
  const note = scriptNote(afterScript)
  if (inputShownFor.value !== nodeId) previewNote.value = note
  const hit = fresh(previewMemo.get(key))
  if (hit) {
    endCompute()
    previewNote.value = note
    showPreview(nodeId, hit.res, key, body, 0)
    previewLoading.value = false
    return
  }
  const t0 = performance.now()
  const skeleton = previewLoading.value // the skeleton is up: it stays its minimum, no flash
  try {
    const early = ahead.coming(nodeId)
    if (early) previewSlots.cancel('preview')
    const res = await (early?.catch(() => apiPreview(body, 'preview')) ?? apiPreview(body, 'preview'))
    previewMemo.set(key, { at: Date.now(), res })
    memoSeen.value++
    cacheCheckAfterPreview()
    if (seq === previewSeq) {
      if (skeleton) await skeletonPad(t0)
      if (seq !== previewSeq) return
      endCompute()
      previewNote.value = note
      showPreview(nodeId, res, key, body, performance.now() - t0)
    } else {
      nodeColumns[nodeId] = res.columns
    }
  } catch (e) {
    // "overtaken by a newer one" is not an error: it must never be shown
    if (seq === previewSeq && !isSuperseded(e)) {
      endCompute()
      preview.value = null
      previewNodeId.value = nodeId
      inputShownFor.value = null
      const message = errMessage(e)
      // a node just added and not set yet: not an error in red, the hint to set it, over
      // its input's rows when this page has them
      if (/required parameter missing: '/.test(message) || statIsUnset(message)) showInputInstead(nodeId)
      else {
        previewNote.value = ''
        previewError.value = message
      }
    }
  } finally {
    if (seq === previewSeq) previewLoading.value = false
  }
}

// ── The steps around the one on screen, ready before one goes there ──────────────────
const memoSeen = ref(0) // the page's memory has changed (it is not reactive by itself)
const inMemory = (id: string) => { const { key } = previewBody(id); return !!key && !!fresh(previewMemo.peek(key)) }
const ahead = createPreviewAhead<PreviewResult>({
  near: () => {
    const at = previewNodeId.value
    if (!at) return []
    const line = chainAlong(chainNodes(), chainEdges(), at)
    const beside = line.find((s) => s.id === at)
    return [...new Set([...(beside?.after ?? []), ...(beside?.before ?? []), ...nearestFirst(line.map((s) => s.id), at)])]
  },
  lacks: (id) => cachedNodes.has(id) && !inMemory(id),
  keyOf: (id) => previewBody(id).key,
  ask: async (id) => {
    const { body, key } = previewBody(id)
    const res = await apiPreview(body!, 'ahead')
    previewMemo.set(key!, { at: Date.now(), res })
    memoSeen.value++
    nodeColumns[id] = res.columns
    return res
  },
  drop: () => previewSlots.cancel('ahead'),
  free: () => opening.value === 'ready' && !editorGone && !computingNodeId.value && !busy.value && !inHand.value && !followedRuns.value
    && !['preview', 'cols', 'count', 'profile', 'top'].some((slot) => previewSlots.busy(slot)),
})
watch(() => [...cachedNodes].join(), () => ahead.start())
onNodeMouseEnter(({ node }) => ahead.over(node.id))
onNodeMouseLeave(() => ahead.over(null))
onUnmounted(() => ahead.stop())
/** Along the strip of steps over the table: the node lights up on the canvas, and comes into view. */
function goAlong(id: string, passing: boolean, still: boolean) {
  if (selectedId.value === id) return
  selectedId.value = id
  refreshForNode(id, passing)
  selectOnCanvas(id)
  nextTick(() => revealNode(id, still))
}
const stepReady = (id: string) => memoSeen.value >= 0 && inMemory(id)

// ── What the tab bar says about the rows on screen ─────────────────────────────────
const seenAtText = computed(() => (previewSeenAt.value ? new Date(previewSeenAt.value).toLocaleTimeString(fmt.locale.value, { hour: '2-digit', minute: '2-digit' }) : ''))
const computeSeconds = computed(() => (computingNodeId.value ? Math.floor((clock.value - computeStartedAt.value) / 1000) : 0))
// the columns of the node being computed when this page knows them (its last preview, a
// source's schema): the grid's header names them at once over the rows that are going
const computingColumns = computed<ColumnInfo[] | null>(() => (computingNodeId.value ? knownColumns(computingNodeId.value) : null))
// the step on screen is recomputed from its source at every preview: its upstream step is
// over the cache cap (the panel and the node say it too)
const shownCacheSkipped = computed(() => {
  const s = previewNodeId.value && !computingNodeId.value ? nodeStats[previewNodeId.value] : null
  return s?.cacheState === 'skipped' ? fmt.count(s.cacheCap ?? 0) : null
})
const slowCompute = computed(() => !!computingNodeId.value && computeSeconds.value >= 2)
// the source of the chain on screen (or being computed), and its development sample
const shownSource = computed(() => {
  const id = computingNodeId.value ?? previewNodeId.value
  return id ? resolveChain(getNodes.value, getEdges.value, id, scriptSources.value).sourceNode : null
})
const shownSample = computed(() => (shownSource.value?.type === 'source' ? sampleLabel(shownSource.value.data, t, fmt.count) : null))

// ── The Report tab: a statistics node's report, on the chain its preview reads ───────
// the node the panel is about (selected; else the one computed or on screen), when it is a
// hypothesis test: only then is there a third tab. With any other node: back to Table.
const statNodeId = computed(() => {
  const id = selectedId.value ?? computingNodeId.value ?? inputShownFor.value ?? previewNodeId.value
  const n = id ? findNode(id) : null
  return id && n?.type === 'operation' && statIsOp(n.data?.opType) ? id : null
})
const statReportChain = computed<StatReportChain | null>(() => {
  const body = statNodeId.value ? previewBody(statNodeId.value).body : null
  return body ? { engine: flowEngine.value, bucket: body.bucket, input_key: body.input_key, operations: body.operations } : null
})
// the header band names the step only when the person named it: the name the editor makes
// up («Two-sample t test amount ~ channel») is the page's own title and subject again
const statReportStep = computed(() => String((statNodeId.value ? findNode(statNodeId.value)?.data?.label : '') ?? '').trim())
const statReportMemory = new Recent<StatReportShown>(STAT_REPORT_REMEMBERED)
// a model node's report: the pages of its latest trial or run, drawn from the results the run kept
// (docs/specs/statistical-models.md, «The report»); its runs are those GET …/outputs gives Script nodes
const modelReportNodeId = computed(() => {
  const id = selectedId.value ?? computingNodeId.value ?? inputShownFor.value ?? previewNodeId.value
  if (id && findNode(id)?.type === 'bayes_model') return id
  return id && findNode(id)?.type === 'model' ? id : null
})
const modelReportRuns = computed<StatModelRuns | null>(() => {
  const id = modelReportNodeId.value
  if (!id || flowId.value === null) return null
  const trial = scriptTrials[id]
  const entry = scriptOutputs.value[id]
  const bayes = findNode(id)?.type === 'bayes_model'
  return { flowId: flowId.value, ...statModelReportOf(entry, bayes ? (reportViews[id] ?? 'posterior') : 'posterior'),
    running: !!trial && (trial.status === 'PENDING' || trial.status === 'STARTED') }
})
// the Report tab's Run runs what it shows: the prior predictive check when that is the page
function runModelReport(id: string) {
  runScriptNode(id, modelReportRuns.value?.view === 'prior' ? 'prior_predictive' : undefined)
}
const reportNodeId = computed(() => statNodeId.value ?? modelReportNodeId.value)
watch(reportNodeId, (id) => { if (!id && viewTab.value === 'report') viewTab.value = 'table' })
// the step's changes against its input: the selected node's own preview only. Compared with
// the columns of the node before as this page knows them already (a source's, or that node's
// own preview), so the marks come with the rows; when they are not known yet the input's
// columns are asked after the rows, and the summary keeps the place of «N removed» meanwhile.
const previewInput = computed<ColumnInfo[] | null>(() => {
  const id = previewNodeId.value
  const node = id ? findNode(id) : null
  if (!preview.value || !node || id !== selectedId.value || node.type !== 'operation') return null
  return knownColumns(leftOf(id!))
})
const changesPending = computed(() => {
  const id = previewNodeId.value
  const node = id ? findNode(id) : null
  // asked after the rows while the panel's columns load; a node before that never says its
  // columns (a Script's) leaves no marks rather than a place kept forever
  return !!preview.value && !computingNodeId.value && node?.type === 'operation' && id === selectedId.value
    && previewInput.value === null && columnsLoading.value
})
const previewChanges = computed(() => {
  const node = previewNodeId.value ? findNode(previewNodeId.value) : null
  const upstream = previewInput.value
  if (!preview.value || !node || !upstream) return null
  const op = String(node.data?.opType ?? '')
  // a hypothesis test answers with a table of results, not with its input reshaped: «new»
  // on each of its ten columns and «removed» for every column it did not read say nothing
  if (statIsOp(op)) return null
  const renames = op === 'rename' ? (node.data?.params?.mapping ?? {}) : {}
  return columnChanges(upstream, preview.value.columns, renames, consumedColumns(op, node.data?.params))
})
// «N columns removed» opens the list of the columns removed, under its own button; the
// cache's mark opens what it means
const removedOpen = ref(false)
const popByKey = ref(false) // opened from the keyboard: these panels are there at once
const removedPop = ref<HTMLElement | null>(null)
const cacheOpen = ref(false)
const cachePop = ref<HTMLElement | null>(null)
const popLeft = ref(0)
usePopover(removedOpen, removedPop, () => { removedOpen.value = false })
usePopover(cacheOpen, cachePop, () => { cacheOpen.value = false })
watch(previewChanges, () => { removedOpen.value = false })
watch(previewNodeId, () => { cacheOpen.value = false })
/** Where a popover of the bar opens: under the button that opened it, kept inside the bar. */
function anchorTo(e: MouseEvent, width = 260) {
  const btn = e.currentTarget as HTMLElement | null
  const bar = btn?.closest('.pv-bar') as HTMLElement | null
  if (!btn || !bar) return
  const b = bar.getBoundingClientRect()
  popLeft.value = Math.max(0, Math.min(btn.getBoundingClientRect().left - b.left, b.width - width))
}
function toggleRemoved(e: MouseEvent) {
  anchorTo(e)
  popByKey.value = e.detail === 0
  cacheOpen.value = false
  removedOpen.value = !removedOpen.value
}
function toggleCache(e: MouseEvent) {
  anchorTo(e, 320)
  popByKey.value = e.detail === 0
  removedOpen.value = false
  cacheOpen.value = !cacheOpen.value
}
// the list takes the focus (read out, and leaving it closes it); a click elsewhere closes it
function onRemovedOutside(e: PointerEvent) {
  const el = e.target as HTMLElement | null
  if (removedPop.value?.contains(el) || el?.closest?.('.pv-removed')) return
  removedOpen.value = false
}
// the explanation holds no control: the panel itself takes the focus, so Esc and Tab close it
watch(cacheOpen, (open) => { if (open) nextTick(() => cachePop.value?.focus()) })
watch(removedOpen, (open) => {
  if (open) {
    document.addEventListener('pointerdown', onRemovedOutside, true)
    nextTick(() => removedPop.value?.focus())
  } else {
    document.removeEventListener('pointerdown', onRemovedOutside, true)
  }
})
onUnmounted(() => document.removeEventListener('pointerdown', onRemovedOutside, true))
const summaryRows = computed(() => {
  const r = preview.value
  if (!r) return ''
  if (previewIsExpected.value) return t('models.node.rowsAfterRun')
  return rowsPhrase(r.rows.length, r.truncated, rowCount.value, t, (n) => fmt.count(n))
})
// the same, as short as a node of the canvas says it, for a narrow bar
const summaryRowsShort = computed(() => {
  const r = preview.value
  if (!r) return ''
  if (previewIsExpected.value) return t('models.node.rowsAfterRunShort')
  return nodeRowsPhrase(r.rows.length, r.truncated, rowCount.value, t, (n) => fmt.count(n))
})
// One announcement a click, once everything about it has arrived (rows, count, changes): the
// summary itself changes three or four times, and the running seconds are never read out.
const liveText = ref('')
const settledSummary = computed(() => {
  const r = preview.value
  if (!r || computingNodeId.value || rowCount.value.state === 'counting' || changesPending.value) return ''
  const parts = [nodeFullName(previewNodeId.value), summaryRows.value]
  if (rowCount.value.state === 'failed') parts.push(rowCount.value.slow ? t('dataGrid.countSlow') : t('dataGrid.countFailed'))
  parts.push(t('dataGrid.columns', { n: r.columns.length }, r.columns.length))
  const removed = previewChanges.value?.removed.length ?? 0
  if (removed) parts.push(t('dataGrid.removed', { n: removed }, removed))
  if (shownCacheSkipped.value) parts.push(t('dataGrid.cacheCap'))
  return parts.filter(Boolean).join(' · ')
})
watch(settledSummary, (now) => {
  if (!now) return
  // emptied first: the same words again (a step computed again) are said again
  liveText.value = ''
  nextTick(() => { liveText.value = now })
})
// a sample on the source is suggested, never switched on behind the person's back: when the
// source is big (its rows, not the step's: a Group by's 30 rows over 42 million still cost
// the 42 million), while a node computes slowly or beside its rows
const offerSample = computed(() => {
  if (shownSample.value || shownSource.value?.type !== 'source') return false
  if (!suggestSample(shownSource.value.data?.rows, rowCount.value)) return false
  return slowCompute.value || (!!preview.value && !computingNodeId.value)
})
// the «…» menu the sample goes into when the bar is narrow
const moreOpen = ref(false)
const morePop = ref<HTMLElement | null>(null)
usePopover(moreOpen, morePop, () => { moreOpen.value = false })
function sampleFromMenu() {
  moreOpen.value = false
  openSourceSample()
}
function openSourceSample() {
  const src = shownSource.value
  if (!src) return
  selectedId.value = src.id
  refreshForNode(src.id)
  nextTick(() => (document.querySelector('.samplebox .sel-trigger, .samplebox select') as HTMLElement | null)?.focus())
}

// ── Distinct values of a column at the selected node's INPUT ─────────
// (for the in/not_in filter's picker: unique on the chain upstream, cache included)
async function fetchDistinctValues(column: string): Promise<any[]> {
  const nodeId = selectedId.value
  if (!nodeId) return []
  const node = findNode(nodeId)
  const inc = buildIncoming(getEdges.value)
  let sourceNode: Node | null = null
  let ops: Operation[] = []
  if (node?.type === 'source') {
    // the source node's upstream filters: the values come from the source's RAW data (not
    // from the chain, which would hold the filters themselves)
    sourceNode = node
  } else {
    const leftId =
      inc.get(nodeId)?.left ?? (node?.parentNode ? inc.get(node.parentNode)?.left : undefined)
    if (!leftId) return []
    ;({ sourceNode, operations: ops } = resolveChain(getNodes.value, getEdges.value, leftId, scriptSources.value))
  }
  if (!sourceNode?.data?.parquetKey) return []
  const res = await apiPreview({
    bucket: sourceNode.data.bucket ?? bucket,
    input_key: sourceNode.data.parquetKey,
    operations: [
      ...ops,
      { type: 'select', params: { columns: [column] } },
      { type: 'unique', params: {} },
      { type: 'sort', params: { by: column } },
      { type: 'limit', params: { n: 200 } },
    ],
    limit: 200,
  }, `values:${column}`)
  return res.rows.map((r) => r[column]).filter((v) => v !== null)
}

// ── Chart: runs the node's chain + extra aggregations on the engine ──
async function chartQuery(extraOps: Operation[], limit = 1000): Promise<PreviewResult | null> {
  const nodeId = selectedId.value ?? leafNodeId(getNodes.value, getEdges.value)
  const { sourceNode, operations: ops } = resolveChain(getNodes.value, getEdges.value, nodeId, scriptSources.value)
  if (!sourceNode?.data?.parquetKey) return null
  return await apiPreview({
    bucket: sourceNode.data.bucket ?? bucket,
    input_key: sourceNode.data.parquetKey,
    operations: [...ops, ...extraOps],
    limit,
  }, 'chart')
}

// ── Export (csv/xlsx download of the selected node) ─────────────────────
async function exportSelected(format: 'csv' | 'xlsx') {
  const nodeId = selectedId.value ?? leafNodeId(getNodes.value, getEdges.value)
  const { sourceNode, operations: ops } = resolveChain(getNodes.value, getEdges.value, nodeId, scriptSources.value)
  if (!sourceNode?.data?.parquetKey) {
    setStatus(t('flowEditor.exportNoData'), 'error')
    return
  }
  const node = findNode(nodeId)
  const label = node?.type === 'source' ? 'source' : (node?.data?.opType ?? 'node')
  const filename = `${flowName.value.trim() || 'tabularia'}_${label}.${format}`
    .toLowerCase().replace(/[^a-z0-9._-]+/g, '_')

  busy.value = true
  setStatus(t('flowEditor.exporting', { format: format.toUpperCase() }), 'busy')
  try {
    await api.exportData({
      bucket: sourceNode.data.bucket ?? bucket,
      input_key: sourceNode.data.parquetKey,
      operations: ops,
      format,
      filename,
    })
    setStatus(t('flowEditor.downloaded', { filename }), 'ok')
  } catch (e) {
    setStatus(t('flowEditor.exportFailed', { error: errMessage(e) }), 'error')
  } finally {
    busy.value = false
  }
}

// ── Run (async through Celery) ─────────────────────────────────────────
// The click on Run opens the dialog; the real launch goes through the GATEWAY when the
// flow is saved → run history. When the canvas has Output nodes, every output becomes a
// run (the destination is configured on the node); without Output nodes the classic
// path stays (optional publishing from the dialog).
const runDialogOpen = ref(false)
const runDialogError = ref('')

interface OutputSummary {
  id: string
  label: string
  detail: string
  error: string | null
}

function outputNodes() {
  return getNodes.value.filter((n) => n.type === 'output')
}

function describeOutput(n: Node): OutputSummary {
  const d = n.data ?? {}
  if ((d.destType ?? 'datasource') === 'database') {
    const conn = connectionsList.value.find((c) => c.id === d.connectionId)
    let error: string | null = null
    if (d.connectionId == null) error = t('flowEditor.chooseConnection')
    else if (!conn) error = t('flowEditor.connectionUnavailable')
    else if (conn.db_type === 's3') error = t('flowEditor.connectionIsS3')
    else if (!d.table?.trim()) error = t('flowEditor.enterTargetTable')
    else if (d.mode === 'delete_insert' && !(d.keys ?? []).length) error = t('nodePanel.keysNeeded')
    return {
      id: n.id,
      label: t('flowEditor.tableLabel', { table: d.table?.trim() || '…' }),
      detail: conn
        ? `${conn.name} (${conn.db_type}) · ${d.mode === 'replace' ? t('flowEditor.destModeReplace') : d.mode === 'delete_insert' ? t('flowEditor.destModeDeleteInsert', { keys: (d.keys ?? []).join(', ') }) : t('flowEditor.destModeAppend')}`
        : '',
      error,
    }
  }
  if ((d.destType ?? 'datasource') === 's3') {
    const conn = connectionsList.value.find((c) => c.id === d.connectionId)
    const bucket = d.s3Bucket?.trim() || conn?.database?.trim() || ''
    let error: string | null = null
    if (d.connectionId == null) error = t('flowEditor.chooseS3Connection')
    else if (!conn) error = t('flowEditor.connectionUnavailable')
    else if (conn.db_type !== 's3') error = t('flowEditor.connectionNotS3')
    else if (!d.s3Key?.trim()) error = t('flowEditor.enterS3Key')
    else if (!bucket) error = t('flowEditor.noBucketError')
    const parts = (d.partitionBy ?? []).length
      ? t('flowEditor.partitionsLabel', { list: (d.partitionBy as string[]).join(', ') })
      : ''
    return {
      id: n.id,
      label: `S3 ${bucket ? `${bucket}/` : ''}${d.s3Key?.trim() || '…'}`,
      detail: conn ? `${conn.name} · ${d.s3Format ?? 'parquet'}${parts}` : '',
      error,
    }
  }
  if ((d.destType ?? 'datasource') === 'sftp') {
    const conn = connectionsList.value.find((c) => c.id === d.connectionId)
    const name = (d.sftpFileName ?? '').trim()
    let error: string | null = null
    if (d.connectionId == null) error = t('sftp.chooseConnection')
    else if (!conn) error = t('flowEditor.connectionUnavailable')
    else if (conn.db_type !== 'sftp') error = t('sftp.connectionNotSftp')
    else if (!name) error = t('sftp.enterFileName')
    const folder = (d.sftpFolder ?? '').trim()
    return {
      id: n.id,
      label: `SFTP ${folder ? `${folder.replace(/\/$/, '')}/` : ''}${name || '…'}`,
      detail: conn ? `${conn.name} · ${d.sftpFormat ?? 'csv'}` : '',
      error,
    }
  }
  if ((d.destType ?? 'datasource') === 'email') {
    const conn = connectionsList.value.find((c) => c.id === d.connectionId)
    const to: string[] = d.emailTo ?? []
    let error: string | null = null
    if (d.connectionId == null) error = t('flowEditor.chooseSmtpConnection')
    else if (!conn) error = t('flowEditor.connectionUnavailable')
    else if (conn.db_type !== 'smtp') error = t('flowEditor.connectionNotSmtp')
    else if (!to.length) error = t('flowEditor.enterRecipients')
    else if (!d.emailSubject?.trim()) error = t('flowEditor.enterSubject')
    return {
      id: n.id,
      label: t('flowEditor.emailLabel', { to: to.join(', ') || '…' }),
      detail: conn ? `${conn.name} · ${d.attachmentFormat ?? 'xlsx'}` : '',
      error,
    }
  }
  const proj = projectsList.value.find((p) => p.id === d.projectId)
  let error: string | null = null
  if (!d.name?.trim()) error = t('flowEditor.enterDatasourceName')
  else if (d.projectId == null) error = t('flowEditor.chooseFolder')
  else if (d.publishMode === 'delete_insert' && !(d.publishKeys ?? []).length) error = t('nodePanel.keysNeeded')
  let pubMode = ''
  if (d.publishMode === 'append' || d.publishMode === 'delete_insert') {
    pubMode = d.publishMode === 'append' ? t('flowEditor.destPubAppend') : t('flowEditor.destPubDeleteInsert', { keys: (d.publishKeys ?? []).join(', ') })
    if (d.publishCompact) pubMode += ` · ${t('flowEditor.destPubCompact')}`
  }
  return {
    id: n.id,
    label: t('flowEditor.datasourceLabel', { name: d.name?.trim() || '…' }),
    detail: [proj ? t('flowEditor.folderDetail', { name: proj.name }) : '', pubMode].filter(Boolean).join(' · '),
    error,
  }
}

const runOutputs = computed(() => outputNodes().map(describeOutput))

// ── Edges move only where the engine works ────────────────────────────────
// Every data edge ran its dashes forever (eleven endless animations on a flow nobody was
// touching): motion that said nothing. At rest the edges are still, drawn whole (the
// sequence edges stay violet and dashed: the two are told apart by more than colour). They
// run only along what leads to the node whose preview is being computed, and everywhere
// while a run of this flow started here is being followed. Nothing under reduced motion
// (main.css).
const followedRuns = ref(0) // runs of this flow the editor is polling
watch([currentSnap, flowEngine, () => followedRuns.value > 0], () => { ahead.changed(); ahead.start() }) // the steps ahead: of the flow as it is now
const NO_EDGES = new Set<string>()
const workingEdges = computed<Set<string>>(() => {
  const trying = Object.values(scriptTrials).some((x) => x.status === 'PENDING' || x.status === 'STARTED')
  // along what the steps at work read, when it is known which they are
  if (followedRuns.value > 0 && !trying && runSteps.along.value) return runSteps.along.value
  if (followedRuns.value > 0 || trying) return new Set(getEdges.value.filter((e) => (e.targetHandle as string) !== 'seq-in').map((e) => e.id))
  if (!computingNodeId.value) return NO_EDGES
  return upstreamEdgeIds(getNodes.value.map((n) => ({ id: n.id, position: n.position, parentNode: n.parentNode })), chainEdges(), computingNodeId.value)
})
// The step of the run that is at work, on its node (composables/useRunSteps.ts)
const runSteps = useRunSteps(flowStore, canvasEl, {
  flowId: () => flowId.value, runs: runsApi, broke: (id, error) => fail([id], error),
})
// The assistant's turn while it goes on, drawn over the canvas and never in it (composables/useAssistantSketch.ts)
const assistantSketch = useAssistantSketch(flowStore, canvasEl, {
  busy: (id) => runSteps.steps.has(id) || (nodeWork.at.has(id) && nodeWork.at.get(id)!.failed === undefined),
  slide: (moves) => slideNodes(moves),
})
const assistantNodeKind = (id: string) => { const n = findNode(id); return n ? canvasNodeKind(n) : assistantSketch.sketchOf(id) ? 'drawn' : null }
const sketchWords = useSketchWords((id) => datasources.value.find((d) => d.id === id))
const sketchName = (id: string) => { const s = assistantSketch.sketchOf(id); return s ? sketchWords(s).title : nodeName(id) }
function revealSketch(id: string) {
  const box = findNode(id) ? null : assistantSketch.boxOf(id)
  if (!box) return revealNode(id)
  camera.stay()
  if (!camera.seen(box)) void camera.goTo(viewOn(box, paneSize.value, getViewport().zoom), 300)
}
/** The node a run launched here ends at: its Output, or the last step of a flow without one. */
const runEnd = (nodeId = '') => nodeId || (outputNodes().length ? '' : leafNodeId(getNodes.value, getEdges.value))
watch(workingEdges, (now) => {
  for (const e of getEdges.value) {
    const on = now.has(e.id)
    if (!!e.animated !== on) e.animated = on
  }
})
/** A light goes along these edges, in their order. Null when there is nothing to see: no edge, a hidden tab, reduced motion. */
let wave: ReturnType<typeof playWave> | undefined
function waveAlong(edges: { id: string; source: string; target: string }[], color: string, quiet: string[] = []) {
  if (!edges.length || !canvasEl.value || document.hidden || reducedMotion()) return null
  const way = runWave(edges)
  wave?.stop()
  wave = playWave(canvasEl.value, way, color, new Set(quiet))
  return { at: (id: string) => (way.nodes.get(id) ?? 0) * wave!.step }
}
/** These Outputs have been written: a wave goes along what led to them, and each is ticked as it gets there. */
function succeed(ids: string[]) {
  const nodes = getNodes.value.map((n) => ({ id: n.id, position: n.position, parentNode: n.parentNode }))
  const along = new Set(ids.flatMap((id) => [...upstreamEdgeIds(nodes, chainEdges(), id)]))
  const going = waveAlong(getEdges.value.filter((e) => along.has(e.id)), 'var(--accent-2)', ids)
  if (!going) return tick(ids)
  for (const id of ids) setTimeout(() => tick([id]), going.at(id))
  for (const id of ids) runSteps.reach(id, going.at(id))
}
/** A run has failed: the light goes along what led to the step it stopped at, and goes out there. An error that
    names no step, or one that two steps answer to, marks nothing: the bar says it as before. */
function fail(ends: string[], error: string | null | undefined) {
  const id = failedNodeId(getNodes.value, getEdges.value, ends, error)
  if (!id) return
  const mark = () => { if (findNode(id)) failedNodes.set(id, error ?? '') }
  const nodes = getNodes.value.map((n) => ({ id: n.id, position: n.position, parentNode: n.parentNode }))
  const along = upstreamEdgeIds(nodes, chainEdges(), id)
  const going = waveAlong(getEdges.value.filter((e) => along.has(e.id)), 'var(--accent)', [id])
  if (!going) return mark()
  const token = pollToken
  setTimeout(() => { if (token === pollToken) mark() }, going.at(id))
}
// The tests on the nodes they check (composables/useTestMarks.ts); the light of those that fail is one, over all that leads to them
const testsOnCanvas = useTestMarks({
  saved: () => savedSnap.value, now: currentSnap, tests: () => flowsApi.listTests(flowId.value!),
  light: (ids) => {
    const nodes = getNodes.value.map((n) => ({ id: n.id, position: n.position, parentNode: n.parentNode }))
    const along = new Set(ids.flatMap((id) => [...upstreamEdgeIds(nodes, chainEdges(), id)]))
    // the edges alone: a node on the way has not failed
    return waveAlong(getEdges.value.filter((e) => along.has(e.id)), 'var(--danger)', nodes.map((n) => n.id))?.at ?? null
  },
})
watch(publishOpen, (open) => { if (!open) testsOnCanvas.uncovered() })
function openTest(id: number) {
  testsOnCanvas.look.value = { id }
  viewTab.value = 'tests'
}
/** Opened from «Go to the failed node», said on another page: that step is marked, chosen and in view. */
function pointAtFailure() {
  const led = failureLed.value
  if (!led || led.flow !== flowId.value || opening.value !== 'ready') return
  failureLed.value = null
  const id = failedNodeId(getNodes.value, getEdges.value, outputNodes().map((n) => n.id), led.error)
  // the published version failed, and the canvas has gone past it: the step in that place is shown, and not
  // said to be broken; what happened is said either way, since the notice that led here has gone
  const past = led.published && hasUnpublished.value
  setStatus(t(past ? 'runsLive.failedPast' : id ? 'runsLive.failedHere' : 'runsLive.failedNowhere', { error: knownError(led.error, t) }), 'error', !!id && !past)
  if (!id) return
  if (!past) failedNodes.set(id, led.error)
  selectedId.value = id
  refreshForNode(id)
  nextTick(() => selectOnCanvas(id))
  setTimeout(() => { if (!editorGone) revealNode(id) }, 750) // once the flow has its place
}
watch(failureLed, pointAtFailure)
onNodeDragStart(() => wave?.stop())
/** Follows a run to its end: the edges move meanwhile. */
async function following<T>(poll: () => Promise<T>): Promise<T> {
  runSteps.begin(pollToken)
  followedRuns.value++
  try {
    return await poll()
  } finally {
    if (!--followedRuns.value) runSteps.end()
  }
}

// control nodes (refresh/runflow/script/container): they require the server-side orchestration
const hasControlNodes = () =>
  getNodes.value.some((n) => CONTROL_TYPES.has(n.type ?? ''))

function run() {
  if (deniedToObserver()) return
  if (opening.value !== 'ready' && deniedToGit()) return // never what an old copy says
  // flows with control nodes → server orchestration (refresh→output→runflow), no dialog:
  // the configuration is on the nodes
  if (hasControlNodes()) {
    if (flowId.value === null) {
      setStatus(t('flowEditor.saveFlowForControlNodes'), 'error')
      return
    }
    executeOrchestration()
    return
  }
  const outs = outputNodes()
  if (outs.length) {
    // the outputs require the gateway (history, RBAC, credentials)
    if (flowId.value === null) {
      setStatus(t('flowEditor.saveFlowForOutputNodes'), 'error')
      return
    }
    const bad = runOutputs.value.find((o) => o.error)
    if (bad) {
      selectedId.value = bad.id
      setStatus(`${bad.label}: ${bad.error}`, 'error')
      return
    }
  } else {
    const leaf = leafNodeId(getNodes.value, getEdges.value)
    const { sourceNode } = resolveChain(getNodes.value, getEdges.value, leaf, scriptSources.value)
    if (!sourceNode?.data?.parquetKey) return
  }
  runDialogError.value = ''
  runDialogOpen.value = true
}

async function executeRun(publish: PublishSpec | null) {
  if (outputNodes().length) {
    await executeOutputRuns()
    return
  }
  const leaf = leafNodeId(getNodes.value, getEdges.value)
  const { sourceNode, operations: ops } = resolveChain(getNodes.value, getEdges.value, leaf, scriptSources.value)
  if (!sourceNode?.data?.parquetKey) {
    runDialogOpen.value = false
    return
  }
  runDialogError.value = ''
  busy.value = true // only for the length of the LAUNCH: the canvas stays usable during the run
  pollToken++ // new cycle: the earlier runs' polls stop
  failedNodes.clear()
  try {
    if (flowId.value !== null) {
      // path with history: the gateway records the run and publishes the output
      const launched = await runsApi.launch(flowId.value, {
        bucket: sourceNode.data.bucket ?? bucket,
        input_key: sourceNode.data.parquetKey,
        operations: ops,
        publish,
        save_memory: saveMemory.value,
      })
      runDialogOpen.value = false // closed ONLY at a successful launch
      setStatus(t('flowEditor.runStarted', { id: launched.id }), 'busy')
      void following(() => pollRun(launched.id)) // in the background: no lock on the editor
    } else {
      // unsaved flow: direct run, without history or publishing. The SERVER assigns the output
      // key (out/<uuid> write-once): here we no longer choose it, only the task_id is polled.
      const res = await apiTransform({
        bucket: sourceNode.data.bucket ?? bucket,
        input_key: sourceNode.data.parquetKey,
        output_key: '',
        operations: ops,
        ...(saveMemory.value ? { save_memory: true } : {}),
      })
      runDialogOpen.value = false
      setStatus(t('flowEditor.taskStarted', { id: res.task_id }), 'busy')
      void following(() => pollTask(res.task_id))
    }
  } catch (e) {
    // 409 duplicate name / 403 permissions: the dialog stays open with the input intact
    runDialogError.value = errMessage(e)
  } finally {
    busy.value = false
  }
}

// server-side orchestration (flows with control nodes): the gateway does refresh →
// output → runflow. It returns at once, the flow's history is polled.
async function executeOrchestration() {
  // the editor runs the DRAFT: what the canvas holds is saved first (a flow from Git has nothing to save)
  history.flush()
  if (dirty.value && !(await saveFlow())) return
  busy.value = true
  pollToken++
  failedNodes.clear()
  try {
    const { run_id } = await flowsApi.runNow(flowId.value!, 'development', runsDraft(!observerOnly.value, hasUnpublished.value, gitManaged.value), flowName.value)
    setStatus(t('flowEditor.orchestrationStarted'), 'busy')
    void following(() => pollOrchestration(run_id))
  } catch (e) {
    setStatus(t('flowEditor.errorGeneric', { error: errMessage(e) }), 'error')
  } finally {
    busy.value = false
  }
}

const polled = new Set<number>() // the runs this editor has followed
const goingHere = computed(() => liveRuns.value.filter((r) => r.kind === 'flow' && r.objectId === flowId.value && r.runId !== null && !(r.published && hasUnpublished.value)).map((r) => r.runId).join())
watch(goingHere, () => { void takeUpRuns() })
/** One comes back, or arrives, while this flow runs: it is followed from the step it is at. Not the published
 *  version once the canvas has gone past it: what goes there is not what is here. */
async function takeUpRuns() {
  if (!goingHere.value || opening.value !== 'ready' || followedRuns.value) return
  const turn = pollToken
  const runs = await Promise.all(goingHere.value.split(',').map((id) => runsApi.get(Number(id)).catch(() => null)))
  if (editorGone || turn !== pollToken || followedRuns.value) return // one was started here meanwhile
  const going = runs.flatMap((r) => (r && !polled.has(r.id) && (r.status === 'PENDING' || r.status === 'STARTED') ? [r] : []))
  if (!going.length) return
  setStatus(t('flowFollow.going'), 'busy')
  for (const run of going) {
    if (run.kind === 'orchestration') void following(() => pollOrchestration(run.id))
    else {
      const node = nodeOfRun(run, getNodes.value, flowId.value) ?? ''
      void following(() => pollRun(run.id, node ? runOutputs.value.find((o) => o.id === node)?.label : '', node))
    }
  }
}

// polls the ORCHESTRATION RUN by id (run-now creates it): it tracks the whole run even
// for flows without an Output node, which make no runs of their own.
async function pollOrchestration(runId: number) {
  polled.add(runId)
  const token = pollToken
  // soon at first, then every two seconds, for five minutes at most
  const looks = createLooks({ cap: 2000, limit: 300_000 })
  while (await looks.next()) {
    if (token !== pollToken) return
    let run
    try {
      run = await runsApi.get(runId)
    } catch {
      continue
    }
    if (token !== pollToken) return
    void runSteps.look(run)
    if (run.status === 'SUCCESS') {
      setStatus(t('flowEditor.orchestrationCompleted'), 'ok')
      // an e-mail that may fail without stopping the flow says nothing of itself here
      succeed(outputNodes().filter((n) => n.data?.stopOnFailure !== false).map((n) => n.id))
      refreshDatasources()
      return
    }
    if (run.status === 'FAILURE') {
      if (!runSteps.broken.value) fail(outputNodes().map((n) => n.id), run.error) // else it was marked as it broke
      setStatus(t('flowEditor.orchestrationError', { error: run.error ? knownError(run.error, t) : t('flowEditor.unknownError') }), 'error')
      return
    }
  }
  setStatus(t('flowEditor.orchestrationTimeout'), 'info')
}

// The fields' names are those the server-side resolver reads again for the scheduled
// runs (services/flow_resolver): keeping them aligned is what prevents a node from
// working with the Run button and sending to nobody on schedule.
function emailSpecOf(d: any) {
  return {
    connection_id: d.connectionId,
    to: d.emailTo ?? [],
    cc: d.emailCc ?? [],
    subject: d.emailSubject ?? '',
    body: d.emailBody ?? '',
    body_is_html: !!d.emailHtml,
    attachment_name: (d.attachmentName ?? '').trim(),
    attachment_format: d.attachmentFormat ?? 'xlsx',
    stop_on_failure: d.stopOnFailure !== false,
    timezone: String(d.timezone ?? '').trim(), // of the dates in subject and attachment name
  }
}

// Dry run of the email node: the same body as a real run, but the gateway sets the
// recipient (the signed-in user) and nothing is published. It serves to see the
// attachment really generated before sending it to someone else.
async function emailTestSelected() {
  const node = selectedNode.value
  if (!node) return
  if (flowId.value === null) {
    setStatus(t('flowEditor.emailTestNeedsSavedFlow'), 'error')
    return
  }
  const { sourceNode, operations: ops } = resolveChain(getNodes.value, getEdges.value, node.id, scriptSources.value)
  if (!sourceNode?.data?.parquetKey) {
    setStatus(t('flowEditor.outputMissingChain'), 'error')
    return
  }
  busy.value = true
  try {
    const launched = await runsApi.emailTest(flowId.value, {
      bucket: sourceNode.data.bucket ?? bucket,
      input_key: sourceNode.data.parquetKey,
      operations: ops,
      email: emailSpecOf(node.data),
      save_memory: saveMemory.value,
    })
    setStatus(t('flowEditor.emailTestStarted'), 'busy')
    pollRun(launched.id, t('flowEditor.emailTestLabel'))
  } catch (e) {
    setStatus(errMessage(e), 'error')
  } finally {
    busy.value = false
  }
}

// one run per Output node: each one's chain is its left input
async function executeOutputRuns() {
  runDialogError.value = ''
  busy.value = true
  pollToken++ // new cycle: the earlier runs' polls stop
  failedNodes.clear()
  try {
    for (const node of outputNodes()) {
      const label = describeOutput(node).label
      const { sourceNode, operations: ops } = resolveChain(getNodes.value, getEdges.value, node.id, scriptSources.value)
      if (!sourceNode?.data?.parquetKey) {
        runDialogError.value = `${label}: ${t('flowEditor.outputMissingChain')}`
        selectedId.value = node.id
        return // dialog open: the outputs launched already go on anyway
      }
      const d = node.data
      const destType = d.destType ?? 'datasource'
      let publish = null
      let destination = null
      let email = null
      let mirror: MirrorSpec | null = null
      if (destType === 'email') {
        email = emailSpecOf(d)
      } else if (destType === 'database') {
        destination = {
          type: 'database' as const,
          connection_id: d.connectionId,
          table: d.table.trim(),
          mode: d.mode ?? 'append',
          keys: d.mode === 'delete_insert' ? (d.keys ?? []) : [],
          post_sql: d.postSql ?? '',
        }
      } else if (destType === 'sftp') {
        // the gateway adds the run's number and the flow's name for the template
        destination = {
          type: 'sftp' as const,
          connection_id: d.connectionId,
          folder: (d.sftpFolder ?? '').trim(),
          file_name: (d.sftpFileName ?? '').trim(),
          format: d.sftpFormat ?? 'csv',
          timezone: String(d.timezone ?? '').trim(),
        }
      } else if (destType === 's3') {
        destination = {
          type: 's3' as const,
          connection_id: d.connectionId,
          bucket: d.s3Bucket?.trim() ?? '',
          key: d.s3Key.trim(),
          format: d.s3Format ?? 'parquet',
          partition_by: d.partitionBy ?? [],
          timezone: String(d.timezone ?? '').trim(),
        }
      } else {
        publish = {
          name: d.name.trim(),
          project_id: d.projectId,
          description: d.description ?? '',
          // the person's own choice: append and delete and insert imply overwrite, and the gateway
          // knows it; a gateway of an earlier version, which does not know the mode, then refuses
          // the run (409) instead of overwriting the datasource with the changed rows alone
          overwrite: !!d.overwrite,
          mode: d.publishMode ?? 'replace',
          keys: d.publishMode === 'delete_insert' ? (d.publishKeys ?? []) : [],
          compact: d.publishMode && d.publishMode !== 'replace' ? !!d.publishCompact : false,
          sort_keys: d.sortKeys ?? [],
        }
        // the S3 copy IN ADDITION to the datasource, as a scheduled run sends it
        // (gateway flow_resolver): best effort, it never fails the publish
        if (d.mirrorEnabled && d.mirrorConnectionId && String(d.mirrorKey ?? '').trim()) {
          mirror = {
            connection_id: d.mirrorConnectionId,
            bucket: String(d.mirrorBucket ?? '').trim(),
            key: String(d.mirrorKey ?? '').trim(),
            timezone: String(d.timezone ?? '').trim(),
          }
        }
      }
      try {
        const launched = await runsApi.launch(flowId.value!, {
          bucket: sourceNode.data.bucket ?? bucket,
          input_key: sourceNode.data.parquetKey,
          operations: ops,
          publish,
          destination,
          email,
          mirror,
          save_memory: saveMemory.value,
        })
        setStatus(`${label}: ${t('flowEditor.outputRunStarted', { id: launched.id })}`, 'busy')
        void following(() => pollRun(launched.id, label, node.id))
      } catch (e) {
        // 409 duplicate name / 403 permissions: the dialog stays open on the error
        runDialogError.value = `${label}: ${errMessage(e)}`
        selectedId.value = node.id
        return
      }
    }
    runDialogOpen.value = false // all launched
  } finally {
    busy.value = false
  }
}

// cancellation token: a new CYCLE of runs (or the unmount) invalidates the earlier
// polls; the polls of the same cycle (one run per Output node) live together
let pollToken = 0
onUnmounted(() => {
  pollToken++
})

async function pollRun(runId: number, label = '', nodeId = '') {
  polled.add(runId)
  const token = pollToken // captures the current cycle (bumped by executeRun*)
  const prefix = label ? `${label}: ` : ''
  const looks = createLooks({ cap: 1500, limit: AN_HOUR })
  while (await looks.next()) {
    if (token !== pollToken) return // page closed or new cycle of runs: stop
    let run
    try {
      run = await runsApi.get(runId) // the GET reconciles the state on the gateway
    } catch {
      continue
    }
    if (token !== pollToken) return
    runSteps.saw(runEnd(nodeId), run)
    if (run.status === 'SUCCESS') {
      let target = run.publish_name ? ` → datasource “${run.publish_name}”` : ''
      if (run.destination) {
        try {
          const d = JSON.parse(run.destination)
          target = d.type === 's3'
            ? ` → s3://${d.bucket}/${d.written_key ?? d.key}` // the key its placeholders gave
            : d.type === 'sftp'
              ? ` → sftp://${d.host}${d.path ?? ''}`
              : ` → ${d.db_type} ${d.database ? d.database + '.' : ''}${d.table}`
        } catch { /* unreadable summary: the base message stays */ }
      }
      setStatus(`${prefix}${t('flowEditor.completedRows', { rows: run.rows_written })}${target}`, 'ok')
      if (nodeId) succeed([nodeId])
      if (run.datasource_id) refreshDatasources() // usable in the picker at once
      return
    }
    if (run.status === 'FAILURE') {
      // a trial e-mail names no Output: nothing is marked
      fail(nodeId ? [nodeId] : outputNodes().length ? [] : [leafNodeId(getNodes.value, getEdges.value)], run.error)
      setStatus(`${prefix}${t('flowEditor.errorInline', { error: knownError(run.error, t) })}`, 'error')
      return
    }
  }
  setStatus(`${prefix}${t('flowEditor.runTimeout')}`, 'error')
}

async function pollTask(id: string) {
  const token = pollToken
  const looks = createLooks({ cap: 1000, limit: 120_000 })
  while (await looks.next()) {
    if (token !== pollToken) return
    const st = await api.taskStatus(id)
    if (token !== pollToken) return
    runSteps.saw(runEnd(), { id: 0, status: st.status, rows_written: st.result?.rows_written ?? null, error: st.error ?? null })
    if (st.status === 'SUCCESS') {
      setStatus(t('flowEditor.taskCompleted', { rows: st.result?.rows_written }), 'ok')
      return
    }
    if (st.status === 'FAILURE') {
      fail([leafNodeId(getNodes.value, getEdges.value)], st.error)
      setStatus(t('flowEditor.errorGeneric', { error: st.error }), 'error')
      return
    }
  }
  setStatus(t('flowEditor.taskTimeout'), 'error')
}
</script>

<template>
  <div v-label-fields class="app" :class="{ 'grid-grows': gridGrows }" :style="appStyle">
    <Toolbar
      class="toolbar"
      data-tour="editor-toolbar"
      :status="status ?? idleStatus"
      :status-kind="statusKind"
      :busy="busy"
      :can-run="canRun"
      :flow-name="flowName"
      :projects="projectsList"
      :project-id="projectId"
      :engine="flowEngine"
      :production-engine="flowProductionEngine"
      :save-memory="saveMemory"
      :options-locked="observerOnly || gitManaged || opening !== 'ready'"
      @update:save-memory="saveMemory = $event"
      :read-only="observerOnly"
      @upload="onUpload"
      @add-op="addOperation"
      @add-source="addSource()"
      @run="run"
      @save="saveFlow"
      @logout="leave"
      :dirty="dirty"
      :just-published="justPublished"
      :just-saved="!!saved"
      :published-version="publishedVersion"
      :has-unpublished="hasUnpublished"
      :can-publish="canPublish"
      :nothing-to-publish="nothingToPublish"
      :git-managed="gitManaged"
      :saving="saving || opening !== 'ready'"
      :unknown="opening === 'asked' && !savedName && !loadBlocked"
      :check="check"
      @check-again="openAgain().then(refreshIfMoved)"
      :publishing="publishing"
      @publish="startPublish"
      @update:flow-name="flowName = $event"
      @update:project-id="projectId = $event"
    />
    <p v-if="gitManaged" class="git-band" role="status" data-testid="git-band">
      <GitBranch :size="14" aria-hidden="true" />
      <span>{{ gitBranch ? $t('flowEditor.gitManagedBranch', { branch: gitBranch }) : $t('flowEditor.gitManaged') }}</span>
    </p>
    <p v-if="alsoOpenBy.length" class="also-open" role="status">
      <Users :size="14" aria-hidden="true" />
      <span>{{ $t('presence.alsoOpenBy', { who: alsoOpenLabel }) }}</span>
      <span class="also-open-why">{{ $t('presence.lastSaveWins') }}</span>
    </p>

    <div class="sidebar" data-tour="editor-palette">
      <OpSidebar
        :operations="operations" :loading="!operations.length && !operationsLost" :read-only="observerOnly || gitManaged" :scripting="scriptingAvailable" :containers="containersAvailable"
        :scripting-off="scriptingEditor.state.value?.disabled_reason === 'kubernetes'"
        :containers-off="registriesEditor.state.value?.disabled_reason === 'kubernetes'"
        :mlflow-connections="connectionsList.filter((c) => c.db_type === 'mlflow').length"
        @add="addFromPalette"
      />
    </div>

    <div
      ref="canvasEl" class="canvas" :class="[arriving, { held }, emptyStart && { 'file-over': fileDrag.hand.value?.over === 'floor', 'file-coming': fileLoads.unborn.size }]" data-tour="editor-canvas" tabindex="-1"
      @drop="onCanvasDrop" @dragover="onCanvasDragOver" @dragleave="onCanvasDragLeave"
      @contextmenu="onCanvasContextMenu" @keydown.capture="onCanvasKeys"
    >
      <!-- the canvas' keys, listed («?» opens it from the keyboard) -->
      <GridKeys v-if="!loadBlocked" ref="canvasKeys" class="canvas-keys" :groups="keyHelp.groups.value" :title="$t('appKeys.title')" :label="$t('canvasKeys.button')" wide />
      <div v-if="loadBlocked" class="not-open" role="alert">
        <ShieldAlert :size="22" />
        <h2>{{ $t('flowEditor.cannotOpenTitle') }}</h2>
        <p>{{ loadBlocked }}</p>
        <button v-if="retryOpen" type="button" data-testid="open-again" @click="openRefused"><RotateCw :size="13" aria-hidden="true" /> {{ $t('flowOpening.failedAgain') }}</button>
      </div>
      <!-- a saved flow this tab has not seen yet: where it is about to be -->
      <Transition name="ghost">
        <div v-if="opening === 'asked' && !loadBlocked" class="ghost-at" role="status">
          <CanvasGhost /><span class="sr-only">{{ $t('flowOpening.loading') }}</span>
        </div>
      </Transition>
      <VueFlow
        :nodes="initialNodes"
        :default-viewport="kept?.view"
        :nodes-draggable="!held"
        :nodes-connectable="!held && !gitManaged"
        :connection-radius="0"
        :edges-updatable="nodesConnectable && !held && !gitManaged && !observerOnly"
        :edge-updater-radius="9"
        :min-zoom="0.2"
        :zoom-on-double-click="false"
        :delete-key-code="null"
      >
        <template #edge-default="props">
          <FlowEdge v-bind="props" />
        </template>
        <!-- the thread being pulled is ours, not Vue Flow's own line -->
        <template #connection-line />
        <template #zoom-pane>
          <SpliceThread :open="splice.open.value" />
          <FlowGuides :lines="splice.open.value ? null : guides.lines.value" />
          <LinkThread :link="link" :name="nodeName" :kind="inputKind" />
          <AssistantSketch :sketch="assistantSketch" :words="sketchWords" />
          <RunSteps :run="runSteps" />
          <TestMarks :tests="testsOnCanvas" :name="nodeName" @open="openTest" />
        </template>
        <template #node-source="props">
          <SourceNode :id="props.id" :data="props.data" />
        </template>
        <template #node-operation="props">
          <OperationNode :id="props.id" :data="props.data" />
        </template>
        <template #node-foreach="props">
          <ForeachNode :id="props.id" :data="props.data" />
        </template>
        <template #node-output="props">
          <OutputNode :id="props.id" :data="props.data" />
        </template>
        <template #node-refresh="props">
          <RefreshNode :id="props.id" :data="props.data" />
        </template>
        <template #node-runflow="props">
          <RunFlowNode :id="props.id" :data="props.data" />
        </template>
        <template #node-script="props">
          <ScriptNode :id="props.id" :data="props.data" />
        </template>
        <template #node-container="props">
          <ContainerNode :id="props.id" :data="props.data" />
        </template>
        <template #node-model="props">
          <ModelNode :id="props.id" :data="props.data" />
        </template>
        <template #node-model_predict="props">
          <PredictNode :id="props.id" :data="props.data" />
        </template>
        <template #node-bayes_model="props">
          <BayesModelNode :id="props.id" :data="props.data" />
        </template>
        <template #node-comment="props">
          <CommentNode :id="props.id" :data="props.data" />
        </template>
        <Background pattern-color="#2a2f3a" :gap="16" />
        <!-- Vue Flow's four buttons came without a name (an icon alone, nothing for a screen
             reader, no tooltip): drawn here, in the icons of the three beside them -->
        <Controls>
          <template #control-zoom-in>
            <ControlButton class="vue-flow__controls-zoomin" :title="$t('canvasKeys.zoomIn')" :aria-label="$t('canvasKeys.zoomIn')" :disabled="viewport.zoom >= maxZoom" @click="zoomIn()">
              <Plus :size="13" />
            </ControlButton>
          </template>
          <template #control-zoom-out>
            <ControlButton class="vue-flow__controls-zoomout" :title="$t('canvasKeys.zoomOut')" :aria-label="$t('canvasKeys.zoomOut')" :disabled="viewport.zoom <= minZoom" @click="zoomOut()">
              <Minus :size="13" />
            </ControlButton>
          </template>
          <template #control-fit-view>
            <ControlButton class="vue-flow__controls-fitview" :title="$t('canvasKeys.fitView')" :aria-label="$t('canvasKeys.fitView')" @click="fitView()">
              <Maximize :size="13" />
            </ControlButton>
          </template>
          <template #control-interactive>
            <ControlButton
              class="vue-flow__controls-interactive"
              :title="canvasLocked ? $t('canvasKeys.unlock') : $t('canvasKeys.lock')"
              :aria-label="$t('canvasKeys.lock')"
              :aria-pressed="canvasLocked"
              @click="setInteractive(canvasLocked)"
            >
              <component :is="canvasLocked ? Lock : LockOpen" :size="13" />
            </ControlButton>
          </template>
          <ControlButton :title="$t('flowEditor.orderFlowTitle')" :aria-label="$t('flowEditor.orderFlowTitle')" @click="autoLayout">
            <Wand2 :size="13" />
          </ControlButton>
          <ControlButton :title="$t('flowEditor.undoTitle')" :aria-label="$t('flowEditor.undoTitle')" :disabled="!canUndo" @click="undo">
            <Undo2 :size="13" />
          </ControlButton>
          <ControlButton :title="$t('flowEditor.redoTitle')" :aria-label="$t('flowEditor.redoTitle')" :disabled="!canRedo" @click="redo">
            <Redo2 :size="13" />
          </ControlButton>
        </Controls>
        <MiniMap
          pannable
          zoomable
          position="bottom-right"
          :width="180"
          :height="110"
          :node-color="miniMapColor"
          :node-border-radius="3"
          mask-color="color-mix(in srgb, var(--bg) 72%, transparent)"
          mask-stroke-color="var(--accent)"
          :mask-stroke-width="1"
          :aria-label="$t('flowEditor.miniMapLabel')"
        />
      </VueFlow>
      <FileGhost :drag="fileDrag" />
      <LinkPicker ref="linkPicker" :link="link" :flow="flowStore" :name="nodeFullName" :kind="inputKind" @pick="linkNodes" @reveal="(id: string) => revealNode(id, true)" @close="focusNodeOf(canvasEl, $event)" />
      <RunFollow :run="runSteps" :camera="camera" :name="nodeName" />
      <AssistantAway :sketch="assistantSketch" :camera="camera" :name="sketchName" :quiet="runSteps.live.value" @close="canvasEl?.focus({ preventScroll: true })" />
      <NodeEnterBack :inside="nodeEnter" />
    </div>

    <div class="panel" data-tour="editor-panel" :class="{ tabbed: aiReady }">
      <div
        class="panel-resizer"
        role="separator"
        aria-orientation="vertical"
        tabindex="0"
        :aria-label="$t('flowEditor.resizePanel')"
        :title="$t('flowEditor.resizeHint')"
        @mousedown="startPanelResize"
        @keydown="panelKeys"
      />
      <div v-if="aiReady" v-roving.slide data-fin="tabs" class="panel-tabs" role="tablist" :aria-label="$t('flowAssistant.panelTabs')">
        <button
          type="button"
          role="tab"
          :aria-selected="rightTab === 'node'"
          :class="{ on: rightTab === 'node' }"
          @click="rightTab = 'node'"
        ><SlidersHorizontal :size="13" /> {{ $t('flowAssistant.tabNode') }}</button>
        <button
          type="button"
          role="tab"
          :aria-selected="rightTab === 'assistant'"
          :class="{ on: rightTab === 'assistant' }"
          @click="rightTab = 'assistant'"
        ><Sparkles :size="13" /> {{ $t('flowAssistant.tabAssistant') }}</button>
      </div>
      <FlowAssistant
        v-if="aiReady && aiStatus"
        v-show="rightTab === 'assistant'"
        :active="rightTab === 'assistant'"
        :status="aiStatus"
        :flow-id="flowId"
        :engine="flowEngine"
        :selected-id="assistantSelection"
        :snapshot="serializeCanvas"
        :counters="assistantCounters"
        :node-kind="assistantNodeKind"
        @apply="applyAssistant"
        @working="assistantSketch.follow"
        @point="assistantSketch.pointed.value = $event"
        @reveal="revealSketch"
      />
      <NodePanel
        v-show="!aiReady || rightTab === 'node'"
        :inert="held"
        :node="selectedNode"
        :operations="operations"
        :input-columns="inputColumns"
        :right-columns="rightColumns"
        :columns-loading="columnsLoading"
        :placeholders="placeholders"
        :fetch-distinct="fetchDistinctValues"
        :datasources="datasources"
        :projects="projectsList"
        :connections="connectionsList"
        :flows="flowsList"
        :current-flow-id="flowId"
        :flow-name="flowName"
        :script-outputs="scriptOutputs"
        :script-trials="scriptTrials"
        :flow-dirty="dirty"
        :has-data-out="selectedHasDataOut"
        :can-join="canJoin"
        :read-only="observerOnly || gitManaged"
        @script-run="runScriptNode"
        @script-check="(id: string) => runScriptNode(id, 'prior_predictive')"
        @update="patchSelected"
        @delete="deleteSelected"
        @join="selectedId && takeOut(selectedId)"
        @export="exportSelected"
        @preview="previewSelected"
        @email-test="emailTestSelected"
      />
    </div>

    <SheetPickerDialog
      :open="!!sheetChoice"
      :filename="sheetChoice?.file.name ?? ''"
      :sheets="sheetChoice?.sheets ?? []"
      :hidden="sheetChoice?.hidden ?? []"
      :read="sheetChoice?.read ?? ''"
      @choose="importSheets"
      @close="sheetChoice = sheetsNext.shift() ?? null"
    />

    <RunDialog
      :open="runDialogOpen"
      :can-publish="flowId !== null"
      :projects="projectsList"
      :default-project-id="projectId"
      :error="runDialogError"
      :busy="busy"
      :outputs="runOutputs"
      @confirm="executeRun"
      @cancel="runDialogOpen = false"
    />

    <div class="grid" data-tour="editor-preview">
      <div
        class="grid-resizer"
        role="separator"
        aria-orientation="horizontal"
        tabindex="0"
        :aria-label="$t('flowEditor.resizePreview')"
        :title="$t('flowEditor.resizeHint')"
        @mousedown="startGridResize"
        @keydown="viewKeys"
      />
      <div class="viewhead">
      <div v-roving.main.slide data-fin="tabs" class="viewtabs" role="tablist" :aria-label="$t('appKeys.viewTabs')">
        <button
          role="tab"
          :class="{ active: viewTab === 'table' }"
          :aria-selected="viewTab === 'table'"
          :aria-label="$t('flowEditor.tableTab')"
          @click="viewTab = 'table'"
        ><Table2 :size="13" aria-hidden="true" /><span class="vt-label">{{ $t('flowEditor.tableTab') }}</span></button>
        <button
          role="tab"
          :class="{ active: viewTab === 'chart' }"
          :aria-selected="viewTab === 'chart'"
          :aria-label="$t('flowEditor.chartTab')"
          @click="viewTab = 'chart'"
        ><BarChart3 :size="13" aria-hidden="true" /><span class="vt-label">{{ $t('flowEditor.chartTab') }}</span></button>
        <button
          v-if="reportNodeId"
          role="tab"
          :class="{ active: viewTab === 'report' }"
          :aria-selected="viewTab === 'report'"
          :aria-label="$t('statReport.tab')"
          @click="viewTab = 'report'"
        ><FileChartColumn :size="13" aria-hidden="true" /><span class="vt-label">{{ $t('statReport.tab') }}</span></button>
        <button
          role="tab"
          :class="{ active: viewTab === 'tests' }"
          :aria-selected="viewTab === 'tests'"
          :aria-label="$t('flowTests.tab')"
          data-testid="tests-tab"
          @click="viewTab = 'tests'"
        ><ClipboardCheck :size="13" aria-hidden="true" /><span class="vt-label">{{ $t('flowTests.tab') }}</span></button>
      </div>
        <!-- what the rows on screen are: whose (always first, where it stays), how many of how
             many, what the step removed; while a node computes, its name, the seconds, and
             the way out. Not a live region: one announcement a click, below. -->
        <div class="pv-bar">
          <p id="pv-summary" class="pv-summary" :title="settledSummary || undefined">
            <template v-if="computingNodeId">
              <span class="pv-node" :title="nodeFullName(computingNodeId)">{{ nodeName(computingNodeId) }}</span>
              <span v-if="computingWord" class="pv-part">{{ $t('dataGrid.computing') }}</span>
              <span v-if="slowCompute" class="pv-part">{{ $t('dataGrid.seconds', { s: computeSeconds }) }}</span>
            </template>
            <template v-else-if="preview">
              <span class="pv-node" :title="nodeFullName(previewNodeId)">{{ nodeName(previewNodeId) }}</span>
              <span class="pv-part pv-rows"><span class="pv-long">{{ summaryRows }}</span><span class="pv-short">{{ summaryRowsShort }}</span></span>
              <!-- rows read in a visit before this one say when, and can be read again -->
              <span v-if="previewSeenAt" class="pv-part pv-quiet pv-failed pv-seen" :title="$t('flowOpening.seenAtWhy')"><span class="pv-long">{{ $t('flowOpening.seenAt', { when: seenAtText }) }}</span><span class="pv-short">{{ seenAtText }}</span><button
                type="button"
                class="pv-retry"
                data-testid="seen-again"
                :aria-label="`${$t('flowOpening.seenAt', { when: seenAtText })}. ${$t('flowOpening.seenAgain')}`"
                :title="$t('flowOpening.seenAgain')"
                @click="previewAgain"
              ><RotateCw :size="11" aria-hidden="true" /></button></span>
              <span v-if="rowCount.state === 'counting'" class="pv-part pv-quiet">{{ $t('dataGrid.counting') }}</span>
              <span
                v-else-if="rowCount.state === 'failed'"
                class="pv-part pv-quiet pv-failed"
                :title="rowCount.slow ? $t('dataGrid.countSlowTitle') : countError || undefined"
              >{{ rowCount.slow ? $t('dataGrid.countSlow') : $t('dataGrid.countFailed') }}<button
                type="button"
                class="pv-retry"
                :aria-label="$t('dataGrid.countAgain')"
                :title="$t('dataGrid.countAgain')"
                @click="countRetry"
              ><RotateCw :size="11" aria-hidden="true" /></button></span>
              <span class="pv-part">{{ $t('dataGrid.columns', { n: preview.columns.length }, preview.columns.length) }}</span>
              <!-- «N columns removed», «−N» when the bar is narrow (its name stays whole) -->
              <span v-if="previewChanges?.removed.length" class="pv-part">
                <button
                  type="button"
                  class="pv-removed"
                  aria-haspopup="true"
                  :aria-expanded="removedOpen"
                  aria-controls="pv-removed-list"
                  :aria-label="$t('dataGrid.removed', { n: previewChanges.removed.length }, previewChanges.removed.length)"
                  @click="toggleRemoved"
                ><span class="pv-long">{{ $t('dataGrid.removed', { n: previewChanges.removed.length }, previewChanges.removed.length) }}</span><span
                  class="pv-short"
                  aria-hidden="true"
                >−{{ previewChanges.removed.length }}</span></button>
              </span>
              <!-- the step is computed again at every preview: said quietly, explained on
                   demand; an icon alone (its name kept) when the bar is narrow -->
              <span v-if="shownCacheSkipped" class="pv-part">
                <button
                  type="button"
                  class="pv-removed pv-cache"
                  aria-haspopup="true"
                  :aria-expanded="cacheOpen"
                  aria-controls="pv-cache-why"
                  :aria-label="$t('dataGrid.cacheCap')"
                  :title="$t('nodeStats.noCache', { n: shownCacheSkipped })"
                  @click="toggleCache"
                ><RefreshCw :size="11" aria-hidden="true" /><span class="pv-long">{{ $t('dataGrid.cacheCap') }}</span></button>
              </span>
            </template>
            <span v-if="shownSample && (computingNodeId || preview)" class="pv-part pv-sample"><FlaskConical :size="11" aria-hidden="true" /> {{ shownSample }}</span>
          </p>
          <Transition name="pop" :css="!popByKey">
          <div
            v-if="removedOpen && previewChanges?.removed.length"
            id="pv-removed-list"
            ref="removedPop"
            class="pv-pop"
            :style="{ left: `${popLeft}px` }"
            role="group"
            :aria-label="$t('dataGrid.removedTitle')"
            tabindex="-1"
          >
            <p class="pv-pop-title">{{ $t('dataGrid.removedTitle') }}</p>
            <ul>
              <li v-for="c in previewChanges.removed" :key="c">{{ c }}</li>
            </ul>
          </div>
          </Transition>
          <Transition name="pop" :css="!popByKey">
          <div
            v-if="cacheOpen && shownCacheSkipped"
            id="pv-cache-why"
            ref="cachePop"
            class="pv-pop pv-pop-text"
            :style="{ left: `${popLeft}px` }"
            role="group"
            :aria-label="$t('dataGrid.cacheCap')"
            tabindex="-1"
          >
            <p>{{ $t('nodePanel.cacheSkipped', { n: shownCacheSkipped }) }}</p>
          </div>
          </Transition>
          <span class="sr-only" role="status" aria-live="polite">{{ liveText }}</span>
          <GridKeys v-if="viewTab === 'table' && (preview || computingNodeId)" profile />
          <button
            v-if="offerSample"
            type="button"
            class="pv-action pv-sample-btn"
            :title="$t('dataGrid.useSampleTitle')"
            @click="openSourceSample"
          >
            <FlaskConical :size="12" aria-hidden="true" /> {{ $t('dataGrid.useSample') }}
          </button>
          <!-- the bar narrow: «Use a sample» goes into a menu, first of what gives way -->
          <span v-if="offerSample" class="pv-more">
            <button
              type="button"
              class="pv-more-btn"
              aria-haspopup="menu"
              :aria-expanded="moreOpen"
              :aria-label="$t('dataGrid.moreActions')"
              :title="$t('dataGrid.moreActions')"
              @click="popByKey = $event.detail === 0; moreOpen = !moreOpen"
            ><MoreHorizontal :size="14" aria-hidden="true" /></button>
            <Transition name="pop" :css="!popByKey">
            <div v-if="moreOpen" ref="morePop" class="pv-pop pv-more-pop" role="menu">
              <button type="button" role="menuitem" class="pv-more-item" :title="$t('dataGrid.useSampleTitle')" @click="sampleFromMenu">
                <FlaskConical :size="12" aria-hidden="true" /> {{ $t('dataGrid.useSample') }}
              </button>
            </div>
            </Transition>
          </span>
          <button v-if="slowCompute" type="button" class="pv-action" @click="cancelPreview">
            <X :size="12" aria-hidden="true" /> {{ $t('dataGrid.cancel') }}
          </button>
        </div>
      </div>
      <ChainStrip v-if="viewTab !== 'tests'" :flow="flowStore" :at="selectedId" :name="nodeFullName" :ready="stepReady" @go="goAlong" />
      <div class="viewbody">
        <DataGrid
          v-if="viewTab === 'table'"
          :result="preview"
          :loading="previewLoading"
          :stale="!!computingNodeId"
          :error="previewError"
          :note="previewNote"
          :summary="summaryRows"
          summary-id="pv-summary"
          :changes="previewChanges"
          :count="rowCount"
          :pending-columns="computingColumns"
          :profile="profile"
          :profile-state="profileState"
          :profile-error="profileError"
          :profile-retry="profileRetry"
          :profile-whole="profileWhole"
          :column-detail="previewIsExpected ? undefined : columnDetail"
          :value-actions="valueActions"
          :empty="selectedId ? $t('dataGrid.nothingYet') : opening === 'asked' && !loadBlocked ? $t('flowOpening.loading') : undefined"
          :no-rows="previewIsExpected ? $t('models.node.noRowsBeforeRun') : undefined"
        >
          <template #action>
            <button v-if="cancelledNodeId" type="button" class="pv-again" @click="computeAgain">
              <RotateCw :size="13" aria-hidden="true" /> {{ $t('dataGrid.computeAgain') }}
            </button>
          </template>
        </DataGrid>
        <StatReportView
          v-else-if="viewTab === 'report' && reportNodeId"
          :node-id="reportNodeId"
          :chain="statReportChain"
          :step="statReportStep"
          :expanded="gridExpanded"
          :memory="statReportMemory"
          :model="statNodeId ? null : modelReportRuns"
          @expand="toggleGridExpanded"
          @run="modelReportNodeId && runModelReport(modelReportNodeId)"
          @view="(v: StatModelView) => modelReportNodeId && (reportViews[modelReportNodeId] = v)"
        />
        <FlowTestsPanel
          v-else-if="viewTab === 'tests'"
          :flow-id="flowId"
          :nodes="testNodes"
          :sources="testSources"
          :selected-id="selectedId"
          :read-only="observerOnly"
          :read-source="readTestSource"
          :read-result="readTestResult"
          :refresh-key="testsRefresh"
          :before-run="saveBeforeTests"
          :canvas="testsOnCanvas"
          @reveal="(id: string) => revealNode(id, !byHand())"
        />
        <ChartPanel v-else :columns="preview?.columns ?? []" :query="chartQuery" />
      </div>
    </div>
    <FlowQuickMenu ref="quickMenu" :items="shortcutItems" :actions="quickActions" @pick="addOperationAt" @action="onQuickAction" @customize="onQuickMenuClose(''); shortcutsOpen = true" @close="onQuickMenuClose" />
    <FlowShortcutsDialog
      :open="shortcutsOpen"
      :available="operations"
      :current="shortcutItems"
      :saving="shortcutsSaving"
      @save="saveShortcuts"
      @close="shortcutsOpen = false"
    />
    <Modal :open="publishOpen" :title="$t('flowPublish.dialogTitle')" :width="440" @close="publishOpen = false">
      <p class="leave-body">{{ $t('flowPublish.dialogBody', { name: flowName.trim() || '—' }) }}</p>
      <label class="publish-field">
        <span>{{ $t('flowPublish.messageLabel') }}</span>
        <textarea v-model="publishMessage" class="publish-message" rows="3" maxlength="500" :placeholder="$t('flowPublish.messagePlaceholder')" @keydown.ctrl.enter.prevent="confirmPublish(false)" @keydown.meta.enter.prevent="confirmPublish(false)" />
      </label>
      <div v-if="publishRefused" class="publish-refused" data-testid="publish-refused" role="alert">
        <p class="publish-refused-head"><XCircle :size="14" aria-hidden="true" /> {{ $t('flowTests.publishRefused') }}</p>
        <ul class="publish-refused-list">
          <li v-for="o in publishRefused.tests.filter((x) => !x.passed)" :key="o.test_id">
            <strong>{{ o.name }}</strong>
            <span v-if="o.error" class="pr-found"> — {{ o.error }}</span>
            <ul>
              <li v-for="(r, i) in o.rules.filter((x) => !x.passed)" :key="i">
                {{ ruleSummary(r.rule as any, t) }}<span v-if="r.found" class="pr-found"> — {{ $t('flowTests.found', { found: r.found }) }}</span>
              </li>
              <li v-if="o.expected && !o.expected.passed">
                {{ $t('flowTests.sameAsExpected') }}<span v-if="o.expected.found" class="pr-found"> — {{ $t('flowTests.found', { found: o.expected.found }) }}</span>
              </li>
            </ul>
          </li>
        </ul>
        <label v-if="publishRefused.can_force" class="publish-field">
          <span>{{ $t('flowTests.forceReason') }}</span>
          <input v-model="forceReason" type="text" maxlength="500" data-testid="publish-force-reason" :placeholder="$t('flowTests.forceReasonPlaceholder')" @keydown.enter.prevent="confirmPublish(true)" />
        </label>
        <p v-else class="publish-refused-note">{{ $t('flowTests.cannotForce') }}</p>
      </div>
      <p v-if="publishing" class="publish-running" role="status" data-testid="publish-running"><LoaderCircle :size="14" class="spin" aria-hidden="true" /> {{ $t('flowPublish.runningTests') }}</p>
      <template #footer>
        <button @click="publishOpen = false">{{ $t('flowPublish.cancel') }}</button>
        <button
          v-if="publishRefused?.can_force"
          class="danger"
          data-testid="publish-force"
          :disabled="publishing || !forceReason.trim()"
          @click="confirmPublish(true)"
        >{{ $t('flowTests.publishAnyway') }}</button>
        <button v-else-if="!publishRefused" class="primary" :disabled="publishing" @click="confirmPublish(false)">{{ $t('flowPublish.confirm') }}</button>
        <button v-else class="primary" :disabled="publishing" @click="confirmPublish(false)">{{ $t('flowTests.tryAgain') }}</button>
      </template>
    </Modal>
    <Modal :open="leaveOpen" :title="$t('flowEditor.leaveTitle')" :width="440" @close="answerLeaving(false)">
      <p class="leave-body">{{ $t('flowEditor.leaveBody', { name: flowName.trim() || '—' }) }}</p>
      <p v-if="filesOut.refused.length" class="leave-files" role="status" data-testid="leave-files">{{ $t('flowFiles.leaveRefused', { names: someNames(filesOut.refused) }, filesOut.refused.length) }}</p>
      <p v-if="filesOut.coming.length" class="leave-files" data-testid="leave-files">{{ $t('flowFiles.leaveComing', { names: someNames(filesOut.coming) }, filesOut.coming.length) }}</p>
      <template #footer>
        <button @click="answerLeaving(false)">{{ $t('flowEditor.leaveStay') }}</button>
        <button class="danger" @click="answerLeaving(true)">{{ $t('flowEditor.leaveDiscard') }}</button>
        <button class="primary" :disabled="leaveWaits || saving" @click="saveAndLeave">
          <template v-if="leaveWaits"><LoaderCircle :size="14" class="spin" aria-hidden="true" /> {{ $t('flowFiles.leaveWaiting', {}, filesOut.coming.length || 1) }}</template>
          <template v-else>{{ $t(filesOut.refused.length && !filesOut.coming.length ? 'flowFiles.leaveSave' : 'flowEditor.leaveSave') }}</template>
        </button>
      </template>
    </Modal>
  </div>
</template>

<style scoped>
.publish-running { display: flex; align-items: center; gap: 6px; margin: 10px 0 0; font-size: 12.5px; color: var(--muted); }
.publish-field { display: flex; flex-direction: column; gap: 4px; margin-top: 10px; font-size: 12.5px; }
.publish-field textarea, .publish-field input { width: 100%; resize: vertical; }
.publish-message { font-family: inherit; } /* a sentence, not code: the global textarea is monospace for SQL */
.publish-refused { margin-top: 12px; border: 1px solid color-mix(in srgb, var(--danger) 55%, var(--border)); border-radius: var(--radius); padding: 8px 12px 10px; font-size: 12.5px; }
.publish-refused-head { display: flex; align-items: center; gap: 6px; margin: 0 0 6px; color: var(--danger); font-weight: 600; }
.publish-refused-list, .publish-refused-list ul { margin: 0; padding-left: 18px; display: flex; flex-direction: column; gap: 3px; }
.publish-refused-list { max-height: 180px; overflow: auto; }
.publish-refused-note { margin: 8px 0 0; color: var(--muted); }
.pr-found { color: var(--muted); }
.not-open {
  position: absolute; inset: 0; z-index: 20; display: flex; flex-direction: column; align-items: center;
  justify-content: center; gap: 10px; padding: 24px; text-align: center; background: var(--bg);
}
.not-open svg { color: var(--warning); }
.not-open h2 { margin: 0; font-size: 16px; }
.not-open p { margin: 0; max-width: 520px; font-size: 13.5px; line-height: 1.5; color: var(--muted); }
/* A flow opened for the first time in this tab takes the place of the shape that waited for it: whole
   and at once, its steps first and their links a moment after. Not before it is where it is looked
   at: nothing jumps. A flow opened again has none of this: it is there. */
.canvas.placing :deep(.vue-flow__transformationpane) { visibility: hidden; }
.canvas.placing :deep(.vue-flow__node) { visibility: hidden !important; }
.ghost-at { position: absolute; inset: 0; overflow: hidden; pointer-events: none; }
.ghost-leave-active { transition: opacity 0.09s ease-out; }
.ghost-leave-to { opacity: 0; }
@media (prefers-reduced-motion: no-preference) {
  .canvas.in :deep(.vue-flow__node .node), .canvas.in :deep(.foreach-box), .canvas.in :deep(.comment-box) { animation: flow-step-in 0.22s var(--ease-out) backwards; }
  .canvas.in :deep(.vue-flow__edges) { animation: flow-links-in 0.26s ease-out 0.05s backwards; }
}
@media (prefers-reduced-motion: reduce) { .canvas.in :deep(.vue-flow__nodes) { animation: flow-links-in 0.14s ease-out; } }
@keyframes flow-step-in { from { opacity: 0; transform: scale(0.965); } }
@keyframes flow-links-in { from { opacity: 0; } }
/* a copy whose version is being checked: its notes and its boxes keep their size and words, as the rest */
.canvas.held :deep(.vue-flow__resize-control), .canvas.held :deep(.comment-text) { pointer-events: none; }
/* the click is answered at the first frame: a node chosen has its border whole at once (one left lets it go) */
.canvas :deep(.vue-flow__node.selected .node:not(:has(> .node-work))) { transition-duration: 0s; }
/* the right panel with the assistant beside the node settings */
.panel.tabbed { display: flex; flex-direction: column; min-height: 0; }
.panel.tabbed > .nodepanel, .panel.tabbed > .fa { flex: 1; min-height: 0; height: auto; }
.panel-tabs { display: flex; gap: 2px; padding: 6px 8px 0; border-bottom: 1px solid var(--border-soft); }
.panel-tabs button {
  display: inline-flex; align-items: center; gap: 5px; padding: 6px 10px; font-size: 12.5px;
  border: 0; border-bottom: 2px solid transparent; border-radius: 6px 6px 0 0; background: transparent;
  color: var(--muted); box-shadow: none;
}
.panel-tabs button:hover { color: var(--text); box-shadow: none; }
.panel-tabs button.on { color: var(--text); border-bottom-color: var(--accent); }

/* the preview's summary, in the tab bar: one line after the tabs, the node first and where
   it stays (the parts that arrive later are added after it, nothing before it moves), the
   actions at the right edge */
/* The bar is a size container: as it narrows, the parts give way in order, never cut in
   the middle of a word (critique of 2026-11-08: «Filter s…», «12 columns remove»):
   1. «Use a sample» goes into a «…» menu;  2. the cache's mark keeps its icon alone;
   3. «N columns removed» becomes «−N». The node's name keeps 14 characters at least, all of
   it in the tooltip; a part that still finds no room goes to a second line that is not
   shown (the whole sentence is the summary's tooltip). */
.viewhead { position: relative; z-index: 5; display: flex; align-items: center; gap: 12px; flex-shrink: 0; min-width: 0; container: pvbar / inline-size; }
.pv-bar { position: relative; flex: 1; min-width: 0; display: flex; align-items: center; gap: 6px; }
.pv-summary {
  display: flex; flex-wrap: wrap; align-items: baseline; row-gap: 12px; min-width: 0;
  /* room inside for the buttons' focus rings, which the clip would cut */
  height: 24px; padding: 4px; margin: -4px auto -4px -4px; overflow: hidden; white-space: nowrap;
  font-size: 12px; line-height: 16px; color: var(--muted); font-variant-numeric: tabular-nums;
}
.pv-node { flex: 1 1 14ch; min-width: 14ch; max-width: max-content; overflow: hidden; text-overflow: ellipsis; color: var(--text); font-weight: 500; }
.pv-part { flex: none; }
.pv-part::before { content: '·'; margin: 0 6px; color: var(--muted); }
.pv-quiet { opacity: 0.8; }
.pv-failed { display: inline-flex; align-items: baseline; gap: 4px; }
.pv-retry {
  margin: 0; padding: 0 2px; border: 0; background: none; box-shadow: none; color: inherit; line-height: 1;
  align-self: center; cursor: pointer;
}
.pv-retry:hover { color: var(--text); background: none; box-shadow: none; }
.pv-retry:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; border-radius: 3px; }
.pv-short { display: none; }
.pv-more { display: none; position: relative; flex: none; }
.pv-more-btn {
  display: inline-flex; align-items: center; justify-content: center; width: 24px; height: 24px; padding: 0;
  border: 1px solid transparent; border-radius: var(--radius-small); background: none; box-shadow: none; color: var(--muted);
}
.pv-more-btn:hover, .pv-more-btn[aria-expanded="true"] { color: var(--text); background: var(--panel-2); border-color: var(--border); box-shadow: none; }
.pv-more-btn:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }
.pv-more-pop { right: 0; left: auto; min-width: 0; width: max-content; padding: 4px; }
.pv-more-item { display: inline-flex; align-items: center; gap: 6px; width: 100%; padding: 5px 8px; font-size: 12px; border: 0; background: none; box-shadow: none; }
.pv-more-item:hover { background: var(--row-hover); box-shadow: none; }
@container pvbar (max-width: 1100px) {
  .pv-seen .pv-long { display: none; }
  .pv-seen .pv-short { display: inline; }
}
@container pvbar (max-width: 960px) {
  .pv-bar .pv-sample-btn { display: none; }
  .pv-bar .pv-more { display: inline-flex; }
}
@container pvbar (max-width: 860px) {
  .pv-cache .pv-long { display: none; }
}
@container pvbar (max-width: 780px) {
  .pv-removed .pv-long { display: none; }
  .pv-removed .pv-short { display: inline; }
}
/* 4. narrower still (a 1024px window): the tabs keep their icons (their names kept for the
   screen reader), the count says it as a node does («42,007,616 rows») */
.viewtabs button { display: inline-flex; align-items: center; gap: 5px; }
@container pvbar (max-width: 600px) {
  .viewtabs .vt-label { display: none; }
  .viewtabs button { padding: 4px 9px; }
  .pv-rows .pv-long { display: none; }
  .pv-rows .pv-short { display: inline; }
}
.pv-removed {
  margin: 0; padding: 0; border: 0; background: none; box-shadow: none; font: inherit; color: inherit;
  text-decoration: underline dotted; text-underline-offset: 3px; cursor: pointer;
}
.pv-removed:hover, .pv-removed[aria-expanded="true"] { color: var(--text); background: none; box-shadow: none; }
.pv-removed:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; border-radius: 3px; }
.pv-pop {
  position: absolute; top: calc(100% + 6px); z-index: 30;
  min-width: 180px; max-width: min(360px, 100%); max-height: 240px; overflow: auto;
  padding: 8px 10px; background: var(--panel); border: 1px solid var(--border);
  border-radius: var(--radius); box-shadow: var(--shadow-2); font-size: 12px;
}
.pv-pop:not(.pv-more-pop) { transform-origin: top left; } /* they hang from their button's left */
.pv-pop:focus { outline: none; }
.pv-pop-text { max-width: min(320px, 100%); }
.pv-pop-text p { margin: 0; line-height: 1.45; color: var(--text); }
.pv-cache { display: inline-flex; align-items: center; gap: 3px; text-decoration: none; }
.pv-cache .pv-long { text-decoration: underline dotted; text-underline-offset: 3px; }
.pv-pop-title { margin: 0 0 4px; color: var(--muted); }
.pv-pop ul { margin: 0; padding: 0; list-style: none; }
.pv-pop li { padding: 2px 0; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 11.5px; overflow-wrap: anywhere; }
.pv-sample { display: inline-flex; align-items: center; gap: 3px; }
.pv-sample svg { vertical-align: -1px; }
.pv-action {
  flex: none; display: inline-flex; align-items: center; gap: 4px;
  padding: 3px 9px; font-size: 12px;
}
.pv-again { display: inline-flex; align-items: center; gap: 5px; padding: 4px 10px; font-size: 12px; }

/* the «unsaved changes» dialog's text */
.leave-body { margin: 0; line-height: 1.5; }
.leave-files { margin: 10px 0 0; padding-left: 10px; border-left: 2px solid var(--warning); line-height: 1.5; overflow-wrap: anywhere; }
</style>
