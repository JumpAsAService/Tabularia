// The threads of the semantic model's canvas (components/semantic/SmCanvas.vue), with no screen in them:
// which rows of a card that scrolls are in sight, which tables can take a thread and what is said of it.
import { CARD_MAX_ROWS, connectColumns, connectRefusal, ROW_H, type ConnectEnd, type ConnectRefusal } from '~/composables/semanticCanvas'
import { canvasTables, MAX_TABLES, type SmModel } from '~/composables/semanticDesign'

/** The room above the first row (`.smn-body`). */
const BODY_PAD = 2

/** The first row in sight of a card scrolled that far: the first with its middle in the card. It changes
 * a row at a time, not at every pixel. */
export const firstRow = (scrollTop: number) => Math.max(0, Math.ceil((scrollTop - BODY_PAD - ROW_H / 2) / ROW_H))

/** Whether a row of a card of `count` columns is in sight: a card shows `CARD_MAX_ROWS` of them, and scrolls. */
export const rowInView = (index: number, count: number, scrollTop: number) => rowFrom(index, count, firstRow(scrollTop))
/** The same, by the first row in sight. */
export const rowFrom = (index: number, count: number, first: number) => count <= CARD_MAX_ROWS || (index >= first && index < first + CARD_MAX_ROWS)

/** How far a card scrolls to have that row in its middle. */
export const scrollToRow = (index: number) => Math.max(0, BODY_PAD + index * ROW_H - ((CARD_MAX_ROWS - 1) * ROW_H) / 2)

// ── the thread pulled by the hand (composables/useJoinThread.ts) ─────────────

/** Which tables can take a thread that starts at a column of `from`, each with why not when it cannot. A
 * join is turned by itself: a table that can be linked one way or the other can. */
export function threadPlan(m: SmModel, from: string): Map<string, ConnectRefusal | null> {
  const out = new Map<string, ConnectRefusal | null>()
  for (const { alias } of canvasTables(m)) {
    if (alias === from) continue
    const no = connectRefusal(m, from, alias)
    out.set(alias, no && connectRefusal(m, alias, from) ? no : null)
  }
  return out
}

/** What is said beside a thread: a text of the catalogs and its words. */
export interface ThreadSays {
  key: string
  params: Record<string, string | number>
  /** it says why not */
  no: boolean
  /** the table whose join gives way */
  gives?: string
}
export const refusalSays = (why: ConnectRefusal, from: string, table: string): ThreadSays =>
  ({ key: `semanticDesigner.connect_${why}`, params: { table, from, n: MAX_TABLES }, no: true })

/** What letting the thread go on that column does: null when it just joins the two. */
export function dropSays(m: SmModel, from: ConnectEnd, to: ConnectEnd): ThreadSays | null {
  const r = connectColumns(m, from, to)
  if (r.ok) return null
  if (r.reason !== 'replace') return refusalSays(r.reason, from.table, to.table)
  const then = connectColumns(m, from, to, { replace: true })
  return { key: 'smCanvas.replaces', params: { from: r.from }, no: false, ...(then.ok ? { gives: then.table } : {}) }
}
