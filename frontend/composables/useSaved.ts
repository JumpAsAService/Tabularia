// «Save» that answers: once what was on the page is saved, the button's icon is a tick drawn for
// a moment (components/ui/CopyMark.vue), from the keyboard too. The toast says the same in words.
import { onScopeDispose, ref } from 'vue'

export const SAVED_MS = 2000

/** `saved` holds what has just been saved: `true`, or the id of the row whose button it was. */
export function useSaved<T = true>(ms = SAVED_MS) {
  const saved = ref<T | null>(null)
  let timer: ReturnType<typeof setTimeout> | undefined
  function tellSaved(what: T = true as T) {
    clearTimeout(timer)
    saved.value = what as any
    timer = setTimeout(() => { saved.value = null }, ms)
  }
  onScopeDispose(() => clearTimeout(timer))
  return { saved, tellSaved }
}
