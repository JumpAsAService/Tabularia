<script setup lang="ts">
// The lines a node in the hand has fallen into (composables/useFlowGuides.ts), and how it looks while it
// is held: a little above the canvas, down on the row it is in line with. Always there and only shown, as
// the threads beside it: an element that comes or goes has the whole page's styles worked out again.
import { computed, reactive, watch } from 'vue'
import { useVueFlow } from '@vue-flow/core'
import type { FlowGuideLines } from '~/composables/useFlowGuides'

const props = defineProps<{ lines: FlowGuideLines | null }>()
const { viewport } = useVueFlow()
// as thin on the screen at every zoom; a hair more than a pixel, or on a dark ground one looks for it
const px = computed(() => 1 / viewport.value.zoom)

// one that goes fades where it was
const d = reactive({ row: '', column: '', step: '' })
watch(() => props.lines, (l) => {
  if (l?.row) d.row = `M${l.row.x1},${l.row.y1}H${l.row.x2}`
  if (l?.column) d.column = `M${l.column.x1},${l.column.y1}V${l.column.y2}`
  if (l?.step) {
    const { x1, x2, y1: y } = l.step
    const tick = 4 * px.value
    d.step = `M${x1},${y - tick}v${2 * tick}M${x1},${y}H${x2}M${x2},${y - tick}v${2 * tick}`
  }
}, { flush: 'sync' })
</script>

<template>
  <svg class="flow-guides" :style="{ strokeWidth: `${1.5 * px}px` }" aria-hidden="true">
    <path :d="d.row" :data-on="lines?.row ? '' : undefined" />
    <path :d="d.column" :data-on="lines?.column ? '' : undefined" />
    <path :d="d.step" :data-on="lines?.step ? '' : undefined" />
  </svg>
</template>

<style>
/* Not scoped: the node in the hand answers too. */
.flow-guides { position: absolute; left: 0; top: 0; width: 1px; height: 1px; overflow: visible; pointer-events: none; z-index: 1001; }
.flow-guides path { fill: none; stroke: var(--accent); opacity: 0; transition: opacity 0.08s linear; }
.flow-guides path[data-on] { opacity: 0.85; }

/* `translate`, a property of its own: Vue Flow's `transform`, which is the node's place, is not touched nor
   ever in transition. On the node inside, it would make a new measure for its handles, that would jump by the
   width of the border. The shadow is under the node, painted once: only its opacity changes. */
.canvas .vue-flow__node[data-lift] { transition: translate 0.12s var(--ease-out); }
.canvas .vue-flow__node[data-lift]:not([data-lift-bare])::before {
  content: ""; position: absolute; inset: 0; z-index: -1; pointer-events: none;
  border-radius: var(--radius); box-shadow: var(--shadow-2), var(--shadow-2), var(--shadow-2);
  transition: opacity 0.12s ease-out;
  @starting-style { opacity: 0; }
}
.canvas .vue-flow__node[data-lift="down"]::before { opacity: 0; transition-duration: 0.16s; }
@media (prefers-reduced-motion: no-preference) {
  /* a loop stays down: its steps are not inside its element, and would not rise with it */
  .canvas .vue-flow__node[data-lift="up"]:not(.vue-flow__node-foreach) { translate: 0 -3px; }
}
</style>
