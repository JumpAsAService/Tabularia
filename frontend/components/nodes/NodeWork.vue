<script setup lang="ts">
// The sign of a node at work, on the node itself (composables/nodeWork.ts): one arc of light going
// round its border; past two seconds, how long it has been and the way out, under it. As the answer
// comes the arc closes into the whole border and goes, while the node's foot takes its new numbers. An
// error leaves a cross, with what the engine said: the words are over the rows, which are of one node only.
import { computed, inject, onBeforeUnmount, ref, watch } from 'vue'
import { X } from 'lucide-vue-next'
import { useVueFlow } from '@vue-flow/core'
import NodeSeconds from '~/components/nodes/NodeSeconds.vue'
import { NODE_WORK_AFTER_MS, NODE_WORK_KEY, NODE_WORK_SLOW_MS } from '~/composables/nodeWork'

const props = defineProps<{ id: string }>()
const nodes = inject(NODE_WORK_KEY, new Map())
const work = computed(() => nodes.get(props.id))

const shown = ref(false)
const slow = ref(false)
let timers: ReturnType<typeof setTimeout>[] = []
function clear() { for (const t of timers) clearTimeout(t); timers = [] }
watch(work, (now) => {
  clear()
  if (!now || now.failed !== undefined) { shown.value = slow.value = false; return }
  if (now.done) { slow.value = false; return } // never shown: it is not shown now either
  // computed again while it was at work: the arc goes on, its seconds start over
  const gone = performance.now() - now.since
  slow.value = false
  if (!shown.value) timers.push(setTimeout(() => { shown.value = true }, Math.max(0, NODE_WORK_AFTER_MS - gone)))
  timers.push(setTimeout(() => { slow.value = true }, Math.max(0, NODE_WORK_SLOW_MS - gone)))
}, { immediate: true })
onBeforeUnmount(clear)

// a light, words and a target that keep their size when the canvas is seen from afar
const { viewport } = useVueFlow()
const near = computed(() => Math.min(2.6, Math.max(1, 0.95 / viewport.value.zoom)))
</script>

<template>
  <span v-if="shown && work" class="node-work" :class="{ done: work.done }" :style="{ '--near': near }" aria-hidden="true"><i /></span>
  <span v-if="work?.failed !== undefined" class="node-tick node-cross no-rows" data-testid="node-no-rows" :title="work.failed" role="img" :aria-label="$t('nodeWork.failed')"><X :size="11" :stroke-width="3" /></span>
  <Transition name="node-wait">
    <span v-if="shown && slow && work && !work.done" class="node-wait nodrag nopan" :style="{ '--near': near }">
      <NodeSeconds :since="work.since" />
      <!-- Esc does the same from the keyboard, and the bar over the rows has it too: no stop of the Tab key in every node -->
      <button v-if="work.cancel" type="button" tabindex="-1" data-testid="node-cancel" :aria-label="$t('nodeWork.cancel')" :title="$t('nodeWork.cancel')" @click.stop="work.cancel()" @dblclick.stop>
        <kbd>Esc</kbd><X :size="12" :stroke-width="2.6" aria-hidden="true" />
      </button>
    </span>
  </Transition>
</template>

<style>
/* Not scoped: it reads the node it is in. The band between the node's border and just outside it, cut
   out of a square of light that turns by transform alone. */
.node-work {
  position: absolute; inset: -1px; padding: calc(2.5px * var(--near, 1)); border-radius: calc(var(--radius) + 1px); overflow: hidden; pointer-events: none; container-type: size;
  --work: var(--node-accent, var(--accent));
  mask: linear-gradient(#000 0 0) content-box exclude, linear-gradient(#000 0 0);
  animation: node-work-in 0.18s ease-out;
}
/* the nodes whose own box is the measure: its inside starts after the border */
.node-join > .node-work, .node-cached > .node-work { inset: -2px -2px -2px -4px; }
.foreach-box > .node-work { inset: -2.5px; border-radius: 13px; --work: #f472b6; }
.node-work > i {
  position: absolute; left: 50%; top: 50%; width: 143cqmax; height: 143cqmax; translate: -50% -50%; /* it covers the corners at every angle */
  background: conic-gradient(transparent 0 45%, color-mix(in srgb, var(--work) 40%, transparent) 70%, var(--work) 90%, color-mix(in srgb, var(--work) 35%, var(--text)) 99%, transparent 100%);
}
/* the border it is on steps back while the light is there: on a chosen node the two are one colour
   (two :has(), not a :not() inside one: tests/grid-columns.test.mjs says what that costs every page) */
.vue-flow__node.selected .node:has(> .node-work):not(:has(> .node-work.done)) {
  border-color: color-mix(in srgb, var(--node-accent) 28%, var(--border));
  box-shadow: 0 0 18px color-mix(in srgb, var(--node-accent) 34%, transparent);
}
/* nor does what says «in the cache» (assets/main.css): green on green, it hid the light on a clear ground */
.node.node-cached:has(> .node-work) { outline-color: transparent; filter: none; }
.no-rows { --tick: var(--danger); }
.node-work.done > i { background: var(--work); }
.node-work.done { opacity: 0; }

.node-wait {
  position: absolute; top: 100%; right: 0; margin-top: 7px; z-index: 5;
  display: inline-flex; align-items: center; gap: 7px; padding: 2px 2px 2px 10px;
  transform: scale(var(--near)); transform-origin: top right;
  border: 1px solid var(--border); border-radius: 999px; background: var(--panel); box-shadow: var(--shadow-1);
  color: var(--muted); font-size: 11.5px; line-height: 1.4; font-variant-numeric: tabular-nums; white-space: nowrap; cursor: default;
}
.node-wait button {
  display: inline-flex; align-items: center; gap: 5px; min-height: 24px; padding: 3px 8px; border: 0; border-radius: 999px;
  background: var(--panel-2); box-shadow: none; color: var(--text); font-size: 11px; line-height: 1.3;
}
.node-wait button:hover { background: var(--border); }
.node-wait kbd { font: inherit; font-size: 10px; color: var(--muted); }
@media (hover: none) { .node-wait kbd { display: none; } }
.node-wait-enter-active { transition: opacity 0.16s ease-out; }
.node-wait-leave-active { transition: opacity 0.1s ease-out; }
.node-wait-enter-from, .node-wait-leave-to { opacity: 0; }

@keyframes node-work-in { from { opacity: 0; } }
@keyframes node-work-turn { to { rotate: 1turn; } }
@keyframes node-work-done { from, 45% { opacity: 1; } to { opacity: 0; } }
@keyframes node-foot-in { from { opacity: 0; transform: translateY(4px); } }
@media (prefers-reduced-motion: no-preference) {
  .node-work > i { animation: node-work-turn 1.1s linear infinite; }
  .node-work.done { animation: node-work-done 0.26s ease-out; }
  /* what the node has just been given comes up into its foot */
  .node:has(> .node-work.done) .node-stats > * { animation: node-foot-in 0.2s var(--ease-out) backwards; }
  .node-wait-enter-active { transition: opacity 0.16s ease-out, translate 0.2s var(--ease-out); }
  .node-wait-enter-from { translate: 0 -4px; }
}
/* nothing turns: the whole border is lit, still, for as long as it takes */
@media (prefers-reduced-motion: reduce) {
  .node-work > i { background: var(--work); opacity: 0.75; }
}
</style>
