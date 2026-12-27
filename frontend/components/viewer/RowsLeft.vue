<script setup lang="ts">
// What the filters took away, under them: a bar that shortens as the count arrives, and for a moment
// the piece just taken off, which then closes. It draws only a count of the filters on screen
// (composables/rowsLeft.ts); meanwhile the last one stays, quieter. No request of its own.
import { computed, onBeforeUnmount, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useFormat } from '~/composables/useFormat'
import { rowsBar, shareText, type Bar, type Left } from '~/composables/rowsLeft'

const props = defineProps<{ left: Left }>()
const { t } = useI18n()
const fmtx = useFormat()

const drawn = shallowRef<Bar | null>(null)
const bar = rowsBar((next) => { drawn.value = next }, {
  after: (ms, fn) => { const id = setTimeout(fn, ms); return () => clearTimeout(id) },
  // two frames: the first one paints what is there
  painted: (fn) => {
    let id = requestAnimationFrame(() => { id = requestAnimationFrame(fn) })
    return () => cancelAnimationFrame(id)
  },
  reduced: () => window.matchMedia('(prefers-reduced-motion: reduce)').matches,
})
watch(() => props.left, (left) => { if (import.meta.client) bar.take(left) }, { immediate: true })
onBeforeUnmount(bar.stop)

const line = computed(() => drawn.value && t('rowsLeft.line', {
  n: fmtx.count(drawn.value.rows), total: fmtx.count(drawn.value.total),
  share: shareText(drawn.value.rows, drawn.value.total, fmtx.locale.value),
}))
</script>

<template>
  <Transition name="rl">
    <div v-if="drawn" class="rl" :class="{ held: left.kind === 'hold', up: drawn.up, none: !drawn.rows }" :style="{ '--rl': drawn.share }">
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
.rl-track { position: relative; height: 6px; border-radius: 3px; overflow: hidden; background: var(--border-soft); }
.rl-track > span { position: absolute; inset: 0; transform-origin: left; transform: scaleX(var(--rl)); background: var(--accent); }
/* fewer rows: the fill shortens at once, what it left behind waits and closes */
.rl-kept { transition: transform 0.22s var(--ease-out); }
.rl-track > .rl-lost { opacity: 0.35; transition: transform 0.42s var(--ease-out) 0.25s; }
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
