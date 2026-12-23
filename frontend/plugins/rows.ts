// `v-rows` on the element that holds a list's rows: when they change, what stays slides, what is
// new fades in, and a page turned with a press comes in from its side (composables/rowsSlide.ts).
// The value is the way of the change (`usePagedList`) or `{ items, way, held }`.
import type { Directive } from 'vue'
import { moveRows, rowSpots, type RowsOptions, type RowsWay } from '~/composables/rowsSlide'
import type { Spots } from '~/composables/boardSlide'

type Value = RowsWay | RowsOptions | undefined
const optionsOf = (value: Value): RowsOptions => (typeof value === 'object' && value ? value : { way: value === undefined ? 0 : (value as RowsWay) })
const before = new WeakMap<HTMLElement, Spots>()

const rows: Directive<HTMLElement, Value> = {
  beforeUpdate(el, { value }) { before.set(el, rowSpots(el, optionsOf(value).items)) },
  updated(el, { value }) {
    const was = before.get(el)
    before.delete(el)
    if (was) moveRows(el, was, optionsOf(value))
  },
  // nothing to say to the server's render
  getSSRProps: () => ({}),
}

export default defineNuxtPlugin((nuxtApp) => {
  nuxtApp.vueApp.directive('rows', rows)
})
