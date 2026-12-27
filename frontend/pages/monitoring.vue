<script setup lang="ts">
// Administration → Monitoring: how the installation is doing, now and over the last 30 days
// (docs/specs/monitoring.md). Four figures and six charts out of one answer of the gateway, which asks the
// store of the measures; one crosshair over all of them. With no store the page says what to set, or embeds
// the Grafana somebody connected.
import { computed, onMounted, onUnmounted, ref, shallowRef, watch, watchEffect } from 'vue'
import { useI18n } from 'vue-i18n'
import { Activity, CircleAlert, ExternalLink, Pause, Play } from 'lucide-vue-next'
import Select from '~/components/ui/Select.vue'
import MonitoringCard from '~/components/monitoring/MonitoringCard.vue'
import { useApiClient } from '~/composables/useApiClient'
import { errMessage } from '~/composables/useApi'
import { monitoringReader } from '~/composables/monitoringReader'
import {
  afterAnswer, emptyReason, hasPoints, monitoringColours, monitoringFormats, MONITORING_PERIODS,
  type MonitoringAnswer, type MonitoringBoard, type MonitoringChartId, type MonitoringValue,
} from '~/composables/monitoringView'

definePageMeta({ layout: 'shell' })

const { user } = useAuth()
const router = useRouter()
const config = useRuntimeConfig()
const { apiFetch } = useApiClient()
const { t, te, locale } = useI18n()

// the gateway enforces it (require_observer): this only spares a page that would fail
watchEffect(() => {
  if (user.value && !user.value.is_superuser && !user.value.is_observer) router.replace('/')
})
const canSee = computed(() => !!user.value?.is_superuser || !!user.value?.is_observer)
const canWrite = computed(() => !!user.value?.is_superuser)

const grafanaHome = computed(() => config.public.grafanaUrl)
const dashboardUrl = computed(
  () =>
    `${config.public.grafanaUrl}/d/dataprep-overview/data-prep-overview` +
    `?orgId=1&kiosk&theme=dark&refresh=10s`,
)
const PAGES = [
  { to: '/performance', label: 'nav.performance' },
  { to: '/queue', label: 'nav.queue' },
  { to: '/cluster', label: 'nav.cluster' },
]

// ── reading ─────────────────────────────────────────────────────────────────
const minutes = ref(60)
const paused = ref(false)
const answer = shallowRef<MonitoringAnswer | null>(null)
const error = ref('')
const denied = ref(false)
// when the measures on screen arrived, on this browser's clock: the server's may differ
const arrivedAt = ref(0)
const now = ref(0)

const reader = monitoringReader<MonitoringAnswer>({
  ask: (m, signal) => apiFetch<MonitoringAnswer>(`/admin/monitoring?minutes=${m}`, { signal }),
  show(next) {
    error.value = ''
    if (next.status === 'off') reader.stop() // a setting of the installation: nothing to wait for
    if (next.status === 'ok') now.value = arrivedAt.value = Date.now()
    else if (answer.value?.minutes !== next.minutes) arrivedAt.value = 0 // nothing of this period to keep
    // the gateway shares an answer for some seconds: the same one again draws nothing again
    const same = answer.value?.status === 'ok' && next.status === 'ok' && answer.value.now === next.now && answer.value.minutes === next.minutes
    if (!same) answer.value = afterAnswer(answer.value, next)
  },
  fail(e: any) {
    const code = e?.response?.status ?? e?.statusCode
    denied.value = code === 403
    if (denied.value) reader.stop()
    error.value = denied.value ? t('monitoring.forbidden') : code ? errMessage(e) : t('monitoring.noNetwork')
  },
  hidden: () => document.visibilityState === 'hidden',
}, minutes.value)

watch(minutes, (m) => reader.period(m))
watch(paused, (on) => reader.pause(on))
let clock: ReturnType<typeof setInterval> | undefined
onMounted(() => {
  document.addEventListener('visibilitychange', reader.seen)
  clock = setInterval(() => { now.value = Date.now() }, 1000)
  void reader.read()
})
onUnmounted(() => {
  document.removeEventListener('visibilitychange', reader.seen)
  clearInterval(clock)
  reader.stop()
})

const updated = computed(() => {
  if (paused.value) return t('monitoring.paused')
  if (!arrivedAt.value) return ''
  const s = Math.max(0, Math.round((now.value - arrivedAt.value) / 1000))
  return s < 120 ? t('monitoring.updated', { n: s }) : t('monitoring.updatedMin', { n: Math.floor(s / 60) })
})
const periods = computed(() => MONITORING_PERIODS.map((m) => ({ value: m, label: t(`monitoring.period.${m}`) })))
const controls = computed(() => answer.value?.status !== 'off' && !denied.value)
const openGrafana = computed(() => canWrite.value && !!grafanaHome.value)
/** What is on screen is of the period chosen before. */
const old = computed(() => !!answer.value && answer.value.minutes !== minutes.value)

// ── the four figures ────────────────────────────────────────────────────────
const format = computed(() => monitoringFormats(locale.value))
const cores = (n: MonitoringValue, like?: number) => (n === null ? '—' : t('monitoring.cores', { n: format.value.cores(n, like) }, n === 1 ? 1 : 2))
const share = (used: MonitoringValue, of: MonitoringValue) => (used !== null && of ? used / of : null)
const capacity = (n: MonitoringValue, words: (n: number) => string) =>
  !n ? '' : t(answer.value?.stats?.capacity === 'limits' ? 'monitoring.limits' : 'monitoring.outOf', { n: words(n) })
const tiles = computed(() => {
  const s = answer.value?.stats
  const f = format.value
  const cpu = share(s?.cpu_cores ?? null, s?.cpu_capacity_cores ?? null)
  return [
    { id: 'memory', value: f.bytes(s?.memory_bytes ?? null), sub: capacity(s?.memory_capacity_bytes ?? null, f.bytes), share: share(s?.memory_bytes ?? null, s?.memory_capacity_bytes ?? null) },
    { id: 'cpu', value: s?.cpu_capacity_cores ? f.percent(cpu) : cores(s?.cpu_cores ?? null), sub: capacity(s?.cpu_capacity_cores ?? null, cores), share: cpu },
    { id: 'jobs', value: f.number(s?.running ?? null), sub: t('monitoring.runningWaiting', { n: f.number(s?.waiting ?? null) }), share: null },
    { id: 'failed', value: f.number(s?.failed ?? null), sub: t('monitoring.ofRuns', { n: f.number(s?.runs ?? null) }), share: null },
  ]
})

// ── the six charts ──────────────────────────────────────────────────────────
const CHARTS: { id: MonitoringChartId; height: number; wide?: boolean }[] = [
  { id: 'memory', height: 270, wide: true }, { id: 'cpu', height: 190 }, { id: 'jobs', height: 190 },
  { id: 'runs', height: 190 }, { id: 'previews', height: 190 }, { id: 'storage', height: 200, wide: true },
]
const ENGINES: Record<string, string> = { duckdb: 'DuckDB', polars: 'Polars', chdb: 'chDB', clickhouse: 'ClickHouse' }
function seriesLabel(id: MonitoringChartId, name: string) {
  if (id === 'previews') return ENGINES[name] ?? name.replace(/^clickhouse:/, 'ClickHouse · ')
  return te(`monitoring.series.${id}.${name}`) ? t(`monitoring.series.${id}.${name}`) : name
}
function board(id: MonitoringChartId): MonitoringBoard | null {
  const a = answer.value
  const chart = a?.charts?.[id]
  if (!a?.stats || !chart) return null
  const f = format.value
  const { memory_capacity_bytes: memory, cpu_capacity_cores: cpu, capacity: source } = a.stats
  const colours = monitoringColours(id, chart.series.map((s) => s.name))
  const units: Record<MonitoringChartId, MonitoringBoard['unit']> = {
    memory: f.bytes, storage: f.bytes, runs: f.seconds, previews: f.seconds, jobs: (n) => f.number(n),
    cpu: (n, top) => (cpu ? f.percent(share(n, cpu)) : cores(n, top)),
  }
  return {
    id, title: t(`monitoring.chart.${id}`), minutes: a.minutes, start: chart.start, step: chart.step, unit: units[id],
    stack: id === 'memory' || id === 'storage', steps: id === 'jobs', full: id === 'cpu' ? cpu : null,
    limit: id === 'memory' && memory ? { at: memory, label: t(source === 'limits' ? 'monitoring.limits' : 'monitoring.machineMemory', { n: f.bytes(memory) }) } : null,
    series: chart.series.map((s, i) => ({ name: s.name, label: seriesLabel(id, s.name), colour: colours[i], values: s.values })),
  }
}
const boards = computed(() => CHARTS.map((c) => ({
  ...c, board: board(c.id),
  empty: answer.value?.charts && !hasPoints(answer.value.charts[c.id]) ? t(`monitoring.empty.${emptyReason(c.id, answer.value)}`) : '',
})))
</script>

<template>
  <template v-if="canSee">
    <div class="page-head">
      <h1><Activity :size="18" /> {{ $t('nav.monitoring') }}</h1>
      <div v-if="controls || openGrafana" class="head-actions">
        <a v-if="openGrafana" :href="grafanaHome" target="_blank" rel="noopener" class="ext">
          <ExternalLink :size="13" /> {{ $t('monitoring.openGrafana') }}
        </a>
        <template v-if="controls">
          <span class="live muted">{{ updated }}</span>
          <button class="mini" :title="paused ? $t('monitoring.resume') : $t('monitoring.pause')"
                  :aria-label="paused ? $t('monitoring.resume') : $t('monitoring.pause')" @click="paused = !paused">
            <Play v-if="paused" :size="14" /><Pause v-else :size="14" />
          </button>
          <Select v-model="minutes" :options="periods" class="win" :aria-label="$t('monitoring.periodLabel')" />
        </template>
      </div>
    </div>

    <iframe v-if="answer?.status === 'off' && grafanaHome" :src="dashboardUrl" class="grafana" :title="$t('monitoring.dashboardTitle')" loading="lazy" />
    <div v-else-if="answer?.status === 'off'" class="none">
      <Activity :size="22" class="none-icon" />
      <p class="none-title">{{ $t('monitoring.noneTitle') }}</p>
      <p class="muted">{{ $t('monitoring.noneHint') }}</p>
      <p class="none-links"><NuxtLink v-for="p in PAGES" :key="p.to" :to="p.to">{{ $t(p.label) }}</NuxtLink></p>
      <template v-if="canWrite">
        <p class="muted small">{{ $t('monitoring.noneSetup') }}</p>
        <ul class="muted small">
          <li><code>monitoring.enabled: true</code> {{ $t('monitoring.noneEnabled') }}</li>
          <li><code>monitoring.queryUrl</code> {{ $t('monitoring.noneQueryUrl') }}</li>
        </ul>
      </template>
    </div>

    <template v-else>
      <p v-if="error" class="err" role="alert"><CircleAlert :size="14" /> {{ error }}</p>
      <p v-else-if="answer?.status === 'unreachable'" class="err warn" role="alert"><CircleAlert :size="14" /> {{ $t('monitoring.unreachable') }} {{ arrivedAt ? $t('monitoring.lastRead') : '' }}</p>
      <div v-if="answer || !error" class="body" :class="{ wait: !answer, old }" :aria-busy="!answer || old">
        <div class="stats">
          <div v-for="s in tiles" :key="s.id" class="stat">
            <span class="l">{{ $t(`monitoring.tile.${s.id}`) }}</span>
            <span v-if="!answer" class="n"><span class="sk" /></span>
            <span v-else class="n">{{ s.value }} <small v-if="s.sub">{{ s.sub }}</small></span>
            <span v-if="s.share !== null" class="track">
              <span class="fill" :class="{ warm: s.share > 0.7, hot: s.share > 0.9 }" :style="{ width: `${Math.min(100, 100 * s.share)}%` }" />
            </span>
          </div>
        </div>
        <div class="boards">
          <MonitoringCard v-for="c in boards" :key="c.id" :class="{ wide: c.wide }" :data-chart="c.id" :title="$t(`monitoring.chart.${c.id}`)"
                          :height="c.height" :board="c.board" :empty="c.empty" :format="format" />
        </div>
      </div>
    </template>
  </template>
</template>

<style scoped>
.head-actions { display: flex; align-items: center; flex-wrap: wrap; gap: 10px; }
.win { width: 170px; }
.live { font-size: 12.5px; font-variant-numeric: tabular-nums; min-width: 118px; text-align: right; }
.err { display: flex; align-items: center; gap: 6px; margin: 0 0 12px; color: var(--danger); font-size: 13px; }
.err svg { flex: none; }
.err.warn { color: var(--warning); }

/* the frame of the page is there only for a wait one notices, as the skeletons in it (assets/main.css) */
.wait { animation: wait 200ms linear; }
@keyframes wait { from, 60% { opacity: 0; } }
.stats { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 12px; margin-bottom: 12px; }
.stat { display: flex; flex-direction: column; gap: 5px; min-height: 90px; padding: 12px 16px 14px; background: var(--panel); border: 1px solid var(--border); border-radius: var(--radius); box-shadow: var(--shadow-1); }
.stat .l { font-size: 12.5px; color: var(--muted); }
.stat .n { font-size: 22px; font-weight: 650; font-variant-numeric: tabular-nums; }
.stat .n .sk { width: 96px; height: 16px; }
.stat small { font-size: 12.5px; font-weight: 400; color: var(--muted); }
.track { height: 5px; border-radius: 999px; background: var(--panel-2); overflow: hidden; margin-top: 2px; }
.fill { display: block; height: 100%; background: var(--accent); border-radius: 999px; transition: width .6s var(--ease-out), background-color .3s; }
.fill.warm { background: var(--warning); }
.fill.hot { background: var(--danger); }
.boards { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }
.boards .wide { grid-column: 1 / -1; }
/* the charts of the period before, until the new ones are here */
.boards { transition: opacity var(--dur-2); }
.old .boards { opacity: .5; }

.none { display: flex; flex-direction: column; align-items: flex-start; gap: 6px; padding: 22px 24px; background: var(--panel); border: 1px solid var(--border); border-radius: var(--radius); max-width: 620px; }
.none p, .none ul { margin: 0; }
.none ul { padding-left: 18px; }
.none li + li { margin-top: 4px; }
.none-icon { color: var(--muted); }
.none-title { font-weight: 600; font-size: 15px; }
.none .none-links { display: flex; flex-wrap: wrap; gap: 6px 18px; margin: 6px 0; }
.none .small { font-size: 12.5px; }
.ext { display: inline-flex; align-items: center; gap: 6px; font-size: 12.5px; color: var(--muted); text-decoration: none; white-space: nowrap; }
.ext:hover { color: var(--accent); }
.grafana { flex: 1; width: 100%; min-height: 70vh; border: 1px solid var(--border); border-radius: var(--radius); background: var(--panel); }

@media (max-width: 1000px) { .stats { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
@media (max-width: 760px) { .boards { grid-template-columns: minmax(0, 1fr); } }
@media (max-width: 480px) {
  .stats { grid-template-columns: minmax(0, 1fr); }
  .stat { min-height: 0; }
  .ext { width: 100%; }
  .head-actions { width: 100%; }
  .live { margin-right: auto; min-width: 0; }
}
@media (prefers-reduced-motion: reduce) { .fill, .boards { transition: none; } .wait { animation: none; } }
</style>
