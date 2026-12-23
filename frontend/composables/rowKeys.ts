// A key for the rows of a form, which have no id of their own: with the place in the list as key,
// taking one away from the middle hands its fields to the next and the LAST element goes, so no
// motion could tell which row left (`v-rows`), and a field being typed in lost its place.
import { toRaw } from 'vue'

const keys = new WeakMap<object, number>()
let last = 0
export function rowKey(row: object): number {
  const raw = toRaw(row)
  let key = keys.get(raw)
  if (key === undefined) keys.set(raw, (key = ++last))
  return key
}
