// The threads of the semantic model's canvas (components/semantic/SmCanvas.vue), with no screen in them:
// which rows of a card that scrolls are in sight.
import { CARD_MAX_ROWS, ROW_H } from '~/composables/semanticCanvas'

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
