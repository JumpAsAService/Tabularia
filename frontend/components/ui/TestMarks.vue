<script setup lang="ts">
// The tests on the nodes they check (composables/useTestMarks.ts): one small sign at the foot of each, a
// test tube with what came of it. Another corner and another sign than a run's (RunSteps.vue): a test that
// fails is not a step that breaks, and the node's own border stays as it is. What failed stays said, in
// words under the pointer or the focus; pressed, it opens the test in the panel.
//
// It lies over the nodes, in the canvas' own coordinates: no node has to know that tests exist.
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useVueFlow } from '@vue-flow/core'
import { TestTubeDiagonal } from 'lucide-vue-next'
import { useI18n } from 'vue-i18n'
import { ruleSummary } from '~/composables/flowTests'
import type { TestOutcome } from '~/composables/useFlows'
import type { TestsOnCanvas } from '~/composables/useTestMarks'

const props = defineProps<{ tests: TestsOnCanvas; name: (id: string) => string }>()
const emit = defineEmits<{ (e: 'open', test: number): void }>()
const { t } = useI18n()
const { findNode, viewport, dimensions } = useVueFlow()
const { marks, hits, pointed } = props.tests

// it keeps its size when the canvas is seen from afar (NodeWork.vue)
const near = computed(() => Math.min(2.4, Math.max(1, 0.95 / viewport.value.zoom)))
function boxOf(id: string) {
  const n = findNode(id)
  if (!n?.dimensions.width) return null
  const { x, y } = n.computedPosition
  return { x, y, width: n.dimensions.width, height: n.dimensions.height, loop: n.type === 'foreach' }
}
const at = (b: { x: number; y: number; width: number; height: number }) => ({ transform: `translate(${b.x}px, ${b.y}px)`, width: `${b.width}px`, height: `${b.height}px` })
const signs = computed(() => marks.value.flatMap((m) => { const box = boxOf(m.node); return box ? [{ ...m, box, hit: hits.has(m.node) }] : [] }))
const aim = computed(() => (pointed.value ? boxOf(pointed.value) : null))

// ── what failed, in words ──
const MOST = 3
const open = ref<string | null>(null)
watch(marks, (now) => { if (!now.some((m) => m.node === open.value && m.state === 'failed')) open.value = null }) // gone from under the pointer
// it lies over nodes one may want to read: Esc puts it away, and the pointer and the focus stay where they are
function putAway(e: KeyboardEvent) {
  if (e.key !== 'Escape' || e.defaultPrevented) return
  e.preventDefault()
  open.value = null
}
watch(() => !!open.value, (is) => { if (is) document.addEventListener('keydown', putAway); else document.removeEventListener('keydown', putAway) })
onBeforeUnmount(() => document.removeEventListener('keydown', putAway))
function wrong(o: TestOutcome): string[] {
  const found = (words: string, f?: string) => (f ? `${words} — ${t('flowTests.found', { found: f })}` : words)
  return [
    ...(o.error ? [o.error] : []),
    ...o.rules.filter((r) => !r.passed).map((r) => found(ruleSummary(r.rule, t), r.found)),
    ...(o.expected && !o.expected.passed ? [found(t('flowTests.sameAsExpected'), o.expected.found)] : []),
  ]
}
/** Over the sign, or to its left, where under it or to its right the canvas ends (or the map covers it). */
function side(b: { x: number; y: number; width: number; height: number }) {
  const { x, y, zoom } = viewport.value
  const right = b.x * zoom + x, foot = (b.y + b.height) * zoom + y
  const { width, height } = dimensions.value
  const map = right > width - 520 && foot > height - 270
  // to the left only if there is room for it there
  return { over: map || foot > height - 150, back: (map || right > width - 320) && (b.x + b.width) * zoom + x > 300 }
}
</script>

<template>
  <div class="tm" :style="{ '--near': near }">
    <Transition name="tm-aim"><div v-if="aim" :key="pointed!" class="tm-aim" :class="{ loop: aim.loop }" :style="at(aim)" aria-hidden="true" data-testid="test-aim" /></Transition>
    <TransitionGroup name="tm-one">
      <div v-for="s in signs" :key="s.node" class="tm-at" :class="[s.state, { loop: s.box.loop, open: open === s.node }]" :style="at(s.box)" :data-test-mark="s.node">
        <span v-if="s.hit" class="tm-beat" aria-hidden="true" />
        <button
          type="button" class="tm-sign nodrag nopan" :tabindex="s.state === 'failed' ? undefined : -1" :aria-hidden="s.state === 'failed' ? undefined : true"
          :aria-label="s.state === 'failed' ? t('testMarks.failed', { name: name(s.node), tests: s.failed.map((x) => x.outcome.name).join(', ') }) : undefined"
          @pointerenter="open = s.node" @pointerleave="open = null" @focus="open = s.node" @blur="open = null"
          @mousedown.stop @dblclick.stop @click.stop="s.state === 'failed' && emit('open', s.failed[0]!.id)"
        >
          <TestTubeDiagonal :size="13" :stroke-width="2" class="tm-tube" />
          <span v-if="s.of > 1" class="tm-of">{{ s.state === 'failed' ? t('testMarks.of', { n: s.failed.length, of: s.of }) : s.of }}</span>
          <span :key="s.state" class="tm-mark">
            <svg v-if="s.state !== 'asked'" width="10" height="10" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="4" stroke-linecap="round" stroke-linejoin="round">
              <path v-if="s.state === 'passed'" pathLength="1" d="M4 12.5 9.5 18 20 6.5" />
              <template v-else><path pathLength="1" d="M6 6 18 18" /><path pathLength="1" d="M18 6 6 18" /></template>
            </svg>
          </span>
        </button>
        <Transition name="tm-tip">
          <div v-if="s.state === 'failed' && open === s.node" class="tm-tip" :class="side(s.box)" aria-hidden="true" data-testid="test-tip">
            <div v-for="x in s.failed.slice(0, MOST)" :key="x.id" class="tm-test">
              <strong>{{ x.outcome.name }}</strong>
              <span v-for="(w, i) in wrong(x.outcome).slice(0, MOST)" :key="i">{{ w }}</span>
              <span v-if="wrong(x.outcome).length > MOST">{{ t('testMarks.moreRules', { n: wrong(x.outcome).length - MOST }, wrong(x.outcome).length - MOST) }}</span>
            </div>
            <span v-if="s.failed.length > MOST" class="tm-more">{{ t('testMarks.moreTests', { n: s.failed.length - MOST }, s.failed.length - MOST) }}</span>
          </div>
        </Transition>
      </div>
    </TransitionGroup>
  </div>
</template>

<style scoped>
.tm { position: absolute; left: 0; top: 0; width: 0; height: 0; z-index: 1001; pointer-events: none; }
.tm-at, .tm-aim { position: absolute; left: 0; top: 0; }
.tm-at { --tm: var(--muted); }
.tm-at.passed { --tm: var(--accent-2); }
.tm-at.failed { --tm: var(--danger); }
.tm-at.open { z-index: 1; }

/* on the node's foot, where a run has nothing to say */
.tm-sign {
  position: absolute; left: 10px; top: calc(100% - 5px); height: 20px; min-height: 0; margin: 0; padding: 0 3px 0 6px; display: inline-flex; align-items: center; gap: 4px;
  transform: scale(var(--near)); transform-origin: left 5px;
  border: 1px solid color-mix(in srgb, var(--tm) 60%, var(--border)); border-radius: 999px; background: var(--panel); box-shadow: var(--shadow-1);
  color: var(--text); font-size: 11px; font-weight: 500; line-height: 1; font-variant-numeric: tabular-nums; white-space: nowrap; transition: border-color 0.16s ease-out;
}
.tm-at.failed .tm-sign { pointer-events: auto; cursor: pointer; }
.tm-at.failed .tm-sign:hover { border-color: var(--danger); }
.tm-at.failed .tm-sign:active { transform: scale(var(--near)); }
.tm-sign:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
.tm-tube { flex: none; color: color-mix(in srgb, var(--tm) 70%, var(--text)); transition: color 0.16s ease-out; }
/* the empty circle of a test that has not answered, as in the list; what came of it takes its place */
.tm-mark { display: grid; place-items: center; width: 14px; height: 14px; border-radius: 50%; background: var(--tm); color: var(--panel); }
.asked .tm-mark { background: none; border: 1.5px dashed var(--muted); }
.tm-mark path { stroke-dasharray: 1; }

.tm-beat { display: none; }
/* the test under the pointer, in the list: its node, and nothing said of the others */
.tm-aim { border-radius: var(--radius); box-shadow: 0 0 0 calc(2.5px * var(--near)) var(--accent), 0 0 22px color-mix(in srgb, var(--accent) 40%, transparent); }
.tm-aim.loop { border-radius: 13px; }
.tm-aim-enter-active { transition: opacity 0.14s ease-out; }
.tm-aim-leave-active { transition: opacity 0.1s ease-out; }
.tm-aim-enter-from, .tm-aim-leave-to { opacity: 0; }

.tm-tip {
  position: absolute; left: 10px; top: calc(100% + 15px * var(--near) + 6px); width: max-content; max-width: 300px; padding: 9px 12px 10px; display: flex; flex-direction: column; gap: 8px;
  transform: scale(var(--near)); transform-origin: left top; border: 1px solid var(--border); border-radius: 10px; background: var(--panel); box-shadow: var(--shadow-2);
  color: var(--muted); font-size: 12px; line-height: 1.4; text-align: left;
}
.tm-tip.over { top: auto; bottom: calc(5px * var(--near) + 10px); transform-origin: left bottom; }
.tm-tip.back { left: auto; right: 0; transform-origin: right top; }
.tm-tip.over.back { transform-origin: right bottom; }
.tm-test { display: flex; flex-direction: column; gap: 2px; overflow-wrap: anywhere; }
.tm-test strong { color: var(--text); font-weight: 600; }
.tm-more { font-size: 11px; }
.tm-tip-enter-active { transition: opacity 0.14s ease-out; }
.tm-tip-leave-active { transition: opacity 0.1s ease-out; }
.tm-tip-enter-from, .tm-tip-leave-to { opacity: 0; }

.tm-one-enter-active { transition: opacity 0.12s ease-out; }
.tm-one-leave-active { transition: opacity 0.16s ease-out; }
.tm-one-enter-from, .tm-one-leave-to { opacity: 0; }

@keyframes tm-sign-in { from { opacity: 0; transform: scale(calc(var(--near) * 0.7)); } }
@keyframes tm-mark-in { from { opacity: 0; transform: scale(0.4); } }
@keyframes tm-draw { from { stroke-dashoffset: 1; } }
@keyframes tm-turn { to { rotate: 1turn; } }
@keyframes tm-beat { from { opacity: 0.95; } to { opacity: 0; transform: scale(1.07, 1.18); } }
@keyframes tm-nudge { 30% { scale: 1.16; } }
@media (prefers-reduced-motion: no-preference) {
  .tm-sign { animation: tm-sign-in 0.22s var(--ease-out) backwards; }
  /* tests that answer at once show no wait: their sign comes with the answer */
  .asked .tm-sign { animation-delay: 0.14s; }
  .asked .tm-mark { animation: tm-turn 1.6s linear infinite; }
  .passed .tm-mark, .failed .tm-mark { animation: tm-mark-in 0.22s var(--ease-out) backwards; }
  .tm-mark path { animation: tm-draw 0.2s var(--ease-out) 70ms backwards; }
  .tm-mark path + path { animation-delay: 150ms; }
  .tm-tip-enter-active { transition: opacity 0.14s ease-out, translate 0.18s var(--ease-out); }
  .tm-tip-enter-from { translate: 0 -4px; }
  .tm-tip.over.tm-tip-enter-from { translate: 0 4px; }
  /* the light has got here */
  .tm-beat {
    display: block; position: absolute; inset: -1px; border: 2px solid var(--danger); border-radius: var(--radius); opacity: 0;
    animation: tm-beat 0.46s var(--ease-out);
  }
  .tm-at.loop .tm-beat { border-radius: 13px; }
  .tm-beat + .tm-sign .tm-tube { animation: tm-nudge 0.34s ease-out; }
}
</style>
