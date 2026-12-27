// The spotlight of the guided tour (components/tour/TourHost.vue): one hole in one veil, for the
// whole tour. Here the numbers: where the hole is at any moment and how it is cut. What it is on
// may move meanwhile (the page scrolls, a panel opens), so what decays is the DISTANCE from it:
// the hole always arrives where the anchor is, not where it was when the way began.
import type { TourBox } from './useTour'

/** From one anchor to the next on the same page, and the opening on a page that has just come. */
export const TOUR_TRAVEL_MS = 320
/** The hole closes at once when the page under it goes: it never stays on an empty place. */
export const TOUR_CLOSE_MS = 160
/** The card comes when the eye says the light has landed: --ease-out has done 98% of the way. */
export const TOUR_CARD_MS = 190

/** --ease-out (assets/main.css), as a number: its curve is this exponential, within 2%. */
export const tourEase = (t: number): number => (t <= 0 ? 0 : t >= 1 ? 1 : 1 - 2 ** (-10 * t))

/** A hole that is shut, at the middle of a box. */
export const tourShut = (b: TourBox): TourBox => ({ x: b.x + b.w / 2, y: b.y + b.h / 2, w: 0, h: 0 })
export const tourIsShut = (b: TourBox): boolean => b.w < 0.5 || b.h < 0.5

/**
 * The part of a box that is in the window, with some air past its edges. A list of a hundred rows is seven
 * windows tall: opened from its middle, or shrunk from its whole height, the hole would do its way out of sight.
 */
export function tourSight(b: TourBox, vp: { w: number; h: number }, air = 24): TourBox {
  const x = Math.max(b.x, -air), y = Math.max(b.y, -air)
  const w = Math.min(b.x + b.w, vp.w + air) - x, h = Math.min(b.y + b.h, vp.h + air) - y
  return w > 0 && h > 0 ? { x, y, w, h } : b
}

/** A way in progress: how far the hole was from its goal when it set out. */
export interface TourWay { goal: TourBox; off: TourBox; start: number; ms: number }

/** The hole now. */
export function tourHole(way: TourWay, now: number): TourBox {
  const left = way.ms > 0 ? 1 - tourEase((now - way.start) / way.ms) : 0
  const { goal, off } = way
  return { x: goal.x + off.x * left, y: goal.y + off.y * left, w: Math.max(0, goal.w + off.w * left), h: Math.max(0, goal.h + off.h * left) }
}

/** Sets out for a new goal from wherever the hole is: a second «Next» on the way does not start again from the last stop. */
export const tourSetOut = (from: TourBox, goal: TourBox, now: number, ms: number): TourWay => ({
  goal, off: { x: from.x - goal.x, y: from.y - goal.y, w: from.w - goal.w, h: from.h - goal.h }, start: now, ms,
})

export const tourLanded = (way: TourWay, now: number): boolean => now - way.start >= way.ms

const n = (v: number) => Math.round(v * 100) / 100
function round(b: TourBox, r: number): string {
  const k = Math.max(0, Math.min(r, b.w / 2, b.h / 2))
  const [x, y, w, h] = [b.x, b.y, b.w, b.h]
  const arc = (dx: number, dy: number) => `a${n(k)} ${n(k)} 0 0 1 ${n(dx)} ${n(dy)}`
  return `M${n(x + k)} ${n(y)}h${n(w - 2 * k)}${arc(k, k)}v${n(h - 2 * k)}${arc(-k, k)}h${n(2 * k - w)}${arc(-k, -k)}v${n(2 * k - h)}${arc(k, -k)}z`
}

/** The veil without the hole. Far larger than any window: a resize needs no new cut. */
export const tourVeilCut = (hole: TourBox, r: number): string =>
  `path(evenodd, "M-9999 -9999H99999V99999H-9999z${tourIsShut(hole) ? '' : round(hole, r)}")`

/** The thin line round the hole, as thick as the hole leaves it room to be while it opens. */
export function tourRingCut(hole: TourBox, r: number, thick = 2): string {
  if (tourIsShut(hole)) return 'path("M0 0z")'
  const t = Math.min(thick, hole.w / 8, hole.h / 8)
  return `path(evenodd, "${round({ x: hole.x - t, y: hole.y - t, w: hole.w + 2 * t, h: hole.h + 2 * t }, r > 0 ? r + t : 0)}${round(hole, r)}")`
}
