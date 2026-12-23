// `v-news="value"` on what shows a value that is read again by itself (the Home's numbers): when
// it changes, the new one comes in and is tinted for a moment (composables/tint.ts).
import type { Directive } from 'vue'
import { tellNews } from '~/composables/tint'

const news: Directive<HTMLElement, unknown> = {
  // an inline box does not move (assets/main.css, `[data-news]`)
  created(el) { el.setAttribute('data-news', '') },
  updated(el, { value, oldValue }) { tellNews(el, oldValue, value) },
  getSSRProps: () => ({ 'data-news': '' }),
}

export default defineNuxtPlugin((nuxtApp) => {
  nuxtApp.vueApp.directive('news', news)
})
