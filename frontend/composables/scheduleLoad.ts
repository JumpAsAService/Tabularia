// The planned load, read in two places: the Flows page and, for the week ahead, the schedule dialog.
// The last one read is drawn at once and read again behind (composables/lastSeen.ts); any change
// made from here forgets it, so a schedule just saved is never drawn from before.
import type { ScheduleLoad } from '~/composables/useApi'
import { lastSeen, readSeen } from '~/composables/lastSeen'

/** The days the schedule dialog looks at: one whole week, each hour of it once. */
export const LOAD_WEEK = 7

const key = (days: number) => `schedule-load:${days}`
export const lastLoad = (days: number) => lastSeen<ScheduleLoad>(key(days)) ?? null
export const readLoad = (days: number, api: { scheduleLoad: (days: number) => Promise<ScheduleLoad> }) =>
  readSeen(key(days), () => api.scheduleLoad(days))
