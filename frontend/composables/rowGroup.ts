// What is done to several rows of Explore at once (composables/useRowGroup.ts): the parts that
// need no browser, kept here so they are tested (tests/row-group.test.mjs).

/** How many requests of one group are on their way together. */
export const AT_ONCE = 4

/** Lets `most` jobs run together; the others wait for their turn, in order. `rush` ends the waiting:
 *  every one starts now (the page is going, and a later turn would never come). */
export function takeTurns(most = AT_ONCE) {
  let going = 0
  const waiting: (() => void)[] = []
  async function turn<T>(job: () => Promise<T>): Promise<T> {
    if (going >= most) await new Promise<void>((go) => waiting.push(go))
    else going++
    try {
      return await job()
    } finally {
      const next = waiting.shift()
      if (next) next() // its place goes straight to the next one
      else going--
    }
  }
  turn.rush = () => {
    going += waiting.length
    for (const go of waiting.splice(0)) go()
  }
  return turn
}

/**
 * The notices of what was moved, and what each «Undo» may still take back: a row that has been moved
 * again is no longer an older notice's to touch, and a notice left with none goes (`drop`).
 */
export function createMoveLog(drop: (notice: number) => void) {
  const said = new Map<number, Set<string>>()
  return {
    /** These rows have been moved: `say` shows the notice (0: there is none), whose «Undo» asks the set what is still its own. */
    moved(keys: readonly string[], say: (own: ReadonlySet<string>) => number) {
      for (const [notice, own] of [...said]) {
        const had = own.size
        for (const k of keys) own.delete(k)
        if (had && !own.size) { said.delete(notice); drop(notice) }
      }
      const own = new Set(keys)
      const notice = say(own)
      if (notice) said.set(notice, own)
    },
    /** The notice is gone. */
    forget(notice: number) { said.delete(notice) },
    size: () => said.size,
  }
}

/** The answers of a group land together: each waits until the last one is in. */
export function together(count: number) {
  let left = count
  let open!: () => void
  const all = new Promise<void>((done) => { open = done })
  return async function land<T>(job: () => Promise<T>): Promise<T> {
    const mine = await job().then((value) => ({ ok: true as const, value }), (error: unknown) => ({ ok: false as const, error }))
    if (--left <= 0) open()
    await all
    if (!mine.ok) throw mine.error
    return mine.value
  }
}

/** Who was refused, under the reason they share. */
export function byReason(refused: readonly { name: string; why: string }[]): { why: string; names: string[] }[] {
  const out = new Map<string, string[]>()
  for (const r of refused) out.set(r.why, [...(out.get(r.why) ?? []), r.name])
  return [...out].map(([why, names]) => ({ why, names }))
}

const LAST = ['datasource', 'connection', 'folder']
/** The order a group is deleted in: what reads a datasource before it, then its connection, folders last. */
export function deleteWaves<T extends { kind: string }>(rows: readonly T[]): T[][] {
  return [rows.filter((r) => !LAST.includes(r.kind)), ...LAST.map((k) => rows.filter((r) => r.kind === k))].filter((w) => w.length)
}

/** The row that takes the place of a group that leaves: the first one after its first, or the last one left. */
export function rowAfter(order: readonly string[], leaving: ReadonlySet<string>): string | null {
  const at = order.findIndex((k) => leaving.has(k))
  if (at < 0) return null
  return order.slice(at).find((k) => !leaving.has(k)) ?? order.slice(0, at).at(-1) ?? null
}
