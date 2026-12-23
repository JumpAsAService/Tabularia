// A flow group that runs (pages/flow-group.vue): when a whole step has gone well, a light goes down
// the steps' names to the next one, and what runs there lights up. The same light a flow's run
// leaves along its edges (composables/flowWave.ts), where the steps have none.
export const STEP_LIGHT_MS = 260
const LIT = 0.45

/** The steps (rows) all of whose cells have succeeded, and had not at the last look; the last step leads nowhere. */
export function stepsDone(rows: { now: boolean; before: boolean }[][]): number[] {
  const all = (row: { now: boolean; before: boolean }[], k: 'now' | 'before') => row.length > 0 && row.every((c) => c[k])
  return rows.flatMap((row, r) => (r < rows.length - 1 && all(row, 'now') && !all(row, 'before') ? [r] : []))
}

/** From the name of step `r` to the next one's, after `delay` ms. `board` is the grid the steps are in. */
export function lightStep(board: HTMLElement, r: number, color: string, delay = 0) {
  const heads = board.querySelectorAll<HTMLElement>('.stepno')
  const from = heads[r]?.getBoundingClientRect()
  const to = heads[r + 1]?.getBoundingClientRect()
  if (!from || !to) return
  const o = board.getBoundingClientRect()
  const height = to.top - from.bottom - 8
  const way = document.createElement('span')
  way.className = 'step-light'
  way.setAttribute('aria-hidden', 'true')
  way.style.cssText = `left:${from.left - o.left + from.width / 2 - 1.5}px;top:${from.bottom - o.top + 4}px;height:${height}px`
  const light = way.appendChild(document.createElement('span'))
  light.style.cssText = `background:${color};height:${LIT * 100}%`
  board.append(way)
  const going = light.animate([{ transform: 'translateY(-100%)' }, { transform: `translateY(${100 / LIT}%)` }], { duration: STEP_LIGHT_MS * (1 + LIT), delay, fill: 'both' })
  going.onfinish = going.oncancel = () => way.remove()
  const lit = `0 0 0 3px color-mix(in srgb, ${color} 60%, transparent), 0 0 20px color-mix(in srgb, ${color} 35%, transparent)`
  for (const card of board.querySelectorAll<HTMLElement>(`.card[data-step="${r + 1}"]`)) {
    card.animate([{ offset: 0.25, boxShadow: lit }], { duration: 480, delay: delay + STEP_LIGHT_MS, easing: 'ease-out' })
  }
}
