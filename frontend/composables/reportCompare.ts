// Comparing a report's saved version with today's on screen: the rules, without the screen
// (composables/useReportCompare.ts asks, components/report/ReportCompare.vue draws).
import type { ReportDefinition, ReportParams, ReportState } from '~/composables/useReports'

/** A comment written by the AI is written again by every preview: such a report is not compared. */
export function hasAiComment(def: ReportDefinition | null | undefined): boolean {
  const s = def?.sections
  return !!s && [s.page_header, s.body, s.page_footer].some((band) => band?.items?.some((i) => (i.type as string) === 'comment'))
}

/** The values on screen, for another version: those it asks for too; its defaults for the rest. */
export function compareParams(def: ReportDefinition, applied: ReportParams): ReportParams {
  const asked = new Set((def.parameters ?? []).map((p) => p.name))
  return Object.fromEntries(Object.entries(applied).filter(([name]) => asked.has(name)))
}

/** The view on screen (a column sorted, groups closed) holds for the items that have the same
 *  columns and groups in both versions: a column's index means nothing in another table. */
export function compareState(today: ReportDefinition, then: ReportDefinition, state: ReportState): ReportState | null {
  const shape = (def: ReportDefinition, id: string) => {
    const item = def.sections.body.items.find((i) => i.id === id)
    return item ? JSON.stringify([item.columns ?? null, item.groups ?? null]) : null
  }
  const items = Object.fromEntries(Object.entries(state.items).filter(([id, v]) => {
    const now = shape(today, id)
    return Object.keys(v).length > 0 && now !== null && now === shape(then, id)
  }))
  return Object.keys(items).length ? { items } : null
}

/** How near an edge of the sheet, in px, a line let go of goes to it. */
export const SNAP_PX = 24

/** Where a line let go of at `at` (0..1 of `width` px) comes to rest. */
export function snapAt(at: number, width: number): number {
  const held = Math.min(1, Math.max(0, at))
  if (held * width < SNAP_PX) return 0
  if ((1 - held) * width < SNAP_PX) return 1
  return held
}

/** The line moved with an arrow key: a twentieth a press, inside the sheet. */
export function stepAt(at: number, key: string): number | null {
  if (key === 'Home') return 0
  if (key === 'End') return 1
  const step = key === 'ArrowLeft' || key === 'ArrowDown' ? -0.05 : key === 'ArrowRight' || key === 'ArrowUp' ? 0.05 : 0
  return step ? Math.min(1, Math.max(0, Math.round((at + step) * 100) / 100)) : null
}

/** --ease-sweep (cubic-bezier(0.4, 0, 0.2, 1)) at a fraction of the time. The line is moved
 *  frame by frame: a CSS transition on the clip ran a few frames behind the line's transform,
 *  and what one saw right of the line was not yet the version. */
export function sweepEase(t: number): number {
  if (t <= 0) return 0
  if (t >= 1) return 1
  const bez = (s: number, a: number, b: number) => 3 * (1 - s) * (1 - s) * s * a + 3 * (1 - s) * s * s * b + s * s * s
  let lo = 0
  let hi = 1
  for (let i = 0; i < 24; i++) {
    const mid = (lo + hi) / 2
    if (bez(mid, 0.4, 0.2) < t) lo = mid
    else hi = mid
  }
  return bez(lo, 0, 1)
}

/** The versions' drawings, good for one reading of today's pages: read again (the data may have
 *  moved), the old side is drawn again too, or a change of data would pass for one of version. */
export function drawingStore<T>() {
  const kept = new Map<string, T>()
  let reading: number | null = null
  return {
    of(readAt: number): Map<string, T> {
      if (readAt !== reading) kept.clear()
      reading = readAt
      return kept
    },
    clear: () => kept.clear(),
  }
}

/** A line resting on an edge, where another version's place would be out of sight. */
export const atEdge = (at: number) => at <= 0.02 || at >= 0.98
