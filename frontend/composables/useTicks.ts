// The things that wear a tick because their work has just gone well (components/nodes/NodeTick.vue): the nodes
// of the editor, the steps of a flow group. Each for `ms`, from the last time it went well.
import { onUnmounted, reactive } from 'vue'

export function useTicks(ms = 4000) {
  const ticked = reactive(new Set<string>())
  const timers = new Map<string, ReturnType<typeof setTimeout>>()
  function tick(ids: string[]) {
    for (const id of ids) {
      clearTimeout(timers.get(id))
      ticked.add(id)
      timers.set(id, setTimeout(() => { ticked.delete(id); timers.delete(id) }, ms))
    }
  }
  onUnmounted(() => timers.forEach((timer) => clearTimeout(timer)))
  return { ticked, tick }
}
