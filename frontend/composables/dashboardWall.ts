// The whole dashboard goes to the wall and back (pages/dashboard.vue): the same tiles, moving from
// where they were on the screen to where they are now. Seen from the window and not from the grid
// (composables/boardSlide.ts), as it is the grid itself that moves. The new layout and the new sizes
// are there from the first frame: only a transform says where each tile comes from.
import { shifts, type Spot } from '~/composables/boardSlide'

/** To the wall: a way to cover, and it is watched. Back: shorter, one wants the page again. */
export const WALL_IN_MS = 280
export const WALL_OUT_MS = 200
/** Beyond this a tile has nowhere to be followed from (a page scrolled far): the tiles fade in instead. */
export const WALL_MAX_PX = 260
/** --ease-out (assets/main.css) */
const EASE = 'cubic-bezier(0.16, 1, 0.3, 1)'

/** What the tiles do: each travels its own way, or none does and they fade in. */
export function wallMoves(before: Map<string, Spot>, after: Map<string, Spot>) {
  const moves = shifts(before, after)
  const far = [...moves.values()].some((by) => Math.abs(by.y) > WALL_MAX_PX || Math.abs(by.x) > WALL_MAX_PX)
  return { moves, far }
}

function spotsOnScreen(board: HTMLElement, items: string) {
  const spots = new Map<string, Spot>()
  for (const el of board.querySelectorAll<HTMLElement>(items)) {
    const r = el.getBoundingClientRect()
    spots.set(el.dataset.tile!, { left: r.left, top: r.top })
  }
  return spots
}

const going = new WeakMap<Element, Animation>()
/** Before the change: reads where the tiles are. What it gives, called once the change is on the page, moves them. */
export function wallTravel(board: HTMLElement, items: string, ms: number) {
  // read with a travel still going: it is taken over from where the tiles are
  const before = spotsOnScreen(board, items)
  return () => {
    const els = [...board.querySelectorAll<HTMLElement>(items)]
    for (const el of els) { going.get(el)?.cancel(); going.delete(el) }
    const { moves, far } = wallMoves(before, spotsOnScreen(board, items))
    for (const el of els) {
      const by = moves.get(el.dataset.tile!)
      const frames = far ? [{ opacity: 0.25 }, { opacity: 1 }] : by && [{ transform: `translate(${by.x}px, ${by.y}px)` }, { transform: 'none' }]
      if (frames) going.set(el, el.animate(frames, { duration: ms, easing: EASE }))
    }
  }
}
