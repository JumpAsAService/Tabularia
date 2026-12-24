<script setup lang="ts">
// The stopwatch of a run at work, shown after `delay` ms. It is for the eye only: whoever
// listens is told that the run started and how it ended, not every tenth. Drawn on animation
// frames, so a hidden page does nothing.
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { runClockText } from '~/composables/runFeedback'

const props = withDefaults(defineProps<{ since: number; delay?: number }>(), { delay: 250 })
const { locale } = useI18n()
const text = ref('')
let frame = 0
function tick() {
  const ms = Date.now() - props.since
  text.value = ms < props.delay ? '' : runClockText(ms, locale.value)
  frame = requestAnimationFrame(tick)
}
onMounted(tick)
watch(() => props.since, () => { text.value = '' })
onBeforeUnmount(() => cancelAnimationFrame(frame))
</script>

<template>
  <span v-if="text" class="run-clock" aria-hidden="true">{{ text }}</span>
</template>

<style scoped>
.run-clock { font-variant-numeric: tabular-nums; white-space: nowrap; }
</style>
