// The switch of the columns' shapes (components/ui/ColumnSketch.vue): one for every table of the
// product, remembered in this browser. Its button is beside the grid's keys (GridKeys.vue), or in
// the line the grid says itself where there is no bar; «p» does it from a cell.
import { onMounted, ref } from 'vue'

const KEY = 'tabularia-grid-sketch'
const on = ref(false)
let read = false

export function useGridSketch() {
  // after the first drawing: the server does not know what this browser remembers
  onMounted(() => {
    if (read) return
    read = true
    try { if (localStorage.getItem(KEY) === '1') on.value = true } catch { /* nothing remembered: off */ }
  })
  function toggle() {
    on.value = !on.value
    try { localStorage.setItem(KEY, on.value ? '1' : '0') } catch { /* it lasts as long as the page */ }
  }
  return { on, toggle }
}
