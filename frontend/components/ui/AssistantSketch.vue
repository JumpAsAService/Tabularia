<script setup lang="ts">
// The assistant's work over the canvas while its turn goes on (composables/useAssistantSketch.ts): the
// steps it tries are drawn where they will be, dashed, with the thread from what they read; a light goes
// round the one it is trying, there or already on the canvas; what it changes and what it takes away
// carry a small sign. Applied, each drawing becomes its node on the spot; stopped, it is as it was.
//
// In the canvas' own coordinates, over the nodes, and never one of them: see assistantDraft.ts.
import { computed, watch } from 'vue'
import { getBezierPath, Position, useVueFlow } from '@vue-flow/core'
import { AlertTriangle, PencilLine, Trash2 } from 'lucide-vue-next'
import { useI18n } from 'vue-i18n'
import type { Sketch, SketchLink } from '~/composables/assistantDraft'
import type { AssistantOnCanvas } from '~/composables/useAssistantSketch'
import type { SketchWords } from '~/composables/useSketchWords'

const props = defineProps<{ sketch: AssistantOnCanvas; words: (s: Sketch) => SketchWords }>()
const { t } = useI18n()
const { findNode, viewport } = useVueFlow()
const { drawn, landing, pointed, sizes, boxOf, placeOf, lateOf } = props.sketch

// signs and lights keep their size when the canvas is seen from afar (NodeWork.vue)
const near = computed(() => Math.min(2.4, Math.max(1, 0.95 / viewport.value.zoom)))
const at = (b: { x: number; y: number }) => `translate(${b.x}px, ${b.y}px)`

const cards = computed(() => (drawn.value?.sketches ?? []).map((s) => ({
  s, ...props.words(s), beat: drawn.value!.beats.get(s.id), warned: drawn.value!.warned.has(s.id),
  wait: landing.value ? landing.value.late.get(s.id) ?? 0 : lateOf(s.key), style: { transform: at(placeOf(s)) },
})))

/** What is said of a node of the canvas: at work, to be changed, to go, its preview fails. */
const over = computed(() => {
  const d = drawn.value
  if (!d) return []
  const ids = new Set([...d.beats.keys(), ...d.changed, ...d.gone, ...d.warned])
  return [...ids].flatMap((id) => {
    if (props.sketch.sketchOf(id) || d.covered.has(id)) return []
    const b = boxOf(id)
    if (!b) return []
    const beat = d.beats.get(id)
    return [{
      id, beat: beat && !(beat.state === 'run' && props.sketch.busy(id)) ? beat : undefined, loop: findNode(id)?.type === 'foreach',
      sign: d.gone.has(id) ? 'gone' as const : d.warned.has(id) ? 'warned' as const : d.changed.has(id) ? 'changed' as const : null,
      style: { transform: at(b), width: `${b.width}px`, height: `${b.height}px` },
    }]
  })
})
const SIGN = { gone: Trash2, warned: AlertTriangle, changed: PencilLine }

// the size of a drawing is its words': read when they change, before it is seen
watch(cards, (now, was) => {
  if (landing.value || now.length === was?.length && now.every((c, i) => c.title === was[i]!.title && c.body === was[i]!.body && c.s.key === was[i]!.s.key)) return
  const next = new Map<string, { width: number; height: number }>()
  for (const el of document.querySelectorAll<HTMLElement>('.canvas [data-sketch]')) next.set(el.dataset.sketch!, { width: el.offsetWidth, height: el.offsetHeight })
  sizes.value = next
}, { flush: 'post' })

// ── the threads, from handle to handle as the edges they will be (FlowEdge.vue) ──
const HANDLE = 5.5 // half of a handle, which stands on the border
function endOf(id: string, side: 'out' | 'left' | 'right') {
  const s = props.sketch.sketchOf(id) ?? drawn.value?.sketches.find((x) => x.id === id)
  if (!s) {
    const n = findNode(id)
    const h = n?.handleBounds?.[side === 'out' ? 'source' : 'target']?.find((x) => (side === 'out' ? x.id !== 'seq-out' : x.id === side))
    return n && h ? { x: n.computedPosition.x + h.x + (side === 'out' ? h.width : 0), y: n.computedPosition.y + h.y + h.height / 2 } : null
  }
  const p = placeOf(s)
  const { width, height } = sizes.value.get(s.key) ?? { width: 170, height: 68 }
  const model = s.op.startsWith('model_')
  const share = side === 'right' ? 0.67 : side === 'out' ? (model ? 0.33 : 0.5) : model || s.kind === 'output' || s.op === 'join' || s.op === 'union' ? 0.33 : 0.5
  return side === 'out' ? { x: p.x + width + HANDLE, y: p.y + height * share } : { x: p.x - HANDLE, y: p.y + height * share }
}
const threads = computed(() => (drawn.value?.links ?? []).flatMap((l: SketchLink) => {
  const a = endOf(l.source, 'out'), b = endOf(l.target, l.side)
  if (!a || !b) return []
  const [d] = getBezierPath({ sourceX: a.x, sourceY: a.y, sourcePosition: Position.Right, targetX: b.x, targetY: b.y, targetPosition: Position.Left })
  const to = drawn.value!.sketches.find((s) => s.id === l.target)
  const wait = landing.value ? landing.value.late.get(l.target) ?? 0 : to ? lateOf(to.key) : 0
  const pad = 80 + Math.abs(b.x - a.x) // a thread that goes back bends far out of its two ends
  return [{ ...l, id: `ask-${l.key.replace(/\W/g, '_')}`, d, wait, cover: { x: Math.min(a.x, b.x) - pad, y: Math.min(a.y, b.y) - 40, width: Math.abs(b.x - a.x) + 2 * pad, height: Math.abs(b.y - a.y) + 80 } }]
}))

const aim = computed(() => {
  const b = pointed.value ? boxOf(pointed.value) : null
  return b && { transform: at(b), width: `${b.width}px`, height: `${b.height}px` }
})
</script>

<template>
  <div class="ask-layer" aria-hidden="true" :style="{ '--near': near }">
    <Transition name="ask">
      <div v-if="drawn" class="ask-all" :class="{ landing, on: landing?.on }" data-testid="assistant-sketch">
        <svg class="ask-threads">
          <g v-for="l in threads" :key="l.key" class="ask-link" :class="l.state" :style="{ '--late': `${l.wait}ms` }">
            <!-- a dashed line cannot be drawn by its dashes: a whole one uncovers it, from what is read to who reads it -->
            <mask :id="l.id" maskUnits="userSpaceOnUse" v-bind="l.cover"><path class="ask-cover" :d="l.d" pathLength="1" /></mask>
            <g :mask="`url(#${l.id})`"><path class="ask-thread" :d="l.d" /></g>
          </g>
        </svg>
        <div v-for="o in over" :key="o.id" class="ask-over" :class="[o.sign, { loop: o.loop }]" :style="o.style" :data-ask-over="o.id">
          <span v-if="o.beat" :key="o.beat.call" class="ask-ring" :class="o.beat.state"><i /></span>
          <Transition name="ask-sign">
            <span v-if="o.sign" :key="o.sign" class="ask-sign" :class="o.sign" :title="t(`assistantWork.${o.sign}`)"><component :is="SIGN[o.sign]" :size="11" :stroke-width="2.6" /></span>
          </Transition>
        </div>
        <TransitionGroup name="ask-one">
          <div v-for="c in cards" :key="c.s.key" class="ask-at" :style="[c.style, { '--late': `${c.wait}ms` }]">
            <div class="ask-card node" :class="{ broken: c.s.broken, trying: c.beat?.state === 'run' }" :style="{ '--node-accent': c.color }" :data-sketch="c.s.key" :data-sketch-node="c.s.id">
              <i class="ask-dot in" /><i class="ask-dot out" />
              <div class="node-title"><component :is="c.icon" :size="13" class="ask-icon" /> {{ c.title }}</div>
              <div class="node-body"><span class="ask-body" :class="{ mono: c.mono, muted: c.s.kind !== 'source' }">{{ c.body }}</span><span v-if="c.foot" class="ask-body muted">{{ c.foot }}</span></div>
              <span v-if="c.beat" :key="c.beat.call" class="ask-ring" :class="c.beat.state"><i /></span>
              <Transition name="ask-sign"><span v-if="c.warned" class="ask-sign warned" :title="t('assistantWork.warned')"><AlertTriangle :size="11" :stroke-width="2.6" /></span></Transition>
            </div>
          </div>
        </TransitionGroup>
      </div>
    </Transition>
    <Transition name="ask-aim"><div v-if="aim" :key="pointed!" class="ask-aim" :style="aim" /></Transition>
  </div>
</template>

<style>
/* Not scoped: the nodes and the edges that will go answer too (`data-ask`, useAssistantSketch.ts). */
.ask-layer, .ask-all { position: absolute; left: 0; top: 0; width: 0; height: 0; pointer-events: none; }
.ask-over, .ask-at, .ask-aim { position: absolute; left: 0; top: 0; z-index: 990; }

/* a node that is not there yet: the same shape, on paper */
.ask-card.node {
  position: relative; width: max-content; border: 1.5px dashed color-mix(in srgb, var(--node-accent) 62%, var(--border)); border-left: 3px dashed var(--node-accent);
  background: color-mix(in srgb, var(--panel) 82%, transparent); box-shadow: none; transition: border-color 0.2s ease-out;
}
.ask-card .node-title { background: none; border-bottom-style: dashed; }
.ask-icon { flex: none; color: var(--node-accent); }
.ask-body { display: block; max-width: 220px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.ask-body.mono { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 11.5px; }
.ask-dot { position: absolute; top: 50%; width: 7px; height: 7px; margin: -3.5px; border: 1.5px solid var(--accent); border-radius: 50%; background: var(--panel); }
.ask-dot.in { left: -1.5px; }
.ask-dot.out { right: -1px; }

/* the thread to it: under the nodes, where one that goes past a step would strike out its words */
.ask-threads { z-index: -1; position: absolute; left: 0; top: 0; width: 1px; height: 1px; overflow: visible; }
.ask-thread { fill: none; stroke: var(--accent); stroke-width: 1.8; stroke-dasharray: 6 5; }
.ask-cover { fill: none; stroke: #fff; stroke-width: 12; stroke-dasharray: 1; }

/* the light round what it is trying: a band cut out of a square that turns by transform alone (RunSteps.vue) */
.ask-ring {
  position: absolute; inset: -4px; padding: calc(2.5px * var(--near)); border-radius: calc(var(--radius) + 4px); overflow: hidden; container-type: size; --ask: var(--accent);
  mask: linear-gradient(#000 0 0) content-box exclude, linear-gradient(#000 0 0); background: color-mix(in srgb, var(--ask) 22%, transparent);
}
.ask-over.loop .ask-ring { border-radius: 16px; }
.ask-ring > i {
  position: absolute; left: 50%; top: 50%; width: 143cqmax; height: 143cqmax; translate: -50% -50%;
  background: conic-gradient(transparent 0 48%, color-mix(in srgb, var(--ask) 42%, transparent) 72%, var(--ask) 92%, color-mix(in srgb, var(--ask) 35%, var(--text)) 99%, transparent 100%);
}
.ask-ring.warn { --ask: var(--warning); }
.ask-ring.error { --ask: var(--danger); }
.ask-ring:not(.run) { opacity: 0; }
.ask-ring:not(.run) > i { background: var(--ask); }

/* what it changes, what it takes away, what does not work as it is */
.ask-over.changed::after {
  content: ''; position: absolute; inset: -4px; border: 1.5px dashed color-mix(in srgb, var(--accent) 75%, transparent); border-radius: calc(var(--radius) + 4px);
}
.ask-sign {
  position: absolute; top: -10px; left: 12px; z-index: 1; display: grid; place-items: center; width: 20px; height: 20px; border-radius: 50%; pointer-events: auto;
  transform: scale(var(--near)); transform-origin: left bottom; border: 1px solid var(--sign); background: var(--panel); color: var(--sign); --sign: var(--accent); box-shadow: var(--shadow-1);
}
.ask-sign.warned { --sign: var(--warning); }
.ask-sign.gone { --sign: var(--danger); }
.canvas .vue-flow__node[data-ask] { opacity: 0.35; transition: opacity 0.22s ease-out; }
/* another step is drawn in its place: it makes room, and a chosen node would lie over the drawing */
.canvas .vue-flow__node[data-ask="covered"] { opacity: 0; transition-duration: 0.14s; pointer-events: none !important; }
.canvas .vue-flow__edge[data-ask="covered"] { opacity: 0; transition: opacity 0.14s ease-out; }
.canvas .vue-flow__edge[data-ask="cut"] { --edge: color-mix(in srgb, var(--muted) 30%, transparent); }
.canvas .vue-flow__edge[data-ask="cut"] .vue-flow__edge-path { stroke-dasharray: 3 6; animation: none; }

/* the line of the list under the pointer */
.ask-aim { border-radius: var(--radius); box-shadow: 0 0 0 calc(2.5px * var(--near)) var(--accent), 0 0 22px color-mix(in srgb, var(--accent) 40%, transparent); }
.ask-aim-enter-active { transition: opacity 0.14s ease-out; }
.ask-aim-leave-active { transition: opacity 0.1s ease-out; }
.ask-aim-enter-from, .ask-aim-leave-to { opacity: 0; }

@keyframes ask-in { from { opacity: 0; } }
@keyframes ask-card-in { from { opacity: 0; transform: scale(0.92); } }
@keyframes ask-draw { from { stroke-dashoffset: 1; } }
@keyframes ask-turn { to { rotate: 1turn; } }
@keyframes ask-go { from { stroke-dashoffset: 11; } }
@keyframes ask-close { from, 40% { opacity: 1; } }
@keyframes ask-refused { from, 70% { opacity: 1; } }
@keyframes ask-sign-in { from { opacity: 0; transform: scale(calc(var(--near) * 0.5)); } }
@keyframes ask-shake { 20% { translate: -5px 0; } 40% { translate: 4px 0; } 60% { translate: -3px 0; } 80% { translate: 2px 0; } }
@keyframes ask-lost { from, 55% { opacity: 1; } to { opacity: 0; } }

.ask-card, .ask-ring.run { animation: ask-in 0.12s ease-out; }
.ask-ring.ok { animation: ask-close 0.26s ease-out; }
.ask-ring.warn { animation: ask-close 0.7s ease-out; }
.ask-ring.error { animation: ask-refused 1.5s ease-out; }
/* the call that would have made it was refused: it says so once and goes */
.ask-card.broken { border-color: var(--danger); opacity: 0; animation: ask-lost 0.62s ease-out; }
.ask-link.broken { opacity: 0; animation: ask-lost 0.4s ease-out; }
@media (prefers-reduced-motion: no-preference) {
  .ask-card { transform-origin: left center; animation: ask-card-in 0.24s var(--ease-out) calc(var(--late, 0ms) + 90ms) backwards; }
  .ask-cover { animation: ask-draw 0.26s cubic-bezier(0.3, 0.6, 0.35, 1) var(--late, 0ms) backwards; }
  .ask-link.try .ask-thread { animation: ask-go 0.5s linear infinite; }
  /* a call that is answered at once lights nothing on its way: its end is all there is to see */
  .ask-ring.run { animation: ask-in 0.2s ease-out calc(var(--late, 0ms) + 140ms) backwards; }
  .ask-ring > i { animation: ask-turn 1.15s linear infinite; }
  .ask-ring:not(.run) > i { animation: none; }
  .ask-sign { animation: ask-sign-in 0.28s var(--ease-spring); }
  .ask-card.broken { animation: ask-lost 0.62s ease-out, ask-shake 0.3s ease-out; }
  .ask-at { transition: transform 0.18s var(--ease-out); }
  .landing .ask-at { transition: none; }
}
@media (prefers-reduced-motion: reduce) {
  .ask-ring.run { background: var(--ask); }
  .ask-ring > i { display: none; }
  .ask-ring:not(.run) { background: var(--ask); }
}

/* the drawing lets go of the node it has become */
.landing :is(.ask-at, .ask-link) { transition: opacity 0.18s ease-out var(--late, 0ms); }
.landing.on :is(.ask-at, .ask-link) { opacity: 0; }

.ask-sign-leave-active { transition: opacity 0.12s ease-out; }
.ask-sign-leave-to { opacity: 0; }
.ask-one-leave-active { transition: opacity 0.18s ease-out; }
.ask-one-leave-to { opacity: 0; }
/* stopped, refused, not taken: the canvas is what it was */
.ask-leave-active { transition: opacity 0.15s ease-out; }
.ask-leave-to { opacity: 0; }
</style>
