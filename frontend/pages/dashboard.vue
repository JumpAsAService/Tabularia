<script setup lang="ts">
// A dashboard on screen (docs/specs/dashboards.md, «On the screen»): its parameters, its grid of
// tiles, the time of the numbers, Refresh, Full screen, Download. It reads the data with the rights of
// whoever opens it, and a tile they may not read says so inside that tile.
//
// - The parameters' values live in the address (`?id=4&region=North`), as a report's: only those
//   that differ from the defaults, `{none}` an optional one emptied; a link opens the same
//   dashboard, Back goes back to the values before. A value chosen in a list, a yes or no and a date
//   apply by themselves (composables/reportAutoApply.ts), unless the dashboard is slow to read.
// - An update that changed a few tiles lights their edges and leaves on them when, until looked at.
// - New numbers are reached from the ones on screen (composables/dashboardMorph.ts): after a value, a
//   read again or a return to the page, never after a click on a chart.
// - A click on a tile filters the others on its dataset (composables/dashboardClicks.ts): it is in
//   the address too, `&click.by_area=Nord-Est`, so that a link holds it and Back undoes it. Only the
//   tiles of that dataset are asked again, and the tile clicked keeps its bars. What the server found
//   comes back in the tile, `chosen`: a value no longer there goes, from the address as well, with no
//   step for Back. A link's click on a tile gone or switched off is left out when the page opens.
// - One request reads every tile; a page, a sort or a closed group asks only that tile, and
//   is not in the address. Only the latest request that asked for a tile counts for it
//   (composables/dashboardTiles.ts): a slow network never puts old numbers over new ones.
// - Download writes the PDF or the image of what is on screen: its parameters, its clicks, its sorts
//   and closed groups. The numbers are the same; the look is a report's, as it is a document.
// - The automatic refresh waits for the interval and a little more, stops with the tab hidden and
//   survives a failure: the last numbers stay, with the time they are from, and the page says so.
// - An AI comment is asked after the tiles it reads have answered, and they do not wait for it: from the
//   same cache, at the moment that says whether it may make a call (docs/specs/ai-comment.md,
//   «When a call is made»). A click goes through the same way as an opening, and only `asked`, the button's,
//   writes after one; the numbers a text was written on bring it back, so Back and Clear all do.
//
// - Opened again in the same tab, it shows what it showed last (composables/screenCache.ts), each tile
//   with the time of its numbers, and reads everything again behind: the definition first, then the tiles.
//
// /dashboard?id=N
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Clock, Download, FolderTree, Image as ImageIcon, LayoutDashboard, LoaderCircle, Maximize, Minimize, PencilRuler, RefreshCw, Share2, TriangleAlert } from 'lucide-vue-next'
import { errMessage } from '~/composables/useApi'
import { useChartTheme } from '~/composables/useChartTheme'
import { dashboardCtx } from '~/composables/dashboardCharts'
import {
  askSourceAgain, beginAsking, changedTiles, emptySlots, marksAfter, oldestRead, pagesAfter, pagesFor, readingData, recalledSlots, refreshPause, tookAnswer, tookFailure, type TileMark, type TileSlots,
} from '~/composables/dashboardTiles'
import { clockOf, dropScreens, keepScreen, keptScreen, screenKey } from '~/composables/screenCache'
import { useFolderPaths } from '~/composables/useFolderPaths'
import { useFormat } from '~/composables/useFormat'
import { commentIds, commentsReading, createComments, type CommentMoment, type CommentSlots } from '~/composables/dashboardComments'
import { dashboardQuery, formOfQuery, useDashboards, valuesInQuery, type DashboardDetail, type TileNumbers } from '~/composables/useDashboards'
import {
  isPlainState, paramsOfForm, stateAfter, useReports, whatListsHold, withChoices,
  type ReportFormValue, type ReportHotspot, type ReportParameter, type ReportState,
} from '~/composables/useReports'
import {
  askedAfterClicks, clickAfter, clickLabel, clickSends, clicksInQuery, clicksQuery, hasFilters, markModelTiles, modelValuesProblem, namingTheDataset, sameClicks, settledClicks, valueText,
  type ClickSide, type ClickValue, type TileClick,
} from '~/composables/dashboardClicks'
import DashboardClicks from '~/components/dashboard/DashboardClicks.vue'
import DashboardGrid from '~/components/dashboard/DashboardGrid.vue'
import ReportParamsBar from '~/components/report/ReportParamsBar.vue'
import AppShell from '~/components/AppShell.vue'
import ShareDialog from '~/components/share/ShareDialog.vue'
import { useViewerHost } from '~/composables/viewerHost'
import { useShareLinks } from '~/composables/shareLinks'
import { SLOW_DASHBOARD_MS, applyAfter, createAutoApply, formAfter, valuesToApply, type ParamControl } from '~/composables/reportAutoApply'
import { pageGoing } from '~/composables/pageGoing'
import { motionPress } from '~/composables/lastPress'
import { useToast } from '~/composables/useToast'
import { WALL_IN_MS, WALL_OUT_MS } from '~/composables/dashboardWall'

const { t, locale } = useI18n()
const route = useRoute()
useHead({ htmlAttrs: { 'data-paper': '' } }) // this page keeps its own hovers (assets/main.css)
const router = useRouter()
// a share link's page hosts this viewer: its object, its address, its APIs (composables/viewerHost.ts)
const host = useViewerHost()
const api = host?.dashboards ?? useDashboards()
const reportsApi = host?.reports ?? useReports()
const here = host?.path ?? '/dashboard'
// the address of some values: on a share link without the object's id, which is the link's
const addressOf = (q: Record<string, any>) => {
  if (!host) return q
  const { id: _id, ...rest } = q
  return rest
}
const shareOpen = ref(false)
const canShare = ref(false)
const fmtx = useFormat()
const folderPaths = useFolderPaths()
const { ui } = useChartTheme()

const dashboardId = ref<number | null>(null)
const detail = ref<DashboardDetail | null>(null)
const loading = ref(true)
const notFound = ref(false)
const loadError = ref('')
// a share link's page knows no folder (and may not ask for them)
const folderPath = computed(() => (detail.value && !host ? folderPaths.pathOf(detail.value.project_id) ?? '' : ''))
// a tile of a model's dataset says which model it reads, and cannot filter by what is not an attribute of it (dashboardClicks.ts)
const tiles = computed(() => markModelTiles(detail.value?.content.tiles ?? [], detail.value?.content.datasets ?? []))
const tileIds = computed(() => tiles.value.map((tile) => tile.id as string))
const ctx = computed(() => dashboardCtx(ui.value, detail.value?.content.locale || 'en', t))
const announce = ref('')
const toast = useToast()

// ── the parameters: the form, and the address ────────────────────────────────
const parameters = ref<ReportParameter[]>([])
const form = ref<Record<string, ReportFormValue>>({})
// the values the tiles are read with: the address's (the form may hold changes not applied yet)
const chosen = ref<Record<string, ReportFormValue>>({})
const fieldErrors = ref<Record<string, string>>({})
const toParams = (values: Record<string, ReportFormValue>) => paramsOfForm(parameters.value, values)
const queryKey = (q: Record<string, unknown>) =>
  JSON.stringify(Object.keys(q).sort().map((k) => [k, Array.isArray(q[k]) ? q[k] : [q[k]]]))

function formFromUrl() {
  const next = formOfQuery(parameters.value, valuesInQuery(route.query))
  form.value = formAfter(form.value, chosen.value, next)
  chosen.value = { ...next }
}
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
  if (dashboardId.value == null || !followsValues.value) return
  const mine = ++choicesSeq
  try {
    const fresh = await api.parameters(dashboardId.value, toParams(form.value))
    if (mine !== choicesSeq) return
    parameters.value = withChoices(parameters.value, fresh)
    const held = whatListsHold(form.value, parameters.value)
    if (held !== form.value) onForm(held)
  } catch { /* the lists keep what they had */ }
}
function onForm(values: Record<string, ReportFormValue>) {
  const changed = parameters.value.filter((p) => JSON.stringify(values[p.name]) !== JSON.stringify(form.value[p.name])).map((p) => p.name)
  form.value = values
  if (changed.length) {
    const errors = { ...fieldErrors.value }
    for (const n of changed) delete errors[n]
    fieldErrors.value = errors
  }
  if (choicesTimer) clearTimeout(choicesTimer)
  choicesTimer = setTimeout(refreshChoices, 400)
}

// values that apply by themselves: not on a share link, whose visitors are anybody, and not where a
// read is slow enough that each choice on the way would be paid for
const slow = ref(false)
const byItself = computed(() => !host && !slow.value)
const pending = ref<string[]>([])
const sent = ref<string[]>([]) // those applied, until their numbers are here
const dirty = computed(() => JSON.stringify(toParams(form.value)) !== JSON.stringify(toParams(chosen.value)))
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
    // a required value still missing: nothing to ask yet, and the focus stays where it is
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
const queryOf = (values: Record<string, ReportFormValue>) =>
  addressOf({ ...dashboardQuery(dashboardId.value!, parameters.value, values), ...clicksQuery(clicks.value) })
// the values go in the address (Back returns to these), then the tiles
function go(q: Record<string, any>, values: Record<string, ReportFormValue>, replace: boolean): boolean | Promise<unknown> {
  if (queryKey(q) !== queryKey(route.query as Record<string, unknown>)) return router[replace ? 'replace' : 'push']({ path: here, query: q })
  chosen.value = { ...values }
  askAll({ changed: false })
  return true
}
// «Apply», the whole form
function apply() {
  auto.cancel()
  const missing = missingRequired()
  if (missing.length) {
    fieldErrors.value = Object.fromEntries(missing.map((n) => [n, t('report.needsValue')]))
    document.getElementById(`rp-field-${missing[0]}`)?.focus()
    return
  }
  if (dashboardId.value == null) return
  written = ''
  go(queryOf(form.value), form.value, false)
}

// ── what a click chose: the address holds it ─────────────────────────────────
const clicks = ref<TileClick[]>([])
const canClick = computed(() => hasFilters(tiles.value))
// what the screen said of a value when it was clicked: a table's other page does not say it any more
const saidOf = new Map<string, string>()
const saidKey = (tile: string, on: ClickSide, value: ClickValue) => `${tile}|${on}|${valueText(value)}`
// why a click was not taken (on a model: the empty group beside other values), said in the strip
const clickNote = ref('')

function addressWith(next: TileClick[]) {
  return addressOf({ ...dashboardQuery(dashboardId.value!, parameters.value, chosen.value), ...clicksQuery(next) })
}
function pick(tile: string, on: ClickSide, value: ClickValue, add: boolean) {
  if (dashboardId.value == null) return
  const answer = slots.value[tile]?.answer
  const said = clickLabel(answer, on, value)
  if (said !== undefined) saidOf.set(saidKey(tile, on, value), said)
  const next = clickAfter(clicks.value, tile, on, value, add)
  if (sameClicks(next, clicks.value)) return
  // the server refuses these on a model (422): the strip says so and nothing is asked
  const chosenHere = next.find((c) => c.tile === tile && c.on === on)
  const refused = tiles.value.find((x) => x.id === tile)?.model != null && chosenHere ? modelValuesProblem(chosenHere.values) : null
  if (refused) {
    clickNote.value = t(refused === 'empty' ? 'dashboard.clickEmptyAlone' : 'dashboard.clickGrid')
    announce.value = clickNote.value
    return
  }
  clickNote.value = ''
  const name = said ?? String(value ?? t('report.emptyGroup'))
  const title = tiles.value.find((x) => x.id === tile)?.title ?? ''
  const still = next.some((c) => c.tile === tile && c.on === on && c.values.some((v) => valueText(v) === valueText(value)))
  announce.value = still ? t('dashboard.clickChosen', { tile: title, value: name }) : t('dashboard.clickRemoved', { tile: title, value: name })
  router.push({ path: here, query: addressWith(next) })
}
function dropClick(tile: string, on: ClickSide) {
  clickNote.value = ''
  announce.value = t('dashboard.clickCleared')
  router.push({ path: here, query: addressWith(clicks.value.filter((c) => !(c.tile === tile && c.on === on))) })
}
function clearClicks() {
  clickNote.value = ''
  announce.value = t('dashboard.clickCleared')
  router.push({ path: here, query: addressWith([]) })
}
// the answer's word on a click: the address follows, with no step for Back and nothing to read again,
// as this answer already counted only what stayed
function settle(answered: Record<string, unknown>) {
  const settled = settledClicks(clicks.value, answered)
  if (!settled) return
  clicks.value = settled
  router.replace({ path: here, query: addressWith(settled) })
}

// ── loading ──────────────────────────────────────────────────────────────────
// what the screen showed, for the next time it opens (never a share link's: its visitors are anybody)
interface Screen {
  detail: DashboardDetail
  parameters: ReportParameter[]
  values: string
  slots: TileSlots
  pages: Record<string, number>
  view: ReportState
  comments: CommentSlots
  canShare: boolean
}
let onShow: Screen | null = null // the one being written for this address
let turn = 0 // moves when the address does: a load still on its way then leaves the screen alone
const keyHere = () => (!host && dashboardId.value != null && route.path === here ? screenKey('dashboard', dashboardId.value, route.query) : '')
// only a screen whole and true: nothing on its way, nothing left over from a read that failed
function remember(key: string) {
  const all = Object.values(slots.value)
  if (!key || !detail.value || waiting.value || problem.value || !all.length) return
  if (all.some((s) => !s.answer || s.waiting || s.trouble || s.before || ('error' in s.answer && s.answer.code === 'request'))) return
  onShow = {
    detail: detail.value, parameters: parameters.value, values: JSON.stringify(toParams(chosen.value)),
    slots: slots.value, pages: pages.value, view: viewState.value, comments: commentSlots.value, canShare: canShare.value,
  }
  keepScreen(key, onShow)
}
function recall(kept: Screen) {
  detail.value = kept.detail
  parameters.value = kept.parameters
  formFromUrl()
  clicks.value = clicksInQuery(route.query, markModelTiles(kept.detail.content.tiles, kept.detail.content.datasets))
  pages.value = kept.pages
  viewState.value = kept.view
  slots.value = recalledSlots(kept.slots)
  commentSlots.value = kept.comments
  canShare.value = kept.canShare
  announce.value = t('recall.numbers', { time: clockOf(oldestRead(readingData(kept.slots, tiles.value)), locale.value) })
  unsaid = true
}

async function load() {
  const id = host ? host.objectId : Number(route.query.id)
  const known = Number.isInteger(id) && id > 0
  dashboardId.value = known ? id : null
  stopAsking()
  stopRefreshing()
  forgetComments()
  onShow = null
  marks.value = {}
  auto.cancel()
  slow.value = false
  sent.value = []
  written = ''
  unsaid = false
  detail.value = null
  parameters.value = []
  form.value = {}
  chosen.value = {}
  clicks.value = []
  saidOf.clear()
  slots.value = {}
  pages.value = {}
  viewState.value = { items: {} }
  problem.value = ''
  waiting.value = false
  refreshFailedAt.value = null
  notFound.value = false
  loadError.value = ''
  canShare.value = false
  if (!known) {
    notFound.value = true
    loading.value = false
    return
  }
  const kept = keyHere() ? keptScreen<Screen>(keyHere()) : undefined
  if (kept) recall(kept)
  loading.value = !kept
  const mine = turn
  const overtaken = () => left || dashboardId.value !== id || turn !== mine
  try {
    const openedAt = route.fullPath
    // both at once: the form is not a round trip behind the grid
    const asked = api.parameters(id)
    asked.catch(() => { /* awaited below, when the dashboard has parameters */ })
    const found = await api.get(id)
    if (left || dashboardId.value !== id) return
    // saved since it was last on screen: its numbers may not be this definition's
    const changed = !!kept && (found.current_version !== kept.detail.current_version || found.updated_at !== kept.detail.updated_at)
    if (!kept || changed || JSON.stringify(found) !== JSON.stringify(detail.value)) detail.value = found
    if (!kept || changed) slots.value = emptySlots(found.content.tiles.map((tile) => tile.id))
    if (changed) forgetComments()
    // the audit and the count of who reads it, once per opening; never in the way of reading
    api.opened(id).catch(() => {})
    // the Share button: an administrator, or MANAGE on the folder, with the feature on
    if (!host) useShareLinks().of('dashboard', id).then((i) => { canShare.value = i.can_create }, () => {})
    let params: ReportParameter[] = []
    if (found.parameters) {
      params = await asked
      if (left || dashboardId.value !== id) return
      // the choices that follow a value given in the link (only the lists: that answer has the
      // link's values as its defaults)
      const given = valuesInQuery(route.query)
      const named = Object.fromEntries(Object.entries(given).filter(([k]) => params.some((p) => p.name === k)))
      if (Object.keys(named).length && params.length > 1) {
        try { params = withChoices(params, await api.parameters(id, named)) } catch { /* the first answer holds */ }
      }
    }
    // another value chosen while this was on its way: that reading is the one that counts
    if (overtaken()) return
    if (!kept || JSON.stringify(params) !== JSON.stringify(parameters.value)) parameters.value = params
    formFromUrl()
    // the address moved while this was loading: the lists that follow a value are those of its values
    if (route.fullPath !== openedAt) refreshChoices()
    clicks.value = clicksInQuery(route.query, markModelTiles(found.content.tiles, found.content.datasets))
    // an old link: what it says of a tile gone or switched off leaves the address as well
    const inAddress = route.query as Record<string, unknown>
    const clean = { ...Object.fromEntries(Object.entries(inAddress).filter(([k]) => !k.startsWith('click.'))), ...clicksQuery(clicks.value) }
    if (queryKey(clean) !== queryKey(inAddress)) router.replace({ path: here, query: clean as Record<string, string> })
    // a default that moved since (a date of today): the numbers of before answer another question
    const moved = !!kept && JSON.stringify(toParams(chosen.value)) !== kept.values
    if (moved) slots.value = emptySlots(tileIds.value)
    showTiles(!kept || changed || moved)
  } catch (e: any) {
    if (left || dashboardId.value !== id) return
    if ((e?.response?.status ?? e?.statusCode) === 404) gone()
    else if (!kept) loadError.value = errMessage(e)
    else if (!overtaken()) {
      // what was on screen stays, and says it could not be read again
      const at = ++seq
      slots.value = tookFailure(beginAsking(slots.value, tileIds.value, at, false), at, errMessage(e), { keep: true })
      refreshFailedAt.value = new Date().toISOString()
    }
  } finally {
    if (dashboardId.value === id) loading.value = false
  }
}
// gone, or no longer for this person: nothing of it stays
function gone() {
  stopRefreshing()
  if (dashboardId.value != null) dropScreens('dashboard', dashboardId.value)
  detail.value = null
  notFound.value = true
  announce.value = ''
}

// the tiles need every required value: without one, the form asks for it first
const waiting = ref(false)
function showTiles(changed: boolean) {
  if (!tiles.value.length) return
  problem.value = ''
  waiting.value = missingRequired(chosen.value).length > 0
  if (waiting.value) {
    stopAsking()
    stopRefreshing()
    forgetComments()
    slots.value = emptySlots(tileIds.value)
    return
  }
  askAll({ changed })
}

watch(() => route.fullPath, () => {
  // another page's address is not this page's business: no «not found» on the way out
  if (route.path !== here) return
  const id = host ? host.objectId : Number(route.query.id)
  if (id !== dashboardId.value) {
    load()
    return
  }
  // still loading: load() reads the address at its end, and this one is it
  if (!detail.value || loading.value) return
  turn++
  const paramsBefore = JSON.stringify(toParams(chosen.value))
  const clicksBefore = clicks.value
  if (queryKey(route.query as Record<string, unknown>) !== written) written = ''
  formFromUrl()
  fieldErrors.value = {}
  const clicksNow = clicksInQuery(route.query, tiles.value)
  const sameValues = JSON.stringify(toParams(chosen.value)) === paramsBefore
  clicks.value = clicksNow
  if (sameValues && sameClicks(clicksBefore, clicksNow)) return // the address caught up with the screen
  if (sameValues && !waiting.value) {
    // only a click: the tiles it changes; a table it filters goes back to its first page
    const { ids, still } = askedAfterClicks(namingTheDataset(tiles.value, detail.value.content.datasets), clicksBefore, clicksNow)
    const turned = { ...pages.value }
    for (const id of ids) if (!still.includes(id)) delete turned[id]
    pages.value = turned
    if (ids.length) {
      for (const id of ids) if (!still.includes(id)) seen(id)
      byClick.value = true
      // the numbers its text speaks of are going: it goes at once, and the button or a text kept come after them
      const touched = commentsReading(tiles.value, ids)
      comments.blank(touched)
      const turn = owe(touched, 'open')
      ask(ids, { changed: true, still }).then(() => payComments(turn))
    }
    return
  }
  refreshChoices()
  pages.value = {}
  marks.value = {}
  showTiles(true)
})

// ── the numbers ──────────────────────────────────────────────────────────────
// not deep: an answer is never changed, only replaced, and a chart's thousands of numbers need no proxies
const slots = shallowRef<TileSlots>({})
const pages = ref<Record<string, number>>({})
const viewState = ref<ReportState>({ items: {} })
const problem = ref('') // a value of the form the server refused: no tile can answer
const asking = ref(0) // requests for the whole dashboard on their way
const byClick = ref(false) // the numbers on their way answer a click: the charts do not move for it
const refreshFailedAt = ref<string | null>(null)
const reading = computed(() => readingData(slots.value, tiles.value))
const oldest = computed(() => oldestRead(reading.value))
// numbers of the last time the page was open, still being read again
const catching = computed(() => Object.values(reading.value).some((s) => s.before))
const troubled = computed(() => Object.values(reading.value).filter((s) => s.trouble).length)
// a new question on its way: the form's button says so; the same numbers read again do not stop it
const applying = computed(() => Object.values(slots.value).some((s) => s.waiting === 'new'))
// a value chosen and not yet asked for: the numbers on screen are already not its answer
const awaiting = computed(() => !!pending.value.length && dirty.value)
const running = computed(() => (applying.value ? [...pending.value, ...sent.value] : pending.value))
let seq = 0
const inFlight = new Map<number, { ids: string[]; controller: AbortController }>()

const isAbort = (e: any) => e?.name === 'AbortError' || e?.cause?.name === 'AbortError'

function answeredByItself(answered: boolean) {
  sent.value = []
  if (unsaid) announce.value = answered ? t('dashboard.updated') : ''
  unsaid = false
}

function stopAsking() {
  for (const { controller } of inFlight.values()) controller.abort()
  inFlight.clear()
  asking.value = 0
}

/** Asks for some tiles, or all of them (`null`). `changed`: another question than the numbers on
 *  screen answer. What the answer brings counts only for the tiles this is still the latest
 *  request of; a request none of its tiles is waiting for any more is dropped. True when an answer came. */
async function ask(ids: string[] | null, how: { changed: boolean; refresh?: boolean; still?: string[] }): Promise<number> {
  const id = dashboardId.value
  if (id == null) return 0
  // (callers count on this number being taken before anything is awaited)
  const mine = ++seq
  const key = keyHere()
  const asked = ids ?? tileIds.value
  slots.value = beginAsking(slots.value, asked, mine, how.changed, how.still)
  for (const [other, request] of inFlight) {
    if (request.ids.every((tile) => slots.value[tile]?.asked !== other)) {
      request.controller.abort()
      inFlight.delete(other)
    }
  }
  const controller = new AbortController()
  inFlight.set(mine, { ids: asked, controller })
  if (!ids) asking.value++
  const started = Date.now()
  try {
    const answer = await api.data(id, {
      params: toParams(chosen.value),
      ...(ids ? { tiles: ids } : {}),
      page: pagesFor(pages.value, ids),
      state: isPlainState(viewState.value) ? null : viewState.value,
      clicks: clickSends(clicks.value),
      refresh: !!how.refresh,
    }, controller.signal)
    if (controller.signal.aborted || dashboardId.value !== id) return 0
    if (!ids && Date.now() - started > SLOW_DASHBOARD_MS && Object.values(answer.tiles).some((a) => !('error' in a) && !a.cached)) slow.value = true
    slots.value = tookAnswer(slots.value, mine, answer.tiles, { keep: !how.changed, still: how.still })
    pages.value = pagesAfter(pages.value, slots.value, mine, answer.tiles)
    settle(Object.fromEntries(Object.entries(answer.tiles).filter(([tile]) => slots.value[tile]?.asked === mine)))
    if (!ids) {
      refreshFailedAt.value = null
      problem.value = ''
      answeredByItself(true)
    }
    remember(key)
    return mine
  } catch (e: any) {
    if (isAbort(e) || dashboardId.value !== id) return 0
    const status = e?.response?.status ?? e?.statusCode
    const detailOf = e?.data?.detail
    if (status === 404) {
      gone()
      return 0
    }
    if (how.changed && status === 400 && typeof detailOf?.parameter === 'string') {
      // a value that does not fit: the form says which, and the numbers of the values before go
      fieldErrors.value = { ...fieldErrors.value, [detailOf.parameter]: errMessage(e) }
      problem.value = errMessage(e)
      slots.value = emptySlots(tileIds.value)
      answeredByItself(false)
      return 0
    }
    if (!ids) answeredByItself(false)
    slots.value = tookFailure(slots.value, mine, errMessage(e), { keep: !how.changed, still: how.still })
    if (!ids && !how.changed) refreshFailedAt.value = new Date().toISOString()
    return 0
  } finally {
    inFlight.delete(mine)
    if (!ids) asking.value = Math.max(0, asking.value - 1)
  }
}

async function askAll(how: { changed: boolean; refresh?: boolean }) {
  byClick.value = false
  const every = commentIds(tiles.value)
  if (how.changed) comments.blank(every) // other values: other numbers, and not a word about them yet
  const turn = owe(every, 'open')
  const answered = await ask(null, how)
  scheduleRefresh()
  if (answered) payComments(turn)
  return answered
}

// ── the AI comments ──────────────────────────────────────────────────────────
const commentSlots = shallowRef<CommentSlots>({})
// ── what an update changed ───────────────────────────────────────────────────
const marks = ref<Record<string, TileMark>>({})
const hour = ref<HTMLElement | null>(null)
let updates = 0
const titleOf = (id: string) => {
  const answer = slots.value[id]?.answer as TileNumbers | null
  const tile = tiles.value.find((x) => x.id === id)
  return answer?.title || tile?.title || tile?.label || id
}
/** After an update (the timer's, or Refresh): marks, the time of the header moving once, and what to say.
 *  `asked`: the update's own requests, as a tile a click or a sort asked meanwhile changed for that. */
function tellChanges(before: TileSlots, asked: number[]): string {
  const news = changedTiles(before, reading.value, asked)
  if (!news.changed.length) return ''
  marks.value = marksAfter(marks.value, slots.value, news, ++updates)
  if (!window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
    nextTick(() => hour.value?.animate?.([{ opacity: 0.2, transform: 'translateY(6px)' }, { opacity: 1, transform: 'none' }], { duration: 220, easing: 'cubic-bezier(0.16, 1, 0.3, 1)' }))
  }
  const n = news.changed.length
  return news.lit.length ? t('tileNews.lit', { n, titles: news.lit.map(titleOf).join(', ') }, n) : t('tileNews.many', { n }, n)
}
function seen(id: string) {
  if (!marks.value[id]) return
  const { [id]: _seen, ...rest } = marks.value
  marks.value = rest
}

const comments = createComments({
  slots: () => commentSlots.value,
  setSlots: (s) => {
    commentSlots.value = s
    // a text that came after its numbers belongs to the screen kept with them
    if (onShow && onShow.slots === slots.value) onShow.comments = s
  },
  hidden: () => document.hidden,
  call: (tile, moment, signal) => api.comment(dashboardId.value!, { tile, moment, params: toParams(chosen.value), clicks: clickSends(clicks.value) }, signal),
  failed: () => t('dashboard.commentUnavailable'),
  wrote: (id) => {
    const said = commentSlots.value[id]?.answer
    announce.value = said?.state === 'ready' ? t('dashboard.commentDone') : said?.message ?? ''
  },
})
// what is to be asked once the tiles have answered: the latest turn does, whichever numbers came first
let commentTurn = 0
const owed = new Map<string, CommentMoment>()
function owe(ids: string[], moment: CommentMoment) {
  for (const id of ids) if (owed.get(id) !== 'open') owed.set(id, moment)
  return ++commentTurn
}
function payComments(turn: number) {
  if (turn !== commentTurn || left) return
  for (const [id, moment] of owed) {
    const said = slots.value[id]?.answer
    // hidden by its own condition: nobody sees it, so nothing is written for it
    if (!(said && !('error' in said) && said.hidden)) comments.ask([id], moment)
  }
  owed.clear()
}
function forgetComments() {
  comments.stop()
  owed.clear()
  commentTurn++
  commentSlots.value = {}
}
function askComment(id: string) {
  announce.value = t('dashboard.commentLoading')
  comments.ask([id], 'asked')
}

// Refresh, by hand: the server reads again at most every 10 seconds per dashboard, for everyone;
// past that the answer is what is kept, without an error
// ── the file ─────────────────────────────────────────────────────────────────
// what is on screen, as a document: one at a time, so a second click starts nothing
const downloading = ref<'' | 'pdf' | 'png'>('')
const canDownload = computed(() => !downloading.value && !!tiles.value.length && !waiting.value && !problem.value)
async function download(format: 'pdf' | 'png') {
  if (dashboardId.value == null || !canDownload.value) return
  downloading.value = format
  announce.value = t('dashboard.downloadPreparing')
  try {
    const { task_id } = await api.render(dashboardId.value, {
      format, params: toParams(chosen.value), clicks: clickSends(clicks.value), state: isPlainState(viewState.value) ? null : viewState.value,
    })
    const outcome = await reportsApi.followRender(task_id)
    outcome.download()
    // the toast says it to the screen reader too: not twice
    announce.value = ''
    toast.success(t('dashboard.downloadReady'), { key: 'dashboard-file' })
  } catch (e) {
    announce.value = ''
    // an error stays until it is closed; asked again, its place is taken by what happens then
    toast.error(t(format === 'pdf' ? 'dashboard.downloadPdfFailed' : 'dashboard.downloadImageFailed', { error: errMessage(e) }), { key: 'dashboard-file' })
  } finally {
    downloading.value = ''
  }
}

async function refreshNow() {
  if (asking.value || waiting.value) return
  const before = reading.value
  const mine = seq + 1
  if (await askAll({ changed: false, refresh: true })) announce.value = tellChanges(before, [mine]) || t('dashboard.updated')
}

// a tile's own actions: only that tile is asked for
function retryTile(id: string) {
  const turn = owe([...commentIds(tiles.value).filter((c) => c === id), ...commentsReading(tiles.value, [id])], 'open')
  ask([id], { changed: false }).then(() => payComments(turn))
}
function changeView(id: string, hot: Pick<ReportHotspot, 'kind' | 'column' | 'key' | 'closed'>, keepPage: boolean) {
  seen(id)
  viewState.value = stateAfter(viewState.value, { ...hot, item: id } as ReportHotspot)
  if (!keepPage) pages.value = { ...pages.value, [id]: 0 }
  ask([id], { changed: true })
}
function sortTile(id: string, column: number) {
  changeView(id, { kind: 'sort', column } as any, false)
  const sort = viewState.value.items[id]?.sort
  const answer = slots.value[id]?.answer as TileNumbers | null
  const name = answer?.columns?.[column]?.header ?? t('report.columnN', { n: column + 1 })
  announce.value = sort ? t(sort.dir === 'asc' ? 'report.sortedAsc' : 'report.sortedDesc', { name }) : t('report.sortCleared')
}
function toggleGroup(id: string, key: unknown[], closed: boolean) {
  changeView(id, { kind: 'toggle', key, closed } as any, true)
  const name = String(key[key.length - 1] ?? t('report.emptyGroup'))
  announce.value = t(closed ? 'report.groupOpened' : 'report.groupClosed', { name })
}
function pageTile(id: string, page: number) {
  seen(id)
  pages.value = { ...pages.value, [id]: Math.max(0, page) }
  ask([id], { changed: true })
}

// ── the automatic refresh ────────────────────────────────────────────────────
const interval = computed(() => detail.value?.content.refresh_seconds ?? 0)
let refreshTimer: ReturnType<typeof setTimeout> | null = null
let dueAt = 0
let left = false // the page is gone: an answer on its way must not arm the timer again

function stopRefreshing() {
  if (refreshTimer) clearTimeout(refreshTimer)
  refreshTimer = null
  dueAt = 0
}
function scheduleRefresh() {
  stopRefreshing()
  if (left || !interval.value || !detail.value || waiting.value) return
  arm(refreshPause(interval.value))
}
function arm(pause: number) {
  dueAt = Date.now() + pause
  if (refreshTimer) clearTimeout(refreshTimer)
  // with the tab hidden nothing is armed: it would read for no one
  refreshTimer = document.hidden ? null : setTimeout(tick, pause)
}
async function tick() {
  refreshTimer = null
  if (left || document.hidden || !detail.value) return
  if (asking.value) { // someone asked just now: that answer is this tick's
    scheduleRefresh()
    return
  }
  const before = reading.value
  byClick.value = false
  const mine = [seq + 1]
  if (await ask(null, { changed: false })) {
    if (askSourceAgain(before, reading.value)) {
      mine.push(seq + 1)
      await ask(null, { changed: false, refresh: true })
    }
    const said = tellChanges(before, mine)
    if (said) announce.value = said
    payComments(owe(commentIds(tiles.value), 'refresh'))
  }
  scheduleRefresh()
}
function onVisibility() {
  if (document.hidden) {
    if (refreshTimer) clearTimeout(refreshTimer)
    refreshTimer = null
  } else if (interval.value && detail.value && !waiting.value && dueAt) {
    // back in sight: what was due while nobody looked, in a moment and not all together
    arm(Math.max(dueAt - Date.now(), 0) + Math.round(Math.random() * 2000))
  }
  if (!document.hidden) comments.resume()
}
const everyLabel = computed(() => {
  const s = interval.value
  if (!s) return ''
  return s % 60 === 0 ? t('dashboard.everyMinutes', { n: s / 60 }, s / 60) : t('dashboard.everySeconds', { n: s })
})
const timeOf = (iso: string | null) => (iso ? fmtx.dateTime(iso, { seconds: true }) : '')

// ── full screen, for a wall ──────────────────────────────────────────────────
const wall = ref(false)
const exitBtn = ref<HTMLButtonElement | null>(null)
const enterBtn = ref<HTMLButtonElement | null>(null)
const grid = ref<InstanceType<typeof DashboardGrid> | null>(null)
let inBrowserFullScreen = false
// for a press, the tiles travel between the two (composables/dashboardWall.ts) and the rest fades;
// Esc, a key and reduced motion change at once
const root = ref<HTMLElement | null>(null)
const passing = ref<'' | 'coming' | 'going'>('')
let passingTimer: ReturnType<typeof setTimeout> | null = null
let screenTimer: ReturnType<typeof setTimeout> | null = null // the browser's own full screen, after the travel
function pass(how: 'coming' | 'going' | '', ms = 0) {
  if (passingTimer) clearTimeout(passingTimer)
  if (root.value) root.value.style.overflow = ''
  passing.value = how
  passingTimer = how ? setTimeout(() => pass(''), ms) : null
}
function screenAfter(ms: number, change: () => void) {
  if (screenTimer) clearTimeout(screenTimer)
  screenTimer = ms ? setTimeout(change, ms) : null
  if (!ms) change()
}
// the page covers the window either way; where the browser agrees, the screen too
async function askFullScreen() {
  try {
    await document.documentElement.requestFullscreen?.()
    inBrowserFullScreen = wall.value && !!document.fullscreenElement
    if (!wall.value) exitFullScreen() // left while the browser was deciding
  } catch { /* the window it is */ }
}
function exitFullScreen() {
  if (document.fullscreenElement) document.exitFullscreen().catch(() => {})
}
function enterWall() {
  const travel = motionPress() ? grid.value?.travel(WALL_IN_MS) : null
  pass(travel ? 'coming' : '', WALL_IN_MS)
  wall.value = true
  nextTick(() => {
    exitBtn.value?.focus()
    if (!travel) return
    // tiles on their way up reach below the window: no scroll bar for that, where the wall has none
    const box = root.value
    if (box && box.scrollHeight <= box.clientHeight) box.style.overflow = 'hidden'
    travel()
  })
  // asked once the tiles are there: the browser's switch would cover their way (the press still counts)
  screenAfter(travel ? WALL_IN_MS : 0, askFullScreen)
}
function leaveWall(focusBack = true, moving = !!motionPress()) {
  if (!wall.value) return
  const travel = moving ? grid.value?.travel(WALL_OUT_MS) : null
  pass(travel ? 'going' : '', WALL_OUT_MS)
  wall.value = false
  inBrowserFullScreen = false
  screenAfter(travel ? WALL_OUT_MS : 0, exitFullScreen)
  // the app's bar, which the wall covered, comes back with the rest and not all at once
  if (travel) document.querySelector('.topbar')?.animate([{ opacity: 0 }, { opacity: 1 }], { duration: WALL_OUT_MS, easing: 'ease-out' })
  nextTick(() => {
    if (focusBack) enterBtn.value?.focus()
    travel?.()
  })
}
function onFullScreenChange() {
  if (!inBrowserFullScreen || document.fullscreenElement) return
  // Esc is the browser's here, and never reaches the large tile: it goes too, and the focus goes to it
  leaveWall(!grid.value?.shut(), false)
}
function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape' && wall.value) leaveWall(true, false)
}

// ── the page's life ──────────────────────────────────────────────────────────
onMounted(() => {
  document.addEventListener('visibilitychange', onVisibility)
  document.addEventListener('fullscreenchange', onFullScreenChange)
  document.addEventListener('keydown', onKey)
  if (!host) folderPaths.load()
  load()
})
onBeforeUnmount(() => {
  left = true
  auto.cancel()
  stopAsking()
  stopRefreshing()
  comments.stop()
  if (choicesTimer) clearTimeout(choicesTimer)
  if (passingTimer) clearTimeout(passingTimer)
  if (screenTimer) clearTimeout(screenTimer)
  document.removeEventListener('visibilitychange', onVisibility)
  document.removeEventListener('fullscreenchange', onFullScreenChange)
  document.removeEventListener('keydown', onKey)
  if (document.fullscreenElement) document.exitFullscreen().catch(() => {})
})
</script>

<template>
  <component :is="host ? 'div' : AppShell" v-bind="host ? { class: 'hosted' } : { fluid: true }">
    <div ref="root" class="dv" :class="[passing, { wall }]">
      <!-- a dashboard that is not there, or not for this person: the same answer -->
      <div v-if="notFound" class="gone" role="alert">
        <LayoutDashboard :size="28" aria-hidden="true" />
        <h1>{{ $t('dashboard.notFoundTitle') }}</h1>
        <p>{{ $t('dashboard.notFoundBody') }}</p>
        <NuxtLink v-if="!host" to="/explore" class="back">{{ $t('dashboard.backToExplore') }}</NuxtLink>
      </div>
      <div v-else-if="loadError" class="gone" role="alert">
        <TriangleAlert :size="28" aria-hidden="true" />
        <h1>{{ $t('dashboard.loadFailed') }}</h1>
        <p>{{ loadError }}</p>
        <button type="button" class="retry" @click="load"><RefreshCw :size="14" aria-hidden="true" /> {{ $t('dashboard.tryAgain') }}</button>
      </div>

      <template v-else-if="detail">
        <header class="head">
          <h1 :title="detail.name"><LayoutDashboard :size="18" aria-hidden="true" /><span class="name">{{ detail.name }}</span></h1>
          <NuxtLink v-if="folderPath && !wall" :to="`/explore?folder=${detail.project_id}`" class="where">
            <FolderTree :size="13" aria-hidden="true" /> {{ folderPath }}
          </NuxtLink>
          <div class="actions">
            <span v-if="oldest" class="when" :class="{ catching }" :title="$t('dashboard.dataFromTitle')">
              <Clock :size="13" aria-hidden="true" />
              <span ref="hour" class="hour">{{ catching ? $t('recall.numbers', { time: clockOf(oldest, locale) }) : $t('dashboard.dataFrom', { time: timeOf(oldest) }) }}</span>
            </span>
            <span v-if="everyLabel && !wall" class="every">{{ everyLabel }}</span>
            <template v-if="!wall">
              <button type="button" :disabled="!!asking || waiting || !tiles.length" :title="$t('dashboard.refreshTitle')" @click="refreshNow">
                <LoaderCircle v-if="asking" :size="14" class="spin" aria-hidden="true" /><RefreshCw v-else :size="14" aria-hidden="true" />
                <span class="lbl">{{ $t('dashboard.refresh') }}</span>
              </button>
              <button ref="enterBtn" type="button" :disabled="!tiles.length" :title="$t('dashboard.fullScreenTitle')" @click="enterWall">
                <Maximize :size="14" aria-hidden="true" />
                <span class="lbl">{{ $t('dashboard.fullScreen') }}</span>
              </button>
              <button v-if="canShare && !host" type="button" :title="$t('share.shareTitle')" @click="shareOpen = true">
                <Share2 :size="14" aria-hidden="true" />
                <span class="lbl">{{ $t('share.share') }}</span>
              </button>
              <button v-if="detail.editable" type="button" class="primary" :title="$t('dashboard.editTitle')" @click="navigateTo(`/dashboard-design?id=${detail.id}`)">
                <PencilRuler :size="14" aria-hidden="true" />
                <span class="lbl">{{ $t('dashboard.edit') }}</span>
              </button>
              <button v-if="!host || host.downloads.includes('pdf')" type="button" :disabled="!canDownload && downloading !== 'pdf'" :aria-disabled="downloading === 'pdf' || undefined" :aria-busy="downloading === 'pdf'" :title="downloading === 'pdf' ? $t('dashboard.downloadPreparing') : $t('dashboard.downloadPdfTitle')" :aria-label="$t('dashboard.downloadPdfTitle')" @click="download('pdf')">
                <LoaderCircle v-if="downloading === 'pdf'" :size="14" class="spin" aria-hidden="true" /><Download v-else :size="14" aria-hidden="true" />
                <span class="lbl">PDF</span>
              </button>
              <button v-if="!host || host.downloads.includes('png')" type="button" :disabled="!canDownload && downloading !== 'png'" :aria-disabled="downloading === 'png' || undefined" :aria-busy="downloading === 'png'" :title="downloading === 'png' ? $t('dashboard.downloadPreparing') : $t('dashboard.downloadImageTitle')" :aria-label="$t('dashboard.downloadImageTitle')" @click="download('png')">
                <LoaderCircle v-if="downloading === 'png'" :size="14" class="spin" aria-hidden="true" /><ImageIcon v-else :size="14" aria-hidden="true" />
                <span class="lbl">{{ $t('dashboard.downloadImage') }}</span>
              </button>
            </template>
            <button v-else ref="exitBtn" type="button" class="mini leave" :title="$t('dashboard.leaveFullScreen')" :aria-label="$t('dashboard.leaveFullScreen')" @click="leaveWall()">
              <Minimize :size="14" aria-hidden="true" />
            </button>
          </div>
          <Transition name="thread"><span v-if="catching" class="catch-thread" aria-hidden="true"><i /></span></Transition>
        </header>
        <span class="sr-only" role="status" aria-live="polite">{{ announce }}</span>
        <p v-if="detail.description && !wall" class="description">{{ detail.description }}</p>

        <p v-if="refreshFailedAt" class="notice" role="status">
          <TriangleAlert :size="14" aria-hidden="true" />
          <span>{{ oldest ? $t('dashboard.refreshFailed', { at: timeOf(refreshFailedAt), time: timeOf(oldest) }) : $t('dashboard.refreshFailedNoNumbers', { at: timeOf(refreshFailedAt) }) }}</span>
          <button v-if="!wall" type="button" class="mini" :disabled="!!asking" @click="refreshNow">{{ $t('dashboard.tryAgain') }}</button>
        </p>
        <p v-else-if="troubled" class="notice" role="status">
          <TriangleAlert :size="14" aria-hidden="true" />
          <span>{{ $t('dashboard.tilesOlder', { n: troubled }, troubled) }}</span>
        </p>

        <ReportParamsBar
          v-if="parameters.length && !wall"
          data-tour="dashboard-filters"
          :parameters="parameters"
          :model-value="form"
          :errors="fieldErrors"
          :busy="applying"
          :submit-label="$t('dashboard.apply')"
          :running="running"
          :quiet="byItself && !dirty"
          :note="host ? undefined : $t('autoApply.slowDashboard')"
          :slow="slow"
          @update:model-value="onForm"
          @commit="commit"
          @hold="auto.hold"
          @submit="apply()"
        />

        <DashboardClicks
          v-if="canClick && !waiting && !problem"
          :clicks="clicks"
          :tiles="tiles"
          :slots="slots"
          :said-of="saidOf"
          :note="clickNote"
          :hint="!wall"
          @remove="dropClick"
          @clear="clearClicks"
        />

        <div v-if="!tiles.length" class="empty">
          <LayoutDashboard :size="32" aria-hidden="true" />
          <h2>{{ $t('dashboard.emptyTitle') }}</h2>
          <p>{{ $t('dashboard.emptyBody') }}</p>
        </div>
        <div v-else-if="problem" class="state" role="alert">
          <TriangleAlert :size="22" class="warnicon" aria-hidden="true" />
          <h2>{{ $t('dashboard.badValueTitle') }}</h2>
          <p>{{ problem }}</p>
        </div>
        <div v-else-if="waiting" class="state">
          <LayoutDashboard :size="22" aria-hidden="true" />
          <h2>{{ $t('dashboard.needsValuesTitle') }}</h2>
          <p>{{ $t('dashboard.needsValuesBody') }}</p>
        </div>
        <DashboardGrid
          v-else
          ref="grid"
          data-tour="dashboard-tiles"
          expandable
          :lively="!byClick"
          :marks="marks"
          @seen="seen"
          :tiles="tiles"
          :slots="slots"
          :ctx="ctx"
          :said-above="!!refreshFailedAt"
          :awaiting="awaiting"
          :clicks="clicks"
          :comments="commentSlots"
          @pick="pick"
          @retry="retryTile"
          @sort="sortTile"
          @toggle="toggleGroup"
          @page="pageTile"
          @ask-comment="askComment"
        />
      </template>

      <p v-else-if="loading" class="loading" role="status">{{ $t('dashboard.loading') }}</p>
      <ShareDialog
        v-if="detail && !host && shareOpen"
        :open="shareOpen"
        kind="dashboard"
        :object-id="detail.id"
        :object-name="detail.name"
        :params="toParams(chosen)"
        @close="shareOpen = false"
      />
    </div>
  </component>
</template>

<style scoped>
.dv { display: flex; flex-direction: column; gap: 10px; min-width: 0; }
.head { position: relative; display: flex; align-items: center; gap: 12px; flex-wrap: wrap; min-width: 0; }
/* the size of every page's title (main.css, PAGE HEAD): this head is the viewer's own, with the same title */
.head h1 { display: flex; align-items: center; gap: 9px; margin: 0; font-size: 19px; font-weight: 700; min-width: 0; color: var(--text); }
.head h1 svg { flex-shrink: 0; color: var(--accent); }
.name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.where { display: inline-flex; align-items: center; gap: 5px; font-size: 12px; color: var(--muted); }
.where:hover { color: var(--text); }
.actions { display: flex; align-items: center; gap: 8px; margin-left: auto; flex-wrap: wrap; justify-content: flex-end; }
.actions button { display: inline-flex; align-items: center; gap: 6px; white-space: nowrap; }
.when, .every { display: inline-flex; align-items: center; gap: 5px; font-size: 12px; color: var(--muted); font-variant-numeric: tabular-nums; white-space: nowrap; }
.every::before { content: "·"; margin-right: 3px; }
.when.catching { color: var(--text); }
.hour { display: inline-block; }
/* reading again behind what is shown: a thread under the header, in the gap, so nothing moves */
.catch-thread { position: absolute; left: 0; right: 0; bottom: -6px; height: 2px; border-radius: 1px; overflow: hidden; pointer-events: none; background: color-mix(in srgb, var(--accent) 16%, transparent); }
.catch-thread i { position: absolute; inset: 0 auto 0 0; width: 30%; border-radius: inherit; background: linear-gradient(90deg, transparent, var(--accent) 60%, var(--accent)); animation: catch-run 1.05s var(--ease-in-out, ease-in-out) infinite; }
@keyframes catch-run { from { transform: translateX(-100%); } to { transform: translateX(335%); } }
.thread-leave-active { transition: opacity 0.3s ease 0.05s; }
.thread-leave-to { opacity: 0; }
@media (prefers-reduced-motion: reduce) { .catch-thread i { animation: none; width: 100%; opacity: 0.5; } }
.description { margin: -4px 0 0; color: var(--muted); font-size: 12.5px; line-height: 1.5; max-width: 110ch; }
.notice {
  margin: 0; padding: 6px 10px; display: flex; align-items: center; gap: 8px; font-size: 12.5px; line-height: 1.4; color: var(--text);
  background: var(--panel); border: 1px solid color-mix(in srgb, var(--warning) 40%, var(--border)); border-radius: var(--radius-control);
}
.notice svg { flex-shrink: 0; color: var(--warning); }
.notice span { flex: 1; min-width: 0; }
.notice .mini { flex-shrink: 0; }
.actions button[aria-busy="true"] { cursor: progress; }
.empty {
  margin-top: 8px; padding: 56px 24px; display: flex; flex-direction: column; align-items: center; gap: 8px; text-align: center;
  color: var(--muted); border: 1px dashed var(--border); border-radius: var(--radius, 8px);
}
.empty h2, .state h2 { margin: 6px 0 0; font-size: 15px; font-weight: 600; color: var(--text); }
.empty p, .state p { margin: 0; line-height: 1.5; }
.state { margin: 8vh auto 0; max-width: 560px; padding: 0 24px; display: flex; flex-direction: column; align-items: center; gap: 8px; text-align: center; color: var(--muted); overflow-wrap: anywhere; }
.warnicon { color: var(--warning); }
.gone { margin: 12vh auto 0; max-width: 520px; display: flex; flex-direction: column; align-items: center; gap: 8px; text-align: center; color: var(--muted); }
.gone h1 { margin: 6px 0 0; font-size: 17px; color: var(--text); }
.gone p { margin: 0; line-height: 1.5; }
.back { margin-top: 8px; color: var(--accent-hi); }
.retry { display: inline-flex; align-items: center; gap: 6px; margin-top: 8px; }
.loading { color: var(--muted); }

/* the wall: the window to itself, no menu, the title and the time of the last update */
.dv.wall { position: fixed; inset: 0; z-index: 200; padding: 14px 16px; overflow: auto; box-sizing: border-box; }
/* the ground is under the tiles and apart from them: it covers the page while they are already whole */
.dv.wall::before { content: ""; position: fixed; inset: 0; z-index: -1; background: var(--bg); }
.dv.coming::before { animation: wall-fade 0.12s linear both; }
.dv.coming .head { animation: wall-fade 0.15s 0.07s var(--ease-out) both; }
.dv.going > :not(.board) { animation: wall-fade 0.15s var(--ease-out) both; }
@keyframes wall-fade { from { opacity: 0; } }
.wall .when { font-size: 13px; }
.leave { opacity: 0.6; }
.leave:hover, .leave:focus-visible { opacity: 1; }

/* narrower: the labels of the actions give way to their icons */
@media (max-width: 900px) {
  .actions .lbl { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
}
@media (max-width: 700px) {
  .actions { margin-left: 0; width: 100%; justify-content: flex-start; }
  .every { display: none; }
}
</style>
