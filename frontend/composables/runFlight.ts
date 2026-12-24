// A run starts: a spark leaves the button that was pressed and goes into the ring in the bar, so the
// eye knows where to look for it later. It follows a ring that is already there and turning, and
// holds nothing back. Only after a press (composables/lastPress.ts): from a key the ring is enough.

export const FLIGHT_MS = 340
/** It rises first and then turns towards the bar: two curves, one for each way. */
const UP = 'cubic-bezier(0.2, 0.7, 0.3, 1)'
const ACROSS = 'cubic-bezier(0.5, 0, 0.2, 1)'
/** The spark, and the tail that follows it. */
const TAIL = [{ size: 11, late: 0, seen: 1 }, { size: 9, late: 11, seen: 0.6 }, { size: 7, late: 23, seen: 0.42 }, { size: 5, late: 36, seen: 0.28 }, { size: 4, late: 50, seen: 0.16 }]

export function flyToRing(from: { x: number; y: number }, ring: Element): Promise<void> {
  const box = ring.getBoundingClientRect()
  if (!box.width) return Promise.resolve()
  const x = box.left + box.width / 2, y = box.top + box.height / 2
  const timing = (late: number, easing: string): KeyframeAnimationOptions => ({ duration: FLIGHT_MS, delay: late, easing, fill: 'both' })
  const flights = TAIL.map(({ size, late, seen }) => {
    const across = document.createElement('span'), up = document.createElement('span')
    across.setAttribute('aria-hidden', 'true')
    across.style.cssText = `position:fixed;left:${x}px;top:${y}px;z-index:2900;pointer-events:none`
    up.style.cssText = `position:absolute;width:${size}px;height:${size}px;margin:${-size / 2}px;border-radius:50%;background:var(--accent-hi);box-shadow:0 0 ${size}px color-mix(in srgb, var(--accent) 70%, transparent)`
    across.append(up)
    document.body.append(across)
    across.animate([{ transform: `translateX(${from.x - x}px)` }, { transform: 'none' }], timing(late, ACROSS))
    up.animate([{ opacity: seen }, { opacity: seen, offset: 0.8 }, { opacity: 0 }], { duration: FLIGHT_MS, delay: late, fill: 'both' })
    return up.animate([{ transform: `translateY(${from.y - y}px)` }, { transform: 'scale(0.6)' }], timing(late, UP)).finished
      .catch(() => {}).finally(() => across.remove())
  })
  return flights[0]!.then(() => {})
}
/** The ring takes it in. */
export function takeIn(ring: Element) {
  ring.animate([{ transform: 'none' }, { transform: 'scale(1.16)', offset: 0.35 }, { transform: 'none' }], { duration: 260, easing: 'cubic-bezier(0.16, 1, 0.3, 1)' })
}
