// What this tab last read of a list, a folder or a widget, so a page opened again shows it at once
// and reads it again behind. It is only ever a first picture: whoever shows it reads again, and
// nothing decides on it (the gateway does). In memory, for one person: a reload, a sign-out or
// another person in the tab empties it, and so does any change made from here
// (composables/useApiClient.ts), so a page never opens on what one has just changed.
//
// Not for secrets, a document opened to be edited (saving over an old copy would undo another's
// work), previews, or the state of a run followed live.
import { ref, watch, type Ref } from 'vue'

/** The least recently used goes first past this many. */
const MOST = 120
/** A reading already on its way is joined within this long (ms): the one the pointer started. */
const JOIN_MS = 4000
/** What was read less than this ago (ms) is not worth reading ahead again. */
const FRESH_MS = 8000

const seen = new Map<string, { value: unknown; at: number }>()
const reading = new Map<string, { run: Promise<unknown>; at: number }>()
/** Raised when everything is forgotten: an answer asked before that is of the world before. */
let world = 0

/** The last value read under `key`, or undefined. In the browser only: the server serves everyone. */
export function lastSeen<T>(key: string): T | undefined {
  const hit = seen.get(key)
  if (!hit) return undefined
  seen.delete(key)
  seen.set(key, hit)
  return hit.value as T
}

export function keepSeen(key: string, value: unknown, now = Date.now()) {
  if (typeof window === 'undefined') return
  seen.delete(key)
  seen.set(key, { value, at: now })
  if (seen.size > MOST) seen.delete(seen.keys().next().value!)
}

/** Reads and remembers; joins the same reading when it has just left. A refusal forgets the value. */
export function readSeen<T>(key: string, read: () => Promise<T>, now = Date.now()): Promise<T> {
  const going = reading.get(key)
  if (going && now - going.at < JOIN_MS) return going.run as Promise<T>
  const mine = world
  const run = read().then(
    (value) => { if (mine === world) keepSeen(key, value); return value },
    (error) => { if (mine === world) seen.delete(key); throw error },
  ).finally(() => { if (reading.get(key)?.run === run) reading.delete(key) })
  if (typeof window !== 'undefined') reading.set(key, { run, at: now })
  return run
}

/** Reads ahead, when a pointer or the focus says where one is about to go. Never an error. */
export function readAhead(key: string, read: () => Promise<unknown>, now = Date.now()) {
  const hit = seen.get(key)
  if (typeof window === 'undefined' || reading.has(key) || (hit && now - hit.at < FRESH_MS)) return
  readSeen(key, read, now).catch(() => { /* the page itself will say it */ })
}

export function forgetSeen() {
  world++
  seen.clear()
  reading.clear()
}

/** A ref that starts from what was last seen under `key` and remembers what it is given next. */
export function seenRef<T>(key: () => string, none: T): Ref<T> {
  const value = ref(lastSeen<T>(key()) ?? none) as Ref<T>
  watch(value, (now) => { if (now !== null && now !== undefined) keepSeen(key(), now) })
  return value
}

// ── which requests change something ──
// A POST that only asks: a preview, a check, a render, what a remote storage holds.
const ASKS = [
  /^\/tasks\/(?:transform-data|stat-report|model-report|profile|preview(?:\/cancel)?|count|cache-status)$/,
  /\/(?:check|preview|plan|render|data|parameters|query|query\/cancel|try|test|comment|ticket|views)$/,
  /^\/flows\/\d+\/presence$/,
  /\/(?:files|topics|sample|tabs|spreadsheets)$/,
  /^\/(?:reports|dashboards)\/preview/,
  /^\/sql-scripts\/run$/,
  /^\/ai\//,
  /^\/auth\//,
]
/** Whether a request may change what the lists show: everything but a reading, unless known to only ask. */
export function changesLists(method: string | undefined, path: string) {
  const verb = (method ?? 'GET').toUpperCase()
  if (verb === 'GET' || verb === 'HEAD' || /^\/flows\/\d+\/presence\//.test(path)) return false
  return verb !== 'POST' || !ASKS.some((ask) => ask.test(path.split('?')[0]))
}
