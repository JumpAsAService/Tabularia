// The Monitoring page's answer (GET /admin/monitoring, docs/specs/monitoring.md) turned into what the page
// draws: the series with their colours, the line of what there is, the figures in the interface's language, and
// the option of a chart. Nothing here needs Nuxt or a browser.
import { PALETTE, esc } from '~/composables/chartKinds'
import { withAlpha, type ChartUi } from '~/composables/useChartTheme'

export type MonitoringChartId = 'memory' | 'cpu' | 'jobs' | 'runs' | 'previews' | 'storage'
export type MonitoringValue = number | null
export interface MonitoringChart { start: number; step: number; series: { name: string; values: MonitoringValue[] }[] }
export interface MonitoringStats {
  memory_bytes: MonitoringValue; memory_capacity_bytes: MonitoringValue
  cpu_cores: MonitoringValue; cpu_capacity_cores: MonitoringValue
  capacity: 'machine' | 'limits' | null
  running: MonitoringValue; waiting: MonitoringValue; runs: MonitoringValue; failed: MonitoringValue
}
export type MonitoringCharts = Record<MonitoringChartId, MonitoringChart>
export interface MonitoringAnswer {
  status: 'off' | 'ok' | 'unreachable'
  minutes: number
  now: string
  stats?: MonitoringStats
  charts?: MonitoringCharts
}

export const MONITORING_PERIODS = [60, 1440, 10080, 43200]
/** How often a period is read again: the last hour moves, a month does not. */
export const monitoringEveryMs = (minutes: number) => (minutes === 60 ? 15_000 : 60_000)

// ── colours ──
// A colour belongs to the thing, not to its place in the list: a series that is missing moves no other.
const HUES: Record<MonitoringChartId, string[]> = {
  memory: ['runs', 'previews', 'clickhouse', 'data', 'other'],
  cpu: ['cpu'],
  jobs: ['running', 'waiting'],
  runs: ['median', 'p95'],
  previews: ['duckdb', 'polars', 'clickhouse', 'chdb'],
  storage: ['datasets', 'cache', 'raw', 'out'],
}
/** Past the palette: seven servers may be added. */
const MORE = ['#1fa3b5', '#a8643a', '#7f9a1f', '#7d8794', '#e07b52', '#4f63c9']
export function monitoringColours(chart: MonitoringChartId, names: string[]): string[] {
  const known = HUES[chart]
  // an engine somebody added (`clickhouse:<name>`) has the hue its name gives, or the next one not taken yet
  const free = [...PALETTE.slice(known.length), ...MORE]
  const taken: Record<string, string> = {}
  for (const n of names.filter((n) => !known.includes(n)).sort()) {
    const from = [...n].reduce((sum, c) => (sum * 31 + c.charCodeAt(0)) % 9973, 0)
    const turn = free.map((_, i) => free[(from + i) % free.length]!)
    taken[n] = turn.find((c) => !Object.values(taken).includes(c)) ?? turn[0]!
  }
  return names.map((n) => PALETTE[known.indexOf(n)] ?? taken[n]!)
}

// ── the answer ──
const measured = (v: MonitoringValue | undefined): v is number => v !== null && v !== undefined
export const lastMeasured = (values: MonitoringValue[]): MonitoringValue => values.filter(measured).at(-1) ?? null
const pointsOf = (chart: MonitoringChart | undefined) =>
  Math.max(0, ...(chart?.series ?? []).map((s) => s.values.filter(measured).length))
export const hasPoints = (chart: MonitoringChart | undefined) => pointsOf(chart) > 0

/** What the page shows after an answer: when the store did not answer, what was there of the same period stays. */
export function afterAnswer(shown: MonitoringAnswer | null, next: MonitoringAnswer): MonitoringAnswer {
  if (next.status !== 'unreachable' || !shown?.stats || !shown.charts || shown.minutes !== next.minutes) return next
  const stats = { ...shown.stats }
  // what Postgres answered is new all the same
  for (const [k, v] of Object.entries(next.stats ?? {})) if (v !== null) Object.assign(stats, { [k]: v })
  const charts = { ...shown.charts }
  for (const id of Object.keys(charts) as MonitoringChartId[]) if (hasPoints(next.charts?.[id])) charts[id] = next.charts![id]
  return { ...next, stats, charts }
}

/** Why a chart has nothing to draw: the key of the sentence that says it. */
export function emptyReason(id: MonitoringChartId, answer: MonitoringAnswer): string {
  if (id === 'runs') return 'noRuns'
  if (answer.status === 'unreachable') return 'noAnswer'
  // just turned on: no source has more than a couple of readings yet. Only the last hour has a point every half
  // minute: over a month three of them are eighteen hours, and one is enough to know that the measures arrive
  const most = Math.max(...(['memory', 'cpu', 'jobs', 'previews', 'storage'] as const).map((c) => pointsOf(answer.charts?.[c])))
  if (most < (answer.minutes === 60 ? 3 : 1)) return 'collecting'
  return id === 'previews' ? 'noPreviews' : id === 'memory' || id === 'cpu' ? 'noPods' : 'noMeasures'
}

/** The highest total of the series drawn one on the other. */
export function stackedPeak(series: { values: MonitoringValue[] }[]): number {
  const points = Math.max(0, ...series.map((s) => s.values.length))
  return Math.max(0, ...Array.from({ length: points }, (_, i) => series.reduce((sum, s) => sum + (s.values[i] ?? 0), 0)))
}

/** A round end for an axis that must reach `top`, and the distance of its ticks (five at most). */
export function roundAxis(top: number): { max: number; interval: number } {
  const ten = 10 ** Math.floor(Math.log10(top / 5))
  const interval = [1, 2, 2.5, 3, 5, 10].map((n) => n * ten).find((n) => top / n <= 5)!
  return { max: Math.ceil(top / interval) * interval, interval }
}

/** The midnights an axis of days is marked at, a week day by day and a month every five: ECharts' own are uneven across the end of a month. */
export function dayTicks(start: number, end: number, minutes: number): number[] | undefined {
  if (minutes <= 1440) return undefined
  const at = new Date(end)
  at.setHours(0, 0, 0, 0)
  const ticks: number[] = []
  for (; +at >= start; at.setDate(at.getDate() - (minutes > 10080 ? 5 : 1))) ticks.unshift(+at)
  return ticks
}

// ── figures ──
const UNITS = ['byte', 'kilobyte', 'megabyte', 'gigabyte', 'terabyte', 'petabyte']
export type MonitoringFormats = ReturnType<typeof monitoringFormats>
export function monitoringFormats(locale: string) {
  const formats = new Map<string, Intl.NumberFormat>()
  const write = (n: number, o: Intl.NumberFormatOptions) => {
    const key = JSON.stringify(o)
    if (!formats.has(key)) formats.set(key, new Intl.NumberFormat(locale, o))
    return formats.get(key)!.format(n)
  }
  const hour = new Intl.DateTimeFormat(locale, { hour: '2-digit', minute: '2-digit' })
  const day = new Intl.DateTimeFormat(locale, { day: 'numeric', month: 'short' })
  const both = new Intl.DateTimeFormat(locale, { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })
  const number = (n: MonitoringValue, digits = 0) => (n === null ? '—' : write(n, { maximumFractionDigits: digits }))
  /** `axis`: the top of an axis, whose ticks are all written in its unit. */
  function bytes(n: MonitoringValue, axis?: number): string {
    if (n === null) return '—'
    const like = axis ?? n
    const power = Math.min(UNITS.length - 1, Math.max(0, Math.floor(Math.log10(Math.max(1, like)) / 3)))
    const few = like / 1000 ** power < 10
    // two ticks of an axis are never written the same: a short one steps by quarters
    const digits = !power ? 0 : few && axis !== undefined ? 2 : few || power > 2 ? 1 : 0
    return write(n / 1000 ** power, { style: 'unit', unit: UNITS[power], unitDisplay: 'short', maximumFractionDigits: digits })
  }
  /** Cores: the fewer they are, the finer. */
  const cores = (n: MonitoringValue, axis?: number, like = axis ?? n ?? 0) => number(n, like < 0.1 ? 3 : like < 1 ? 2 : like < 10 ? 1 : 0)
  function seconds(n: MonitoringValue): string {
    if (n === null) return '—'
    if (n < 59.5) return `${number(n, n < 0.1 ? 3 : n < 1 ? 2 : n < 10 ? 1 : 0)} s`
    const [big, small, unit, rest] = n < 3599.5 ? [60, 1, 'min', 's'] as const : [3600, 60, 'h', 'min'] as const
    const whole = Math.round(n / small) // rounded first, then split: never «1 min 60 s»
    const left = whole % (big / small)
    return `${Math.floor(whole / (big / small))} ${unit}${left ? ` ${left} ${rest}` : ''}`
  }
  return {
    number,
    bytes,
    cores,
    seconds,
    percent: (share: MonitoringValue) => (share === null ? '—' : write(share, { style: 'percent', maximumFractionDigits: share < 0.01 ? 1 : 0 })),
    /** An instant in a tooltip, and one on the axis. */
    when: (t: number, minutes: number) => (minutes > 1440 ? both : hour).format(t),
    tick: (t: number, minutes: number) => (minutes > 1440 ? day : hour).format(t),
  }
}

// ── a chart ──
export interface MonitoringBoard {
  id: MonitoringChartId
  title: string
  minutes: number
  start: number
  step: number
  series: { name: string; label: string; colour: string; values: MonitoringValue[] }[]
  /** A value as the tooltip writes it; `top` given, as the axis does. */
  unit: (n: MonitoringValue, top?: number) => string
  stack?: boolean
  /** Whole things that come and go: steps, no curve and no tick between two of them. */
  steps?: boolean
  /** What there is, and the words of its line. */
  limit?: { at: number; label: string } | null
  /** What the axis measures against (the processor's 100%). */
  full?: MonitoringValue
}

/** A value with nothing measured on either side has no line to be on: it is drawn as a dot. */
export function linePoints(start: number, step: number, values: MonitoringValue[]) {
  return values.map((v, i) => {
    const value = [start + i * step, v]
    return measured(v) && !measured(values[i - 1]) && !measured(values[i + 1]) ? { value, symbol: 'circle', symbolSize: 5 } : { value }
  })
}

/** The sentence read out for a chart: its title and the last value of each series. */
export const boardLabel = (b: MonitoringBoard) =>
  `${b.title}: ${b.series.map((s) => `${s.label === b.title ? '' : `${s.label} `}${b.unit(lastMeasured(s.values))}`).join(', ')}`

export function monitoringOption(b: MonitoringBoard, u: ChartUi, o: { animate: boolean; total: string; format: MonitoringFormats }) {
  const peak = b.stack ? stackedPeak(b.series) : Math.max(0, ...b.series.flatMap((s) => s.values.filter(measured)))
  const limit = b.limit ?? null
  // the line has its words above it: the axis leaves them room
  const axis = b.full ? { max: Math.max(1, Math.ceil((4 * peak) / b.full) / 4) * b.full, interval: b.full / 4 }
    : limit ? roundAxis(Math.max(peak, limit.at * 1.1)) : { max: null, interval: null }
  const top = axis.max ?? peak
  const end = b.start + b.step * Math.max(1, ...b.series.map((s) => s.values.length - 1))
  const line = (left: string, right: string, style = '') => `<div style="display:flex;gap:14px;justify-content:space-between${style}"><span>${left}</span><b>${esc(right)}</b></div>`
  return {
    animation: o.animate, animationDuration: 500, animationDurationUpdate: 450, animationEasing: 'cubicOut',
    textStyle: { fontFamily: 'IBM Plex Sans, sans-serif' },
    grid: { left: 58, right: 16, top: 14, bottom: 26 },
    tooltip: {
      trigger: 'axis', confine: true, backgroundColor: u.panel2, borderColor: u.border, textStyle: { color: u.text, fontSize: 12 },
      axisPointer: { type: 'line', lineStyle: { color: u.muted, width: 1 } },
      formatter: (points: any[]) => {
        const values = points.map((p) => p.value[1] as MonitoringValue)
        return `<div style="color:${u.muted};margin-bottom:4px">${esc(o.format.when(points[0].value[0], b.minutes))}</div>`
          + points.map((p, i) => line(`${p.marker}${esc(p.seriesName)}`, b.unit(values[i]))).join('')
          + (b.stack && points.length > 1 ? line(esc(o.total), b.unit(values.some(measured) ? values.reduce<number>((sum, v) => sum + (v ?? 0), 0) : null), `;margin-top:4px;border-top:1px solid ${u.border};padding-top:4px`) : '')
      },
    },
    xAxis: {
      type: 'time', splitNumber: 6,
      min: b.start, max: end,
      axisLine: { lineStyle: { color: u.border } }, axisTick: { show: false },
      axisLabel: { color: u.muted, fontSize: 11, hideOverlap: true, customValues: dayTicks(b.start, end, b.minutes), formatter: (t: number) => o.format.tick(t, b.minutes) },
    },
    yAxis: {
      type: 'value', min: 0, max: axis.max, interval: axis.interval, minInterval: b.steps ? 1 : null, splitNumber: 4,
      axisLabel: { color: u.muted, fontSize: 11, formatter: (n: number) => b.unit(n, top) }, splitLine: { lineStyle: { color: u.borderSoft } },
    },
    series: b.series.map((s, i) => ({
      id: s.name, name: s.label, type: 'line', color: s.colour, data: linePoints(b.start, b.step, s.values), symbol: 'none',
      step: b.steps ? 'end' : false, smooth: b.steps ? false : 0.25, smoothMonotone: 'x', stack: b.stack ? 'all' : null, emphasis: { disabled: true },
      lineStyle: { width: b.stack ? 1.2 : 2 },
      areaStyle: { color: withAlpha(s.colour, b.stack ? 0.42 : b.series.length === 1 ? 0.16 : 0) },
      // an empty list and not nothing: an option is merged into the one before, and would leave its line there
      markLine: {
        silent: true, symbol: 'none', animation: false, lineStyle: { color: u.danger, type: 'dashed', width: 1 },
        label: { formatter: limit?.label ?? '', color: u.muted, position: 'insideEndTop', fontSize: 11 },
        data: limit && !i ? [{ yAxis: limit.at }] : [],
      },
    })),
  }
}
