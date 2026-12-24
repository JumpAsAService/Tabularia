<script setup lang="ts">
// The link that opens around a step held over it (composables/useFlowSplice.ts): two dashed threads,
// from the step before to the one in the hand and from there to the step after. They part from the
// link itself, in a tenth of a second, and then follow the hand. For a step that comes from the palette
// there is no node yet: its place is outlined. As the thread of LinkThread.vue, always there and only
// shown: an element that comes or goes has the whole page's styles worked out again.
import { computed, onBeforeUnmount, shallowRef, watch } from 'vue'
import { getBezierPath, Position, useVueFlow } from '@vue-flow/core'
import { easeOutExpo } from '~/composables/flowChain'
import { reducedMotion } from '~/composables/useNodeSlide'
import { SPLICE_MS, type SpliceOpen } from '~/composables/useFlowSplice'

const props = defineProps<{ open: SpliceOpen | null }>()
const { findEdge } = useVueFlow()

// from the link (0) to the step (1)
const k = shallowRef(1)
let frame = 0
watch(() => props.open?.edge, (now) => {
  cancelAnimationFrame(frame)
  if (!now || reducedMotion()) { k.value = 1; return }
  k.value = 0
  let t0 = 0
  const step = (t: number) => {
    t0 ||= t
    k.value = easeOutExpo((t - t0) / SPLICE_MS)
    if (k.value < 1) frame = requestAnimationFrame(step)
  }
  frame = requestAnimationFrame(step)
})
onBeforeUnmount(() => cancelAnimationFrame(frame))

const paths = computed(() => {
  const o = props.open
  const e = o && findEdge(o.edge)
  if (!o || !e) return ['', '']
  const to = (p: { x: number; y: number }) => ({ x: o.at.x + (p.x - o.at.x) * k.value, y: o.at.y + (p.y - o.at.y) * k.value })
  const [into, out] = [to(o.into), to(o.out)]
  const curve = (ax: number, ay: number, bx: number, by: number) =>
    getBezierPath({ sourceX: ax, sourceY: ay, sourcePosition: Position.Right, targetX: bx, targetY: by, targetPosition: Position.Left })[0]
  return [curve(e.sourceX, e.sourceY, into.x, into.y), curve(out.x, out.y, e.targetX, e.targetY)]
})
</script>

<template>
  <svg class="splice-thread" :data-on="open ? '' : undefined" aria-hidden="true"><path :d="paths[0]" /><path :d="paths[1]" /></svg>
  <div class="splice-slot" :data-on="open?.slot ? '' : undefined" :style="open?.slot && { transform: `translate(${open.slot.x}px, ${open.slot.y}px)`, width: `${open.slot.width}px`, height: `${open.slot.height}px` }" aria-hidden="true" />
</template>

<style>
/* Not scoped: the link and the step answer too. Under the nodes' own order, over the links. */
.splice-thread { position: absolute; left: 0; top: 0; width: 1px; height: 1px; overflow: visible; pointer-events: none; z-index: 1000; }
.splice-thread:not([data-on]), .splice-slot:not([data-on]) { display: none; }
.splice-thread path { fill: none; stroke: var(--accent); stroke-width: 2.2; stroke-linecap: round; stroke-dasharray: 1 7; }
.splice-slot {
  position: absolute; left: 0; top: 0; pointer-events: none; z-index: 0;
  border: 1.5px dashed var(--accent); border-radius: var(--radius); background: var(--tint-accent);
}
.canvas .vue-flow__edge[data-splice="open"] > :not(circle) { opacity: 0; }
.canvas .vue-flow__node[data-splice="in"] .node { border-color: var(--accent); box-shadow: 0 0 0 3px var(--tint-accent), var(--shadow-2); }
.canvas.splice-still :is(.vue-flow__edge, .edge-remove) { pointer-events: none; }
/* taken out with its neighbours joined: the shape it leaves, and the link that takes its place */
.splice-gone { position: absolute; left: 0; top: 0; pointer-events: none; }
.canvas .vue-flow__edge[data-splice="made"] .vue-flow__edge-path { stroke: var(--accent) !important; stroke-width: 2.4 !important; animation: none; }
</style>
