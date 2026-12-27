<script setup lang="ts">
// The selected node's chart. ALL the kinds work on aggregates the engine computes over
// the WHOLE dataset (a group_by appended to the node's chain, streaming + cache) — never
// on the preview's sample. The scatter is aggregated too: every point is a group (e.g. a
// product), X and Y two aggregations. The gauge and the KPI are ONE aggregate over the
// whole dataset (the KPI's trend line a second query, by period).
//
// The kinds past the first six (combo, waterfall, funnel, heatmap, KPI, gauge, bullet) are
// drawn by composables/chartKinds.ts, which the chat's chart shares; their look follows
// the reports' presets.
import { ref, shallowRef, computed, watch, h, toRaw, type FunctionalComponent, type VNode } from 'vue'
import { useI18n } from 'vue-i18n'
import { useFormat } from '~/composables/useFormat'
import { use } from 'echarts/core'
import { CanvasRenderer } from 'echarts/renderers'
import { BarChart, LineChart, PieChart, TreemapChart, ScatterChart, GaugeChart, FunnelChart, HeatmapChart } from 'echarts/charts'
import { GridComponent, TooltipComponent, LegendComponent, VisualMapContinuousComponent } from 'echarts/components'
import VChart from 'vue-echarts'
import {
  RefreshCw,
  BarChart3,
  ChartLine,
  ChartArea,
  ChartPie,
  LayoutGrid,
  ChartScatter,
  ChartNoAxesCombined,
  Funnel,
  Grid3x3,
  TrendingUp,
  Gauge,
} from 'lucide-vue-next'
import type { ColumnInfo, Operation, PreviewResult } from '~/composables/useApi'
import type { ChartSettings } from '~/composables/useSavedViews'
import { errMessage } from '~/composables/useApi'
import { AGG_LABELS } from '~/composables/useFlowModel'
import { useChartTheme } from '~/composables/useChartTheme'
import KpiCard from '~/components/ui/KpiCard.vue'
import RunLine from '~/components/ui/RunLine.vue'
import { BIRTH_MS, bornOnArrival, onNewPreview, seriesLeftOut } from '~/composables/chartSnapshot'
import { reducedMotion } from '~/composables/useNodeSlide'
import { draggedField, endFieldDrag, fieldDragOf } from '~/composables/fieldDrag'
import {
  PALETTE,
  bulletOption,
  comboOption,
  funnelOption,
  gaugeOption,
  heatmapOption,
  lastChange,
  notAboveZero,
  pieSlices,
  toNumber,
  treemapOption,
  useKindCtx,
  waterfallOption,
  type PieTotals,
  type Spark,
} from '~/composables/chartKinds'

use([
  CanvasRenderer, BarChart, LineChart, PieChart, TreemapChart, ScatterChart, GaugeChart, FunnelChart, HeatmapChart,
  GridComponent, TooltipComponent, LegendComponent, VisualMapContinuousComponent,
])

const { t } = useI18n()
const fmtx = useFormat()

const props = defineProps<{
  columns: ColumnInfo[] // columns out of the selected node
  query: (ops: Operation[], limit?: number) => Promise<PreviewResult | null>
  // the chart's settings, for who keeps them (a saved view): given back when it opens
  settings?: ChartSettings | null
  // the person composes the chart (the Viewer): no column is chosen for them, so nothing is
  // asked of the engine until they choose, and a field dragged over the chart finds two
  // places to land, the axis and the value
  manual?: boolean
}>()
const emit = defineEmits<{
  (e: 'update:settings', s: ChartSettings): void
  // a field dropped on the chart found its place (for who announces it)
  (e: 'placed', name: string, slot: 'axis' | 'value'): void
}>()

// PALETTE (chartKinds.ts): the VALIDATED categorical palette, MAX 5 series — never cycle
// the hues past the slots, the extra ones are flagged.
const OTHER_COLOR = '#8b93a7' // neutral grey for the "Other" slice
const MAX_SERIES = PALETTE.length

// "chrome" colours (axes, texts, tooltip backgrounds) from the current theme: reading the
// tokens lives in a shared composable — it was copied identically here, in ScheduleLoad
// and in audit.vue, and was missing altogether in RunCalendar and RunGantt.
const { ui } = useChartTheme()

// Two kinds lucide has no picture for, drawn in its grammar (a 24-unit box, 2px round
// strokes, the bars as strokes on the L of the axes, like its chart-column)
const lucideLike = (paths: string[]): FunctionalComponent<{ size?: number }> => (p) =>
  h('svg', {
    xmlns: 'http://www.w3.org/2000/svg', width: p.size ?? 24, height: p.size ?? 24, viewBox: '0 0 24 24',
    fill: 'none', stroke: 'currentColor', 'stroke-width': 2, 'stroke-linecap': 'round', 'stroke-linejoin': 'round',
  }, paths.map((d): VNode => h('path', { d })))
const AXES = 'M3 3v16a2 2 0 0 0 2 2h16'
const WaterfallIcon = lucideLike([AXES, 'M8 17V9', 'M13 9v3', 'M18 17v-5']) // up, down, the total
const BulletIcon = lucideLike([AXES, 'M7 8h8', 'M18 5v6', 'M7 15h5', 'M15 12v6']) // a bar each, and its target

// the first six as they always were, then the kinds that compose, then those of one number
const CHART_GROUPS = [
  [
    { id: 'bar', icon: BarChart3 },
    { id: 'line', icon: ChartLine },
    { id: 'area', icon: ChartArea },
    { id: 'pie', icon: ChartPie },
    { id: 'treemap', icon: LayoutGrid },
    { id: 'scatter', icon: ChartScatter },
  ],
  [
    { id: 'combo', icon: ChartNoAxesCombined },
    { id: 'waterfall', icon: WaterfallIcon },
    { id: 'funnel', icon: Funnel },
    { id: 'heatmap', icon: Grid3x3 },
  ],
  [
    { id: 'kpi', icon: TrendingUp },
    { id: 'gauge', icon: Gauge },
    { id: 'bullet', icon: BulletIcon },
  ],
] as const
type ChartType = (typeof CHART_GROUPS)[number][number]['id']
const KNOWN_TYPES = new Set<string>(CHART_GROUPS.flat().map((ct) => ct.id))

const chartTypeLabels = computed<Record<ChartType, string>>(() => ({
  bar: t('chartPanel.barChart'),
  line: t('chartPanel.lineChart'),
  area: t('chartPanel.areaChart'),
  pie: t('chartPanel.pieChart'),
  treemap: t('chartPanel.treemapChart'),
  scatter: t('chartPanel.scatterChart'),
  combo: t('chartPanel.comboChart'),
  waterfall: t('chartPanel.waterfallChart'),
  funnel: t('chartPanel.funnelChart'),
  heatmap: t('chartPanel.heatmapChart'),
  kpi: t('chartPanel.kpiChart'),
  gauge: t('chartPanel.gaugeChart'),
  bullet: t('chartPanel.bulletChart'),
}))

const AGGS = ['count', 'sum', 'mean', 'min', 'max', 'median', 'n_unique']
const ADDITIVE = new Set(['count', 'sum']) // combinable client-side (the "Other" slice)

// function options with a readable label (without count for the scatter's axes)
const funcOptions = (noCount = false) =>
  AGGS.filter((a) => !noCount || a !== 'count').map((a) => ({ value: a, label: AGG_LABELS[a] ?? a }))

const chartType = ref<ChartType>('bar')
const xCol = ref('') // dimension (or "point" for the scatter)
const byCol = ref('') // stratification into series (empty = none)
const func = ref('count')
const yCol = ref('')
// scatter: two independent aggregations
const xFunc = ref('sum')
const xNumCol = ref('')
const yFunc = ref('sum')
const yNumCol = ref('')
const topN = ref(20)
// a second measure: the combo's line, the bullet's target
const func2 = ref('sum')
const y2Col = ref('')
// the KPI's periods: its trend line and its change (empty = the number alone)
const trendCol = ref('')
// the gauge's scale and target (null = automatic, none)
const scaleMin = ref<number | null>(null)
const scaleMax = ref<number | null>(null)
const target = ref<number | null>(null)

const numOrNull = (v: unknown) => (typeof v === 'number' && Number.isFinite(v) ? v : null)

// the settings in from who keeps them, and out at every change. A view saved before the
// later kinds has none of their fields: they go back to their starting values, and what
// it had opens as it was.
function applySettings(s: ChartSettings | null | undefined) {
  if (!s) return
  if (KNOWN_TYPES.has(s.type)) chartType.value = s.type as ChartType
  for (const [r, v] of [[xCol, s.x], [byCol, s.by], [func, s.func], [yCol, s.y], [xFunc, s.xFunc],
                        [xNumCol, s.xNum], [yFunc, s.yFunc], [yNumCol, s.yNum]] as const) {
    if (typeof v === 'string') r.value = v
  }
  if (typeof s.topN === 'number') topN.value = s.topN
  func2.value = typeof s.func2 === 'string' ? s.func2 : 'sum'
  y2Col.value = typeof s.y2 === 'string' ? s.y2 : ''
  trendCol.value = typeof s.trend === 'string' ? s.trend : ''
  scaleMin.value = numOrNull(s.min)
  scaleMax.value = numOrNull(s.max)
  target.value = numOrNull(s.target)
}
// What goes out comes back as the prop: applied again, an echo would be harmless while
// one change makes one emit — but a kind that picks its column by itself makes two in a
// row, and the first echo, arriving after, put the column back to empty. The settings
// this panel emitted are not applied again.
const emitted = new WeakSet<object>()
applySettings(props.settings)
watch(() => props.settings, (s) => {
  if (!s || !emitted.has(toRaw(s))) applySettings(s)
})
watch([chartType, xCol, byCol, func, yCol, xFunc, xNumCol, yFunc, yNumCol, topN, func2, y2Col, trendCol, scaleMin,
       scaleMax, target], () => {
  const s: ChartSettings = {
    type: chartType.value, x: xCol.value, by: byCol.value, func: func.value, y: yCol.value, xFunc: xFunc.value,
    xNum: xNumCol.value, yFunc: yFunc.value, yNum: yNumCol.value, topN: topN.value, func2: func2.value,
    y2: y2Col.value, trend: trendCol.value, min: scaleMin.value, max: scaleMax.value, target: target.value,
  }
  emitted.add(s)
  emit('update:settings', s)
})

const numericCols = computed(() =>
  props.columns.filter((c) => /Int|Float|Decimal/i.test(c.dtype)).map((c) => c.name),
)
const allCols = computed(() => props.columns.map((c) => c.name))

const isScatter = computed(() => chartType.value === 'scatter')
// one number over the whole dataset: no X
const isOne = computed(() => chartType.value === 'gauge' || chartType.value === 'kpi')
// the X stratified into series (bar, line, area, scatter), or the heatmap's rows (required
// there); the others read one category, the X itself
const supportsBy = computed(() => ['bar', 'line', 'area', 'scatter', 'heatmap'].includes(chartType.value))
const needsY = computed(() => {
  if (isScatter.value) return false
  // over the whole dataset there is no X whose values to count: a distinct count needs its column
  if (isOne.value) return func.value !== 'count'
  return func.value !== 'count' && func.value !== 'n_unique'
})
const yOptions = computed(() => (isOne.value && func.value === 'n_unique' ? allCols.value : numericCols.value))
const usesY2 = computed(() => chartType.value === 'combo' || chartType.value === 'bullet')
const needsY2 = computed(() => usesY2.value && func2.value !== 'count' && func2.value !== 'n_unique')
const y2Label = computed(() => (chartType.value === 'combo' ? t('chartPanel.lineMeasure') : t('chartPanel.target')))
// the «top» limits what is drawn: shown wherever it does (a line split in series draws them all)
const showsTop = computed(() =>
  ['bar', 'treemap', 'combo', 'waterfall', 'funnel', 'heatmap', 'bullet'].includes(chartType.value) ||
  ((chartType.value === 'line' || chartType.value === 'area') && !byCol.value))

// a kind that reads one more column starts with one chosen, instead of an empty chart
watch(chartType, (kind) => {
  if (kind === 'heatmap' && !byCol.value) {
    const others = allCols.value.filter((c) => c !== xCol.value)
    byCol.value = others.find((c) => !numericCols.value.includes(c)) ?? others[0] ?? ''
  }
  if (usesY2.value && needsY2.value && !y2Col.value) {
    y2Col.value = numericCols.value.find((c) => c !== yCol.value) ?? numericCols.value[0] ?? ''
  }
})

// What is on screen: the question that was asked and what was answered, together. The drawing reads
// these and never the controls, which may already say something else while the new rows are on
// their way (a line's first rows drawn as a pie's slices were slices that never existed).
interface Question {
  type: ChartType
  x: string
  by: string // empty where the kind is not stratified
  func: string
  y: string
  xFunc: string
  xNum: string
  yFunc: string
  yNum: string
  topN: number
  func2: string
  y2: string
}
interface Drawn extends Question {
  rows: Record<string, any>[]
  spark: Spark | null // the KPI's trend
  totals: PieTotals | null // the pie's every category, for «Other» and those left out
  born: boolean // grows from its own zero: a kind just chosen with the pointer
}
const drawn = shallowRef<Drawn | null>(null)
const loading = ref(false)
const error = ref('')

const HEAT_CELLS = 1000
const SPARK_POINTS = 24
// the gauge's and the KPI's group: a constant column (a group_by with no key is not
// something every engine takes); `count` counts it, that is the rows
const ALL = '__all'
const ONE_GROUP: Operation = { type: 'compute', params: { columns: [{ name: ALL, expr: '1' }] } }

// Only the LAST refresh writes the state. The chart's queries now cancel each other
// (whoever hosts the panel sends them on a slot): without this guard a cancelled request,
// coming back AFTER the newest, would write "error" and empty the rows above the chart
// just drawn.
let refreshSeq = 0
// the kind the pointer chose, until its drawing arrives
let picked: ChartType | null = null
const askedNow = (): Question => ({
  type: chartType.value, x: xCol.value, by: supportsBy.value ? byCol.value : '', func: func.value, y: yCol.value,
  xFunc: xFunc.value, xNum: xNumCol.value, yFunc: yFunc.value, yNum: yNumCol.value, topN: topN.value,
  func2: func2.value, y2: y2Col.value,
})
function arrive(q: Question, rows: Record<string, any>[], spark: Spark | null = null, totals: PieTotals | null = null) {
  const born = !!import.meta.client && bornOnArrival({
    from: drawn.value?.type ?? null, to: q.type, picked, rows: rows.length, reduced: reducedMotion(),
  })
  picked = null
  drawn.value = { ...q, rows, spark, totals, born }
}
async function refresh() {
  const seq = ++refreshSeq
  const q = askedNow()
  error.value = ''
  if ((!xCol.value && !isOne.value) || (needsY.value && !yCol.value) || (isScatter.value && (!xNumCol.value || !yNumCol.value)) ||
      (chartType.value === 'heatmap' && !byCol.value) || (needsY2.value && !y2Col.value)) {
    // incomplete configuration: the query in flight (if any) has an old seq and would no
    // longer turn the spinner off — it is turned off here, and the rows do not stay stale
    loading.value = false
    drawn.value = null
    picked = null
    return
  }
  loading.value = true
  try {
    if (isOne.value) {
      await refreshOne(seq, q)
      return
    }
    const by = q.by ? [q.by] : []
    let ops: Operation[]
    if (q.type === 'scatter') {
      // every point = a group; X and Y = two aggregations over the whole dataset
      ops = [
        {
          type: 'group_by',
          params: {
            by: [q.x, ...by],
            aggregations: [
              { column: q.xNum, func: q.xFunc, alias: '__x' },
              { column: q.yNum, func: q.yFunc, alias: '__y' },
            ],
          },
        },
        { type: 'sort', params: { by: '__x', descending: true } },
        { type: 'limit', params: { n: 1000 } },
      ]
    } else {
      const aggCol = q.y || q.x
      const aggregations = [{ column: aggCol, func: q.func, alias: '__value' }]
      if (usesY2.value) aggregations.push({ column: q.y2 || q.x, func: q.func2, alias: '__value2' })
      // the sequences go along their X; the rest from the largest
      const alongX = ['line', 'area', 'combo', 'waterfall'].includes(q.type)
      ops = [
        { type: 'group_by', params: { by: [q.x, ...by], aggregations } },
        alongX
          ? { type: 'sort', params: { by: q.x, descending: false } }
          : { type: 'sort', params: { by: '__value', descending: true } },
        { type: 'limit', params: { n: q.type === 'heatmap' ? HEAT_CELLS : by.length ? 1000 : Math.max(q.topN, 1) } },
      ]
    }
    const res = await props.query(ops, 1000)
    if (seq !== refreshSeq) return
    // the pie's «Other»: the measure over every category, which the rows (the first
    // ones only) cannot add up to. After the first query: on the same slot, two together
    // would cancel each other
    const totals = q.type === 'pie' ? await pieTotalsOf(q) : null
    if (seq === refreshSeq) arrive(q, res?.rows ?? [], null, totals)
  } catch (e) {
    if (seq === refreshSeq) {
      drawn.value = null
      picked = null
      error.value = errMessage(e)
    }
  } finally {
    if (seq === refreshSeq) loading.value = false
  }
}

// Over every category: the measure of those above zero added up, how many they are and
// how many categories there are in all — the categories' aggregates, then one group of
// them all (a pie draws only what is above zero)
async function pieTotalsOf(q: Question): Promise<PieTotals | null> {
  const res = await props.query([
    { type: 'group_by', params: { by: [q.x], aggregations: [{ column: q.y || q.x, func: q.func, alias: '__value' }] } },
    { type: 'compute', params: { columns: [
      { name: ALL, expr: '1' },
      { name: '__up', expr: 'CASE WHEN __value > 0 THEN 1 ELSE 0 END' },
      { name: '__pos', expr: 'CASE WHEN __value > 0 THEN __value ELSE 0 END' },
    ] } },
    { type: 'group_by', params: { by: [ALL], aggregations: [
      { column: '__pos', func: 'sum', alias: '__total' },
      { column: '__up', func: 'sum', alias: '__cats' },
      { column: ALL, func: 'count', alias: '__every' },
    ] } },
  ], 1)
  const row = res?.rows?.[0]
  const value = toNumber(row?.__total)
  const count = toNumber(row?.__cats)
  const every = toNumber(row?.__every)
  return value == null || count == null ? null : { value, count, ...(every != null ? { every } : {}) }
}

// The gauge's and the KPI's number: one aggregate over the whole dataset. Then, for a KPI
// with its periods, the same aggregate per period: the last SPARK_POINTS of them (asked
// from the latest, drawn in their order). One query after the other: on the same slot,
// two together would cancel each other.
async function refreshOne(seq: number, q: Question) {
  const agg = { column: needsY.value ? q.y : ALL, func: q.func, alias: '__value' }
  const total = await props.query([ONE_GROUP, { type: 'group_by', params: { by: [ALL], aggregations: [agg] } }], 1)
  if (seq !== refreshSeq) return
  let trend: Spark | null = null
  const period = q.type === 'kpi' ? trendCol.value : ''
  if (period) {
    const res = await props.query([
      ONE_GROUP,
      { type: 'group_by', params: { by: [period], aggregations: [agg] } },
      { type: 'sort', params: { by: period, descending: true } },
      { type: 'limit', params: { n: SPARK_POINTS } },
    ], SPARK_POINTS)
    if (seq !== refreshSeq) return
    const points = (res?.rows ?? []).filter((r) => r[period] != null).reverse()
    trend = { cats: points.map((r) => String(r[period])), values: points.map((r) => toNumber(r.__value)) }
  }
  arrive(q, total?.rows ?? [], trend)
}

watch(
  () => props.columns,
  (cols, before) => {
    const asked = JSON.stringify(askedNow())
    if (cols.length) {
      if (!cols.some((c) => c.name === xCol.value)) xCol.value = props.manual ? '' : cols[0].name
      for (const r of [yCol, byCol, xNumCol, yNumCol, y2Col, trendCol]) {
        if (r.value && !cols.some((c) => c.name === r.value)) r.value = ''
      }
    }
    const then = onNewPreview({ manual: !!props.manual, columns: cols.length, first: !before,
                                sameQuestion: asked === JSON.stringify(askedNow()) })
    if (then === 'ask') void refresh()
    if (then !== 'clear') return
    ++refreshSeq // an answer still on its way is thrown away
    drawn.value = null
    loading.value = false
    error.value = ''
    picked = null
  },
  { immediate: true },
)
// immediate: the columns' watch above already set the axes before this one existed, and the
// chart stayed blank («Choose the columns…») with them chosen, until a control changed
// (the gauge's scale and target are drawn, not asked: they do not query again)
watch([chartType, xCol, byCol, yCol, func, xFunc, xNumCol, yFunc, yNumCol, topN, func2, y2Col, trendCol], refresh,
      { immediate: true })

// ── a field put on the chart (the Viewer): dropped on one of two places, or sent by a key ──
const isNumeric = (name: string) => numericCols.value.includes(name)
const typeKnown = (name: string) => !!props.columns.find((c) => c.name === name)?.dtype
/** Does the value take this field? A number, or a field whose type is not known yet. */
function valueTakes(name: string): boolean {
  if (isOne.value && func.value === 'n_unique') return true
  return isNumeric(name) || !typeKnown(name)
}
/** The field on the axis (the X, the scatter's point, a KPI's periods) or on the value (the
 *  Y; a count becomes a sum, which is what a number dropped on a chart asks for). Left to
 *  the panel, a number is a value and anything else the axis. False when it has no place. */
function placeField(name: string, where?: 'axis' | 'value'): boolean {
  if (!props.columns.some((c) => c.name === name)) return false
  const slot = where ?? (isNumeric(name) ? 'value' : 'axis')
  if (slot === 'axis') {
    if (chartType.value === 'gauge') return false
    if (chartType.value === 'kpi') trendCol.value = name
    else {
      if (byCol.value === name) byCol.value = ''
      xCol.value = name
    }
    return true
  }
  if (!valueTakes(name)) return false
  if (isScatter.value) {
    if (!xNumCol.value) xNumCol.value = name
    else yNumCol.value = name
    return true
  }
  if (func.value === 'count' || (func.value === 'n_unique' && !isOne.value)) func.value = 'sum'
  yCol.value = name
  return true
}
const dragging = computed(() => (props.manual ? draggedField.value : null))
const overSlot = ref<'' | 'axis' | 'value'>('')
watch(dragging, (d) => { if (!d) overSlot.value = '' })
const axisLabel = computed(() => (chartType.value === 'kpi' ? t('chartPanel.trend') : isScatter.value ? t('chartPanel.point') : t('chartPanel.dropAxis')))
function onSlotOver(e: DragEvent, slot: 'axis' | 'value') {
  const p = fieldDragOf(e)
  if (!p) return
  const ok = slot === 'axis' ? chartType.value !== 'gauge' : valueTakes(p.name)
  overSlot.value = ok ? slot : ''
  // a place that does not take the field is no drop target: the browser says «not here»
  if (!ok) return
  e.preventDefault()
  if (e.dataTransfer) e.dataTransfer.dropEffect = 'copy'
}
function onSlotDrop(e: DragEvent, slot: 'axis' | 'value') {
  const p = fieldDragOf(e)
  if (!p) return
  e.preventDefault()
  e.stopPropagation()
  overSlot.value = ''
  endFieldDrag()
  if (placeField(p.name, slot)) emit('placed', p.name, slot)
}
defineExpose({ placeField, refresh })

// Text → safe HTML. Needed ONLY inside ECharts' tooltip formatters, which are the only
// point of the frontend where we build HTML from a string.
const esc = (v: unknown) =>
  String(v).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c] as string)

const fmt = { format: (n: number) => fmtx.number(n, 2) } // in the interface's language

// ── the drawing, from the snapshot ──
const rows = computed(() => drawn.value?.rows ?? [])
const measureName = (f: string, column: string) => (f === 'count' ? t('chartPanel.countLabel') : `${f}(${column})`)
const seriesName = computed(() => {
  const d = drawn.value
  if (!d) return ''
  return d.type === 'scatter' ? `${d.yFunc}(${d.yNum})` : measureName(d.func, d.y || d.x)
})
const seriesName2 = computed(() => (drawn.value ? measureName(drawn.value.func2, drawn.value.y2 || drawn.value.x) : ''))
const capped = computed(() => drawn.value?.type === 'heatmap' && rows.value.length >= HEAT_CELLS)
// series past the palette's 5 slots
const droppedSeries = computed(() => (drawn.value && drawn.value.type !== 'heatmap'
  ? seriesLeftOut(rows.value, drawn.value.by, MAX_SERIES) : 0))

// what the shared builders (chartKinds.ts) need: the theme and the numbers in the interface's language
const kindCtx = useKindCtx(ui)

const kpi = computed(() => {
  const d = drawn.value
  if (d?.type !== 'kpi' || !d.rows.length) return null
  return {
    value: toNumber(d.rows[0].__value),
    spark: d.spark?.cats.length ? d.spark : null,
    change: d.spark ? lastChange(kindCtx.value, d.spark) : null,
  }
})

// the heatmap's two axes: the topN categories of each with the largest totals, in their
// natural order (months, days, names: 2 before 10)
function heatAxes(d: Drawn) {
  const pick = (col: string) => {
    const totals = new Map<string, number>()
    for (const r of rows.value) {
      const k = String(r[col])
      totals.set(k, (totals.get(k) ?? 0) + Math.abs(toNumber(r.__value) ?? 0))
    }
    return [...totals.entries()].sort((a, b) => b[1] - a[1]).slice(0, Math.max(d.topN, 1)).map(([k]) => k)
      .sort((a, b) => a.localeCompare(b, undefined, { numeric: true }))
  }
  const xCats = pick(d.x)
  const yCats = pick(d.by)
  const xi = new Map(xCats.map((c, i) => [c, i]))
  const yi = new Map(yCats.map((c, i) => [c, i]))
  const cells: [number, number, number][] = []
  for (const r of rows.value) {
    const x = xi.get(String(r[d.x]))
    const y = yi.get(String(r[d.by]))
    const v = toNumber(r.__value)
    if (x !== undefined && y !== undefined && v != null) cells.push([x, y, v])
  }
  return { xCats, yCats, cells }
}

// ── Client-side pivot for the "by" (top MAX_SERIES by total) ─────────────────
function pivotBydata(d: Drawn) {
  const by = d.by
  const totals = new Map<string, number>()
  for (const r of rows.value) {
    const k = String(r[by])
    totals.set(k, (totals.get(k) ?? 0) + Math.abs(Number(r.__value) || 0))
  }
  const ranked = [...totals.entries()].sort((a, b) => b[1] - a[1]).map(([k]) => k)
  const kept = ranked.slice(0, MAX_SERIES)

  // X categories: for lines = natural order (sorted by X already); for bars = by total
  const catTotals = new Map<string, number>()
  const catOrder: string[] = []
  for (const r of rows.value) {
    const c = String(r[d.x])
    if (!catTotals.has(c)) catOrder.push(c)
    catTotals.set(c, (catTotals.get(c) ?? 0) + (Number(r.__value) || 0))
  }
  const cats =
    d.type === 'bar'
      ? [...catTotals.entries()].sort((a, b) => b[1] - a[1]).slice(0, d.topN).map(([c]) => c)
      : catOrder

  const catIdx = new Map(cats.map((c, i) => [c, i]))
  const series = kept.map((k) => ({ name: k, data: cats.map(() => null as number | null) }))
  const sIdx = new Map(kept.map((k, i) => [k, i]))
  for (const r of rows.value) {
    const si = sIdx.get(String(r[by]))
    const ci = catIdx.get(String(r[d.x]))
    if (si !== undefined && ci !== undefined) series[si].data[ci] = r.__value
  }
  return { cats, series }
}

// ── the parts of a whole: only what is above zero ───────────────────────────
// the pie: top-5 categories + "Other", every category past them over the whole dataset
// (only for additive functions: an average of averages would be wrong → only the top-5)
const pie = computed(() => pieSlices(
  rows.value.map((r) => ({ name: String(r[drawn.value!.x]), value: toNumber(r.__value) })),
  MAX_SERIES,
  drawn.value?.totals ?? null,
  ADDITIVE.has(drawn.value?.func ?? ''),
))
const PARTS = new Set<ChartType>(['pie', 'treemap', 'funnel'])
// the categories a pie, a treemap or a funnel leaves out (at zero or below, or empty), and
// none to draw at all: an all-zero pie was drawn as equal slices
const notDrawn = computed(() => {
  const d = drawn.value
  if (!d?.rows.length || !PARTS.has(d.type)) return 0
  if (d.type === 'pie') return pie.value.leftOut
  return notAboveZero(d.rows.slice(0, Math.max(d.topN, 1)).map((r) => toNumber(r.__value)))
})
const nothingToDraw = computed(() => !!rows.value.length && PARTS.has(drawn.value!.type)
  && !rows.value.some((r) => (toNumber(r.__value) ?? 0) > 0))

// ── ECharts option ──────────────────────────────────────────────────────────
// "chrome" styles derived from the current theme (computed on `ui`)
const AXIS_STYLE = computed(() => ({
  // a long category cut with an ellipsis (the tooltip has it whole): uncut, all the labels
  // but one were hidden, that one clipped at the chart's edge
  axisLabel: { color: ui.value.muted, hideOverlap: true, interval: 0, width: 120, overflow: 'truncate' as const },
  axisLine: { lineStyle: { color: ui.value.border } },
  axisTick: { show: false },
}))
const TOOLTIP_BASE = computed(() => ({
  backgroundColor: ui.value.panel2,
  borderColor: ui.value.border,
  textStyle: { color: ui.value.text, fontSize: 12 },
  valueFormatter: (v: any) => fmt.format(v),
}))
const LEGEND_BASE = computed(() => ({ textStyle: { color: ui.value.muted, fontSize: 11 }, top: 0, icon: 'circle' }))

// ECharts' own transitions move marks before their axis, and played on every change: a drawing
// moves only when it is born
const option = computed(() => {
  const birth = {
    animationDuration: BIRTH_MS,
    animationDelay: 80, // the drawing before it has faded
    animationEasing: 'cubicOut' as const,
  }
  const o: Record<string, any> = drawing()
  // said on each series too: a pie's own default (a second) wins over the chart's
  return {
    ...o,
    ...birth,
    animation: !!drawn.value?.born,
    animationDurationUpdate: 0,
    series: o.series?.map((s: object) => ({ ...s, ...birth })),
  }
})

function drawing() {
  const d = drawn.value
  if (!d) return {}
  const kind = d.type
  const AXIS = AXIS_STYLE.value
  const TOOLTIP = TOOLTIP_BASE.value
  const LEGEND = LEGEND_BASE.value
  const c = ui.value

  // the later kinds: drawn by the builders the chat shares
  const kc = kindCtx.value
  const catsOf = () => rows.value.map((r) => String(r[d.x]))
  const valsOf = (key = '__value') => rows.value.map((r) => toNumber(r[key]))
  switch (kind) {
    case 'kpi': return {} // a KpiCard, not a chart
    case 'gauge':
      return gaugeOption(kc, { value: toNumber(rows.value[0]?.__value), name: seriesName.value, min: scaleMin.value,
                              max: scaleMax.value, target: target.value })
    case 'waterfall': return waterfallOption(kc, { cats: catsOf(), values: valsOf(), name: seriesName.value })
    case 'funnel': return funnelOption(kc, { cats: catsOf(), values: valsOf(), name: seriesName.value })
    case 'heatmap': return heatmapOption(kc, { ...heatAxes(d), name: seriesName.value })
    case 'combo':
      return comboOption(kc, { cats: catsOf(), bars: valsOf(), line: valsOf('__value2'), barName: seriesName.value,
                              lineName: seriesName2.value })
    case 'bullet':
      return bulletOption(kc, { cats: catsOf(), values: valsOf(), targets: valsOf('__value2'), name: seriesName.value,
                               targetName: seriesName2.value })
  }

  if (kind === 'pie') {
    const { slices, other } = pie.value
    const data = slices.map((s, i) => ({ ...s, itemStyle: { color: PALETTE[i] } }))
    if (other) {
      data.push({ name: t('chartPanel.otherGroup', { n: other.count }), value: other.value, itemStyle: { color: OTHER_COLOR } })
    }
    return {
      backgroundColor: 'transparent',
      tooltip: { ...TOOLTIP, trigger: 'item' },
      series: [{
        name: seriesName.value,
        type: 'pie',
        radius: ['42%', '72%'], // donut
        itemStyle: { borderColor: c.panel, borderWidth: 2 }, // spacer between slices
        label: { color: c.text, fontSize: 11, formatter: '{b}\n{d}%' },
        labelLine: { lineStyle: { color: c.border } },
        data,
      }],
    }
  }
  if (kind === 'treemap') {
    const top = rows.value.slice(0, Math.max(d.topN, 1))
    return treemapOption(kc, { cats: top.map((r) => String(r[d.x])), values: top.map((r) => toNumber(r.__value)),
                               name: seriesName.value })
  }

  if (kind === 'scatter') {
    const by = d.by
    let seriesDefs: { name: string; rows: Record<string, any>[] }[]
    if (by) {
      const groups = new Map<string, Record<string, any>[]>()
      for (const r of rows.value) {
        const k = String(r[by])
        if (!groups.has(k)) groups.set(k, [])
        groups.get(k)!.push(r)
      }
      const ranked = [...groups.entries()].sort((a, b) => b[1].length - a[1].length)
      seriesDefs = ranked.slice(0, MAX_SERIES).map(([name, rs]) => ({ name, rows: rs }))
    } else {
      seriesDefs = [{ name: seriesName.value, rows: rows.value }]
    }
    return {
      backgroundColor: 'transparent',
      color: PALETTE,
      grid: { left: 8, right: 16, top: seriesDefs.length > 1 ? 30 : 24, bottom: 8, containLabel: true },
      ...(seriesDefs.length > 1 ? { legend: LEGEND } : {}),
      tooltip: {
        ...TOOLTIP,
        trigger: 'item',
        // esc() REQUIRED on every dynamic piece: a FUNCTION formatter does not go through
        // ECharts' escaping (it does that only on the default formatter) and the result ends up
        // in innerHTML. `p.data.name` is a cell's raw value and the column names come from the
        // dataset: without escaping, an `<img src=x onerror=...>` in a text column runs script in
        // whoever hovers on a dot.
        // Audit 2026-09-19, A6.
        formatter: (p: any) =>
          `${esc(p.data.name)}<br/>${esc(d.xFunc)}(${esc(d.xNum)}): <b>${esc(fmt.format(p.data.value[0]))}</b>` +
          `<br/>${esc(d.yFunc)}(${esc(d.yNum)}): <b>${esc(fmt.format(p.data.value[1]))}</b>`,
      },
      xAxis: { type: 'value', ...AXIS, splitLine: { lineStyle: { color: c.borderSoft } } },
      yAxis: { type: 'value', ...AXIS, splitLine: { lineStyle: { color: c.border } } },
      series: seriesDefs.map((s) => ({
        name: s.name,
        type: 'scatter',
        symbolSize: 9,
        itemStyle: { opacity: 0.75, borderColor: c.panel, borderWidth: 1 },
        data: s.rows.map((r) => ({ name: String(r[d.x]), value: [r.__x, r.__y] })),
      })),
    }
  }

  // bar / line / area
  const isBar = kind === 'bar'
  let cats: string[]
  let seriesList: any[]
  if (d.by) {
    const piv = pivotBydata(d)
    cats = piv.cats
    seriesList = piv.series.map((s) =>
      isBar
        ? { name: s.name, type: 'bar', data: s.data, barMaxWidth: 20, itemStyle: { borderRadius: [3, 3, 0, 0] } }
        : {
            name: s.name,
            type: 'line',
            data: s.data,
            lineStyle: { width: 2 },
            symbol: 'circle',
            symbolSize: 7,
            showSymbol: cats.length <= 30,
            ...(kind === 'area' ? { areaStyle: { opacity: 0.12 } } : {}),
          },
    )
  } else {
    cats = rows.value.map((r) => String(r[d.x]))
    const vals = rows.value.map((r) => r.__value)
    seriesList = [
      isBar
        ? { name: seriesName.value, type: 'bar', data: vals, barMaxWidth: 28, itemStyle: { borderRadius: [4, 4, 0, 0] } }
        : {
            name: seriesName.value,
            type: 'line',
            data: vals,
            lineStyle: { width: 2 },
            symbol: 'circle',
            symbolSize: 8,
            showSymbol: vals.length <= 30,
            ...(kind === 'area' ? { areaStyle: { opacity: 0.15 } } : {}),
          },
    ]
  }
  return {
    backgroundColor: 'transparent',
    color: PALETTE,
    grid: { left: 8, right: 16, top: seriesList.length > 1 ? 30 : 28, bottom: 8, containLabel: true },
    ...(seriesList.length > 1 ? { legend: LEGEND } : {}), // ≥2 series → legend always
    tooltip: {
      ...TOOLTIP,
      trigger: isBar ? 'item' : 'axis',
      axisPointer: isBar ? undefined : { type: 'cross', label: { backgroundColor: c.panel2 } },
    },
    xAxis: { type: 'category', data: cats, ...AXIS },
    yAxis: {
      type: 'value',
      axisLabel: { color: c.muted, formatter: (v: number) => fmt.format(v) },
      splitLine: { lineStyle: { color: c.border } },
    },
    series: seriesList,
  }
}

// what the drawing leaves out, said above it
const note = computed(() => {
  if (droppedSeries.value) return t('chartPanel.droppedSeries', { n: droppedSeries.value })
  if (capped.value) return t('chartPanel.largestCells', { n: HEAT_CELLS })
  if (notDrawn.value && !nothingToDraw.value) return t('chartPanel.notDrawn', { n: notDrawn.value }, notDrawn.value)
  return ''
})

// ── from the old drawing to the new ──
// a change of kind fades the old one at once; other changes only if the answer is slow to come
const turning = computed(() => !!drawn.value && drawn.value.type !== chartType.value)
const byPointer = ref(false)
function pickKind(kind: ChartType, e: MouseEvent) {
  picked = e.detail > 0 && kind !== chartType.value ? kind : null
  chartType.value = kind
}
// the new chart is another instance: a picture of the old one stays over it for the time of its fade
const plotEl = ref<HTMLElement | null>(null)
const drawEl = ref<HTMLElement | null>(null)
watch(drawn, (next) => {
  if (!next?.born) return
  const host = plotEl.value
  const canvas = drawEl.value?.querySelector('canvas')
  // a drawing with no height (a panel drawn shut) has no picture to keep: drawImage would throw
  if (!host || !canvas?.width || !canvas.height) return
  const ghost = document.createElement('canvas')
  ghost.width = canvas.width
  ghost.height = canvas.height
  ghost.getContext('2d')?.drawImage(canvas, 0, 0)
  const at = canvas.getBoundingClientRect()
  const box = host.getBoundingClientRect()
  ghost.className = 'cp-ghost'
  ghost.setAttribute('aria-hidden', 'true')
  ghost.style.cssText = `position:absolute;pointer-events:none;left:${at.left - box.left}px;top:${at.top - box.top}px;width:${at.width}px;height:${at.height}px`
  const opacity = getComputedStyle(drawEl.value!).opacity
  host.appendChild(ghost)
  ghost.animate([{ opacity }, { opacity: 0 }], { duration: 100, fill: 'forwards' }).onfinish = () => ghost.remove()
}, { flush: 'pre' })
</script>

<template>
  <div class="chartpanel" @pointerdown.capture="byPointer = true" @keydown.capture="byPointer = false">
    <!-- the kinds in a row of their own, what the chosen one reads in a second of a fixed height:
         nothing of the answer (waiting, notes) is written there, so the drawing never jumps -->
    <div class="kinds">
      <div v-roving.slide class="typebtns" role="radiogroup" :aria-label="$t('chartPanel.chartType')">
        <template v-for="(group, gi) in CHART_GROUPS" :key="gi">
          <span v-if="gi" class="typesep" aria-hidden="true" />
          <button
            v-for="ct in group"
            :key="ct.id"
            type="button"
            :class="{ active: chartType === ct.id }"
            :title="chartTypeLabels[ct.id]"
            :aria-label="chartTypeLabels[ct.id]"
            role="radio"
            :aria-checked="chartType === ct.id"
            @click="pickKind(ct.id, $event)"
          ><component :is="ct.icon" :size="14" aria-hidden="true" /></button>
        </template>
      </div>
      <button class="mini cp-refresh" :title="$t('chartPanel.refresh')" :aria-label="$t('chartPanel.refresh')" @click="refresh"><RefreshCw :size="13" /></button>
    </div>

    <TransitionGroup tag="div" class="controls" :class="{ xy: isScatter }" :name="byPointer ? 'cp-ctl' : 'cp-now'">
      <span v-if="!isOne" key="x" class="cgrp">
        <label>{{ isScatter ? $t('chartPanel.point') : 'X' }}</label>
        <Select v-model="xCol" :title="xCol || undefined" :options="allCols" class="csel" :placeholder="manual ? $t('chartPanel.columnPlaceholder') : undefined" />
      </span>

      <span v-if="isScatter" key="sx" class="cgrp two">
        <label>X</label>
        <Select v-model="xFunc" :title="AGG_LABELS[xFunc] ?? xFunc" :options="funcOptions(true)" class="fsel" />
        <Select v-model="xNumCol" :title="xNumCol || undefined" :options="numericCols" :placeholder="$t('chartPanel.numericColumnPlaceholder')" class="csel" />
      </span>
      <span v-if="isScatter" key="sy" class="cgrp two">
        <label>Y</label>
        <Select v-model="yFunc" :title="AGG_LABELS[yFunc] ?? yFunc" :options="funcOptions(true)" class="fsel" />
        <Select v-model="yNumCol" :title="yNumCol || undefined" :options="numericCols" :placeholder="$t('chartPanel.numericColumnPlaceholder')" class="csel" />
      </span>

      <span v-if="!isScatter" key="f" class="cgrp">
        <label>f</label>
        <Select v-model="func" :title="AGG_LABELS[func] ?? func" :options="funcOptions()" class="fsel" />
      </span>
      <span v-if="!isScatter && needsY" key="y" class="cgrp">
        <label>Y</label>
        <Select v-model="yCol" :title="yCol || undefined" :options="yOptions" :placeholder="$t('chartPanel.numericColumnPlaceholder')" class="csel" />
      </span>

      <!-- the second measure: the combo's line, the bullet's target -->
      <span v-if="usesY2" key="y2" class="cgrp two" :class="{ long: needsY2 }">
        <label>{{ y2Label }}</label>
        <Select v-model="func2" :title="AGG_LABELS[func2] ?? func2" :options="funcOptions()" class="fsel" :aria-label="`${y2Label}: f`" />
        <Select v-if="needsY2" v-model="y2Col" :title="y2Col || undefined" :options="numericCols" :placeholder="$t('chartPanel.numericColumnPlaceholder')" class="csel"
                :aria-label="`${y2Label}: Y`" />
      </span>

      <span v-if="supportsBy" key="by" class="cgrp">
        <label>by</label>
        <Select
          v-model="byCol" :title="byCol || undefined"
          :options="chartType === 'heatmap' ? allCols.filter((c) => c !== xCol) : [{ value: '', label: '—' }, ...allCols.filter((c) => c !== xCol)]"
          class="csel"
        />
      </span>

      <span v-if="chartType === 'kpi'" key="trend" class="cgrp">
        <label>{{ $t('chartPanel.trend') }}</label>
        <Select v-model="trendCol" :title="trendCol || undefined" :options="[{ value: '', label: '—' }, ...allCols]" class="csel" :aria-label="$t('chartPanel.trend')" />
      </span>

      <label v-if="chartType === 'gauge'" key="min" class="numf">{{ $t('chartPanel.min') }}
        <input type="number" class="numin" :value="scaleMin ?? ''" :placeholder="$t('chartPanel.auto')"
               @input="scaleMin = numOrNull(($event.target as HTMLInputElement).valueAsNumber)" /></label>
      <label v-if="chartType === 'gauge'" key="max" class="numf">{{ $t('chartPanel.max') }}
        <input type="number" class="numin" :value="scaleMax ?? ''" :placeholder="$t('chartPanel.auto')"
               @input="scaleMax = numOrNull(($event.target as HTMLInputElement).valueAsNumber)" /></label>
      <label v-if="chartType === 'gauge'" key="target" class="numf">{{ $t('chartPanel.target') }}
        <input type="number" class="numin" :value="target ?? ''" placeholder="—"
               @input="target = numOrNull(($event.target as HTMLInputElement).valueAsNumber)" /></label>

      <span v-if="showsTop" key="top" class="cgrp">
        <label>top</label>
        <input v-model.number="topN" type="number" min="1" max="200" class="topn" />
      </span>
    </TransitionGroup>

    <div ref="plotEl" class="plot" :class="{ 'cp-dragging': !!dragging, noted: !!note }">
      <RunLine :on="loading" />
      <span class="sr-only" role="status">{{ loading ? $t('chartPanel.computingFullDataset') : '' }}</span>
      <p v-if="note" class="cp-note" :title="note">{{ note }}</p>
      <!-- a field being dragged: its two places on the chart, over what is drawn -->
      <div v-if="dragging" class="cp-drop">
        <div
          v-if="chartType !== 'gauge'"
          class="cp-slot"
          :class="{ over: overSlot === 'axis' }"
          data-slot="axis"
          @dragover="onSlotOver($event, 'axis')"
          @dragleave="overSlot = ''"
          @drop="onSlotDrop($event, 'axis')"
        >
          <span class="cp-slot-name">{{ axisLabel }}</span>
          <span v-if="chartType !== 'kpi' && !isScatter" class="cp-slot-hint">{{ $t('chartPanel.dropAxisHint') }}</span>
        </div>
        <div
          class="cp-slot"
          :class="{ over: overSlot === 'value', no: !valueTakes(dragging.name) }"
          data-slot="value"
          @dragover="onSlotOver($event, 'value')"
          @dragleave="overSlot = ''"
          @drop="onSlotDrop($event, 'value')"
        >
          <span class="cp-slot-name">{{ $t('chartPanel.dropValue') }}</span>
          <span class="cp-slot-hint">{{ valueTakes(dragging.name) ? $t('chartPanel.dropValueHint') : $t('chartPanel.dropValueNumbers') }}</span>
        </div>
      </div>
      <div ref="drawEl" class="cp-draw" :class="{ before: loading && !!drawn, turning, keys: !byPointer }">
        <KpiCard v-if="kpi" :label="seriesName" :value="kpi.value" :change="kpi.change" :spark="kpi.spark" />
        <p v-else-if="nothingToDraw" class="muted empty">{{ $t('chartPanel.nothingAboveZero') }}</p>
        <VChart v-else-if="rows.length" :key="drawn!.type" :option="option" autoresize />
        <p v-else-if="loading" class="muted empty cp-wait" aria-hidden="true">{{ $t('chartPanel.computingFullDataset') }}</p>
        <p v-else-if="error" class="err empty" role="alert">{{ error }}</p>
        <p v-else-if="drawn" class="muted empty">{{ $t('chartPanel.noRows') }}</p>
        <p v-else class="muted empty">
          {{ manual ? $t('chartPanel.dropFieldsHint') : $t('chartPanel.chooseColumnsHint') }}
        </p>
      </div>
    </div>
  </div>
</template>

<style scoped>
.chartpanel { display: flex; flex-direction: column; height: 100%; gap: 6px; container-type: inline-size; }
.kinds { display: flex; align-items: flex-start; gap: 8px; }
.cp-refresh { margin-left: auto; }
/* one row of a fixed height, the pickers narrowing as far as they can still be read; a panel too narrow
   for that (below) has two rows, always, so that changing kind does not move the drawing */
.controls { display: flex; align-items: center; gap: 10px; min-height: 30px; position: relative; }
.cgrp, .numf { display: inline-flex; align-items: center; gap: 6px; flex: 0 1 auto; min-width: 92px; }
.cgrp.two { min-width: 170px; }
.cgrp.two.long { min-width: 210px; }
.cgrp > label, .numf { font-size: 11px; color: var(--muted); white-space: nowrap; }
.controls .csel { width: auto; min-width: 0; max-width: 180px; padding: 4px 8px; font-size: 12px; }
/* a function's name is short and stays whole: the columns' pickers are the ones that narrow */
.controls .fsel { width: auto; flex: 0 0 auto; max-width: 110px; padding: 4px 8px; font-size: 12px; }
.topn { width: 64px; min-width: 48px; padding: 4px 8px; font-size: 12px; }
@container (max-width: 719px) {
  .controls { flex-wrap: wrap; align-content: flex-start; row-gap: 6px; min-height: 66px; }
  .cgrp, .numf { flex: 1 1 96px; min-width: 0; max-width: 220px; }
  .cgrp.two, .cgrp.two.long { flex-basis: 200px; min-width: 0; max-width: 320px; }
  .controls .csel { flex: 1 1 0; }
  /* the scatter's two pairs take a row each with a neighbour, and leave its picker room to be read */
  .controls.xy .cgrp:not(.two) { flex-basis: 120px; }
}
/* a kind chosen with the pointer: the pickers that stay slide to their place, the new ones fade in */
.cp-ctl-move { transition: transform 0.18s var(--ease-out); }
.cp-ctl-enter-active { transition: opacity 0.12s ease-out; }
.cp-ctl-enter-from { opacity: 0; }
.cp-ctl-leave-active, .cp-now-leave-active { display: none; }
.typebtns { display: flex; align-items: center; gap: 2px; flex-wrap: wrap; }
.typebtns button { padding: 4px 8px; }
/* the three families of kinds: what compares, what composes, the one number */
.typesep { width: 1px; height: 18px; margin: 0 4px; background: var(--border); }
.numin { width: 96px; min-width: 48px; padding: 4px 8px; font-size: 12px; }
.typebtns button.active { border-color: var(--accent); background: color-mix(in srgb, var(--accent) 12%, transparent); }
button.mini { padding: 4px 8px; }
.plot { flex: 1; min-height: 0; position: relative; }
.plot > .cp-draw, .cp-draw > * { width: 100%; height: 100%; }
/* the waiting line runs along the drawing, clear of the pickers above it */
.plot > .run-line { top: 4px; }
/* the drawing of the question before, while the new one is on its way */
.cp-draw { transition: opacity 0.1s ease-out; }
.cp-draw.before { opacity: 0.45; transition: opacity 0.12s ease-out 0.2s; }
.cp-draw.before.turning { transition-delay: 0s; }
.cp-draw.before.turning.keys { transition: none; }
.cp-wait { animation: cp-late 0.12s ease-out 0.3s both; }
@keyframes cp-late { from { opacity: 0; } }
/* the note has a strip of its own above the drawing: laid over it, it hid the legend. It comes and goes with
   the drawing it speaks of, and nothing outside the plot moves */
.plot > .cp-note {
  position: absolute; top: 0; left: 0; right: 0; margin: 0; font-size: 11px; line-height: 16px; text-align: right;
  color: var(--muted); white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
}
.plot.noted > .cp-draw { height: calc(100% - 18px); margin-top: 18px; }
.plot.noted > .run-line { top: 0; }
@media (prefers-reduced-motion: reduce) { .cp-ctl-move { transition: none; } }
/* a field dragged over the chart: its two places, in the report designer's drop language
   (a dashed accent outline, tinted under the pointer) */
.plot > .cp-drop {
  position: absolute; inset: 0; z-index: 2; display: grid; grid-auto-flow: column; grid-auto-columns: 1fr; gap: 10px;
  background: var(--panel);
}
.cp-slot {
  display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 4px; padding: 12px;
  border: 1.5px dashed var(--control-border); border-radius: var(--radius-control); text-align: center;
  transition: border-color var(--dur-1) ease-out, background-color var(--dur-1) ease-out;
}
.cp-slot.over { border-color: var(--accent); background: color-mix(in srgb, var(--accent) 10%, transparent); }
.cp-slot.no { opacity: 0.6; }
.cp-slot-name { font-size: 13px; font-weight: 600; pointer-events: none; }
.cp-slot-hint { font-size: 12px; color: var(--muted); pointer-events: none; }
@media (prefers-reduced-motion: reduce) { .cp-slot { transition: none; } }
.empty { padding: 18px; font-size: 12px; }
.err { color: var(--danger); font-size: 12px; }
</style>
