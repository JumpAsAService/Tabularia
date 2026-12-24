// The order a person gives a table from its header (components/ui/DataGrid.vue): what a click asks
// next, how the values of a column compare, and where each row on screen comes from when the rows
// change places. Nothing of the DOM here: the tests import it as it is (tests/grid-order.test.mjs).
//
// The values compare as the engines compare them (nulls last both ways, text by its characters,
// NaN past every number): a table that is whole is ordered here, one that is cut at a page is
// ordered by the engine, and the two must not read differently.
import type { Operation } from '~/composables/useApi'
import { isNumericDtype } from '~/composables/previewGrid'

export interface GridSort { column: string; desc: boolean }

/** What a click on a column's arrow asks: smallest first, largest first, then the order the rows came in. */
export function gridNextSort(now: GridSort | null | undefined, column: string): GridSort | null {
  if (now?.column !== column) return { column, desc: false }
  return now.desc ? null : { column, desc: true }
}

export const gridSameSort = (a: GridSort | null | undefined, b: GridSort | null | undefined) =>
  (a?.column ?? '') === (b?.column ?? '') && !!a?.desc === !!b?.desc

/** A list, a struct or a span of time has no order a person would expect. */
const UNORDERED = /^(List|Array|Struct|Object|Binary|Duration|Null)\b/
export const gridCanOrder = (dtype: string) => !UNORDERED.test(dtype || '')

/** Is the new order the engine's to make? When the table shows a part of its rows (the largest
 *  of the rows here are not the largest there are), or when the rows here were themselves asked
 *  in an order that is now taken off (how they came first is not known here). */
export function gridSortAsks(truncated: boolean, now: GridSort | null, had: GridSort | null): boolean {
  return truncated ? !gridSameSort(now, had) : !now && !!had
}

/** The engine's step for it. `loose`: a column a pivot makes may be gone with the next filter. */
export function gridSortStep(sort: GridSort | null, loose = false): Operation[] {
  if (!sort) return []
  return [{ type: 'sort', params: { by: [sort.column], descending: sort.desc, ...(loose ? { ignore_missing: true } : {}) } }]
}

// ── how two values compare ──
const asNumber = (v: unknown) => {
  if (typeof v === 'number') return v
  const inf = /^([+-]?)inf/i.exec(String(v))
  return inf ? (inf[1] === '-' ? -Infinity : Infinity) : Number(v)
}
const PLAIN = /^(-?)0*(\d*)(?:\.(\d*?)0*)?$/
/** Two long decimals, written out, that are the same number to JavaScript. */
function byDigits(a: string, b: string): number {
  const x = PLAIN.exec(a)
  const y = PLAIN.exec(b)
  if (!x || !y || x[1] !== y[1]) return 0
  const way = x[1] ? -1 : 1
  if (x[2].length !== y[2].length) return x[2].length < y[2].length ? -way : way
  const p = `${x[2]}.${x[3] ?? ''}`
  const q = `${y[2]}.${y[3] ?? ''}`
  return p === q ? 0 : p < q ? -way : way
}
function byNumber(a: unknown, b: unknown): number {
  const x = asNumber(a)
  const y = asNumber(b)
  if (Number.isNaN(x) || Number.isNaN(y)) return Number(Number.isNaN(x)) - Number(Number.isNaN(y))
  if (x !== y) return x < y ? -1 : 1
  return typeof a === 'string' && typeof b === 'string' ? byDigits(a, b) : 0
}
/** A character's place in the engines' order (its UTF-8 bytes): the ones JavaScript keeps in two halves come last. */
const place = (code: number) => (code >= 0xe000 ? code - 0x800 : code >= 0xd800 ? code + 0x2000 : code)
function byText(a: string, b: string): number {
  if (a === b) return 0
  const n = Math.min(a.length, b.length)
  for (let i = 0; i < n; i++) {
    const x = a.charCodeAt(i)
    const y = b.charCodeAt(i)
    if (x !== y) return place(x) < place(y) ? -1 : 1
  }
  return a.length < b.length ? -1 : 1
}
const words = (v: unknown) => (typeof v === 'object' ? JSON.stringify(v) : String(v))

/** The rows' places in the new order: `order[0]` is the row to show first. Equal values keep the
 *  order they had, whichever way the column goes. */
export function gridOrderOf(rows: Record<string, unknown>[], sort: GridSort, dtype: string): number[] {
  const values = rows.map((r) => r[sort.column] ?? null)
  const first = values.find((v) => v !== null)
  const numeric = isNumericDtype(dtype) || typeof first === 'number' || typeof first === 'boolean'
  const compare = numeric ? byNumber : (a: unknown, b: unknown) => byText(words(a), words(b))
  const way = sort.desc ? -1 : 1
  return values.map((_, i) => i).sort((i, j) => {
    const a = values[i]
    const b = values[j]
    if (a === null || b === null) return a === b ? i - j : a === null ? 1 : -1
    return compare(a, b) * way || i - j
  })
}

// ── where the rows on screen come from ──
/** How far a row that was not on screen comes from, in rows: it cannot be followed, only its side can. */
const FROM_OUTSIDE = 2
export interface GridRowShift { at: number; y: number; seen: boolean }
/**
 * For each row drawn at `from`…`to`, how far from its new place it was before (px, down is more),
 * and whether it was on screen. `was` and `now` are orders (null: as the rows came), `topWas` and
 * `topNow` where the table was scrolled; `mid` how far from its place a row still was, by its
 * place, when the change came in the middle of the one before.
 */
export function gridOrderShifts(o: {
  was: number[] | null; now: number[] | null; from: number; to: number; rowH: number; view: number
  topWas: number; topNow: number; mid?: Map<number, number>
}): GridRowShift[] {
  const placeWas = o.was ? new Map(o.was.map((row, at) => [row, at])) : null
  const out: GridRowShift[] = []
  for (let at = o.from; at < o.to; at++) {
    const row = o.now ? o.now[at] : at
    const before = placeWas ? placeWas.get(row)! : row
    const top = before * o.rowH + (o.mid?.get(before) ?? 0) - o.topWas
    const y = top - (at * o.rowH - o.topNow)
    const seen = top > -o.rowH && top < o.view
    if (!seen) out.push({ at, y: Math.sign(y) * Math.min(Math.abs(y), FROM_OUTSIDE * o.rowH), seen })
    else if (Math.abs(y) >= 1) out.push({ at, y, seen })
  }
  return out
}
