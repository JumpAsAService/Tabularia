// The bar's menus are one panel (components/ui/BarMenu.vue): it opens under its button, and with one
// open the pointer resting on another menu's button takes it there. The entries are the new ones,
// and work, from the start; for a moment the panel is seen going from the old place and size to the new.
import { slideFrom, type Box } from '~/composables/slideMark'

/** How long the pointer rests on another menu's button before its menu takes the panel. */
export const INTENT_MS = 80
/** The panel's trip, and how long the old entries stay to be seen leaving. */
export const TRAVEL_MS = 120
export const LEAVE_MS = 50
/** From one place to another, both on screen: it gathers way first, or the start would not be seen. */
const EASE = 'cubic-bezier(0.4, 0, 0.2, 1)'

/** The pointer is going down, to the panel that is open: what it crosses on the way is not a choice. */
export const goesDown = (dx: number, dy: number) => dy > 0 && dy > Math.abs(dx) * 0.4

/** When an entry comes to be seen, from 0 to 1 of the trip: the old ones gone, and the panel grown to where it is. */
export function seenAt(bottom: number, fromHeight: number, toHeight: number) {
  const grown = toHeight > fromHeight ? (bottom - fromHeight) / (toHeight - fromHeight) : 0
  return Math.min(0.7, Math.max(0.3, grown * 0.7))
}

/**
 * The panel, already in its new place with its new entries, is seen coming from `from`: its outline
 * moves and changes size, the new entries come with it out of nothing, the old ones (`old`, a copy)
 * go with it into nothing. Only transform and opacity: a page still busy does not hold it back, nor
 * leaves its parts one behind the other. Gives the way to stop it there.
 */
export function slidePanel(outline: HTMLElement, list: HTMLElement, old: HTMLElement, from: Box): () => void {
  const to = outline.getBoundingClientRect()
  if (!from.width || !to.width) return () => {}
  const x = from.left - to.left, y = from.top - to.top
  Object.assign(old.style, { position: 'absolute', left: '0', top: '0', width: `${from.width}px`, pointerEvents: 'none' })
  old.setAttribute('aria-hidden', 'true')
  old.inert = true
  outline.after(old)
  const trip = { duration: TRAVEL_MS, easing: EASE }
  const travels = [{ transform: `translate(${x}px, ${y}px)` }, { transform: 'none' }]
  const going = [
    outline.animate([{ transform: slideFrom(from, to) }, { transform: 'none' }], trip),
    list.animate(travels, trip),
    old.animate(travels, trip),
    ...([...list.children] as HTMLElement[]).map((el) =>
      el.animate([{ opacity: 0 }, { opacity: 0, offset: seenAt(el.offsetTop + el.offsetHeight, from.height, to.height) }, { opacity: 1 }], TRAVEL_MS)),
    old.animate([{ opacity: 1 }, { opacity: 0 }], { duration: LEAVE_MS, easing: 'linear', fill: 'forwards' }),
  ]
  const stop = () => { going.forEach((a) => a.cancel()); old.remove() }
  going[0]!.onfinish = stop
  return stop
}
