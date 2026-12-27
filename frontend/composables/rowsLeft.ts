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
  if (!a.filtered) return { kind: 'full' }
  if (a.counted !== a.key || a.count.state !== 'done') return { kind: 'hold' }
  // past the count's cap the share is not known; more rows than the datasource had: it was written again
  const rows = a.count.rows ?? 0
  return a.count.over || rows > a.total ? { kind: 'gone' } : { kind: 'show', rows, total: a.total }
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
