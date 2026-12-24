// The arithmetic of the toasts (composables/useToast.ts, components/ui/ToastHost.vue): a countdown
// that can be held still while one reads, and where each card of the pile goes.

export interface Countdown {
  total: number
  /** what is left, in ms, as of `since` */
  left: number
  /** when it last started to run; null while it is held */
  since: number | null
}

export const countdown = (total: number): Countdown => ({ total, left: total, since: null })
export const remaining = (c: Countdown, now: number) =>
  Math.max(0, c.since === null ? c.left : c.left - (now - c.since))
export const resume = (c: Countdown, now: number): Countdown => (c.since === null ? { ...c, since: now } : c)
export const pause = (c: Countdown, now: number): Countdown => ({ ...c, left: remaining(c, now), since: null })

/** Past this many the oldest leaves: first among those that offer nothing to do. */
export const MOST_TOASTS = 5
export function overflowing<T extends { id: number; actionLabel?: string }>(list: T[]): T | null {
  if (list.length <= MOST_TOASTS) return null
  return list.slice(0, -1).find((t) => !t.actionLabel) ?? list[0]
}

/** From this many the cards are piled instead of standing in a column. */
export const PILE_FROM = 3
const GAP = 8
const PEEK = 9

export interface Spot {
  /** px above the bottom edge of the stack (negative) or below it */
  y: number
  scale: number
  /** px of the card's foot to cut away, for a taller card behind the front one */
  clip: number
  /** a card behind the front of the pile: only its edge shows */
  behind: boolean
  /** too deep in the pile to show at all */
  gone: boolean
}

/** `heights` from the oldest to the newest, which stands at the bottom and in front. */
export function toastSpots(heights: number[], open: boolean): { spots: Spot[]; height: number } {
  const n = heights.length
  const piled = n >= PILE_FROM && !open
  const front = heights[n - 1] ?? 0
  const spots: Spot[] = []
  let above = 0
  for (let i = n - 1; i >= 0; i--) {
    const depth = n - 1 - i
    if (!piled) {
      spots[i] = { y: -above, scale: 1, clip: 0, behind: false, gone: false }
      above += heights[i] + GAP
      continue
    }
    const d = Math.min(depth, 2)
    const scale = 1 - 0.04 * d
    // its top edge stands PEEK higher than the one before
    const y = d ? Math.round(heights[i] * scale - front - PEEK * d) : 0
    spots[i] = { y, scale, clip: Math.max(0, Math.round(y / scale)), behind: depth > 0, gone: depth > 2 }
  }
  return { spots, height: !n ? 0 : piled ? front + PEEK * 2 : above - GAP }
}
