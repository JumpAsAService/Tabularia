<script setup lang="ts">
// Explore: FOLDER navigation with a single list of resources.
//
// Before there were two boxes: a fixed 320px tree on the left and, on the right, up to
// seven stacked sections of which FOUR were the very same table (flows, datasources,
// views, connections). The result was crowded and without rhythm: nothing said at a
// glance what a folder held.
//
// Now: a breadcrumb for the path, the subfolders as rows of the list together with
// everything else, a kind selector with the counts, and a search by name. The folder's
// administration (permissions, subfolders, deletion) leaves the data's scrolling and
// lives in a sliding side panel: the destructive actions are no longer met by chance
// while reading one's own flows.
//
// The search here is LOCAL (it filters what is loaded already): instant and without
// network. The one crossing the folders is `/search` (see useSearch.ts).
import { computed, nextTick, onMounted, onUnmounted, ref, watch, type Ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { knownError } from '~/composables/knownErrors'
import { useFormat } from '~/composables/useFormat'
import { useFolderPaths } from '~/composables/useFolderPaths'
import { Eye,
  ChevronRight,
  Folder,
  RefreshCw,
  User as UserIcon,
  Users as UsersIcon,
  X,
  Trash2,
  Plus,
  Workflow,
  FolderInput,
  Database,
  History,
  CheckCircle2,
  XCircle,
  LoaderCircle,
  Plug,
  Pencil,
  Bookmark,
  Search,
  Settings2,
  Home,
  ScrollText,
  Rows3,
  Copy,
  PencilLine,
  Lock,
  FileCode2,
  DatabaseSearch,
  Dices,
  Cuboid,
  NotebookPen,
  Braces,
  RadioReceiver,
  FileChartColumn,
  LayoutDashboard,
  FolderKey,
  ArrowRight,
  FolderPlus,
  Ellipsis,
  Star,
  StarOff,
  FileJson,
  Upload,
  GitBranch,
  List,
  LayoutGrid,
  Info,
  SquareCheck,
  Square,
} from 'lucide-vue-next'
import { useHomeFavourites } from '~/composables/useHomeFavourites'
import { errMessage, useApi } from '~/composables/useApi'
import { useFlows, type FlowImportPlan, type FlowSummary } from '~/composables/useFlows'
import { useRuns, type RunInfo } from '~/composables/useRuns'
import RunProgressText from '~/components/ui/RunProgressText.vue'
import { usePopover } from '~/composables/usePopover'
import { DEFAULT_ENGINE_OPTION } from '~/composables/useEngine'
import { creationFolder, personalFolderOf } from '~/composables/creationFolder'
import { useDialogA11y } from '~/composables/useDialogA11y'
import { useDatasources, type ApiDatasourceDraft, type DatasourceInfo, type DbDatasourceDraft, type GsheetsDatasourceDraft, type S3DatasourceDraft, type SharePointDatasourceDraft, type SftpDatasourceDraft } from '~/composables/useDatasources'
import { runNotes, notesText } from '~/composables/usePlaceholders'
import { useConnections, type ConnectionInfo, type ConnectionDraft } from '~/composables/useConnections'
import { connectionChanges } from '~/composables/connectionChanges'
import { useSavedViews, type SavedView } from '~/composables/useSavedViews'
import { useFlowGroups, type FlowGroup } from '~/composables/useFlowGroups'
import { useSavedScripts, type SavedScript } from '~/composables/useSavedScripts'
import { useScriptingEditor } from '~/composables/useScripting'
import { useSqlScripts, type SqlScript } from '~/composables/useSqlScripts'
import { useBayesModels, bayesFamilyKey, type BayesModelListed } from '~/composables/useBayesModels'
import { semanticListed, useSemanticModels, type SemanticImportPlan, type SemanticModel } from '~/composables/useSemanticModels'
import { useNotebooks, type Notebook } from '~/composables/useNotebooks'
import { useDataApis, type DataApi } from '~/composables/useDataApis'
import { useStreamConsumers, type StreamConsumer } from '~/composables/useStreamConsumers'
import { starterReport, useReports, type Report } from '~/composables/useReports'
import { starterDashboard, useDashboards, type Dashboard } from '~/composables/useDashboards'
import ContractBadge from '~/components/ui/ContractBadge.vue'
import ConnIcon from '~/components/ui/ConnIcon.vue'
import ContractDialog from '~/components/ui/ContractDialog.vue'
import FlowImportDialog from '~/components/FlowImportDialog.vue'
import SemanticImportDialog from '~/components/semantic/SemanticImportDialog.vue'
import { useSemanticPreview } from '~/composables/useSemanticPreview'
import { BOARD_MS, slideBoard, spotsOf } from '~/composables/boardSlide'
import { lastSeen, readAhead, readSeen } from '~/composables/lastSeen'
import { flushDeletesNamed, flushPendingDeletes, isDeleting, usePendingDelete } from '~/composables/pendingDelete'
import { ASK_AFTER_MS, alwaysAsks, isUsed, mayBeUsed, sharedOut, type Deps } from '~/composables/deleteRules'
import { useShareLinks } from '~/composables/shareLinks'
import { optimistic, refusedStatus, shakeNo, withChanges } from '~/composables/optimistic'
import { tint } from '~/composables/tint'
import { moveRows } from '~/composables/rowsSlide'
import { byHand, motionPress } from '~/composables/lastPress'
import { listState, rowActions, primaryAction, keyCommand, stepRow, dependentsOf, lineageType, DEPENDENT_TYPES, type RowAction, type RowFacts } from '~/composables/exploreList'
import { EXPLORE_KIND_ORDER, cardOrder, exploreViewLoad, exploreViewSave, gridKey, type CardRow, type ExploreView, type GridDir } from '~/composables/exploreCards'
import ExploreCards from '~/components/explore/ExploreCards.vue'
import RowDrag, { type DragItem } from '~/components/explore/RowDrag.vue'
import PickBox from '~/components/explore/PickBox.vue'
import GroupDelete from '~/components/explore/GroupDelete.vue'
import SelectionBar from '~/components/ui/SelectionBar.vue'
import { useRowGroup } from '~/composables/useRowGroup'
import { carryAll, type Carried } from '~/composables/rowDrag'
import PeekPanel from '~/components/explore/PeekPanel.vue'
import { useListPeek, type PeekItem } from '~/composables/useListPeek'
import TrashList from '~/components/trash/TrashList.vue'
import { useTrashDays } from '~/composables/useTrash'
import Modal from '~/components/ui/Modal.vue'
import DatasourcePanel from '~/components/ui/DatasourcePanel.vue'
import ExploreStart from '~/components/ui/ExploreStart.vue'
import RowMenu, { type RowMenuItem } from '~/components/ui/RowMenu.vue'
import { searchEverywhere } from '~/composables/useSearch'
import { useKeyGroups, useKeyHelp } from '~/composables/useKeyHelp'
import { bayesUsable } from '~/composables/modelCatalog'
import { useModelGroups } from '~/composables/useModelGroups'
import {
  useProjects,
  CAPABILITIES,
  type Project,
  type Permission,
  type GroupOut,
  type UserOut,
} from '~/composables/useProjects'

const api = useProjects()
const coreApi = useApi()
const shareLinks = useShareLinks()
const { preferredEngine, defaultEngine } = usePreferredEngine()
const flowsApi = useFlows()
const runsApi = useRuns()
const dsApi = useDatasources()
const connApi = useConnections()
const viewsApi = useSavedViews()
const groupsApi = useFlowGroups()
const scriptsApi = useSavedScripts()
const sqlApi = useSqlScripts()
const bayesApi = useBayesModels()
const semanticApi = useSemanticModels()
// a preview: «New → Semantic model» and the import of a model's file are offered only where the installation has them on
const semanticPreview = useSemanticPreview()
const notebooksApi = useNotebooks()
const dataApisApi = useDataApis()
const streamsApi = useStreamConsumers()
const reportsApi = useReports()
const dashboardsApi = useDashboards()
const appInfo = useAppInfo()
// «New → Script» only for whoever may use a scripting environment (Kubernetes)
const scriptingEditor = useScriptingEditor()
// «New → Bayesian model» for whoever may use the group `bayes` (never on Compose)
const modelGroups = useModelGroups()
const bayesAvailable = computed(() => bayesUsable(modelGroups.state.value))
onMounted(() => { scriptingEditor.load(); modelGroups.load() })
// «New → Notebook» the same, with a Python environment among them (marimo is Python)
const notebooksAvailable = computed(() => scriptingEditor.available.value
  && !!scriptingEditor.state.value?.environments.some((e) => e.language === 'python'))
// «New → Data API» only where the installation has them (Kubernetes, switched on): no entry at all otherwise
const dataApisOn = ref(false)
onMounted(() => { dataApisApi.limits().then((l) => (dataApisOn.value = l.enabled), () => (dataApisOn.value = false)) })
const { user } = useAuth()
const toast = useToast()
// The trash (docs/specs/trash-map.md): for how many days a deletion can be taken back, said in
// the dialog of every deletion; and, for administrators and observers, what was deleted in the
// open folder, under its list. `trashVersion` is raised when something is deleted here.
const trashDays = useTrashDays()
const trashVersion = ref(0)
const seesTrash = computed(() => !!user.value?.is_superuser || !!user.value?.is_observer)
const { t, locale } = useI18n()
const fmtx = useFormat()
const folderPaths = useFolderPaths()
const route = useRoute()

const knownTree = lastSeen<Project[]>('projects') // the tree as it was last seen, read again at the mount
const projects = ref<Project[]>(knownTree ?? [])
// from the address at once: the first frame already shows the linked folder's path, not the top level
const currentId = ref<number | null>(folderOfRoute())
const error = ref('')

const flows = ref<FlowSummary[]>([])
const flowGroups = ref<FlowGroup[]>([])
const dsList = ref<DatasourceInfo[]>([])
const contractFor = ref<DatasourceInfo | null>(null) // the datasource whose data contract is open
const savedViews = ref<SavedView[]>([])
const scripts = ref<SavedScript[]>([])
const sqlScripts = ref<SqlScript[]>([])
const bayesModels = ref<BayesModelListed[]>([])
const semanticModels = ref<SemanticModel[]>([])
const notebooks = ref<Notebook[]>([])
const dataApis = ref<DataApi[]>([])
const streamConsumers = ref<StreamConsumer[]>([])
const reports = ref<Report[]>([])
const dashboards = ref<Dashboard[]>([])
const connections = ref<ConnectionInfo[]>([])
const canConnect = ref(false)
const canManage = ref(false)
const permissions = ref<Permission[]>([])
const groups = ref<GroupOut[]>([])
const users = ref<UserOut[]>([])
const loading = ref(false)
// the folder tree has answered once (or failed): before, the top level is not empty, it is
// still loading
const treeLoaded = ref(!!knownTree)

const isSuper = computed(() => !!user.value?.is_superuser)
const current = computed(() => projects.value.find((p) => p.id === currentId.value) ?? null)
// where «New» creates: the open folder, at the top level one's own (composables/creationFolder.ts)
const myFolder = computed(() => personalFolderOf(projects.value, user.value?.id))
const target = computed(() => creationFolder(currentId.value, projects.value, user.value?.id))

// ── Path and navigation ──────────────────────────────────────────────────
const byId = computed(() => new Map(projects.value.map((p) => [p.id, p])))

/**
 * The root → current folder chain. It replaces the tree: the path reads in one line
 * instead of in a 320px-wide column.
 */
const breadcrumb = computed<Project[]>(() => {
  const out: Project[] = []
  let cur = current.value
  const seen = new Set<number>()
  while (cur && !seen.has(cur.id)) {
    out.unshift(cur)
    seen.add(cur.id)
    cur = cur.parent_id != null ? byId.value.get(cur.parent_id) ?? null : null
  }
  return out
})

// Personal folders (one per person, born with the account): one's own comes first, the
// others' (an administrator sees them all) after the shared folders, out of their way.
function folderRank(p: Project): number {
  if (p.personal_of == null) return 1
  return p.personal_of === user.value?.id ? 0 : 2
}

function childrenOf(parentId: number | null): Project[] {
  const ids = byId.value
  return projects.value
    .filter((p) => (parentId === null ? p.parent_id === null || !ids.has(p.parent_id) : p.parent_id === parentId))
    .sort((a, b) => folderRank(a) - folderRank(b) || a.name.localeCompare(b.name))
}

/** A personal folder its person cannot delete nor move (the server says the same);
 *  an administrator can. */
function personalFixed(p: Project | null | undefined): boolean {
  return !!p && p.personal_of != null && !isSuper.value
}

/** Whose personal folder, for the tooltip: the email when the list of users is at hand. */
function personalLabel(p: Project): string {
  if (p.personal_of === user.value?.id) return t('projectBrowser.myFolderTitle')
  const email = users.value.find((u) => u.id === p.personal_of)?.email
  return email ? t('projectBrowser.personalFolderOf', { who: email }) : t('projectBrowser.personalFolderTitle')
}

/**
 * Opens a folder. Each one is a step of the browser's history: Back goes up the way one
 * came (before, the address was replaced and Back left Explore). `focus`: where the
 * keyboard lands once the folder is in — its first row, or a given row (the folder one
 * came up from).
 */
function openFolder(id: number | null, focus: string | null = null) {
  pendingFocus = focus
  if (id !== currentId.value && motionPress()) way = id !== null && projects.value.find((p) => p.id === id)?.parent_id === currentId.value ? 1 : -1
  if (folderOfRoute() !== id) navigateTo(id == null ? '/explore' : `/explore?folder=${id}`)
  currentId.value = id
  loadFolder(id)
  if (id === null) nextTick(comeIn) // the folders are here already: nothing is loaded
}

// Which way the folder just opened lies: into one, its list comes in from the right; back up, from the left
let way = 0
function comeIn() {
  const list = sheet.value?.querySelector<HTMLElement>(':scope > table.rows, :scope > .explore-cards, :scope > .emptybox')
  if (way && list) list.animate([{ transform: `translateX(${way * 14}px)` }, { transform: 'none' }], { duration: 200, easing: 'cubic-bezier(0.16, 1, 0.3, 1)' }) // --dur-arrive, --ease-out
  way = 0
}

function folderOfRoute(): number | null {
  const linked = Number(route.query.folder)
  return Number.isInteger(linked) && linked > 0 ? linked : null
}
// Back, Forward, a link to a folder from the search: the address leads, the list follows
watch(() => route.query.folder, () => {
  if (route.path !== '/explore') return
  const id = folderOfRoute()
  if (id === currentId.value) return
  currentId.value = id
  loadFolder(id)
})

// ── Deletions that can still be taken back (composables/pendingDelete.ts) ─────
const { deleteLater } = usePendingDelete()

// ── Unified row: one kind of row for six kinds of resource ────────────
type Kind = 'folder' | 'flow' | 'group' | 'datasource' | 'view' | 'script' | 'sql' | 'bayes' | 'semantic' | 'notebook' | 'report' | 'dashboard' | 'dataapi' | 'stream' | 'connection'
interface Row {
  kind: Kind
  id: number
  name: string
  meta: string
  /** import in progress with its progress: the cell shows it with its clock */
  progressRun?: RunInfo
  /** set = the row is a link; otherwise it is only text */
  to?: string
  /** a flow this person cannot open (a container registry they have no access to):
   *  listed, greyed out, with the reason; no link, no action */
  locked?: string
  /** the state the card view shows beside the name (the list tells it inside `meta`) */
  status?: { text: string; tone: 'neutral' | 'wip' | 'bad' }
  raw: any
}

const KIND_ICON: Record<Kind, any> = {
  folder: Folder,
  flow: Workflow,
  group: Rows3,
  datasource: Database,
  view: Bookmark,
  script: FileCode2,
  sql: DatabaseSearch,
  bayes: Dices,
  semantic: Cuboid,
  notebook: NotebookPen,
  report: FileChartColumn,
  dashboard: LayoutDashboard,
  dataapi: Braces,
  stream: RadioReceiver,
  connection: Plug,
}

function fmtDate(iso: string | null): string {
  return iso ? fmtx.dateTime(iso) : ''
}

const rows = computed<Row[]>(() => {
  const out: Row[] = []
  for (const p of childrenOf(currentId.value)) {
    out.push({ kind: 'folder', id: p.id, name: p.name, meta: p.description || '', raw: p })
  }
  for (const f of flows.value) {
    out.push(f.locked_reason
      ? { kind: 'flow', id: f.id, name: f.name, meta: fmtDate(f.updated_at), locked: f.locked_reason, raw: f }
      : { kind: 'flow', id: f.id, name: f.name, meta: fmtDate(f.updated_at), to: `/editor?flow=${f.id}`, raw: f })
  }
  for (const g of flowGroups.value) {
    const steps = g.definition.steps.length
    const meta = [t('projectBrowser.groupSteps', { n: steps }, steps), fmtDate(g.updated_at)].join(' · ')
    out.push({ kind: 'group', id: g.id, name: g.name, meta, to: `/flow-group?id=${g.id}`, raw: g })
  }
  for (const d of dsList.value) {
    const state = ingestRuns.value[d.id]
    const running = !!state && !isTerminal(state)
    const meta = running
      ? t('projectBrowser.importingLabel')
      : state?.status === 'FAILURE'
        ? t('projectBrowser.importFailedLabel')
        : [d.rows != null ? t('projectBrowser.rowsCount', { n: fmtx.count(d.rows) }) : '', fmtDate(d.refreshed_at ?? d.updated_at),
            state?.status === 'SUCCESS' && runNotes(state.notes) ? notesText(runNotes(state.notes)!, t) : '']
            .filter(Boolean)
            .join(' · ')
    // `to` is where a new tab goes (Ctrl/⌘, middle click): the Viewer; a plain click opens the panel
    const status: Row['status'] = running
      ? { text: t('projectBrowser.importingLabel'), tone: 'wip' }
      : state?.status === 'FAILURE' ? { text: t('projectBrowser.importFailedLabel'), tone: 'bad' } : undefined
    out.push({ kind: 'datasource', id: d.id, name: d.name, meta, to: `/viewer?ds=${d.id}`, raw: d, status, progressRun: running && state?.progress ? state : undefined })
  }
  for (const v of savedViews.value) {
    out.push({ kind: 'view', id: v.id, name: v.name, meta: v.datasource_name ?? '', to: `/viewer?view=${v.id}`, raw: v })
  }
  for (const sc of scripts.value) {
    const meta = [sc.environment_name ?? '', `v${sc.current_version}`, fmtDate(sc.updated_at)].filter(Boolean).join(' · ')
    out.push({ kind: 'script', id: sc.id, name: sc.name, meta, to: `/script?id=${sc.id}`, raw: sc })
  }
  for (const q of sqlScripts.value) {
    const meta = [`v${q.current_version}`, fmtDate(q.updated_at)].filter(Boolean).join(' · ')
    out.push({ kind: 'sql', id: q.id, name: q.name, meta, to: `/sql-script?id=${q.id}`, raw: q })
  }
  for (const b of bayesModels.value) {
    // the compile state is told only once it is something: «compiled the first time it runs» is the usual one
    const compile = b.compile.state !== 'none' ? t(`bayesModels.compile_${b.compile.state}`) : ''
    const meta = [b.family ? t(bayesFamilyKey(b.family)) : '', `v${b.current_version}`, compile, fmtDate(b.updated_at)].filter(Boolean).join(' · ')
    out.push({ kind: 'bayes', id: b.id, name: b.name, meta, to: `/bayes-model?id=${b.id}`, raw: b, status: compile ? { text: compile, tone: 'neutral' } : undefined })
  }
  for (const m of semanticModels.value) {
    const meta = [t(`semanticModels.state_${m.state}`), m.published_version != null ? `v${m.published_version}` : '', fmtDate(m.updated_at)].filter(Boolean).join(' · ')
    out.push({ kind: 'semantic', id: m.id, name: m.name, meta, to: `/semantic-models/${m.id}`, raw: m, status: { text: t(`semanticModels.state_${m.state}`), tone: 'neutral' } })
  }
  for (const n of notebooks.value) {
    const meta = [n.environment_name ?? '', `v${n.current_version}`, fmtDate(n.updated_at)].filter(Boolean).join(' · ')
    out.push({ kind: 'notebook', id: n.id, name: n.name, meta, to: `/notebook?id=${n.id}`, raw: n })
  }
  for (const r of reports.value) {
    const meta = [`v${r.current_version}`, fmtDate(r.updated_at)].filter(Boolean).join(' · ')
    out.push({ kind: 'report', id: r.id, name: r.name, meta, to: `/report?id=${r.id}`, raw: r })
  }
  for (const d of dashboards.value) {
    const meta = [`v${d.current_version}`, fmtDate(d.updated_at)].filter(Boolean).join(' · ')
    out.push({ kind: 'dashboard', id: d.id, name: d.name, meta, to: `/dashboard?id=${d.id}`, raw: d })
  }
  for (const a of dataApis.value) {
    const meta = [t(`dataApi.state_${a.state}`), `/data/${a.slug}/`, `v${a.current_version}`, fmtDate(a.updated_at)].filter(Boolean).join(' · ')
    out.push({ kind: 'dataapi', id: a.id, name: a.name, meta, to: `/data-api?id=${a.id}`, raw: a, status: { text: t(`dataApi.state_${a.state}`), tone: 'neutral' } })
  }
  for (const x of streamConsumers.value) {
    const meta = [t(`streamConsumer.state_${x.state}`), x.topic, fmtDate(x.updated_at)].filter(Boolean).join(' · ')
    out.push({ kind: 'stream', id: x.id, name: x.name, meta, to: `/stream-consumer?id=${x.id}`, raw: x, status: { text: t(`streamConsumer.state_${x.state}`), tone: 'neutral' } })
  }
  for (const c of connections.value) {
    out.push({
      kind: 'connection', id: c.id, name: c.name,
      meta: `${c.db_type}${c.database ? ' · ' + c.database : ''}`, raw: c,
    })
  }
  // those being deleted are left out of every answer, a fresh one or one seen before; what is
  // being renamed or moved already shows as it will be
  return withChanges(out.filter((r) => !isDeleting(`${r.kind}-${r.id}`)), currentId.value)
})

// ── Local search + kind filter ────────────────────────────────────────
const q = ref('')
const kindFilter = ref<Kind | null>(null)

const matching = computed(() => {
  const ago = q.value.trim().toLowerCase()
  return ago ? rows.value.filter((r) => r.name.toLowerCase().includes(ago)) : rows.value
})
/**
 * The counts follow the SEARCH but not the kind filter: clicking a segment, the others'
 * numbers must not disappear.
 */
const counts = computed(() => {
  const c: Record<string, number> = {}
  for (const r of matching.value) c[r.kind] = (c[r.kind] ?? 0) + 1
  return c
})
const visibleRows = computed(() =>
  kindFilter.value ? matching.value.filter((r) => r.kind === kindFilter.value) : matching.value,
)
// The list is the default; the card view is a choice, remembered for this person in this browser, the same
// in every folder (composables/exploreCards.ts). It is read once the page is in the browser: the server draws
// the list, so the first frame is the same on both sides.
const view = ref<ExploreView>('list')
const cards = computed(() => view.value === 'cards')
function setView(v: ExploreView) {
  view.value = v
  exploreViewSave(user.value?.id, v)
}
watch(() => user.value?.id, (id) => { view.value = exploreViewLoad(id) }, { immediate: true })
// the card view's rows, in the order its groups show them: what the keyboard walks through
const navRows = computed(() => (cards.value ? cardOrder(visibleRows.value) : visibleRows.value))
// a device with no hover (a phone, a tablet): a card's detail is in its menu
const noHover = ref(false)
const detailKey = ref<string | null>(null)
let hoverQuery: MediaQueryList | null = null
const onHoverChange = () => { noHover.value = !!hoverQuery?.matches }
onMounted(() => {
  hoverQuery = window.matchMedia('(hover: none)')
  onHoverChange()
  hoverQuery.addEventListener('change', onHoverChange)
})
onUnmounted(() => hoverQuery?.removeEventListener('change', onHoverChange))
const cardsEl = ref<{ step: (from: string | null, dir: GridDir) => string | null } | null>(null)

const state = computed(() => listState({
  treeLoaded: treeLoaded.value, folderLoading: loading.value, total: rows.value.length, visible: visibleRows.value.length,
}))
watch(state, (now) => { if (now !== 'loading') comeIn() }, { flush: 'post' })
const segments = computed(() =>
  (EXPLORE_KIND_ORDER as readonly Kind[])
    .filter((k) => counts.value[k])
    .map((k) => ({ kind: k, n: counts.value[k] })),
)

// ── Loading ─────────────────────────────────────────────────────────────
async function loadProjects() {
  error.value = ''
  try {
    projects.value = await readSeen('projects', () => api.list())
  } catch (e) {
    error.value = errMessage(e)
  } finally {
    treeLoaded.value = true
  }
}

// the folder being loaded: an answer for one no longer open is dropped (before, the
// requests went one after another — 13 round trips, 2–3 s on a remote server — and a
// folder opened meanwhile could receive the previous one's lists)
let folderLoad = 0
type Settled<T> = { ok: true; value: T } | { ok: false; error: unknown }
const settle = <T,>(p: Promise<T>): Promise<Settled<T>> =>
  p.then((value) => ({ ok: true as const, value }), (error) => ({ ok: false as const, error }))

// all at once: each list is independent, and a refusal empties only its own
const readFolder = (id: number) => Promise.all([
  settle(flowsApi.listByProject(id)),
  settle(dsApi.listByProject(id)),
  settle(groupsApi.listByProject(id)),
  settle(viewsApi.listByProject(id)),
  // only the scripts this person may see; none without scripting
  settle(scriptsApi.listByProject(id)),
  settle(sqlApi.listByProject(id)),
  // only the models this person may see; none when the group is closed to them
  settle(bayesApi.listByProject(id)),
  // the semantic models of the folder: whoever may view it sees them all
  settle(semanticApi.listByProject(id)),
  settle(notebooksApi.listByProject(id)),
  settle(reportsApi.listByProject(id)),
  settle(dashboardsApi.listByProject(id)),
  // none where the installation has no data APIs
  settle(dataApisApi.listByProject(id)),
  // the consumers of a stream: listed everywhere (made as drafts where there is no Kubernetes)
  settle(streamsApi.listByProject(id)),
  // connections require CONNECT: the refusal is information, not an error
  settle(connApi.listByProject(id)),
  // if the permissions can be read, we have MANAGE
  settle(api.permissions(id)),
])
type FolderAnswers = Awaited<ReturnType<typeof readFolder>>
const folderKey = (id: number) => `folder ${id}`
/** The pointer rests on a folder: its content is read before the click. */
function folderAhead(row: HTMLElement) {
  const id = Number(row.dataset.key?.match(/^folder-(\d+)$/)?.[1])
  if (id) readAhead(folderKey(id), () => readFolder(id))
}

function showFolder([fl, ds, gr, sv, sc, sq, by, sem, nb, rp, db, da, sm, cn, pm]: FolderAnswers) {
  const list = <T,>(a: Settled<T[]>) => (a.ok ? a.value : [])
  if (!fl.ok) error.value = errMessage(fl.error)
  flows.value = list(fl)
  dsList.value = list(ds)
  flowGroups.value = list(gr)
  savedViews.value = list(sv)
  scripts.value = list(sc)
  sqlScripts.value = list(sq)
  bayesModels.value = list(by)
  semanticModels.value = list(sem)
  notebooks.value = list(nb)
  reports.value = list(rp)
  dashboards.value = list(db)
  dataApis.value = list(da)
  streamConsumers.value = list(sm)
  connections.value = list(cn)
  canConnect.value = cn.ok
  permissions.value = list(pm)
  canManage.value = pm.ok
}
/** Imports going on: the server says `refreshing` for one started from another page, by another
 *  user or by the scheduler too. */
function followIngests() {
  for (const d of dsList.value) if (d.kind === 'database' && (d.rows == null || d.refreshing)) pollIngest(d.id, ingestToken)
}

/** `quiet`: the folder on screen read again by itself (back on this tab, after a restore): nothing
 *  leaves the page meanwhile, an open history stays open, and only what changed moves. */
async function loadFolder(id: number | null, { quiet = false } = {}) {
  const mine = ++folderLoad
  ingestToken++ // stops the previous polls
  if (quiet && id != null) {
    const answers = await readSeen(folderKey(id), () => readFolder(id))
    if (mine !== folderLoad) return
    rowMotion()
    showFolder(answers)
    followIngests()
    return
  }
  expandedFlowId.value = null
  ingestRuns.value = {}
  // a folder opened before is there at once, and read again behind
  const known = id == null ? undefined : lastSeen<FolderAnswers>(folderKey(id))
  if (known?.[0].ok) {
    const was = state.value
    showFolder(known)
    loading.value = false
    if (was !== 'loading') nextTick(comeIn)
    const answers = await readSeen(folderKey(id!), () => readFolder(id!))
    if (mine !== folderLoad) return
    showFolder(answers)
    followIngests()
    loadGrantees(answers[14].ok, mine)
    return
  }
  flows.value = []
  flowGroups.value = []
  dsList.value = []
  savedViews.value = []
  scripts.value = []
  sqlScripts.value = []
  bayesModels.value = []
  semanticModels.value = []
  notebooks.value = []
  reports.value = []
  dashboards.value = []
  dataApis.value = []
  streamConsumers.value = []
  connections.value = []
  permissions.value = []
  canManage.value = false
  canConnect.value = false
  if (id == null) {
    loading.value = false
    return
  }

  loading.value = true
  const answers = await readSeen(folderKey(id), () => readFolder(id))
  if (mine !== folderLoad) return
  showFolder(answers)
  followIngests()
  loading.value = false
  loadGrantees(answers[14].ok, mine)
}

/** Who may be granted the folder: only for the permissions panel, after the folder shows. */
async function loadGrantees(manages: boolean, mine: number) {
  if (!manages) return
  try {
    const [gs, us] = await Promise.all([
      groups.value.length ? groups.value : api.groups(),
      isSuper.value && !users.value.length ? api.users() : users.value,
    ])
    if (mine !== folderLoad) return
    groups.value = gs
    users.value = us
  } catch { /* the lists of the grant dialog: it shows what it has */ }
}

onMounted(async () => {
  currentId.value = folderOfRoute()
  // side by side: the folder's lists do not wait for the tree, nor the engines for either
  await Promise.all([
    loadProjects(),
    loadFolder(currentId.value),
    coreApi.engines().then((e) => { engines.value = e }, () => { /* the default engine stays */ }),
  ])
})

// creating or editing in another tab, coming back here reloads
function onVisible() {
  if (document.visibilityState !== 'visible') return
  loadProjects()
  loadFolder(currentId.value, { quiet: true })
}
onMounted(() => document.addEventListener('visibilitychange', onVisible))
onUnmounted(() => {
  document.removeEventListener('visibilitychange', onVisible)
  expandedFlowId.value = null
  ingestToken++
})

// ── Run history (expandable, auto-refreshing) ────────────────────
const expandedFlowId = ref<number | null>(null)
// opened from the keyboard: it appears at once (no entrance)
let runsByKey = false
const flowRuns = ref<RunInfo[]>([])
const runsLoading = ref(false)
const isTerminal = (r: RunInfo) => r.status === 'SUCCESS' || r.status === 'FAILURE'

async function loadRuns(flowId: number) {
  try {
    const rows = await runsApi.listByFlow(flowId) // the GET reconciles the states
    if (expandedFlowId.value !== flowId) return // stale answer
    flowRuns.value = rows
    if (rows.some((r) => !isTerminal(r))) {
      setTimeout(() => { if (expandedFlowId.value === flowId) loadRuns(flowId) }, 2500)
    }
  } catch (e) {
    if (expandedFlowId.value === flowId) error.value = errMessage(e)
  } finally {
    runsLoading.value = false
  }
}

function toggleRuns(flow: FlowSummary) {
  if (expandedFlowId.value === flow.id) { expandedFlowId.value = null; return }
  expandedFlowId.value = flow.id
  flowRuns.value = []
  runsLoading.value = true
  loadRuns(flow.id)
}

function fmtDuration(run: RunInfo): string {
  if (!run.started_at || !run.finished_at) return '—'
  const ms = new Date(run.finished_at).getTime() - new Date(run.started_at).getTime()
  if (ms < 1000) return '<1s'
  const s = Math.round(ms / 1000)
  return s < 60 ? `${s}s` : `${Math.floor(s / 60)}m ${s % 60}s`
}

// ── Import/refresh of the database datasources ──────────────────────────────
const ingestRuns = ref<Record<number, RunInfo>>({})
let ingestToken = 0
// imports seen running here: their end gets a message (one found already over does not)
const watchedIngest = new Set<number>()

async function pollIngest(dsId: number, token: number) {
  try {
    const runs = await dsApi.listRuns(dsId)
    if (token !== ingestToken) return
    const last = runs[0]
    if (!last) return
    ingestRuns.value = { ...ingestRuns.value, [dsId]: last }
    if (!isTerminal(last)) {
      watchedIngest.add(dsId)
      setTimeout(() => { if (token === ingestToken) pollIngest(dsId, token) }, 2500)
      return
    }
    if (watchedIngest.delete(dsId)) {
      const name = dsList.value.find((d) => d.id === dsId)?.name ?? `#${dsId}`
      if (last.status === 'SUCCESS') {
        toast.success(t('datasources.announceDone', { name, n: fmtx.count(last.rows_written ?? 0) }))
        // a range whose files were not all there, keys on several rows: imported, but said
        const notes = runNotes(last.notes)
        if (notes) toast.warning(t('placeholders.notesToast', { name, notes: notesText(notes, t) }))
      } else toast.error(last.error ? `${t('datasources.announceFailed', { name })}: ${last.error}` : t('datasources.announceFailed', { name }))
    }
    if (last.status === 'SUCCESS' && currentId.value) {
      dsList.value = await dsApi.listByProject(currentId.value)
    }
  } catch { /* transient: it will retry at the next refresh */ }
}

async function refreshDatasource(ds: DatasourceInfo) {
  try {
    const run = await dsApi.refresh(ds.id, false, ds.name)
    ingestRuns.value = { ...ingestRuns.value, [ds.id]: run }
    pollIngest(ds.id, ingestToken)
  } catch (e) {
    toast.error(errMessage(e))
  }
}

// ── Rows that arrive or leave because of a command here ───────────────────────
// A created, duplicated or deleted row fades (150 ms in, 100 ms out) and a new one keeps a
// short accent tint, so the eye finds it; the others slide to make room, or to close the gap
// (composables/boardSlide.ts). A filter only slides them (below), with no tint.
const animateRows = ref(false)
let rowMotionTimer: ReturnType<typeof setTimeout> | undefined
const sheet = ref<HTMLElement | null>(null)
const ITEMS = '[data-key]'
let rowsBefore: ReturnType<typeof spotsOf> | null = null
let sheetBefore = 0
let hem: Animation | undefined
/** Called right before the list changes. */
function rowMotion() {
  animateRows.value = true
  const calm = window.matchMedia('(prefers-reduced-motion: reduce)').matches
  rowsBefore = sheet.value && !calm ? spotsOf(sheet.value, ITEMS) : null
  sheetBefore = sheet.value?.offsetHeight ?? 0
  clearTimeout(rowMotionTimer)
  rowMotionTimer = setTimeout(() => { animateRows.value = false; rowsBefore = null }, 400)
}
/** Once the new list is on the page, and again once a row has faded: until then it holds its place. */
function closeUp() {
  if (!sheet.value || !rowsBefore || !animateRows.value) return
  slideBoard(sheet.value, rowsBefore, null, ITEMS)
  // the sheet is shorter already, and the rows that go up would cross the page under it: its ground
  // is drawn down to where it was, and comes up with them
  const by = sheetBefore - sheet.value.offsetHeight
  hem?.cancel()
  if (by > 0 && by < sheet.value.offsetHeight) {
    const no = 'var(--panel)' // its own foot is no line across them
    hem = sheet.value.animate([
      { boxShadow: `0 ${by}px 0 -1px var(--panel), 0 ${by}px 0 0 var(--border)`, borderBottomColor: no },
      { borderBottomColor: no, offset: 0.7 },
      { boxShadow: '0 0 0 -1px var(--panel), 0 0 0 0 var(--border)' },
    ], { duration: BOARD_MS, easing: 'cubic-bezier(0.16, 1, 0.3, 1)' })
  }
}
// a filter, or a search, that leaves out some rows of this folder: the others close up in the same way
// (for a press on a kind, or as one types: the arrows along the kinds move nothing)
let drawn: { folder: number | null; kind: Kind | null; q: string } = { folder: null, kind: null, q: '' }
let filtered: ReturnType<typeof spotsOf> | null = null
watch(visibleRows, () => {
  const was = drawn
  drawn = { folder: currentId.value, kind: kindFilter.value, q: q.value }
  const filters = was.folder === drawn.folder && (was.q !== drawn.q || (was.kind !== drawn.kind && !!motionPress()))
  filtered = filters && !loading.value && !animateRows.value && sheet.value ? spotsOf(sheet.value, ITEMS) : null
})
watch(visibleRows, () => {
  if (filtered && sheet.value) moveRows(sheet.value, filtered, { items: ITEMS })
  else closeUp()
  filtered = null
}, { flush: 'post' })
const freshKey = ref<string | null>(null)
function markFresh(key: string) {
  freshKey.value = key
  setTimeout(() => { if (freshKey.value === key) freshKey.value = null }, 1600)
}

// ── Deletions and moving ──────────────────────────────────────────────
// Every kind of row moves to another folder; the gateway checks the rights on both
// folders. The row leaves this list in place, with no reload of the folder (a
// blanked list reads as a crash).
const moving = ref<string | null>(null) // `${kind}-${id}` of the row whose picker is open
const rowKey = (r: Row) => `${r.kind}-${r.id}`

function descendantsOf(id: number): Set<number> {
  const out = new Set<number>([id])
  let grew = true
  while (grew) {
    grew = false
    for (const p of projects.value) {
      if (p.parent_id != null && out.has(p.parent_id) && !out.has(p.id)) {
        out.add(p.id)
        grew = true
      }
    }
  }
  return out
}

// where a row can go: any folder but its own, and for a folder not itself nor
// anything inside it; same-named folders are told apart by their path
function moveTargets(row: Row) {
  const from = row.kind === 'folder' ? row.raw.parent_id : row.raw.project_id
  const banned = row.kind === 'folder' ? descendantsOf(row.id) : new Set<number>()
  return projects.value
    .filter((p) => p.id !== from && !banned.has(p.id))
    .map((p) => ({ value: p.id, label: p.name, hint: folderPaths.pathOf(p.parent_id) }))
}

// the picker of «Move to…» is gone (a target chosen, Escape, a click elsewhere): the focus goes back to the row's «⋯» button
// instead of falling to the page, so that the keyboard goes on from the row it was on (a moved row has left: nothing to return to)
function endMove(row: Row) {
  moving.value = null
  const key = rowKey(row)
  nextTick(() => {
    if (document.activeElement && document.activeElement !== document.body) return // a click on another field keeps its focus
    document.querySelector<HTMLElement>(`[data-more="${CSS.escape(key)}"]`)?.focus()
  })
}

// Where each kind is kept and how it is changed: a rename and a move are the same two things for
// all of them (composables/optimistic.ts shows them before the server has answered).
type Kept = { id: number; name: string }
type Store = { api: { update: (id: number, body: any) => Promise<unknown>; remove: (id: number) => Promise<unknown> }; list: Ref<any[]> }
const STORES: Record<Kind, Store> = {
  folder: { api, list: projects },
  flow: { api: flowsApi, list: flows },
  group: { api: groupsApi, list: flowGroups },
  datasource: { api: dsApi, list: dsList },
  view: { api: viewsApi, list: savedViews },
  script: { api: scriptsApi, list: scripts },
  sql: { api: sqlApi, list: sqlScripts },
  bayes: { api: bayesApi, list: bayesModels },
  semantic: { api: semanticApi, list: semanticModels },
  notebook: { api: notebooksApi, list: notebooks },
  report: { api: reportsApi, list: reports },
  dashboard: { api: dashboardsApi, list: dashboards },
  dataapi: { api: dataApisApi, list: dataApis },
  stream: { api: streamsApi, list: streamConsumers },
  connection: { api: connApi, list: connections },
}

/** A refusal, said by a toast and shown on the row itself. */
function refuseRow(key: string, message: string) {
  toast.error(message)
  nextTick(() => shakeNo(rowEl(key)))
}
/** A row that could not be moved is still in its folder: «here» only when that is the one on the page. */
function refuseMove(row: Row, e: unknown) {
  const from: number | null = row.kind === 'folder' ? row.raw.parent_id : row.raw.project_id
  const why = errMessage(e)
  refuseRow(rowKey(row), from === currentId.value
    ? t('optimistic.notMoved', { name: row.name, why })
    : t('rowPick.notMovedIn', { n: 1, names: row.name, why, folder: from == null ? t('projectBrowser.rootCrumb') : folderName(from) }, 1))
}

/** `dragged`: moved with the pointer — the keyboard stays where it is, and the toast takes it back. */
async function moveRow(row: Row, target: number | null, dragged = false) {
  moving.value = null
  const from = row.kind === 'folder' ? row.raw.parent_id : row.raw.project_id
  // never to the top level: the gateway reads a null parent as «not given» and moves nothing
  if (target === from || target == null) return
  // the folder on screen is the one it goes to (opened while dragging, or taking back): it arrives here
  if (target === currentId.value) return bringRow(row, target, dragged)
  const key = rowKey(row)
  const store = STORES[row.kind]
  // the keyboard goes to the row that takes its place (the list of folders was a popup of this row's)
  const list = navRows.value
  const at = list.findIndex((r) => rowKey(r) === key)
  const next = at < 0 ? undefined : list[at + 1] ?? list[at - 1]
  const on = document.activeElement
  const held = !dragged && (!on || on === document.body || !!on.closest('.sel-panel') || !!rowEl(key)?.contains(on))
  rowMotion()
  if (expandedFlowId.value === row.id && row.kind === 'flow') expandedFlowId.value = null
  const job = optimistic(key, { leftFolder: currentId.value }, {
    send: async () => {
      await flushDeletesNamed(row.name) // one of that name may be waiting to go from where this one goes
      await store.api.update(row.id, row.kind === 'folder' ? { parent_id: target } : { project_id: target })
    },
    done: () => {
      // where it goes was opened meanwhile: it is read again below, and the row stays
      if (row.kind !== 'folder' && currentId.value === target) return
      if (row.kind !== 'folder') store.list.value = store.list.value.filter((x: Kept) => x.id !== row.id)
      else {
        projects.value = projects.value.map((p) => (p.id === row.id ? { ...p, parent_id: target } : p))
        folderPaths.load(true) // the paths under this folder changed
      }
    },
    refusing: rowMotion,
  })
  if (held && next) nextTick(() => activate(rowKey(next)))
  // where it went, if that folder is on screen
  nextTick(() => { const into = rowEl(`folder-${target}`); if (into) tint(into, 600) })
  const sent = await job
  if (sent.ok) {
    // opened while the server was answering: what was read for it then did not have the row
    if (currentId.value === target) loadFolder(target, { quiet: !loading.value })
    movedSay(row, target, dragged)
  } else refuseMove(row, sent.error)
}

/** The row appears in the folder on screen at once, and leaves again if the server says no. */
async function bringRow(row: Row, target: number | null, dragged: boolean) {
  const key = rowKey(row)
  const store = STORES[row.kind]
  const was = row.kind === 'folder' ? row.raw.parent_id : row.raw.project_id
  const put = (folder: number | null, here: boolean) => {
    rowMotion()
    if (row.kind === 'folder') projects.value = projects.value.map((p) => (p.id === row.id ? { ...p, parent_id: folder } : p))
    else {
      const others = store.list.value.filter((x: Kept) => x.id !== row.id)
      store.list.value = here ? [...others, { ...row.raw, project_id: folder }].sort(byName) : others
    }
  }
  markFresh(key)
  put(target, true)
  const sent = await optimistic(key, {}, {
    send: async () => {
      await flushDeletesNamed(row.name)
      await store.api.update(row.id, row.kind === 'folder' ? { parent_id: target } : { project_id: target })
    },
  })
  if (sent.ok) {
    if (row.kind === 'folder') folderPaths.load(true)
    else if (currentId.value === target) loadFolder(target, { quiet: true })
    movedSay(row, target, dragged)
    return
  }
  if (row.kind === 'folder' || currentId.value === target) put(was, false)
  refuseMove(row, sent.error)
}

function movedSay(row: Row, target: number | null, dragged: boolean) {
  const folder = target == null ? t('projectBrowser.rootCrumb') : projects.value.find((p) => p.id === target)?.name ?? `#${target}`
  const from = row.kind === 'folder' ? row.raw.parent_id : row.raw.project_id
  const moved: Row = { ...row, raw: { ...row.raw, ...(row.kind === 'folder' ? { parent_id: target } : { project_id: target }) } }
  // one notice an object, its last one: an older «Undo», of its own or of a group it went with, would mislead
  moveLog.moved([rowKey(row)], () => {
    const notice: number = toast.success(t('projectBrowser.movedTo', { name: row.name, folder }), {
      onClose: () => moveLog.forget(notice),
      // a folder that was at the top level cannot be put back there (moveRow): no «Undo» to offer
      action: dragged && from != null
        ? { label: t('pendingDelete.undo'), run: () => moveRow(moved, from, false) }
        : { label: t('toastLive.openFolder'), run: () => navigateTo(target == null ? '/explore' : `/explore?folder=${target}`) },
    })
    return notice
  })
}

// ── Dragging a row onto a folder (components/explore/RowDrag.vue) ──────────
const exploreEl = ref<HTMLElement | null>(null)
let carried: Row[] = [] // what is in the hand: its folder may no longer be the one on screen
function pickDrag(key: string): DragItem | null {
  const row = visibleRows.value.find((r) => rowKey(r) === key)
  if (!row || renaming.value === key || !rowActions(rowFacts(row)).some((a) => a.id === 'move')) return null
  // a picked row brings the others with it; one that was not picked goes alone
  carried = group.groupOf(row)
  const face = (r: Row) => ({ key: rowKey(r), name: r.name, icon: KIND_ICON[r.kind] })
  const stuck = carried.length > 1 && group.blocked.value.move
  return {
    ...face(row),
    ...carryAll(carried.map(carriedOf)),
    ...(stuck ? { into: new Set<number>(), stuck } : {}),
    pile: carried.length > 1 ? carried.map(face) : undefined,
  }
}
const carriedOf = (row: Row): Carried => ({
  from: row.kind === 'folder' ? row.raw.parent_id : row.raw.project_id,
  into: new Set(moveTargets(row).map((o) => o.value)),
  banned: row.kind === 'folder' ? descendantsOf(row.id) : new Set<number>(),
})
function dropDrag(_key: string, folder: number) {
  if (carried.length > 1) group.move(carried, folder)
  else if (carried[0]) moveRow(carried[0], folder, true)
}
const folderName = (id: number) => byId.value.get(id)?.name ?? `#${id}`

// rename in place, as a file manager does: Enter or leaving the field keeps the
// name, Escape gives up. The row takes the new name at once; a refused one (taken, not allowed)
// goes back with a shake, and a name already taken reopens the field with what was typed
const renaming = ref<string | null>(null)
const renameDraft = ref('')
const RENAMABLE = new Set<Kind>(['folder', 'flow', 'group', 'datasource', 'view', 'script', 'sql', 'bayes', 'semantic', 'notebook', 'report', 'dashboard', 'dataapi', 'stream'])
const refusedNames = new Map<string, string>()

function openRename(key: string, draft: string) {
  renaming.value = key
  renameDraft.value = draft
  nextTick(() => {
    const input = document.querySelector<HTMLInputElement>('input.rename-input')
    input?.focus()
    input?.select()
  })
}
const startRename = (row: Row) => { refusedNames.delete(rowKey(row)); openRename(rowKey(row), row.name) }

/** The field is gone with the focus in it: back to the row, wherever it now stands. */
function backToRow(key: string) {
  nextTick(() => { if (!document.activeElement || document.activeElement === document.body) activate(key) })
}

function cancelRename() {
  const key = renaming.value
  renaming.value = null
  if (key) backToRow(key)
}

async function commitRename(row: Row, byBlur = false) {
  const key = rowKey(row)
  if (renaming.value !== key) return
  const name = renameDraft.value.trim()
  renaming.value = null
  // leaving a field that only holds the refused name again is giving it up
  if (!name || name === row.name || (byBlur && refusedNames.get(key) === name)) {
    if (!byBlur) backToRow(key)
    return
  }
  const store = STORES[row.kind]
  const folder = currentId.value
  rowMotion()
  const job = optimistic(key, { name }, {
    send: () => store.api.update(row.id, { name }),
    done: () => {
      const named = store.list.value.map((x: Kept) => (x.id === row.id ? { ...x, name } : x))
      store.list.value = row.kind === 'folder' ? named : named.sort(byName)
      // the views beside a datasource name it in their row
      if (row.kind === 'datasource') savedViews.value = savedViews.value.map((v) => (v.datasource_id === row.id ? { ...v, datasource_name: name } : v))
      if (row.kind === 'folder') folderPaths.load(true) // the paths under this folder changed
    },
    refusing: rowMotion,
  })
  if (!byBlur) backToRow(key)
  const sent = await job
  if (sent.ok) {
    toast.say(t('projectBrowser.renamed', { name }))
    return
  }
  refusedNames.set(key, name)
  refuseRow(key, t('optimistic.notRenamed', { name: row.name, to: name, why: errMessage(sent.error) }))
  // only if the person is still there: the field takes the focus, and the next keys with it
  const on = document.activeElement
  const still = !on || on === document.body || !!rowEl(key)?.contains(on)
  if (refusedStatus(sent.error) === 409 && currentId.value === folder && !renaming.value && still) openRename(key, name)
}

// a copy in the same folder, «name (i)», as a file manager makes one; a datasource's
// data is copied on the storage, which takes a moment for a big one
const duplicating = ref<string | null>(null)
const byName = <T extends { name: string }>(a: T, b: T) => a.name.localeCompare(b.name)

function writesOutputs(definition: string): boolean {
  try {
    return (JSON.parse(definition)?.nodes ?? []).some((n: { type?: string }) => n.type === 'output')
  } catch {
    return false
  }
}

async function duplicateRow(row: Row) {
  if (duplicating.value) return
  duplicating.value = rowKey(row)
  try {
    let name = ''
    let outputs = false
    if (row.kind === 'flow') {
      const copy = await flowsApi.duplicate(row.id)
      rowMotion()
      markFresh(`${row.kind}-${copy.id}`)
      flows.value = [...flows.value, copy].sort(byName)
      name = copy.name
      outputs = writesOutputs(copy.definition)
    } else if (row.kind === 'group') {
      const copy = await groupsApi.duplicate(row.id)
      rowMotion()
      markFresh(`${row.kind}-${copy.id}`)
      flowGroups.value = [...flowGroups.value, copy].sort(byName)
      name = copy.name
    } else if (row.kind === 'datasource') {
      const copy = await dsApi.duplicate(row.id)
      rowMotion()
      markFresh(`${row.kind}-${copy.id}`)
      dsList.value = [...dsList.value, copy].sort(byName)
      name = copy.name
    } else if (row.kind === 'view') {
      const copy = await viewsApi.duplicate(row.id)
      rowMotion()
      markFresh(`${row.kind}-${copy.id}`)
      savedViews.value = [...savedViews.value, copy].sort(byName)
      name = copy.name
    } else if (row.kind === 'script') {
      const copy = await scriptsApi.duplicate(row.id)
      rowMotion()
      markFresh(`${row.kind}-${copy.id}`)
      scripts.value = [...scripts.value, copy].sort(byName)
      name = copy.name
    } else if (row.kind === 'sql') {
      const copy = await sqlApi.duplicate(row.id)
      rowMotion()
      markFresh(`${row.kind}-${copy.id}`)
      sqlScripts.value = [...sqlScripts.value, copy].sort(byName)
      name = copy.name
    } else if (row.kind === 'bayes') {
      const copy = await bayesApi.duplicate(row.id)
      rowMotion()
      markFresh(`${row.kind}-${copy.id}`)
      // the copy as a row of the list: the detail's own fields, its compile and uses with it
      bayesModels.value = [...bayesModels.value, {
        id: copy.id, name: copy.name, description: copy.description, project_id: copy.project_id, owner_id: copy.owner_id,
        current_version: copy.current_version, template_id: copy.template_id, template_version: copy.template_version,
        family: copy.family, created_at: copy.created_at, updated_at: copy.updated_at, editable: copy.editable,
        runnable: copy.runnable, compile: copy.compile, uses: copy.uses, saved_by: null,
      }].sort(byName)
      name = copy.name
    } else if (row.kind === 'semantic') {
      const copy = await semanticApi.duplicate(row.id)
      rowMotion()
      markFresh(`${row.kind}-${copy.id}`)
      semanticModels.value = [...semanticModels.value, semanticListed(copy)].sort(byName)
      name = copy.name
    } else if (row.kind === 'notebook') {
      const copy = await notebooksApi.duplicate(row.id)
      rowMotion()
      markFresh(`${row.kind}-${copy.id}`)
      notebooks.value = [...notebooks.value, copy].sort(byName)
      name = copy.name
    } else if (row.kind === 'report') {
      const copy = await reportsApi.duplicate(row.id)
      rowMotion()
      markFresh(`${row.kind}-${copy.id}`)
      reports.value = [...reports.value, copy].sort(byName)
      name = copy.name
    } else if (row.kind === 'dashboard') {
      const copy = await dashboardsApi.duplicate(row.id)
      rowMotion()
      markFresh(`${row.kind}-${copy.id}`)
      dashboards.value = [...dashboards.value, copy].sort(byName)
      name = copy.name
    } else if (row.kind === 'dataapi') {
      const copy = await dataApisApi.duplicate(row.id)
      rowMotion()
      markFresh(`${row.kind}-${copy.id}`)
      dataApis.value = [...dataApis.value, copy].sort(byName)
      name = copy.name
    } else if (row.kind === 'connection') {
      const copy = await connApi.duplicate(row.id)
      rowMotion()
      markFresh(`${row.kind}-${copy.id}`)
      connections.value = [...connections.value, copy].sort(byName)
      name = copy.name
    } else {
      return
    }
    toast.success(t(outputs ? 'projectBrowser.duplicatedFlow' : 'projectBrowser.duplicated', { name }))
  } catch (e) {
    toast.error(errMessage(e))
  } finally {
    duplicating.value = null
  }
}

// ── A row's commands: «⋯», the right click, Shift+F10 ─────────────────────────
// One list, one order for every kind (exploreList.rowActions); the row itself keeps only its
// kind's main command beside «⋯».
const rowFacts = (r: Row): RowFacts => ({
  kind: r.kind,
  locked: !!r.locked,
  fixedFolder: r.kind === 'folder' && personalFixed(r.raw),
  dbDatasource: r.kind === 'datasource' && r.raw.kind === 'database',
  gitManaged: r.kind === 'flow' && !!r.raw.git_managed,
})
const ACTION_LABEL: Record<RowAction, string> = {
  history: 'projectBrowser.runHistoryTitle',
  refresh: 'projectBrowser.refreshSnapshotTitle',
  contract: 'contracts.open',
  editConnection: 'projectBrowser.editConnectionTitle',
  favourite: 'home.pin',
  rename: 'projectBrowser.renameTitle',
  duplicate: 'projectBrowser.duplicateTitle',
  exportJson: 'flowImport.menuExport',
  move: 'projectBrowser.moveToFolderTitle',
  delete: 'projectBrowser.deleteTitle',
}
const ACTION_ICON: Record<RowAction, any> = {
  history: History, refresh: RefreshCw, contract: ScrollText, editConnection: Pencil,
  rename: PencilLine, duplicate: Copy, exportJson: FileJson, move: FolderInput, delete: Trash2, favourite: Star,
}
// the objects pinned to the home page: the row's menu says «Add to» or «Remove from»
const homeFavs = useHomeFavourites()
onMounted(() => homeFavs.load())
// the star beside the name answers the press; it pops only for a press, not as the list is drawn
const justPinned = ref<string | null>(null)
async function toggleFavourite(r: Row) {
  const key = rowKey(r)
  if (!homeFavs.has(r.kind, r.id)) {
    justPinned.value = key
    setTimeout(() => { if (justPinned.value === key) justPinned.value = null }, 400)
  }
  try {
    const on = await homeFavs.toggle(r.kind, r.id, { name: r.name, project_id: r.raw.project_id })
    toast.success(t(on ? 'home.pinned' : 'home.unpinned', { name: r.name }))
  } catch (e) {
    justPinned.value = null
    refuseRow(key, t('optimistic.notPinned', { name: r.name, why: errMessage(e) }))
  }
}
const ingestBusy = (r: Row) => r.kind === 'datasource' && !!ingestRuns.value[r.id] && !isTerminal(ingestRuns.value[r.id])

const rowMenu = ref<{ key: string; row: Row; x: number; y: number; align: 'start' | 'end'; byKey: boolean } | null>(null)
const rowMenuItems = computed<RowMenuItem[]>(() => {
  const m = rowMenu.value
  if (!m) return []
  const items: RowMenuItem[] = rowActions(rowFacts(m.row)).map(({ id, sep }) => ({
    id,
    sep,
    label: id === 'favourite' && homeFavs.has(m.row.kind, m.row.id) ? t('home.unpin') : t(ACTION_LABEL[id]),
    icon: id === 'favourite' && homeFavs.has(m.row.kind, m.row.id) ? StarOff : ACTION_ICON[id],
    danger: id === 'delete',
    disabled: (id === 'duplicate' && !!duplicating.value) || (id === 'refresh' && ingestBusy(m.row)),
  }))
  // picked with others, «Move» and «Delete» are about all of them, and say so
  const n = group.has(m.key) ? group.size.value : 0
  if (n > 1) {
    for (const it of items) {
      if (it.id === 'move') Object.assign(it, { id: 'moveAll', label: t('rowPick.moveN', { n }), disabled: !!group.blocked.value.move })
      if (it.id === 'delete') Object.assign(it, { id: 'deleteAll', label: t('rowPick.deleteAllN', { n }), disabled: !!group.blocked.value.delete })
    }
  }
  if (group.pickable(m.row)) {
    const at = items.findIndex((i) => i.id === 'move' || i.id === 'moveAll' || i.id === 'delete' || i.id === 'deleteAll')
    items.splice(at < 0 ? items.length : at, 0, { id: 'select', label: t(n ? 'rowPick.unselect' : 'rowPick.select'), icon: n ? Square : SquareCheck })
  }
  // the card's detail where nothing hovers: the first command, apart from the row's own
  if (cards.value && noHover.value) {
    items.unshift({ id: 'details', label: detailKey.value === m.key ? t('projectBrowser.cardHideDetails') : t('projectBrowser.cardDetails'), icon: Info })
    if (items[1]) items[1].sep = true
  }
  return items
})

/** Opens a row's menu: under its «⋯» button, or where the right click landed. */
function openRowMenu(r: Row, at: { x: number; y: number; align: 'start' | 'end' }, byKey: boolean) {
  if (r.locked || !rowActions(rowFacts(r)).length) return
  rowMenu.value = { key: rowKey(r), row: r, ...at, byKey }
}
function onMoreClick(e: MouseEvent, r: Row) {
  if (rowMenu.value?.key === rowKey(r)) { rowMenu.value = null; return }
  // the focus on the button (a script's click, Safari's): the menu gives it back there
  const btn = e.currentTarget as HTMLElement
  btn.focus({ preventScroll: true })
  const b = btn.getBoundingClientRect()
  openRowMenu(r, { x: b.right, y: b.bottom + 4, align: 'end' }, e.detail === 0)
}
function onRowContext(e: MouseEvent, r: Row) {
  // the rename field keeps the browser's own menu (copy, paste)
  if ((e.target as HTMLElement | null)?.closest?.('input, textarea')) return
  if (r.locked) return
  e.preventDefault()
  // closing gives the focus back to the row's name: the keyboard carries on from that row
  ;(e.currentTarget as HTMLElement).querySelector<HTMLElement>('.asname:not(.plain)')?.focus({ preventScroll: true })
  openRowMenu(r, { x: e.clientX, y: e.clientY, align: 'start' }, false)
}

function runAction(id: string, r: Row) {
  const byKey = !!rowMenu.value?.byKey
  rowMenu.value = null
  if (id === 'select') { pickRow(r, false, false); return }
  if (id === 'moveAll') { openGroupMove(); return }
  if (id === 'deleteAll') { removeGroup(); return }
  if (id === 'details') { detailKey.value = detailKey.value === rowKey(r) ? null : rowKey(r); return }
  switch (id as RowAction) {
    case 'history': runsByKey = byKey; toggleRuns(r.raw); break
    case 'refresh': refreshDatasource(r.raw); break
    case 'contract': contractFor.value = r.raw; break
    case 'editConnection': openConnDialog(r.raw); break
    case 'favourite': toggleFavourite(r); break
    case 'rename': startRename(r); break
    case 'duplicate': duplicateRow(r); break
    case 'exportJson': exportJsonOf(r); break
    case 'move': moving.value = rowKey(r); break
    case 'delete': removeRow(r); break
  }
}

// ── A flow or a semantic model as a JSON file: out of a row's menu, in through the folder's «New» menu ─────────
async function exportJsonOf(r: Row) {
  try {
    if (r.kind === 'semantic') await semanticApi.exportFile(r.id, r.name)
    else await flowsApi.exportFlowFile(r.id, r.name)
  } catch (e) {
    toast.error(errMessage(e))
  }
}

// the file picker, then the matching window (the plan writes nothing: the import does, once confirmed)
const importInput = ref<HTMLInputElement | null>(null)
const importing = ref<{ file: unknown; fileName: string; plan: FlowImportPlan; projectId: number } | null>(null)
function pickFlowFile() {
  closeNew()
  importInput.value?.click()
}
async function onFlowFilePicked(e: Event) {
  const input = e.target as HTMLInputElement
  const f = input.files?.[0]
  input.value = '' // the same file can be picked again
  const projectId = target.value
  if (!f || projectId == null) return
  let parsed: unknown
  try {
    parsed = JSON.parse(await f.text())
  } catch {
    toast.error(t('flowImport.notJson', { name: f.name }))
    return
  }
  try {
    const plan = await flowsApi.planFlowImport(projectId, parsed)
    importing.value = { file: parsed, fileName: f.name, plan, projectId }
  } catch (err) {
    toast.error(errMessage(err))
  }
}

// a semantic model's file: the same, with its own window (it is imported as a draft, and opens in the designer)
const semanticInput = ref<HTMLInputElement | null>(null)
const importingSemantic = ref<{ file: unknown; fileName: string; plan: SemanticImportPlan; projectId: number } | null>(null)
function pickSemanticFile() {
  closeNew()
  semanticInput.value?.click()
}
async function onSemanticFilePicked(e: Event) {
  const input = e.target as HTMLInputElement
  const f = input.files?.[0]
  input.value = ''
  const projectId = target.value
  if (!f || projectId == null) return
  let parsed: unknown
  try {
    parsed = JSON.parse(await f.text())
  } catch {
    toast.error(t('semanticImport.notJson', { name: f.name }))
    return
  }
  try {
    const plan = await semanticApi.planImport(projectId, parsed)
    importingSemantic.value = { file: parsed, fileName: f.name, plan, projectId }
  } catch (err) {
    toast.error(errMessage(err))
  }
}

// ── Deletion: the app's dialog, naming the object and what uses it ───────────────
// No undo: the dialog is the safeguard, so it says what a bare yes-or-no question could not —
// the consequence for this kind (its versions, its parquet file) and the objects that use it
// as the lineage graph knows them (exploreList.dependentsOf). Cancel has the focus.
const CONFIRM_KEY: Record<Kind, string> = {
  folder: 'projectBrowser.confirmDeleteFolder',
  flow: 'projectBrowser.confirmDeleteFlow',
  group: 'projectBrowser.confirmDeleteFlowGroup',
  datasource: 'projectBrowser.confirmDeleteDatasource',
  view: 'projectBrowser.confirmDeleteSavedView',
  script: 'projectBrowser.confirmDeleteScript',
  sql: 'projectBrowser.confirmDeleteSqlScript',
  bayes: 'projectBrowser.confirmDeleteBayesModel',
  semantic: 'projectBrowser.confirmDeleteSemanticModel',
  notebook: 'projectBrowser.confirmDeleteNotebook',
  report: 'projectBrowser.confirmDeleteReport',
  dashboard: 'projectBrowser.confirmDeleteDashboard',
  dataapi: 'projectBrowser.confirmDeleteDataApi',
  stream: 'projectBrowser.confirmDeleteStreamConsumer',
  connection: 'projectBrowser.confirmDeleteConnection',
}
const delAsk = ref<{ row: Row; deps: Deps; busy: boolean; after?: () => void } | null>(null)
const delCancel = ref<HTMLButtonElement | null>(null)

// What uses an object, asked of the lineage graph; for a report or a dashboard, which it does not
// follow, of its share links. The row the keyboard or the menu is on is asked
// ahead, so that «Delete» takes it away at once; an answer is good for a few seconds only.
const depsAsked = new Map<string, { at: number; answer: Promise<Deps> }>()
const DEPS_FRESH_MS = 15_000
const shareable = (kind: Kind) => (kind === 'report' || kind === 'dashboard' ? kind : null)
function depsOf(row: Row): Promise<Deps> {
  const lt = lineageType(row.kind)
  const shared = shareable(row.kind)
  if (!lt && !shared) return Promise.resolve('untracked')
  const hit = depsAsked.get(rowKey(row))
  if (hit && Date.now() - hit.at < DEPS_FRESH_MS) return hit.answer
  const asked: Promise<Deps> = shared
    ? shareLinks.of(shared, row.id).then(sharedOut)
    : coreApi.lineage({ type: lt!, id: row.id, direction: 'both', depth: 1 }).then((g) => dependentsOf(g, g.center ?? ''))
  const answer = asked.catch((): Deps => { depsAsked.delete(rowKey(row)); return 'failed' as const })
  depsAsked.set(rowKey(row), { at: Date.now(), answer })
  return answer
}
// rows whose uses are being asked: dimmed, the key has been heard
const doomed = ref(new Set<string>())

/**
 * Deletes. What nothing leans on leaves at once and can be taken back for a few seconds
 * (composables/deleteRules.ts says which); the rest keeps the dialog, which names what uses it.
 */
async function removeRow(row: Row, after?: () => void) {
  rowMenu.value = null
  const key = rowKey(row)
  if (doomed.value.has(key)) return
  let deps: Deps | null = null
  if (!alwaysAsks(row)) {
    doomed.value.add(key)
    // a slow answer does not leave the key unanswered: the question opens, and names who uses it later
    deps = await Promise.race([depsOf(row), new Promise<null>((done) => setTimeout(done, ASK_AFTER_MS, null))])
    if (!doomed.value.delete(key)) return // called off meanwhile, with Esc
    if (!mayBeUsed(deps)) {
      leaveList(row)
      after?.()
      return
    }
  }
  const known = !!lineageType(row.kind) || !!shareable(row.kind)
  const ask = { row, deps: deps ?? ((known ? 'loading' : 'untracked') as Deps), busy: false, after }
  delAsk.value = ask
  // after the dialog's own focus on its card (useDialogA11y): the safe choice is the default
  setTimeout(() => delCancel.value?.focus(), 0)
  if (!known || deps) return
  const users = await depsOf(row)
  if (delAsk.value?.row === row) delAsk.value = { ...delAsk.value, deps: users }
}

/** The row slides out and the keyboard goes to the one that takes its place. */
function leaveList(row: Row) {
  const key = rowKey(row)
  const list = navRows.value
  const at = list.findIndex((r) => rowKey(r) === key)
  const next = at < 0 ? undefined : list[at + 1] ?? list[at - 1]
  // the focus follows only if it was on the row, or nowhere (its menu has just closed)
  const held = !document.activeElement || document.activeElement === document.body || !!rowEl(key)?.contains(document.activeElement)
  const folder = currentId.value
  rowMotion()
  if (expandedFlowId.value === row.id && row.kind === 'flow') expandedFlowId.value = null
  deleteLater({
    kind: row.kind,
    id: row.id,
    name: row.name,
    // back where it was, lit for a moment (if that folder is still the one on screen)
    // refused by the server: it shakes where it returns, and the focus stays where the person now is
    back: (refused) => {
      if (currentId.value !== folder) return
      rowMotion()
      markFresh(key)
      nextTick(() => (refused ? shakeNo(rowEl(key)) : activate(key)))
    },
    done: () => { trashVersion.value++ },
  })
  if (held && next) nextTick(() => activate(rowKey(next)))
  else if (activeKey.value === key) activeKey.value = next ? rowKey(next) : null
}

/** «Used by 2 flows and 1 flow group», or what is known instead. */
function depsSay(kind: string, deps: Deps): string {
  if (deps === 'loading') return t('projectBrowser.depsLoading')
  if (deps === 'failed') return t('projectBrowser.depsFailed')
  if (deps === 'shared') return t('projectBrowser.depsShared')
  if (deps === 'untracked') return t(kind === 'folder' ? 'projectBrowser.depsFolder' : 'projectBrowser.depsUntracked')
  const counts = deps
  const parts = DEPENDENT_TYPES.filter((k) => counts[k]).map((k) => t(`projectBrowser.depKind_${k}`, { n: counts[k] }, counts[k]!))
  if (!parts.length) return t('projectBrowser.depsNone')
  const list = new Intl.ListFormat(String(locale.value), { style: 'long', type: 'conjunction' }).format(parts)
  return t('projectBrowser.depsUsedBy', { list })
}
const depsText = computed(() => (delAsk.value ? depsSay(delAsk.value.row.kind, delAsk.value.deps) : ''))
const depsUsed = computed(() => isUsed(delAsk.value?.deps))

// ── Several rows at once (composables/useRowGroup.ts): `x`, the box in place of a row's icon ──
const group = useRowGroup<Row>({
  rows: () => navRows.value,
  ready: () => state.value !== 'loading',
  here: currentId,
  can: (r, what) => rowActions(rowFacts(r)).some((a) => a.id === what),
  targets: moveTargets,
  stores: STORES,
  folderName: (id) => folderName(id),
  rowEl: (key) => rowEl(key),
  lastRow: () => {
    const list = navRows.value.map(rowKey)
    return activeKey.value && list.includes(activeKey.value) ? activeKey.value : list[0] ?? null
  },
  activate: (key) => { if (byHand()) { quietFocus(key); activeKey.value = key } else activate(key) },
  rowMotion,
  leaving: (rows) => { if (rows.some((r) => r.kind === 'flow' && r.id === expandedFlowId.value)) expandedFlowId.value = null },
  reload: () => loadFolder(currentId.value, { quiet: !loading.value }),
  treeChanged: () => { loadProjects(); folderPaths.load(true) },
  depsOf,
  doomed,
  trashed: () => { trashVersion.value++ },
})
// a selection is of what is on the page: another question about it starts again
watch([q, kindFilter], () => { if (!group.carrying.value) group.clear() })
function pickRow(r: Row, range: boolean, onRow = true) {
  group.pick(r, range)
  // the keyboard carries on from the row whose box was pressed
  if (onRow) quietFocus(rowKey(r))
  activeKey.value = rowKey(r)
}
/** The focus follows the pointer's work with no ring round it, until a key is pressed there. */
function quietFocus(key: string) {
  const el = rowEl(key)?.querySelector<HTMLElement>('.asname:not(.plain)')
  if (!el) return
  el.dataset.quietFocus = ''
  el.focus({ preventScroll: true })
  const loud = () => { delete el.dataset.quietFocus; el.removeEventListener('blur', loud); el.removeEventListener('keydown', loud) }
  el.addEventListener('blur', loud)
  el.addEventListener('keydown', loud)
}
function openGroupMove() {
  if (!group.blocked.value.move) group.choosing.value = true
}
/** The bar's list of folders is gone: the keyboard goes back to the rows, unless they have just left. */
function endGroupMove() {
  group.choosing.value = false
  nextTick(() => {
    if (document.activeElement && document.activeElement !== document.body) return
    if (group.size.value && activeKey.value) activate(activeKey.value)
  })
}
const moveGroupTo = (folder: number) => group.move(group.rows.value, folder)
function removeGroup() {
  if (group.blocked.value.delete) return
  if (group.rows.value.length === 1) removeRow(group.rows.value[0])
  else group.remove(group.rows.value)
}

// something came back from the trash into this folder (or a folder came back): the tree and the
// open folder's lists are read again
async function trashRestored() {
  await loadProjects()
  await loadFolder(currentId.value, { quiet: true })
}

async function confirmDelete() {
  const a = delAsk.value
  if (!a || a.busy) return
  a.busy = true
  try {
    // the server still sees inside it what is waiting to be deleted, and would refuse
    if (a.row.kind === 'folder' || a.row.kind === 'connection' || a.row.kind === 'datasource') await flushPendingDeletes()
    await deleteRow(a.row)
    trashVersion.value++
    delAsk.value = null
    a.after?.()
  } catch (e) {
    toast.error(errMessage(e))
    if (delAsk.value) delAsk.value.busy = false
  }
}

async function deleteRow(row: Row) {
  if (row.kind === 'flow') {
    await flowsApi.remove(row.id)
    rowMotion()
    flows.value = flows.value.filter((f) => f.id !== row.id)
    toast.success(t('projectBrowser.flowDeleted', { name: row.name }))
  } else if (row.kind === 'group') {
    await groupsApi.remove(row.id)
    rowMotion()
    flowGroups.value = flowGroups.value.filter((g) => g.id !== row.id)
    toast.success(t('projectBrowser.flowGroupDeleted', { name: row.name }))
  } else if (row.kind === 'datasource') {
    await dsApi.remove(row.id)
    rowMotion()
    dsList.value = dsList.value.filter((d) => d.id !== row.id)
    toast.success(t('projectBrowser.datasourceDeleted', { name: row.name }))
  } else if (row.kind === 'view') {
    await viewsApi.remove(row.id)
    rowMotion()
    savedViews.value = savedViews.value.filter((v) => v.id !== row.id)
    toast.success(t('projectBrowser.savedViewDeleted', { name: row.name }))
  } else if (row.kind === 'script') {
    await scriptsApi.remove(row.id)
    rowMotion()
    scripts.value = scripts.value.filter((x) => x.id !== row.id)
    toast.success(t('projectBrowser.scriptDeleted', { name: row.name }))
  } else if (row.kind === 'sql') {
    await sqlApi.remove(row.id)
    rowMotion()
    sqlScripts.value = sqlScripts.value.filter((x) => x.id !== row.id)
    toast.success(t('projectBrowser.sqlScriptDeleted', { name: row.name }))
  } else if (row.kind === 'bayes') {
    await bayesApi.remove(row.id)
    rowMotion()
    bayesModels.value = bayesModels.value.filter((x) => x.id !== row.id)
    toast.success(t('projectBrowser.bayesModelDeleted', { name: row.name }))
  } else if (row.kind === 'semantic') {
    await semanticApi.remove(row.id)
    rowMotion()
    semanticModels.value = semanticModels.value.filter((x) => x.id !== row.id)
    toast.success(t('projectBrowser.semanticModelDeleted', { name: row.name }))
  } else if (row.kind === 'notebook') {
    await notebooksApi.remove(row.id)
    rowMotion()
    notebooks.value = notebooks.value.filter((x) => x.id !== row.id)
    toast.success(t('projectBrowser.notebookDeleted', { name: row.name }))
  } else if (row.kind === 'report') {
    await reportsApi.remove(row.id)
    rowMotion()
    reports.value = reports.value.filter((x) => x.id !== row.id)
    toast.success(t('projectBrowser.reportDeleted', { name: row.name }))
  } else if (row.kind === 'dashboard') {
    await dashboardsApi.remove(row.id)
    rowMotion()
    dashboards.value = dashboards.value.filter((x) => x.id !== row.id)
    toast.success(t('projectBrowser.dashboardDeleted', { name: row.name }))
  } else if (row.kind === 'dataapi') {
    await dataApisApi.remove(row.id)
    rowMotion()
    dataApis.value = dataApis.value.filter((x) => x.id !== row.id)
    toast.success(t('projectBrowser.dataApiDeleted', { name: row.name }))
  } else if (row.kind === 'stream') {
    await streamsApi.remove(row.id)
    rowMotion()
    streamConsumers.value = streamConsumers.value.filter((x) => x.id !== row.id)
    toast.success(t('projectBrowser.streamConsumerDeleted', { name: row.name }))
  } else if (row.kind === 'connection') {
    await connApi.remove(row.id)
    rowMotion()
    connections.value = connections.value.filter((c) => c.id !== row.id)
    toast.success(t('projectBrowser.connectionDeleted', { name: row.name }))
  } else if (row.kind === 'folder') {
    await api.remove(row.id)
    await loadProjects()
    toast.success(t('projectBrowser.folderDeleted', { name: row.name }))
  }
}

// ── Creation: a single entry point ─────────────────────────────────────
interface EngineOpt { id: string; label: string; available: boolean; description: string; optional?: boolean; disabled_by_admin?: boolean }
const engines = ref<EngineOpt[]>([DEFAULT_ENGINE_OPTION])
const newMenu = ref(false)
const newMenuByKey = ref(false) // opened from the keyboard: no motion
const engineStep = ref(false) // the menu's second level: choosing the engine
const newFolderName = ref('')

function closeNew() { newMenu.value = false; engineStep.value = false; newFolderName.value = '' }
const newPop = ref<HTMLElement | null>(null)
usePopover(newMenu, newPop, closeNew)

function createFlowWith(engineId: string) {
  closeNew()
  const where = target.value != null ? `&project=${target.value}` : ''
  navigateTo(`/editor?engine=${engineId}${where}`)
}

function createFlowGroup() {
  closeNew()
  if (target.value != null) navigateTo(`/flow-group?project=${target.value}`)
}

function createScript() {
  closeNew()
  if (target.value != null) navigateTo(`/script?project=${target.value}`)
}

function createBayesModel() {
  closeNew()
  if (target.value != null) navigateTo(`/bayes-model?project=${target.value}`)
}

// «New → Semantic model»: made here, empty, under the first free «New semantic model» name, then
// opened on its page, where it is built
const creatingSemantic = ref(false)
async function createSemanticModel() {
  const inFolder = target.value
  if (inFolder == null || creatingSemantic.value) return
  creatingSemantic.value = true
  try {
    const base = t('projectBrowser.newSemanticModelName')
    const taken = new Set(semanticModels.value.map((m) => m.name))
    for (let i = 1; i < 50; i++) {
      const name = i === 1 ? base : `${base} (${i})`
      if (taken.has(name)) continue
      try {
        const created = await semanticApi.create(inFolder, { name })
        closeNew()
        await navigateTo(`/semantic-models/${created.id}`)
        return
      } catch (e: any) {
        // someone made one with this name meanwhile: the next one
        if ((e?.response?.status ?? e?.statusCode) !== 409) throw e
        taken.add(name)
      }
    }
  } catch (e) {
    toast.error(errMessage(e))
  } finally {
    creatingSemantic.value = false
  }
}

function createNotebook() {
  closeNew()
  if (target.value != null) navigateTo(`/notebook?project=${target.value}`)
}

// «New → View»: the Viewer, with this folder as the place the view will be saved in. It asks
// for the datasource there and opens on an empty table; nothing is created until «Save view»
function createView() {
  closeNew()
  if (target.value != null) navigateTo(`/viewer?project=${target.value}`)
}

function createSqlScript() {
  closeNew()
  if (target.value != null) navigateTo(`/sql-script?project=${target.value}`)
}

// «New → Data API»: MANAGE on the folder (a personal folder gives EDIT only), an administrator anywhere
const dataApiHere = computed(() => dataApisOn.value && (isSuper.value || (currentId.value !== null && canManage.value)))
function createDataApi() {
  closeNew()
  if (target.value != null) navigateTo(`/data-api?project=${target.value}`)
}

// «New → Stream consumer»: a Kafka topic read into a datasource; its form is the consumer's page
function createStreamConsumer() {
  closeNew()
  if (target.value != null) navigateTo(`/stream-consumer?project=${target.value}`)
}

// «New → Report»: made here with a starting page (the name as title, «Page X of Y» in the
// footer) under the first free «New report» name, then opened in the designer
const creatingReport = ref(false)
async function createReport() {
  const folder = target.value
  if (folder == null || creatingReport.value) return
  creatingReport.value = true
  try {
    const base = t('projectBrowser.newReportName')
    const taken = new Set(reports.value.map((r) => r.name))
    const info = await appInfo.load()
    const content = starterReport(String(locale.value), info?.timezone ?? 'UTC')
    for (let i = 1; i < 50; i++) {
      const name = i === 1 ? base : `${base} (${i})`
      if (taken.has(name)) continue
      try {
        const created = await reportsApi.create(folder, { name, content })
        closeNew()
        await navigateTo(`/report-design?id=${created.id}`)
        return
      } catch (e: any) {
        // someone made one with this name meanwhile: the next one
        if ((e?.response?.status ?? e?.statusCode) !== 409) throw e
        taken.add(name)
      }
    }
  } catch (e) {
    toast.error(errMessage(e))
  } finally {
    creatingReport.value = false
  }
}

// «New → Dashboard»: made here, empty, under the first free «New dashboard» name, then opened in
// the designer
const creatingDashboard = ref(false)
async function createDashboard() {
  const folder = target.value
  if (folder == null || creatingDashboard.value) return
  creatingDashboard.value = true
  try {
    const base = t('projectBrowser.newDashboardName')
    const taken = new Set(dashboards.value.map((d) => d.name))
    const info = await appInfo.load()
    const content = starterDashboard(String(locale.value), info?.timezone ?? 'UTC')
    for (let i = 1; i < 50; i++) {
      const name = i === 1 ? base : `${base} (${i})`
      if (taken.has(name)) continue
      try {
        const created = await dashboardsApi.create(folder, { name, content })
        closeNew()
        await navigateTo(`/dashboard-design?id=${created.id}`)
        return
      } catch (e: any) {
        // someone made one with this name meanwhile: the next one
        if ((e?.response?.status ?? e?.statusCode) !== 409) throw e
        taken.add(name)
      }
    }
  } catch (e) {
    toast.error(errMessage(e))
  } finally {
    creatingDashboard.value = false
  }
}

// the empty folder's own buttons: a flow straight away on the preferred engine (the menu's
// engine step when that one is not available), a folder through the menu's name field
function newFlowHere() {
  const pref = engines.value.find((e) => e.id === preferredEngine.value && e.available)
  if (pref) createFlowWith(pref.id)
  else { newMenuByKey.value = false; engineStep.value = true; newMenu.value = true }
}
function newFolderHere() {
  newMenuByKey.value = false
  engineStep.value = false
  newMenu.value = true
}

async function createFolder() {
  const folderName = newFolderName.value.trim()
  if (!folderName) return
  try {
    const p = await api.create({ name: folderName, parent_id: currentId.value })
    closeNew()
    await loadProjects()
    openFolder(p.id)
  } catch (e) { toast.error(errMessage(e)) }
}

// ── Side panel: the folder's administration ───────────────────────
const settingsOpen = ref(false)
// the drawer has a backdrop covering the page: it is modal like the dialogs
const drawerEl = ref<HTMLElement | null>(null)
useDialogA11y(drawerEl, () => settingsOpen.value && canManage.value && !!current.value, () => { settingsOpen.value = false })
const grantSubjectType = ref<'group' | 'user'>('group')
const grantGroupId = ref<number | null>(null)
const grantUserId = ref<number | null>(null)
const grantCapability = ref<string>('view')

const groupName = (id: number | null) =>
  groups.value.find((g) => g.id === id)?.name ?? (id != null ? t('projectBrowser.groupFallback', { id }) : '')
// only an administrator loads the list of users: anyone else still knows their own email
const userLabel = (id: number | null) =>
  users.value.find((u) => u.id === id)?.email
  ?? (id != null && id === user.value?.id ? user.value.email : null)
  ?? (id != null ? t('projectBrowser.userFallback', { id }) : '')

async function grant() {
  if (!currentId.value) return
  const body: any = { capability: grantCapability.value }
  if (grantSubjectType.value === 'group') {
    if (!grantGroupId.value) return
    body.group_id = grantGroupId.value
  } else {
    if (!grantUserId.value) return
    body.user_id = grantUserId.value
  }
  try {
    await api.grant(currentId.value, body)
    permissions.value = await api.permissions(currentId.value)
  } catch (e) { toast.error(errMessage(e)) }
}

async function revoke(perm: Permission) {
  try {
    await api.revoke(perm.id)
    permissions.value = permissions.value.filter((p) => p.id !== perm.id)
  } catch (e) { toast.error(errMessage(e)) }
}

function deleteCurrentFolder() {
  const p = current.value
  if (!p) return
  // the same dialog as a row's: once deleted, the panel closes on the parent folder
  removeRow({ kind: 'folder', id: p.id, name: p.name, meta: '', raw: p }, () => {
    settingsOpen.value = false
    openFolder(p.parent_id ?? null)
  })
}

// ── Keyboard ──────────────────────────────────────────────────────────────────
// `/` the filter, ↑ ↓ the active row, Home and End the first and the last, Enter opens it,
// Backspace or Alt+↑ up a folder, F2 or `r` renames, Shift+F10, the Menu key or `m` its
// commands, Del deletes (the dialog asks), `h` a flow's runs, `n` «New»
// (exploreList.keyCommand). No motion on any of them: they are repeated all day. Each is
// listed by the top bar's keyboard button and by «?»: a key learnt there is added here.
const { names: kn } = useKeyHelp()
useKeyGroups(() => [{
  title: t('exploreKeys.group'),
  keys: [
    ['/', t('exploreKeys.filter')],
    [cards.value ? '← → ↑ ↓' : '↑ ↓', t(cards.value ? 'exploreKeys.cards' : 'exploreKeys.rows')],
    [kn.ways({ pc: ['Home · End'], mac: [`${kn.chord(kn.mod, '↑')} · ${kn.chord(kn.mod, '↓')}`] }), t('exploreKeys.ends')],
    [kn.enter, t('exploreKeys.open')],
    [`${kn.backspace} · ${kn.chord(kn.alt, '↑')}`, t('exploreKeys.up')],
    [kn.ways({ pc: ['F2'], any: ['r'] }), t('exploreKeys.rename')],
    [kn.ways({ pc: ['Shift+F10'], any: ['m'] }), t('exploreKeys.menu')],
    ['↑ ↓ · ' + kn.enter + ' · Esc', t('exploreKeys.menuPick')],
    [kn.ways({ pc: ['Del'], mac: [kn.chord(kn.mod, kn.backspace)] }), t('exploreKeys.remove')],
    [t('peek.space'), t('peek.key')],
    [t('peek.shiftSpace'), t('peek.into')],
    [`x · ${t('rowPick.shiftX')}`, t('rowPick.key')],
    ['Esc', t('rowPick.clear')],
    ['h', t('exploreKeys.history')],
    ['n', t('exploreKeys.new')],
  ] as [string, string][],
}])
const newBtn = ref<HTMLButtonElement | null>(null)
const searchInput = ref<HTMLInputElement | null>(null)
const startBand = ref<InstanceType<typeof ExploreStart> | null>(null)
const activeKey = ref<string | null>(null)
let pendingFocus: string | null = null

let depsRest: ReturnType<typeof setTimeout> | undefined
watch([activeKey, () => rowMenu.value?.key], ([active, menu]) => {
  clearTimeout(depsRest)
  const key = menu ?? active
  if (!key) return
  depsRest = setTimeout(() => {
    const row = rows.value.find((r) => rowKey(r) === key)
    if (row && !row.locked && !alwaysAsks(row) && rowActions(rowFacts(row)).some((a) => a.id === 'delete')) depsOf(row)
  }, 150)
})
onUnmounted(() => clearTimeout(depsRest))

function rowEl(key: string): HTMLElement | null {
  return document.querySelector<HTMLElement>(`table.rows tr[data-key="${key}"], .explore-cards [data-key="${key}"]`)
}
/** Makes a row the active one and puts the focus on it (on its name when it has one). */
function activate(key: string) {
  activeKey.value = key
  const tr = rowEl(key)
  if (!tr) return
  const target = tr.querySelector<HTMLElement>('.asname:not(.plain)') ?? tr
  target.focus({ preventScroll: true })
  tr.scrollIntoView({ block: 'nearest' })
}
function onRowsFocus(e: FocusEvent) {
  const key = (e.target as HTMLElement | null)?.closest?.('tr[data-key], .explore-cards [data-key]')?.getAttribute('data-key')
  if (key) activeKey.value = key
}
// once a folder is in, the keyboard lands where openFolder asked
watch([state, rows], ([now]) => {
  if (now !== 'rows' || !pendingFocus) return
  const want = pendingFocus
  pendingFocus = null
  const key = want === 'first' ? (navRows.value[0] && rowKey(navRows.value[0])) : want
  if (key && rowEl(key)) activate(key)
  else if (navRows.value[0]) activate(rowKey(navRows.value[0]))
}, { flush: 'post' })

function openRow(r: Row) {
  if (r.locked) return
  if (r.kind === 'folder') openFolder(r.id, 'first')
  else if (r.kind === 'datasource') openDs(r.raw)
  else if (r.kind === 'connection') openConnDialog(r.raw)
  else if (r.to) navigateTo(r.to)
}

function onKey(e: KeyboardEvent) {
  if (e.defaultPrevented) return
  // a dialog, a side panel or a menu open: the keys are theirs
  if (document.querySelector('[aria-modal="true"], [role="menu"], .menu-pop, .sel-panel, .gk-pop')) return
  // the quick look: the space bar on a row, Esc, and what is typed inside it
  if (peek.handleKey(e)) return
  const el = e.target as HTMLElement | null
  const inField = !!el?.closest?.('input, textarea, select, [contenteditable=""], [contenteditable="true"]')
  const onControl = !!el?.closest?.('button, a[href]')
  // the card view: the four arrows move over the grid, by where the cards are (every other key is the list's)
  const dir = cards.value ? gridKey({ key: e.key, altKey: e.altKey, ctrlKey: e.ctrlKey, metaKey: e.metaKey, shiftKey: e.shiftKey, inField }) : null
  if (dir && cardsEl.value && navRows.value.length) {
    const go = cardsEl.value.step(activeKey.value, dir)
    if (go) { e.preventDefault(); activate(go) }
    return
  }
  const cmd = keyCommand({ key: e.key, altKey: e.altKey, ctrlKey: e.ctrlKey, metaKey: e.metaKey, shiftKey: e.shiftKey, inField, onControl })
  if (!cmd) return
  const list = navRows.value
  const at = list.findIndex((r) => rowKey(r) === activeKey.value)
  const row = at >= 0 ? list[at] : null
  switch (cmd) {
    case 'filter':
      e.preventDefault()
      searchInput.value?.focus()
      return
    case 'next':
    case 'prev': {
      const i = stepRow(at, list.length, cmd === 'next' ? 1 : -1)
      if (i < 0) return
      e.preventDefault()
      activate(rowKey(list[i]))
      return
    }
    case 'first':
    case 'last':
      if (!list.length) return
      e.preventDefault()
      activate(rowKey(list[cmd === 'first' ? 0 : list.length - 1]))
      return
    case 'open':
      if (!row) return
      e.preventDefault()
      openRow(row)
      return
    case 'delete':
      // the row's own «Delete»: the same dialog, which asks first
      if (!row || !rowActions(rowFacts(row)).some((a) => a.id === 'delete')) return
      e.preventDefault()
      if (e.repeat) return // a key held down would empty the folder, one row after the other
      if (group.has(rowKey(row))) { removeGroup(); return } // picked: it goes with the others
      removeRow(row)
      return
    case 'pick':
    case 'pickTo':
      if (!row || !group.pickable(row)) return
      e.preventDefault()
      if (!e.repeat) group.pick(row, cmd === 'pickTo')
      return
    case 'unpick':
      if (!group.size.value) return
      e.preventDefault()
      group.letGo()
      return
    case 'history':
      if (!row || !rowActions(rowFacts(row)).some((a) => a.id === 'history')) return
      e.preventDefault()
      runsByKey = true
      toggleRuns(row.raw)
      return
    case 'new':
      // the «New» button's own menu, opened as from the keyboard (no motion)
      if (!newBtn.value || newBtn.value.disabled || newMenu.value) return
      e.preventDefault()
      newMenuByKey.value = true
      newMenu.value = true
      return
    case 'up':
      if (currentId.value == null) return
      e.preventDefault()
      openFolder(current.value?.parent_id ?? null, `folder-${currentId.value}`)
      return
    case 'rename':
      if (!row || row.locked || !RENAMABLE.has(row.kind)) return
      if (!rowActions(rowFacts(row)).some((a) => a.id === 'rename')) return // a flow from Git is renamed in the repository
      e.preventDefault()
      startRename(row)
      return
    case 'menu': {
      if (!row) return
      e.preventDefault()
      const more = rowEl(rowKey(row))?.querySelector<HTMLElement>('.rmore')
      const b = more?.getBoundingClientRect()
      more?.focus({ preventScroll: true })
      if (b) openRowMenu(row, { x: b.right, y: b.bottom + 4, align: 'end' }, true)
      return
    }
  }
}
onMounted(() => document.addEventListener('keydown', onKey))
onUnmounted(() => document.removeEventListener('keydown', onKey))

// ── The quick look: what a row holds, beside the list (composables/useListPeek.ts) ──
const peek = useListPeek({
  items: () => navRows.value.map((r): PeekItem => ({
    key: rowKey(r), kind: r.kind, id: r.id, name: r.name, meta: r.meta, icon: KIND_ICON[r.kind],
    description: r.raw.description ?? '', href: r.to, locked: r.locked, raw: r.raw,
  })),
  ready: () => state.value !== 'loading',
  rowAt: (el) => {
    const host = el.closest('table.rows tr[data-key], .explore-cards [data-key]')
    return host && (el === host || el.matches('.asname')) ? host.getAttribute('data-key') : null
  },
  focus: (key) => { if (rowEl(key)) activate(key) },
})
watch(activeKey, (key) => { if (key) peek.follow(key) })
watch(() => settingsOpen.value, (open) => { if (open) peek.close(true) })
function openFromPeek(item: PeekItem) {
  const row = navRows.value.find((r) => rowKey(r) === item.key)
  if (!row) return
  peek.close(true)
  if (row.kind === 'datasource' && row.to) navigateTo(row.to)
  else openRow(row)
}
const peekRunning = ref(false)
async function runFromPeek(item: PeekItem) {
  peekRunning.value = true
  try {
    const run = await flowsApi.runNow(item.id, 'production', false, item.name)
    toast.success(t('flows.runProdStarted', { id: run.run_id }), { action: { label: t('toastLive.seeRuns'), run: () => { navigateTo('/runs') } } })
  } catch (e) {
    toast.error(t('optimistic.notRun', { name: item.name, why: errMessage(e) }))
  } finally {
    peekRunning.value = false
  }
}

// ── Dialogs ────────────────────────────────────────────────────────────────
const showConnDialog = ref(false)
const editingConn = ref<ConnectionInfo | null>(null)
const connBusy = ref(false)
const connDialogError = ref('')
const showDbDsDialog = ref(false)
const dbDsBusy = ref(false)
const dbDsError = ref('')
const usableConnections = ref<ConnectionInfo[]>([])

// ── the whole row opens what it names ──────────────────────────────────────
// The real control stays the NAME (button or link): from the keyboard and for a screen
// reader there is one point per row, and the buttons on the right stay apart. A click on
// the rest of the row does the same as the name, except when it lands on another
// control or closes a text selection.
const router = useRouter()
function openable(r: Row): boolean {
  return r.kind === 'folder' || r.kind === 'connection' || !!r.to
}
function rowClick(e: MouseEvent, r: Row) {
  if (!openable(r)) return
  // the actions' column does not open: between one button and the next a missed click must
  // not take one away from the page. The path as the click began, not the target's ancestors:
  // the button's own handler has already swapped the icon under the pointer for a spinner by
  // now (Duplicate), and a target out of the page has none
  const ACTIONS = 'button, a, input, select, textarea, label, [role="listbox"], [role="option"], .racts'
  if (e.composedPath().some((n) => n instanceof Element && n.matches(ACTIONS))) return
  if (window.getSelection()?.toString()) return
  const newTab = e.button === 1 || e.ctrlKey || e.metaKey || e.shiftKey
  if (e.type === 'auxclick' && e.button !== 1) return
  if (r.kind === 'datasource' && !newTab) {
    if (e.type === 'click') openDs(r.raw)
  } else if (r.to) {
    // as the link would: Ctrl/Cmd/Shift or the middle click open elsewhere
    if (newTab) {
      e.preventDefault()
      window.open(router.resolve(r.to).href, '_blank', 'noopener')
    } else {
      navigateTo(r.to)
    }
  } else if (e.type === 'click') {
    if (r.kind === 'folder') openFolder(r.id)
    else if (r.kind === 'connection') openConnDialog(r.raw)
  }
}

// ── A datasource opens in a side panel: schema, first rows, contract, the ways on ──
const dsOpen = ref<DatasourceInfo | null>(null)
function openDs(ds: DatasourceInfo) {
  rowMenu.value = null
  peek.close(true)
  dsOpen.value = ds
}
/** The name is a real link (to the Viewer) for the new tab; a plain click opens the panel. */
function onDsLinkClick(e: MouseEvent, r: Row) {
  if (e.ctrlKey || e.metaKey || e.shiftKey || e.button !== 0) return
  e.preventDefault()
  // the panel gives the focus back to the name it was opened from
  ;(e.currentTarget as HTMLElement).focus({ preventScroll: true })
  openDs(r.raw)
}
/** A new flow whose source is this datasource, in the datasource's folder. */
function newFlowFrom(ds: DatasourceInfo) {
  dsOpen.value = null
  navigateTo(`/editor?engine=${defaultEngine(engines.value)}&project=${ds.project_id}&ds=${ds.id}`)
}

function openConnDialog(conn: ConnectionInfo | null) {
  closeNew()
  editingConn.value = conn
  connDialogError.value = ''
  showConnDialog.value = true
}

async function saveConnection(draft: ConnectionDraft) {
  if (!currentId.value) return
  connBusy.value = true
  connDialogError.value = ''
  let created: ConnectionInfo | null = null
  try {
    if (editingConn.value) {
      // only what the edit changed (an empty password keeps the stored one)
      await connApi.update(editingConn.value.id, connectionChanges(editingConn.value, draft))
      toast.success(t('projectBrowser.connectionUpdated', { name: draft.name }))
    } else {
      created = await connApi.create(currentId.value, draft)
      toast.success(t('projectBrowser.connectionCreated', { name: draft.name }))
    }
    showConnDialog.value = false
    const list = await connApi.listByProject(currentId.value)
    if (created) rowMotion()
    connections.value = list
    if (created) markFresh(`connection-${created.id}`)
  } catch (e) {
    connDialogError.value = errMessage(e)
  } finally {
    connBusy.value = false
  }
}

async function openDbDsDialog() {
  closeNew()
  // at the top level the datasource goes to one's own folder: it opens, the dialog on it
  if (currentId.value == null && target.value != null) openFolder(target.value)
  dbDsError.value = ''
  try {
    // every source but mail: databases, SharePoint, SFTP, HTTP APIs, and S3 (a
    // folder of a bucket, «S3 folder»)
    // SMTP sends mail and Kafka feeds the consumers of a stream: neither is a source of a datasource here
    usableConnections.value = (await connApi.list()).filter((c) => c.db_type !== 'smtp' && c.db_type !== 'kafka')
  } catch { usableConnections.value = [] }
  showDbDsDialog.value = true
}

async function createDbDatasource(draft: DbDatasourceDraft) {
  if (!currentId.value) return
  dbDsBusy.value = true
  dbDsError.value = ''
  try {
    const ds = await dsApi.createDb(currentId.value, draft)
    toast.success(t('projectBrowser.datasourceCreated', { name: draft.name }))
    showDbDsDialog.value = false
    const fresh = await dsApi.listByProject(currentId.value)
    rowMotion()
    dsList.value = fresh
    markFresh(`datasource-${ds.id}`)
    pollIngest(ds.id, ingestToken)
  } catch (e) {
    dbDsError.value = errMessage(e)
  } finally {
    dbDsBusy.value = false
  }
}

async function createSharePointDatasource(draft: SharePointDatasourceDraft) {
  if (!currentId.value) return
  dbDsBusy.value = true
  dbDsError.value = ''
  try {
    const ds = await dsApi.createSharePoint(currentId.value, draft)
    toast.success(t('projectBrowser.datasourceCreated', { name: draft.name }))
    showDbDsDialog.value = false
    const fresh = await dsApi.listByProject(currentId.value)
    rowMotion()
    dsList.value = fresh
    markFresh(`datasource-${ds.id}`)
    pollIngest(ds.id, ingestToken)
  } catch (e) {
    dbDsError.value = errMessage(e)
  } finally {
    dbDsBusy.value = false
  }
}

async function createApiDatasource(draft: ApiDatasourceDraft) {
  if (!currentId.value) return
  dbDsBusy.value = true
  dbDsError.value = ''
  try {
    const ds = await dsApi.createApi(currentId.value, draft)
    toast.success(t('projectBrowser.datasourceCreated', { name: draft.name }))
    showDbDsDialog.value = false
    const fresh = await dsApi.listByProject(currentId.value)
    rowMotion()
    dsList.value = fresh
    markFresh(`datasource-${ds.id}`)
    pollIngest(ds.id, ingestToken)
  } catch (e) {
    dbDsError.value = errMessage(e)
  } finally {
    dbDsBusy.value = false
  }
}

async function createGsheetsDatasource(draft: GsheetsDatasourceDraft) {
  if (!currentId.value) return
  dbDsBusy.value = true
  dbDsError.value = ''
  try {
    const ds = await dsApi.createGsheets(currentId.value, draft)
    toast.success(t('projectBrowser.datasourceCreated', { name: draft.name }))
    showDbDsDialog.value = false
    const fresh = await dsApi.listByProject(currentId.value)
    rowMotion()
    dsList.value = fresh
    markFresh(`datasource-${ds.id}`)
    pollIngest(ds.id, ingestToken)
  } catch (e) {
    dbDsError.value = errMessage(e)
  } finally {
    dbDsBusy.value = false
  }
}

async function createS3Datasource(draft: S3DatasourceDraft) {
  if (!currentId.value) return
  dbDsBusy.value = true
  dbDsError.value = ''
  try {
    const ds = await dsApi.createS3(currentId.value, draft)
    toast.success(t('projectBrowser.datasourceCreated', { name: draft.name }))
    showDbDsDialog.value = false
    const fresh = await dsApi.listByProject(currentId.value)
    rowMotion()
    dsList.value = fresh
    markFresh(`datasource-${ds.id}`)
    pollIngest(ds.id, ingestToken)
  } catch (e) {
    dbDsError.value = errMessage(e)
  } finally {
    dbDsBusy.value = false
  }
}

async function createSftpDatasource(draft: SftpDatasourceDraft) {
  if (!currentId.value) return
  dbDsBusy.value = true
  dbDsError.value = ''
  try {
    const ds = await dsApi.createSftp(currentId.value, draft)
    toast.success(t('projectBrowser.datasourceCreated', { name: draft.name }))
    showDbDsDialog.value = false
    const fresh = await dsApi.listByProject(currentId.value)
    rowMotion()
    dsList.value = fresh
    markFresh(`datasource-${ds.id}`)
    pollIngest(ds.id, ingestToken)
  } catch (e) {
    dbDsError.value = errMessage(e)
  } finally {
    dbDsBusy.value = false
  }
}

// changing folder resets search and filter: they are questions about the current
// content, not lasting preferences
watch(currentId, () => { q.value = ''; kindFilter.value = null; settingsOpen.value = false })
</script>

<template>
  <div ref="exploreEl" class="explore" :class="{ picking: group.size.value, 'pick-soft': group.soft.value }">
    <!-- path + search + the single primary action -->
    <div class="bar">
      <nav class="crumbs" :aria-label="$t('projectBrowser.pathLabel')">
        <button class="crumb" :class="{ on: currentId === null }" data-drop="home" @click="openFolder(null)">
          <Home :size="14" /> {{ $t('projectBrowser.rootCrumb') }}
        </button>
        <template v-if="currentId !== null && !current && !treeLoaded">
          <ChevronRight :size="13" class="sep" />
          <span class="sk crumb-sk" aria-hidden="true" />
        </template>
        <template v-for="p in breadcrumb" :key="p.id">
          <ChevronRight :size="13" class="sep" />
          <button class="crumb" :class="{ on: p.id === currentId }" :data-drop="p.id" @click="openFolder(p.id)">{{ p.name }}</button>
        </template>
      </nav>

      <span class="searchbox">
        <Search :size="14" />
        <input ref="searchInput" v-model="q" type="text" aria-keyshortcuts="/" :placeholder="$t('projectBrowser.searchPlaceholder')" :aria-label="$t('projectBrowser.searchPlaceholder')" />
        <!-- always in place, hidden without a query: the box does not grow when typing starts -->
        <button class="x" :class="{ idle: !q }" :tabindex="q ? 0 : -1" :aria-hidden="q ? undefined : 'true'"
                :title="$t('projectBrowser.clearSearch')" :aria-label="$t('projectBrowser.clearSearch')" @click="q = ''">
          <X :size="12" />
        </button>
      </span>

      <!-- list or cards: the list is the default, the choice is kept for this person -->
      <div class="viewtoggle" role="group" :aria-label="$t('projectBrowser.viewLabel')">
        <button type="button" :class="{ on: !cards }" :aria-pressed="!cards" :title="$t('projectBrowser.viewList')" :aria-label="$t('projectBrowser.viewList')" @click="setView('list')">
          <List :size="14" />
        </button>
        <button type="button" :class="{ on: cards }" :aria-pressed="cards" :title="$t('projectBrowser.viewCards')" :aria-label="$t('projectBrowser.viewCards')" @click="setView('cards')">
          <LayoutGrid :size="14" />
        </button>
      </div>

      <button class="mini" :title="$t('projectBrowser.reloadTitle')" :aria-label="$t('projectBrowser.reloadTitle')" @click="loadProjects(); loadFolder(currentId); startBand?.load()">
        <RefreshCw :size="13" />
      </button>

      <div v-if="!treeLoaded || target !== null || isSuper" class="newwrap">
        <button ref="newBtn" class="btn-link" data-tour="explore-new" aria-keyshortcuts="n" :disabled="state === 'loading'" :aria-busy="state === 'loading'" @click="newMenuByKey = !newMenu && $event.detail === 0; newMenu = !newMenu"><Plus :size="14" /> {{ $t('projectBrowser.newButton') }}</button>
        <div v-if="newMenu" class="menu-backdrop" @click="closeNew" />
        <Transition name="pop" :css="!newMenuByKey">
        <div v-if="newMenu" ref="newPop" class="menu-pop">
          <template v-if="!engineStep">
            <!-- as the server asks: MANAGE on the parent, an administrator at the top level -->
            <template v-if="isSuper || canManage">
              <div class="menu-label">{{ $t('projectBrowser.newFolderLabel') }}</div>
              <div class="menu-row">
                <input v-model="newFolderName" type="text" :placeholder="$t('projectBrowser.namePlaceholder')" @keyup.enter="createFolder" />
                <button class="primary" :disabled="!newFolderName.trim()" @click="createFolder">{{ $t('projectBrowser.folderButton') }}</button>
              </div>
            </template>
            <template v-if="target !== null">
              <div v-if="isSuper || canManage" class="menu-sep" />
              <div v-if="currentId === null" class="menu-note">{{ $t('projectBrowser.inMyFolderLabel', { name: myFolder?.name }) }}</div>
              <div class="menu-label">{{ $t('projectBrowser.createGroup') }}</div>
              <button class="menu-item" @click="engineStep = true">
                <span class="mi-top"><Workflow :size="14" /> {{ $t('projectBrowser.newFlowButton') }}</span>
              </button>
              <button v-if="currentId !== null && target !== null && !(user?.is_observer && !user?.is_superuser)" class="menu-item" @click="pickFlowFile">
                <span class="mi-top"><Upload :size="14" /> {{ $t('flowImport.menuImport') }}</span>
              </button>
              <button class="menu-item" @click="createFlowGroup">
                <span class="mi-top"><Rows3 :size="14" /> {{ $t('projectBrowser.newFlowGroupButton') }}</span>
              </button>
              <button class="menu-item" @click="createSqlScript">
                <span class="mi-top"><DatabaseSearch :size="14" /> {{ $t('projectBrowser.newSqlScriptButton') }}</span>
              </button>
              <button class="menu-item" @click="createView">
                <span class="mi-top"><Bookmark :size="14" /> {{ $t('projectBrowser.newViewButton') }}</span>
              </button>
              <button class="menu-item" :disabled="creatingReport" :aria-busy="creatingReport" @click="createReport">
                <span class="mi-top">
                  <LoaderCircle v-if="creatingReport" :size="14" class="spin" /><FileChartColumn v-else :size="14" />
                  {{ $t('projectBrowser.newReportButton') }}
                </span>
              </button>
              <button class="menu-item" :disabled="creatingDashboard" :aria-busy="creatingDashboard" @click="createDashboard">
                <span class="mi-top">
                  <LoaderCircle v-if="creatingDashboard" :size="14" class="spin" /><LayoutDashboard v-else :size="14" />
                  {{ $t('projectBrowser.newDashboardButton') }}
                </span>
              </button>
              <button v-if="scriptingEditor.available.value" class="menu-item" @click="createScript">
                <span class="mi-top"><FileCode2 :size="14" /> {{ $t('projectBrowser.newScriptButton') }}</span>
              </button>
              <button v-else-if="scriptingEditor.state.value?.disabled_reason === 'kubernetes'" class="menu-item off"
                      aria-disabled="true" :title="$t('scripting.kubernetesOnly')" @click.prevent>
                <span class="mi-top"><FileCode2 :size="14" /> {{ $t('projectBrowser.newScriptButton') }}</span>
                <span class="sr-only">{{ $t('scripting.kubernetesOnly') }}</span>
              </button>
              <button v-if="bayesAvailable" class="menu-item" @click="createBayesModel">
                <span class="mi-top"><Dices :size="14" /> {{ $t('projectBrowser.newBayesModelButton') }}</span>
              </button>
              <button v-if="semanticPreview.on.value" class="menu-item" data-new-semantic :disabled="creatingSemantic" :aria-busy="creatingSemantic" @click="createSemanticModel">
                <span class="mi-top">
                  <LoaderCircle v-if="creatingSemantic" :size="14" class="spin" /><Cuboid v-else :size="14" />
                  {{ $t('projectBrowser.newSemanticModelButton') }}
                </span>
              </button>
              <button v-if="semanticPreview.on.value && currentId !== null && target !== null && !(user?.is_observer && !user?.is_superuser)" class="menu-item" data-import-semantic @click="pickSemanticFile">
                <span class="mi-top"><Upload :size="14" /> {{ $t('semanticImport.menuImport') }}</span>
              </button>
              <button v-if="notebooksAvailable" class="menu-item" @click="createNotebook">
                <span class="mi-top"><NotebookPen :size="14" /> {{ $t('projectBrowser.newNotebookButton') }}</span>
              </button>
              <button v-else-if="scriptingEditor.state.value?.disabled_reason === 'kubernetes'" class="menu-item off"
                      aria-disabled="true" :title="$t('scripting.kubernetesOnly')" @click.prevent>
                <span class="mi-top"><NotebookPen :size="14" /> {{ $t('projectBrowser.newNotebookButton') }}</span>
                <span class="sr-only">{{ $t('scripting.kubernetesOnly') }}</span>
              </button>
              <button v-if="dataApiHere" class="menu-item" @click="createDataApi">
                <span class="mi-top"><Braces :size="14" /> {{ $t('projectBrowser.newDataApiButton') }}</span>
              </button>
              <button class="menu-item" @click="createStreamConsumer">
                <span class="mi-top"><RadioReceiver :size="14" /> {{ $t('projectBrowser.newStreamConsumerButton') }}</span>
              </button>
              <div class="menu-sep" />
              <div class="menu-label">{{ $t('projectBrowser.importGroup') }}</div>
              <button class="menu-item" @click="openDbDsDialog">
                <span class="mi-top"><Database :size="14" /> {{ $t('projectBrowser.fromDatabaseButton') }}</span>
              </button>
              <button v-if="canConnect" class="menu-item" @click="openConnDialog(null)">
                <span class="mi-top"><Plug :size="14" /> {{ $t('projectBrowser.newConnectionButton') }}</span>
              </button>
            </template>
          </template>

          <template v-else>
            <div class="menu-label">{{ $t('projectBrowser.engineMenuLabel') }}</div>
            <button v-for="e in engines" :key="e.id" class="menu-item" :disabled="!e.available" @click="createFlowWith(e.id)">
              <span class="mi-top">
                {{ e.label }}
                <span v-if="e.id === preferredEngine && e.available" class="pref">{{ $t('projectBrowser.preferredTag') }}</span>
                <span v-if="!e.available" class="soon">
                  {{ $t(e.disabled_by_admin ? 'projectBrowser.notAllowedTag' : (e.optional ? 'projectBrowser.notConfiguredTag' : 'projectBrowser.comingSoonTag')) }}
                </span>
              </span>
              <span class="mi-desc">{{ engineDescription(e, $t, $te) }}</span>
            </button>
          </template>
        </div>
        </Transition>
      </div>

      <button
        v-if="canManage"
        class="mini"
        :class="{ activebtn: settingsOpen }"
        :title="$t('projectBrowser.folderSettingsTitle')"
        :aria-label="$t('projectBrowser.folderSettingsTitle')"
        @click="settingsOpen = !settingsOpen"
      ><Settings2 :size="13" /></button>
    </div>

    <p v-if="error" class="err">{{ error }}</p>

    <!-- the top level is where one lands: what one changed last and what failed, above the folders -->
    <ExploreStart v-if="currentId === null" ref="startBand" :projects="projects" :user-id="user?.id ?? null" />

    <!-- the folder's content: one sheet, rounded as the list tables of the other pages, with a ground of its
         own whatever the page behind it is -->
    <section ref="sheet" v-intent="{ items: '[data-key]', run: folderAhead }" class="sheet" data-drop="here" data-tour="explore-sheet" data-fin="box" :aria-label="current?.name ?? $t('projectBrowser.rootCrumb')">
      <!-- kind filter: the numbers say what is inside, before looking. The sheet's heading -->
      <div v-if="state !== 'loading' && segments.length > 1" v-roving.main.slide class="segs" data-tour="explore-filter" data-fin="head" role="radiogroup" :aria-label="$t('exploreKeys.kindFilter')">
        <button class="seg" role="radio" :aria-checked="kindFilter === null" :class="{ on: kindFilter === null }" @click="kindFilter = null">
          {{ $t('projectBrowser.allSegment') }} <span class="n">{{ matching.length }}</span>
        </button>
        <button
          v-for="s in segments"
          :key="s.kind"
          class="seg"
          role="radio"
          :aria-checked="kindFilter === s.kind"
          :class="{ on: kindFilter === s.kind }"
          @click="kindFilter = kindFilter === s.kind ? null : s.kind"
        >
          {{ $t(`projectBrowser.kind_${s.kind}`) }} <span class="n">{{ s.n }}</span>
        </button>
      </div>

      <SkeletonRows v-if="state === 'loading'" :rows="6" />

      <div v-else-if="state === 'empty'" class="emptybox">
        <p class="muted">{{ currentId === null ? $t('projectBrowser.emptyRoot') : $t('projectBrowser.emptyFolder') }}</p>
        <!-- what can be made here, by whoever may: the same rights as the New menu -->
        <div class="empty-acts">
          <!-- an observer reads only; an administrator is one by definition too, and may create -->
          <template v-if="currentId !== null && target !== null && !(user?.is_observer && !user?.is_superuser)">
            <button @click="newFlowHere"><Workflow :size="14" /> {{ $t('projectBrowser.newFlowButton') }}</button>
            <button @click="pickFlowFile"><Upload :size="14" /> {{ $t('flowImport.menuImport') }}</button>
            <button v-if="semanticPreview.on.value" data-import-semantic @click="pickSemanticFile"><Upload :size="14" /> {{ $t('semanticImport.menuImport') }}</button>
            <button @click="openDbDsDialog"><Database :size="14" /> {{ $t('projectBrowser.fromDatabaseButton') }}</button>
            <button @click="createView"><Bookmark :size="14" /> {{ $t('projectBrowser.newViewButton') }}</button>
          </template>
          <button v-if="isSuper || canManage" @click="newFolderHere"><FolderPlus :size="14" /> {{ $t('projectBrowser.newFolderButton') }}</button>
        </div>
      </div>
      <!-- the filter looks in this folder only: the way on, to every folder, with the same words -->
      <button v-else-if="state === 'nomatch'" class="everywhere solo" @click="searchEverywhere(q)">
        <Search :size="14" /> {{ $t('projectBrowser.searchEverywhere', { q: q.trim() }) }} <ArrowRight :size="14" />
      </button>

      <ExploreCards
        :pinned="(r: Row) => homeFavs.has(r.kind, r.id)"
        :just-pinned="justPinned"
        v-else-if="cards"
        ref="cardsEl"
        v-model:draft="renameDraft"
        :rows="visibleRows"
        :icons="KIND_ICON"
        :active-key="activeKey"
        :fresh-key="freshKey"
        :renaming="renaming"
        :moving="moving"
        :menu-key="rowMenu?.key ?? null"
        :duplicating="duplicating"
        :detail-key="detailKey"
        :peeked-key="peek.key.value"
        :doomed="doomed"
        :picked="group.keys.value"
        :pickable="group.pickable"
        @pick="pickRow"
        @peek="(r: CardRow, detail: number) => { activeKey = `${r.kind}-${r.id}`; peek.toggle(`${r.kind}-${r.id}`, detail === 0) }"
        :expanded-flow-id="expandedFlowId"
        :user-id="user?.id ?? null"
        :facts="rowFacts"
        :openable="openable"
        :refresh-busy="ingestBusy"
        :personal-label="(r: CardRow) => personalLabel(r.raw)"
        @focusin="onRowsFocus"
        @rowclick="rowClick"
        @context="onRowContext"
        @open-folder="(r: CardRow, detail: number) => openFolder(r.id, detail === 0 ? 'first' : null)"
        @open-connection="(r: CardRow) => openConnDialog(r.raw)"
        @ds-click="onDsLinkClick"
        @more="onMoreClick"
        @history="(e: MouseEvent, r: CardRow) => { runsByKey = e.detail === 0; toggleRuns(r.raw) }"
        @refresh="(r: CardRow) => refreshDatasource(r.raw)"
        @commit-rename="commitRename"
        @cancel-rename="cancelRename"
      >
        <template #move="{ row }">
          <Select
            class="movesel"
            :model-value="null"
            :options="moveTargets(row as Row)"
            searchable
            auto-open
            :placeholder="$t('projectBrowser.moveToPlaceholder')"
            @update:model-value="(v: any) => moveRow(row as Row, v)"
            @close="endMove(row as Row)"
          />
        </template>
        <template #runs>
          <p v-if="runsLoading" class="muted runmeta">
            <LoaderCircle :size="13" class="spin" /> {{ $t('projectBrowser.loadingHistory') }}
          </p>
          <p v-else-if="!flowRuns.length" class="muted runmeta">{{ $t('projectBrowser.noRunsForFlow') }}</p>
          <ul v-else class="runlist">
            <li v-for="run in flowRuns" :key="run.id" class="runitem">
              <CheckCircle2 v-if="run.status === 'SUCCESS'" :size="14" class="rok" />
              <XCircle v-else-if="run.status === 'FAILURE'" :size="14" class="rko" />
              <LoaderCircle v-else :size="14" class="spin rwip" />
              <span class="rwhen">{{ fmtDate(run.started_at) }}</span>
              <span class="muted">{{ fmtDuration(run) }}</span>
              <span v-if="run.rows_written != null" class="muted">{{ $t('projectBrowser.rowsCount', { n: fmtx.count(run.rows_written) }) }}</span>
              <span v-if="run.publish_name" class="rpub"><Database :size="12" /> {{ run.publish_name }}</span>
              <span v-if="run.error" class="rerr" :title="knownError(run.error, t)">{{ knownError(run.error, t).slice(0, 80) }}</span>
            </li>
          </ul>
        </template>
      </ExploreCards>

      <table v-else class="rows" @focusin="onRowsFocus">
        <!-- rows fade in and out only when created, duplicated or deleted here (animateRows):
             never when the folder, the filter or a segment changes the list -->
        <TransitionGroup tag="tbody" name="row" :css="animateRows" @after-leave="closeUp">
          <template v-for="r in visibleRows" :key="`${r.kind}-${r.id}`">
            <tr
              :data-key="rowKey(r)"
              tabindex="-1"
              :class="{ folderrow: r.kind === 'folder', 'k-semantic': r.kind === 'semantic', openable: openable(r), blocked: !!r.locked, active: activeKey === rowKey(r), peeked: peek.key.value === rowKey(r), fresh: freshKey === rowKey(r), doomed: doomed.has(rowKey(r)), picked: group.has(rowKey(r)), pickable: group.pickable(r) }"
              :title="r.locked || undefined"
              :aria-disabled="r.locked ? 'true' : undefined"
              @click="rowClick($event, r)"
              @auxclick="rowClick($event, r)"
              @contextmenu="onRowContext($event, r)"
            >
              <td class="rname">
                <PickBox v-if="renaming !== rowKey(r) && group.pickable(r)" :on="group.has(rowKey(r))" :name="r.name" @pick="(range) => pickRow(r, range)" />
                <span v-if="renaming === rowKey(r)" class="asname renaming">
                  <component :is="KIND_ICON[r.kind]" :size="15" class="kicon" />
                  <input
                    v-model="renameDraft"
                    class="rename-input"
                    maxlength="200"
                    :aria-label="$t('projectBrowser.renameLabel', { name: r.name })"
                    @keydown.enter.prevent="commitRename(r)"
                    @keydown.esc.prevent="cancelRename"
                    @blur="commitRename(r, true)"
                  />
                </span>
                <button v-else-if="r.kind === 'folder'" class="asname" @click="openFolder(r.id, $event.detail === 0 ? 'first' : null)">
                  <FolderKey v-if="r.raw.personal_of != null" :size="15" class="kicon" />
                  <component :is="KIND_ICON[r.kind]" v-else :size="15" class="kicon" /> {{ r.name }}
                </button>
                <button v-else-if="r.kind === 'connection'" class="asname" @click="openConnDialog(r.raw)">
                  <ConnIcon :type="r.raw.db_type" :size="15" class="kicon" /> {{ r.name }}
                </button>
                <a v-else-if="r.kind === 'datasource'" :href="r.to" class="asname" @click="onDsLinkClick($event, r)">
                  <component :is="KIND_ICON[r.kind]" :size="15" class="kicon" /> {{ r.name }}
                </a>
                <NuxtLink v-else-if="r.to" :to="r.to" class="asname">
                  <component :is="KIND_ICON[r.kind]" :size="15" class="kicon" /> {{ r.name }}
                </NuxtLink>
                <span v-else class="asname plain">
                  <component :is="KIND_ICON[r.kind]" :size="15" class="kicon" /> {{ r.name }}
                  <Lock v-if="r.locked" :size="12" class="lock" :aria-label="$t('projectBrowser.lockedFlow')" />
                </span>
                <span v-if="r.kind === 'folder' && r.raw.personal_of != null" class="tag"
                      :class="{ mine: r.raw.personal_of === user?.id }" :title="personalLabel(r.raw)">
                  {{ r.raw.personal_of === user?.id ? $t('projectBrowser.myFolderTag') : $t('projectBrowser.personalTag') }}
                </span>
                <Star v-if="homeFavs.has(r.kind, r.id)" :size="12" class="pinstar" :class="{ pop: justPinned === rowKey(r) }" role="img" :aria-label="$t('optimistic.pinnedMark')" />
                <span v-if="r.kind === 'datasource' && r.raw.kind === 'database'" class="tag">db</span>
                <span v-if="r.kind === 'flow' && r.raw.published_version === null" class="tag pub-tag" :title="$t('flowPublish.neverTitle')">{{ $t('flowPublish.neverShort') }}</span>
                <span v-else-if="r.kind === 'flow' && r.raw.has_unpublished_changes" class="tag pub-tag changes" :title="$t('flowPublish.unpublishedTitle')">{{ $t('flowPublish.unpublishedShort') }}</span>
                <span v-if="r.kind === 'flow' && r.raw.git_managed" class="tag git-tag" data-testid="git-tag" :title="$t('projectBrowser.fromGitTitle')"><GitBranch :size="11" aria-hidden="true" /> {{ $t('projectBrowser.fromGit') }}</span>
                <ContractBadge v-if="r.kind === 'datasource'" :contract="r.raw.contract" :size="15" />
                <button
                  v-if="!r.locked && renaming !== rowKey(r)" type="button" class="mini peek-eye" :aria-pressed="peek.key.value === rowKey(r)"
                  :aria-label="$t('peek.lookAt', { name: r.name })" :title="`${$t('peek.look')} (${$t('peek.space')})`"
                  @click="activeKey = rowKey(r); peek.toggle(rowKey(r), $event.detail === 0)"
                ><Eye :size="13" /></button>
                <!-- on a phone the meta's column is gone: the meta goes under the name -->
                <span v-if="r.meta || r.progressRun" class="rmeta-sub muted">
                  <RunProgressText v-if="r.progressRun" :run="r.progressRun" :sr-label="r.meta" />
                  <template v-else>{{ r.meta }}</template>
                </span>
              </td>
              <td class="rmeta muted">
                <span class="rmeta-text" :title="r.progressRun ? undefined : r.meta">
                  <RunProgressText v-if="r.progressRun" :run="r.progressRun" :sr-label="r.meta" />
                  <template v-else>{{ r.meta }}</template>
                </span>
              </td>
              <td v-if="r.locked" class="racts" />
              <td v-else class="racts">
                <Select
                  v-if="moving === rowKey(r)"
                  class="movesel"
                  :model-value="null"
                  :options="moveTargets(r)"
                  searchable
                  auto-open
                  :placeholder="$t('projectBrowser.moveToPlaceholder')"
                  @update:model-value="(v: any) => moveRow(r, v)"
                  @close="endMove(r)"
                />
                <template v-else>
                  <!-- the kind's main command stays in the row; the others are in «⋯» -->
                  <button
                    v-if="primaryAction(rowFacts(r)) === 'history'"
                    class="mini rprimary"
                    :class="{ activebtn: expandedFlowId === r.id }"
                    :title="$t('projectBrowser.runHistoryTitle')"
                    :aria-label="$t('projectBrowser.runHistoryTitle')"
                    :aria-expanded="expandedFlowId === r.id"
                    @click="runsByKey = $event.detail === 0; toggleRuns(r.raw)"
                  ><History :size="13" /></button>
                  <button
                    v-else-if="primaryAction(rowFacts(r)) === 'refresh'"
                    class="mini rprimary"
                    :title="$t('projectBrowser.refreshSnapshotTitle')"
                    :aria-label="$t('projectBrowser.refreshSnapshotTitle')"
                    :disabled="ingestBusy(r)"
                    @click="refreshDatasource(r.raw)"
                  ><RefreshCw :size="13" /></button>
                  <button
                    class="mini rmore"
                    :data-more="rowKey(r)"
                    :class="{ activebtn: rowMenu?.key === rowKey(r) }"
                    :title="$t('projectBrowser.moreActions')"
                    :aria-label="$t('projectBrowser.moreActionsFor', { name: r.name })"
                    aria-haspopup="menu"
                    :aria-expanded="rowMenu?.key === rowKey(r)"
                    :aria-busy="duplicating === rowKey(r)"
                    @click="onMoreClick($event, r)"
                  >
                    <LoaderCircle v-if="duplicating === rowKey(r)" :size="13" class="spin" />
                    <Ellipsis v-else :size="14" />
                  </button>
                </template>
              </td>
            </tr>

            <tr v-if="r.kind === 'flow' && expandedFlowId === r.id" class="runsrow" :class="{ arrive: !runsByKey }">
              <td colspan="3">
                <p v-if="runsLoading" class="muted runmeta">
                  <LoaderCircle :size="13" class="spin" /> {{ $t('projectBrowser.loadingHistory') }}
                </p>
                <p v-else-if="!flowRuns.length" class="muted runmeta">{{ $t('projectBrowser.noRunsForFlow') }}</p>
                <ul v-else class="runlist">
                  <li v-for="run in flowRuns" :key="run.id" class="runitem">
                    <CheckCircle2 v-if="run.status === 'SUCCESS'" :size="14" class="rok" />
                    <XCircle v-else-if="run.status === 'FAILURE'" :size="14" class="rko" />
                    <LoaderCircle v-else :size="14" class="spin rwip" />
                    <span class="rwhen">{{ fmtDate(run.started_at) }}</span>
                    <span class="muted">{{ fmtDuration(run) }}</span>
                    <span v-if="run.rows_written != null" class="muted">{{ $t('projectBrowser.rowsCount', { n: fmtx.count(run.rows_written) }) }}</span>
                    <span v-if="run.publish_name" class="rpub"><Database :size="12" /> {{ run.publish_name }}</span>
                    <span v-if="run.error" class="rerr" :title="knownError(run.error, t)">{{ knownError(run.error, t).slice(0, 80) }}</span>
                  </li>
                </ul>
              </td>
            </tr>
          </template>
        </TransitionGroup>
      </table>
      <button v-if="state === 'rows' && q.trim()" class="everywhere" @click="searchEverywhere(q)">
        <Search :size="14" /> {{ $t('projectBrowser.searchEverywhere', { q: q.trim() }) }} <ArrowRight :size="14" />
      </button>
      <!-- what was deleted in this folder and can still be restored: administrators and observers only -->
      <TrashList v-if="seesTrash && state !== 'loading'" :folder="currentId" :can-write="isSuper" :version="trashVersion" @restored="trashRestored" />
    </section>

    <SelectionBar :count="group.size.value" :busy="group.checking.value" @clear="group.letGo()">
      <Select
        v-if="group.choosing.value" class="movesel" :model-value="null" :options="group.targets.value" searchable auto-open
        :placeholder="$t('projectBrowser.moveToPlaceholder')" @update:model-value="(v: any) => moveGroupTo(v)" @close="endGroupMove"
      />
      <button v-else :aria-disabled="!!group.blocked.value.move || undefined" :class="{ off: group.blocked.value.move }" :title="group.blocked.value.move || undefined" @click="openGroupMove"><FolderInput :size="14" /> {{ $t('rowPick.move') }}</button>
      <button class="danger" :aria-disabled="!!group.blocked.value.delete || undefined" :class="{ off: group.blocked.value.delete }" :title="group.blocked.value.delete || undefined" @click="removeGroup"><Trash2 :size="14" /> {{ $t('projectBrowser.deleteTitle') }}</button>
    </SelectionBar>
    <GroupDelete :ask="group.ask.value" :icons="KIND_ICON" :deps-say="depsSay" :trash-days="trashDays ?? 0" @cancel="group.cancel" @confirm="group.confirm" />

    <PeekPanel :item="peek.item.value" :by-key="peek.byKey.value" :running="peekRunning" @close="peek.close" @open="openFromPeek" @run="runFromPeek" />

    <RowDrag
      :root="exploreEl"
      :here="currentId"
      :count="visibleRows.length"
      :pick="pickDrag"
      :folder-name="folderName"
      @drop="dropDrag"
      @hand="group.carry"
      @open="openFolder"
      @ahead="(id: number) => readAhead(folderKey(id), () => readFolder(id))"
    />

    <RowMenu
      :open="!!rowMenu"
      :x="rowMenu?.x ?? 0"
      :y="rowMenu?.y ?? 0"
      :align="rowMenu?.align"
      :by-key="rowMenu?.byKey"
      :items="rowMenuItems"
      :label="rowMenu ? $t('projectBrowser.moreActionsFor', { name: rowMenu.row.name }) : undefined"
      @select="(id) => rowMenu && runAction(id, rowMenu.row)"
      @close="rowMenu = null"
    />

    <Modal :open="!!delAsk" :title="trashDays > 0 ? $t('trash.deleteTitle') : $t('projectBrowser.deleteDialogTitle')" :width="460" @close="delAsk?.busy || (delAsk = null)">
      <template v-if="delAsk">
        <p class="del-what">
          <component :is="KIND_ICON[delAsk.row.kind]" :size="15" class="kicon" />
          <!-- a datasource's sentence says its file is removed: with the trash, not before its days end -->
          {{ $t(trashDays > 0 && delAsk.row.kind === 'datasource' ? 'trash.confirmDatasource' : CONFIRM_KEY[delAsk.row.kind], { name: delAsk.row.name }) }}
        </p>
        <p class="del-deps" :class="{ used: depsUsed }" aria-live="polite">
          <LoaderCircle v-if="delAsk.deps === 'loading'" :size="13" class="spin" />
          {{ depsText }}
        </p>
        <!-- the graph does not see the reports, dashboards and views reading a datasource -->
        <p v-if="delAsk.row.kind === 'datasource' && typeof delAsk.deps === 'object'" class="muted del-final">{{ $t('projectBrowser.depsNotCounted') }}</p>
        <!-- with the trash on, a deletion can be taken back by an administrator for some days -->
        <p class="muted del-final">{{ trashDays > 0 ? $t('trash.deleteNote', { n: trashDays }, trashDays) : $t('projectBrowser.deleteCannotUndo') }}</p>
      </template>
      <template #footer>
        <span class="grow" />
        <button ref="delCancel" :disabled="delAsk?.busy" @click="delAsk = null">{{ $t('projectBrowser.cancelButton') }}</button>
        <button class="danger-solid" :disabled="delAsk?.busy" :aria-busy="delAsk?.busy" @click="confirmDelete">
          <LoaderCircle v-if="delAsk?.busy" :size="13" class="spin" /><Trash2 v-else :size="13" />
          {{ $t('projectBrowser.deleteTitle') }}
        </button>
      </template>
    </Modal>

    <!-- The folder's administration: outside the data's scrolling -->
    <Transition name="veil">
      <div v-if="settingsOpen && canManage && current" class="drawer-backdrop" @click="settingsOpen = false" />
    </Transition>
    <Transition name="drawer">
      <aside v-if="settingsOpen && canManage && current" ref="drawerEl" v-label-fields class="drawer" role="dialog" aria-modal="true" tabindex="-1" :aria-label="$t('projectBrowser.folderSettingsTitle')">
        <div class="drawer-head">
          <span class="dtitle"><Settings2 :size="15" /> {{ current.name }}</span>
          <button class="mini" :aria-label="$t('projectBrowser.closeDrawer')" @click="settingsOpen = false"><X :size="14" /></button>
        </div>

        <label class="dlabel">{{ $t('projectBrowser.permissionsLabel') }}</label>
        <table class="perm">
          <tbody>
            <tr v-for="p in permissions" :key="p.id">
              <td class="subject">
                <UsersIcon v-if="p.group_id != null" :size="14" />
                <UserIcon v-else :size="14" />
                {{ p.group_id != null ? groupName(p.group_id) : userLabel(p.user_id) }}
              </td>
              <td><span class="cap">{{ p.capability }}</span></td>
              <td class="right">
                <button v-if="!(personalFixed(current) && p.user_id === current.personal_of && p.capability === 'edit')"
                        class="mini danger" :aria-label="$t('projectBrowser.revokeTitle')" @click="revoke(p)"><X :size="13" /></button>
              </td>
            </tr>
            <tr v-if="!permissions.length"><td colspan="3" class="muted">{{ $t('projectBrowser.noExplicitPermissions') }}</td></tr>
          </tbody>
        </table>

        <div class="grant">
          <Select
            v-model="grantSubjectType"
            :options="isSuper ? [{ value: 'group', label: $t('projectBrowser.groupOption') }, { value: 'user', label: $t('projectBrowser.userOption') }] : [{ value: 'group', label: $t('projectBrowser.groupOption') }]"
          />
          <Select
            v-if="grantSubjectType === 'group'"
            v-model="grantGroupId"
            :options="groups.map((g) => ({ value: g.id, label: g.name }))"
            :placeholder="$t('projectBrowser.groupPlaceholder')"
          />
          <Select
            v-else
            v-model="grantUserId"
            :options="users.map((u) => ({ value: u.id, label: u.email }))"
            :placeholder="$t('projectBrowser.userPlaceholder')"
          />
          <Select v-model="grantCapability" :options="[...CAPABILITIES]" />
          <button class="primary" @click="grant">{{ $t('projectBrowser.grantButton') }}</button>
        </div>

        <p v-if="personalFixed(current)" class="muted personal-note">{{ $t('projectBrowser.personalFolderNote') }}</p>
        <div v-else class="dangerzone">
          <button class="danger" @click="deleteCurrentFolder">
            <Trash2 :size="14" /> {{ $t('projectBrowser.deleteFolderButton') }}
          </button>
        </div>
      </aside>
    </Transition>

    <ConnectionDialog
      :open="showConnDialog"
      :project-id="currentId ?? 0"
      :existing="editingConn"
      :error="connDialogError"
      :busy="connBusy"
      @confirm="saveConnection"
      @cancel="showConnDialog = false"
    />
    <DatasourcePanel
      :ds="dsOpen"
      :engine="defaultEngine(engines)"
      :viewer-href="dsOpen ? `/viewer?ds=${dsOpen.id}` : ''"
      @close="dsOpen = null"
      @contract="(d) => { dsOpen = null; contractFor = d }"
      @new-flow="newFlowFrom"
    />
    <input ref="importInput" type="file" accept=".json,application/json" class="sr-only-file" hidden @change="onFlowFilePicked" />
    <FlowImportDialog
      v-if="importing"
      :plan="importing.plan"
      :file="importing.file"
      :file-name="importing.fileName"
      :project-id="importing.projectId"
      @close="importing = null"
      @imported="(id: number) => { importing = null; navigateTo(`/editor?flow=${id}`) }"
    />
    <input ref="semanticInput" type="file" accept=".json,application/json" class="sr-only-file" hidden @change="onSemanticFilePicked" />
    <SemanticImportDialog
      v-if="importingSemantic"
      :plan="importingSemantic.plan"
      :file="importingSemantic.file"
      :file-name="importingSemantic.fileName"
      :project-id="importingSemantic.projectId"
      @close="importingSemantic = null"
      @imported="(id: number) => { importingSemantic = null; navigateTo(`/semantic-models/${id}`) }"
    />
    <ContractDialog :open="contractFor !== null" :datasource="contractFor" @close="contractFor = null" @changed="loadFolder(currentId)" />
    <DbDatasourceDialog
      :open="showDbDsDialog"
      :connections="usableConnections"
      :error="dbDsError"
      :busy="dbDsBusy"
      @confirm="createDbDatasource"
      @confirm-sharepoint="createSharePointDatasource"
      @confirm-sftp="createSftpDatasource"
      @confirm-s3="createS3Datasource"
      @confirm-api="createApiDatasource"
      @confirm-gsheets="createGsheetsDatasource"
      @cancel="showDbDsDialog = false"
    />
  </div>
</template>

<style scoped>
.menu-item.off { opacity: .45; cursor: not-allowed; }
.menu-item.off:hover { background: transparent; }
.menu-note { font-size: 11.5px; color: var(--muted); padding: 6px 8px 2px; }
.explore { display: flex; flex-direction: column; min-height: 0; }

/* ── bar: path, search, action ─────────────────────────────────────── */
.bar { display: flex; align-items: center; gap: 10px; margin-bottom: 12px; }
.crumbs { display: flex; align-items: center; gap: 2px; min-width: 0; flex: 1; overflow: hidden; }
.crumb {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 4px 8px;
  border: none;
  background: none;
  color: var(--muted);
  font-size: 13.5px;
  border-radius: 7px;
  white-space: nowrap;
}
.crumb:hover { background: var(--panel-2); color: var(--text); box-shadow: none; }
.crumb.on { color: var(--text); font-weight: 600; }
.sep { color: var(--muted); flex-shrink: 0; }
.searchbox {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  height: 32px;
  box-sizing: border-box;
  padding: 0 4px 0 9px;
  border: 1px solid var(--control-border);
  border-radius: var(--radius-control);
  background: var(--panel-2);
  color: var(--muted);
  flex-shrink: 0;
  transition: border-color var(--dur-2), box-shadow var(--dur-2);
}
/* one ring, the box's: the field inside drops the global input halo */
.searchbox:focus-within {
  border-color: var(--accent);
  box-shadow: 0 0 0 3px color-mix(in srgb, var(--accent) 18%, transparent);
}
.searchbox input,
.searchbox input:focus { border: none; background: transparent; outline: none; box-shadow: none; color: var(--text); width: 190px; font-size: 13px; padding: 0; }
.searchbox .x { display: grid; place-items: center; width: 22px; height: 22px; padding: 0; min-height: 0; border: none; background: none; color: var(--muted); }
.searchbox .x:hover { color: var(--text); background: var(--panel); box-shadow: none; }
.searchbox .x.idle { visibility: hidden; }
/* the bar's controls share one height */
.bar > button.mini { height: 32px; min-width: 32px; justify-content: center; }
/* list or cards: two segments of one control */
.viewtoggle { display: inline-flex; flex-shrink: 0; height: 32px; box-sizing: border-box; border: 1px solid var(--control-border); border-radius: var(--radius-control); overflow: hidden; background: var(--panel-2); }
.viewtoggle button { display: grid; place-items: center; width: 32px; min-height: 0; padding: 0; border: none; border-radius: 0; background: transparent; color: var(--muted); }
.viewtoggle button + button { border-left: 1px solid var(--control-border); }
.viewtoggle button:hover { color: var(--text); box-shadow: none; }
.viewtoggle button.on { background: var(--tint-accent); color: var(--accent); }
.viewtoggle button:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
.newwrap { position: relative; flex-shrink: 0; }
/* `.btn-link` lives in assets/listpage.css, which is NOT imported here: with scoped
   styles that rule does not arrive, and without this the button would fall on the base
   `button` rule losing the accent fill, that is the visual weight of the page's only
   primary action. Values copied from listpage.css so that Explore's `New` is identical
   to the Flows and Datasources ones. */
.btn-link:disabled { opacity: 0.6; cursor: progress; }
.crumb-sk { display: inline-block; width: 120px; height: 14px; border-radius: var(--radius-small); }
.btn-link {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 32px;
  box-sizing: border-box;
  padding: 0 14px;
  border-radius: var(--radius-control);
  text-decoration: none;
  background: var(--grad-accent);
  color: var(--on-accent);
  font-size: 13px;
  font-weight: 500;
  white-space: nowrap;
}
.menu-backdrop { position: fixed; inset: 0; z-index: 40; }
.menu-pop {
  position: absolute;
  right: 0;
  top: calc(100% + 6px);
  z-index: 41;
  min-width: 280px;
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  box-shadow: var(--shadow-2);
  padding: 6px;
}
.menu-label { font-size: 11px; text-transform: uppercase; letter-spacing: 0.04em; color: var(--muted); padding: 6px 8px 4px; }
.menu-row { display: flex; gap: 6px; padding: 0 6px 6px; }
.menu-row input { flex: 1; min-width: 0; }
.menu-sep { height: 1px; background: var(--border-soft); margin: 4px 6px; }
.menu-item {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 2px;
  width: 100%;
  text-align: left;
  padding: 8px 9px;
  border: none;
  background: transparent;
  border-radius: 7px;
}
.menu-item:hover:not(:disabled) { background: var(--panel-2); box-shadow: none; }
.menu-item:disabled { opacity: 0.55; }
.mi-top { display: inline-flex; align-items: center; gap: 7px; font-weight: 600; font-size: 13px; color: var(--text); }
.mi-desc { font-size: 11.5px; color: var(--muted); line-height: 1.35; }
.pref, .soon { font-size: 10px; text-transform: uppercase; letter-spacing: 0.04em; color: var(--muted); }

/* ── the sheet: the folder's content on one surface ────────────────────── */
/* As the list tables of Flows and Datasources: a panel with its border and the containers' radius. The list was
   laid straight on the page, which a finish (assets/finishes.css) could only back with a square slab. */
.sheet {
  --pad: 6px;
  display: flex;
  flex-direction: column;
  padding: var(--pad);
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  box-shadow: var(--shadow-1);
}
.sheet :deep(.skrows) { padding: 10px 8px; }

/* ── kind filter: the sheet's heading ──────────────────────────────────── */
.segs {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
  margin: calc(-1 * var(--pad)) calc(-1 * var(--pad)) var(--pad);
  padding: 9px 10px;
  border-bottom: 1px solid var(--border-soft);
  /* inside the sheet's curve: it has a ground of its own under a finish */
  border-radius: max(0px, calc(var(--radius) - 1px)) max(0px, calc(var(--radius) - 1px)) 0 0;
}
.seg {
  padding: 4px 11px;
  font-size: 12.5px;
  color: var(--muted);
  background: transparent;
  border: 1px solid var(--border);
  border-radius: 999px;
}
.seg:hover { color: var(--text); box-shadow: none; }
.seg.on { color: var(--text); background: var(--tint-accent); border-color: var(--accent); }
.seg .n { font-variant-numeric: tabular-nums; opacity: 0.75; margin-left: 4px; }

/* ── single list ───────────────────────────────────────────────────────── */
/* no line under EVERY row: the hover separates, not a grid of hairlines */
/* `separate` and not `collapse`: with collapsed cells the rounded corners are not drawn,
   and the clickable row must read as a button */
table.rows { width: 100%; border-collapse: separate; border-spacing: 0; font-size: 13px; }
table.rows td { padding: 7px 8px; transition: background 0.12s; }
table.rows tr:hover td { background: var(--row-hover); }
/* never rounder than the sheet they are in */
table.rows tr > td:first-child { border-radius: min(8px, var(--radius)) 0 0 min(8px, var(--radius)); }
table.rows tr > td:last-child { border-radius: 0 min(8px, var(--radius)) min(8px, var(--radius)) 0; }
/* the row that opens something: taken whole, it answers the click and the focus */
table.rows tr.openable { cursor: pointer; }
.pub-tag.changes { color: var(--warning); border-color: var(--warning); }
.git-tag { display: inline-flex; align-items: center; gap: 3px; }
table.rows tr.blocked { opacity: 0.45; cursor: not-allowed; }
table.rows tr.blocked:hover td { background: none; }
.lock { margin-left: 6px; vertical-align: -1px; color: var(--muted); }
table.rows tr.openable:hover td,
table.rows tr.openable:has(.asname:focus-visible) td { background: var(--tint-accent); }
/* the row the keyboard is on (a row without a link takes the focus itself) */
table.rows tr:focus-visible { outline: none; }
table.rows tr:focus-visible td { background: var(--tint-accent); }
table.rows tr.openable:hover .asname,
table.rows tr.openable:has(.asname:focus-visible) .asname { color: var(--accent); }
table.rows tr.openable:active td { background: color-mix(in srgb, var(--accent) 18%, transparent); }
/* the controls inside the row keep their pointer */
table.rows tr.openable .racts { cursor: default; }
tr.folderrow .kicon { color: var(--accent-2); }
/* a semantic model has a colour of its own: the cube is violet, as nothing else in the list is */
tr.k-semantic .kicon { color: var(--violet); }
.kicon { color: var(--muted); flex-shrink: 0; }
.rname { width: 45%; }
.rname :deep(.contract-badge) { margin-left: 5px; }
.asname {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  color: var(--text);
  text-decoration: underline transparent 1px; text-underline-offset: 3px; /* drawn in on hover (main.css, HOVER LANGUAGE) */
  border: none;
  background: none;
  padding: 0;
  font-size: 13px;
}
.asname:hover:not(.plain) { color: var(--accent); box-shadow: none; }
@media (hover: hover) and (pointer: fine) {
  /* the name's underline comes in with the accent (HOVER LANGUAGE in main.css) */
  .asname:hover:not(.plain),
  table.rows tr.openable:hover .asname:not(.plain) { text-decoration-color: color-mix(in srgb, currentColor 55%, transparent); }
}
.asname.plain { cursor: default; }
.asname.renaming { width: min(100%, 440px); }
.rename-input {
  flex: 1;
  min-width: 0;
  max-width: 420px;
  font: inherit;
  color: var(--text);
  background: var(--panel);
  border: 1px solid var(--accent);
  border-radius: var(--radius-small);
  padding: 3px 8px;
  outline: none;
  box-shadow: 0 0 0 3px var(--tint-accent);
}
.rmeta { font-size: 12px; white-space: nowrap; width: 55%; max-width: 0; }
/* a long description must not widen the table to push the actions off screen (between
   721 and ~1170px it happened). `max-width: 0` with a share of the width: the cell takes
   the room the name and the actions leave, and cuts only what does not fit (whole in the
   tooltip) — before, a fixed 36ch cut it on wide screens too */
.rmeta-text { display: block; overflow: hidden; text-overflow: ellipsis; }
.rmeta-sub { display: none; }
/* a real table cell (it was a flex box): its hover and focus background fills the row's
   whole height, also when the name takes two lines on a phone */
.racts { text-align: right; white-space: nowrap; vertical-align: middle; width: 1%; }
.racts > * + * { margin-left: 4px; }
.racts .movesel { display: inline-block; vertical-align: middle; }
.tag {
  font-size: 10px;
  text-transform: uppercase;
  letter-spacing: 0.04em;
  padding: 0 6px;
  margin-left: 7px;
  border-radius: var(--radius-control);
  background: var(--panel-2);
  border: 1px solid var(--border);
  color: var(--muted);
}
.tag.mine {
  color: var(--accent-2);
  border-color: color-mix(in srgb, var(--accent-2) 45%, var(--border));
}
.personal-note { font-size: 12px; margin: auto 0 0; padding-top: 14px; border-top: 1px solid var(--border-soft); }
.empty { padding: 28px 4px; }
.emptybox { padding: 22px 10px; display: flex; flex-direction: column; gap: 14px; }
.emptybox p { margin: 0; }
.empty-acts { display: flex; flex-wrap: wrap; gap: 8px; }
.empty-acts:empty { display: none; }
.empty-acts button { display: inline-flex; align-items: center; gap: 7px; }
/* the filter's way out to the search across every folder: a quiet row under the list */
.everywhere {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  align-self: flex-start;
  margin-top: 6px;
  padding: 7px 8px;
  border: none;
  background: none;
  color: var(--accent);
  font-size: 13px;
  border-radius: var(--radius-control);
}
.everywhere:hover { background: var(--tint-accent); box-shadow: none; }
.everywhere.solo { margin: 14px 2px; }
/* as `.btn-link`: it lives in listpage.css, not imported here. Without it, the error
   message would come out in the normal text's colour, that is it would not look like an
   error. */
.err { color: var(--danger); }
.movesel { width: 130px; font-size: 12px; }
.activebtn { border-color: var(--accent); }
.del-what { display: flex; gap: 8px; align-items: flex-start; margin: 0 0 10px; line-height: 1.45; }
.del-what .kicon { margin-top: 2px; }
.del-deps { display: flex; gap: 6px; align-items: center; margin: 0 0 10px; font-size: 13px; color: var(--muted); }
.del-deps.used { color: var(--text); font-weight: 600; }
.del-final { margin: 0 0 4px; font-size: 12.5px; }
.grow { flex: 1; }
.danger-solid { display: inline-flex; align-items: center; gap: 6px; background: var(--danger-fill); border-color: var(--danger-fill); color: var(--on-danger); }
.danger-solid:hover:not(:disabled) { background: var(--danger-fill); filter: brightness(1.08); }
.rmore { padding: 2px 6px; }
/* the last row can be scrolled clear of the bar of what is picked */
.explore.picking { padding-bottom: 72px; }
.selbar .off { opacity: 0.5; cursor: not-allowed; }
.selbar .movesel { width: 180px; }

.runsrow td { background: var(--bg-soft); }
/* the history opening (by pointer): it drops in from just above its row */
.runsrow.arrive td > * { animation: runs-in var(--dur-2) var(--ease-out); }
@keyframes runs-in { from { opacity: 0; transform: translateY(-4px); } }
@media (prefers-reduced-motion: reduce) {
  @keyframes runs-in { from { opacity: 0; } }
}
/* a row created, duplicated or deleted here */
.row-enter-active { transition: opacity 150ms ease-out; }
.row-leave-active { transition: opacity 100ms ease-out; }
.row-enter-from, .row-leave-to { opacity: 0; }
/* a row that goes (deleted, moved) slides a little towards where one reads on */
.row-leave-active { transition: opacity 140ms ease-out, transform 140ms var(--ease-out); }
.row-leave-to { transform: translateX(24px); }
/* pinned to the home page */
.pinstar { margin-left: 6px; vertical-align: -1px; color: var(--op-rows, #f59e0b); fill: currentColor; }
.pinstar.pop { animation: pin-pop 200ms var(--ease-out); }
@keyframes pin-pop { from { transform: scale(1); opacity: 0.3; } 50% { transform: scale(1.45); opacity: 1; } to { transform: scale(1); } }
@media (prefers-reduced-motion: reduce) { .pinstar.pop { animation: none; } }
table.rows tr.doomed > td { opacity: 0.45; transition: opacity var(--dur-2) ease-out; }
/* the eye takes no room of its own: inline it wrapped under the name on a narrow window, and
   rows were taller for something not seen */
table.rows td.rname { position: relative; }
table.rows td.rname .peek-eye { position: absolute; right: 4px; top: 50%; translate: 0 -50%; background: var(--panel-2); }
@media (hover: none) { table.rows td.rname { padding-right: 40px; } }
@media (prefers-reduced-motion: reduce) { .row-leave-to { transform: none; } }
table.rows tr.fresh td { animation: row-fresh 1.4s var(--ease-out); }
@keyframes row-fresh { from { background: var(--tint-accent); } to { background: transparent; } }
.runmeta { display: flex; align-items: center; gap: 6px; font-size: 12px; margin: 4px 2px; }
.runlist { list-style: none; margin: 2px 0; padding: 0; display: flex; flex-direction: column; gap: 3px; }
.runitem { display: flex; align-items: center; gap: 10px; font-size: 12px; padding: 2px 4px; }
.rok { color: var(--accent-2); }
.rko { color: var(--danger); }
.rwip { color: var(--accent); }
.rwhen { min-width: 110px; font-variant-numeric: tabular-nums; }
.rpub { display: inline-flex; align-items: center; gap: 4px; color: var(--accent-hi); }
.rerr { color: var(--danger); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }

/* ── side panel ────────────────────────────────────────────────────────── */
.drawer-backdrop { position: fixed; inset: 0; background: var(--scrim); z-index: 120; }
.drawer {
  position: fixed;
  top: 0;
  right: 0;
  bottom: 0;
  z-index: 121;
  width: 380px;
  max-width: 92vw;
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 16px;
  overflow-y: auto;
  background: var(--panel);
  border-left: 1px solid var(--border);
  box-shadow: var(--shadow-2);
}
.drawer-head { display: flex; align-items: center; justify-content: space-between; }
.dtitle { display: inline-flex; align-items: center; gap: 8px; font-weight: 600; }
.dlabel { font-size: 12px; color: var(--muted); }
table.perm { width: 100%; border-collapse: collapse; font-size: 13px; }
table.perm td { padding: 5px 6px; border-bottom: 1px solid var(--border-soft); }
table.perm td.subject { display: flex; align-items: center; gap: 6px; }
table.perm td.right { text-align: right; width: 32px; }
.cap { font-size: 11px; padding: 1px 8px; border-radius: var(--radius); background: var(--panel-2); border: 1px solid var(--border); }
.grant { display: flex; gap: 6px; flex-wrap: wrap; }
/* the deletion sits at the bottom of the panel, apart: it is not met by chance */
.dangerzone { margin-top: auto; padding-top: 14px; border-top: 1px solid var(--border-soft); }
button.mini { padding: 2px 8px; min-height: 24px; }
/* button.danger (rest, mini hover, sweep) lives in main.css */

@media (max-width: 720px) {
  .bar { flex-wrap: wrap; }
  /* the path on a line of its own, scrolled sideways if long: it was cut to «All f» */
  .crumbs { flex-basis: 100%; overflow-x: auto; }
  /* the filter takes the line's room: the bar's buttons stay on the same line */
  .searchbox { flex: 1 1 0; min-width: 0; }
  .searchbox input, .searchbox input:focus { width: 100%; min-width: 0; }
  .rmeta { display: none; }
  /* the meta on a second line under the name, the row's commands in «⋯» alone */
  .rmeta-sub { display: block; margin: 2px 0 0 23px; font-size: 12px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 62vw; }
  .rprimary { display: none; }
  .rname { width: auto; }
  .sheet { --pad: 3px; }
}
</style>
