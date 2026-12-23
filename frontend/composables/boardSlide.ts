// The widgets a change of the layout moves slide to their new place instead of jumping there
// (the Home, pages/index.vue), and so do the rows and the cards of Explore around one that comes
// or goes (components/ProjectBrowser.vue). The new layout is on the page from the first frame, and only a
// transform says where each one comes from: pointer, keyboard and what is saved never wait for it.

export interface Spot { left: number; top: number }

export const BOARD_MS = 180
/** --ease-out (assets/main.css) */
const EASE = 'cubic-bezier(0.16, 1, 0.3, 1)'

/** How far each one that was there before has moved; the ones that stand still are left out. */
export function shifts(before: Map<string, Spot>, after: Map<string, Spot>, held: string | null = null) {
  const out = new Map<string, { x: number; y: number }>()
  for (const [id, to] of after) {
    const from = before.get(id)
    if (!from || id === held) continue
    const x = from.left - to.left
    const y = from.top - to.top
    if (Math.abs(x) >= 1 || Math.abs(y) >= 1) out.set(id, { x, y })
  }
  return out
}

const WIDGETS = ':scope > [data-widget]'
const idOf = (el: HTMLElement) => el.dataset.widget ?? el.dataset.key!

/** Where the widgets are now, seen from the board: a page that scrolls in between moves nothing. */
export function spotsOf(board: HTMLElement, items = WIDGETS) {
  const o = board.getBoundingClientRect()
  const spots = new Map<string, Spot>()
  for (const el of board.querySelectorAll<HTMLElement>(items)) {
    const r = el.getBoundingClientRect()
    spots.set(idOf(el), { left: r.left - o.left, top: r.top - o.top })
  }
  return spots
}

const going = new WeakMap<Element, Animation>()
/** After the change is on the page. `held`: the one under the hand, which follows the hand. */
export function slideBoard(board: HTMLElement, before: Map<string, Spot>, held: string | null, items = WIDGETS) {
  const els = [...board.querySelectorAll<HTMLElement>(items)]
  // `before` was read with the slides still going: they are taken over from where they are
  for (const el of els) { going.get(el)?.cancel(); going.delete(el) }
  const moves = shifts(before, spotsOf(board, items), held)
  for (const el of els) {
    const by = moves.get(idOf(el))
    if (by) going.set(el, el.animate([{ transform: `translate(${by.x}px, ${by.y}px)` }, { transform: 'none' }], { duration: BOARD_MS, easing: EASE }))
  }
}
