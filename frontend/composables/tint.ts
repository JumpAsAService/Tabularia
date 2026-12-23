// What was not there before the last refresh is tinted for a moment, and the tint goes: the new
// columns of the data grid, the new rows of a list (`v-rows` with `fresh`), a number of the Home
// that has changed (`v-news`, plugins/news.ts).
export const TINT_MS = 700
const TINT = 'color-mix(in srgb, var(--accent) 26%, var(--panel))'

export const tint = (el: HTMLElement, ms = TINT_MS) => el.animate([{ backgroundColor: TINT }, {}], { duration: ms, easing: 'ease-out' })

/** Long enough to be caught by an eye that was elsewhere: nobody asked for this change. */
export const NEWS_MS = 1600
const RISE_MS = 220
const RISE_PX = 7
/** --ease-out (assets/main.css) */
const EASE = 'cubic-bezier(0.16, 1, 0.3, 1)'

/** Where the new value comes from: 1 from below (it went up), -1 from above, 0 from nowhere (a text). */
export const newsWay = (was: unknown, is: unknown) => (typeof was === 'number' && typeof is === 'number' ? Math.sign(is - was) : 0)

/** A value read again that is not the one it was. The first one ever read is not news. */
export function tellNews(el: HTMLElement, was: unknown, is: unknown) {
  if (was == null || is == null || was === is || window.matchMedia('(prefers-reduced-motion: reduce)').matches) return
  el.animate([{ opacity: 0.2, transform: `translateY(${newsWay(was, is) * RISE_PX}px)` }, { opacity: 1, transform: 'none' }], { duration: RISE_MS, easing: EASE })
  el.animate([{ backgroundColor: TINT, boxShadow: `0 0 0 3px ${TINT}`, borderRadius: '3px' }, { boxShadow: '0 0 0 3px transparent', borderRadius: '3px' }], { duration: NEWS_MS, easing: 'ease-out' })
}
