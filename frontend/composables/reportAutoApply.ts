// The parameters answer by themselves, on a dashboard and on a report: a value complete (chosen in a list,
// a yes or no, a whole date, a list of several closed) is applied with no button; text and numbers wait for
// Enter, the form's own submit. A screen slow to read keeps the button instead, for as long as it is open.
// What is chosen in a row is one step for Back.

export type ParamControl = 'multi' | 'choice' | 'boolean' | 'date' | 'number' | 'text'

/** A read longer than this, and not from the cache, and the dashboard waits for «Apply». */
export const SLOW_DASHBOARD_MS = 3000
/** A render longer than this, and the report waits for «View report». */
export const SLOW_REPORT_MS = 2000
/** A choice after another within this long amends the same step of the history. */
export const AMEND_MS = 3000
const PICK_MS = 250
// a date from the calendar, or one left after typing (the bar holds it while it is typed)
const DATE_MS = 700

/** How long to wait before applying this value, or null when it is not one to apply by itself. */
export function applyAfter(control: ParamControl, value: unknown): number | null {
  if (control === 'choice' || control === 'boolean' || control === 'multi') return PICK_MS
  if (control !== 'date') return null
  // a year half typed reads «0002»
  return value === '' || Number(String(value).slice(0, 4)) >= 1900 ? DATE_MS : null
}

type Values = Record<string, string | string[]>
const sameAs = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)

/** What goes by itself: the values on screen with the fields chosen, never a text still being written. */
export function valuesToApply(chosen: Values, form: Values, names: string[]): Values {
  const out = { ...chosen }
  for (const name of names) if (name in form) out[name] = form[name]!
  return out
}

/** The form once the values on screen moved from `was` to `now`: what was written and not applied yet
 *  stays, unless it is that very field which moved. */
export function formAfter(form: Values, was: Values, now: Values): Values {
  const out = { ...now }
  for (const name of Object.keys(now)) {
    if (name in form && name in was && !sameAs(form[name], was[name]) && sameAs(now[name], was[name])) out[name] = form[name]!
  }
  return out
}

export interface AutoApplyOptions {
  /** what must have answered first: the choices that follow a value */
  ready: () => Promise<unknown>
  /** puts the fields' values to work; `amend`: they may correct the step just taken. False when it
   *  did nothing; a promise is waited for, so that the fields stay «on their way» until the request */
  apply: (amend: boolean, names: string[]) => boolean | Promise<unknown>
  /** the fields whose values are on their way to be applied */
  pending: (names: string[]) => void
  now?: () => number
  later?: (run: () => void, ms: number) => unknown
  forget?: (timer: any) => void
}

export function createAutoApply(o: AutoApplyOptions) {
  const now = o.now ?? Date.now
  const later = o.later ?? ((run: () => void, ms: number) => setTimeout(run, ms))
  const forget = o.forget ?? ((timer: any) => clearTimeout(timer))
  const names = new Set<string>()
  let timer: unknown = null
  let turn = 0
  let applied = -Infinity

  function cancel() {
    turn++
    if (timer !== null) forget(timer)
    timer = null
    if (!names.size) return
    names.clear()
    o.pending([])
  }
  return {
    commit(name: string, wait: number) {
      names.add(name)
      o.pending([...names])
      if (timer !== null) forget(timer)
      const mine = ++turn
      timer = later(async () => {
        timer = null
        await o.ready()
        if (mine !== turn) return // another value since: its turn applies both
        const done = o.apply(now() - applied < AMEND_MS, [...names])
        if (done) {
          applied = now()
          try { await done } catch { /* the navigation says its own failures */ }
          if (mine !== turn) return
        }
        names.clear()
        o.pending([])
      }, wait)
    },
    cancel,
    /** a field whose value is being written again: what waited for it waits no more */
    hold(name: string) {
      if (!names.delete(name)) return
      if (!names.size) {
        turn++
        if (timer !== null) forget(timer)
        timer = null
      }
      o.pending([...names])
    },
  }
}
