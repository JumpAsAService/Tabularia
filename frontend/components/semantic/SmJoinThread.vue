<script setup lang="ts">
// The thread pulled from a column of the semantic model's canvas (composables/useJoinThread.ts), drawn
// over the cards: dotted while it is loose, whole once a row holds it. Its end goes to the row's dot in a
// tenth of a second and lets go as fast; in between it is the pointer's own place, never behind it. What
// cannot be known by looking is said over the card: why not, and whose join gives way.
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { getBezierPath, Position, useVueFlow } from '@vue-flow/core'
import { Ban, Replace } from 'lucide-vue-next'
import { useI18n } from 'vue-i18n'
import { easeOutExpo } from '~/composables/flowChain'
import { reducedMotion } from '~/composables/useNodeSlide'
import type { JoinThread } from '~/composables/useJoinThread'
import type { SmPoint } from '~/composables/semanticDesign'

const props = defineProps<{ thread: JoinThread; near: number }>()
const { t } = useI18n()
const { viewport, dimensions, findNode } = useVueFlow()
const { phase, from, start, loose, aim, spot } = props.thread

// ── the end's way to a dot, and back: what is left of it ──
const SNAP_MS = 130
const BACK_MS = 190
const NONE: SmPoint = { x: 0, y: 0 }
const left = shallowRef(NONE)
const end = computed<SmPoint>(() => (phase.value === 'back' ? start.value : spot.value ?? loose.value))
const tip = computed(() => ({ x: end.value.x + left.value.x, y: end.value.y + left.value.y }))
let frame = 0
function still() {
  cancelAnimationFrame(frame)
  left.value = NONE
}
function ease(way: SmPoint, ms: number, then?: () => void) {
  cancelAnimationFrame(frame)
  left.value = way
  let t0 = 0
  const step = (now: number) => {
    t0 ||= now
    const k = easeOutExpo((now - t0) / ms)
    left.value = { x: way.x * (1 - k), y: way.y * (1 - k) }
    if (k < 1) frame = requestAnimationFrame(step)
    else then?.()
  }
  frame = requestAnimationFrame(step)
}
// The end has jumped, to a dot or home, and nothing is drawn yet: it is shown where it was a moment ago.
watch([phase, spot], ([now, at], [was, before]) => {
  if (now === '' || (now === 'hand' && was !== 'hand')) return still()
  if (now === 'back' && was === 'back') return
  const seen = before ?? loose.value
  const way = { x: seen.x + left.value.x - end.value.x, y: seen.y + left.value.y - end.value.y }
  if (now === 'back') return ease(way, BACK_MS, () => { if (phase.value === 'back') props.thread.done() })
  // the same row, scrolled: the end is on its dot already
  if (reducedMotion() || (at && at.row === before?.row)) return still()
  ease(way, SNAP_MS)
}, { flush: 'sync' })
onBeforeUnmount(() => cancelAnimationFrame(frame))

const PLACE = { l: Position.Left, r: Position.Right }
const path = computed(() => {
  const side = from.value?.side ?? 'r'
  return getBezierPath({
    sourceX: start.value.x, sourceY: start.value.y, sourcePosition: PLACE[side],
    targetX: tip.value.x, targetY: tip.value.y, targetPosition: PLACE[spot.value?.side ?? (side === 'l' ? 'r' : 'l')],
  })[0]
})

const look = computed(() => (phase.value === 'hand' && spot.value ? 'held' : aim.value.says?.no && !home.value ? 'refused' : 'loose'))

// ── the words ──
/** Over the card it started from. A hand on its way out of it is told nothing, one that stops there is. */
const home = computed(() => aim.value.table !== null && aim.value.table === from.value?.table)
const stays = ref(false)
let timer: ReturnType<typeof setTimeout> | undefined
watch(() => (home.value ? aim.value.column ?? '' : null), (row) => {
  clearTimeout(timer)
  stays.value = false
  if (row !== null) timer = setTimeout(() => { stays.value = true }, 450)
})
onBeforeUnmount(() => clearTimeout(timer))
interface Note { icon?: 'ban' | 'gone'; text: string; bad: boolean; at: SmPoint; side: string }
const note = computed<Note | null>(() => {
  const { table, says } = aim.value
  const node = table === null || !says || (home.value && !stays.value) ? null : findNode(table)
  if (phase.value !== 'hand' || !node || !says) return null
  const text = t(says.key, says.params)
  const { x, y, zoom } = viewport.value
  // over the card, from its left edge unless it would go out of the canvas there; under it when it is at the top
  const long = Math.min(380, text.length * 6.6 + 44) * props.near * zoom
  const { x: nx, y: ny } = node.computedPosition
  const ends = nx * zoom + x + long > dimensions.value.width - 4
  const under = ny * zoom + y < 44
  return {
    icon: says.no ? 'ban' : says.gives ? 'gone' : undefined, text, bad: says.no,
    at: { x: nx + (ends ? node.dimensions.width : 0), y: ny + (under ? node.dimensions.height : 0) }, side: [ends && 'ends', under && 'under'].filter(Boolean).join(' '),
  }
})
// what was last said, while it fades
const said = shallowRef<Note>({ text: ' ', bad: false, at: NONE, side: '' })
watch(note, (now) => { if (now) said.value = now })
</script>

<template>
  <!-- Always there, and only shown: an element that comes or goes has every style of the page worked out
       again (LinkThread.vue). -->
  <svg class="sm-thread" :class="[look, phase]" :data-on="phase || undefined" aria-hidden="true">
    <path class="smt-dash" :d="path" /><path class="smt-line" :d="path" />
    <circle class="smt-dot" :cx="tip.x" :cy="tip.y" :r="4.5 * near" />
  </svg>
  <div
    class="sm-note" :class="[said.side, { bad: said.bad }]" :data-on="note ? '' : undefined" aria-hidden="true" data-testid="sm-note"
    :style="{ transform: `translate(${said.at.x}px, ${said.at.y}px) scale(${near})` }"
  >
    <span :data-icon="said.icon"><Ban class="smn-ban" :size="12" /><Replace class="smn-gone" :size="12" />{{ said.text }}</span>
  </div>
</template>

<style>
/* Not scoped: while a thread is held it is the cards, their rows and the joins that answer. */
.sm-thread { position: absolute; left: 0; top: 0; width: 1px; height: 1px; overflow: visible; pointer-events: none; z-index: 1001; --thread: var(--accent); }
.sm-thread:not([data-on]) { display: none; }
.sm-thread.refused { --thread: var(--danger); }
.sm-thread > path { fill: none; stroke: var(--thread); stroke-width: 2.2; stroke-linecap: round; transition: opacity 0.1s ease-out, stroke 0.12s ease-out; }
.smt-dash { stroke-dasharray: 1 7; }
.smt-line { opacity: 0; }
.sm-thread.held > .smt-line { opacity: 1; }
.sm-thread.held > .smt-dash { opacity: 0; }
.sm-thread.back { opacity: 0.75; }
.smt-dot { fill: var(--thread); transition: opacity 0.1s ease-out, fill 0.12s ease-out; }
.sm-thread.held .smt-dot { opacity: 0; } /* the row's own is there */

.sm-note { position: absolute; left: 0; top: 0; z-index: 1002; width: 0; height: 0; pointer-events: none; opacity: 0; transition: opacity 0.07s ease-out; }
.sm-note[data-on] { opacity: 1; transition: opacity 0.12s ease-out; }
.sm-note > span {
  position: absolute; left: -2px; bottom: 9px; width: max-content; max-width: 380px; padding: 4px 10px;
  border: 1px solid color-mix(in srgb, var(--accent) 55%, var(--border)); border-radius: 14px; background: var(--panel); box-shadow: var(--shadow-2);
  color: var(--text); font-size: 12px; line-height: 1.35;
}
.sm-note svg { display: none; margin-right: 6px; vertical-align: -2px; color: var(--accent); }
.sm-note.ends > span { left: auto; right: -2px; }
.sm-note.under > span { bottom: auto; top: 9px; }
.sm-note.bad > span { border-color: color-mix(in srgb, var(--danger) 60%, var(--border)); }
.sm-note.bad svg { color: var(--danger); }
.sm-note [data-icon="ban"] .smn-ban, .sm-note [data-icon="gone"] .smn-gone { display: inline-block; }

/* `data-linking` is on the canvas while a thread is held; `data-thread` and `data-under` are on a card, a row,
   a join, and there only then: what hangs on the first alone is looked for on every card, so it is little. */
/* the cards: who can take it stays as it is, the others step back */
.smc .vue-flow__node { transition: opacity 0.15s ease-out; }
.smc .vue-flow__node[data-thread="no"] { opacity: 0.36; }
.smc[data-linking] .vue-flow__pane, .smc .vue-flow__nodes [data-under], .smc .vue-flow__nodes [data-under] :is(button, .vue-flow__handle) { cursor: crosshair; }
.smc .vue-flow__nodes [data-under="no"], .smc .vue-flow__nodes [data-under="no"] :is(button, .vue-flow__handle) { cursor: not-allowed; }
/* a join or a card's edge passed over on the way offers nothing, nor do a row's buttons */
.smc[data-linking] :is(.vue-flow__edge, .smr-line) { pointer-events: none; }
.smc .vue-flow__node .col.ed[data-under] .acts { width: 0; overflow: hidden; opacity: 0; }
.smc .vue-flow__node .col.ed[data-under] .ty { display: inline; }
/* with no pointer that hovers every row shows them, so every row's step back */
@media (hover: none) { .smc[data-linking] .vue-flow__node .col.ed .acts { width: 0; overflow: hidden; opacity: 0; } .smc[data-linking] .vue-flow__node .col.ed .ty { display: inline; } }
.smc .vue-flow__node .col[data-under="no"] { background: none; }
/* the rows: those of the same name, and the one that holds the thread */
.smc .col { transition: background-color var(--dur-tint) ease-out; }
.smc .vue-flow__node .col[data-thread] { background: var(--tint-accent); }
.smc .vue-flow__node .col[data-thread="aim"] { box-shadow: inset 2px 0 0 var(--accent); }
/* their dots (SmCanvasNode.vue), and those of the others (`.vue-flow__nodes` is there for its weight: those of
   the card that is chosen go faint too) */
@media (hover: hover) and (pointer: fine) { .smc:not([data-linking]) .col.ed:hover .vue-flow__handle::after { scale: var(--near, 1); } }
.smc[data-linking] .vue-flow__nodes .vue-flow__node .col .vue-flow__handle { --dot: 25%; }
.smc[data-linking="soft"] .vue-flow__node .col .vue-flow__handle::after { transition: scale 0.12s var(--ease-out), background-color 0.15s ease-out, border-color 0.15s ease-out; }
@media (prefers-reduced-motion: reduce) { .smc[data-linking="soft"] .vue-flow__node .col .vue-flow__handle::after { transition: background-color 0.15s ease-out, border-color 0.15s ease-out; } }
.smc .vue-flow__nodes .vue-flow__node .col[data-thread] .vue-flow__handle { --dot: 100%; }
.smc .col[data-thread] .vue-flow__handle::after { scale: 1.45; }
.smc .col[data-thread="aim"] .vue-flow__handle::after { scale: 1.75; }
/* the join that gives way; over any other thing it may be saying */
.smc .vue-flow__edge[data-thread="out"] .vue-flow__edge-path { stroke: var(--warning) !important; stroke-width: 2 !important; stroke-dasharray: 2 6 !important; stroke-linecap: round; }
</style>
