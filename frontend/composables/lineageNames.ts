// The names read from far keep their size on screen while the map shrinks under them: each goes
// where it covers no card and no other name, and is left out when there is no such place.
// Pure: every measure is in screen pixels, before the pan.
export interface LineageRect { x: number; y: number; w: number; h: number }
export interface LineageName {
  key: string
  text: string
  /** the card or the folder's land it names */
  of: LineageRect
  width: number
}
export interface LineageSpot extends LineageRect { key: string; text: string }

/** A name is never cut shorter than this. */
const LEAST = 64
const touch = (a: LineageRect, b: LineageRect) => a.x < b.x + b.w && a.x + a.w > b.x && a.y < b.y + b.h && a.y + a.h > b.y

/** `names` in order of importance; `left` and `right` are the canvas's edges. */
export function lineageNameSpots(names: LineageName[], cards: LineageRect[], height: number, left: number, right: number): LineageSpot[] {
  const placed: LineageSpot[] = []
  for (const { key, text, of, width } of names) {
    // whole, then cut to what it names
    const widths = width > Math.max(LEAST, of.w) ? [width, Math.max(LEAST, of.w)] : [width]
    const spot = widths.flatMap((w) => {
      const mid = of.x + (of.w - w) / 2
      const above = of.y - height - 1
      const below = of.y + of.h + 1
      const side = of.y + (of.h - height) / 2
      return [[of.x, above], [mid, above], [of.x, below], [mid, below], [of.x + of.w + 4, side], [of.x - w - 4, side]]
        .map(([x, y]) => ({ key, text, x: x!, y: y!, w, h: height }))
    }).find((s) => s.x >= left && s.x + s.w <= right && !cards.some((c) => touch(s, c)) && !placed.some((p) => touch(s, p)))
    if (spot) placed.push(spot)
  }
  return placed
}
