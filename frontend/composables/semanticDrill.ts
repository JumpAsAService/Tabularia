// Going down a hierarchy in the answer of a semantic model, and coming back (components/semantic/SmAnswerTable.vue): which
// step was taken between two questions, and where the rows of the new answer come from. Pure: the table plays it.
import { drillAt, drillDown, drillTo, type DrillValue, type PanelQuestion, type SmModel } from '~/composables/semanticDesign'

export interface DrillMove {
  hierarchy: string
  /** 1 a value was opened, -1 back above it, 0 no hierarchy moved */
  way: 1 | -1 | 0
  /** the value opened; coming back, the one that was open on the level one comes back to */
  value: DrillValue
  /** the level the rows show after it: the column the value is in, coming back */
  level: string
}
const STILL: DrillMove = { hierarchy: '', way: 0, value: null, level: '' }

/** The step from one question to the next. A hierarchy put in or taken off is no step: nothing was opened. */
export function drillStep(was: PanelQuestion | null | undefined, now: PanelQuestion | null | undefined): DrillMove {
  for (const d of now?.drills ?? []) {
    const before = was?.drills.find((x) => x.hierarchy === d.hierarchy)?.path
    if (!before) continue
    const said = { hierarchy: d.hierarchy, level: d.level }
    if (d.path.length < before.length) return { ...said, way: -1, value: before[d.path.length]!.value }
    // another value of the same level, chosen while the first was still being opened, is a step too
    const last = d.path.at(-1)
    if (last && (d.path.length > before.length || last.value !== before.at(-1)!.value)) return { ...said, way: 1, value: last.value }
  }
  return STILL
}

/** A press on a value of the answer on screen, which may be of an earlier question than the one being asked: the value is
 *  opened from the level the answer shows. The same question comes back when nothing changes. */
export function drillFrom(q: PanelQuestion, m: SmModel, answered: PanelQuestion, column: string, value: DrillValue): PanelQuestion {
  const shown = drillAt(answered, column)
  const now = shown && q.drills.find((d) => d.hierarchy === shown.hierarchy)
  if (!shown || !now) return q
  const same = shown.path.every((s, i) => now.path[i] && now.path[i]!.value === s.value)
  const step = now.path[shown.path.length]
  if (!same || (step && step.value === value)) return q
  return drillDown(step ? drillTo(q, m, now.hierarchy, shown.path.length) : q, m, column, value)
}

/** The rows that move are all the ones in sight, or on a tall screen half of the table would fly and half be there already:
 *  from `from` up to `to`. `top` is where the first row is, `head` and `view` the ends of what is seen, `high` how high a row is. */
export function rowsInSight(top: number, head: number, view: number, high: number): { from: number, to: number } {
  const from = Math.max(0, Math.floor((head - top) / Math.max(1, high)))
  return { from, to: Math.min(from + DRILL_ROWS, Math.max(from, Math.ceil((view - top) / Math.max(1, high)))) }
}
const DRILL_ROWS = 60
export const DOWN_MS = 220
export const UP_MS = 180
const STAGGER_MS = 12
const STAGGER_MAX_MS = 90
const OPEN_PX = 28

/** Where each row (at `ys`) starts from, seen from its place, and when. Down: all of them from the value pressed, at `y0`, one
 *  after another. Up: they open a little above and below the row one comes back to, together. */
export function rowsFrom(ys: number[], y0: number, way: 1 | -1): { y: number, delay: number }[] {
  return ys.map((y, i) => (way === 1
    ? { y: y0 - y, delay: Math.min(i * STAGGER_MS, STAGGER_MAX_MS) }
    : { y: Math.max(-OPEN_PX, Math.min(OPEN_PX, y0 - y)), delay: 0 }))
}
