<script setup lang="ts">
// A count that goes up to what it is now, in half a second: the rows a step has read so far, and at
// the end the ones it wrote. It starts from what it showed; without motion it is there at once.
import { onBeforeUnmount, ref, watch } from 'vue'
import { easeOutExpo } from '~/composables/flowChain'
import { reducedMotion } from '~/composables/useNodeSlide'

const props = withDefaults(defineProps<{ n: number; /** ms before it starts */ late?: number }>(), { late: 0 })
defineSlots<{ default: (p: { n: number }) => any }>()

const GO_MS = 520
const shown = ref(reducedMotion() || document.hidden ? props.n : 0)
let frame = 0
function go(to: number, wait: number) {
  cancelAnimationFrame(frame)
  if (reducedMotion() || document.hidden) { shown.value = to; return }
  const from = shown.value
  const t0 = performance.now() + wait
  const step = (now: number) => {
    const k = easeOutExpo((now - t0) / GO_MS)
    shown.value = k >= 1 ? to : Math.round(from + (to - from) * k)
    if (k < 1) frame = requestAnimationFrame(step)
  }
  frame = requestAnimationFrame(step)
}
watch(() => props.n, (n) => go(n, 0))
go(props.n, props.late)
onBeforeUnmount(() => cancelAnimationFrame(frame))
</script>

<template><slot :n="shown" /></template>
