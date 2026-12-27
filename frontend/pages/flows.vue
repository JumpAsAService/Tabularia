<script setup lang="ts">
// Flows in the readable folders, with a server-side search + pagination. Every flow has
// an expander (like the Runs) with run metrics, the runs' timeline (Gantt) and the
// version history with promotion.
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { isDeleting, usePendingDelete } from '~/composables/pendingDelete'
import { ASK_AFTER_MS, alwaysAsks } from '~/composables/deleteRules'
import { dependentsOf } from '~/composables/exploreList'
import { NEWS_MS, tint } from '~/composables/tint'
import { shakeNo } from '~/composables/optimistic'
import { useTrashDays } from '~/composables/useTrash'
import Modal from '~/components/ui/Modal.vue'
import { usePopover } from '~/composables/usePopover'
import { useI18n } from 'vue-i18n'
import { useFormat } from '~/composables/useFormat'
import { Eye,
  Workflow, Search, Trash2, Folder, Plus, CalendarClock, ChevronRight, Pencil, ArrowUpFromLine, User,
  CheckCircle2, XCircle, LoaderCircle, Circle, Download, Play, Lock,
} from 'lucide-vue-next'
import { errMessage, useApi } from '~/composables/useApi'
import { FIRST_PAUSE_MS, nextPause } from '~/composables/waits'
import { useLiveBeat } from '~/composables/liveRuns'
import { publishMessageKey, versionNoteParts } from '~/composables/flowEditorRules'
import { knownError } from '~/composables/knownErrors'
import { skeletonPad } from '~/composables/useSkeleton'
import { useConnections } from '~/composables/useConnections'
import { useAuth } from '~/composables/useAuth'
import DbtExportDialog from '~/components/ui/DbtExportDialog.vue'
import {
  useFlows, type FlowSummary, type FlowStats, type FlowVersionInfo,
} from '~/composables/useFlows'
import { useProjects } from '~/composables/useProjects'
import { useRuns, type RunInfo } from '~/composables/useRuns'
import { usePagedList } from '~/composables/usePagedList'
import PeekPanel from '~/components/explore/PeekPanel.vue'
import { useListPeek, type PeekItem } from '~/composables/useListPeek'
import { DEFAULT_ENGINE_OPTION, type EngineOpt } from '~/composables/useEngine'

definePageMeta({ layout: 'shell' })

const flowsApi = useFlows()
const projectsApi = useProjects()
const runsApi = useRuns()
const api = useApi()
const connectionsApi = useConnections()
const toast = useToast()
const { t } = useI18n()
const { confirmAction } = useConfirm()
// the trash (docs/capabilities/trash.md): the confirmation of a deletion says for how long an
// administrator can take it back
const trashDays = useTrashDays()
const withTrashNote = (ask: string) => (trashDays.value > 0 ? `${ask} ${t('trash.deleteNote', { n: trashDays.value }, trashDays.value)}` : ask)

/** A version's note in the language of the interface. The gateway writes stable
 *  English codes; versions saved before 1.2.0 have the Italian ones. */
function versionNote(note: string): string {
  if (note === 'created' || note === 'creazione') return t('flows.versionCreated')
  if (note === 'edited' || note === 'modifica') return t('flows.versionEdited')
  if (note === 'baseline') return t('flows.versionBaseline')
  const fromGit = /^from Git (\S+)$/.exec(note)
  if (fromGit) return t('flows.versionFromGit', { hash: fromGit[1] })
  const promoted = /^(?:promoted from|promossa dalla) v(\d+)$/.exec(note)
  if (promoted) return t('flows.versionPromoted', { n: promoted[1] })
  const copy = /^copy of '(.*)'$/s.exec(note)
  if (copy) return t('flows.versionCopy', { name: copy[1] })
  const parts = versionNoteParts(note)
  if (parts) return t(parts.key, parts.params)
  return note
}
/** What a publication's message says: the migration's own is translated, a person's is shown as typed. */
function publishMessageText(message: string): string {
  const key = publishMessageKey(message)
  return key ? t(key) : message
}
const fmtx = useFormat()
// the dbt export is for administrators (by group too): the project carries data and
// definitions of other folders. OpenLineage stays for anyone who sees the flow.
const { user: me } = useAuth()
const canExportDbt = computed(() => !!me.value?.is_superuser)

const { q, items, total, offset, pageSize, loading, busy, way, error, load, next, prev, ahead } =
  usePagedList<FlowSummary>((p) => flowsApi.listPaged(p), { seen: () => 'flows' })

// engines available for the "New flow" picker (the flow is pinned to the chosen engine).
// DuckDB shows as "coming" until its engine is ready.
const engines = ref<EngineOpt[]>([DEFAULT_ENGINE_OPTION])
const { preferredEngine } = usePreferredEngine()
const newMenu = ref(false)
const newMenuByKey = ref(false) // opened from the keyboard: no motion
const newPop = ref<HTMLElement | null>(null)
usePopover(newMenu, newPop, () => { newMenu.value = false })
function createWith(engineId: string) {
  newMenu.value = false
  navigateTo(`/editor?engine=${engineId}`)
}

const folderName = ref<Record<number, string>>({})
const engineLabel = (id: string) => engines.value.find((e) => e.id === id)?.label ?? id
const availableEngines = computed(() => engines.value.filter((e) => e.available))

// Why an engine cannot be chosen. They are three different reasons — not allowed in this
// installation (Admin panel → Engines), not configured on the server, not ready yet — and
// showing them with the same label would send one looking for the wrong cause (an
// environment variable instead of the administrator).
function engineTag(e: EngineOpt): string {
  if (e.disabled_by_admin) return t('flows.notAllowedTag')
  return t(e.optional ? 'flows.notConfiguredTag' : 'flows.comingSoonTag')
}

// PRODUCTION engine (scheduled runs / run-in-production): '' = as development
async function setProductionEngine(f: FlowSummary, value: string, select?: HTMLSelectElement) {
  try {
    const updated = await flowsApi.update(f.id, { production_engine: value })
    items.value = items.value.map((x) => (x.id === updated.id ? { ...x, ...updated } : x))
    toast.success(t('flows.prodEngineSaved', { engine: updated.production_engine ? engineLabel(updated.production_engine) : t('flows.sameAsDevEngine') }))
  } catch (e) {
    if (select) select.value = f.production_engine ?? '' // the choice was not saved: the picker shows what is
    toast.error(errMessage(e))
  }
}

// what a toast about a run offers: it works from whatever page one has gone to
const seeRuns = () => ({ label: t('toastLive.seeRuns'), run: () => { navigateTo('/runs') } })

// runs the DAG at once with the production engine (as the scheduler would)
// the flows whose start is on its way: the row turns from the first frame
const runningProd = ref(new Set<number>())
// a flow never published runs nothing from here: the gateway answers 409 anyway
const neverPublished = (f: FlowSummary) => f.published_version === null
function publishMark(f: FlowSummary): 'never' | 'changes' | null {
  if (f.published_version === null) return 'never'
  return f.has_unpublished_changes ? 'changes' : null
}

const setStatus = (id: number, status: FlowSummary['last_run_status']) => {
  items.value = items.value.map((x) => (x.id === id ? { ...x, last_run_status: status } : x))
}
async function runProduction(f: FlowSummary) {
  if (runningProd.value.has(f.id)) return
  const before = f.last_run_status
  runningProd.value.add(f.id)
  setStatus(f.id, 'PENDING')
  try {
    const r = await flowsApi.runNow(f.id, 'production', false, f.name)
    toast.success(t('flows.runProdStarted', { id: r.run_id }), { action: seeRuns() })
    setStatus(f.id, 'PENDING') // the list may have been read again meanwhile
    followed.set(r.run_id, f.id)
    follow(true)
  } catch (e) {
    setStatus(f.id, before)
    toast.error(t('optimistic.notRun', { name: f.name, why: errMessage(e) }))
    nextTick(() => shakeNo(rowOf(f.id)))
  } finally {
    runningProd.value.delete(f.id)
  }
}

// A run started here is followed until it ends: its row stops spinning and a toast
// says how it went. (The list's status is the one of the flow's Outputs, not of the
// run queued here: without following it, the row spun until the page was reloaded.)
const followed = new Map<number, number>() // run id → flow id
let followTimer: ReturnType<typeof setTimeout> | undefined
let pageGone = false // a tick already reading when the page was left must not start another
// soon after a run starts, then every three seconds (composables/waits.ts)
let followPause = FIRST_PAUSE_MS
let followSince = Date.now()
function follow(fresh = false) {
  clearTimeout(followTimer)
  if (fresh) {
    followPause = FIRST_PAUSE_MS
    followSince = Date.now()
  }
  if (!followed.size || pageGone) return
  const pause = followPause
  followPause = nextPause(followPause, followSince, 3000)
  followTimer = setTimeout(async () => {
    for (const [runId, flowId] of [...followed]) {
      let run: RunInfo
      try {
        run = await runsApi.get(runId)
      } catch {
        continue // the next tick
      }
      if (pageGone) return // left while it was asked: how it ends is told where one is now (RunsHost.vue)
      if (run.status !== 'SUCCESS' && run.status !== 'FAILURE') continue
      followed.delete(runId)
      const name = items.value.find((x) => x.id === flowId)?.name ?? ''
      items.value = items.value.map((x) => (x.id === flowId ? { ...x, last_run_status: run.status } : x))
      if (run.status === 'SUCCESS') toast.success(t('flows.runProdDone', { name, id: runId }), { action: seeRuns() })
      else toast.error(t('flows.runProdFailed', { name, id: runId, error: knownError(run.error, t) || run.error || run.status }), { action: seeRuns() })
      if (detail[flowId]) fetchDetail(flowId)
    }
    follow()
  }, pause)
}

// runs started elsewhere (a schedule, another person, another tab): at every beat the running
// and queued ones are asked for, their flows turn, and when one is over the list is read again,
// quietly (composables/liveRuns.ts)
let turning = new Set<number>()
useLiveBeat(async () => {
  const [started, pending] = await Promise.all([runsApi.search({ status: 'STARTED', limit: 50 }), runsApi.search({ status: 'PENDING', limit: 50 })])
  const now = new Map<number, FlowSummary['last_run_status']>()
  for (const r of [...pending.items, ...started.items]) if (r.flow_id != null) now.set(r.flow_id, r.status === 'PENDING' ? 'PENDING' : 'STARTED')
  for (const [id, status] of now) {
    const f = items.value.find((x) => x.id === id)
    if (f && f.last_run_status !== status) setStatus(id, status)
  }
  // over: the ones that turned, or that the list still shows turning, and are in neither answer
  const over = items.value.some((x) => !now.has(x.id) && ![...followed.values()].includes(x.id) && !runningProd.value.has(x.id)
    && (turning.has(x.id) || x.last_run_status === 'PENDING' || x.last_run_status === 'STARTED'))
  turning = new Set(now.keys())
  if (over && !busy.value) {
    await load({ quiet: true })
    for (const id of now.keys()) setStatus(id, now.get(id)!)
  }
  if (expanded.value !== null && (over || now.has(expanded.value))) void runsApi.listByFlow(expanded.value).then((r) => { const d = detail[expanded.value!]; if (d) d.runs = r }, () => {})
  return now.size
})
onBeforeUnmount(() => {
  pageGone = true
  clearTimeout(followTimer)
})
// the extras side by side: none waits for another
onMounted(() => Promise.allSettled([
  // the folder names are an extra
  projectsApi.list().then((projects) => { folderName.value = Object.fromEntries(projects.map((p) => [p.id, p.name])) }),
  // fallback: the default engine only (in the list already)
  api.engines().then((e) => { engines.value = e }),
  // without SMTP connections the notice's section does not show, and that is all
  connectionsApi.list().then((conns) => {
    smtpConnections.value = conns.filter((c) => c.db_type === 'smtp').map((c) => ({ id: c.id, name: c.name }))
  }),
]))

// ── Per-flow expander: metrics + Gantt + versions (loaded at the first opening)
interface Detail {
  stats: FlowStats | null
  versions: FlowVersionInfo[]
  runs: RunInfo[]
  loading: boolean
  error: string
}
const expanded = ref<number | null>(null)
const detail = reactive<Record<number, Detail>>({})

async function fetchDetail(id: number) {
  detail[id].loading = true
  const t0 = performance.now()
  try {
    const [stats, versions, runs] = await Promise.all([
      flowsApi.stats(id),
      flowsApi.versions(id),
      runsApi.listByFlow(id),
    ])
    detail[id].stats = stats
    detail[id].versions = versions
    detail[id].runs = runs
    detail[id].error = ''
  } catch (e) {
    detail[id].error = errMessage(e)
  } finally {
    await skeletonPad(t0)
    detail[id].loading = false
  }
}

// the last run's state indicator (without opening the expander)
function runStatus(f: FlowSummary) {
  switch (f.last_run_status) {
    case 'SUCCESS': return { icon: CheckCircle2, cls: 'ok', label: t('flows.lastRunSuccess') }
    case 'FAILURE': return { icon: XCircle, cls: 'fail', label: t('flows.lastRunFailure') }
    case 'STARTED':
    case 'PENDING': return { icon: LoaderCircle, cls: 'run', label: t('flows.runInProgress') }
    default: return { icon: Circle, cls: 'none', label: t('flows.neverRun') }
  }
}

function toggle(f: FlowSummary) {
  if (expanded.value === f.id) {
    expanded.value = null
    return
  }
  expanded.value = f.id
  if (!detail[f.id]) {
    detail[f.id] = { stats: null, versions: [], runs: [], loading: true, error: '' }
    fetchDetail(f.id)
  }
}

async function promote(id: number, version: number) {
  if (!(await confirmAction(t('flows.confirmPromote', { version })))) return
  try {
    const updated = await flowsApi.promote(id, version)
    // the row reads the new state (changes not published, the draft's name…) without a reload
    items.value = items.value.map((x) => (x.id === updated.id ? { ...x, ...updated } : x))
    toast.success(t('flows.promoteSuccess', { version }))
    await fetchDetail(id)
  } catch (e) {
    toast.error(errMessage(e))
  }
}

// Deleting (composables/pendingDelete.ts): a flow nothing leans on slides out at once and can be
// taken back for a few seconds; a scheduled or used one keeps the question.
const { deleteLater } = usePendingDelete()
const listed = computed(() => items.value.filter((f) => !isDeleting(`flow-${f.id}`)))
const rowOf = (id: number) => document.querySelector<HTMLElement>(`[data-flow="${id}"]`)
const doomed = ref(new Set<number>()) // being asked who uses them

async function usedBy(id: number) {
  try {
    const g = await api.lineage({ type: 'flow', id, direction: 'both', depth: 1 })
    return Object.values(dependentsOf(g, g.center ?? '')).some((n) => n)
  } catch {
    return true // unknown: it asks
  }
}

async function deleteLaterRow(f: FlowSummary) {
  const at = listed.value.findIndex((x) => x.id === f.id)
  const next = listed.value[at + 1] ?? listed.value[at - 1]
  const row = rowOf(f.id)
  const held = !!row?.contains(document.activeElement)
  if (row && !window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
    await row.animate([{ transform: 'none', opacity: 1 }, { transform: 'translateX(24px)', opacity: 0 }], { duration: 140, easing: 'ease-out', fill: 'forwards' }).finished
  }
  if (expanded.value === f.id) expanded.value = null
  deleteLater({
    kind: 'flow',
    id: f.id,
    name: f.name,
    // refused: the row shakes where it returns, and the focus stays where the person now is
    back: (refused) => nextTick(() => {
      const el = rowOf(f.id)
      if (!el) return
      tint(el, NEWS_MS)
      if (refused) shakeNo(el)
      else el.querySelector<HTMLElement>('.flow-head')?.focus()
    }),
    done: () => { load({ quiet: true }) }, // the total and the page's window
  })
  if (held && next) nextTick(() => rowOf(next.id)?.querySelector<HTMLElement>('.flow-head')?.focus())
}

/** Delete (or Ctrl/⌘+Backspace) on the row that holds the focus. */
function onRowKey(e: KeyboardEvent, f: FlowSummary) {
  if (!(e.key === 'Delete' || (e.key === 'Backspace' && (e.ctrlKey || e.metaKey))) || f.git_managed || f.locked_reason) return
  if ((e.target as HTMLElement).closest('input, textarea, select')) return
  e.preventDefault()
  if (e.repeat) return // a key held down would empty the list, one row after the other
  deleteFlow(f)
}

async function deleteFlow(f: FlowSummary) {
  if (doomed.value.has(f.id)) return
  if (!alwaysAsks({ kind: 'flow', raw: f })) {
    doomed.value.add(f.id)
    // a slow answer does not leave the key unanswered: it asks, as before
    const used = await Promise.race([usedBy(f.id), new Promise<boolean>((done) => setTimeout(done, ASK_AFTER_MS, true))])
    if (!used) await deleteLaterRow(f)
    doomed.value.delete(f.id)
    if (!used) return
  }
  if (!(await confirmAction(withTrashNote(t('flows.confirmDelete', { name: f.name })), 'delete'))) return
  try {
    await flowsApi.remove(f.id)
    toast.success(t('flows.deleteSuccess', { name: f.name }))
    await load()
  } catch (e) {
    toast.error(errMessage(e))
  }
}

const exporting = ref<number | null>(null)
const exportMenuFlow = ref<FlowSummary | null>(null)
async function exportOpenLineage(f: FlowSummary) {
  exportMenuFlow.value = null
  exporting.value = f.id
  try {
    const events = await api.exportFlowOpenLineage(f.id)
    const blob = new Blob([JSON.stringify(events, null, 2)], { type: 'application/json' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `${f.name.replace(/[^\w-]+/g, '_').replace(/^_|_$/g, '') || 'flow'}_openlineage.json`
    a.click()
    URL.revokeObjectURL(url)
  } catch (e) {
    toast.error(errMessage(e))
  } finally {
    exporting.value = null
  }
}

// the flow as a JSON file, to import it in another folder or installation
async function exportFlowJson(f: FlowSummary) {
  exportMenuFlow.value = null
  exporting.value = f.id
  try {
    await flowsApi.exportFlowFile(f.id, f.name)
  } catch (e) {
    toast.error(errMessage(e))
  } finally {
    exporting.value = null
  }
}

// the dbt export has its options: its dialog opens (administrators only)
const dbtFlow = ref<FlowSummary | null>(null)
function openDbtExport(f: FlowSummary) {
  exportMenuFlow.value = null
  dbtFlow.value = f
}

function fmtDate(iso: string | null): string {
  return fmtx.dateTime(iso)
}
function fmtDur(secs: number | null | undefined): string {
  if (secs == null) return '—'
  if (secs < 60) return `${secs.toFixed(1)}s`
  return `${Math.floor(secs / 60)}m ${Math.round(secs % 60)}s`
}

// ── The quick look: what a flow holds, beside the list (composables/useListPeek.ts) ──
const peek = useListPeek({
  items: () => listed.value.map((f): PeekItem => ({
    key: `flow-${f.id}`, kind: 'flow', id: f.id, name: f.name, icon: Workflow, description: f.description ?? '',
    meta: [folderName.value[f.project_id] ?? `#${f.project_id}`, fmtDate(f.updated_at)].join(' · '),
    href: `/editor?flow=${f.id}`, locked: f.locked_reason, raw: f,
  })),
  ready: () => !loading.value && !busy.value,
  rowAt: (el) => (el.matches('.flow-head') ? `flow-${el.closest('[data-flow]')?.getAttribute('data-flow')}` : null),
  focus: (key) => document.querySelector<HTMLElement>(`[data-flow="${key.slice(5)}"] .flow-head`)?.focus(),
  walk: { open: (item) => { navigateTo(item.href!) } },
})

// Available SMTP connections: without at least one, the notice cannot be sent and the
// section in the dialog does not show at all — better missing than disabled.
const smtpConnections = ref<{ id: number; name: string }[]>([])

// ── Scheduling (shared dialog) ───────────────────────────────────────────────
const scheduleFor = ref<FlowSummary | null>(null)
const savingSchedule = ref(false)
const plannedLoad = ref<{ reload: () => void } | null>(null)
async function saveSchedule(cron: string, productionEngine?: string, notify?: { emails: string; connectionId: number }) {
  if (!scheduleFor.value) return
  savingSchedule.value = true
  try {
    const updated = await flowsApi.setSchedule(scheduleFor.value.id, cron.trim(), productionEngine, notify)
    items.value = items.value.map((x) => (x.id === updated.id ? { ...x, ...updated } : x))
    toast.success(cron.trim() ? t('flows.scheduleSuccess', { cron: updated.run_schedule }) : t('flows.scheduleDisabled'))
    scheduleFor.value = null
    plannedLoad.value?.reload()
  } catch (e) {
    toast.error(errMessage(e))
  } finally {
    savingSchedule.value = false
  }
}
</script>

<template>
  <div class="page-head">
    <h1><Workflow :size="18" /> Flows <span class="muted count">{{ total - (items.length - listed.length) }}</span></h1>
    <div class="head-actions">
      <span class="searchbox"><Search :size="14" /><input v-model="q" type="text" :placeholder="$t('flows.searchPlaceholder')" :aria-label="$t('flows.searchPlaceholder')" /></span>
      <div class="newflow">
        <button class="btn-link" aria-haspopup="menu" :aria-expanded="newMenu" @click="newMenuByKey = !newMenu && $event.detail === 0; newMenu = !newMenu"><Plus :size="14" /> {{ $t('flows.newFlowButton') }}</button>
        <div v-if="newMenu" class="menu-backdrop" @click="newMenu = false" />
        <Transition name="pop" :css="!newMenuByKey">
        <div v-if="newMenu" ref="newPop" class="menu-pop">
          <div class="menu-label">{{ $t('flows.engineMenuTitle') }}</div>
          <button
            v-for="e in engines"
            :key="e.id"
            class="menu-item"
            :disabled="!e.available"
            @click="createWith(e.id)"
          >
            <span class="mi-top">{{ e.label }}<span v-if="e.id === preferredEngine && e.available" class="pref">{{ $t('flows.preferredTag') }}</span><span v-if="!e.available" class="soon">{{ engineTag(e) }}</span></span>
            <span class="mi-desc">{{ engineDescription(e, $t, $te) }}</span>
          </button>
        </div>
        </Transition>
      </div>
    </div>
  </div>

  <!-- overview: the activity's calendar plot (hourly drill-down on click) -->
  <RunCalendar data-tour="flows-activity" />

  <PeekPanel
    :item="peek.item.value" :by-key="peek.byKey.value" :running="!!peek.item.value && runningProd.has(peek.item.value.id)"
    @close="peek.close" @open="(i) => navigateTo(i.href!)" @run="(i) => runProduction(i.raw)"
  />

  <!-- the schedules' forecast load: critical time slots (collisions) -->
  <ScheduleLoad ref="plannedLoad" />

  <p v-if="error" class="err">{{ error }}</p>
  <SkeletonRows v-else-if="loading" :rows="5" />
  <p v-else-if="!listed.length" class="muted">
    {{ q ? $t('flows.noResultsSearch') : $t('flows.noFlows') }}
  </p>

  <div v-else v-rows="way" class="flows paged" :aria-busy="busy" data-tour="flows-list">
    <div v-for="f in listed" :key="f.id" class="flow" :class="{ peeked: peek.key.value === `flow-${f.id}`, open: expanded === f.id, blocked: !!f.locked_reason, doomed: doomed.has(f.id) }" :data-flow="f.id" @keydown="onRowKey($event, f)" @focusin="peek.follow(`flow-${f.id}`)"
         :title="f.locked_reason || undefined" :aria-disabled="f.locked_reason ? 'true' : undefined">
      <div class="flow-row">
        <button class="flow-head" :disabled="!!f.locked_reason" @click="toggle(f)">
          <ChevronRight :size="14" class="chev" :class="{ rot: expanded === f.id }" />
          <span class="fname">
            <span v-news="f.last_run_status" class="rnews">
              <component
                :is="runStatus(f).icon"
                :size="14"
                class="rstat"
                :class="[runStatus(f).cls, { spin: runStatus(f).cls === 'run' }]"
                :title="runStatus(f).label"
              />
            </span>
            {{ f.name }}
            <Lock v-if="f.locked_reason" :size="12" class="lock" :aria-label="$t('projectBrowser.lockedFlow')" />
          </span>
          <span
            v-if="publishMark(f)"
            class="pub-mark" :class="publishMark(f)"
            :title="$t(publishMark(f) === 'never' ? 'flowPublish.neverTitle' : 'flowPublish.unpublishedTitle')"
          >{{ $t(publishMark(f) === 'never' ? 'flowPublish.neverShort' : 'flowPublish.unpublishedShort') }}</span>
          <span class="folder muted"><Folder :size="12" /> {{ folderName[f.project_id] ?? `#${f.project_id}` }}</span>
          <span
            v-if="f.run_schedule"
            class="sched-badge"
            :title="f.next_run_at ? $t('flows.scheduleTitle', { cron: f.run_schedule, when: fmtDate(f.next_run_at) }) : f.run_schedule"
          ><CalendarClock :size="11" /> {{ f.next_run_at ? $t('flows.nextRunBadge', { when: fmtDate(f.next_run_at) }) : $t('flows.scheduledBadge') }}</span>
          <span class="when muted">{{ fmtDate(f.updated_at) }}</span>
        </button>
        <div v-if="!f.locked_reason" class="flow-actions">
          <button
            type="button" class="mini peek-eye" :aria-pressed="peek.key.value === `flow-${f.id}`"
            :aria-label="$t('peek.lookAt', { name: f.name })" :title="`${$t('peek.look')} (${$t('peek.space')})`"
            @click="peek.toggle(`flow-${f.id}`, $event.detail === 0)"
          ><Eye :size="13" /></button>
          <button class="mini" :title="$t('flows.openEditorTitle')" :aria-label="$t('flows.openEditorTitle')" @click="navigateTo(`/editor?flow=${f.id}`)"><Pencil :size="13" /></button>
          <button class="mini" :title="$t('flows.exportDbtTitle')" :disabled="exporting === f.id"
            @click="exportMenuFlow = f">
            <LoaderCircle v-if="exporting === f.id" :size="13" class="spin" />
            <Download v-else :size="13" />
          </button>
          <button class="mini" :title="neverPublished(f) ? $t('flowPublish.publishFirst') : $t('flows.runProdTitle')" :aria-label="$t('flows.runProdTitle')" :aria-describedby="neverPublished(f) ? `why-${f.id}` : undefined" :disabled="runningProd.has(f.id) || neverPublished(f)" @click="runProduction(f)">
            <LoaderCircle v-if="runningProd.has(f.id)" :size="13" class="spin" />
            <Play v-else :size="13" />
          </button>
          <button class="mini" :class="{ active: !!f.run_schedule }" :disabled="neverPublished(f)" :title="neverPublished(f) ? $t('flowPublish.publishFirst') : $t('flows.scheduleRunTitle')" :aria-label="$t('flows.scheduleRunTitle')" :aria-describedby="neverPublished(f) ? `why-${f.id}` : undefined" @click="scheduleFor = f"><CalendarClock :size="13" /></button>
          <span v-if="neverPublished(f)" :id="`why-${f.id}`" class="sr-only">{{ $t('flowPublish.publishFirst') }}</span>
          <button v-if="!f.git_managed" class="mini danger" :title="$t('flows.deleteFlowTitle')" @click="deleteFlow(f)"><Trash2 :size="13" /></button>
        </div>
      </div>

      <!-- opens and closes over a moment, like every expander of the app -->
      <ExpandBody>
      <div v-if="expanded === f.id" class="flow-detail">
        <SkeletonRows v-if="detail[f.id]?.loading" :rows="2" />
        <p v-else-if="detail[f.id]?.error" class="err">{{ detail[f.id].error }}</p>
        <template v-else-if="detail[f.id]">
          <div class="metrics">
            <div class="metric"><span class="mlabel">{{ $t('flows.folderLabel') }}</span><span>{{ folderName[f.project_id] ?? `#${f.project_id}` }}</span></div>
            <div class="metric"><span class="mlabel">{{ $t('flows.devEngineLabel') }}</span><span>{{ engineLabel(f.engine) }}</span></div>
            <div class="metric" :title="$t('flows.prodEngineHint')">
              <span class="mlabel">{{ $t('flows.prodEngineLabel') }}</span>
              <select class="prod-engine" :value="f.production_engine ?? ''" :disabled="f.git_managed" :aria-label="$t('flows.prodEngineLabel')" @change="setProductionEngine(f, ($event.target as HTMLSelectElement).value, $event.target as HTMLSelectElement)">
                <option value="">{{ $t('flows.sameAsDevEngine') }} ({{ engineLabel(f.engine) }})</option>
                <option v-for="e in availableEngines" :key="e.id" :value="e.id">{{ e.label }}</option>
              </select>
            </div>
            <div class="metric"><span class="mlabel">{{ $t('flows.createdByLabel') }}</span><span>{{ f.owner_name ?? '—' }}</span></div>
            <div class="metric"><span class="mlabel">{{ $t('flows.createdLabel') }}</span><span>{{ fmtDate(f.created_at) }}</span></div>
            <div class="metric"><span class="mlabel">{{ $t('flows.runsLabel') }}</span><span>{{ detail[f.id].stats?.run_count ?? 0 }}</span></div>
            <div class="metric"><span class="mlabel">{{ $t('flows.successFailureLabel') }}</span><span>{{ detail[f.id].stats?.success_count ?? 0 }} / {{ detail[f.id].stats?.failure_count ?? 0 }}</span></div>
            <div class="metric"><span class="mlabel">{{ $t('flows.lastRunLabel') }}</span><span>{{ fmtDate(detail[f.id].stats?.last_run_at ?? null) }}</span></div>
            <div class="metric"><span class="mlabel">{{ $t('flows.avgDurationLabel') }}</span><span>{{ fmtDur(detail[f.id].stats?.avg_duration_seconds) }}</span></div>
          </div>

          <div class="section-title">{{ $t('flows.runsTimelineTitle') }}</div>
          <RunGantt :runs="detail[f.id].runs" />

          <div class="section-title">{{ $t('flows.versionsTitle') }} <span class="muted">({{ detail[f.id].versions.length }})</span></div>
          <div class="versions">
            <div v-for="v in detail[f.id].versions" :key="v.version" class="ver">
              <span class="vnum">v{{ v.version }}</span>
              <span v-if="v.is_current" class="tag">{{ $t('flows.currentTag') }}</span>
              <span v-if="v.is_published" class="tag tag-running">{{ $t('flowPublish.running') }}</span>
              <span v-else-if="v.published_at" class="tag tag-published">{{ $t('flowPublish.publishedTag') }}</span>
              <span v-if="v.publish_forced_reason" class="tag tag-forced" :title="$t('flowPublish.forcedTitle', { reason: v.publish_forced_reason })">{{ $t('flowPublish.forcedTag') }}</span>
              <span class="vnote muted">
                {{ versionNote(v.note) }}
                <template v-if="v.published_at">
                  <br /><span class="vpub">{{ v.git_commit ? $t('flowPublish.publishedFromGit', { when: fmtDate(v.published_at) }) : $t('flowPublish.publishedBy', { who: v.published_by_name ?? '—', when: fmtDate(v.published_at) }) }}<template v-if="v.publish_message"> · «{{ publishMessageText(v.publish_message) }}»</template><template v-if="v.publish_forced_reason"> · {{ $t('flowPublish.forcedReason', { reason: v.publish_forced_reason }) }}</template></span>
                </template>
              </span>
              <span class="vby muted"><User :size="11" /> {{ v.created_by_name ?? '—' }}</span>
              <span class="vdate muted">{{ fmtDate(v.created_at) }}</span>
              <button v-if="!v.is_current && !f.git_managed" class="mini promote" :title="$t('flows.promoteTitle')" :aria-label="$t('flows.promoteTitle')" @click="promote(f.id, v.version)">
                <ArrowUpFromLine :size="12" /> {{ $t('flows.promoteButton') }}
              </button>
            </div>
          </div>
        </template>
      </div>
      </ExpandBody>
    </div>
  </div>

  <Pager :offset="offset" :page-size="pageSize" :total="total" :loading="busy" @prev="prev" @next="next" @ahead="ahead" />

  <ScheduleDialog
    :open="!!scheduleFor"
    :title="scheduleFor?.name ?? ''"
    :subtitle="$t('flows.scheduleSubtitle')"
    :current="scheduleFor?.run_schedule ?? null"
    counted
    :busy="savingSchedule"
    :engines="availableEngines"
    :production-engine="scheduleFor?.production_engine ?? null"
    :smtp-connections="smtpConnections"
    :notify-emails="scheduleFor?.notify_emails ?? null"
    :notify-connection-id="scheduleFor?.notify_connection_id ?? null"
    @save="saveSchedule"
    @cancel="scheduleFor = null"
  />

  <DbtExportDialog :flow="dbtFlow" @close="dbtFlow = null" />

  <!-- choice of the export: dbt (with its options) or OpenLineage. On the dialogs' common
       shell: focus inside, Tab confined, Esc closes (before it was an overlay without role
       or keyboard) -->
  <Modal :open="!!exportMenuFlow" :title="$t('flows.exportDbtTitle')" :width="400" @close="exportMenuFlow = null">
    <div v-if="exportMenuFlow" class="export-body">
      <span class="muted">{{ exportMenuFlow.name }}</span>
      <button v-if="canExportDbt" class="export-opt" @click="openDbtExport(exportMenuFlow)">
        <strong>dbt</strong><span>{{ $t('flows.exportDbtProject') }}</span>
      </button>
      <button class="export-opt" @click="exportOpenLineage(exportMenuFlow)">
        <strong>OpenLineage</strong><span>{{ $t('flows.exportOpenLineage') }}</span>
      </button>
      <button class="export-opt" @click="exportFlowJson(exportMenuFlow)">
        <strong>{{ $t('flowImport.exportTitle') }}</strong><span>{{ $t('flowImport.exportHint') }}</span>
      </button>
      <button class="export-cancel" @click="exportMenuFlow = null">{{ $t('flows.exportDbtCancel') }}</button>
    </div>
  </Modal>
</template>

<!-- stili condivisi delle pagine-lista: .btn-link, .mini, .err, .tag, … -->
<style scoped src="~/assets/listpage.css" />
<style scoped>
.flow.doomed { opacity: 0.45; transition: opacity var(--dur-2) ease-out; }
.flow.blocked { opacity: 0.45; cursor: not-allowed; }
.flow.blocked .flow-head { cursor: not-allowed; }
.lock { margin-left: 6px; vertical-align: -1px; color: var(--muted); }
.prod-engine { font-size: 12px; padding: 2px 6px; max-width: 220px; }
.page-head { display: flex; align-items: center; justify-content: space-between; gap: 16px; flex-wrap: wrap; }
.count { font-weight: 400; font-size: 14px; }
.head-actions { display: flex; align-items: center; gap: 10px; }
.searchbox { display: inline-flex; align-items: center; gap: 6px; border: 1px solid var(--border); border-radius: 7px; padding: 5px 9px; background: var(--panel-2); }
.searchbox input { border: none; background: transparent; outline: none; color: var(--text); width: 220px; }

.flows { display: flex; flex-direction: column; gap: 6px; margin-top: 14px; }
.flow { border: 1px solid var(--border-soft); border-radius: var(--radius-control); background: var(--panel); overflow: hidden; }
.flow.open { border-color: var(--border); }
.flow-row { display: flex; align-items: center; }
.flow-head { flex: 1; min-width: 0; display: grid; grid-template-columns: 18px minmax(160px, 1.4fr) minmax(90px, 1fr) auto 150px; align-items: center; gap: 10px; padding: 10px 12px; background: transparent; border: none; text-align: left; cursor: pointer; }
.flow-head:hover { background: var(--panel-2); }
.chev { color: var(--muted); transition: transform var(--dur-2); flex: none; }
.chev.rot { transform: rotate(90deg); }
.fname { margin: -4px; padding: 4px; display: inline-flex; align-items: center; gap: 7px; font-weight: 550; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.rnews { flex: none; display: inline-flex; }
.rstat { flex: none; }
.rstat.ok { color: var(--accent-2); }
.rstat.fail { color: var(--danger); }
.rstat.run { color: var(--accent); }
.rstat.none { color: var(--muted); opacity: 0.5; }
.folder { display: inline-flex; align-items: center; gap: 5px; font-size: 12.5px; white-space: nowrap; }
.pub-mark { font-size: 11px; white-space: nowrap; border-radius: 20px; padding: 1px 7px; border: 1px solid var(--border); color: var(--muted); }
.pub-mark.changes { color: var(--warning); border-color: var(--warning); }
.tag-running { color: var(--accent-2); border-color: var(--accent-2); }
.tag-forced { color: var(--warning); border-color: var(--warning); }
.vpub { font-size: 11.5px; }
.sched-badge { display: inline-flex; align-items: center; gap: 4px; font-size: 11px; color: var(--accent-2); white-space: nowrap; font-variant-numeric: tabular-nums; }
.when { text-align: right; font-size: 12.5px; white-space: nowrap; }
.flow-actions { display: flex; align-items: center; gap: 4px; padding-right: 10px; }
.mini.active { color: var(--accent-2); border-color: var(--accent-2); }
/* Narrow screens: the row's grid asks for ~750px and the container cuts what overflows —
   the actions ended up outside. Name and actions stay, as in Datasources; folder,
   schedule and date are read by opening the row. */
@media (max-width: 760px) {
  .flow-head { grid-template-columns: 18px minmax(0, 1fr); }
  .flow-head .folder, .flow-head .sched-badge, .flow-head .when { display: none; }
  .flow-actions { padding-right: 6px; gap: 2px; }
}

/* centred dialog choosing the dbt export target (federated duckdb / native) */
.export-body { display: flex; flex-direction: column; gap: 8px; }
.export-body > .muted { font-size: 12px; margin-bottom: 2px; }
.export-opt {
  display: flex; flex-direction: column; align-items: flex-start; gap: 2px;
  padding: 11px 12px; text-align: left; width: 100%;
  background: var(--panel-2); border: 1px solid var(--border-soft); border-radius: 9px;
}
.export-opt:hover { border-color: var(--accent); }
.export-opt strong { font-size: 13px; font-weight: 600; }
.export-opt span { font-size: 11.5px; color: var(--muted); line-height: 1.3; }
.export-cancel { align-self: flex-end; font-size: 12px; padding: 6px 10px; margin-top: 2px; }

.flow-detail { border-top: 1px solid var(--border-soft); padding: 12px; background: var(--panel-2); }
.metrics { display: flex; flex-wrap: wrap; gap: 10px 22px; }
.metric { display: flex; flex-direction: column; gap: 2px; min-width: 110px; }
.mlabel { font-size: 11px; text-transform: uppercase; letter-spacing: 0.04em; color: var(--muted); }
.metric > span:last-child { font-variant-numeric: tabular-nums; }
.section-title { font-size: 12px; text-transform: uppercase; letter-spacing: 0.05em; color: var(--muted); margin: 16px 0 6px; }

.versions { display: flex; flex-direction: column; gap: 2px; }
.ver { display: flex; align-items: center; gap: 10px; padding: 5px 8px; border-radius: var(--radius-small); font-size: 13px; }
.ver:hover { background: var(--panel); }
.vnum { font-weight: 600; font-variant-numeric: tabular-nums; min-width: 34px; }
.vnote { flex: 1; }
.vby { display: inline-flex; align-items: center; gap: 3px; white-space: nowrap; font-size: 12px; }
.vdate { white-space: nowrap; font-size: 12px; }
.promote { display: inline-flex; align-items: center; gap: 4px; }
.small { font-size: 12.5px; }

/* "New flow" dropdown with the engine choice */
.newflow { position: relative; }
.menu-backdrop { position: fixed; inset: 0; z-index: 40; }
.menu-pop { position: absolute; right: 0; top: calc(100% + 6px); z-index: 41; min-width: 260px; background: var(--panel); border: 1px solid var(--border); border-radius: 9px; box-shadow: 0 12px 32px rgba(0, 0, 0, 0.28); padding: 6px; }
.menu-label { font-size: 11px; text-transform: uppercase; letter-spacing: 0.04em; color: var(--muted); padding: 6px 8px 4px; }
.menu-item { display: flex; flex-direction: column; align-items: flex-start; gap: 2px; width: 100%; text-align: left; padding: 8px 9px; border: none; background: transparent; border-radius: 7px; cursor: pointer; }
.menu-item:hover:not(:disabled) { background: var(--panel-2); }
.menu-item:disabled { opacity: 0.55; cursor: not-allowed; }
.mi-top { display: inline-flex; align-items: center; gap: 7px; font-weight: 600; font-size: 13px; color: var(--text); }
.mi-desc { font-size: 11.5px; color: var(--muted); line-height: 1.35; }
.soon { font-size: 10px; text-transform: uppercase; letter-spacing: 0.04em; color: var(--accent-2); border: 1px solid var(--accent-2); border-radius: 20px; padding: 1px 6px; }
.pref { font-size: 10px; text-transform: uppercase; letter-spacing: 0.04em; color: var(--accent); background: var(--tint-accent); border-radius: 20px; padding: 1px 6px; }
</style>
