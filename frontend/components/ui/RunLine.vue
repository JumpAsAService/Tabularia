<script setup lang="ts">
// The line along a card's top while its run is at work: it advances ever more slowly (how long
// is left is not known) and closes when the answer is here. A run shorter than a quarter of a
// second draws nothing. One no longer waited for dissolves where it is. The parent is
// `position: relative`.
import { onBeforeUnmount, ref, watch } from 'vue'

const props = defineProps<{ on: boolean; failed?: boolean; stopped?: boolean }>()

const state = ref<'off' | 'run' | 'done' | 'left'>('off')
const line = ref<HTMLElement | null>(null)
let wait: ReturnType<typeof setTimeout> | undefined
watch(() => props.on, (on) => {
  clearTimeout(wait)
  if (on) {
    state.value = 'off'
    if (line.value) line.value.style.transform = ''
    if (import.meta.client) wait = setTimeout(() => { state.value = 'run' }, 250)
  } else if (state.value === 'run') {
    // held at the point it has reached
    if (props.stopped && line.value) line.value.style.transform = getComputedStyle(line.value).transform
    state.value = props.stopped ? 'left' : 'done'
  }
}, { immediate: true })
onBeforeUnmount(() => clearTimeout(wait))
</script>

<template>
  <span ref="line" class="run-line" :class="[state, { failed: failed && state === 'done' }]" aria-hidden="true" />
</template>

<style scoped>
.run-line {
  position: absolute; top: -1px; left: var(--radius); right: var(--radius); height: 2px; border-radius: 1px;
  background: var(--accent); transform-origin: left; transform: scaleX(0); opacity: 0; pointer-events: none;
}
.run { opacity: 1; transform: scaleX(0.92); transition: transform 14s cubic-bezier(0.08, 0.7, 0.2, 1), opacity 0.12s ease-out; }
.done { transform: scaleX(1); transition: transform 0.18s var(--ease-out), opacity 0.18s ease-out 0.18s; }
.left { opacity: 0; transition: opacity 0.24s ease-out; }
.failed { background: var(--danger); }
@media (prefers-reduced-motion: reduce) {
  .run { transform: scaleX(1); opacity: 0.6; transition: opacity 0.12s ease-out; }
  .done { transition: opacity 0.18s ease-out; }
}
</style>
