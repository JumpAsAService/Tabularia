// When a pointer or the focus rests on something, what it leads to can start loading: by the click
// it is on its way, or there (`v-intent`, plugins/intent.ts). Crossing something on the way
// elsewhere asks nothing.

/** The pointer stays this long (ms) before it counts. */
export const INTENT_POINTER_MS = 80
/** The focus stays longer: the arrows run down a list of links. */
export const INTENT_FOCUS_MS = 160

/** `run` once the wait is over, unless it is told to stop before. One at a time. */
export function intentTimer(set: typeof setTimeout = setTimeout, clear: typeof clearTimeout = clearTimeout) {
  let timer: ReturnType<typeof setTimeout> | undefined
  const stop = () => { clear(timer); timer = undefined }
  const start = (run: () => void, ms: number) => { stop(); timer = set(() => { timer = undefined; run() }, ms) }
  return { start, stop }
}
