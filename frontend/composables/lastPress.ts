// Where the pointer was pressed last. A motion that shows a way (a theme that opens, a folder one
// goes into, a panel that grows) plays for a press and not for a key: after a key there is none.
let press: { x: number; y: number; at: number } | null = null
/** What follows a press within this long is its doing. */
const PRESS_MS = 1000

if (typeof window !== 'undefined') {
  window.addEventListener('pointerdown', (e) => { press = { x: e.clientX, y: e.clientY, at: performance.now() } }, true)
  window.addEventListener('keydown', () => { press = null }, true)
}

/** Whether the pointer was used last, however long ago (a drag takes its time), and motion is wanted. */
export const byHand = () => !!press && !window.matchMedia('(prefers-reduced-motion: reduce)').matches

/** The press this change comes from, when motion is wanted; else null, and the change is there at once. */
export function motionPress() {
  if (!press || performance.now() - press.at > PRESS_MS) return null
  return window.matchMedia('(prefers-reduced-motion: reduce)').matches ? null : press
}
