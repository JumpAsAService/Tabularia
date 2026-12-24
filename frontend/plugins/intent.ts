// `v-intent="fn"` on a link or a button: `fn` runs once the pointer or the focus rests on it
// (composables/intent.ts), at once under a finger. On a list, `v-intent="{ items, run }"` watches
// all its rows from one place: `items` is their selector, `run` is given the row.
import type { Directive } from 'vue'
import { INTENT_FOCUS_MS, intentTimer, INTENT_POINTER_MS } from '~/composables/intent'

type Value = (() => void) | { items: string; run: (row: HTMLElement) => void } | undefined
const values = new WeakMap<HTMLElement, Value>()
const stops = new WeakMap<HTMLElement, () => void>()

const intent: Directive<HTMLElement, Value> = {
  mounted(el, { value }) {
    values.set(el, value)
    const timer = intentTimer()
    let on: HTMLElement | null = null
    const enter = (e: Event, ms: number) => {
      const now = values.get(el)
      if (!now) return
      const row = typeof now === 'function' ? el : (e.target as HTMLElement).closest<HTMLElement>(now.items)
      if (row === on) return
      on = row
      timer.stop()
      if (row) timer.start(() => { typeof now === 'function' ? now() : now.run(row) }, ms)
    }
    const leave = () => { on = null; timer.stop() }
    const over = (e: PointerEvent) => enter(e, e.pointerType === 'touch' ? 0 : INTENT_POINTER_MS)
    const focus = (e: FocusEvent) => enter(e, INTENT_FOCUS_MS)
    el.addEventListener('pointerover', over, { passive: true })
    el.addEventListener('pointerleave', leave, { passive: true })
    el.addEventListener('focusin', focus)
    el.addEventListener('focusout', leave)
    stops.set(el, leave)
  },
  updated(el, { value }) { values.set(el, value) },
  beforeUnmount(el) { stops.get(el)?.() },
  // nothing to say to the server's render
  getSSRProps: () => ({}),
}

export default defineNuxtPlugin((nuxtApp) => {
  nuxtApp.vueApp.directive('intent', intent)
})
