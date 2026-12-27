// How many rows the filters leave, for the bar under them (components/viewer/RowsLeft.vue). A wrong
// proportion is worse than none: whatever is in doubt is not drawn.

export interface LeftAsk {
  count: { state: 'none' | 'counting' | 'done' | 'failed'; rows?: number; over?: boolean }
  /** the filters the count was made for, and the ones on screen now */
  counted: string | null
  key: string
  /** the datasource's rows, when it says */
  total: number | null
  filtered: boolean
  /** an aggregated table counts its groups; the chart does not count at all */
  off: boolean
}

export type Left =
  | { kind: 'gone' }
  /** the last filter is off: the bar fills and leaves */
  | { kind: 'full' }
  /** the count of these filters is not here: what was drawn stays, as old */
  | { kind: 'hold' }
  | { kind: 'show'; rows: number; total: number }

export function rowsLeft(a: LeftAsk): Left {
  if (a.off || a.total == null || a.total <= 0 || a.count.state === 'failed') return { kind: 'gone' }
  // the count, and so the rows on screen, are of the filters as they are now: also with none left, the
  // bar says «all» only once the server has answered (a refused change leaves the filtered rows there)
  if (a.counted !== a.key || a.count.state !== 'done') return { kind: 'hold' }
  if (!a.filtered) return { kind: 'full' }
  // past the count's cap the share is not known; more rows than the datasource had: it was written again
  const rows = a.count.rows ?? 0
  return a.count.over || rows > a.total ? { kind: 'gone' } : { kind: 'show', rows, total: a.total }
}

/** The bar as it is drawn. `up`: rows are coming back, the tint goes first and the fill follows. */
export interface Bar { rows: number; total: number; share: number; up: boolean }

/** The time of the fill that follows the tint: a full bar leaves after it. */
export const FULL_MS = 800

export interface BarClock {
  /** runs `fn` after `ms`; gives back what calls it off */
  after: (ms: number, fn: () => void) => () => void
  /** runs `fn` once what is drawn now has been painted */
  painted: (fn: () => void) => () => void
  reduced: () => boolean
}

/** Turns what is known (rowsLeft) into what is drawn, one `take` per change. */
export function rowsBar(paint: (bar: Bar | null) => void, clock: BarClock) {
  let bar: Bar | null = null
  let last = ''
  let bare = false // the page was last seen with no filter: the next one is the first
  let stay = () => {} // calls off the leaving of a full bar
  let unborn = () => {}
  const show = (next: Bar | null) => { bar = next; paint(next) }
  const stop = () => { stay(); unborn() }
  function take(left: Left) {
    const said = JSON.stringify(left)
    const same = said === last
    last = said
    // a filter is back while the full bar was about to leave: it stays
    if (left.kind === 'hold') return stay()
    // the same news again (the rows came after their count) changes nothing, and must not call off the leaving
    if (same) return
    stop()
    if (left.kind === 'gone') {
      bare = false
      return show(null)
    }
    if (left.kind === 'full') {
      bare = true
      if (!bar) return
      show({ rows: bar.total, total: bar.total, share: 1, up: bar.share < 1 })
      stay = clock.after(clock.reduced() ? 0 : FULL_MS, () => show(null))
      return
    }
    const { rows, total } = left
    const share = barShare(rows, total)
    // the first filter: born full, then what is left. Back from the chart, from an aggregated table or from a
    // count that failed, it is simply there: nothing was cut just now
    const born = !bar && bare
    bare = false
    if (!born) return show({ rows, total, share, up: !!bar && share > bar.share })
    show({ rows, total, share: 1, up: false })
    unborn = clock.painted(() => show({ ...bar!, share, up: false }))
  }
  return { take, stop }
}

/** The least of the track that is drawn while some row is left (about 3 px of the panel). */
export const LEAST = 0.012
export const barShare = (rows: number, total: number) => (rows <= 0 ? 0 : Math.max(LEAST, Math.min(1, rows / total)))

/** «2,5%», never «0%» with rows left nor «100%» with rows gone. */
export function shareText(rows: number, total: number, locale: string) {
  const percent = new Intl.NumberFormat(locale, { style: 'percent', maximumFractionDigits: 1 })
  const share = rows / total
  if (rows > 0 && share < 0.001) return `< ${percent.format(0.001)}`
  if (rows < total && share > 0.999) return `> ${percent.format(0.999)}`
  return percent.format(share)
}
