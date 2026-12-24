// A dashboard's chart going from the numbers it shows to the new ones (components/dashboard/TileChart.vue).
//
// ECharts' own transition moves pixels: its axis is rewritten at once while the bars are still where
// the old scale had put them, and for that moment each one reads as a number that never was. Here the
// values and the ends of each value axis move together, frame by frame, so every frame is a true
// picture: the first is the chart as it was, the last the new option, whole.

export const MORPH_MS = 250
/** A chart's first drawing in the session: it grows once. */
export const INTRO_MS = 350
const MOST_POINTS = 300
const MOST_AT_ONCE = 4

// the kinds whose marks say a value by their size; a treemap, a heatmap, a funnel that re-sorts
// itself and a cloud of points would only shuffle
const MORPHING = new Set(['column', 'bar', 'line', 'area', 'combo', 'pie', 'donut', 'waterfall', 'bullet', 'gauge'])
export const morphs = (kind: string | undefined) => !!kind && MORPHING.has(kind)

type Ends = [number, number] | null
export interface Extents { xAxis: Ends[]; yAxis: Ends[] }
export type Values = Map<string, number>

const list = (x: any): any[] => (x == null ? [] : Array.isArray(x) ? x : [x])
const valueOf = (item: any): number | undefined => {
  const v = typeof item === 'number' ? item : item?.value
  return typeof v === 'number' && Number.isFinite(v) ? v : undefined
}

/** Where each mark of an option is: by its series' name and its category's, so that a bar goes on
 *  from where it was even when the order of the categories changes. */
function keysOf(option: any) {
  const cats: any[] | undefined = [...list(option.xAxis), ...list(option.yAxis)].find((a) => a?.type === 'category')?.data
  return (series: any, s: number, item: any, i: number) =>
    JSON.stringify([series?.name || s, item?.name ?? cats?.[i] ?? i])
}

export function valuesOf(option: any): Values {
  const key = keysOf(option)
  const out: Values = new Map()
  list(option.series).forEach((series, s) => list(series?.data).forEach((item, i) => {
    const v = valueOf(item)
    if (v !== undefined) out.set(key(series, s, item, i), v)
  }))
  return out
}

export const pointsIn = (option: any) => list(option.series).reduce((n, s) => n + (s?.data?.length ?? 0), 0)
export const fewEnough = (option: any) => pointsIn(option) <= MOST_POINTS

/** The ends ECharts gave each value axis of a chart on screen. */
export function extentsOf(chart: any): Extents {
  const of = (main: 'xAxis' | 'yAxis') => {
    const out: Ends[] = []
    chart.getModel().eachComponent(main, (model: any, i: number) => {
      const scale = model.get('type') === 'value' ? model.axis?.scale : null
      out[i] = scale ? [...scale.getExtent()] as [number, number] : null
    })
    return out
  }
  return { xAxis: of('xAxis'), yAxis: of('yAxis') }
}

export const cubicInOut = (t: number) => (t < 0.5 ? 4 * t * t * t : 1 - (-2 * t + 2) ** 3 / 2)
const mix = (a: number, b: number, p: number) => a + (b - a) * p

/** Nothing to see: no mark is elsewhere and no axis has other ends. */
export function still(option: any, from: Values, fromEnds: Extents, toEnds: Extents): boolean {
  const to = valuesOf(option)
  return JSON.stringify(fromEnds) === JSON.stringify(toEnds)
    && to.size === from.size && [...to].every(([k, v]) => from.get(k) === v)
}

/** The frame at `p` (0 → 1) on the way to `option`, to be merged into it: the data of each series
 *  and the ends of the value axes. A new bar or slice grows from nothing; a new point of a line is
 *  in its place already, or the line would dive for it. */
export function frameOf(option: any, from: Values, fromEnds: Extents, toEnds: Extents, p: number) {
  const key = keysOf(option)
  const series = list(option.series).map((s, n) => {
    if (!s?.data) return {}
    return {
      data: list(s.data).map((item, i) => {
        const to = valueOf(item)
        if (to === undefined) return item
        const was = from.get(key(s, n, item, i)) ?? (s.type === 'line' ? to : 0)
        const now = mix(was, to, p)
        return typeof item === 'number' ? now : { ...item, value: now }
      }),
    }
  })
  const axes = (main: 'xAxis' | 'yAxis') => list(option[main]).map((_, i) => {
    const a = fromEnds[main][i]
    const b = toEnds[main][i]
    if (!a || !b || (a[0] === b[0] && a[1] === b[1])) return {}
    // an end on its way is no round number: it is not written until it arrives. Nor are a second
    // axis's ticks held on the first's lines, which would write numbers like 418.7
    return {
      alignTicks: false,
      min: mix(a[0], b[0], p),
      max: mix(a[1], b[1], p),
      axisLabel: { showMinLabel: a[0] === b[0], showMaxLabel: a[1] === b[1] },
    }
  })
  const patch: Record<string, any> = { series }
  if (option.xAxis) patch.xAxis = axes('xAxis')
  if (option.yAxis) patch.yAxis = axes('yAxis')
  return patch
}

const running: number[] = []
/** A few charts move at once and no more: past them the new numbers are simply there. */
export function takeTurn(now: number): boolean {
  for (let i = running.length - 1; i >= 0; i--) if (running[i] <= now) running.splice(i, 1)
  if (running.length >= MOST_AT_ONCE) return false
  running.push(now + MORPH_MS)
  return true
}

const grown = new Set<string>()
/** True once for each chart of a tab's life: its first drawing. */
export function firstDrawing(key: string): boolean {
  if (grown.has(key)) return false
  grown.add(key)
  return true
}
