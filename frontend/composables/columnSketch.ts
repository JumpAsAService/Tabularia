// A column's shape, drawn small under its name (components/ui/ColumnSketch.vue): how its numbers or
// its dates spread, or how much of it its most frequent values are. Made from the rows the table
// already has, with no query, so it is of those rows only and the grid says so. Nothing of the DOM
// here: the tests import it as it is (tests/column-sketch.test.mjs).
//
// The bars begin and end at round figures (2,000 to 4,000, March to April), not at a twentieth of
// the way between the smallest and the largest: they are read, and a filter is made of them.
import { groupsThousands, histogramEdges, isIntegerDtype, isNumericDtype } from '~/composables/previewGrid'

export const SKETCH_BARS = 24
/** The most frequent values shown apart; the others are one part. */
export const SKETCH_PARTS = 3

/** One end of a bar as the filters read it: a number, or a date as text. */
export type SketchEnd = number | string
export interface SketchBars {
  kind: 'bars'
  counts: number[]
  /** the ends of bar `i` are `from[i]` and `to[i]`, both inside it */
  from: SketchEnd[]
  to: SketchEnd[]
  /** of dates: how much of an end's text says it (its day, its minute, its second) */
  cut?: number
  nulls: number
  of: number
}
export interface SketchParts { kind: 'parts'; parts: { value: unknown; n: number }[]; others: number; distinct: number; nulls: number; of: number }
/** Nothing to draw, something to say: every value differs, no value at all. */
export interface SketchWords { kind: 'distinct' | 'empty'; distinct: number; nulls: number; of: number }
export type Sketch = SketchBars | SketchParts | SketchWords

// ── round figures ──
const STEPS = [1, 2, 2.5, 5, 10]
/** The smallest round step that cuts `lo`…`hi` in at most `most` bars. */
export function roundStep(lo: number, hi: number, most: number, integer: boolean): number {
  const raw = (hi - lo) / most
  if (!(raw > 0)) return 1
  const ten = 10 ** Math.floor(Math.log10(raw))
  for (const s of STEPS) {
    const step = integer ? Math.max(1, Math.ceil(s * ten - 1e-9)) : s * ten
    const n = integer ? Math.floor(hi / step) - Math.floor(lo / step) + 1 : Math.floor(hi / step + 1e-9) - Math.floor(lo / step + 1e-9) + 1
    if (n <= most) return step
  }
  return integer ? Math.max(1, Math.ceil(20 * ten)) : 20 * ten
}
const tidy = (x: number) => Number(x.toPrecision(12)) + 0

function numberBars(values: number[], nulls: number, integer: boolean): SketchBars {
  let lo = Infinity
  let hi = -Infinity
  for (const v of values) { if (v < lo) lo = v; if (v > hi) hi = v }
  const step = roundStep(lo, hi, SKETCH_BARS, integer)
  const first = Math.floor(lo / step + (integer ? 0 : 1e-9))
  const n = Math.max(1, Math.floor(hi / step + (integer ? 0 : 1e-9)) - first + 1)
  const counts = new Array<number>(n).fill(0)
  for (const v of values) counts[Math.min(n - 1, Math.max(0, Math.floor(v / step + (integer ? 0 : 1e-9)) - first))]!++
  return {
    kind: 'bars', counts, nulls, of: values.length + nulls,
    from: counts.map((_, i) => tidy((first + i) * step)),
    to: counts.map((_, i) => tidy(integer ? (first + i + 1) * step - 1 : (first + i + 1) * step)),
  }
}

// ── dates ──
const SECOND = 1000
const MINUTE = 60_000
const HOUR = 3_600_000
const DAY = 86_400_000
/** An engine's date or time as milliseconds (and their parts); the zone is the text's own, and is not converted. */
export function dateOf(v: unknown): number | null {
  if (typeof v !== 'string') return null
  const m = /^(\d{4})-(\d\d)-(\d\d)(?:[T ](\d\d):(\d\d)(?::(\d\d)(?:\.(\d+))?)?)?/.exec(v)
  return m ? Date.UTC(+m[1]!, +m[2]! - 1, +m[3]!, +(m[4] ?? 0), +(m[5] ?? 0), +(m[6] ?? 0)) + (m[7] ? Number(`0.${m[7]}`) * SECOND : 0) : null
}
const month = (ms: number) => { const d = new Date(ms); return d.getUTCFullYear() * 12 + d.getUTCMonth() }
const monthStart = (m: number) => Date.UTC(Math.floor(m / 12), m - Math.floor(m / 12) * 12, 1)
/** Steps shorter than a day, each a whole part of it: a day begins with a bar. */
const CLOCK = [...[1, 2, 5, 10, 15, 30].map((n) => n * SECOND), ...[1, 2, 5, 10, 15, 30].map((n) => n * MINUTE), ...[1, 2, 3, 6, 12].map((n) => n * HOUR)]
/** Where the bars of a stretch of time begin: days, weeks, months, quarters, years; seconds, minutes
 *  or hours when it is `times` of up to three days (a log, a stream: by days it would be one block). */
function dateEdges(lo: number, hi: number, times: boolean): number[] {
  const day = Math.floor(lo / DAY)
  const last = Math.floor(hi / DAY)
  if (times && last - day < 3) {
    const step = CLOCK.find((x) => Math.floor(hi / x) - Math.floor(lo / x) < SKETCH_BARS) ?? 12 * HOUR
    const first = Math.floor(lo / step)
    return Array.from({ length: Math.floor(hi / step) - first + 2 }, (_, i) => (first + i) * step)
  }
  for (const step of [1, 2]) {
    if (Math.floor(last / step) - Math.floor(day / step) < SKETCH_BARS) return Array.from({ length: Math.floor(last / step) - Math.floor(day / step) + 2 }, (_, i) => (Math.floor(day / step) + i) * step * DAY)
  }
  const monday = (d: number) => Math.floor((d + 3) / 7) // 1970-01-01 was a Thursday
  if (monday(last) - monday(day) < SKETCH_BARS) return Array.from({ length: monday(last) - monday(day) + 2 }, (_, i) => ((monday(day) + i) * 7 - 3) * DAY)
  const [a, b] = [month(lo), month(hi)]
  for (const step of [1, 2, 3, 6, 12, 24, 60, 120, 240, 600, 1200, 6000]) {
    if (Math.floor(b / step) - Math.floor(a / step) < SKETCH_BARS) return Array.from({ length: Math.floor(b / step) - Math.floor(a / step) + 2 }, (_, i) => monthStart((Math.floor(a / step) + i) * step))
  }
  return [lo, hi]
}
function dateBars(values: number[], nulls: number, times: boolean): SketchBars {
  let lo = Infinity
  let hi = -Infinity
  for (const v of values) { if (v < lo) lo = v; if (v > hi) hi = v }
  // (midnights only: days, kept in a column of times)
  const edges = dateEdges(lo, hi, times && values.some((v) => v % DAY !== 0))
  const counts = new Array<number>(edges.length - 1).fill(0)
  for (const v of values) {
    let i = 0
    let j = counts.length - 1
    while (i < j) { const mid = (i + j + 1) >> 1; if (edges[mid]! <= v) i = mid; else j = mid - 1 }
    counts[i]!++
  }
  // a bar ends a thousandth before the next begins, so that a filter leaves nothing between the two:
  // no finer than that, since the filters' own field of a date and a time does not go further
  const text = (ms: number) => new Date(ms).toISOString().slice(0, times ? 23 : 10).replace(/(:00)?\.000$/, '')
  const cut = edges.every((e) => e % DAY === 0) ? 10 : edges.every((e) => e % MINUTE === 0) ? 16 : 19
  return { kind: 'bars', counts, nulls, of: values.length + nulls, cut, from: edges.slice(0, -1).map(text), to: edges.slice(1).map((ms) => text(ms - (times ? 1 : DAY))) }
}

/** The shape of a column in the rows given. */
export function columnSketch(rows: Record<string, unknown>[], name: string, dtype: string): Sketch {
  const all = rows.map((r) => r[name])
  const values = all.filter((v) => v !== null && v !== undefined)
  const nulls = all.length - values.length
  const of = all.length
  if (!values.length) return { kind: 'empty', distinct: 0, nulls, of }
  const seen = new Map<unknown, number>()
  for (const v of values) { const k = typeof v === 'object' ? JSON.stringify(v) : v; seen.set(k, (seen.get(k) ?? 0) + 1) }
  const distinct = seen.size
  const every = values.length >= 20 && distinct >= values.length * 0.99
  if (isNumericDtype(dtype)) {
    const numbers = values.map(Number).filter(Number.isFinite)
    // a code or a number of an order has no shape: it says who, not how much
    if (every && isIntegerDtype(dtype) && !groupsThousands(name)) return { kind: 'distinct', distinct, nulls, of }
    if (numbers.length) return numberBars(numbers, nulls, isIntegerDtype(dtype))
  }
  if (/^Date/.test(dtype)) {
    const dates = values.map(dateOf).filter((v): v is number => v !== null)
    if (dates.length === values.length) return dateBars(dates, nulls, dtype !== 'Date')
  }
  const top = [...seen].sort((a, b) => b[1] - a[1] || (String(a[0]) < String(b[0]) ? -1 : 1))
  const parts = top.slice(0, distinct === SKETCH_PARTS + 1 ? SKETCH_PARTS + 1 : SKETCH_PARTS).map(([value, n]) => ({ value, n }))
  // no value stands out: how many there are says more than three that are a tenth of the rows
  if (every || (distinct > parts.length && parts.reduce((a, p) => a + p.n, 0) < values.length * 0.1)) return { kind: 'distinct', distinct, nulls, of }
  return { kind: 'parts', parts, others: values.length - parts.reduce((a, p) => a + p.n, 0), distinct, nulls, of }
}

// ── the engine's own figures, once a column has been opened ──
/** A number's spread over every row of the step, in place of the one over the rows here. */
export function sketchOfHistogram(h: { lo: number; hi: number; counts: number[] }, nulls: number, integer: boolean): SketchBars {
  const edges = histogramEdges(h.lo, h.hi, h.counts.length, integer)
  return { kind: 'bars', counts: h.counts, from: edges.map((e) => e.from), to: edges.map((e) => e.to), nulls, of: h.counts.reduce((a, b) => a + b, 0) + nulls }
}
/** And a text's most frequent values. */
export function sketchOfTop(values: { value: unknown; count: number }[], st: { nulls: number; of: number; distinct: number }): SketchParts {
  const parts = values.slice(0, st.distinct === SKETCH_PARTS + 1 ? SKETCH_PARTS + 1 : SKETCH_PARTS).map((v) => ({ value: v.value, n: v.count }))
  return { kind: 'parts', parts, others: Math.max(0, st.of - st.nulls - parts.reduce((a, p) => a + p.n, 0)), distinct: st.distinct, nulls: st.nulls, of: st.of }
}

// ── how it is drawn ──
/** The bars as one path in a box `w` by `h`: each at least a pixel tall when it holds a row. */
export function barsPath(counts: number[], w: number, h: number): string {
  const top = Math.max(1, ...counts)
  const step = w / Math.max(1, counts.length)
  const gap = step >= 5 ? 1 : step >= 3 ? 0.5 : 0
  return counts.map((n, i) => {
    if (!n) return ''
    const tall = Math.max(1.5, (n / top) * h)
    return `M${(i * step).toFixed(2)} ${h}v${(-tall).toFixed(2)}h${Math.max(0.75, step - gap).toFixed(2)}V${h}z`
  }).join('')
}
/** The bar under a place along the box. */
export const barAt = (x: number, w: number, bars: number) => Math.max(0, Math.min(bars - 1, Math.floor((x / Math.max(1, w)) * bars)))

// ── what it filters ──
export interface SketchRange { lo: SketchEnd | null; hi: SketchEnd | null }
/**
 * The filter of the bars `a`…`b`. The first and the last bar are open towards the outside: in a
 * table of which a part is shown, the smallest value here is not the smallest there is.
 */
export function sketchRange(s: SketchBars, a: number, b: number): SketchRange {
  const [i, j] = a <= b ? [a, b] : [b, a]
  return { lo: i === 0 ? null : s.from[i]!, hi: j === s.counts.length - 1 ? null : s.to[j]! }
}
/** How many of the rows here it keeps, as the filter reads them: both ends in. */
export function rangeRows(rows: Record<string, unknown>[], name: string, r: SketchRange): number {
  if (r.lo === null && r.hi === null) return rows.reduce((n, row) => n + (row[name] == null ? 0 : 1), 0) // every value, whatever its type
  const dates = typeof r.lo === 'string' || typeof r.hi === 'string'
  const at = (v: unknown) => (dates ? dateOf(v) : typeof v === 'number' || typeof v === 'string' ? Number(v) : null)
  const lo = r.lo === null ? -Infinity : at(r.lo)!
  const hi = r.hi === null ? Infinity : at(r.hi)!
  return rows.reduce((n, row) => {
    const v = row[name] == null ? null : at(row[name])
    return n + (v !== null && v >= lo && v <= hi ? 1 : 0)
  }, 0)
}
/** How many rows the bars `a`…`b` hold: for bars that are not of the rows here. */
export function barRows(s: SketchBars, a: number, b: number): number {
  return s.counts.slice(Math.min(a, b), Math.max(a, b) + 1).reduce((x, n) => x + n, 0)
}
/** The same shape? A column moved, or one more beside it, brings the same bars again: nothing has changed. */
export const sameSketch = (a: Sketch | null | undefined, b: Sketch | null | undefined) => a === b || JSON.stringify(a) === JSON.stringify(b)

/** The two ends of a stretch of dates, as they are said: the day once, when it is the same. */
export function dateEnds(lo: string, hi: string, cut: number): [string, string] {
  const [a, b] = [lo, hi].map((v) => v.slice(0, cut).replace('T', ' ')) as [string, string]
  return a !== b && cut > 10 && a.slice(0, 10) === b.slice(0, 10) ? [a, b.slice(11)] : [a, b]
}

/** The stretch as a Filter step of a flow holds it. */
export function rangeStep(column: string, r: SketchRange): { column: string; operator: string; value: unknown } {
  if (r.lo !== null && r.hi !== null) return { column, operator: 'between', value: [r.lo, r.hi] }
  return r.lo !== null ? { column, operator: 'ge', value: r.lo } : { column, operator: 'le', value: r.hi }
}

export interface RangeForm { operator: string; value: string; value2: string }
/**
 * The filter a stretch makes, as a form of filters holds it. `was` is the range already asked of
 * that column, which it takes the place of: an end left open is the one that was there, since the
 * bars are of the rows that filter let through.
 */
export function rangeFilter(r: SketchRange, was?: RangeForm | null): RangeForm {
  const [lo0, hi0] = was?.operator === 'between' ? [was.value, was.value2] : was?.operator === 'ge' ? [was.value, ''] : was?.operator === 'le' ? ['', was.value] : ['', '']
  const lo = r.lo === null ? lo0 : String(r.lo)
  const hi = r.hi === null ? hi0 : String(r.hi)
  if (lo !== '' && hi !== '') return { operator: 'between', value: lo, value2: hi }
  return lo !== '' ? { operator: 'ge', value: lo, value2: '' } : { operator: 'le', value: hi, value2: '' }
}
