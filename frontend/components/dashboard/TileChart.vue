<script setup lang="ts">
// A chart tile: the numbers the server worked out, drawn in the app's theme by
// composables/dashboardCharts.ts. The option is replaced whole, or a series that went away would
// stay on the canvas. On a screen that is read (`lively`), new numbers are reached from the ones shown,
// the values and the axes together (composables/dashboardMorph.ts), and a chart grows once, the first
// time the tab draws it. In the designer, and after a click, it is simply there.
//
// A chart is made when it comes near the window: all forty of a large dashboard at once kept the
// page from answering for half a second (measured on Chrome, 540 ms); the ones out of sight wait.
//
// A click on a bar, a slice or a cell names its raw value (composables/dashboardClicks.ts), going up
// as a choice; Ctrl or Cmd adds it. A line's points are small, and hidden when crowded: there a click
// anywhere over a category names it. The canvas cannot be reached from the keyboard, so a list of the
// chart's categories shows when it takes the focus; choosing there adds a value, as Ctrl does.
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { use } from 'echarts/core'
import { CanvasRenderer } from 'echarts/renderers'
import { BarChart, FunnelChart, GaugeChart, HeatmapChart, LineChart, PieChart, ScatterChart, TreemapChart } from 'echarts/charts'
import { GridComponent, LegendComponent, TooltipComponent, VisualMapContinuousComponent } from 'echarts/components'
import VChart from 'vue-echarts'
import Select from '~/components/ui/Select.vue'
import type { KindCtx } from '~/composables/chartKinds'
import { greySeries, tileChartOption } from '~/composables/dashboardCharts'
import { clickedValue, valueText, type ClickValue } from '~/composables/dashboardClicks'
import {
  INTRO_MS, MORPH_MS, cubicInOut, extentsOf, fewEnough, firstDrawing, frameOf, morphs, still, takeTurn, valuesOf,
  type Extents, type Values,
} from '~/composables/dashboardMorph'
import type { TileNumbers } from '~/composables/useDashboards'

use([
  CanvasRenderer, BarChart, LineChart, PieChart, TreemapChart, ScatterChart, GaugeChart, FunnelChart, HeatmapChart,
  GridComponent, LegendComponent, TooltipComponent, VisualMapContinuousComponent,
])

const props = defineProps<{ answer: TileNumbers; ctx: KindCtx; label: string; small?: boolean; filters?: boolean; chosen?: ClickValue[]; now?: boolean
  /** its numbers move to the new ones */
  lively?: boolean
  /** which chart this is, where it may grow as it is first drawn */
  growsAs?: string }>()
const emit = defineEmits<{ (e: 'pick', value: ClickValue, add: boolean): void }>()
const { t } = useI18n()

const box = ref<HTMLElement | null>(null)
// `now`: asked to be seen at once (the large tile), drawn in its first frame
const near = ref(props.now || typeof IntersectionObserver === 'undefined')
let watching: IntersectionObserver | null = null
// by steps: the names along an axis fit the tile, and a window being dragged draws no chart at every pixel
const WIDTH_STEP_PX = 40
const width = ref(0)
const measure = () => { width.value = Math.round((box.value?.clientWidth ?? 0) / WIDTH_STEP_PX) * WIDTH_STEP_PX }
let resizing: ResizeObserver | null = null
onMounted(() => {
  measure()
  if (typeof ResizeObserver !== 'undefined' && box.value) {
    resizing = new ResizeObserver(measure)
    resizing.observe(box.value)
  }
  if (near.value || !box.value) return
  // in the window already: drawn now, not a frame after (a dashboard opened again is full at once)
  const at = box.value.getBoundingClientRect()
  if (at.top < window.innerHeight && at.bottom > 0 && at.width) { near.value = true; return }
  watching = new IntersectionObserver((entries) => {
    if (!entries.some((e) => e.isIntersecting)) return
    near.value = true
    watching?.disconnect()
  }, { rootMargin: '300px' })
  watching.observe(box.value)
})
onBeforeUnmount(() => {
  watching?.disconnect()
  resizing?.disconnect()
})

const calm = () => typeof window === 'undefined' || !!window.matchMedia?.('(prefers-reduced-motion: reduce)').matches
/** Somebody is looking at it: the page in front, the chart in the window. */
function inSight() {
  const at = box.value?.getBoundingClientRect()
  return !!at && !document.hidden && at.width > 0 && at.bottom > 0 && at.top < window.innerHeight
}

// asked at the first option built for a chart about to be drawn, and for as long as it grows
let growingUntil: number | null = null
function growing(): boolean {
  if (growingUntil === null) {
    if (!near.value) return false
    const first = !!props.growsAs && firstDrawing(props.growsAs)
    growingUntil = first && !calm() && inSight() ? performance.now() + INTRO_MS : 0
  }
  return performance.now() < growingUntil
}

const option = computed(() => {
  const built = tileChartOption(props.ctx, props.answer, { small: props.small, width: width.value, chosen: props.chosen })
  return growing() ? { ...built, animation: true, animationDuration: INTRO_MS, animationEasing: 'cubicOut' } : built
})

// ── new numbers ──────────────────────────────────────────────────────────────
const FRAME_MS_MOST = 34
let frame = 0
function halt() {
  cancelAnimationFrame(frame)
  frame = 0
}
/** From what is on the canvas now, a move under way included, to the option VChart has just drawn. */
function morph(chart: any, from: Values, fromEnds: Extents) {
  const target = option.value
  if (!fewEnough(target)) return
  const toEnds = extentsOf(chart)
  if (still(target, from, fromEnds, toEnds) || !takeTurn(performance.now())) return
  const draw = (p: number) => chart.setOption({ ...frameOf(target, from, fromEnds, toEnds, p), animation: false })
  draw(0)
  // the time of the frames drawn, not of the clock: an answer also redraws tables and figures, and
  // the move must not be half over when the page next paints
  let run = 0
  let last: number | null = null
  const step = (time: number) => {
    // drawn anew meanwhile (another width, a choice): that is what stays
    if (chart.isDisposed() || option.value !== target) return
    if (last !== null) run += Math.min(time - last, FRAME_MS_MOST)
    last = time
    const t = Math.min(1, run / MORPH_MS)
    if (t < 1) {
      draw(cubicInOut(t))
      frame = requestAnimationFrame(step)
    } else {
      chart.setOption({ ...target, animation: false }, { notMerge: true })
    }
  }
  frame = requestAnimationFrame(step)
}
// before the chart takes the new option: what it shows is read, then moved from
watch(() => props.answer, (now, was) => {
  halt()
  const chart = drawn.value?.chart
  if (!chart || !props.lively || now.kind !== was.kind || !morphs(now.kind) || now.empty || calm() || !inSight()) return
  const from = valuesOf(chart.getOption())
  const fromEnds = extentsOf(chart)
  growingUntil = 0
  nextTick(() => { if (!chart.isDisposed()) morph(chart, from, fromEnds) })
})
onBeforeUnmount(halt)

// ── a click ──────────────────────────────────────────────────────────────────
const drawn = ref<any>(null)
const byPlace = computed(() => props.answer.kind === 'line' || props.answer.kind === 'area')
const adding = (e: any) => !!(e?.ctrlKey || e?.metaKey)
function onItem(p: any) {
  if (!props.filters || byPlace.value) return
  const value = clickedValue(props.answer, p)
  if (value !== undefined) emit('pick', value, adding(p.event?.event))
}
function onPlot(e: any) {
  if (!props.filters || !byPlace.value || !drawn.value) return
  const pixel = [e.offsetX, e.offsetY]
  if (!drawn.value.containPixel({ gridIndex: 0 }, pixel)) return
  const value = clickedValue(props.answer, { dataIndex: Math.round(drawn.value.convertFromPixel({ gridIndex: 0 }, pixel)?.[0]) })
  // the axis's category alone: over a line, nothing says which series was meant
  if (value !== undefined) emit('pick', Array.isArray(value) ? value[0] : value, adding(e.event))
}

// the keyboard's way: the categories of the chart, in a list that shows when it has the focus
const choices = computed(() => {
  const d = props.answer.data ?? {}
  if (!props.filters || props.answer.kind === 'scatter' || !d.keys?.length) return []
  const set = new Set((props.chosen ?? []).map(valueText))
  return (d.keys as any[]).map((key, i) => ({ value: i, label: `${set.has(valueText(key)) ? '✓ ' : ''}${d.cats?.[i] ?? d.xCats?.[i] ?? ''}` }))
})
function onChoice(i: number) {
  emit('pick', props.answer.data.keys[i], true)
}
const notes = computed(() => {
  const a = props.answer
  const out: string[] = []
  if (a.data?.left_out) out.push(t('chartPanel.notDrawn', { n: a.data.left_out }, a.data.left_out))
  const grey = greySeries(a)
  if (grey) out.push(t('dashboard.greySeries', { n: grey }, grey))
  return out
})
</script>

<template>
  <div ref="box" class="tc">
    <p v-if="answer.empty" class="nodata">{{ $t('dashboard.noData') }}</p>
    <template v-else>
      <VChart v-if="near" ref="drawn" class="drawn" :option="option" :update-options="{ notMerge: true }" autoresize role="img" :aria-label="$t('dashboard.chartLabel', { name: label })" @click="onItem" @zr:click="onPlot" />
      <div v-else class="drawn" />
      <Select
        v-if="choices.length"
        class="bykeys"
        :model-value="null"
        :options="choices"
        :placeholder="$t('dashboard.chartFilter')"
        :aria-label="$t('dashboard.chartFilterLabel', { name: label })"
        @update:model-value="onChoice"
      />
      <p v-for="n in notes" :key="n" class="note">{{ n }}</p>
    </template>
  </div>
</template>

<style scoped>
.tc { position: relative; display: flex; flex-direction: column; flex: 1; min-height: 0; min-width: 0; }
/* out of the eye's way until the keyboard reaches it; a pointer has the chart */
.bykeys { position: absolute; top: 0; right: 0; width: 170px; max-width: 100%; opacity: 0; pointer-events: none; z-index: 2; }
.bykeys:focus-visible, .bykeys:focus, .bykeys.open { opacity: 1; pointer-events: auto; }
.drawn { flex: 1; min-height: 0; width: 100%; }
.note { margin: 2px 0 0; font-size: 11.5px; line-height: 1.35; color: var(--muted); }
.nodata { margin: auto; font-size: 12.5px; color: var(--muted); }
</style>
