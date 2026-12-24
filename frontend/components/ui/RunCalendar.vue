<script setup lang="ts">
// Calendar plot of the runs' ACTIVITY (GitHub style): a heatmap per day with intensity =
// number of runs, HOURLY drill-down on clicking a day. The counts tell the outcome
// (successes/failures) and the origin (manual/scheduled) apart.
import { computed, onMounted, ref, shallowRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { useFormat } from '~/composables/useFormat'
import { use } from 'echarts/core'
import { CanvasRenderer } from 'echarts/renderers'
import { HeatmapChart, BarChart } from 'echarts/charts'
import {
  CalendarComponent, VisualMapComponent, TooltipComponent, GridComponent,
} from 'echarts/components'
import VChart from 'vue-echarts'
import { ChevronLeft } from 'lucide-vue-next'
import { useRuns, type ActivityBucket, type RunActivity } from '~/composables/useRuns'
import { errMessage } from '~/composables/useApi'
import { skeletonPad } from '~/composables/useSkeleton'
import { lastSeen, readSeen } from '~/composables/lastSeen'
import { useChartTheme, withAlpha } from '~/composables/useChartTheme'

const { t } = useI18n()
const fmtx = useFormat()

use([
  CanvasRenderer, HeatmapChart, BarChart,
  CalendarComponent, VisualMapComponent, TooltipComponent, GridComponent,
])

const runsApi = useRuns()
const { ui } = useChartTheme()

// computed (not const): so the labels follow the language change at runtime
const RANGES = computed(() => [
  { days: 90, label: t('runCalendar.rangeLabel3Months') },
  { days: 180, label: t('runCalendar.rangeLabel6Months') },
  { days: 365, label: t('runCalendar.rangeLabel1Year') },
])
const rangeDays = ref(180)

const view = ref<'calendar' | 'day'>('calendar')
const selectedDay = ref<string | null>(null)
const loading = ref(true)
const error = ref('')
const daily = shallowRef<RunActivity | null>(null)
const hourly = shallowRef<RunActivity | null>(null)

// key→bucket maps for the tooltips (without rummaging in the array in the formatters)
const dailyByKey = computed(
  () => new Map<string, ActivityBucket>((daily.value?.buckets ?? []).map((b) => [b.key, b])),
)

let asked = 0
async function fetchDaily() {
  const days = rangeDays.value
  const mine = ++asked
  const key = `runs calendar ${days}`
  // the span last seen at once; another one draws over the chart that is there, which never leaves
  daily.value = lastSeen<RunActivity>(key) ?? daily.value
  loading.value = !daily.value
  const t0 = performance.now()
  try {
    const answer = await readSeen(key, () => runsApi.activity({ days }))
    if (mine !== asked) return
    daily.value = answer
    error.value = ''
  } catch (e) {
    if (mine === asked) error.value = errMessage(e)
  } finally {
    if (loading.value) await skeletonPad(t0)
    if (mine === asked) loading.value = false
  }
}

async function openDay(date: string) {
  selectedDay.value = date
  view.value = 'day'
  hourly.value = null
  const t0 = performance.now()
  try {
    hourly.value = await runsApi.activity({ day: date })
  } catch (e) {
    error.value = errMessage(e)
  } finally {
    await skeletonPad(t0)
  }
}

function backToCalendar() {
  view.value = 'calendar'
  selectedDay.value = null
}

function setRange(days: number) {
  if (days === rangeDays.value) return
  rangeDays.value = days
  fetchDaily()
}

onMounted(fetchDaily)

// ── calendar ─────────────────────────────────────────────────────────────────
const weeks = computed(() => Math.ceil(rangeDays.value / 7) + 1)
const calWidth = computed(() => Math.max(weeks.value * 16 + 60, 320)) // px; scroll-x when needed

const maxTotal = computed(() =>
  (daily.value?.buckets ?? []).reduce((m, b) => Math.max(m, b.total), 0),
)

function fmtDayIT(iso: string): string {
  return fmtx.date(iso + 'T00:00:00', { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' })
}

const calendarOption = computed(() => {
  const d = daily.value
  if (!d) return {}
  const data = (d.buckets ?? []).map((b) => [b.key, b.total])
  const byKey = dailyByKey.value
  return {
    tooltip: {
      // attached to the body: the wrapper has overflow-y hidden (for the scroll-x) and would
      // otherwise cut the tooltip at the top
      appendToBody: true,
      formatter: (p: any) => {
        const b = byKey.get(p.data[0])
        if (!b) return `${p.data[0]}<br/>${t('runCalendar.noRuns')}`
        return (
          `<b>${fmtDayIT(b.key)}</b><br/>` +
          `${t('runCalendar.tooltipRuns', { n: b.total })}<br/>` +
          `${t('runCalendar.successFailureLine', { success: b.success, failure: b.failure })}<br/>` +
          `${t('runCalendar.scheduledManualLine', { scheduled: b.scheduled, manual: b.manual })}<br/>` +
          `<span style="opacity:.6">${t('runCalendar.clickForHourlyDetail')}</span>`
        )
      },
    },
    visualMap: {
      min: 0,
      max: Math.max(maxTotal.value, 1),
      calculable: false,
      orient: 'horizontal',
      left: 'center',
      bottom: 0,
      itemWidth: 11,
      itemHeight: 11,
      textStyle: { fontSize: 10, color: ui.value.muted },
      // sequential ramp: it is DATA encoding (intensity), not chrome, so it stays fixed like a
      // chart's scale; the theme's success colour, fuller where the runs are more
      inRange: { color: [withAlpha(ui.value.success, 0.28), withAlpha(ui.value.success, 0.62), ui.value.success] },
      text: [t('runCalendar.visualMapMore'), t('runCalendar.visualMapLess')],
    },
    calendar: {
      top: 18,
      left: 40,
      right: 8,
      cellSize: [14, 14],
      range: [d.from_key, d.to_key],
      splitLine: { show: false },
      itemStyle: { color: 'transparent', borderColor: ui.value.border, borderWidth: 1 },
      yearLabel: { show: false },
      monthLabel: {
        fontSize: 10,
        color: ui.value.muted,
        nameMap: t('runCalendar.monthAbbreviations').split(','),
      },
      // nameMap indexed from Sunday(0); firstDay:1 starts the week from Monday
      dayLabel: {
        fontSize: 9,
        color: ui.value.muted,
        firstDay: 1,
        nameMap: t('runCalendar.dayAbbreviations').split(','),
      },
    },
    series: [{ type: 'heatmap', coordinateSystem: 'calendar', data }],
  }
})

// ── hourly drill-down ────────────────────────────────────────────────────────
const hourlyOption = computed(() => {
  const h = hourly.value
  if (!h) return {}
  const byHour = new Map(h.buckets.map((b) => [b.key, b]))
  const hours = Array.from({ length: 24 }, (_, i) => String(i).padStart(2, '0'))
  const success = hours.map((k) => byHour.get(k)?.success ?? 0)
  const failure = hours.map((k) => byHour.get(k)?.failure ?? 0)
  const pending = hours.map((k) => {
    const b = byHour.get(k)
    return b ? b.total - b.success - b.failure : 0 // running or not finished
  })
  return {
    grid: { left: 34, right: 12, top: 20, bottom: 40 },
    tooltip: {
      trigger: 'axis',
      appendToBody: true,
      formatter: (ps: any[]) => {
        const k = ps[0].axisValue
        const b = byHour.get(k)
        if (!b || !b.total) return `${t('runCalendar.hourLabel', { h: k })}<br/>${t('runCalendar.noRuns')}`
        return (
          `<b>${t('runCalendar.hourLabel', { h: k })}</b> · ${t('runCalendar.runsCount', { n: b.total })}<br/>` +
          `✓ ${b.success} · ✗ ${b.failure}<br/>` +
          `${t('runCalendar.scheduledManualLine', { scheduled: b.scheduled, manual: b.manual })}`
        )
      },
    },
    legend: { bottom: 0, textStyle: { fontSize: 10, color: ui.value.muted }, itemHeight: 8, itemWidth: 12 },
    xAxis: {
      type: 'category',
      data: hours,
      name: t('runCalendar.xAxisHour'),
      nameLocation: 'middle',
      nameGap: 26,
      nameTextStyle: { fontSize: 10, color: ui.value.muted },
      // without color the labels inherited ECharts' dark grey, unreadable on dark themes
      axisLabel: { fontSize: 9, interval: 1, color: ui.value.muted },
    },
    yAxis: { type: 'value', minInterval: 1, axisLabel: { fontSize: 9, color: ui.value.muted }, splitLine: { lineStyle: { opacity: 0.12 } } },
    series: [
      { name: t('runCalendar.legendSuccess'), type: 'bar', stack: 'x', data: success, itemStyle: { color: ui.value.success } },
      { name: t('runCalendar.legendFailure'), type: 'bar', stack: 'x', data: failure, itemStyle: { color: ui.value.danger } },
      { name: t('runCalendar.legendPending'), type: 'bar', stack: 'x', data: pending, itemStyle: { color: ui.value.muted } },
    ],
  }
})

const dailyTotal = computed(() =>
  (daily.value?.buckets ?? []).reduce((s, b) => s + b.total, 0),
)
</script>

<template>
  <div class="cal-card">
    <div class="cal-head">
      <div class="cal-title">
        <template v-if="view === 'calendar'">
          {{ $t('runCalendar.title') }} <span class="muted">{{ $t('runCalendar.totalRunsSuffix', { n: dailyTotal }) }}</span>
        </template>
        <template v-else>
          <button class="back" @click="backToCalendar"><ChevronLeft :size="14" /> {{ $t('runCalendar.backToCalendar') }}</button>
          <span class="day-title">{{ selectedDay ? fmtDayIT(selectedDay) : '' }}</span>
        </template>
      </div>
      <div v-if="view === 'calendar'" v-roving.slide class="segmented" role="radiogroup" :aria-label="$t('appKeys.period')">
        <button
          v-for="r in RANGES"
          :key="r.days"
          role="radio"
          :aria-checked="rangeDays === r.days"
          :class="{ on: rangeDays === r.days }"
          @click="setRange(r.days)"
        >{{ r.label }}</button>
      </div>
    </div>

    <p v-if="error" class="err">{{ error }}</p>
    <div v-else-if="loading" class="cal-skel" />

    <template v-else>
      <div v-show="view === 'calendar'" class="cal-scroll">
        <VChart
          :option="calendarOption"
          :style="{ width: calWidth + 'px', height: '150px' }"
          autoresize
          @click="(p: any) => p?.data && openDay(p.data[0])"
        />
      </div>

      <div v-if="view === 'day'" class="hour-wrap">
        <div v-if="!hourly" class="cal-skel small" />
        <VChart v-else class="hour-chart" :option="hourlyOption" autoresize />
      </div>
    </template>
  </div>
</template>

<style scoped>
.cal-card { border: 1px solid var(--border-soft); border-radius: var(--radius); background: var(--panel); padding: 12px 14px; margin-bottom: 16px; }
.cal-head { display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap; margin-bottom: 6px; }
.cal-title { font-size: 13px; font-weight: 600; display: inline-flex; align-items: center; gap: 8px; }
.cal-title .muted { font-weight: 400; }
.day-title { text-transform: capitalize; }
.back { display: inline-flex; align-items: center; gap: 3px; padding: 3px 8px; font-size: 12px; border: 1px solid var(--border); border-radius: var(--radius-small); background: var(--panel-2); color: var(--text); cursor: pointer; }
.back:hover { background: var(--panel); }
.segmented { display: inline-flex; border: 1px solid var(--border); border-radius: 7px; overflow: hidden; }
.segmented button { padding: 4px 10px; background: var(--panel-2); color: var(--muted); border: none; border-right: 1px solid var(--border); font-size: 12px; cursor: pointer; }
.segmented button:last-child { border-right: none; }
.segmented button:focus-visible { outline-offset: -2px; }
/* as the Runs page's filter: the accent's tint under accent-hi (white on the plain accent was 3.22:1) */
.segmented button.on { background-image: linear-gradient(var(--tint-accent), var(--tint-accent)); color: var(--accent-hi); box-shadow: inset 0 0 0 1px var(--accent); }

.cal-scroll { overflow-x: auto; overflow-y: hidden; }
.hour-wrap { margin-top: 4px; }
.hour-chart { height: 220px; width: 100%; }
.cal-skel { height: 150px; border-radius: var(--radius-control); background: linear-gradient(90deg, var(--panel-2), var(--panel), var(--panel-2)); background-size: 200% 100%; animation: sh 1.2s ease-in-out infinite; }
.cal-skel.small { height: 220px; }
@keyframes sh { 0% { background-position: 200% 0; } 100% { background-position: -200% 0; } }
</style>
