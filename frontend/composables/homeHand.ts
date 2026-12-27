// The hand on a widget of the Home (pages/index.vue). The grid goes on deciding the cells
// (homeLayout.ts, dashboardGrid.ts) and a dashed place shows them; the widget itself stays under the
// pointer, where it was taken. Nothing of the layout waits for this: it is a `translate` on one element.
import { edgeScroll } from '~/composables/rowDrag'

export const HOME_LAND_MS = 180
export const HOME_COME_MS = 220
export const HOME_GO_MS = 140
/** --ease-out (assets/main.css) */
const EASE = 'cubic-bezier(0.16, 1, 0.3, 1)'

export interface HandPoint { x: number; y: number }
const minus = (a: HandPoint, b: HandPoint): HandPoint => ({ x: a.x - b.x, y: a.y - b.y })
const plus = (a: HandPoint, b: HandPoint): HandPoint => ({ x: a.x + b.x, y: a.y + b.y })

/**
 * How far the widget is drawn from its place in the grid, so that the point it was taken by stays under
 * the pointer: whatever cell the grid has just given it, and however the page has scrolled meanwhile.
 */
export const handShift = (pointer: HandPoint, grab: HandPoint, board: HandPoint, place: HandPoint): HandPoint =>
  minus(minus(pointer, grab), plus(board, place))

/** How far the hand has gone ON THE BOARD since it took the widget: a page that scrolls under a hand that stands still is a way too. */
export const handWay = (pointer: HandPoint, board: HandPoint, from: { pointer: HandPoint; board: HandPoint }): HandPoint =>
  minus(minus(pointer, board), minus(from.pointer, from.board))

/** The page scrolls for a widget held at its edge: up always, down only as far as there is something to go past. */
export function handScroll(y: number, height: number, bottom: () => number): number {
  const step = edgeScroll(y, height)
  return step > 0 && bottom() < height ? 0 : step
}

const corner = (el: Element): HandPoint => { const r = el.getBoundingClientRect(); return { x: r.left, y: r.top } }
const px = (p: HandPoint) => `${p.x}px ${p.y}px`

export interface HomeHand {
  /** the pointer is here now; the way it has gone on the board, for the cells */
  at(pointer: HandPoint): HandPoint
  /** under the pointer again, after the grid has given the widget another place or the page has scrolled */
  follow(): void
  /** let go: it glides from the hand to its place in the grid, which is on the page already */
  land(from: HandPoint, glide: boolean): Animation | null
  /** where the eye sees it */
  seen(): HandPoint
}

/** Takes a widget where it is SEEN, even in the middle of a slide: the slide ends there, under the hand. `carried`: it follows (a corner being pulled does not). */
export function takeHomeWidget(board: HTMLElement, el: HTMLElement, start: HandPoint, carried: boolean): HomeHand {
  const grab = minus(start, corner(el))
  for (const a of el.getAnimations()) if (!('transitionProperty' in a) && !('animationName' in a)) a.cancel()
  for (const a of board.getAnimations()) if (!('transitionProperty' in a)) a.finish()
  const from = { pointer: start, board: corner(board) }
  let pointer = start
  const follow = () => {
    if (carried) el.style.translate = px(handShift(pointer, grab, corner(board), { x: el.offsetLeft, y: el.offsetTop }))
  }
  follow()
  return {
    at(p) { pointer = p; return handWay(p, corner(board), from) },
    follow,
    seen: () => corner(el),
    land(at, glide) {
      el.style.translate = ''
      const by = minus(at, corner(el))
      if (!glide || Math.hypot(by.x, by.y) < 1) return null
      return el.animate([{ translate: px(by) }, { translate: '0px 0px' }], { duration: HOME_LAND_MS, easing: EASE })
    },
  }
}

/** A widget that has just come: it grows into its place. */
export const homeCome = (el: HTMLElement) => el.animate([{ opacity: 0, scale: 0.96 }, { opacity: 1, scale: 1 }], { duration: HOME_COME_MS, easing: EASE })

/**
 * A picture of a widget that is about to go, to put back in its place once it has: the real one leaves at
 * once, and the focus is already on the next.
 */
export function homeGhost(el: HTMLElement): HTMLElement {
  const ghost = el.cloneNode(true) as HTMLElement
  for (const e of [ghost, ...ghost.querySelectorAll<HTMLElement>('*')]) for (const a of ['id', 'data-widget', 'data-tour', 'aria-labelledby', 'aria-describedby', 'tabindex']) e.removeAttribute(a)
  ghost.classList.add('gone')
  ghost.classList.remove('selected')
  ghost.setAttribute('aria-hidden', 'true')
  ghost.inert = true
  Object.assign(ghost.style, { position: 'absolute', gridArea: 'auto', left: `${el.offsetLeft}px`, top: `${el.offsetTop}px`, width: `${el.offsetWidth}px`, height: `${el.offsetHeight}px`, margin: '0' })
  return ghost
}
export function homeGo(board: HTMLElement, ghost: HTMLElement) {
  board.append(ghost)
  const end = ghost.animate([{ opacity: 1, scale: 1 }, { opacity: 0, scale: 0.96 }], { duration: HOME_GO_MS, easing: 'ease-out', fill: 'forwards' })
  end.onfinish = end.oncancel = () => ghost.remove()
}

/** The board as a whole goes up or down when the page around it changes: from where it was seen. */
export function slideHome(board: HTMLElement, top: number, ms: number) {
  for (const a of board.getAnimations()) if (!('transitionProperty' in a)) a.cancel()
  const by = top - corner(board).y
  if (Math.abs(by) >= 1) board.animate([{ translate: `0 ${by}px` }, { translate: '0 0' }], { duration: ms, easing: EASE })
}
