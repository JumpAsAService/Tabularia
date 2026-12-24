// The time, for a text that says how long («computing… 3 s», «read 40 s ago»): it moves only
// while the page is on screen, and stops with the component that shows it.
import { onBeforeUnmount, onMounted, ref } from 'vue'

export function useViewerClock(everyMs: number, read: () => number = Date.now) {
  const now = ref(read())
  let timer: ReturnType<typeof setInterval> | null = null
  const stop = () => { if (timer) { clearInterval(timer); timer = null } }
  function follow() {
    stop()
    if (document.hidden) return
    now.value = read()
    timer = setInterval(() => { now.value = read() }, everyMs)
  }
  onMounted(() => { follow(); document.addEventListener('visibilitychange', follow) })
  onBeforeUnmount(() => { stop(); document.removeEventListener('visibilitychange', follow) })
  return now
}
