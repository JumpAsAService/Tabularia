// Which nodes are at work now: the one whose preview is being computed, and whatever else the editor
// says so of. One sign for all of them (components/nodes/NodeWork.vue), told apart from the steps'
// data on purpose: a map of its own, so a node that starts or ends redraws itself and no other.
import { shallowReactive, type InjectionKey } from 'vue'

/** An answer that comes before this shows no sign: it would only flash. */
export const NODE_WORK_AFTER_MS = 300
/** From here on the seconds are told, with the way out. */
export const NODE_WORK_SLOW_MS = 2000
/** The arc closes into a whole border and goes: over what the node has just been given, never before it. */
export const NODE_WORK_DONE_MS = 260

export interface NodeWorking {
  /** when it started, on the page's clock (performance.now) */
  since: number
  /** the way out, when there is one */
  cancel?: () => void
  done?: boolean
  /** its rows could not be computed: why, and the request they were the answer to */
  failed?: string
  of?: string
}
export const NODE_WORK_KEY = 'nodeWork' as unknown as InjectionKey<ReadonlyMap<string, NodeWorking>>

export function createNodeWork(after: (fn: () => void, ms: number) => unknown = setTimeout) {
  const at = shallowReactive(new Map<string, NodeWorking>())
  return {
    at: at as ReadonlyMap<string, NodeWorking>,
    start(id: string, since: number, cancel?: () => void) { at.set(id, { since, cancel }) },
    /** `done`: the node has what it was waiting for. Otherwise it stopped, and the sign just goes. */
    end(id: string, done: boolean) {
      const was = at.get(id)
      if (!was || was.done) return
      if (!done) { at.delete(id); return }
      const closing: NodeWorking = { since: was.since, done: true }
      at.set(id, closing)
      after(() => { if (at.get(id) === closing) at.delete(id) }, NODE_WORK_DONE_MS)
    },
    /** It stopped on an error: the node says so until it is computed again, or is no longer the same step (`keep`). */
    fail(id: string, why: string, of: string | undefined) { at.set(id, { since: 0, failed: why, of }) },
    keep(same: (id: string, of: string | undefined) => boolean) {
      for (const [id, w] of [...at]) if (w.failed !== undefined && !same(id, w.of)) at.delete(id)
    },
  }
}

/** Whole seconds since `since`, and how long until the next one. */
export function secondsSince(since: number, now: number): { seconds: number; next: number } {
  const gone = Math.max(0, now - since)
  const seconds = Math.floor(gone / 1000)
  return { seconds, next: (seconds + 1) * 1000 - gone }
}
