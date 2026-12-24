// A skeleton is for a wait one notices. It fades in only past SKELETON_AFTER_MS (`.sk` in
// assets/main.css, the same numbers), so a quick answer takes its place with nothing in between and
// nothing to wait for; an answer that arrives while it fades in waits for the end of the fade, a
// blink at most: a longer hold would keep back a page that is ready.
export const SKELETON_AFTER_MS = 120
export const SKELETON_MIN_MS = 80

/** How much longer (ms) a skeleton that has been there for `spent` ms has to stay. */
export function skeletonWait(spent: number) {
  return spent <= SKELETON_AFTER_MS ? 0 : Math.max(0, SKELETON_AFTER_MS + SKELETON_MIN_MS - spent)
}

/** Waits for what is missing, from the instant `t0` (performance.now() at the start of the load). */
export async function skeletonPad(t0: number): Promise<void> {
  const wait = skeletonWait(performance.now() - t0)
  if (wait) await new Promise((r) => setTimeout(r, wait))
}
