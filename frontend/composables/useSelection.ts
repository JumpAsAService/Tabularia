// Several rows of a list picked together (Explore: components/ProjectBrowser.vue). The rules need
// no browser: a box pressed turns its row on or off, and with Shift every row between the last box
// pressed and this one takes the state this one takes.
import { computed, shallowRef } from 'vue'

export interface Picked {
  keys: ReadonlySet<string>
  /** the last box pressed: where a range starts */
  from: string | null
}
export const NONE_PICKED: Picked = { keys: new Set(), from: null }

export function pickNext(p: Picked, key: string, order: readonly string[], range = false): Picked {
  const on = !p.keys.has(key)
  const a = range && p.from != null ? order.indexOf(p.from) : -1
  const z = order.indexOf(key)
  const some = a < 0 || z < 0 ? [key] : order.slice(Math.min(a, z), Math.max(a, z) + 1)
  const keys = new Set(p.keys)
  for (const k of some) on ? keys.add(k) : keys.delete(k)
  return keys.size ? { keys, from: key } : NONE_PICKED
}

/** The rows that are no longer there (moved, deleted, gone from a list read again) are let go. */
export function keepPicked(p: Picked, there: ReadonlySet<string>): Picked {
  const keys = new Set([...p.keys].filter((k) => there.has(k)))
  if (keys.size === p.keys.size) return p
  return keys.size ? { keys, from: p.from != null && there.has(p.from) ? p.from : null } : NONE_PICKED
}

/** `order`: the keys that can be picked, as they stand on the page. */
export function useSelection(order: () => string[]) {
  const picked = shallowRef<Picked>(NONE_PICKED)
  return {
    keys: computed(() => picked.value.keys),
    size: computed(() => picked.value.keys.size),
    has: (key: string) => picked.value.keys.has(key),
    /** Returns the keys that changed, in the order the hand went over them. */
    pick(key: string, range = false): string[] {
      const was = picked.value
      const list = order()
      picked.value = pickNext(was, key, list, range)
      const changed = list.filter((k) => picked.value.keys.has(k) !== was.keys.has(k))
      return was.from != null && list.indexOf(was.from) > list.indexOf(key) ? changed.reverse() : changed
    },
    keep(there: ReadonlySet<string>) { picked.value = keepPicked(picked.value, there) },
    clear() { picked.value = NONE_PICKED },
  }
}
