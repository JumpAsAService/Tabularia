<script setup lang="ts">
// The seconds a node has been at work. A component of its own: each second redraws this text and
// nothing around it. Still while the page is hidden, and right again as it comes back.
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { secondsSince } from '~/composables/nodeWork'

const props = defineProps<{ since: number }>()
const seconds = ref(secondsSince(props.since, performance.now()).seconds)
let timer: ReturnType<typeof setTimeout> | undefined
function tick() {
  clearTimeout(timer)
  const { seconds: n, next } = secondsSince(props.since, performance.now())
  seconds.value = n
  if (!document.hidden) timer = setTimeout(tick, next + 4)
}
watch(() => props.since, tick)
onMounted(() => { tick(); document.addEventListener('visibilitychange', tick) })
onBeforeUnmount(() => { clearTimeout(timer); document.removeEventListener('visibilitychange', tick) })
</script>

<template><span class="node-seconds">{{ $t('dataGrid.seconds', { s: seconds }) }}</span></template>
