<script setup lang="ts">
// The place a datasource dragged from the catalog would take on the canvas (components/semantic/SmCanvas.vue):
// as large as its card will be, under the hand, and where a card would be covered, in the free place below
// it, where the drop puts it. It is with the hand at every move; only that step aside takes a moment.
// Written straight on the element: a drag is many moves, and the canvas is not drawn again for one.
import { ref } from 'vue'
import { reducedMotion } from '~/composables/useNodeSlide'
import type { SmPoint } from '~/composables/semanticDesign'

const place = ref<HTMLElement | null>(null)
const card = ref<HTMLElement | null>(null)
const ASIDE_MS = 130
let landing: Animation | null = null
let last: { spot: SmPoint; wanted: SmPoint } | null = null

function show(spot: SmPoint, wanted: SmPoint, size: { width: number; height: number }) {
  const el = place.value
  if (!el || !card.value) return
  landing?.cancel()
  landing = null
  // how much more than the hand it has moved: that is a step aside, or back
  const jump = last ? spot.y - last.spot.y - (wanted.y - last.wanted.y) : 0
  const stuck = last && spot.y === last.spot.y // under a card, the hand moving over it: it stays
  el.style.transform = `translate(${spot.x}px, ${spot.y}px)`
  el.style.width = `${size.width}px`
  el.style.height = `${size.height}px`
  el.style.visibility = 'visible'
  // added to a step not over yet, which goes on by itself
  if (!stuck && Math.abs(jump) > 24 && !reducedMotion()) card.value.animate([{ transform: `translateY(${-jump}px)` }, { transform: 'translateY(0)' }], { duration: ASIDE_MS, easing: 'cubic-bezier(0.16, 1, 0.3, 1)', composite: 'add' })
  last = { spot, wanted }
}
function hide() {
  last = null
  if (place.value && !landing) place.value.style.visibility = 'hidden'
}
/** Let go: it stays until the card is seen growing in it. */
function land() {
  const el = place.value
  if (!last || !el || reducedMotion()) return hide()
  const fade = landing = el.animate([{ opacity: 1 }, { opacity: 0 }], { duration: 160, delay: 140, easing: 'ease-out', fill: 'both' })
  fade.onfinish = () => {
    landing = null
    hide()
    fade.cancel()
  }
}
defineExpose({ show, hide, land })
</script>

<template>
  <div ref="place" class="sm-ghost" aria-hidden="true"><div ref="card" class="sm-ghost-card" /></div>
</template>

<style scoped>
.sm-ghost { position: absolute; left: 0; top: 0; visibility: hidden; pointer-events: none; z-index: 1000; }
.sm-ghost-card { width: 100%; height: 100%; box-sizing: border-box; border: 2px dashed var(--accent); border-radius: var(--radius-control); background: var(--tint-accent); }
</style>
