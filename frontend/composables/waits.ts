// The pause before the next look at something running (a run, a trial), as the
// gateway waits for its steps (services/waits.py): soon at first, then every second
// for half a minute — where most runs end — then `cap`.
export const FIRST_PAUSE_MS = 300

export function nextPause(previous: number, since: number, cap: number): number {
  if (Date.now() - since > 30_000) return cap
  return Math.min(1000, cap, previous * 2)
}

/** Runs `look` after `ms`, or as soon as the page comes back to the front: what happened meanwhile
 *  is not waited for again (a hidden page's timers are slowed down by the browser, up to a minute).
 *  Gives the way to call it off. */
export function lookAfter(ms: number, look: () => void): () => void {
  const off = () => {
    clearTimeout(timer)
    document.removeEventListener('visibilitychange', back)
  }
  const now = () => { off(); look() }
  const back = () => { if (!document.hidden) now() }
  const timer = setTimeout(now, ms)
  document.addEventListener('visibilitychange', back)
  return off
}

/**
 * The looks at something running: `while (await looks.next())`, one look each. Soon at first, so what
 * is short shows as it ends, then as `nextPause` says, `cap` at most. False once `limit` has gone by:
 * a time, since the looks are not all as far apart.
 */
export function createLooks({ cap, limit = Infinity }: { cap: number; limit?: number }) {
  const since = Date.now()
  let pause = FIRST_PAUSE_MS
  return {
    async next(): Promise<boolean> {
      if (Date.now() - since > limit) return false
      await new Promise<void>((done) => { lookAfter(pause, done) })
      pause = nextPause(pause, since, cap)
      return true
    },
  }
}
