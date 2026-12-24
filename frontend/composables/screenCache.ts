// A dashboard or a report opened again: what this tab had on screen last shows at once, said to be from
// before, while it is read again behind (pages/dashboard.vue, pages/report.vue). Only ever a first
// picture, and only for the values in the address. Few and short lived, as they hold numbers; kept in one
// entry of lastSeen, so a sign-out, another person, another language or a change made from here drops all.
import { keepSeen, lastSeen } from '~/composables/lastSeen'

export const SCREENS_KEPT = 8
export const SCREEN_MS = 10 * 60_000

type Screens = Map<string, { at: number; value: unknown }>
const STORE = 'screens'

function screens(): Screens {
  let held = lastSeen<Screens>(STORE)
  if (!held) keepSeen(STORE, (held = new Map()))
  return held
}

/** One object at one address: the same values in another order are the same screen. */
export function screenKey(kind: 'dashboard' | 'report', id: number, query: Record<string, unknown>): string {
  const values = Object.keys(query).filter((k) => k !== 'id').sort()
    .map((k) => [k, Array.isArray(query[k]) ? query[k] : [query[k]]])
  return `${kind}:${id}:${JSON.stringify(values)}`
}

export function keepScreen(key: string, value: unknown, now = Date.now()) {
  const held = screens()
  held.delete(key)
  held.set(key, { at: now, value })
  while (held.size > SCREENS_KEPT) held.delete(held.keys().next().value!)
}

export function keptScreen<T>(key: string, now = Date.now()): T | undefined {
  const held = screens()
  const hit = held.get(key)
  if (hit && now - hit.at > SCREEN_MS) held.delete(key)
  return hit && now - hit.at <= SCREEN_MS ? (hit.value as T) : undefined
}

/** Every screen of an object that is gone, or no longer for this person. */
export function dropScreens(kind: 'dashboard' | 'report', id: number) {
  const held = screens()
  for (const key of [...held.keys()]) if (key.startsWith(`${kind}:${id}:`)) held.delete(key)
}

/** «10:42» for today, the day too for another one. */
export function clockOf(iso: string | null | undefined, locale: string, now = new Date()): string {
  const at = iso ? new Date(iso) : null
  if (!at || Number.isNaN(at.getTime())) return ''
  const today = at.toDateString() === now.toDateString()
  return new Intl.DateTimeFormat(locale, { hour: '2-digit', minute: '2-digit', ...(today ? {} : { day: 'numeric', month: 'short' }) }).format(at)
}
