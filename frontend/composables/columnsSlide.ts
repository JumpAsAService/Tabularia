// The columns of the data grid (components/ui/DataGrid.vue) when they change under the eye: arranged
// by hand in the Viewer, the ones that make room slide; one that was not there comes in tinted. The
// cells are drawn by their place, so each column's cells on screen are moved one by one.
import { tint } from '~/composables/tint'

const SLIDE_MS = 180
/** --ease-out (assets/main.css) */
const EASE = 'cubic-bezier(0.16, 1, 0.3, 1)'
/** A grid wider and taller than this on screen changes at once: it would take more than a frame. */
export const MAX_CELLS = 700

const headOf = (box: HTMLElement, j: number) => box.querySelector<HTMLElement>(`thead th[aria-colindex="${j + 2}"]`)
/** Where each column starts, in the table's own coordinates (the ones not drawn too); `starts`
 *  are the places after the row numbers, `first` their width. */
export function columnLefts(names: string[], starts: number[], first: number) {
  return new Map(names.map((name, j) => [name, first + (starts[j] ?? 0)]))
}
/** How far each column has moved; `held` is the one the hand has just dropped. */
export function columnShifts(before: Map<string, number>, after: Map<string, number>, held = '') {
  const by = new Map<string, number>()
  for (const [name, left] of after) {
    const was = before.get(name)
    if (was !== undefined && name !== held && Math.abs(was - left) >= 1) by.set(name, was - left)
  }
  return by
}

/** The cells of a column on screen, its header first. */
function cellsOf(box: HTMLElement, rows: HTMLElement[], j: number) {
  const cells = rows.map((tr) => tr.querySelector<HTMLElement>(`td[data-c="${j}"]`))
  return [headOf(box, j), ...cells].filter((el): el is HTMLElement => !!el)
}
function rowsOnScreen(box: HTMLElement) {
  const { top, bottom } = box.getBoundingClientRect()
  return [...box.querySelectorAll<HTMLElement>('tbody tr[aria-rowindex]')].filter((tr) => {
    const r = tr.getBoundingClientRect()
    return r.bottom > top && r.top < bottom
  })
}
/** Whether a column that was at `from` and is at `to` crosses what is on screen. */
const crosses = (box: HTMLElement, from: number, to: number, width: number) =>
  Math.max(from, to) + width > box.scrollLeft && Math.min(from, to) < box.scrollLeft + box.clientWidth

let going: Animation[] = []
export function slideColumns(box: HTMLElement, names: string[], before: Map<string, number>, after: Map<string, number>, held = '') {
  going.forEach((a) => a.cancel())
  going = []
  const by = columnShifts(before, after, held)
  const rows = rowsOnScreen(box)
  const moving = names.flatMap((name, j) => {
    const x = by.get(name)
    const th = x === undefined ? null : headOf(box, j) // of a wide table, only the columns in view are drawn
    const left = after.get(name)!
    return x !== undefined && th && crosses(box, left + x, left, th.offsetWidth) ? [{ j, x }] : []
  })
  if (moving.length * rows.length > MAX_CELLS) return
  for (const { j, x } of moving) {
    for (const el of cellsOf(box, rows, j)) going.push(el.animate([{ transform: `translateX(${x}px)` }, { transform: 'none' }], { duration: SLIDE_MS, easing: EASE }))
  }
}
/** Columns that were not there: tinted, and the tint goes. */
export function tintColumns(box: HTMLElement, names: string[], fresh: string[]) {
  const rows = rowsOnScreen(box)
  if (fresh.length * rows.length > MAX_CELLS) return
  for (const name of fresh) {
    for (const el of cellsOf(box, rows, names.indexOf(name))) tint(el)
  }
}
