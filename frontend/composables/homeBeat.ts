// The Home's one clock: every widget reads again at the same moment, so that two of them never
// tell a run differently. Every thirty seconds while the tab shows, at once when it shows again,
// never while it is hidden. A widget still waiting for its last answer skips a beat.
import { onBeforeUnmount, onMounted } from 'vue'

export const HOME_BEAT_MS = 30_000

type Read = () => Promise<unknown>
const readers = new Map<Read, boolean>() // whether each one is still reading
let timer: ReturnType<typeof setInterval> | undefined

async function ask(read: Read) {
  if (readers.get(read) !== false) return
  readers.set(read, true)
  try { await read() } catch { /* the widget says it itself */ } finally { if (readers.has(read)) readers.set(read, false) }
}
const beat = () => { if (!document.hidden) for (const read of [...readers.keys()]) void ask(read) }
function start() {
  clearInterval(timer)
  timer = setInterval(beat, HOME_BEAT_MS)
}
function shown() {
  if (document.hidden) return
  beat()
  start() // the next one a whole beat from here
}

/** Reads now, then at every beat until it is told to stop. */
export function joinBeat(read: Read): () => void {
  if (!readers.size) {
    start()
    document.addEventListener('visibilitychange', shown)
  }
  readers.set(read, false)
  void ask(read)
  return () => {
    readers.delete(read)
    if (readers.size) return
    clearInterval(timer)
    document.removeEventListener('visibilitychange', shown)
  }
}

/** A widget's reading: at its mounting, then with all the others. */
export function useHomeBeat(read: Read) {
  let leave: (() => void) | undefined
  onMounted(() => { leave = joinBeat(read) })
  onBeforeUnmount(() => leave?.())
}
