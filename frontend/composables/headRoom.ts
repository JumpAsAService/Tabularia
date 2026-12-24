// The header of the data grid as it makes room for the shapes of its columns, and as it takes it
// back (components/ui/DataGrid.vue). The table is laid out once, tall or short; what is seen is the
// header uncovered from its floor and the rows going down with it, on the compositor: a header
// whose height changed at every frame would lay out hundreds of cells each time.
const OPEN_MS = 220
const CLOSE_MS = 170
/** --ease-out (assets/main.css) */
const EASE = 'cubic-bezier(0.16, 1, 0.3, 1)'

/** Where the header and the rows are when it is open for the part `x` (0 closed, 1 open) of the `by` pixels. */
export const headCut = (x: number, by: number) => ({ clip: `inset(0 0 ${((1 - x) * by).toFixed(1)}px 0)`, down: `translateY(${((x - 1) * by).toFixed(1)}px)` })

/** One for each grid. */
export function headRoomMotion() {
  let going: Animation[] = []
  function still() {
    const had = going
    going = []
    had.forEach((a) => a.cancel())
  }
  /** From where it is; `then` when it is there, unless it is asked the other way in the meantime. */
  function go(box: HTMLElement, by: number, open: boolean, then?: () => void) {
    const body = box.querySelector<HTMLElement>('tbody')
    const from = going.length && body ? 1 + new DOMMatrix(getComputedStyle(body).transform).m42 / by : open ? 0 : 1
    still()
    const [a, b] = [headCut(from, by), headCut(open ? 1 : 0, by)]
    const opts = { duration: open ? OPEN_MS : CLOSE_MS, easing: EASE, fill: 'both' as const }
    const mine = [...box.querySelectorAll<HTMLElement>('thead th')].map((th) => th.animate([{ clipPath: a.clip }, { clipPath: b.clip }], opts))
    if (body) mine.push(body.animate([{ transform: a.down }, { transform: b.down }], opts))
    going = mine
    mine.at(-1)?.finished.then(() => {
      if (going !== mine) return
      still()
      then?.()
    }, () => {}) // asked the other way
  }
  return { go, still }
}
