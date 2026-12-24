// The files on their way into the canvas, each on the source it is for (components/nodes/NodeFile.vue):
// waiting its turn, leaving, being read by the server, there, or refused with the reason.
//
// A source made by dropping a file is `unborn` until the server has the file: it is seen, it can be
// moved, and what is saved (and the history) does not hold it yet. So a drop is ONE step with its data,
// and one that is stopped or refused leaves nothing behind.
import { shallowReactive, type InjectionKey } from 'vue'

export interface FileLoad {
  name: string
  size: number
  phase: 'waiting' | 'sending' | 'reading' | 'done' | 'failed'
  /** how much has left, 0 to 1 */
  sent: number
  since: number
  /** why it was refused */
  why?: string
  /** the ways out: stop it (or take the refusal away), try again */
  stop?: () => void
  again?: () => void
}
export type FileLoads = ReadonlyMap<string, FileLoad>
export const FILE_LOADS_KEY = 'fileLoads' as unknown as InjectionKey<FileLoads>

/** What says that a file is there goes over the node's new content, then leaves. */
export const FILE_DONE_MS = 620

interface Options {
  /** an unborn source whose file is not coming any more */
  remove: (id: string) => void
  now?: () => number
  after?: (fn: () => void, ms: number) => unknown
}

export function createFileLoads({ remove, now = () => performance.now(), after = setTimeout }: Options) {
  const at = shallowReactive(new Map<string, FileLoad>())
  const unborn = shallowReactive(new Set<string>())
  const going = new Map<string, AbortController>()

  /** The file's sign goes, its sending with it, and the source that was only waiting for it. */
  function forget(id: string) {
    going.get(id)?.abort()
    going.delete(id)
    at.delete(id)
    if (unborn.delete(id)) remove(id)
  }
  function set(id: string, was: Partial<FileLoad>) {
    const old = at.get(id)
    if (old) at.set(id, { ...old, ...was })
  }

  return {
    at: at as FileLoads,
    unborn: unborn as ReadonlySet<string>,
    /** A source made for this file, which has others before it. */
    wait(id: string, file: { name: string; size: number }) {
      unborn.add(id)
      at.set(id, { name: file.name, size: file.size, phase: 'waiting', sent: 0, since: now(), stop: () => forget(id) })
    },
    /** It leaves now. Another file already on its way to this source is stopped. */
    send(id: string, file: { name: string; size: number }, again: () => void) {
      going.get(id)?.abort()
      const ctl = new AbortController()
      going.set(id, ctl)
      at.set(id, { name: file.name, size: file.size, phase: 'sending', sent: 0, since: now(), stop: () => forget(id), again })
      return {
        signal: ctl.signal,
        sent: (share: number) => {
          if (going.get(id) !== ctl) return
          set(id, share < 1 ? { sent: share } : { sent: 1, phase: 'reading', since: now() })
        },
      }
    },
    /** The server has it: the source is one of the flow from here on, and what is left cannot be called off. */
    taken(id: string) {
      going.delete(id)
      unborn.delete(id)
      set(id, { sent: 1, phase: 'reading', stop: undefined })
    },
    done(id: string) {
      if (!at.has(id)) return
      set(id, { sent: 1, phase: 'done', stop: undefined, again: undefined })
      const closing = at.get(id)
      after(() => { if (at.get(id) === closing) at.delete(id) }, FILE_DONE_MS)
    },
    fail(id: string, why: string) {
      going.delete(id)
      set(id, { phase: 'failed', why, stop: () => forget(id) })
    },
    forget,
    /** What was let go last is called off, whole. */
    forgetUnborn() {
      for (const id of [...unborn]) forget(id)
    },
    /** The canvas has changed: what was coming for a node that is no longer there stops. */
    keep(there: (id: string) => boolean) {
      for (const id of [...at.keys()]) if (!there(id)) { unborn.delete(id); forget(id) }
    },
    /** The files that are no part of the flow yet, by name: on their way, and refused (their source was made for them). */
    missing(): { coming: string[]; refused: string[] } {
      const all = [...at]
      return {
        coming: all.filter(([, l]) => l.stop && l.phase !== 'failed').map(([, l]) => l.name),
        refused: all.filter(([id, l]) => l.phase === 'failed' && unborn.has(id)).map(([, l]) => l.name),
      }
    },
    /** The server has this one, and is still making the table of it: there is nothing to read yet. */
    converting(id: string): boolean {
      const l = at.get(id)
      return l?.phase === 'reading' && !l.stop
    },
    /** Something is still coming. */
    busy: () => [...at.values()].some((l) => l.phase === 'waiting' || l.phase === 'sending' || l.phase === 'reading'),
    /** The editor closes. */
    dispose() {
      for (const ctl of going.values()) ctl.abort()
      going.clear()
    },
  }
}
