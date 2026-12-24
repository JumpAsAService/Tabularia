<script setup lang="ts">
// The thread pulled from a handle, drawn on the canvas over the nodes (composables/useFlowLink.ts):
// dashed while it is loose, whole once something takes it. At a handle that takes it its end goes
// there in a tenth of a second, and lets go as fast; in between it is the pointer's own place, never
// behind it. What cannot be known by looking is said beside it: whose edge gives way, which input it
// is, why not, and what letting it go here does.
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { getBezierPath, Position, useVueFlow } from '@vue-flow/core'
import { Ban, Plus, Replace } from 'lucide-vue-next'
import { useI18n } from 'vue-i18n'
import { easeOutExpo } from '~/composables/flowChain'
import { reducedMotion } from '~/composables/useNodeSlide'
import type { FlowLink } from '~/composables/useFlowLink'

const props = defineProps<{ link: FlowLink; name: (id: string) => string; kind: (id: string) => string }>()
const { t } = useI18n()
const { viewport, dimensions, findEdge } = useVueFlow()
const { plan, phase, aim, start, home, end, far } = props.link

// ── the end's way to a handle, and back: what is left of it, gone in SNAP_MS ──
const SNAP_MS = 130
const BACK_MS = 190
const left = shallowRef({ x: 0, y: 0 })
const tip = computed(() => ({ x: end.value.x + left.value.x, y: end.value.y + left.value.y }))
let frame = 0
function ease(from: { x: number; y: number }, ms: number, then?: () => void) {
  cancelAnimationFrame(frame)
  left.value = from
  let t0 = 0
  const step = (now: number) => {
    t0 ||= now
    const k = easeOutExpo((now - t0) / ms)
    left.value = { x: from.x * (1 - k), y: from.y * (1 - k) }
    if (k < 1) frame = requestAnimationFrame(step)
    else then?.()
  }
  frame = requestAnimationFrame(step)
}
const spot = computed(() => (aim.value.kind === 'spot' ? aim.value.spot : null))
// before anything is drawn: the end has jumped, and the thread is shown where it was a moment ago
watch(spot, (now, was) => {
  if (phase.value !== 'hand' || reducedMotion()) { cancelAnimationFrame(frame); left.value = { x: 0, y: 0 }; return }
  const shown = { x: (was ?? props.link.loose.value).x + left.value.x, y: (was ?? props.link.loose.value).y + left.value.y }
  ease({ x: shown.x - end.value.x, y: shown.y - end.value.y }, SNAP_MS)
})
watch(phase, (now) => {
  if (now !== 'back') { if (now !== 'hand') { cancelAnimationFrame(frame); left.value = { x: 0, y: 0 } } return }
  const from = { x: tip.value.x - home.value.x, y: tip.value.y - home.value.y }
  props.link.loose.value = home.value
  ease(from, BACK_MS, () => { if (phase.value === 'back') props.link.done() })
})
onBeforeUnmount(() => cancelAnimationFrame(frame))

const path = computed(() => {
  const [a, b] = plan.value?.from.type === 'target' ? [tip.value, start.value] : [start.value, tip.value]
  return getBezierPath({ sourceX: a.x, sourceY: a.y, sourcePosition: Position.Right, targetX: b.x, targetY: b.y, targetPosition: Position.Left })[0]
})
// what is read or aimed at keeps its size when the canvas is seen from afar (NodeWork.vue)
const near = computed(() => Math.min(2.6, Math.max(1, 0.95 / viewport.value.zoom)))

const look = computed(() => (spot.value ? 'held' : aim.value.kind === 'refused' ? 'refused' : 'loose'))
/** Letting it go here makes a step: a plus at its end. */
const makes = computed(() => !!plan.value && !plan.value.seq && !plan.value.from.moving
  && (phase.value === 'wait' || (phase.value === 'hand' && aim.value.kind === 'void' && far.value)))

// ── the words ──
// what letting go in the void does is said to a hand that stops there, not to one passing by
const idle = ref(false)
let idleTimer: ReturnType<typeof setTimeout> | undefined
watch(() => makes.value && phase.value === 'hand', (on) => {
  clearTimeout(idleTimer)
  idle.value = false
  if (on) idleTimer = setTimeout(() => { idle.value = true }, 450)
})
onBeforeUnmount(() => clearTimeout(idleTimer))
const inputs = (node: string) => plan.value?.spots.filter((s) => s.node === node).length ?? 0
interface Note { icon?: 'ban' | 'plus' | 'gone'; text: string; bad?: boolean; at: { x: number; y: number }; side?: string }
const note = computed<Note | null>(() => {
  const p = plan.value
  if (!p || phase.value !== 'hand') return null // the keyboard's list says it itself
  const a = aim.value
  if (a.kind === 'void') return idle.value ? { icon: 'plus', text: t('flowLink.step'), at: tip.value, side: `below${tip.value.x * viewport.value.zoom + viewport.value.x > dimensions.value.width - 260 ? ' ends' : ''}` } : null
  if (a.kind === 'home') return null
  const node = p.bodies.find((n) => n.id === (a.kind === 'spot' ? a.spot.node : a.node))
  if (!node) return null
  const { x, y, zoom } = viewport.value
  // over the node, from the edge its handle is on, unless it would go out of the canvas there; under it when it is at the top
  const placed = (n: Pick<Note, 'icon' | 'text' | 'bad'>): Note => {
    const long = Math.min(380, n.text.length * 6.6 + 44) * near.value * zoom
    const [west, east] = [node.x * zoom + x, (node.x + node.width) * zoom + x]
    const ends = p.from.type === 'target' ? east - long > 4 : west + long > dimensions.value.width - 4
    const under = node.y * zoom + y < 44
    return { ...n, at: { x: node.x + (ends ? node.width : 0), y: node.y + (under ? node.height : 0) }, side: [ends && 'ends', under && 'under'].filter(Boolean).join(' ') }
  }
  if (a.kind === 'refused') return placed({ icon: 'ban', text: t(`flowLink.refused.${a.why}`), bad: true })
  const gone = a.spot.replaces ? findEdge(a.spot.replaces) : null
  // of two inputs, which: by its handle alone it is not told
  const which = p.from.type === 'source' && !p.seq && (a.spot.handle === 'right' || inputs(node.id) > 1)
    ? t(`flowLink.input.${props.kind(node.id)}.${a.spot.handle === 'right' ? 'right' : 'left'}`) : ''
  if (gone) return placed({ icon: 'gone', text: [which, t('flowLink.replaces', { name: props.name(gone.source) })].filter(Boolean).join(' · ') })
  return which ? placed({ text: which }) : null
})
// what was last said, while it fades
const said = shallowRef<Note>({ text: ' ', at: { x: 0, y: 0 } })
watch(note, (now) => { if (now) said.value = now })
</script>

<template>
  <!-- Always there, and only shown: an element or a text that comes or goes has every style of the page
       worked out again (the `:root:has()` of the sheets), and with 60 nodes that is frames lost each
       time the thread passes a node. The words stand beside the icons, not alone in an element of
       theirs, so that Vue changes the text there is instead of putting another in its place. -->
  <svg class="link-thread" :class="[look, phase, { seq: plan?.seq }]" :data-on="(plan && phase) || undefined" aria-hidden="true">
    <path class="lt-dash" :d="path" /><path class="lt-line" :d="path" />
    <g :transform="`translate(${tip.x} ${tip.y}) scale(${near})`">
      <g class="lt-end" :class="{ makes }">
        <circle class="lt-dot" r="4.5" />
        <g class="lt-plus"><circle r="10" /><path d="M-4.5 0H4.5M0 -4.5V4.5" /></g>
      </g>
    </g>
  </svg>
  <div class="link-note" :class="[said.side, { bad: said.bad }]" :data-on="note ? '' : undefined" :style="{ transform: `translate(${(note ?? said).at.x}px, ${(note ?? said).at.y}px) scale(${near})` }" :aria-hidden="!note" data-testid="link-note">
    <span :data-icon="said.icon">
      <Ban class="ln-ban" :size="12" aria-hidden="true" /><Plus class="ln-plus" :size="12" aria-hidden="true" /><Replace class="ln-gone" :size="12" aria-hidden="true" />
      {{ said.text }}
    </span>
  </div>
</template>

<style>
/* Not scoped: while a thread is held it is the nodes, the handles and the edges that answer. */
.link-thread:not([data-on]) { display: none; }
.link-thread { position: absolute; left: 0; top: 0; width: 1px; height: 1px; overflow: visible; pointer-events: none; z-index: 1001; --thread: var(--accent); }
.link-thread.seq { --thread: #c084fc; }
.link-thread.refused { --thread: var(--danger); }
.link-thread > path { fill: none; stroke: var(--thread); stroke-width: 2.2; stroke-linecap: round; transition: opacity 0.1s ease-out, stroke 0.12s ease-out; }
.lt-dash { stroke-dasharray: 1 7; }
.lt-line { opacity: 0; }
.link-thread:is(.held, .wait) > .lt-line { opacity: 1; }
.link-thread:is(.held, .wait) > .lt-dash { opacity: 0; }
.link-thread.back { opacity: 0.75; }
.lt-dot { fill: var(--thread); transition: opacity 0.1s ease-out, fill 0.12s ease-out; }
.link-thread.held .lt-dot { opacity: 0; } /* the handle is there */
.lt-plus { opacity: 0; transform: scale(0.6); transition: opacity 0.1s ease-out, transform 0.16s var(--ease-out); }
.lt-plus circle { fill: var(--thread); }
.lt-plus path { stroke: var(--bg); stroke-width: 2; stroke-linecap: round; }
.lt-end.makes .lt-plus { opacity: 1; transform: none; }
.lt-end.makes .lt-dot { opacity: 0; }

.link-note { position: absolute; left: 0; top: 0; z-index: 1002; width: 0; height: 0; pointer-events: none; opacity: 0; transition: opacity 0.07s ease-out; }
.link-note[data-on] { opacity: 1; transition: opacity 0.12s ease-out; }
.link-note > span {
  position: absolute; left: -2px; bottom: 9px; width: max-content; max-width: 380px; overflow: hidden; padding: 4px 10px; text-overflow: ellipsis; white-space: nowrap;
  border: 1px solid color-mix(in srgb, var(--accent) 55%, var(--border)); border-radius: 999px; background: var(--panel); box-shadow: var(--shadow-2);
  color: var(--text); font-size: 12px; line-height: 1.35;
}
.link-note svg { margin-right: 6px; vertical-align: -2px; color: var(--accent); }
.link-note.ends > span { left: auto; right: -2px; }
.link-note.under > span { bottom: auto; top: 9px; }
.link-note.below > span { left: 16px; bottom: auto; top: 12px; }
.link-note.below.ends > span { left: auto; right: 16px; }
.link-note.bad > span { border-color: color-mix(in srgb, var(--danger) 60%, var(--border)); }
.link-note.bad svg { color: var(--danger); }
.link-note svg { display: none; }
.link-note [data-icon="ban"] .ln-ban, .link-note [data-icon="plus"] .ln-plus, .link-note [data-icon="gone"] .ln-gone { display: inline-block; }

/* the nodes: who may take it stays as it is, the others step back */
.canvas .vue-flow__node { transition: opacity 0.15s ease-out; }
/* what may take it is lit whatever else had it stand back, a run that has not reached it or a node one is
   inside of (`.vue-flow__nodes` is there for its weight over theirs) */
.canvas.linking .vue-flow__nodes .vue-flow__node { transition: opacity 0.15s ease-out; }
.canvas.linking .vue-flow__nodes .vue-flow__node:not([data-link="no"]) { opacity: 1; }
.canvas.linking .vue-flow__nodes .vue-flow__node[data-link="no"] { opacity: 0.36; }
.canvas.linking .vue-flow__node[data-link="aim"] .node { border-color: var(--accent); box-shadow: 0 0 0 3px var(--tint-accent), var(--shadow-2); }
.canvas.linking .vue-flow__node[data-link="aim"] .foreach-box { box-shadow: 0 0 0 3px var(--tint-accent); }
.canvas.linking :is(.vue-flow__pane, .vue-flow__node) { cursor: crosshair; }
/* the handles: the ones it may end at grow, the rest are out of the way. `scale` alone: their
   `transform` is their place on the border. Under the pointer they would only grow twice. */
.canvas .vue-flow__handle { transition: transform 0.12s, scale 0.15s var(--ease-out), opacity 0.15s ease-out, box-shadow 0.15s ease-out; }
.canvas.linking .vue-flow__handle:not([data-link="from"]) { pointer-events: none; }
.canvas.linking .vue-flow__handle:not([data-link]) { opacity: 0.25; }
.canvas.linking .vue-flow__handle[data-link="ok"] { scale: 1.45; box-shadow: 0 0 0 3px color-mix(in srgb, var(--accent) 24%, transparent); }
.canvas.linking .vue-flow__handle[data-link="aim"] { scale: 1.75; box-shadow: 0 0 0 4px color-mix(in srgb, var(--accent) 40%, transparent); }
.canvas.linking .vue-flow__handle[data-link="from"] { box-shadow: 0 0 0 3px color-mix(in srgb, var(--accent) 34%, transparent); }
/* an edge passed over on the way offers nothing */
.canvas.linking .vue-flow__edge { pointer-events: none; }
.canvas.linking :is(.edge-grip, .edge-remove).is-visible { opacity: 0; pointer-events: none; }
/* the edges: colour alone (each is as large as the canvas: an opacity of its own would be a layer each) */
.canvas.linking .vue-flow__edges { --edge: color-mix(in srgb, var(--muted) 34%, transparent); --cache-ring: color-mix(in srgb, var(--muted) 34%, transparent); }
.canvas .vue-flow__edge[data-link="moving"] > :not(circle) { opacity: 0; }
/* over any other thing the edge may be saying (read from the cache, selected, running) */
.canvas.linking .vue-flow__edge[data-link="out"] .vue-flow__edge-path { stroke: var(--warning) !important; stroke-width: 2 !important; stroke-dasharray: 2 6 !important; stroke-linecap: round; animation: none !important; }
@media (prefers-reduced-motion: reduce) {
  .canvas .vue-flow__handle { transition: opacity 0.12s ease-out; }
  .lt-plus { transform: none; transition: opacity 0.1s ease-out; }
}
</style>
