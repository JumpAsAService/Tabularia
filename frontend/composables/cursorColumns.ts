// The cursor of an incremental datasource (pages/datasources.vue): which of its columns may be one.
// Kept apart from the composable so it can be tested without a browser.

/** Can a column be the cursor of an incremental refresh? A whole number, a decimal, a date or a
 *  timestamp (`Datetime` begins with `Date`); never text: a database and the files do not order
 *  it alike. The gateway checks it again. */
export function cursorEligible(dtype: string | null | undefined): boolean {
  return /^(Int|UInt|Float|Decimal|Date)/.test(dtype ?? '')
}

/** The columns of a datasource that may be its cursor. */
export function cursorColumns(columns: { name: string; dtype: string }[]): string[] {
  return columns.filter((c) => cursorEligible(c.dtype)).map((c) => c.name)
}
