// The chart draws what it was answered, never what the controls say now: the question is kept with its
// rows (components/ui/ChartPanel.vue), so a kind just chosen does not read the rows of the one before.

/** A chart's first drawing in a new kind, from its own zero. */
export const BIRTH_MS = 280
/** Past this many rows a chart is simply there. */
export const BIRTH_POINTS = 300

/** Whether the drawing that has just arrived is born: only when the pointer chose another kind (filters,
 *  columns and fresh rows change the drawing where it is: a chart that animates by itself was not wanted). */
export function bornOnArrival(a: { from: string | null; to: string; picked: string | null; rows: number; reduced: boolean }): boolean {
  return !a.reduced && a.from !== null && a.from !== a.to && a.picked === a.to && a.rows > 0 && a.rows <= BIRTH_POINTS
}

/** How many series past the `keep` slots a stratified drawing leaves out. */
export function seriesLeftOut(rows: Record<string, unknown>[], by: string, keep: number): number {
  return by ? Math.max(0, new Set(rows.map((r) => String(r[by]))).size - keep) : 0
}
