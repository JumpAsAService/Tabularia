<script setup lang="ts">
// A run over the nodes it goes through (composables/useRunSteps.ts): one arc of light round each step
// at work, and on its border one small label that goes on saying where it is — in the queue, for how
// long, how many rows, written, broken. One place for all of it, and nothing under the node, where the
// next one may be.
//
// It lies over the nodes, in the canvas' own coordinates: no node has to know that a run exists, and a
// step that starts or ends redraws its own label and nothing else.
import { computed } from 'vue'
import { useVueFlow } from '@vue-flow/core'
import { Check, X } from 'lucide-vue-next'
import { useI18n } from 'vue-i18n'
import NodeSeconds from '~/components/nodes/NodeSeconds.vue'
import RunCount from '~/components/ui/RunCount.vue'
import { useFormat } from '~/composables/useFormat'
import { knownError } from '~/composables/knownErrors'
import type { RunOnCanvas } from '~/composables/useRunSteps'

const props = defineProps<{ run: RunOnCanvas }>()
const { t } = useI18n()
const fmt = useFormat()
const { findNode, viewport } = useVueFlow()

const boxes = computed(() => [...props.run.steps].flatMap(([id, step]) => {
  const n = findNode(id)
  if (!n?.dimensions.width || step.at) return []
  const { x, y } = n.computedPosition
  return [{ id, step, type: n.type, late: props.run.late.get(id) ?? 0, style: { transform: `translate(${x}px, ${y}px)`, width: `${n.dimensions.width}px`, height: `${n.dimensions.height}px` } }]
}))
// a label keeps its size when the canvas is seen from afar, as the sign of a node at work does (NodeWork.vue)
const near = computed(() => Math.min(2.4, Math.max(1, 0.95 / viewport.value.zoom)))
const rowsOf = (type: string | undefined, n: number) =>
  t(type === 'refresh' ? 'flowRun.read' : type === 'output' || type === 'operation' ? 'flowRun.wrote' : 'flowRun.rows', { n: fmt.count(n) }, n)
</script>

<template>
  <div class="run-steps" aria-hidden="true" :style="{ '--near': near }">
    <div
      v-for="b in boxes" :key="b.id" class="run-step" :class="[b.step.state, { loop: b.type === 'foreach' }]" :data-run-step="b.id"
      :style="[b.style, { '--late': `${b.late}ms` }]"
    >
      <Transition name="run-arc">
        <span v-if="b.step.state === 'work'" class="run-arc"><i /></span>
      </Transition>
      <span v-if="b.step.state === 'done' || b.step.state === 'failed'" class="run-beat" />
      <span class="run-label" :title="b.step.state === 'failed' ? knownError(b.step.error, t) : undefined">
        <template v-if="b.step.state === 'queued'">{{ t('flowRun.queued') }}</template>
        <template v-else-if="b.step.state === 'failed'">{{ t('flowRun.failed') }}</template>
        <template v-else>
          <RunCount v-if="b.step.rows !== null" v-slot="{ n }" :n="b.step.rows" :late="b.late">{{ rowsOf(b.step.state === 'done' ? b.type : undefined, n) }}</RunCount>
          <template v-if="b.step.state === 'work'"><span v-if="b.step.rows !== null" class="run-dot">·</span><NodeSeconds :since="b.step.since" /></template>
        </template>
        <span v-if="b.step.state === 'done'" class="run-mark"><Check :size="11" :stroke-width="3.2" /></span>
        <span v-else-if="b.step.state === 'failed'" class="run-mark"><X :size="11" :stroke-width="3.2" /></span>
      </span>
    </div>
  </div>
</template>

<style>
/* Not scoped: while a run goes it is the nodes and the edges that answer (`data-run`, useRunSteps.ts). */
.run-steps { position: absolute; left: 0; top: 0; width: 0; height: 0; z-index: 1000; pointer-events: none; --run: var(--accent-2); }
.run-step { position: absolute; left: 0; top: 0; }
.run-step.failed { --run: var(--danger); }

/* the light: a band round the node, cut out of a square that turns by transform alone */
.run-arc {
  position: absolute; inset: -3px; padding: 3px; border-radius: calc(var(--radius) + 3px); overflow: hidden; container-type: size;
  mask: linear-gradient(#000 0 0) content-box exclude, linear-gradient(#000 0 0);
  background: color-mix(in srgb, var(--run) 30%, transparent);
}
.run-step.loop .run-arc { border-radius: 15px; }
.run-arc > i {
  position: absolute; left: 50%; top: 50%; width: 143cqmax; height: 143cqmax; translate: -50% -50%;
  background: conic-gradient(transparent 0 52%, color-mix(in srgb, var(--run) 45%, transparent) 74%, var(--run) 92%, color-mix(in srgb, var(--run) 40%, var(--text)) 99%, transparent 100%);
}
.run-step.work::before {
  content: ''; position: absolute; inset: 0; border-radius: var(--radius); box-shadow: 0 0 26px color-mix(in srgb, var(--run) 34%, transparent);
}
.run-arc-leave-active { transition: opacity 0.16s ease-out; }
.run-arc-leave-to { opacity: 0; }

/* one label from the queue to the last row, on the border: its right end stays where it is */
.run-label {
  position: absolute; right: 8px; bottom: calc(100% - 6px); height: 20px; padding: 0 9px; display: inline-flex; align-items: center; gap: 5px;
  transform: scale(var(--near)); transform-origin: right bottom;
  border: 1px solid color-mix(in srgb, var(--run) 60%, var(--border)); border-radius: 999px; background: var(--panel); box-shadow: var(--shadow-1);
  color: var(--text); font-size: 11px; font-weight: 500; line-height: 1; font-variant-numeric: tabular-nums; white-space: nowrap;
}
.run-step.queued .run-label { border-style: dashed; color: var(--muted); }
.run-step.failed .run-label { border-color: var(--danger); color: var(--danger); pointer-events: auto; }
.run-label:has(> .run-mark) { padding-right: 3px; }
.run-mark { display: grid; place-items: center; width: 14px; height: 14px; border-radius: 50%; background: var(--run); color: var(--panel); }
.run-dot { color: var(--muted); }
/* the label says it: the node's own tick would be a second one in the same corner */
.canvas .vue-flow__node[data-run-label] :is(.node-tick:not(.node-cross), .node-mark-nocache) { visibility: hidden; }

/* what the run has not reached yet: it stands back, and comes forward */
.canvas .vue-flow__node { transition: opacity 0.2s ease-out; }
.canvas .vue-flow__node[data-run="wait"] { opacity: 0.5; transition: opacity 0.3s ease-out 0.3s; }
.canvas .vue-flow__node[data-run="wait"]:is(:hover, .selected, :focus-visible, .vue-flow__node-comment) { opacity: 1; transition: opacity 0.12s ease-out; }
/* the edges by their colour alone: each is as large as the canvas, an opacity of its own would be a layer each */
.canvas[data-run="on"] .vue-flow__edges { --edge: color-mix(in srgb, var(--muted) 36%, transparent); }
.canvas[data-run="on"] .vue-flow__edge[data-run="past"] { --edge: color-mix(in srgb, var(--accent-2) 52%, var(--muted)); }
.canvas[data-run="on"] .vue-flow__edge[data-run="now"] { --edge: var(--accent-2); }

@keyframes run-turn { to { rotate: 1turn; } }
@keyframes run-in { from { opacity: 0; } }
@keyframes run-label-in { from { opacity: 0; transform: scale(calc(var(--near) * 0.86)); } }
@keyframes run-mark-in { from { opacity: 0; transform: scale(0.4) rotate(-40deg); } }
@keyframes run-beat { from { opacity: 0.9; } to { opacity: 0; transform: scale(1.06, 1.16); } }
.run-beat { display: none; }
.run-label { animation: run-in 0.14s ease-out var(--late, 0ms) backwards; }
@media (prefers-reduced-motion: no-preference) {
  .run-arc { animation: run-in 0.2s ease-out var(--late, 0ms) backwards; }
  .run-arc > i { animation: run-turn 1.1s linear infinite; }
  .run-step.work::before { animation: run-in 0.5s ease-out var(--late, 0ms) backwards; }
  .run-label { animation: run-label-in 0.22s var(--ease-out) var(--late, 0ms) backwards; }
  .run-mark { animation: run-mark-in 0.3s var(--ease-spring) calc(var(--late, 0ms) + 40ms) backwards; }
  .run-beat {
    display: block; position: absolute; inset: -1px; border: 2px solid var(--run); border-radius: var(--radius); opacity: 0;
    animation: run-beat 0.46s var(--ease-out) var(--late, 0ms);
  }
}
/* nothing turns: the whole border is lit, still */
@media (prefers-reduced-motion: reduce) {
  .run-arc { background: var(--run); }
  .run-arc > i { display: none; }
  .canvas .vue-flow__node[data-run="wait"] { transition-duration: 0.12s; }
}
</style>
