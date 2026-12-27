<script setup lang="ts">
// A pixel-perfect report on screen (docs/specs/reports.md): its parameters, its pages as
// the PDF lays them out, and what can be done with it — download it as PDF or Excel, take
// the address a script downloads it from, look at its versions, and (with EDIT) change it
// in the designer. It reads the data with the rights of whoever opens it.
//
// - The parameters' values live in the address (`?id=4&region=North`, a list repeats its
//   name): a link opens the same report, and Back goes back to the values before. Only
//   the values that differ from the defaults are written there, so a default such as
//   «the last 30 days» keeps moving with the calendar; an optional parameter emptied is
//   `region={none}`. A value chosen in a list, a yes or no and a date apply by themselves
//   (composables/reportAutoApply.ts), unless the report is slow to render.
// - A click on the pages (a column's header, a group's row) changes the view on screen:
//   the report is rendered again with that view and the scroll stays where it was. The
//   view is not in the address; «Reset view» drops it, and the downloads take it (they
//   are the report as shown).
//
// - Opened again in the same tab, it shows the pages it showed last (composables/screenCache.ts), with
//   their time, and renders them again behind: the same pages stay as they are, others fade in.
//
// /report?id=N
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  ChevronDown, ChevronUp, Clock, Columns2, Download, FileChartColumn, FileSpreadsheet, History, Link, ListRestart, LoaderCircle,
  MoveHorizontal, PencilRuler, Share2, RefreshCw, RotateCcw, TriangleAlert, X, ZoomIn, ZoomOut,
} from 'lucide-vue-next'
import { errMessage } from '~/composables/useApi'
import { copyText } from '~/composables/useCopyText'
import { useFormat } from '~/composables/useFormat'
import { useFolderPaths } from '~/composables/useFolderPaths'
import { useDialogA11y } from '~/composables/useDialogA11y'
import { versionNote } from '~/composables/useSavedScripts'
import {
  explicitParams, isPlainState, paramsOfForm, stateAfter, useReports, whatListsHold, withChoices,
  type ReportDetail, type ReportFormValue, type ReportHotspot, type ReportParameter, type ReportParams,
  type ReportScreen, type ReportState, type ReportVersion,
} from '~/composables/useReports'
import { pageSizeMm } from '~/composables/useReports'
import { useReportDesign } from '~/composables/useReportDesign'
import { useReportCompare } from '~/composables/useReportCompare'
import { hasAiComment } from '~/composables/reportCompare'
import ReportCompare from '~/components/report/ReportCompare.vue'
import { dashboardQuery, formOfQuery, valuesInQuery } from '~/composables/useDashboards'
import { clockOf, dropScreens, keepScreen, keptScreen, screenKey } from '~/composables/screenCache'
import ReportPages from '~/components/report/ReportPages.vue'
import ReportParamsBar from '~/components/report/ReportParamsBar.vue'
import ReportApiDialog from '~/components/report/ReportApiDialog.vue'
import ApiTokensDialog from '~/components/ui/ApiTokensDialog.vue'
import AppShell from '~/components/AppShell.vue'
import ShareDialog from '~/components/share/ShareDialog.vue'
import { useViewerHost } from '~/composables/viewerHost'
import { useShareLinks } from '~/composables/shareLinks'
import { SLOW_REPORT_MS, applyAfter, createAutoApply, formAfter, valuesToApply, type ParamControl } from '~/composables/reportAutoApply'
import { pageGoing } from '~/composables/pageGoing'

const { t, te, locale } = useI18n()
const { confirmAction } = useConfirm()
const fmtx = useFormat()
const toast = useToast()
const route = useRoute()
useHead({ htmlAttrs: { 'data-paper': '' } }) // this page keeps its own hovers (assets/main.css)
const router = useRouter()
// a share link's page hosts this viewer: its object, its address, its APIs (composables/viewerHost.ts)
const host = useViewerHost()
const api = host?.reports ?? useReports()
const here = host?.path ?? '/report'
// the address of some values: on a share link without the object's id, which is the link's
const addressOf = (q: Record<string, any>) => {
  if (!host) return q
  const { id: _id, ...rest } = q
  return rest
}
const shareOpen = ref(false)
const canShare = ref(false)
const folderPaths = useFolderPaths()

const reportId = ref<number | null>(null)
const detail = ref<ReportDetail | null>(null)
const loading = ref(true)
const notFound = ref(false)
const loadError = ref('')
// a share link's page knows no folder (and may not ask for them)
const folderPath = computed(() => (detail.value && !host ? folderPaths.pathOf(detail.value.project_id) ?? '' : ''))

// ── the parameters: the form, and the address ────────────────────────────────
const parameters = ref<ReportParameter[]>([])
const form = ref<Record<string, ReportFormValue>>({})
// the values the pages are rendered with: the address's (the form may hold changes not
// viewed yet — a click on the pages must not render those)
const chosen = ref<Record<string, ReportFormValue>>({})
const fieldErrors = ref<Record<string, string>>({})
function formFromUrl() {
  const next = formOfQuery(parameters.value, valuesInQuery(route.query))
  form.value = formAfter(form.value, chosen.value, next)
  chosen.value = { ...next }
}
const toParams = (values: Record<string, ReportFormValue>) => paramsOfForm(parameters.value, values)
const sameValue = (a: ReportFormValue, b: ReportFormValue) => JSON.stringify(a) === JSON.stringify(b)
const queryKey = (q: Record<string, unknown>) =>
  JSON.stringify(Object.keys(q).sort().map((k) => [k, Array.isArray(q[k]) ? q[k] : [q[k]]]))

function missingRequired(values = form.value): string[] {
  const params = toParams(values)
  return parameters.value.filter((p) => p.required && params[p.name] === undefined).map((p) => p.name)
}

// choices that follow another parameter's value: asked again when a value changes
const followsValues = computed(() => parameters.value.length > 1
  && (detail.value?.content.parameters ?? []).some((p) => !!p.choices?.dataset))
let choicesTimer: ReturnType<typeof setTimeout> | null = null
let choicesSeq = 0
async function refreshChoices() {
  if (reportId.value == null || !followsValues.value) return
  const mine = ++choicesSeq
  try {
    const fresh = await api.parameters(reportId.value, toParams(form.value))
    if (mine !== choicesSeq) return
    parameters.value = withChoices(parameters.value, fresh)
    const held = whatListsHold(form.value, parameters.value)
    if (held !== form.value) onForm(held)
  } catch { /* the lists keep what they had */ }
}
function onForm(values: Record<string, ReportFormValue>) {
  const changed = parameters.value.filter((p) => !sameValue(values[p.name], form.value[p.name])).map((p) => p.name)
  form.value = values
  if (changed.length) {
    const errors = { ...fieldErrors.value }
    for (const n of changed) delete errors[n]
    fieldErrors.value = errors
  }
  if (choicesTimer) clearTimeout(choicesTimer)
  choicesTimer = setTimeout(refreshChoices, 400)
}

// ── loading ──────────────────────────────────────────────────────────────────
// what the screen showed, for the next time it opens (never a share link's: its visitors are anybody)
interface Screen {
  detail: ReportDetail
  parameters: ReportParameter[]
  values: string
  screen: ReportScreen
  warnings: string[]
  applied: ReportParams
  view: ReportState
  canShare: boolean
  read: string
}
// pages are drawings of any size: a very long report is not held on to
const KEPT_PAGES_CHARS = 4_000_000
/** the time of the pages shown from the last visit, while they are rendered again */
const from = ref('')
/** why those pages could not be rendered again */
const outdated = ref<{ time: string; message: string } | null>(null)
let turn = 0 // moves when the address does: a load still on its way then leaves the screen alone
const keyHere = () => (!host && reportId.value != null && route.path === here ? screenKey('report', reportId.value, route.query) : '')
function remember(key: string) {
  if (!key || !detail.value || screen.value.pages.reduce((n, p) => n + p.length, 0) > KEPT_PAGES_CHARS) return
  keepScreen(key, {
    detail: detail.value, parameters: parameters.value, values: JSON.stringify(applied.value), screen: screen.value,
    warnings: warnings.value, applied: applied.value, view: viewState.value, canShare: canShare.value, read: new Date().toISOString(),
  } satisfies Screen)
}
function recall(kept: Screen) {
  detail.value = kept.detail
  parameters.value = kept.parameters
  formFromUrl()
  screen.value = kept.screen
  warnings.value = kept.warnings
  applied.value = kept.applied
  viewState.value = kept.view
  canShare.value = kept.canShare
  from.value = clockOf(kept.read, locale.value)
  announce.value = t('recall.pages', { time: from.value })
  unsaid = true
}
// gone, or no longer for this person: nothing of it stays
function gone() {
  if (reportId.value != null) dropScreens('report', reportId.value)
  detail.value = null
  dropPages()
  notFound.value = true
  announce.value = ''
}

async function load() {
  const id = host ? host.objectId : Number(route.query.id) || null
  reportId.value = id
  controller?.abort()
  detail.value = null
  parameters.value = []
  screen.value = { pages: [], hotspots: [] }
  warnings.value = []
  problem.value = null
  viewState.value = { items: {} }
  versions.value = null
  compare.off()
  compare.forget()
  notFound.value = false
  loadError.value = ''
  from.value = ''
  outdated.value = null
  canShare.value = false
  auto.cancel()
  slow.value = false
  sent.value = []
  written = ''
  unsaid = false
  form.value = {}
  chosen.value = {}
  if (id == null) {
    notFound.value = true
    loading.value = false
    return
  }
  const kept = keyHere() ? keptScreen<Screen>(keyHere()) : undefined
  if (kept) recall(kept)
  loading.value = !kept
  const mine = turn
  const overtaken = () => left || reportId.value !== id || turn !== mine
  let moved = false
  const openedAt = route.fullPath
  try {
    const [d, params] = await Promise.all([api.get(id), api.parameters(id)])
    if (left || reportId.value !== id) return
    // saved since it was last on screen: its pages may not be this definition's
    const changed = !!kept && d.current_version !== kept.detail.current_version
    if (!kept || changed || JSON.stringify(d) !== JSON.stringify(detail.value)) detail.value = d
    // the Reports tab counts who opens it (a person once a day); never in the way of reading
    api.opened(id).catch(() => {})
    // the Share button: an administrator, or MANAGE on the folder, with the feature on
    if (!host) useShareLinks().of('report', id).then((i) => { canShare.value = i.can_create }, () => {})
    // the choices that follow a value given in the link (only the lists: that answer has
    // the link's values as its defaults)
    const given = valuesInQuery(route.query)
    const known = Object.fromEntries(Object.entries(given).filter(([k]) => params.some((p) => p.name === k)))
    let fresh = params
    if (Object.keys(known).length && params.length > 1) {
      try { fresh = withChoices(params, await api.parameters(id, known)) } catch { /* the first answer holds */ }
    }
    // another value chosen while this was on its way: that render is the one that counts
    if (overtaken()) return
    if (!kept || JSON.stringify(fresh) !== JSON.stringify(parameters.value)) parameters.value = fresh
    formFromUrl()
    // the address moved while this was loading: the lists that follow a value are those of its values
    if (route.fullPath !== openedAt) refreshChoices()
    // a default that moved since (a date of today), or another definition: other pages altogether
    moved = changed || (!!kept && JSON.stringify(toParams(chosen.value)) !== kept.values)
    if (moved) { dropPages(); from.value = '' }
  } catch (e: any) {
    if (left || reportId.value !== id) return
    const code = e?.response?.status ?? e?.statusCode
    if (code === 404) gone()
    else if (!kept) loadError.value = errMessage(e)
    else if (!overtaken()) stayOld(errMessage(e))
    return
  } finally {
    if (reportId.value === id) loading.value = false
  }
  showPages()
}
// the pages of the last visit stay, said to be old, with why
function stayOld(message: string) {
  outdated.value = { time: from.value, message }
  announce.value = ''
  unsaid = false
  sent.value = []
  from.value = ''
  busy.value = false
}

// the pages need every required value: without one, the form asks for it first
const waiting = ref(false)
function showPages() {
  const missing = missingRequired(chosen.value)
  waiting.value = missing.length > 0
  if (waiting.value) { from.value = ''; dropPages() }
  else renderScreen()
}

// values that apply by themselves: not on a share link, whose visitors are anybody, and not where a
// render is slow enough that each choice on the way would be paid for
const slow = ref(false)
const byItself = computed(() => !host && !slow.value)
const pending = ref<string[]>([])
const sent = ref<string[]>([]) // those applied, until their pages are here
const dirty = computed(() => JSON.stringify(toParams(form.value)) !== JSON.stringify(toParams(chosen.value)))
const awaiting = computed(() => !!pending.value.length && dirty.value)
const running = computed(() => (busy.value ? [...pending.value, ...sent.value] : pending.value))
const auto = createAutoApply({
  ready: async () => {
    if (!followsValues.value) return
    if (choicesTimer) clearTimeout(choicesTimer)
    await refreshChoices()
  },
  apply: (amend, names) => {
    // on the way to another page: a step of history pushed now would call the click off
    if (pageGoing.value || route.path !== here) return false
    const values = whatListsHold(valuesToApply(chosen.value, form.value, names), parameters.value)
    // a required value still missing: nothing to render yet, and the focus stays where it is
    if (JSON.stringify(toParams(values)) === JSON.stringify(toParams(chosen.value)) || missingRequired(values).length) return false
    sent.value = names
    unsaid = true
    announce.value = ''
    const replace = amend && queryKey(route.query as Record<string, unknown>) === written
    const q = queryOf(values)
    written = queryKey(q)
    return go(q, values, replace)
  },
  pending: (names) => { pending.value = names },
})
// the address the last value applied by itself wrote: only that step of the history is amended
let written = ''
function commit(name: string, control: ParamControl, value: ReportFormValue) {
  const wait = byItself.value ? applyAfter(control, value) : null
  if (wait !== null) auto.commit(name, wait)
  else auto.hold(name)
}
// a read nobody pressed a button for: its end is said
let unsaid = false
const queryOf = (values: Record<string, ReportFormValue>) => addressOf(dashboardQuery(reportId.value!, parameters.value, values))
// the values go in the address (Back returns to these), then the pages
function go(q: Record<string, any>, values: Record<string, ReportFormValue>, replace: boolean): boolean | Promise<unknown> {
  if (queryKey(q) !== queryKey(route.query as Record<string, unknown>)) return router[replace ? 'replace' : 'push']({ path: here, query: q })
  chosen.value = { ...values }
  renderScreen()
  return true
}
// «View report», the whole form
function view() {
  auto.cancel()
  const missing = missingRequired()
  if (missing.length) {
    fieldErrors.value = Object.fromEntries(missing.map((n) => [n, t('report.needsValue')]))
    document.getElementById(`rp-field-${missing[0]}`)?.focus()
    return
  }
  written = ''
  go(queryOf(form.value), form.value, false)
}

watch(() => route.fullPath, () => {
  if (route.path !== here) return
  const id = host ? host.objectId : Number(route.query.id) || null
  if (id !== reportId.value) {
    load()
    return
  }
  // still loading: load() reads the address at its end, and this one is it
  if (!detail.value || loading.value) return
  turn++
  from.value = '' // another question: the pages on screen are no longer «of before», they are going
  formFromUrl()
  fieldErrors.value = {}
  refreshChoices()
  if (queryKey(route.query as Record<string, unknown>) !== written) written = ''
  showPages()
})

// ── the pages ────────────────────────────────────────────────────────────────
const screen = ref<ReportScreen>({ pages: [], hotspots: [] })
const warnings = ref<string[]>([])
const busy = ref(false)
const applied = ref<ReportParams>({}) // the values of the pages on screen
const viewState = ref<ReportState>({ items: {} })
const announce = ref('')
let controller: AbortController | null = null

interface Problem { kind: string; message: string; parameter?: string }
const problem = ref<Problem | null>(null)
const isAbort = (e: any) => e?.name === 'AbortError' || e?.cause?.name === 'AbortError'

/** What stopped a render, as the person can act on it. */
function problemOf(e: any): Problem {
  const code = e?.response?.status ?? e?.statusCode
  const detail = e?.data?.detail
  const message = errMessage(e)
  if (detail && typeof detail === 'object' && typeof detail.parameter === 'string') {
    return { kind: 'param', message, parameter: detail.parameter }
  }
  if (/more than [\d.,\s ]+ rows/i.test(message)) return { kind: 'rows', message }
  // too many pages, too much memory, or more detail rows than the pages hold (the engine stops before laying out)
  if (/pages, more than|pages hold|more than \d+ MB|REPORTS__MAX_PAGES|REPORTS__RENDER_MEMORY_MB/i.test(message)) return { kind: 'size', message }
  if (code === 504 || /took longer|REPORTS__RENDER_SECONDS|time limit/i.test(message)) return { kind: 'timeout', message }
  if (code === 503 || /chart service|REPORTS__CHART_URL|could not be drawn/i.test(message)) return { kind: 'charts', message }
  if (/dataset/i.test(message) && (code === 404 || /you can read|cannot read|cannot use|does not exist|no data yet|not found/i.test(message))) {
    return { kind: 'dataset', message }
  }
  if (code === 502) return { kind: 'engine', message }
  return { kind: 'other', message }
}

/** `forCompare`: asked by the comparison itself, which then stays. */
async function renderScreen(after?: () => string, forCompare = false) {
  if (reportId.value == null) return
  controller?.abort()
  const key = keyHere()
  outdated.value = null
  const mine = new AbortController()
  controller = mine
  busy.value = true
  problem.value = null
  waiting.value = false
  // other pages are coming: what they were compared with no longer answers them
  if (!forCompare) compare.end()
  const params = toParams(chosen.value)
  const started = Date.now()
  try {
    const { task_id } = await api.render(reportId.value, {
      format: 'svg', params, state: isPlainState(viewState.value) ? null : viewState.value,
    }, mine.signal)
    const outcome = await api.followRender(task_id, { signal: mine.signal })
    const next = await api.screenOf(outcome)
    if (controller !== mine) return
    if (Date.now() - started > SLOW_REPORT_MS) slow.value = true
    // the same pages again (read again behind what was shown) stay as they are on screen
    if (next.pages.length !== screen.value.pages.length || next.pages.some((p, i) => p !== screen.value.pages[i])) {
      screen.value = next
    }
    // the same note twice says nothing more (a table on every page notes the same column)
    warnings.value = [...new Set(outcome.warnings)]
    applied.value = params
    readAt = Date.now()
    fieldErrors.value = {}
    if (after) announce.value = after()
    else if (unsaid) announce.value = t('autoApply.reportUpdated')
    unsaid = false
    sent.value = []
    from.value = ''
    remember(key)
  } catch (e: any) {
    if (isAbort(e) || controller !== mine) return
    const status = e?.response?.status ?? e?.statusCode
    const p = problemOf(e)
    // pages of the last visit, and a failure that says nothing against them: they stay, and say so
    if (from.value && ![400, 401, 403, 404].includes(status) && ['engine', 'timeout', 'charts', 'other'].includes(p.kind)) {
      stayOld(p.message)
      return
    }
    from.value = ''
    if (unsaid) announce.value = ''
    unsaid = false
    sent.value = []
    if (key && reportId.value != null) dropScreens('report', reportId.value)
    // the pages of the values before go: the downloads, the API link and «Page 1 of 4»
    // would be those of values no longer on screen
    dropPages()
    problem.value = p
    if (p.parameter) fieldErrors.value = { ...fieldErrors.value, [p.parameter]: p.message }
  } finally {
    if (controller === mine) {
      busy.value = false
      controller = null
      // a restore that drew the same pages, or none: nothing left to wait for
      if (problem.value) compare.todayLanded()
      else nextTick(() => { if (!busy.value) setTimeout(compare.todayLanded, LANDED_MS) })
    }
  }
}

function dropPages() {
  screen.value = { pages: [], hotspots: [] }
  warnings.value = []
}

// a click on the pages: the view changes, the report is rendered again with it
function columnName(h: ReportHotspot): string {
  const item = detail.value?.content.sections.body.items.find((i) => i.id === h.item)
  const header = Array.isArray(item?.columns) && h.column != null ? item!.columns[h.column]?.header : ''
  return header || t('report.columnN', { n: (h.column ?? 0) + 1 })
}
function onHotspot(h: ReportHotspot) {
  viewState.value = stateAfter(viewState.value, h)
  const sort = viewState.value.items[h.item]?.sort
  const group = String(h.key?.[h.key.length - 1] ?? t('report.emptyGroup'))
  renderScreen(() => h.kind === 'sort'
    ? (sort ? t(sort.dir === 'asc' ? 'report.sortedAsc' : 'report.sortedDesc', { name: columnName(h) }) : t('report.sortCleared'))
    : t(h.closed ? 'report.groupOpened' : 'report.groupClosed', { name: group }))
}
const viewChanged = computed(() => !isPlainState(viewState.value))
function resetView() {
  viewState.value = { items: {} }
  renderScreen(() => t('report.viewReset'))
}

// ── zoom and pages ───────────────────────────────────────────────────────────
const ZOOM_KEY = 'tabularia-report-zoom'
const STEPS = [0.25, 0.33, 0.5, 0.67, 0.75, 0.9, 1, 1.1, 1.25, 1.5, 1.75, 2, 2.5, 3, 4]
const zoom = ref<number | 'fit'>('fit')
const scale = ref(1)
const pagesRef = ref<InstanceType<typeof ReportPages> | null>(null)
const currentPage = ref(1)
const pageCount = computed(() => screen.value.pages.length)
const pageInput = ref('1')
watch(currentPage, (n) => { pageInput.value = String(n) })
watch(pageCount, () => { currentPage.value = Math.min(currentPage.value, Math.max(1, pageCount.value)) })

function setZoom(z: number | 'fit') {
  zoom.value = z
  try { localStorage.setItem(ZOOM_KEY, String(z)) } catch { /* the choice lasts this visit */ }
}
function zoomBy(dir: 1 | -1) {
  const s = scale.value
  const next = dir > 0 ? STEPS.find((x) => x > s + 0.001) : [...STEPS].reverse().find((x) => x < s - 0.001)
  if (next) setZoom(next)
}
function goTo(n: number) {
  if (!pageCount.value) return
  const target = Math.min(Math.max(1, Math.round(n) || 1), pageCount.value)
  pageInput.value = String(target)
  pagesRef.value?.scrollToPage(target)
}

// keys: Page Up/Down a page, Home/End the first and last (on the pages), + − 0 the zoom
function typing(el: EventTarget | null): boolean {
  const e = el as HTMLElement | null
  return !!e?.closest?.('input, textarea, select, [contenteditable="true"], [role="dialog"], [role="combobox"], .sel-panel, .ms-panel')
}
function onKey(e: KeyboardEvent) {
  if (e.ctrlKey || e.metaKey || e.altKey || typing(e.target) || !pageCount.value) return
  const onPages = !!(e.target as HTMLElement | null)?.closest?.('.rp')
  if (e.key === 'PageDown' || e.key === 'PageUp') {
    e.preventDefault()
    goTo(currentPage.value + (e.key === 'PageDown' ? 1 : -1))
  } else if (onPages && (e.key === 'Home' || e.key === 'End')) {
    e.preventDefault()
    goTo(e.key === 'Home' ? 1 : pageCount.value)
  } else if (e.key === '+' || e.key === '=') {
    e.preventDefault()
    zoomBy(1)
  } else if (e.key === '-' || e.key === '_') {
    e.preventDefault()
    zoomBy(-1)
  } else if (e.key === '0') {
    e.preventDefault()
    setZoom('fit')
  }
}

// ── downloads ────────────────────────────────────────────────────────────────
const downloading = ref<'' | 'pdf' | 'xlsx'>('')
async function download(format: 'pdf' | 'xlsx') {
  if (reportId.value == null || downloading.value) return
  downloading.value = format
  try {
    const { task_id } = await api.render(reportId.value, {
      format, params: applied.value, state: isPlainState(viewState.value) ? null : viewState.value,
    })
    const outcome = await api.followRender(task_id)
    outcome.download()
  } catch (e) {
    toast.error(t('report.downloadFailed', { format: format === 'pdf' ? 'PDF' : 'Excel', error: errMessage(e) }))
  } finally {
    downloading.value = ''
  }
}

// ── the address for scripts ──────────────────────────────────────────────────
const apiOpen = ref(false)
const apiCopied = ref(false)
const tokensOpen = ref(false)
// the values on screen that are not the defaults: a default left out moves with the
// calendar when the script runs ({today-30}), as it does in the viewer's own address
const apiParams = computed(() => explicitParams(parameters.value, applied.value))
function copyApiLink() {
  if (reportId.value == null) return
  apiCopied.value = false
  // the dialog first: a clipboard that never answers (Chrome, with the page not focused)
  // kept it closed for good
  apiOpen.value = true
  copyText(api.apiUrl(reportId.value, 'pdf', apiParams.value)).then((ok) => {
    if (!ok) return // the dialog shows it, selected
    apiCopied.value = true
    toast.success(t('report.apiLinkCopied'))
  })
}
function openTokens() {
  apiOpen.value = false
  tokensOpen.value = true
}

// ── versions ─────────────────────────────────────────────────────────────────
const versionsOpen = ref(false)
const versions = ref<ReportVersion[] | null>(null)
const versionsError = ref('')
const restoring = ref<number | null>(null)
const drawerEl = ref<HTMLElement | null>(null)
// while a version is compared the drawer is beside the sheet, not over the page: Esc ends the
// comparison first, and Tab goes on into the page, to the line
useDialogA11y(drawerEl, () => versionsOpen.value, () => {
  if (compare.active.value) stopComparing(true)
  else versionsOpen.value = false
}, { modal: () => !comparing.value })

// ── a version beside today's (components/report/ReportCompare.vue) ────────────
const FRESH_MS = 2 * 60_000 // older than this, today's pages are read again before comparing
const LANDED_MS = 2000 // the longest a restore's wipe waits for pages that do not change
let readAt = 0
const design = useReportDesign()
const compare = useReportCompare({
  definitionOf: (n) => api.version(reportId.value!, n),
  draw: (def, params, state, signal) => design.preview(reportId.value!, def as any, params, state, signal),
  async todayIsFresh() {
    await catchUp()
    if (from.value || busy.value) {
      await new Promise<void>((done) => {
        const stop = watch([busy, from], () => { if (!busy.value && !from.value) { stop(); done() } })
      })
    } else if (Date.now() - readAt > FRESH_MS) await renderScreen(undefined, true)
    // nothing on its way, and the pages are those of the values asked
    return !from.value && !busy.value && !outdated.value && !problem.value && !!pageCount.value
      && JSON.stringify(applied.value) === JSON.stringify(toParams(chosen.value))
  },
  today: () => ({ definition: detail.value!.content, applied: applied.value, state: viewState.value, readAt }),
  words: { comment: () => t('reportCompare.noComment'), today: () => t('reportCompare.noToday') },
})
// saved elsewhere while this page was open: «today» is that version, so the report is read
// again, whole, before anything is compared with it
let catching: Promise<void> | null = null
const catchUp = () => (catching ??= readIfSaved().finally(() => { catching = null }))
async function readIfSaved() {
  const id = reportId.value!
  const d = await api.get(id)
  if (left || reportId.value !== id || !detail.value || d.current_version === detail.value.current_version) return
  const [params, list] = await Promise.all([api.parameters(id), api.versions(id)])
  if (left || reportId.value !== id) return
  detail.value = d
  parameters.value = params
  versions.value = list
  formFromUrl()
  viewState.value = { items: {} }
  // a value the new version asks for and has not got: the page says so
  if (missingRequired(chosen.value).length) showPages()
  else await renderScreen(undefined, true)
}
const comparing = computed(() => compare.phase.value !== 'off')
const cannotCompare = computed(() => hasAiComment(detail.value?.content))
const compareRef = ref<InstanceType<typeof ReportCompare> | null>(null)
const rvEl = ref<HTMLElement | null>(null)
const room = ref(0) // px the page gives up on the right, to the drawer
const gliding = ref(false)
let glided: ReturnType<typeof setTimeout> | null = null
// the frame's change of width is followed by the pages only for these two moments
function glide() {
  gliding.value = !compare.byKeyboard.value
  if (glided) clearTimeout(glided)
  glided = setTimeout(() => { gliding.value = false }, 500)
}
// the controls of the app's bar that are under the drawer: out of the Tab order while it is not modal
let covered: HTMLElement[] = []
function uncover() {
  for (const el of covered) el.inert = false
  covered = []
}
function makeRoom() {
  uncover()
  const el = rvEl.value
  const drawer = drawerEl.value
  if (!el || !drawer || !comparing.value) return
  const edge = window.innerWidth - drawer.offsetWidth
  covered = [...document.querySelectorAll<HTMLElement>('.topbar a[href], .topbar button')]
    .filter((c) => !c.inert && c.getBoundingClientRect().right > edge)
  for (const c of covered) c.inert = true
  room.value = Math.max(0, Math.round(el.getBoundingClientRect().right + room.value - (window.innerWidth - drawer.offsetWidth - 14)))
}
watch(comparing, (on) => {
  glide()
  if (on) nextTick(makeRoom)
  else { room.value = 0; uncover() }
})
const compareButton = (n: number) => drawerEl.value?.querySelector<HTMLElement>(`[data-compare="${n}"]`)
function onCompare(v: ReportVersion, e: MouseEvent) {
  // the second click of a double one would take back what the first asked
  if (e.detail > 1) return
  if (compare.active.value && compare.version.value === v.version) return stopComparing(e.detail === 0)
  announce.value = ''
  compare.start(v.version, e.detail === 0)
}
function stopComparing(keyboard = false) {
  const n = compare.version.value
  const onLine = !!document.activeElement?.closest?.('.cmp')
  compare.end(keyboard)
  if (onLine && n != null) compareButton(n)?.focus()
}
function compareReady() {
  announce.value = t('reportCompare.ready', { n: compare.version.value })
  if (compare.byKeyboard.value) compareRef.value?.focus()
}
watch(versionsOpen, (open) => {
  if (open) return
  compare.forget()
  // a restore's wipe may still be on the sheet: the room goes back with the drawer all the same
  if (comparing.value) { glide(); room.value = 0; uncover() }
})
// however it ended, what was said of the line beside the sheet no longer holds
watch(() => compare.active.value, (on) => {
  if (!on && announce.value === t('reportCompare.ready', { n: compare.version.value })) announce.value = t('reportCompare.closed')
}, { flush: 'sync' })
// no pages at all (a render refused, a value missing): nothing to lay a version over
watch(() => !!problem.value || waiting.value, (none) => { if (none) compare.off() })
const peerOfToday = computed(() => (compare.drawing.value && comparing.value
  ? compare.drawing.value.pages.map((svg) => pageSizeMm(svg, compare.drawing.value!.definition))
  : []))
const peerOfThen = computed(() => screen.value.pages.map((svg) => pageSizeMm(svg, detail.value?.content)))
const comparedDate = computed(() => {
  const v = versions.value?.find((x) => x.version === compare.version.value)
  return v ? fmtx.date(v.created_at, { day: 'numeric', month: 'long' }) : ''
})

async function openVersions() {
  versionsOpen.value = true
  if (reportId.value == null) return
  versionsError.value = ''
  try { versions.value = await api.versions(reportId.value) } catch (e) { versionsError.value = errMessage(e); return }
  const current = versions.value?.find((v) => v.current)?.version
  // best effort here: «Compare» asks again, and says why it cannot
  if (detail.value && current != null && current !== detail.value.current_version) catchUp().catch(() => {})
}
async function restore(v: ReportVersion) {
  if (reportId.value == null || restoring.value != null || !detail.value?.editable) return
  if (!(await confirmAction(t('report.restoreConfirm', { n: v.version }), 'restore'))) return
  restoring.value = v.version
  try {
    detail.value = await api.restore(reportId.value, v.version)
    // only now that the server took it: the compared version takes the sheet
    if (compare.version.value === v.version) compare.wipe()
    else compare.end()
    versions.value = await api.versions(reportId.value)
    toast.success(t('report.restored', { n: v.version }))
    // another version may ask other parameters
    parameters.value = await api.parameters(reportId.value, {})
    formFromUrl()
    viewState.value = { items: {} }
    showPages()
  } catch (e) {
    compare.todayLanded()
    toast.error(errMessage(e))
  } finally {
    restoring.value = null
  }
}

// ── the page's life ──────────────────────────────────────────────────────────
onMounted(() => {
  try {
    const z = localStorage.getItem(ZOOM_KEY)
    if (z && z !== 'fit' && Number.isFinite(Number(z))) zoom.value = Math.min(4, Math.max(0.25, Number(z)))
  } catch { /* fit */ }
  document.addEventListener('keydown', onKey)
  window.addEventListener('resize', makeRoom)
  if (!host) folderPaths.load()
  load()
})
let left = false // the page is gone: an answer on its way must not start a render
onBeforeUnmount(() => {
  left = true
  auto.cancel()
  controller?.abort()
  if (choicesTimer) clearTimeout(choicesTimer)
  if (glided) clearTimeout(glided)
  uncover()
  compare.forget()
  window.removeEventListener('resize', makeRoom)
  document.removeEventListener('keydown', onKey)
})

const pct = computed(() => `${Math.round(scale.value * 100)}%`)
const problemTitle = computed(() => (problem.value ? t(`report.err_${problem.value.kind}_title`) : ''))
// without parameters, «narrow it down with the parameters» is no advice: what the designer can do
const problemHint = computed(() => {
  if (!problem.value) return ''
  const fixed = `report.err_${problem.value.kind}_hint_fixed`
  return !parameters.value.length && te(fixed) ? t(fixed) : t(`report.err_${problem.value.kind}_hint`)
})
const notesOpen = ref(false)
</script>

<template>
  <component :is="host ? 'div' : AppShell" v-bind="host ? { class: 'hosted' } : { fluid: true }">
    <div ref="rvEl" class="rv" :class="{ beside: comparing }" :style="room ? { marginRight: `${room}px` } : undefined">
      <!-- a report that is not there, or not for this person: the same answer -->
      <div v-if="notFound" class="gone" role="alert">
        <FileChartColumn :size="28" aria-hidden="true" />
        <h1>{{ $t('report.notFoundTitle') }}</h1>
        <p class="muted">{{ $t('report.notFoundBody') }}</p>
        <NuxtLink v-if="!host" to="/explore" class="back">{{ $t('report.backToExplore') }}</NuxtLink>
      </div>
      <div v-else-if="loadError" class="gone" role="alert">
        <TriangleAlert :size="28" aria-hidden="true" />
        <h1>{{ $t('report.loadFailed') }}</h1>
        <p class="muted">{{ loadError }}</p>
        <button type="button" @click="load"><RefreshCw :size="14" /> {{ $t('report.tryAgain') }}</button>
      </div>

      <template v-else>
        <div class="page-head">
          <h1 :title="detail?.name">
            <FileChartColumn :size="18" aria-hidden="true" />
            <span v-if="detail" class="name">{{ detail.name }}</span>
            <span v-else class="sk" style="width: 220px; height: 16px" />
          </h1>
          <span v-if="folderPath" class="where muted" :title="folderPath">{{ $t('report.inFolder', { path: folderPath }) }}</span>
          <div v-if="detail" class="head-actions">
            <button v-if="!host" type="button" class="tagbtn" :title="$t('report.versionsTitle')" @click="openVersions">
              <History :size="13" /> v{{ detail.current_version }}
            </button>
            <button v-if="!host && canShare" type="button" :title="$t('share.shareTitle')" @click="shareOpen = true">
              <Share2 :size="14" /> <span class="lbl">{{ $t('share.share') }}</span>
            </button>
            <button v-if="!host" type="button" :disabled="!pageCount" :title="$t('report.copyApiLinkTitle')" @click="copyApiLink">
              <Link :size="14" /> <span class="lbl">{{ $t('report.copyApiLink') }}</span>
            </button>
            <button v-if="!host || host.downloads.includes('pdf')" type="button" :disabled="!!downloading || !pageCount" :title="$t('report.downloadPdfTitle')" :aria-label="$t('report.downloadPdfTitle')" @click="download('pdf')">
              <LoaderCircle v-if="downloading === 'pdf'" :size="14" class="spin" /><Download v-else :size="14" /> PDF
            </button>
            <button v-if="!host || host.downloads.includes('xlsx')" type="button" :disabled="!!downloading || !pageCount" :title="$t('report.downloadExcelTitle')" :aria-label="$t('report.downloadExcelTitle')" @click="download('xlsx')">
              <LoaderCircle v-if="downloading === 'xlsx'" :size="14" class="spin" /><FileSpreadsheet v-else :size="14" /> Excel
            </button>
            <button v-if="detail.editable" type="button" class="primary" :title="$t('report.editTitle')" @click="navigateTo(`/report-design?id=${detail.id}`)">
              <PencilRuler :size="14" /> {{ $t('report.edit') }}
            </button>
          </div>
          <Transition name="thread"><span v-if="from" class="catch-thread" aria-hidden="true"><i /></span></Transition>
        </div>
        <p v-if="detail?.description" class="desc muted" :title="detail.description">{{ detail.description }}</p>

        <ReportParamsBar
          v-if="parameters.length"
          data-tour="report-params"
          :parameters="parameters"
          :model-value="form"
          :errors="fieldErrors"
          :busy="busy"
          :running="running"
          :quiet="byItself && !dirty"
          :note="host ? undefined : $t('autoApply.slowReport')"
          :slow="slow"
          @update:model-value="onForm"
          @commit="commit"
          @hold="auto.hold"
          @submit="view()"
        />

        <section class="frame" data-tour="report-frame" :aria-label="$t('report.pagesRegion')" :aria-busy="busy ? 'true' : 'false'">
          <div data-fin="bar" class="tools">
            <div class="nav" :class="{ off: !pageCount }">
              <button type="button" class="mini icon" :disabled="currentPage <= 1" :title="$t('report.prevPage')" :aria-label="$t('report.prevPage')" @click="goTo(currentPage - 1)">
                <ChevronUp :size="14" />
              </button>
              <label class="pageof">
                <span>{{ $t('report.page') }}</span>
                <input
                  v-model="pageInput"
                  class="pagein"
                  type="text"
                  inputmode="numeric"
                  :disabled="!pageCount"
                  :aria-label="$t('report.pageNumber')"
                  @keydown.enter.prevent="goTo(Number(pageInput))"
                  @change="goTo(Number(pageInput))"
                />
                <span>{{ $t('report.ofPages', { total: pageCount || '–' }) }}</span>
              </label>
              <button type="button" class="mini icon" :disabled="currentPage >= pageCount" :title="$t('report.nextPage')" :aria-label="$t('report.nextPage')" @click="goTo(currentPage + 1)">
                <ChevronDown :size="14" />
              </button>
            </div>

            <div class="mid">
              <button v-if="warnings.length" type="button" class="mini notesbtn" :aria-expanded="notesOpen" aria-controls="rv-notes" @click="notesOpen = !notesOpen">
                <TriangleAlert :size="12" /> {{ $t('report.notes', { n: warnings.length }, warnings.length) }}
              </button>
              <span v-if="from" class="status from"><Clock :size="12" aria-hidden="true" /> {{ $t('recall.pages', { time: from }) }}</span>
              <span v-else-if="busy" class="status muted"><LoaderCircle :size="12" class="spin" /> {{ $t('report.rendering') }}</span>
              <span v-else-if="outdated" class="status outdated" role="status" :title="outdated.message">
                <TriangleAlert :size="12" aria-hidden="true" /> <span>{{ $t('recall.oldPages', { time: outdated.time }) }}</span>
                <button type="button" class="mini" @click="renderScreen()">{{ $t('report.tryAgain') }}</button>
              </span>
              <span class="sr-only" role="status" aria-live="polite">{{ from ? announce : busy ? $t('report.rendering') : announce }}</span>
            </div>

            <div class="zoom">
              <button v-if="viewChanged" type="button" class="mini" :title="$t('report.resetViewTitle')" @click="resetView">
                <ListRestart :size="13" /> {{ $t('report.resetView') }}
              </button>
              <span v-if="viewChanged" class="sep" aria-hidden="true" />
              <button type="button" class="mini icon" :title="$t('report.zoomOut')" :aria-label="$t('report.zoomOut')" :disabled="scale <= STEPS[0] + 0.001" @click="zoomBy(-1)">
                <ZoomOut :size="14" />
              </button>
              <button type="button" class="mini pct" :title="$t('report.zoomActual')" :aria-label="$t('report.zoomLevel', { pct })" @click="setZoom(1)">{{ pct }}</button>
              <button type="button" class="mini icon" :title="$t('report.zoomIn')" :aria-label="$t('report.zoomIn')" :disabled="scale >= STEPS[STEPS.length - 1] - 0.001" @click="zoomBy(1)">
                <ZoomIn :size="14" />
              </button>
              <button type="button" class="mini" :class="{ on: zoom === 'fit' }" :aria-pressed="zoom === 'fit'" :title="$t('report.zoomFitTitle')" @click="setZoom('fit')">
                <MoveHorizontal :size="13" /> {{ $t('report.zoomFit') }}
              </button>
            </div>
          </div>
          <ExpandBody><ul v-if="notesOpen && warnings.length" id="rv-notes" class="notes" :aria-label="$t('report.notes', { n: warnings.length }, warnings.length)">
            <li v-for="(w, i) in warnings" :key="i">{{ w }}</li>
          </ul></ExpandBody>

          <div class="stage">
            <div v-if="problem" class="state" role="alert">
              <TriangleAlert :size="22" class="warnicon" aria-hidden="true" />
              <h2>{{ problemTitle }}</h2>
              <p class="msg">{{ problem.message }}</p>
              <p class="muted hint">{{ problemHint }}</p>
              <button v-if="problem.kind !== 'param'" type="button" @click="renderScreen()"><RefreshCw :size="14" /> {{ $t('report.tryAgain') }}</button>
            </div>
            <div v-else-if="waiting && !busy" class="state">
              <FileChartColumn :size="22" class="muted" aria-hidden="true" />
              <h2>{{ $t('report.needsValuesTitle') }}</h2>
              <p class="muted hint">{{ $t('report.needsValuesBody') }}</p>
            </div>
            <ReportPages
              v-else
              ref="pagesRef"
              :pages="screen.pages"
              :hotspots="comparing ? [] : screen.hotspots"
              :zoom="zoom"
              :busy="(busy && !from) || loading || awaiting"
              :at-once="!!from"
              :definition="detail?.content ?? null"
              :label="detail ? $t('report.pagesOf', { name: detail.name }) : ''"
              :peer="peerOfToday"
              :end-label="t('reportCompare.todayEnds')"
              :glide="gliding"
              @drawn="compare.todayLanded()"
              @hotspot="onHotspot"
              @page="(n: number) => (currentPage = n)"
              @scale="(s: number) => (scale = s)"
            />
            <ReportCompare
              v-if="comparing && compare.version.value != null"
              ref="compareRef"
              :phase="compare.phase.value"
              :version="compare.version.value"
              :drawing="compare.drawing.value"
              :peer="peerOfThen"
              :zoom="zoom"
              :today="pagesRef?.scroller ?? null"
              :today-label="t('reportCompare.today', { n: detail?.current_version })"
              :then-label="t('reportCompare.then', { n: compare.version.value, date: comparedDate })"
              :at-once="compare.byKeyboard.value"
              @ready="compareReady"
              @done="compare.lineDone()"
            />
          </div>
        </section>
      </template>

      <!-- versions: a drawer over the page -->
      <Teleport to="body">
        <Transition name="veil">
          <div v-if="versionsOpen && !comparing" class="drawer-backdrop" @click="versionsOpen = false" />
        </Transition>
        <Transition name="drawer">
          <aside v-if="versionsOpen" ref="drawerEl" class="drawer" role="dialog" :aria-modal="comparing ? 'false' : 'true'" tabindex="-1" :aria-label="$t('report.versionsTitle')">
            <div class="drawer-head">
              <h2><History :size="15" aria-hidden="true" /> {{ $t('report.versionsTitle') }}</h2>
              <button type="button" class="mini icon" :title="$t('report.close')" :aria-label="$t('report.close')" @click="versionsOpen = false"><X :size="14" /></button>
            </div>
            <p class="muted small">{{ detail?.editable ? $t('report.versionsLead') : $t('report.restoreOnlyEdit') }}</p>
            <p v-if="detail?.editable && cannotCompare" class="muted small">{{ $t('reportCompare.noComment') }}</p>
            <p v-if="versionsError" class="err small" role="alert">{{ versionsError }}</p>
            <div v-else-if="versions === null" class="vsk" aria-busy="true">
              <span v-for="i in 3" :key="i" class="sk" style="width: 100%; height: 46px" />
            </div>
            <ol v-else v-rows="{ fresh: true }" class="versions">
              <li v-for="v in versions" :key="v.version" :data-key="v.version" :class="{ current: v.current, compared: compare.active.value && compare.version.value === v.version }">
                <div class="vtop">
                  <strong>v{{ v.version }}</strong>
                  <span v-if="v.current" class="tag">{{ $t('report.currentVersion') }}</span>
                  <span class="muted small">{{ versionNote(v.note, t) }}</span>
                </div>
                <div class="muted small">{{ fmtx.dateTime(v.created_at) }}<template v-if="v.created_by"> · {{ v.created_by }}</template></div>
                <div v-if="detail?.editable && !v.current" class="vacts">
                  <button
                    v-if="!cannotCompare"
                    type="button"
                    class="mini cmpbtn"
                    :data-compare="v.version"
                    :disabled="restoring != null || (!pageCount && !comparing)"
                    :aria-pressed="compare.active.value && compare.version.value === v.version"
                    :title="$t('reportCompare.compareTitle', { n: v.version })"
                    @click="onCompare(v, $event)"
                  >
                    <LoaderCircle v-if="compare.active.value && compare.version.value === v.version && !compare.drawing.value" :size="12" class="spin" /><Columns2 v-else :size="12" />
                    {{ $t('reportCompare.compare') }}
                  </button>
                  <button type="button" class="mini" :disabled="restoring != null" @click="restore(v)">
                    <LoaderCircle v-if="restoring === v.version" :size="12" class="spin" /><RotateCcw v-else :size="12" />
                    {{ $t('report.restore') }}
                  </button>
                </div>
                <p v-if="compare.refused.value[v.version]" class="err small refused" role="alert">{{ compare.refused.value[v.version] }}</p>
              </li>
            </ol>
          </aside>
        </Transition>
      </Teleport>

      <ReportApiDialog
        v-if="detail"
        :open="apiOpen"
        :report-id="detail.id"
        :report-name="detail.name"
        :params="apiParams"
        :copied="apiCopied"
        @close="apiOpen = false"
        @tokens="openTokens"
      />
      <ApiTokensDialog :open="tokensOpen" @close="tokensOpen = false" />
      <ShareDialog
        v-if="detail && !host && shareOpen"
        :open="shareOpen"
        kind="report"
        :object-id="detail.id"
        :object-name="detail.name"
        :params="apiParams"
        @close="shareOpen = false"
      />
    </div>
  </component>
</template>

<style scoped>
/* the whole window: the pages scroll inside their frame, the bars above stay */
.rv {
  display: flex; flex-direction: column; gap: 10px; min-height: 0;
  height: calc(100dvh - 52px - 44px); min-height: 460px;
}
/* a version beside today's: the sheet is what is looked at, so the values take one short band */
.rv.beside .desc { display: none; }
.rv.beside :deep(.pbar) { align-items: center; padding: 6px 10px; gap: 6px 14px; }
.rv.beside :deep(.pf) { flex-direction: row; align-items: center; gap: 6px; flex: 0 1 auto; min-width: 0; }
.rv.beside :deep(.pf > .sel-trigger), .rv.beside :deep(.pf > .ms), .rv.beside :deep(.pf > input) { width: 150px; }
.rv.beside :deep(.pf .run) { bottom: -3px; }
.rv.beside :deep(.pmsg) { display: none; }
.rv.beside :deep(.pact) { padding-top: 0; }
.page-head { position: relative; display: flex; align-items: center; gap: 12px; min-width: 0; }
.status.from { display: inline-flex; align-items: center; gap: 5px; font-size: 12px; white-space: nowrap; font-variant-numeric: tabular-nums; }
.status.outdated { display: inline-flex; align-items: center; gap: 6px; font-size: 12px; min-width: 0; color: var(--warning); white-space: nowrap; }
/* rendering again behind what is shown: a thread under the header, in the gap, so nothing moves */
.catch-thread { position: absolute; left: 0; right: 0; bottom: -6px; height: 2px; border-radius: 1px; overflow: hidden; pointer-events: none; background: color-mix(in srgb, var(--accent) 16%, transparent); }
.catch-thread i { position: absolute; inset: 0 auto 0 0; width: 30%; border-radius: inherit; background: linear-gradient(90deg, transparent, var(--accent) 60%, var(--accent)); animation: catch-run 1.05s var(--ease-in-out, ease-in-out) infinite; }
@keyframes catch-run { from { transform: translateX(-100%); } to { transform: translateX(335%); } }
.thread-leave-active { transition: opacity 0.3s ease 0.05s; }
.thread-leave-to { opacity: 0; }
@media (prefers-reduced-motion: reduce) { .catch-thread i { animation: none; width: 100%; opacity: 0.5; } }
.page-head h1 { min-width: 0; flex: 0 1 auto; }
.page-head h1 svg { flex-shrink: 0; color: var(--accent); }
.name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.where { font-size: 12.5px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; min-width: 0; flex: 1; }
.head-actions { display: flex; align-items: center; gap: 8px; margin-left: auto; flex-shrink: 0; }
.head-actions button { white-space: nowrap; flex-shrink: 0; }
.tagbtn {
  font-size: 11.5px; padding: 3px 9px; min-height: 26px; color: var(--muted); font-variant-numeric: tabular-nums;
}
.desc { margin: -4px 0 0; font-size: 12.5px; max-width: 110ch; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }

.frame {
  flex: 1; min-height: 0; display: flex; flex-direction: column;
  border: 1px solid var(--border-soft); border-radius: var(--radius); overflow: hidden; background: var(--bg);
}
.tools {
  display: flex; align-items: center; gap: 10px; padding: 6px 10px; min-height: 40px; box-sizing: border-box;
  background: var(--panel); border-bottom: 1px solid var(--border-soft);
}
.nav, .zoom { display: flex; align-items: center; gap: 6px; flex-shrink: 0; }
.nav.off { opacity: 0.55; }
.mid { flex: 1; min-width: 0; display: flex; align-items: center; justify-content: center; gap: 10px; }
.icon { padding: 3px 6px; }
.pageof { display: inline-flex; align-items: center; gap: 6px; font-size: 12.5px; color: var(--muted); white-space: nowrap; }
.pagein {
  width: 3.4em; text-align: center; padding: 3px 4px; font-variant-numeric: tabular-nums; font-size: 12.5px;
}
.pct { min-width: 54px; font-variant-numeric: tabular-nums; font-size: 12px; }
.zoom .on { border-color: var(--accent); background: var(--tint-accent); color: var(--accent-hi); }
.zoom button, .nav button { white-space: nowrap; }
.sep { width: 1px; height: 18px; background: var(--border); margin: 0 2px; }
.status { display: inline-flex; align-items: center; gap: 6px; font-size: 12px; white-space: nowrap; }
.notesbtn { color: var(--warning); border-color: color-mix(in srgb, var(--warning) 40%, var(--border)); white-space: nowrap; }
.notes {
  /* what the layout had to give up (a narrowed column, a value cut, an item past the
     paper's edge): sentences to read, in the text's colour, as many as fit a third of the view */
  margin: 0; padding: 8px 14px 8px 30px; font-size: 12.5px; color: var(--text); line-height: 1.5;
  background: var(--panel); border-bottom: 1px solid var(--border-soft); max-height: 30vh; overflow: auto;
  display: flex; flex-direction: column; gap: 4px; overflow-wrap: anywhere;
}
.notes li::marker { color: var(--warning); }
.stage { flex: 1; min-height: 0; position: relative; display: flex; flex-direction: column; }
.stage > :deep(.rp) { flex: 1; }

.state {
  margin: auto; max-width: 560px; padding: 28px 24px; display: flex; flex-direction: column; align-items: center;
  gap: 8px; text-align: center;
}
.state h2 { margin: 4px 0 0; font-size: 15px; font-weight: 600; }
.state .msg {
  margin: 4px 0 0; padding: 8px 12px; border-radius: var(--radius-control); background: var(--panel); border: 1px solid var(--border-soft);
  font-size: 12.5px; line-height: 1.5; overflow-wrap: anywhere; text-align: left;
}
.state .hint { margin: 0; font-size: 12.5px; line-height: 1.5; max-width: 62ch; }
.state button { margin-top: 6px; }
.warnicon { color: var(--warning); }

.gone { margin: 12vh auto 0; max-width: 520px; display: flex; flex-direction: column; align-items: center; gap: 8px; text-align: center; color: var(--muted); }
.gone h1 { margin: 6px 0 0; font-size: 17px; color: var(--text); }
.gone p { margin: 0; line-height: 1.5; }
.back { margin-top: 8px; color: var(--accent-hi); }

.drawer-backdrop { position: fixed; inset: 0; background: var(--scrim); z-index: 120; }
.drawer {
  position: fixed; top: 0; right: 0; bottom: 0; z-index: 121; width: 360px; max-width: 92vw;
  display: flex; flex-direction: column; gap: 10px; padding: 16px; overflow-y: auto; box-sizing: border-box;
  background: var(--panel); border-left: 1px solid var(--border); box-shadow: var(--shadow-2);
}
.drawer-head { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.drawer-head h2 { margin: 0; font-size: 14px; display: inline-flex; align-items: center; gap: 8px; }
.small { font-size: 12px; margin: 0; line-height: 1.45; }
.err { color: var(--danger); }
.vsk { display: flex; flex-direction: column; gap: 8px; }
.versions { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 8px; }
.versions li { border: 1px solid var(--border-soft); border-radius: var(--radius-control); padding: 8px 10px; display: flex; flex-direction: column; gap: 3px; }
.versions li.current { border-color: var(--accent); }
/* the version on the sheet: a bar of the accent, as the line that shows it */
.versions li.compared { box-shadow: inset 3px 0 0 var(--accent); background: var(--tint-accent); }
.cmpbtn[aria-pressed='true'] { border-color: var(--accent); color: var(--accent-hi); }
.refused { overflow-wrap: anywhere; }
.vtop { display: flex; align-items: center; gap: 7px; flex-wrap: wrap; }
.vacts { display: flex; gap: 6px; margin-top: 4px; }
.vacts .mini { display: inline-flex; align-items: center; gap: 4px; }
/* no room for a sheet beside the drawer (after the rule above, which it has to beat) */
@media (max-width: 899px), (max-height: 619px) { .vacts .cmpbtn { display: none; } }
.tag {
  font-size: 10px; text-transform: uppercase; letter-spacing: 0.04em; padding: 1px 7px;
  border-radius: var(--radius-control); background: var(--panel-2); border: 1px solid var(--border); color: var(--muted);
}

/* narrower: the labels of the secondary actions give way to their icons */
@media (max-width: 1180px) {
  .head-actions .lbl { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
  .zoom .on { padding: 3px 6px; }
}
@media (max-width: 900px) {
  .page-head { flex-wrap: wrap; }
  .head-actions { margin-left: 0; }
  .mid .status { display: none; }
}
@media (max-width: 760px) {
  .rv { height: calc(100dvh - 52px - 32px); }
}
</style>
