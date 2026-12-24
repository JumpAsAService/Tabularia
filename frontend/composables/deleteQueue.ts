// Deletions that wait a moment before they are sent, so that they can be taken back
// (composables/pendingDelete.ts). Plain bookkeeping: what is hidden meanwhile, the order they are
// undone in, what happens when the server says no.

export interface Deletion {
  /** `kind-id`: what the lists leave out while it waits */
  key: string
  kind?: string
  id?: number
  name: string
  /** the request itself; `leaving`: the page may be gone before the answer */
  send: (leaving: boolean) => Promise<unknown>
  /** the object is back on the list: taken back, or `refused` by the server */
  back?: (refused?: boolean) => void
  /** the server has deleted it */
  done?: () => void
}

export interface QueueHooks {
  hide: (key: string) => void
  show: (key: string) => void
  /** deleted for good: the lists may forget the key once their old answers are out of the way */
  settled: (key: string) => void
  /** what is waiting changed: say it, or take the notice away when nothing is */
  notice: (waiting: readonly Deletion[]) => void
  refused: (d: Deletion, error: unknown) => void
  /** the refusal only says the object is not there any more: someone else deleted it */
  gone?: (error: unknown) => boolean
}

export function createDeleteQueue(h: QueueHooks) {
  let waiting: Deletion[] = []
  const sending = new Set<Promise<void>>()

  async function send(d: Deletion, leaving: boolean) {
    try {
      await d.send(leaving)
      h.settled(d.key)
      d.done?.()
    } catch (e) {
      if (h.gone?.(e)) { h.settled(d.key); d.done?.(); return }
      h.show(d.key)
      d.back?.(true)
      h.refused(d, e)
    }
  }
  function putBack(d: Deletion) {
    h.show(d.key)
    d.back?.()
  }

  return {
    waiting: (): readonly Deletion[] => waiting,
    has: (key: string) => waiting.some((d) => d.key === key),
    add(d: Deletion) {
      if (waiting.some((x) => x.key === d.key)) return
      waiting = [...waiting, d]
      h.hide(d.key)
      h.notice(waiting)
    },
    /** Takes back the last one, as an editor's undo does. */
    undo(): Deletion | null {
      const d = waiting[waiting.length - 1]
      if (!d) return null
      waiting = waiting.slice(0, -1)
      putBack(d)
      h.notice(waiting)
      return d
    },
    /** Takes back the ones `which` picks, or all of them; the last deleted comes back first. */
    takeBack(which: (d: Deletion) => boolean = () => true): Deletion[] {
      const back = waiting.filter(which).reverse()
      if (!back.length) return back
      waiting = waiting.filter((d) => !back.includes(d))
      for (const d of back) putBack(d)
      h.notice(waiting)
      return back
    },
    /** Sends what is waiting, or those `only` picks; resolves once the server has answered for all. */
    flush(leaving = false, only: (d: Deletion) => boolean = () => true): Promise<unknown> {
      const now = waiting.filter(only)
      if (!now.length) return Promise.all(sending)
      waiting = waiting.filter((d) => !now.includes(d))
      h.notice(waiting)
      for (const d of now) {
        const run = send(d, leaving).finally(() => sending.delete(run))
        sending.add(run)
      }
      return Promise.all(sending)
    },
    /** Another person in this tab: what was waiting is not theirs to send or to see. */
    drop() {
      for (const d of waiting) h.show(d.key)
      waiting = []
      h.notice(waiting)
    },
  }
}
