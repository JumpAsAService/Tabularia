// What a run says of itself while it works and when it fails: the stopwatch's text, the
// moment it counts from, and the line of the SQL an error names. Pure, for the SQL and
// Python script pages (components/ui/RunClock.vue, components/sql/SqlEditor.vue).

/** The stopwatch: tenths under a minute, then minutes and seconds. */
export function runClockText(ms: number, locale: string): string {
  const tenths = Math.floor(Math.max(0, ms) / 100)
  if (tenths < 600) {
    return `${(tenths / 10).toLocaleString(locale, { minimumFractionDigits: 1, maximumFractionDigits: 1 })} s`
  }
  const secs = Math.floor(tenths / 10)
  const two = (n: number) => String(n).padStart(2, '0')
  if (secs < 3600) return `${Math.floor(secs / 60)} min ${two(secs % 60)} s`
  return `${Math.floor(secs / 3600)} h ${two(Math.floor(secs / 60) % 60)} min`
}

/** What the clock of a live run counts from: its start once it has one, as the official
 * duration will; until then (in queue) the click, or when this page first saw it. */
export function runClockSince(startedAt: string | null, asked: number, now: number): number {
  const started = startedAt ? Date.parse(startedAt) : NaN
  return started <= now ? started : asked // a clock ahead of this one says nothing usable
}

/** Where the text sent (trimmed) starts, when `text` itself starts at line `first`. */
export function sentLine(text: string, first: number): number {
  return first + text.slice(0, text.length - text.trimStart().length).split('\n').length - 1
}

/** The editor's line an error message names («Line 3, Col: 6», «LINE 3:», «line 1:15»), or
 * null: none named, or one the text sent does not have. */
export function errorLine(message: string, text: string, first: number): number | null {
  const n = Number(/\bline\b[\s:]*(\d+)/i.exec(message)?.[1])
  if (!(n >= 1) || n > text.trim().split('\n').length) return null
  return sentLine(text, first) + n - 1
}
