// What takes a skeleton's place arrives (assets/main.css, «arrivals»): a list comes in as a list,
// its first rows one after another, anything else with one short fade. The skeleton says when it
// goes (`v-skeleton`, plugins/arrive.ts; `SkeletonRows` carries it by itself), so a page writes
// nothing: no class on its content, no state of its own.
//
// It happens once, when what was loading is there. A filter, a sort or a refresh that shows no
// skeleton moves nothing, and neither does the data grid, which is met hundreds of times a day.
//
// The choice of what moves is kept apart from the browser, so a test can run it.
import { nextTick } from 'vue'

/** The attribute on a newcomer that fades as one thing. */
export const ARRIVE = 'data-arrive'
/** The attribute on the element whose children come in one after another. */
export const ARRIVE_LIST = 'data-arrive-list'
/** The attributes stay this long (ms): longer than the last child's delay and travel, it only clears them. */
export const ARRIVE_HOLD = 700

/** What the choice needs of an element (a DOM element, or anything shaped like one). */
export interface ArrivalNode {
  tagName: string
  /** a string on an HTML element; an SVG element's is an object, and counts as none */
  className?: unknown
  children: ArrayLike<ArrivalNode>
  tBodies?: ArrayLike<ArrivalNode>
}

/** How far down a newcomer is looked into for its list: a wrapper, a table, its body. */
const MAX_DEPTH = 4

/** What makes two children the same kind of thing: their tag and the first of their classes. */
const kind = (node: ArrivalNode) =>
  `${node.tagName}.${typeof node.className === 'string' ? node.className.trim().split(/\s+/)[0] : ''}`

/**
 * The element whose children are the newcomer's list, or null when it lists nothing and arrives as
 * one thing. A table's list is its body's rows; a wrapper with one child is looked through; two
 * children or more are a list when they are alike (the rows of a list, the cards of a board). The
 * panes of an editor or the sections of a page are not: a work surface never comes in by pieces.
 */
export function arrivalList<T extends ArrivalNode>(el: T): T | null {
  let node: ArrivalNode = el
  let rows = false
  for (let depth = 0; depth < MAX_DEPTH; depth++) {
    if (node.tagName === 'TABLE') {
      const body = node.tBodies?.[0]
      if (!body) return null
      node = body
      rows = true
      break
    }
    if (node.children.length !== 1) break
    node = node.children[0]
  }
  if (node.tagName === 'TABLE') return null // a table nested deeper than we look: one fade
  const items = Array.from(node.children)
  if (items.length < 2) return null
  if (!rows && items.some((item) => kind(item) !== kind(items[0]))) return null
  return node as T
}

/**
 * Called while a skeleton is about to leave the page: what Vue puts in its parent in the same
 * update is what it was standing for, and is marked to arrive. Nothing is marked when the parent
 * leaves with it (the page is going away) or when nothing takes its place.
 */
export function markArrival(skeleton: Element | null | undefined): void {
  const parent = skeleton?.parentElement
  if (!parent) return
  const before = new Set<Element>(Array.from(parent.children))
  // the update that removes the skeleton also inserts what follows it: by the next tick it is in
  // the page, and not painted yet
  void nextTick(() => {
    if (!parent.isConnected) return
    const marked: Array<[Element, string]> = []
    for (const el of Array.from(parent.children)) {
      if (before.has(el)) continue
      const list = arrivalList(el as unknown as ArrivalNode) as unknown as Element | null
      marked.push(list ? [list, ARRIVE_LIST] : [el, ARRIVE])
    }
    for (const [el, attr] of marked) el.setAttribute(attr, '')
    // cleared, so a row that comes later (a new widget, a created item) is not taken for an arrival
    if (marked.length) setTimeout(() => marked.forEach(([el, attr]) => el.removeAttribute(attr)), ARRIVE_HOLD)
  })
}
