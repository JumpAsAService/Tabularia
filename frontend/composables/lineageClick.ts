// A click opens the panel, a double click recentres: the panel waits to know which it was, or it
// opens under the pointer and takes the second click.
export const LINEAGE_CLICK_MS = 240

export function createLineageClick(wait = LINEAGE_CLICK_MS) {
  let timer: ReturnType<typeof setTimeout> | undefined
  const cancel = () => clearTimeout(timer)
  return {
    /** `detail` is the mouse event's count: the second click of a pair opens nothing. */
    click(detail: number, open: () => void) {
      cancel()
      if (detail <= 1) timer = setTimeout(open, wait)
    },
    cancel,
  }
}
