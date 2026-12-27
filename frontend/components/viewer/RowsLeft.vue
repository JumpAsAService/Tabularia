<script setup lang="ts">
// What the filters took away, under them: a bar that shortens as the count arrives, and for a moment
// the piece just taken off, which then closes. It draws only a count of the filters on screen
// (composables/rowsLeft.ts); meanwhile the last one stays, quieter. No request of its own.
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useFormat } from '~/composables/useFormat'
import { barShare, shareText, type Left } from '~/composables/rowsLeft'

const props = defineProps<{ left: Left }>()
const { t } = useI18n()
const fmtx = useFormat()

const drawn = ref<{ rows: number; total: number } | null>(null)
const share = ref(1)
const up = ref(false) // rows coming back: the tint goes first, the fill follows
let frame = 0
let going: ReturnType<typeof setTimeout> | undefined
function stop() {
  clearTimeout(going)
  if (frame) cancelAnimationFrame(frame)
  frame = 0
}
function draw(to: number) {
  up.value = to > share.value
  share.value = to
}
watch(() => props.left, (left, before) => {
  // a filter is back while the full bar was about to leave: it stays
  clearTimeout(going)
  if (left.kind === 'hold') return
  if (before && JSON.stringify(left) === JSON.stringify(before)) return
  stop()
  if (left.kind === 'gone' || !import.meta.client) {
    drawn.value = null
    return
  }
  if (left.kind === 'full') {
    if (!drawn.value) return
    drawn.value = { rows: drawn.value.total, total: drawn.value.total }
    draw(1)
    // filled, then away: the time of the fill that follows the tint
    going = setTimeout(() => { drawn.value = null }, window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 0 : 800)
    return
  }
  const to = barShare(left.rows, left.total)
  if (drawn.value) draw(to)
  else {
    // the first filter: the bar is born full, then shows what is left (two frames: the full one is painted)
    share.value = 1
    frame = requestAnimationFrame(() => { frame = requestAnimationFrame(() => draw(to)) })
  }
  drawn.value = { rows: left.rows, total: left.total }
}, { immediate: true })
onBeforeUnmount(stop)

const line = computed(() => drawn.value && t('rowsLeft.line', {
  n: fmtx.count(drawn.value.rows), total: fmtx.count(drawn.value.total),
  share: shareText(drawn.value.rows, drawn.value.total, fmtx.locale.value),
}))
</script>

<template>
  <Transition name="rl">
    <div v-if="drawn" class="rl" :class="{ held: left.kind === 'hold', up, none: !drawn.rows }" :style="{ '--rl': share }">
      <div class="rl-track" aria-hidden="true">
        <span class="rl-lost" />
        <span class="rl-kept" />
      </div>
      <p class="rl-line">{{ line }}</p>
    </div>
  </Transition>
</template>

<style scoped>
.rl { margin-top: 10px; transition: opacity 0.15s ease-out; }
.rl.held { opacity: 0.6; transition-delay: 0.2s; }
.rl-track { position: relative; height: 4px; border-radius: 2px; overflow: hidden; background: var(--border-soft); }
.rl-track > span { position: absolute; inset: 0; transform-origin: left; transform: scaleX(var(--rl)); background: var(--accent); }
/* fewer rows: the fill shortens at once, what it left behind waits and closes */
.rl-kept { transition: transform 0.22s var(--ease-out); }
.rl-track > .rl-lost { opacity: 0.3; transition: transform 0.42s var(--ease-out) 0.25s; }
/* rows coming back: they are tinted first, then filled */
.up .rl-track > .rl-lost { transition: transform 0.22s var(--ease-out); }
.up .rl-kept { transition: transform 0.42s var(--ease-out) 0.25s; }
.rl-line { margin: 5px 0 0; font-size: 11.5px; color: var(--muted); font-variant-numeric: tabular-nums; overflow-wrap: anywhere; }
.none .rl-line { color: var(--warning); }
.rl-enter-active, .rl-leave-active { transition: opacity 0.18s ease-out; }
.rl-enter-from, .rl-leave-to { opacity: 0; }
@media (prefers-reduced-motion: reduce) {
  .rl-kept, .rl-track > .rl-lost, .up .rl-kept, .up .rl-track > .rl-lost { transition: none; }
  .rl-lost { display: none; }
}
</style>
