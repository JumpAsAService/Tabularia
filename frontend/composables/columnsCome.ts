// The first table of a file just brought in (FlowEditor): its columns come one after another from the
// left, as the file is read. Once, over what is there already: nothing waits for it, and a table one
// goes back to does not do it again.

const COLUMN_MS = 240
const STAGGER_MS = 25
/** From here on they come together: a wide table does not take longer. */
const LAST = 8
/** --ease-out (assets/main.css) */
const EASE = 'cubic-bezier(0.16, 1, 0.3, 1)'
/** More cells than this on screen would take more than a frame: their header alone. */
const MOST_CELLS = 400

export const columnDelay = (j: number) => Math.min(j, LAST - 1) * STAGGER_MS

export function columnsCome(box: HTMLElement | null) {
  const table = box?.querySelector('table')
  if (!table?.tHead || window.matchMedia('(prefers-reduced-motion: reduce)').matches) return
  const heads = [...(table.tHead.rows[0]?.cells ?? [])]
  const rows = [...(table.tBodies[0]?.rows ?? [])].filter((r) => r.cells.length === heads.length)
  const under = heads.length * rows.length > MOST_CELLS ? [] : rows
  heads.forEach((head, j) => {
    for (const cell of [head, ...under.map((r) => r.cells[j]!)]) {
      cell.animate([{ opacity: 0, transform: 'translateX(-10px)' }, { opacity: 1, transform: 'none' }], { duration: COLUMN_MS, delay: columnDelay(j), easing: EASE, fill: 'backwards' })
    }
  })
}
