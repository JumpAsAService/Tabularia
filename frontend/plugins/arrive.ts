// `v-skeleton` on what stands for something that is loading (a `.sk` line, a block of them): when
// it leaves the page, what takes its place arrives instead of popping in (composables/arrive.ts,
// and «arrivals» in assets/main.css). `SkeletonRows` needs no directive: it does this by itself.
// The look of the skeleton does not change.
import type { Directive } from 'vue'
import { markArrival } from '~/composables/arrive'

const skeleton: Directive<HTMLElement> = {
  beforeUnmount: (el) => markArrival(el),
  // nothing to say to the server's render
  getSSRProps: () => ({}),
}

export default defineNuxtPlugin((nuxtApp) => {
  nuxtApp.vueApp.directive('skeleton', skeleton)
})
