// The columns of a wide data grid (components/ui/DataGrid.vue): which ones are drawn while it
// scrolls sideways, where each one starts, and how one is found by its name. Nothing of the DOM
// here: the tests import it as it is (tests/grid-columns.test.mjs).
//
// A grid draws the rows on screen only; with hundreds of columns that still made ten thousand
// cells, and every answer to the pointer went through all of them. Past WHOLE columns the ones in
// view are drawn, with a margin; the others are one empty cell on each side, as wide as they are.
import { plainWords } from '~/composables/paletteRows'

/** Up to here every column is drawn, as it always was. */
export const WHOLE_COLUMNS = 40

export interface ColumnSpan { start: number; end: number }
/** A place in a row, left to right: a column (`j`), or the columns `from`…`to` that are not drawn (`j` -1). */
export interface ColumnSlot { key: string; j: number; from: number; to: number; width: number }

/** Where each column starts, after the row numbers; one place more than the columns, where they end. */
export function columnStarts(widths: number[]): number[] {
  const starts = [0]
  for (const w of widths) starts.push(starts[starts.length - 1]! + (w || 0))
  return starts
}

/** The column at `x`, by halves (the last one that starts at it or before it). */
export function columnAt(starts: number[], x: number): number {
  let lo = 0
  let hi = Math.max(0, starts.length - 2)
  while (lo < hi) {
    const mid = (lo + hi + 1) >> 1
    if (starts[mid]! <= x) lo = mid
    else hi = mid - 1
  }
  return lo
}

/**
 * The columns a grid scrolled to `left` draws: the ones in view and `over` on each side. The
 * start moves in steps of `snap` columns, so that scrolling draws again once every few columns.
 */
export function visibleColumns(starts: number[], left: number, view: number, over = 4, snap = 4): ColumnSpan {
  const total = starts.length - 1
  if (total <= WHOLE_COLUMNS) return { start: 0, end: Math.max(0, total) }
  const first = Math.max(0, columnAt(starts, Math.max(0, left)) - over)
  const last = columnAt(starts, Math.max(0, left) + Math.max(1, view)) + over
  return { start: Math.floor(first / snap) * snap, end: Math.min(total, Math.ceil((last + 1) / snap) * snap) }
}

/** The places of a row: the columns of `span`, the ones that must stay whatever is in view (the
 *  one that has the focus, the one in the hand), and a gap where the others are. */
export function columnSlots(starts: number[], span: ColumnSpan, keep: number[] = []): ColumnSlot[] {
  const total = starts.length - 1
  const drawn = [...new Set([...keep.filter((j) => j >= 0 && j < total && (j < span.start || j >= span.end))])].sort((a, b) => a - b)
  const list = [...drawn.filter((j) => j < span.start), ...Array.from({ length: Math.max(0, span.end - span.start) }, (_, i) => span.start + i), ...drawn.filter((j) => j >= span.end)]
  const slots: ColumnSlot[] = []
  let at = 0
  const gap = (to: number) => {
    if (to > at) slots.push({ key: `gap${at === 0 ? 0 : to === total ? 9 : at}`, j: -1, from: at, to, width: starts[to]! - starts[at]! })
  }
  for (const j of list) {
    gap(j)
    slots.push({ key: `c${j}`, j, from: j, to: j + 1, width: starts[j + 1]! - starts[j]! })
    at = j + 1
  }
  gap(total)
  return slots
}
export const sameSlots = (a: ColumnSlot[] | undefined, b: ColumnSlot[]) =>
  !!a && a.length === b.length && a.every((s, i) => s.key === b[i]!.key && s.from === b[i]!.from && s.to === b[i]!.to && s.width === b[i]!.width)

// ── from one column to another ──
/** How far to scroll so that a column is in view, moving as little as can be. `under`: what covers
 *  the left side of the view besides the row numbers. */
export function leftToReveal(starts: number[], j: number, left: number, view: number, under = 0): number {
  const from = starts[j]!
  const to = starts[j + 1]!
  if (left > from - under) return Math.max(0, from - under)
  return left < to - view ? Math.min(from, to - view) : left
}
/** And in the middle of it, when it was not there: what is found by name is looked at, not only shown. */
export function leftToAim(starts: number[], j: number, left: number, view: number, under = 0): number {
  const from = starts[j]!
  const width = starts[j + 1]! - from
  if (left <= from - under && left >= from + width - view) return left
  const room = Math.max(under, Math.min((view - width) / 2, view - width))
  return Math.max(0, Math.min(from - room, starts[starts.length - 1]! - view))
}

// ── a column by its name ──
/** The words of a column's name: `ricavoMar_2025` is ricavo, mar and 2025. */
const nameWords = (name: string) => plainWords(name.replace(/(\p{Ll}|\d)(\p{Lu})/gu, '$1 $2').replace(/_/g, ' '))
const plain = (s: string) => s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()

/** The columns `asked` finds, the best first: the name itself, one that begins so, one whose words
 *  begin so (in any order: «2025 ricavo»), one that holds it. The equals stay in the table's order. */
export function findColumns(names: string[], asked: string): number[] {
  const whole = plain(asked.trim())
  if (!whole) return names.map((_, j) => j)
  const words = nameWords(asked)
  const score = (name: string): number => {
    const n = plain(name)
    if (n === whole) return 5
    if (n.startsWith(whole)) return 4
    const own = nameWords(name)
    if (words.length && words.every((w) => own.some((o) => o.startsWith(w)))) return own[0]!.startsWith(words[0]!) ? 3 : 2
    return n.includes(whole) || (words.length > 0 && words.every((w) => n.includes(w))) ? 1 : 0
  }
  return names.map((name, j) => ({ j, s: score(name) })).filter((x) => x.s > 0).sort((a, b) => b.s - a.s || a.j - b.j).map((x) => x.j)
}

/** A name in pieces, what was asked lit. */
export function columnParts(name: string, asked: string): { text: string; lit: boolean }[] {
  const low = plain(name)
  if (low.length !== name.length) return [{ text: name, lit: false }] // an accent written apart shifts every place after it
  const whole = plain(asked.trim())
  const on = new Array<boolean>(name.length).fill(false)
  for (const w of whole && low.includes(whole) ? [whole] : nameWords(asked)) {
    const at = low.indexOf(w)
    if (at >= 0) on.fill(true, at, at + w.length)
  }
  const parts: { text: string; lit: boolean }[] = []
  for (let i = 0; i < name.length; i++) {
    const last = parts[parts.length - 1]
    if (last && last.lit === on[i]) last.text += name[i]
    else parts.push({ text: name[i]!, lit: on[i]! })
  }
  return parts
}
