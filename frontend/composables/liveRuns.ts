// The runs going on right now, for the pages one waits on (pages/runs.vue, pages/flows.vue): the
// decisions that need no browser (tests/live-runs.test.mjs) and the beat that asks again.
import { onBeforeUnmount, onMounted } from 'vue'
import { executionRuns } from '~/composables/runExecutions'

/** With something going on, and with nothing. */
export const LIVE_BUSY_MS = 3000
export const LIVE_IDLE_MS = 15_000
/** How long a run that ended shows its colour where it is, before it goes down. */
export const SETTLE_MS = 500
/** How many running ones are asked about by themselves at a beat (in turn when they are more). */
export const LOOKS = 5

export const beatMs = (live: number) => (live > 0 ? LIVE_BUSY_MS : LIVE_IDLE_MS)
export const runEnded = (status: string) => status === 'SUCCESS' || status === 'FAILURE'

/** The server's times are UTC, with or without saying so. */
export const runTime = (iso: string | null | undefined) =>
  (iso ? Date.parse(/[zZ]|[+-]\d\d:?\d\d$/.test(iso) ? iso : `${iso}Z`) : NaN)

/** One card for each execution, the latest on top. */
export function liveOf<T extends { id: number; parent_run_id?: number | null; status: string; started_at: string | null }>(started: T[], pending: T[]): T[] {
  const byId = new Map([...pending, ...started].map((r) => [r.id, r]))
  return executionRuns([...byId.values()]).filter((r) => !runEnded(r.status)).sort((a, b) => b.id - a.id)
}

/** Whole seconds gone by since a run started (never negative: clocks differ). */
export function secondsSince(started: string | null, now: number): number {
  const at = runTime(started)
  return Number.isNaN(at) ? 0 : Math.max(0, Math.floor((now - at) / 1000))
}

/** The next `LOOKS` of the running ones, going round. */
export function inTurn<T>(list: T[], from: number, many = LOOKS): T[] {
  if (list.length <= many) return list
  return Array.from({ length: many }, (_, i) => list[(from + i) % list.length]!)
}

/** A list without what the cards already show: the run itself and the rows it launched. */
export function withoutCards<T extends { id: number; parent_run_id?: number | null }>(rows: T[], cards: ReadonlySet<number>): T[] {
  return cards.size ? rows.filter((r) => !cards.has(r.id) && !(r.parent_run_id != null && cards.has(r.parent_run_id))) : rows
}

/** `read` at once, then at the pace of what it says is going on; not while the tab is hidden. */
export function useLiveBeat(read: () => Promise<number>) {
  let timer: ReturnType<typeof setTimeout> | undefined
  let reading = false
  let gone = false
  async function beat() {
    clearTimeout(timer)
    if (gone || reading || document.hidden) return
    reading = true
    let live = 0
    try { live = await read() } catch { /* the page says it itself */ }
    reading = false
    if (!gone && !document.hidden) timer = setTimeout(beat, beatMs(live))
  }
  const shown = () => { if (document.hidden) clearTimeout(timer); else void beat() }
  onMounted(() => { document.addEventListener('visibilitychange', shown); void beat() })
  onBeforeUnmount(() => {
    gone = true
    clearTimeout(timer)
    document.removeEventListener('visibilitychange', shown)
  })
  return { beat }
}
