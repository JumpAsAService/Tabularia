<script lang="ts">
/** When a ghost was last taken off the screen: the page's own (EditorStage) hands over to the editor's. */
let leftAt = -Infinity
</script>

<script setup lang="ts">
// Where a flow is about to be: three steps joined by their links, breathing from the first to the
// last. Shown while a flow never seen before is on its way (FlowEditor), and in the picture of the
// editor drawn before its code is there (EditorStage). Past a short wait only, as every skeleton,
// unless another one was on screen until now.
import { onBeforeUnmount } from 'vue'
import { SKELETON_AFTER_MS } from '~/composables/useSkeleton'

const props = defineProps<{ now?: boolean }>()
const wait = import.meta.client && !props.now && performance.now() - leftAt > 300 ? SKELETON_AFTER_MS : 0
onBeforeUnmount(() => { leftAt = performance.now() })
</script>

<template>
  <div class="ghost" :style="{ '--wait': `${wait}ms` }" aria-hidden="true">
    <svg class="links" viewBox="0 0 660 132" fill="none">
      <path d="M170 40 C205 40 210 92 245 92" />
      <path d="M415 92 C450 92 455 40 490 40" />
    </svg>
    <div v-for="i in 3" :key="i" class="card" :class="`c${i}`"><i /><b /></div>
  </div>
</template>

<style scoped>
.ghost {
  position: absolute; left: 50%; top: 50%; width: 660px; height: 132px; margin: -66px 0 0 -330px;
  pointer-events: none; animation: ghost-wait var(--wait) step-end;
}
.links { position: absolute; inset: 0; width: 100%; height: 100%; }
.links path { stroke: var(--edge); stroke-width: 1.6; opacity: 0.55; }
.card {
  position: absolute; width: 170px; height: 66px; border: 1px solid var(--border);
  border-left: 3px solid color-mix(in srgb, var(--ghost, var(--accent)) 60%, var(--border)); border-radius: var(--radius);
  background: var(--panel); opacity: 0.65;
}
.card i, .card b { position: absolute; left: 11px; height: 9px; border-radius: 4px; background: var(--border); }
.card i { top: 13px; width: 78px; }
.card b { top: 42px; width: 118px; height: 7px; opacity: 0.7; }
.c1 { left: 0; top: 7px; --ghost: var(--accent-2); }
.c2 { left: 245px; top: 59px; }
.c3 { left: 490px; top: 7px; --ghost: var(--warning); }
@keyframes ghost-wait { from { opacity: 0; } }
@keyframes ghost-breathe { 50% { opacity: 0.95; } }
@media (prefers-reduced-motion: no-preference) {
  .card { animation: ghost-breathe 1.2s ease-in-out infinite; }
  .c2 { animation-delay: 0.16s; }
  .c3 { animation-delay: 0.32s; }
}
/* the canvas is narrower than the three of them */
@media (max-width: 1180px) { .ghost { scale: 0.75; } }
</style>
