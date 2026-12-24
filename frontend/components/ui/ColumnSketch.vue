<script setup lang="ts">
// A column's shape under its name in the data grid (composables/columnSketch.ts makes it from the
// rows the table has). Under the pointer a bar says what it holds; where the surface can filter,
// dragging along the bars keeps their stretch, and a press on a value keeps that value. When the
// table shows a part of its rows the bars are hollow, and the filter is said in full and waits for
// a yes: what is asked is of every row, the bars are not.
//
// Not read out: the column's profile (Enter on its name) says the same figures in words, of more rows.
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { usePopover } from '~/composables/usePopover'
import { shareText, type GridColumn } from '~/composables/previewGrid'
import { barAt, barsPath, dateEnds, sameSketch, sketchRange, type Sketch, type SketchEnd, type SketchRange, type SketchWords } from '~/composables/columnSketch'

const props = defineProps<{
  col: GridColumn
  sketch: Sketch | null
  /** the room it has in its column (px) */
  width: number
  /** figures are on the right of their column, and so is their shape */
  num?: boolean
  /** of a part of the rows */
  partial?: boolean
  /** just turned on: the place in the row of the columns that rise one after the other */
  rise?: number | null
  /** the header is of a table with room for a few rows only */
  low?: boolean
  /** what a press or a drag can ask, and whether it is being asked */
  picks?: boolean
  ranges?: boolean
  waiting?: boolean
  // (of any column, `col` among what they take: made one by one they would be new at every
  // drawing of the grid, and each shape would be drawn again at every key)
  /** a bar's end and a value, as the column writes them */
  endText: (v: SketchEnd, c: GridColumn) => string
  valueText: (v: unknown, c: GridColumn) => string
  /** can the rows of this value be asked for? */
  takes: (v: unknown) => boolean
  /** how many of the rows it is of a stretch keeps */
  keeps: (c: GridColumn, r: SketchRange, a: number, b: number) => number
}>()
const emit = defineEmits<{ (e: 'range', r: SketchRange): void; (e: 'pick', value: unknown): void }>()
const { t, locale } = useI18n()

const H = computed(() => (props.low ? 18 : 30))
const MAX_W = 190
const NULL_W = 5 // the nulls' own bar, apart from the others
const bars = computed(() => (props.sketch?.kind === 'bars' ? props.sketch : null))
const parts = computed(() => (props.sketch?.kind === 'parts' ? props.sketch : null))
const words = computed(() => (props.sketch && !bars.value && !parts.value ? props.sketch as SketchWords : null))
const w = computed(() => Math.max(20, Math.min(MAX_W, props.width) - (bars.value?.nulls ? NULL_W + 4 : 0)))
const path = computed(() => (bars.value ? barsPath(bars.value.counts, w.value, H.value) : ''))
const nullsTall = computed(() => (bars.value?.nulls ? Math.max(1.5, Math.min(1, bars.value.nulls / Math.max(1, ...bars.value.counts)) * H.value) : 0))
const n = (x: number) => x.toLocaleString(locale.value)
const wordsText = computed(() => {
  const s = words.value
  if (!s) return ''
  return s.kind === 'empty' ? t('gridSketch.empty') : s.distinct === s.of - s.nulls ? t('gridSketch.allDistinct') : t('gridSketch.distinct', { n: n(s.distinct) }, s.distinct)
})
const rows = (x: number) => `${t('dataGrid.rows', { n: n(x) }, x)} · ${shareText(x, props.sketch?.of ?? 0, locale.value)}`

// ── what is under the pointer, or in the hand ──
const box = ref<HTMLElement | null>(null)
const at = ref(-1) // the bar (or the part) under the pointer
const held = ref<{ a: number; b: number } | null>(null) // the stretch that is lit
const card = ref<{ left: number; top: number } | null>(null)
// in the hand; said in full, waiting for a yes; asked, lit until the answer comes and no longer in the hand
const phase = ref<'' | 'drag' | 'asking' | 'sent'>('')
const asking = computed(() => phase.value === 'asking')
function drop() {
  phase.value = ''
  held.value = null
  at.value = -1
  card.value = null
}
// other rows, another shape: it comes in at once with a short fade, not from the shape before (one
// column's values do not become another's, and a filter's answer is read, not watched)
watch(() => props.sketch, (now, was) => {
  const same = sameSketch(now, was)
  if (!same || phase.value === 'sent') drop()
  if (now && was && !same) box.value?.animate([{ opacity: 0.2 }, { opacity: 1 }], { duration: 160, easing: 'ease-out' })
}, { flush: 'post' })
/** Asked: lit until the table it asks for is here, or is refused, or was not to be asked at all. */
async function sent(ask: () => void) {
  phase.value = 'sent'
  card.value = null
  ask()
  await nextTick()
  if (phase.value === 'sent' && !props.waiting) drop()
}
watch(() => props.waiting, (now) => { if (!now && phase.value === 'sent') drop() })
const lit = computed(() => {
  const s = bars.value
  if (!s) return null
  const [a, b] = held.value ? [Math.min(held.value.a, held.value.b), Math.max(held.value.a, held.value.b)] : [at.value, at.value]
  if (a < 0) return null
  const step = w.value / s.counts.length
  return { x: a * step, w: (b - a + 1) * step, clip: `inset(0 ${(w.value - (b + 1) * step).toFixed(2)}px 0 ${(a * step).toFixed(2)}px)` }
})
function rangeText(r: SketchRange): string {
  const cut = bars.value?.cut
  const end = (v: SketchEnd) => (cut ? dateEnds(String(v), String(v), cut)[0] : props.endText(v, props.col))
  if (r.lo === null) return t('gridSketch.upTo', { b: end(r.hi!) })
  if (r.hi === null) return t(typeof r.lo === 'string' ? 'gridSketch.andAfter' : 'gridSketch.andUp', { a: end(r.lo) })
  const [a, b] = cut ? dateEnds(String(r.lo), String(r.hi), cut) : [end(r.lo), end(r.hi)]
  return a === b ? a : t('gridSketch.fromTo', { a, b })
}
const kept = () => props.keeps(props.col, range.value!, held.value!.a, held.value!.b)
const range = computed(() => (bars.value && held.value ? sketchRange(bars.value, held.value.a, held.value.b) : null))
const said = computed<{ what: string; much: string } | null>(() => {
  const b = bars.value
  if (b && held.value && range.value) {
    const all = range.value.lo === null && range.value.hi === null
    return { what: all ? t('gridSketch.all') : rangeText(range.value), much: rows(kept()) }
  }
  if (b && at.value >= 0) return { what: rangeText({ lo: b.from[at.value]!, hi: b.to[at.value]! }), much: rows(b.counts[at.value]!) }
  const p = parts.value
  if (!p || at.value < 0) return null
  const one = p.parts[at.value]
  if (one) return { what: props.valueText(one.value, props.col), much: rows(one.n) }
  return p.others && at.value === p.parts.length ? { what: t('gridSketch.others', { n: n(p.distinct - p.parts.length) }, p.distinct - p.parts.length), much: rows(p.others) } : { what: '∅', much: rows(p.nulls) }
})
/** Under the header, along the pointer, and never out of the window. */
const CARD_W = 236
function place(x: number) {
  const r = box.value!.getBoundingClientRect()
  card.value = { left: Math.round(Math.max(8, Math.min(x - 24, window.innerWidth - CARD_W - 8))), top: Math.round(r.bottom + 10) }
}
function leave() {
  if (phase.value) return
  at.value = -1
  card.value = null
}

// a table scrolled under the card: it would be on another column
function onScroll(e: Event) {
  if (phase.value !== 'drag' && (e.target as Node).contains(box.value)) drop()
}
watch(card, (now, was) => { if (!!now !== !!was) window[now ? 'addEventListener' : 'removeEventListener']('scroll', onScroll, true) })
onBeforeUnmount(() => window.removeEventListener('scroll', onScroll, true))

// ── the bars: a drag, or a press on one ──
const svg = ref<SVGSVGElement | null>(null)
const barUnder = (e: PointerEvent) => barAt(e.clientX - svg.value!.getBoundingClientRect().left, w.value, bars.value!.counts.length)
function onMove(e: PointerEvent) {
  if (!bars.value || (phase.value && phase.value !== 'drag')) return
  const i = barUnder(e)
  if (held.value) { if (i !== held.value.b) held.value = { a: held.value.a, b: i } } else at.value = i
  place(e.clientX)
}
function onDown(e: PointerEvent) {
  if (!props.ranges || e.button !== 0 || asking.value) return
  e.preventDefault() // no text is selected, the focus stays where it is
  svg.value!.setPointerCapture(e.pointerId)
  const i = barUnder(e)
  phase.value = 'drag'
  held.value = { a: i, b: i }
  place(e.clientX)
}
function onUp() {
  if (phase.value !== 'drag') return
  const r = range.value!
  // the whole width is no filter, a stretch with nothing in it empties the table for nothing
  if ((r.lo === null && r.hi === null) || (!props.partial && !kept())) { drop(); return }
  if (props.partial) { phase.value = 'asking'; return }
  void sent(() => emit('range', r))
}
function onCancel() {
  if (phase.value === 'drag') drop()
}
/** Esc in the middle of a drag: nothing is asked. */
function onEsc(e: KeyboardEvent) {
  if (e.key !== 'Escape') return
  e.preventDefault()
  e.stopPropagation()
  onCancel()
}
watch(phase, (now, was) => { if (now === 'drag' || was === 'drag') window[now === 'drag' ? 'addEventListener' : 'removeEventListener']('keydown', onEsc as EventListener, true) })
onBeforeUnmount(() => window.removeEventListener('keydown', onEsc as EventListener, true))

// ── a value ──
function pick(i: number, e: MouseEvent) {
  const { value } = parts.value!.parts[i]!
  if (!props.picks || !props.takes(value) || phase.value === 'sent') return
  at.value = i
  if (!props.partial) { void sent(() => emit('pick', value)); return }
  place(e.clientX)
  phase.value = 'asking'
}
function over(i: number, e: PointerEvent) {
  if (phase.value) return
  at.value = i
  place(e.clientX)
}

// ── a part of the rows: said in full, and waits ──
const cardEl = ref<HTMLElement | null>(null)
usePopover(asking, cardEl, drop, { opener: () => box.value })
function yes() {
  const r = range.value
  const value = parts.value?.parts[at.value]?.value
  void sent(() => (bars.value ? emit('range', r!) : emit('pick', value)))
}
</script>

<template>
  <div
    ref="box" class="cs" :class="{ num, partial, low, ranges, picks, rises: rise != null, wait: !sketch }" :style="{ height: `${H}px`, '--at': rise ?? 0 }"
    title="" aria-hidden="true" @pointerleave="leave" @mousedown.prevent @click.stop
  >
    <template v-if="bars">
      <span v-if="bars.nulls" class="cs-nulls" :style="{ width: `${NULL_W}px`, height: `${nullsTall}px` }" />
      <svg
        ref="svg" class="cs-bars" :class="{ lit }" :width="w" :height="H" :viewBox="`0 0 ${w} ${H}`"
        @pointermove="onMove" @pointerdown="onDown" @pointerup="onUp" @pointercancel="onCancel"
      >
        <rect v-if="lit" class="cs-band" :x="lit.x" y="0" :width="lit.w" :height="H" />
        <g class="cs-grow">
          <path class="cs-path" :d="path" />
          <path v-if="lit" class="cs-path on" :d="path" :style="{ clipPath: lit.clip }" />
        </g>
      </svg>
    </template>
    <div v-else-if="parts" class="cs-parts">
      <p class="cs-top"><span>{{ valueText((parts.parts[at] ?? parts.parts[0])!.value, col) }}</span> {{ shareText((parts.parts[at] ?? parts.parts[0])!.n, parts.of, locale) }}</p>
      <div class="cs-row cs-grow">
        <!-- (not buttons: nothing in here takes the focus, the cell that has it keeps it) -->
        <span
          v-for="(p, i) in parts.parts" :key="i" class="cs-part" :class="{ on: i === at, takes: takes(p.value) }" :style="{ flexGrow: p.n, '--i': i }"
          @pointerenter="over(i, $event)" @click="pick(i, $event)"
        />
        <span v-if="parts.others" class="cs-part others" :style="{ flexGrow: parts.others }" @pointerenter="over(parts.parts.length, $event)" />
        <span v-if="parts.nulls" class="cs-part nulls" :style="{ flexGrow: parts.nulls }" @pointerenter="over(parts.parts.length + 1, $event)" />
      </div>
    </div>
    <p v-else-if="words" class="cs-words" :title="width < 90 ? wordsText : undefined">{{ wordsText }}</p>

    <Teleport to="body">
      <div
        v-if="card && said" ref="cardEl" class="cs-card" :class="{ asking }" :style="{ transform: `translate(${card.left}px, ${card.top}px)` }"
        :role="asking ? 'dialog' : undefined" :aria-label="asking ? $t('gridSketch.ask') : undefined"
      >
        <p v-if="asking" class="cs-name">{{ col.name }}</p>
        <p class="cs-what">{{ said.what }}</p>
        <p class="cs-much">{{ said.much }}</p>
        <template v-if="asking">
          <p class="cs-note">{{ $t('gridSketch.askNote', { n: n(sketch!.of) }) }}</p>
          <div class="cs-acts">
            <button type="button" class="mini primary" @click="yes">{{ $t('gridSketch.apply') }}</button>
            <button type="button" class="mini" @click="drop">{{ $t('dataGrid.cancel') }}</button>
          </div>
        </template>
      </div>
    </Teleport>
  </div>
</template>

<style scoped>
.cs { position: relative; display: flex; align-items: flex-end; gap: 4px; margin-top: 5px; font: 400 10.5px/1.3 "IBM Plex Sans", system-ui, sans-serif; color: var(--muted); cursor: default; }
.cs.num { justify-content: flex-end; }
.cs.num .cs-nulls { order: -1; }
.cs-bars { display: block; flex: none; overflow: visible; box-shadow: 0 1px 0 var(--border); }
.ranges .cs-bars { cursor: col-resize; touch-action: pan-x pan-y; }
.cs-path { fill: var(--accent-hi, var(--accent)); opacity: 0.62; transition: opacity var(--dur-2) ease-out; }
.cs-bars.lit .cs-path:not(.on) { opacity: 0.3; }
.cs-path.on { opacity: 1; }
.cs-band { fill: var(--accent); opacity: 0.1; }
/* of a part of the rows: hollow, as something not finished */
.partial .cs-path { fill: color-mix(in srgb, var(--accent) 16%, transparent); stroke: var(--accent-hi, var(--accent)); stroke-width: 0.75; opacity: 0.8; }
.partial .cs-path.on { fill: color-mix(in srgb, var(--accent) 55%, transparent); opacity: 1; }
.cs-nulls { flex: none; background: var(--op-nulls-ink); opacity: 0.55; border-radius: 1px 1px 0 0; }
.cs-parts { width: 100%; max-width: 220px; min-width: 0; }
.cs-top { display: flex; justify-content: space-between; gap: 6px; margin: 0 0 4px; white-space: nowrap; font-variant-numeric: tabular-nums; font-weight: 400; }
.cs-top span { min-width: 0; overflow: hidden; text-overflow: ellipsis; color: var(--text); }
.cs-row { display: flex; gap: 1px; height: 10px; }
.cs-part {
  flex: 1 1 0; min-width: 2px; height: 100%; border-radius: 1px;
  background: color-mix(in srgb, var(--accent) calc(74% - var(--i, 0) * 17%), transparent); transition: background-color var(--dur-tint);
}
.picks .cs-part.takes { cursor: pointer; }
.cs-part.on, .cs-part:hover { background: var(--accent-hi, var(--accent)); }
.cs-part.others, .cs-part.others:hover { background: color-mix(in srgb, var(--muted) 30%, transparent); }
.cs-part.nulls, .cs-part.nulls:hover { background: color-mix(in srgb, var(--op-nulls-ink) 60%, transparent); }
.partial .cs-part:not(.on, :hover, .others, .nulls) { background: color-mix(in srgb, var(--accent) 14%, transparent); box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--accent) calc(80% - var(--i, 0) * 17%), transparent); }
/* (the narrowest columns are two short words wide) */
.cs-words { margin: 0; align-self: center; min-width: 0; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; overflow: hidden; }
.cs.num .cs-words { text-align: right; }
.low .cs-words { -webkit-line-clamp: 1; }
.low .cs-top { margin-bottom: 2px; line-height: 12px; }
.low .cs-row { height: 4px; }

/* turned on, the shapes rise from their floor one column after the other; come with the scrolling, they are just there */
.cs-grow { transform-origin: 0 100%; transform-box: fill-box; }
.cs-row.cs-grow { transform-origin: 0 50%; }
@media (prefers-reduced-motion: no-preference) {
  .rises .cs-bars .cs-grow { animation: cs-rise 300ms var(--ease-out) calc(60ms + var(--at) * 16ms) backwards; }
  .rises .cs-row.cs-grow { animation: cs-run 300ms var(--ease-out) calc(60ms + var(--at) * 16ms) backwards; }
  .rises .cs-top, .rises .cs-words, .rises .cs-nulls { animation: cs-in 200ms ease-out calc(90ms + var(--at) * 16ms) backwards; }
}
@media (prefers-reduced-motion: reduce) { .rises > * { animation: cs-in 160ms ease-out backwards; } }
@keyframes cs-rise { from { transform: scaleY(0.02); } }
@keyframes cs-run { from { transform: scaleX(0.02); } }
@keyframes cs-in { from { opacity: 0; } }

.cs-card {
  position: fixed; left: 0; top: 0; z-index: 2600; max-width: 236px; padding: 6px 10px 7px; pointer-events: none;
  background: var(--panel); border: 1px solid var(--border); border-radius: var(--radius-control); box-shadow: var(--shadow-2);
  font-size: 12px; line-height: 1.35; color: var(--text); font-variant-numeric: tabular-nums;
}
.cs-card.asking { pointer-events: auto; padding: 9px 11px 10px; }
.cs-card p { margin: 0; }
.cs-name { color: var(--muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.cs-what { font-weight: 600; overflow-wrap: anywhere; }
.cs-much, .cs-note { color: var(--muted); }
.cs-card .cs-note { margin-top: 6px; max-width: 26ch; }
.cs-acts { display: flex; gap: 6px; margin-top: 9px; }
</style>
