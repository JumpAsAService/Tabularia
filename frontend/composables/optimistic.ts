// Renames and moves show at the click, not at the server's answer. What is on its way is laid
// over the lists as they are (the lists keep what the server said), so a refusal needs no undoing:
// the change is taken off, and the row is where it was. Changes to one object are sent in order.
import { reactive } from 'vue'

export interface Change {
  name?: string
  /** moved: no longer in this folder */
  leftFolder?: number | null
}

const pending = reactive(new Map<string, Change[]>())
const tails = new Map<string, Promise<unknown>>()

/** What is on its way for an object (`kind-id`), the later over the earlier. */
export function changeOf(key: string): Change | null {
  const list = pending.get(key)
  return list?.length ? Object.assign({}, ...list) : null
}

/** The rows of a folder as they will be: the moved ones gone, the renamed ones under their new
 *  name and back in their alphabetical place among their kind (folders keep theirs). */
export function withChanges<R extends { kind: string; id: number; name: string }>(rows: R[], folder: number | null): R[] {
  let renamed = false
  const out: R[] = []
  for (const r of rows) {
    const c = changeOf(`${r.kind}-${r.id}`)
    if (c && c.leftFolder === folder && c.leftFolder !== undefined) continue
    if (c?.name !== undefined && c.name !== r.name) {
      renamed = true
      out.push({ ...r, name: c.name })
    } else out.push(r)
  }
  if (!renamed) return out
  for (let from = 0, to = 0; from < out.length; from = to) {
    while (to < out.length && out[to].kind === out[from].kind) to++
    if (out[from].kind !== 'folder') out.splice(from, to - from, ...out.slice(from, to).sort((a, b) => a.name.localeCompare(b.name)))
  }
  return out
}

export type Outcome = { ok: true } | { ok: false; error: unknown }

/**
 * Shows `change` now and sends it. `done` writes the accepted change into the lists, `refusing`
 * runs just before a refused one is taken off (to remember where the rows are).
 */
export function optimistic(key: string, change: Change, how: { send: () => Promise<unknown>; done?: () => void; refusing?: () => void }): Promise<Outcome> {
  pending.set(key, [...(pending.get(key) ?? []), change])
  const own = pending.get(key)!.at(-1)!
  const run = (tails.get(key) ?? Promise.resolve()).then(how.send).then(
    (): Outcome => { how.done?.(); return { ok: true } },
    (error): Outcome => { how.refusing?.(); return { ok: false, error } },
  ).finally(() => {
    const left = (pending.get(key) ?? []).filter((c) => c !== own)
    if (left.length) pending.set(key, left)
    else pending.delete(key)
    if (tails.get(key) === run) tails.delete(key)
  })
  tails.set(key, run)
  return run
}

const SHAKE_PX = [0, -6, 5, -3, 2, 0]

/** «No»: a refused row shakes and turns red for a moment where it stands. Not with reduced motion. */
export function shakeNo(el: HTMLElement | null) {
  if (!el || window.matchMedia('(prefers-reduced-motion: reduce)').matches) return
  el.animate(SHAKE_PX.map((x) => ({ transform: `translateX(${x}px)` })), { duration: 240, easing: 'ease-out' })
  const red = 'color-mix(in srgb, var(--danger) 24%, var(--panel))'
  // a table row's colour is its cells'
  for (const c of el.tagName === 'TR' ? Array.from(el.children) : [el]) c.animate([{ backgroundColor: red }, { backgroundColor: red, offset: 0.4 }, {}], { duration: 600, easing: 'ease-out' })
}

export const refusedStatus = (e: unknown): number | undefined =>
  (e as { response?: { status?: number }; statusCode?: number } | null)?.response?.status ?? (e as { statusCode?: number } | null)?.statusCode
