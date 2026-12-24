// What the Viewer has already read: the rows of the combinations of filters, fields and order
// seen a moment ago, their count and their columns' profile. Taking a filter off again shows what
// was there before it, at once and without asking the engine. It lives as long as the page (so
// never longer than the person's session), it is not kept past ten minutes, and rows shown from
// here say how old they are. A key names the datasource's snapshot: refreshed, it has another.
import type { PreviewResult, ProfileResult } from '~/composables/useApi'

export const SEEN_FOR_MS = 10 * 60_000
export const SEEN_ANSWERS = 40
/** Cells in all: forty tables of twenty columns, or a couple of very wide ones. */
export const SEEN_CELLS = 400_000

export interface SeenAnswer { result: PreviewResult; at: number }
export interface SeenFacts { count?: { rows: number; over: boolean }; profile?: ProfileResult; profiled?: string[] }

export function createViewerMemory(now: () => number = Date.now) {
  // the least recently shown first
  const answers = new Map<string, SeenAnswer & { cells: number }>()
  const known = new Map<string, SeenFacts & { at: number }>()
  let cells = 0
  const drop = (key: string) => {
    cells -= answers.get(key)?.cells ?? 0
    answers.delete(key)
  }
  const old = (at: number) => now() - at > SEEN_FOR_MS

  /** The answer seen for this key, when it is recent and holds the columns wanted (null: whatever it holds). */
  function answer(key: string, columns: string[] | null = null): SeenAnswer | undefined {
    const seen = answers.get(key)
    if (!seen) return undefined
    if (old(seen.at)) { drop(key); return undefined }
    if (columns) {
      const has = new Set(seen.result.columns.map((c) => c.name))
      if (!columns.every((c) => has.has(c))) return undefined
    }
    answers.delete(key)
    answers.set(key, seen)
    return seen
  }
  function keep(key: string, result: PreviewResult) {
    drop(key)
    const size = Math.max(1, result.rows.length) * Math.max(1, result.columns.length)
    if (size > SEEN_CELLS) return
    answers.set(key, { result, at: now(), cells: size })
    cells += size
    while (answers.size > SEEN_ANSWERS || cells > SEEN_CELLS) drop(answers.keys().next().value as string)
  }
  /** What is known of the rows of a key besides the ones shown: how many there are, their columns' profile. */
  function facts(key: string): SeenFacts | undefined {
    const f = known.get(key)
    if (f && old(f.at)) { known.delete(key); return undefined }
    return f
  }
  function learn(key: string, part: SeenFacts) {
    const before = facts(key)
    known.delete(key)
    known.set(key, { at: now(), ...before, ...part })
    while (known.size > SEEN_ANSWERS) known.delete(known.keys().next().value as string)
  }
  /** Asked again on purpose: nothing seen before of these rows, in whatever order, stands for the new answer. */
  function forget(start: string) {
    for (const key of [...answers.keys()]) if (key.startsWith(start)) drop(key)
    known.delete(start)
  }
  function clear() { answers.clear(); known.clear(); cells = 0 }
  return { answer, keep, facts, learn, forget, clear }
}
