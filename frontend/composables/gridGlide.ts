// A grid that goes to a column far away (components/ui/DataGrid.vue): it is near it at once and
// glides the rest of the way, so that the eye sees which way the table went without the hundred
// columns in between. Any gesture stops it where it is.
export const GLIDE_MS = 280
/** The part of the way that is seen, of the width in view. */
const SEEN = 0.55

export const glideStart = (from: number, to: number, view: number) => to - Math.sign(to - from) * Math.min(Math.abs(to - from), view * SEEN)
/** Fast at first and settling. */
export const glideEase = (k: number) => 1 - (1 - k) ** 3

export function glideLeft(box: HTMLElement, to: number): () => void {
  const from = glideStart(box.scrollLeft, to, box.clientWidth)
  const began = performance.now()
  let frame = 0
  box.scrollLeft = from
  const step = (now: number) => {
    const k = Math.min(1, Math.max(0, (now - began) / GLIDE_MS))
    box.scrollLeft = from + (to - from) * glideEase(k)
    frame = k < 1 ? requestAnimationFrame(step) : 0
  }
  frame = requestAnimationFrame(step)
  return () => { cancelAnimationFrame(frame) }
}
