// The lineage's journeys: nodes and camera go to their new places on one clock. A second change
// takes over from where everything is now, never from where it was going.
import { onUnmounted } from 'vue'

/** How long a node takes to its new place, and the camera with it. */
export const LINEAGE_TRAVEL_MS = 300
/** Quick to leave, soft to land. */
/** Past this many nodes on the move they are not placed frame by frame: every frame would draw
 *  again every node and measure every edge. They glide by CSS and the edges come back after. */
export const LINEAGE_LIVE_MAX = 45
/** lineageEase, as CSS says it. */
export const LINEAGE_EASE_CSS = 'cubic-bezier(0.33, 1, 0.68, 1)'
export const lineageEase = (k: number) => (k >= 1 ? 1 : 1 - (1 - Math.max(0, k)) ** 3)

export function useLineageTravel() {
  let frame = 0
  let step: ((k: number) => void) | null = null
  /** `paint(k)` draws the share `k` of the way; `paint(1)` is the arrival. */
  function travel(paint: (k: number) => void) {
    // already under way: go on moving, a depth dragged tick after tick must not stand still
    let waited = step !== null
    cancelAnimationFrame(frame)
    step = paint
    // The clock starts at the second frame, and a long frame (the one that draws the new nodes)
    // counts for no more than a short one: the journey is seen, not found already over. A slow
    // machine does not stretch it past twice its time.
    let elapsed = 0
    let last = 0
    let t0 = 0
    const tick = (now: number) => {
      if (waited) {
        elapsed += last ? Math.min(50, now - last) : 16
        t0 ||= now
        if (now - t0 > LINEAGE_TRAVEL_MS * 2) elapsed = LINEAGE_TRAVEL_MS
        last = now
        const k = lineageEase(elapsed / LINEAGE_TRAVEL_MS)
        paint(k)
        if (k >= 1) {
          step = null
          return
        }
      }
      waited = true
      frame = requestAnimationFrame(tick)
    }
    frame = requestAnimationFrame(tick)
  }
  /** Stops where it is (one takes hold of a node or of the canvas). */
  function halt() {
    cancelAnimationFrame(frame)
    step = null
  }
  /** Arrives at once. */
  function arrive() {
    const paint = step
    halt()
    paint?.(1)
  }
  onUnmounted(halt)
  return { travel, halt, arrive }
}
