// The rows of a list when the list changes (`v-rows`, plugins/rows.ts): the ones that stay slide
// to their new place, the new ones fade in, and the next page comes in from its side. It acts when
// rows come, go or change order, and on nothing else: a row that opens, a number that changes or a
// refresh with the same rows moves nothing. The first rows of a list arrive (composables/arrive.ts).
import { slideBoard, spotsOf, type Spots } from '~/composables/boardSlide'
import { NEWS_MS, tint } from '~/composables/tint'

/** How the rows got there: 1 the next page, -1 the page before, 0 the list changed, null no motion. */
export type RowsWay = 1 | -1 | 0 | null
export interface RowsOptions {
  /** the rows, seen from the element (its own children); `data-key` names one that changes element */
  items?: string
  way?: RowsWay
  /** the row just dropped: it is where the hand left it */
  held?: string | null
  /** the new ones grow in their place while they fade in (small things: the cluster's pods) */
  grow?: boolean
  /** the list is read again by itself, or something was just added to it: a new row with a `data-key` is tinted */
  fresh?: boolean
  /** an empty list here is one known to be empty, not one still to be read: its first rows are new too */
  first?: boolean
}

export const ROW_FADE_MS = 150
const GROW_MS = 260
/** --dur-arrive and --ease-out (assets/main.css) */
export const PAGE_MS = 200
export const PAGE_PX = 14
const EASE = 'cubic-bezier(0.16, 1, 0.3, 1)'

/** Whether the rows are not the same ones in the same order. */
export function rowsChanged(before: Iterable<unknown>, after: Iterable<unknown>) {
  const a = [...before]
  const b = [...after]
  return a.length !== b.length || a.some((id, i) => id !== b[i])
}

const CHILDREN = ':scope > *'
export const rowSpots = (list: HTMLElement, items = CHILDREN) => spotsOf(list, items)

/** After the change is on the page; `before` was read just before it. */
export function moveRows(list: HTMLElement, before: Spots, { items = CHILDREN, way = 0, held = null, grow = false, fresh = false, first = false }: RowsOptions = {}) {
  if (way === null || (!before.size && !first) || window.matchMedia('(prefers-reduced-motion: reduce)').matches) return
  const after = spotsOf(list, items)
  if (!after.size || !rowsChanged(before.keys(), after.keys())) return
  if (way) {
    list.animate([{ transform: `translateX(${way * PAGE_PX}px)`, opacity: 0 }, { transform: 'none', opacity: 1 }], { duration: PAGE_MS, easing: EASE })
    return
  }
  slideBoard(list, before, held, items)
  for (const el of list.querySelectorAll<HTMLElement>(items)) {
    const id = el.dataset.widget ?? el.dataset.key ?? el
    if (before.has(id) || id === held) continue
    if (grow) el.animate([{ opacity: 0, transform: 'scale(0.4)' }, { opacity: 1, transform: 'none' }], { duration: GROW_MS, easing: EASE })
    else el.animate([{ opacity: 0 }, { opacity: 1 }], { duration: ROW_FADE_MS, easing: 'ease' })
    if (fresh && el.dataset.key) tint(el.querySelector<HTMLElement>(':scope > .row') ?? el, NEWS_MS)
  }
}
