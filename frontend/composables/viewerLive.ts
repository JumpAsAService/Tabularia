// When the Viewer asks for its rows by itself (pages/viewer.vue): how long a change waits, which
// ones wait for the person, and how a change the engine refused is taken back. Rules only, no
// request and no clock: the tests import it as it is (tests/viewer-live.test.mjs).
import { toRaw } from 'vue'

export interface LiveFilter { column: string; operator: string; value: string; value2: string }

/** What the change came from: a value being typed, a date being set, an expression being
 *  written; null for something chosen (an operator, a column, a filter removed). */
export type LiveTyped = 'text' | 'date' | 'expr' | null

/** The first character of a value is almost never the whole of it. */
export const LIVE_FIRST_MS = 500
export const LIVE_NEXT_MS = 350
export const LIVE_DATE_MS = 700
/** An answer slower than this is not asked again at every pause of the hand. */
export const LIVE_SLOW_MS = 3000

/** How long the change waits before it is asked; null: until the person says so. */
export function liveWait(typed: LiveTyped, text = ''): number | null {
  if (typed === 'expr') return null // half of an expression is an error
  if (typed === 'date') return LIVE_DATE_MS
  if (typed === 'text') return text.trim().length === 1 ? LIVE_FIRST_MS : LIVE_NEXT_MS
  return 0
}

// «-», «.», «1e»: a number on its way («abc» is a mistake, and the engine says so)
const HALF_NUMBER = /^[+-]?(\.|(\d+\.?\d*|\.\d+)e[+-]?)?$/i
const COMPARES = new Set(['eq', 'ne', 'gt', 'ge', 'lt', 'le', 'between'])
const LISTS = new Set(['in', 'not_in'])
const halfNumber = (text: string) => !!text.trim() && Number.isNaN(Number(text)) && HALF_NUMBER.test(text.trim())
/** A year still being typed: 0002, 0020, 0202. */
const halfYear = (text: string) => /^0\d{3}-/.test(text)

/** Is the value of this filter still being written? It filters nothing yet, and is not asked. */
export function liveHalfWritten(f: LiveFilter, isNumber: (column: string) => boolean): boolean {
  if (!f.column) return false
  const texts = f.operator === 'between' ? [f.value, f.value2] : [f.value]
  if (COMPARES.has(f.operator)) return texts.some((v) => halfYear(v) || (isNumber(f.column) && halfNumber(v)))
  if (LISTS.has(f.operator)) return /,\s*$/.test(f.value) || (isNumber(f.column) && f.value.split(',').some(halfNumber))
  return false
}

/** A value that is not a number, on a column of numbers: what to say when the engine refuses it. */
export function liveNotNumber(f: LiveFilter, isNumber: (column: string) => boolean): string | null {
  if (!isNumber(f.column)) return null
  const wrong = (v: string) => v.trim() !== '' && Number.isNaN(Number(v))
  if (COMPARES.has(f.operator)) return [f.value, f.operator === 'between' ? f.value2 : ''].find(wrong) ?? null
  if (LISTS.has(f.operator)) return f.value.split(',').map((v) => v.trim()).find(wrong) ?? null
  return null
}

/**
 * What kept an answer from coming. Only `change` is about what was asked (the engine read it and
 * refused it) and points at a filter; the others would have stopped any request, and saying «your
 * filter» would send the person to correct what is right.
 */
export type LiveFailure = 'change' | 'memory' | 'network' | 'denied' | 'gone' | 'slow' | 'busy' | 'server'
export function liveFailure(e: any): LiveFailure {
  const status = e?.response?.status ?? e?.statusCode
  if (!status) return 'network'
  if (status === 401 || status === 403) return 'denied'
  if (status === 404) return 'gone'
  if (status === 504) return 'slow'
  if (status === 502 || status === 503) return 'busy'
  // a worker out of memory answers as a refusal does (422)
  if (/out of memory|memory limit|memoryerror/i.test(liveServerWords(e))) return 'memory'
  return status === 400 || status === 422 ? 'change' : 'server'
}
/** What the server wrote, if it wrote something: a browser's own words for a request that failed
 *  («[POST] "/api/…": <no response>») are for no one to read. */
export function liveServerWords(e: any): string {
  const detail = e?.data?.detail
  return typeof detail === 'string' ? detail : typeof detail?.message === 'string' ? detail.message : ''
}

/** Why the changes wait for «Apply»: a read is paid for, the person stopped one, the last was slow. */
export type LiveStop = '' | 'billed' | 'stopped' | 'slow'
export function liveStop(o: { billed: boolean; stopped: boolean; lastMs: number }): LiveStop {
  return o.billed ? 'billed' : o.stopped ? 'stopped' : o.lastMs > LIVE_SLOW_MS ? 'slow' : ''
}

/** How long ago the rows were read, by tens of seconds, then by minutes; null while it is now. */
export function liveAge(ms: number): { unit: 's' | 'min'; n: number } | null {
  const s = Math.floor(ms / 1000)
  if (s < 10) return null
  return s < 60 ? { unit: 's', n: Math.floor(s / 10) * 10 } : { unit: 'min', n: Math.floor(s / 60) }
}

// ── the way back ──
// The rows of a form as they are now, each with the object it lives in: put back, a row is the
// one that was there (its key, its field, its place on the page) and not a copy of it.
export type LiveKept<T extends object> = { row: T; was: T }[]
export function liveKeep<T extends object>(rows: T[]): LiveKept<T> {
  return rows.map((r) => ({ row: toRaw(r), was: { ...toRaw(r) } }))
}
export function liveBack<T extends object>(kept: LiveKept<T>): T[] {
  return kept.map(({ row, was }) => Object.assign(row, was))
}
/** The rows that are new, or no longer what they were. */
export function liveChanged<T extends object>(rows: T[], kept: LiveKept<T>): T[] {
  return rows.filter((r) => {
    const before = kept.find((k) => k.row === toRaw(r))?.was as Record<string, unknown> | undefined
    return !before || Object.entries(toRaw(r)).some(([k, v]) => before[k] !== v)
  })
}
