// The steps beside the one on screen, asked before anyone goes there: only those whose result the
// server has ready (its step cache: one read, nothing to compute), one at a time, once the page and
// the person are at rest. It is the one exception to «no preview is asked ahead». The slot is its
// own: on the person's, the server would knock down what the person asked for.

/** The pointer resting on a node this long is about to click it. */
export const REST_ON_NODE_MS = 120
/** What the person asked for is still coming: look again after this. */
const AGAIN_MS = 250
/** The steps ahead at most: the page remembers 40 previews, and what was seen must stay in there. */
export const MOST_AHEAD = 12

export interface AheadOptions<R> {
  /** the steps worth having, the nearest to the one on screen first */
  near: () => string[]
  /** its result is ready on the server, and this page does not have it */
  lacks: (id: string) => boolean
  /** what its result is of: a step changed meanwhile has another */
  keyOf: (id: string) => string | undefined
  ask: (id: string) => Promise<R>
  /** drops what `ask` has in flight */
  drop: () => void
  /** nothing the person asked for is in flight */
  free: () => boolean
  hidden?: () => boolean
  idle?: (fn: () => void) => () => void
  wait?: (fn: () => void, ms: number) => () => void
}

const whenIdle = (fn: () => void) => {
  if (typeof requestIdleCallback !== 'function') { const t = setTimeout(fn, 60); return () => clearTimeout(t) } // Safari
  const h = requestIdleCallback(fn, { timeout: 1000 })
  return () => cancelIdleCallback(h)
}
const after = (fn: () => void, ms: number) => { const t = setTimeout(fn, ms); return () => clearTimeout(t) }

export function createPreviewAhead<R>({ near, lacks, keyOf, ask, drop, free, hidden = () => document.hidden, idle = whenIdle, wait = after }: AheadOptions<R>) {
  let going: { id: string; key: string | undefined; answer: Promise<R> } | null = null
  let next: (() => void) | null = null // cancels what is to start
  let rest: (() => void) | null = null
  const refused = new Set<string>()

  function hold() {
    next?.()
    next = null
  }
  function get(id: string) {
    const mine = { id, key: keyOf(id), answer: ask(id) }
    going = mine
    mine.answer.catch(() => { if (going === mine) refused.add(id) }).finally(() => {
      if (going !== mine) return
      going = null
      start()
    })
  }
  function look() {
    next = null
    if (going || hidden()) return
    if (!free()) { next = wait(look, AGAIN_MS); return }
    const id = near().slice(0, MOST_AHEAD).find((n) => !refused.has(n) && lacks(n))
    if (id) get(id)
  }
  /** The person has what was asked for: the steps around it may come. */
  function start() {
    hold()
    next = idle(look)
  }
  /** The person has done something: nothing more is asked ahead. The answer coming for `but` stays, it is what is wanted. */
  function stop(but?: string) {
    hold()
    rest?.()
    rest = null
    if (!going || going.id === but) return
    going = null
    drop()
  }
  return {
    start,
    stop,
    /** The answer already on its way for this step. */
    coming: (id: string): Promise<R> | null => (going?.id === id && going.key === keyOf(id) ? going.answer : null),
    /** The pointer has come on a node, or left it (null). */
    over(id: string | null) {
      rest?.()
      rest = null
      if (!id || hidden() || !lacks(id) || going?.id === id) return
      rest = wait(() => {
        rest = null
        if (hidden() || !free() || !lacks(id) || refused.has(id)) return
        stop()
        get(id)
      }, REST_ON_NODE_MS)
    },
    /** The flow has changed: what was refused may be asked again. */
    changed() {
      stop()
      refused.clear()
    },
  }
}
