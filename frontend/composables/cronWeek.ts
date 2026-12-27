// A cron expression as a week: seven days (0 = Monday, as the server's load has them) by
// twenty-four hours, for the drawing under the expression (components/ui/WeekStrip.vue).
//
// The server reads far more than this (gateway-go/internal/cron): here only the plain forms are
// read, five fields with numbers, lists, ranges and steps, and every day of the month. For all the
// rest, and whenever in doubt, there is no week (null): the expression and its sentence remain. The
// answers of the server's own cases hold this one to it (tests/cron-week.test.mjs).
import type { ScheduleLoad } from '~/composables/useApi'

export interface CronWeek {
  minutes: number[]
  hours: number[]
  /** 0 = Monday … 6 = Sunday */
  days: number[]
}

export const EVERY_DAY = [0, 1, 2, 3, 4, 5, 6]
/** The minutes the hand moves by. */
export const QUARTER = 15
const LAST = 24 * 60 - QUARTER

/** One field: `*`, `5`, `1-5`, with a `/2` on what has a beginning and an end, in a list. */
function fieldValues(field: string, high: number, weekday = false): number[] | null {
  const found = new Set<number>()
  for (const piece of field.split(',')) {
    const m = /^(?:\*|(\d{1,2})(?:-(\d{1,2}))?)(?:\/(\d{1,2}))?$/.exec(piece)
    if (!m) return null
    const star = m[1] === undefined, step = Number(m[3] ?? 1)
    if (!step || (m[3] !== undefined && !star && m[2] === undefined)) return null
    const from = star ? 0 : Number(m[1]), to = star ? high : Number(m[2] ?? m[1])
    if (to > (weekday ? 7 : high) || from > to) return null
    // «5-5» is every value for the server, and it takes a 7 for a 0 before it counts the steps
    if (m[2] !== undefined && from === to) return null
    if (weekday && to === 7 && step > 1) return null
    for (let v = from; v <= to; v += step) found.add(weekday ? v % 7 : v)
  }
  return [...found].sort((a, b) => a - b)
}

/** When an expression fires in a week, or null when that is not the whole story (or not a plain form). */
export function cronWeek(expr: string): CronWeek | null {
  const fields = expr.trim().split(/\s+/)
  if (fields.length !== 5 || fields[2] !== '*' || fields[3] !== '*') return null
  const minutes = fieldValues(fields[0], 59), hours = fieldValues(fields[1], 23), days = fieldValues(fields[4], 6, true)
  if (!minutes || !hours || !days) return null
  return { minutes, hours, days: days.map((d) => (d + 6) % 7).sort((a, b) => a - b) }
}

/** The one time of the day it fires at, in minutes, or null: that is what a hand can move. */
export function onlyTime(week: CronWeek | null): number | null {
  return week?.hours.length === 1 && week.minutes.length === 1 ? week.hours[0] * 60 + week.minutes[0] : null
}

export const weekFirings = (week: CronWeek) => week.minutes.length * week.hours.length * week.days.length

/** The weekday field: `*`, or cron's numbers (0 = Sunday), three in a row and more as a range. */
function dayField(days: number[]): string {
  const all = [...new Set(days)].map((d) => (d + 1) % 7).sort((a, b) => a - b)
  if (all.length === 7) return '*'
  const out: string[] = []
  for (let i = 0; i < all.length;) {
    let end = i
    while (all[end + 1] === all[end] + 1) end++
    if (end - i >= 2) out.push(`${all[i]}-${all[end]}`)
    else out.push(...all.slice(i, end + 1).map(String))
    i = end + 1
  }
  return out.join(',')
}

/** The way back, for the one shape that has it: once a day, at `at` minutes, on `days`. */
export const dailyCron = (at: number, days: number[]) => `${at % 60} ${Math.floor(at / 60)} * * ${dayField(days)}`

/** The same expression with a day more or a day less; the last one stays, a cron needs one. */
export function toggleCronDay(expr: string, day: number): string {
  const days = cronWeek(expr)?.days
  if (!days) return expr
  const next = days.includes(day) ? days.filter((d) => d !== day) : [...days, day]
  return next.length ? [...expr.trim().split(/\s+/).slice(0, 4), dayField(next)].join(' ') : expr
}

/** The quarter of an hour nearest to a place along the day (0 to 1). */
export const quarterAt = (part: number) => Math.min(LAST, Math.max(0, Math.round((part * 24 * 60) / QUARTER) * QUARTER))

/** `by` minutes further along the quarters: from 05:07 one quarter on is 05:15, one back 05:00. */
export function nudgeTime(at: number, by: number): number {
  const steps = Math.abs(by) / QUARTER
  const near = by > 0 ? Math.floor(at / QUARTER) + steps : Math.ceil(at / QUARTER) - steps
  return Math.min(LAST, Math.max(0, near * QUARTER))
}

export const clockTime = (at: number) => `${String(Math.floor(at / 60)).padStart(2, '0')}:${String(at % 60).padStart(2, '0')}`

// ── the load already planned ──

export interface HourLoad {
  count: number
  /** the most launches in one same minute */
  peak: number
  /** more than the workers take at once */
  critical: boolean
  /** as many as they take, or more: one more in that minute would wait */
  crowded: boolean
}

/**
 * The most launches of the others in one minute of a `cell` where `own` fires too. Over the capacity
 * the server names the minutes, and the answer is exact. Under it, whether `own` was in the fullest
 * minute is not said: the lower number then, the others are never blamed for what is its own.
 */
function peakOfOthers(load: ScheduleLoad, cell: ScheduleLoad['cells'][number], own: CronWeek): number {
  const over = load.collisions.filter((c) => c.weekday === cell.weekday && c.hour === cell.hour)
  if (over.length) return Math.max(...over.map((c) => c.count - (own.minutes.includes(c.minute) ? 1 : 0)))
  return Math.max(1, cell.peak_concurrent - 1)
}

/**
 * The 168 hours of the week (day × 24 + hour), less the launches of `own`: the schedule being
 * changed, when the server has counted it, is not company for itself.
 */
export function weekLoad(load: ScheduleLoad | null, own: CronWeek | null = null): HourLoad[] {
  const hours: HourLoad[] = Array.from({ length: 168 }, () => ({ count: 0, peak: 0, critical: false, crowded: false }))
  if (!load) return hours
  const cap = load.worker_capacity
  for (const cell of load.cells) {
    const mine = own?.days.includes(cell.weekday) && own.hours.includes(cell.hour) ? own : null
    const count = Math.max(0, cell.count - (mine?.minutes.length ?? 0))
    const peak = Math.min(count, mine ? peakOfOthers(load, cell, mine) : cell.peak_concurrent)
    hours[cell.weekday * 24 + cell.hour] = { count, peak, critical: peak > cap, crowded: count > 0 && peak >= cap }
  }
  return hours
}

/** Who else is there in the hour of `at`, over `days`. Never the minute: the server says the hour. */
export function hourCompany(hours: HourLoad[], at: number, days: number[]) {
  const there = days.map((d) => hours[d * 24 + Math.floor(at / 60)])
  const counts = there.map((h) => h.count)
  const most = Math.max(0, ...counts)
  return { most, every: counts.every((n) => n === most), crowded: there.some((h) => h.crowded) }
}

/** How full an hour is drawn, 0 to 1, beside the fullest one: one launch alone is still seen. */
export const loadShade = (count: number, most: number) => (count ? 0.22 + 0.78 * (count / Math.max(1, most)) : 0)

/** The hours whose count is not the one it was. */
export const changedHours = (was: HourLoad[], is: HourLoad[]) =>
  is.flatMap((h, i) => (h.count === was[i]?.count && h.critical === was[i]?.critical ? [] : [i]))
