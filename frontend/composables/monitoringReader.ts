// Reads the Monitoring page's figures again and again: one reading at a time, none while the browser's tab is
// hidden or the page is paused, and never an old answer over a period chosen later.
import { monitoringEveryMs } from '~/composables/monitoringView'

export function monitoringReader<T>(o: {
  ask: (minutes: number, signal: AbortSignal) => Promise<T>
  show: (answer: T) => void
  fail: (error: unknown) => void
  hidden: () => boolean
}, minutes: number) {
  let going: AbortController | null = null
  let timer: ReturnType<typeof setTimeout> | undefined
  let paused = false
  let stopped = false

  async function read() {
    clearTimeout(timer)
    if (stopped || going || o.hidden()) return
    const mine = going = new AbortController()
    try {
      const answer = await o.ask(minutes, mine.signal)
      if (going === mine) o.show(answer)
    } catch (e) {
      if (going === mine) o.fail(e)
    }
    if (going !== mine) return // another period, or the page is gone
    going = null
    // from the answer, not from the question: slow answers never pile up
    if (!paused && !o.hidden()) timer = setTimeout(read, monitoringEveryMs(minutes))
  }
  function drop() {
    clearTimeout(timer)
    going?.abort()
    going = null
  }
  return {
    read,
    period(m: number) { minutes = m; drop(); void read() },
    pause(on: boolean) { paused = on; if (on) clearTimeout(timer); else void read() },
    /** The browser's tab was hidden, or is in view again: then it reads at once. */
    seen() { if (o.hidden()) clearTimeout(timer); else if (!paused) void read() },
    stop() { stopped = true; drop() },
  }
}
