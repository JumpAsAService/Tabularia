// Signing in: the mark goes from the sign-in card to its place in the bar, once, while the Home
// opens under it. It is the one thing the two pages share. It plays from Enter too, which is how
// most people sign in: it happens once a day and nobody waits for it, the page is already there.

/** --ease-out (assets/main.css) */
const EASE = 'cubic-bezier(0.16, 1, 0.3, 1)'
const FLIGHT_MS = 450
/** The Home may have to load its code: past this it opens without the flight. */
const PAGE_MS = 1500

let left: { mark: Element; box: DOMRect; at: number } | null = null

/** The sign-in went well: the card is about to go. */
export function leaveBrand(card: Element | null) {
  const mark = card?.querySelector('.brand-mark-svg')
  if (!mark || window.matchMedia('(prefers-reduced-motion: reduce)').matches) return
  const copy = mark.cloneNode(true) as Element
  copy.classList.remove('enter') // its own entrance has already played
  left = { mark: copy, box: mark.getBoundingClientRect(), at: performance.now() }
}

/** The first page's bar is there. */
export function arriveBrand(bar: Element | null) {
  const was = left
  left = null
  const place = bar?.querySelector('.brand .brand-mark-svg')
  if (!was || !place || performance.now() - was.at > PAGE_MS) return
  const to = place.getBoundingClientRect()
  if (!to.width) return
  const copy = was.mark as SVGElement
  Object.assign(copy.style, {
    position: 'fixed', left: `${to.left}px`, top: `${to.top}px`, width: `${to.width}px`, height: `${to.height}px`,
    zIndex: '100', pointerEvents: 'none', transformOrigin: '0 0',
  })
  document.body.append(copy)
  const held = place.animate([{ opacity: 0 }, { opacity: 0 }], { duration: FLIGHT_MS })
  const run = copy.animate(
    [{ transform: `translate(${was.box.left - to.left}px, ${was.box.top - to.top}px) scale(${was.box.width / to.width})` }, { transform: 'none' }],
    { duration: FLIGHT_MS, easing: EASE },
  )
  run.onfinish = () => { held.cancel(); copy.remove() }
}
