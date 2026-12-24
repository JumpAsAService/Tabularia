// Global toasts: notifications at the bottom right, on which one can act («Undo», «Open»).
// State shared through useState (one queue for the app); the rendering, and what holds their
// time still, is in components/ui/ToastHost.vue (app.vue).
import { countdown, overflowing, pause, remaining, resume, type Countdown } from '~/composables/toastClock'

export type ToastKind = 'success' | 'error' | 'warning' | 'info'

export interface ToastAction {
  label: string
  run: () => void
  /** the toast stays: its own owner says when it goes (and what it says next) */
  keep?: boolean
  /** the key chord that does the same, shown beside the label: 'mod+z' */
  keys?: string
}

export interface ToastOptions {
  /** a toast that speaks for a recurring situation: a new one with the same key replaces it */
  key?: string
  ttlMs?: number
  action?: ToastAction
  /** a second thing to do, beside the first («Undo all») */
  also?: ToastAction
  /** told once, when the toast goes: by its action, by hand, or by itself */
  onClose?: (why: ToastEnd) => void
}
export type ToastEnd = 'action' | 'closed' | 'timeout'

export interface Toast {
  id: number
  kind: ToastKind
  message: string
  key?: string
  actionLabel?: string
  actionKeys?: string
  actionKeeps?: boolean
  alsoLabel?: string
  /** how long it stays, in ms; 0 = until it is closed */
  ttl: number
  /** raised when it is replaced: its time starts again */
  seq: number
}

let nextId = 1
// functions and timers live beside the state, in the browser only: the state is serialized
const extras = new Map<number, { run?: () => void; also?: ToastAction; onClose?: (why: ToastEnd) => void }>()
const clocks = new Map<number, Countdown>()
const timers = new Map<number, ReturnType<typeof setTimeout>>()
const holds = new Set<string>()
const ends = new Map<number, (why: ToastEnd) => void>()

let live: { toasts: Toast[]; said: string } | null = null

/** Another person, or nobody: what was said to the one before goes, and nothing of it is run. */
export function resetToasts() {
  for (const t of timers.values()) clearTimeout(t)
  for (const m of [timers, clocks, extras, ends]) m.clear()
  if (live) { live.toasts = []; live.said = '' }
}

/** What is left of a toast's time, in ms. */
export const toastLeft = (id: number) => {
  const c = clocks.get(id)
  return c ? remaining(c, Date.now()) : 0
}

export function useToast() {
  const toasts = useState<Toast[]>('toasts', () => [])
  const held = useState<boolean>('toasts-held', () => false)

  function stop(id: number) {
    clearTimeout(timers.get(id))
    timers.delete(id)
  }
  function run(id: number) {
    stop(id)
    const c = clocks.get(id)
    if (!c || holds.size) return
    const going = resume(c, Date.now())
    clocks.set(id, going)
    timers.set(id, setTimeout(() => ends.get(id)?.('timeout'), remaining(going, Date.now())))
  }

  function dismiss(id: number, why: ToastEnd = 'closed') {
    const x = extras.get(id)
    toasts.value = toasts.value.filter((t) => t.id !== id)
    stop(id)
    clocks.delete(id)
    extras.delete(id)
    ends.delete(id)
    x?.onClose?.(why)
  }

  /** The toast's own action: done once, and the toast goes (unless its owner keeps it). */
  function act(id: number, second = false) {
    const x = extras.get(id)
    const fn = second ? x?.also?.run : x?.run
    const keeps = second ? x?.also?.keep : toasts.value.find((t) => t.id === id)?.actionKeeps
    if (!keeps) dismiss(id, 'action')
    fn?.()
  }

  /** Holds every toast's time still while there is a reason to (a pointer on them, the focus, a hidden tab). */
  function hold(reason: string, on: boolean) {
    if (on === holds.has(reason)) return
    if (on) holds.add(reason)
    else holds.delete(reason)
    held.value = holds.size > 0
    for (const [id, c] of clocks) {
      if (holds.size) { stop(id); clocks.set(id, pause(c, Date.now())) } else run(id)
    }
  }

  function show(kind: ToastKind, message: string, o: ToastOptions = {}): number {
    // the same error twice is one error
    const key = o.key ?? (kind === 'error' ? `error ${message}` : undefined)
    const same = key ? toasts.value.find((t) => t.key === key) : undefined
    const id = same?.id ?? nextId++
    // an error stays until it is closed: it must be read, not glimpsed
    const ttl = o.ttlMs ?? (kind === 'error' ? 0 : o.action ? 6000 : kind === 'warning' ? 5000 : 3500)
    const toast: Toast = {
      id, kind, message, key, ttl, seq: (same?.seq ?? 0) + 1,
      actionLabel: o.action?.label, actionKeys: o.action?.keys, actionKeeps: o.action?.keep,
      alsoLabel: o.also?.label,
    }
    toasts.value = same ? toasts.value.map((t) => (t.id === id ? toast : t)) : [...toasts.value, toast]
    if (!import.meta.client) return id
    extras.set(id, { run: o.action?.run, also: o.also, onClose: o.onClose })
    ends.set(id, (why) => dismiss(id, why))
    stop(id)
    if (ttl) { clocks.set(id, countdown(ttl)); run(id) } else clocks.delete(id)
    const old = overflowing(toasts.value)
    if (old) dismiss(old.id, 'timeout')
    return id
  }

  // words for the screen reader alone, where what happened is already on the page
  const said = useState<string>('toasts-said', () => '')
  if (import.meta.client) live = { get toasts() { return toasts.value }, set toasts(v) { toasts.value = v }, get said() { return said.value }, set said(v) { said.value = v } }
  const say = (message: string) => { said.value = message }

  return {
    toasts,
    said,
    say,
    held,
    show,
    act,
    hold,
    dismiss,
    success: (message: string, o?: ToastOptions) => show('success', message, o),
    error: (message: string, o?: ToastOptions) => show('error', message, o),
    // warnings: something to know, not to fix
    warning: (message: string, key?: string) => show('warning', message, { key }),
    info: (message: string, o?: ToastOptions) => show('info', message, o),
  }
}
