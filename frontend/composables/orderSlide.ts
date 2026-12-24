// The rows of the data grid when a click on its header puts them in another order: the ones that
// were on screen slide to their new place, the others come in from their side. The new order is on
// the page from the first frame and is still by the time it is read: a short motion, no more. The
// row numbers are places, not data, and stay where they are.
import type { GridRowShift } from '~/composables/gridOrder'

export const ORDER_MS = 150
/** Fast at first and settling, but not so fast that ten frames show nothing of the way. */
const EASE = 'cubic-bezier(0.22, 0.8, 0.3, 1)'

/** On the grid's box while its rows are on their way (components/ui/DataGrid.vue draws them opaque). */
const MOVING = 'data-moving'

let going: Animation[] = []
const rowAt = (box: HTMLElement, at: number) => box.querySelector<HTMLElement>(`tbody tr[aria-rowindex="${at + 2}"]`)

/** How far from its place each row still is, when a second click comes before the first has settled. */
export function orderMidway(box: HTMLElement): Map<number, number> {
  const mid = new Map<number, number>()
  if (!going.some((a) => a.playState === 'running')) return mid
  for (const tr of box.querySelectorAll<HTMLElement>('tbody tr[aria-rowindex]')) {
    const t = getComputedStyle(tr).transform
    const y = t && t !== 'none' ? new DOMMatrixReadOnly(t).m42 : 0
    if (y) mid.set(Number(tr.getAttribute('aria-rowindex')) - 2, y)
  }
  return mid
}

export function slideOrder(box: HTMLElement, rows: GridRowShift[]) {
  going.forEach((a) => a.cancel())
  going = []
  const how = { duration: ORDER_MS, easing: EASE }
  for (const { at, y, seen } of rows) {
    const tr = rowAt(box, at)
    if (!tr) continue
    going.push(tr.animate([{ transform: `translateY(${y}px)`, ...(seen ? {} : { opacity: 0 }) }, { transform: 'none' }], how))
    // the same way back at the same pace: the number does not move
    const number = tr.querySelector<HTMLElement>('td.rn')
    if (number) going.push(number.animate([{ transform: `translateY(${-y}px)` }, { transform: 'none' }], how))
  }
  // while they cross, a row covers the ones it passes over: two lines of figures on each other read as neither
  box.toggleAttribute(MOVING, going.length > 0)
  const mine = going
  void Promise.allSettled(mine.map((a) => a.finished)).then(() => { if (going === mine) { box.removeAttribute(MOVING); going = [] } })
}
