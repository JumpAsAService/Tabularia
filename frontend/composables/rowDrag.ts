// Dragging an object of Explore onto a folder (components/explore/RowDrag.vue): the decisions
// that need no browser, kept here so they are tested (tests/row-drag.test.mjs).

/** How far the pointer goes before a press is a drag and no longer a click. */
export const DRAG_PX = 6
/** How long one rests on a folder before it opens. */
export const SPRING_MS = 700
/** The strip at the top and at the bottom of the window where the page scrolls by itself. */
export const EDGE_PX = 56
const EDGE_SPEED = 16

export const dragStarts = (dx: number, dy: number) => Math.hypot(dx, dy) >= DRAG_PX

/** How far the page scrolls in one frame with the pointer at `y`: faster nearer the edge. */
export function edgeScroll(y: number, height: number): number {
  if (y < EDGE_PX) return -Math.ceil(EDGE_SPEED * Math.min(1, (EDGE_PX - y) / EDGE_PX))
  if (y > height - EDGE_PX) return Math.ceil(EDGE_SPEED * Math.min(1, (y - height + EDGE_PX) / EDGE_PX))
  return 0
}

/** What the pointer is over: a folder, the top level, or nothing that takes part. */
export type DragOver = number | 'home' | null

export interface Carried {
  /** the folder it is in (null: a top-level folder) */
  from: number | null
  /** the folders it can be moved to */
  into: ReadonlySet<number>
  /** itself and what is inside it (a folder is never opened nor entered while dragged) */
  banned: ReadonlySet<number>
}

/** Whether releasing there moves it, and whether resting there opens the folder. */
export function dragVerdict(over: DragOver, c: Carried, here: number | null): { drop: boolean; open: boolean } {
  if (over === null) return { drop: false, open: false }
  // the top level holds folders only, and is not a target: resting on it goes there
  if (over === 'home') return { drop: false, open: here !== null }
  if (c.banned.has(over)) return { drop: false, open: false }
  return { drop: c.into.has(over), open: over !== here }
}

/** Several objects in one hand: a folder takes them only if it can take every one, and none of them is entered. */
export function carryAll(all: readonly Carried[]): Carried {
  const [first, ...others] = all
  return {
    from: first.from,
    into: new Set([...first.into].filter((id) => others.every((c) => c.into.has(id)))),
    banned: new Set(all.flatMap((c) => [...c.banned])),
  }
}

/** The most cards a pile is gathered from (the one in the hand among them), and how many of them show. */
export const PILE_MOST = 6
export const PILE_SHOWS = 3
export const GATHER_MS = 200
export const GATHER_STEP_MS = 20

/**
 * Which rows lend the pile a copy: the ones on screen, the nearest to the hand first. With too few of
 * them in sight the pile still shows its three cards: the ones scrolled away are in it from the start.
 */
export function pileCopies(rows: readonly { key: string; top: number; bottom: number }[], held: string, height: number): { key: string; flies: boolean }[] {
  const from = rows.find((r) => r.key === held)?.top ?? 0
  const others = rows.filter((r) => r.key !== held).sort((a, b) => Math.abs(a.top - from) - Math.abs(b.top - from))
  const seen = others.filter((r) => r.bottom > 0 && r.top < height).slice(0, PILE_MOST - 1)
  const rest = others.filter((r) => !seen.includes(r)).slice(0, Math.max(0, PILE_SHOWS - 1 - seen.length))
  return [...seen.map((r) => ({ key: r.key, flies: true })), ...rest.map((r) => ({ key: r.key, flies: false }))]
}
