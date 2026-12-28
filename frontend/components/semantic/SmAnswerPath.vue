<script setup lang="ts">
// Where an answer was read: the tables of a materialized model that could give it, each with a bar for its size, and a thread
// from each to the answer, whole from the one that was read. Shown by a press, it plays once: the bars grow, a light goes down
// the thread that was used, the answer lights up and the other table steps back. A new answer only changes the numbers; the light
// goes again when another table was read. The drawing is for the eye: a screen reader has the list, and the sentence is for both.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { byHand } from '~/composables/lastPress'
import { barOf, pathSaid, readTable, sizesOf, type PathTable } from '~/composables/semanticPath'

const props = defineProps<{
  path: PathTable[]
  /** the rows of the answer, and whether there are more */
  rows: number
  more: boolean
  /** another answer is on its way, or was stopped: this is the one before */
  stale: boolean
}>()
const { t, locale } = useI18n()

// numbers to be compared: the thousands are marked in all of them (Italian and Spanish leave «3606» alone)
const num = (n: number) => n.toLocaleString(locale.value, { useGrouping: 'always' } as Intl.NumberFormatOptions)
const nameOf = (p: PathTable) => p.aggregate ?? t('semanticDesigner.pathTable')
const rowsText = (n: number) => t('semanticDesigner.pathRows', { rows: num(n) }, n)
const bars = computed(() => { const sizes = sizesOf(props.path); const known = sizes.filter((n): n is number => n != null); return sizes.map((n) => barOf(n, known.length ? Math.max(...known) : null)) })
const said = computed(() => {
  const s = pathSaid(props.path)
  return s && t(`semanticAsk.path_${s.key}`, { n: num(s.n ?? 0), all: num(s.all ?? 0), name: s.name ?? '' }, s.n ?? 1)
})

// ── the drawing: rows of a fixed height, so the threads are drawn without measuring anything ──
const ROW = 38
const WIDE = 120
const height = computed(() => props.path.length * ROW)
const thread = (i: number) => {
  const y = i * ROW + ROW / 2
  const mid = height.value / 2
  return `M0 ${y} C${WIDE * 0.55} ${y} ${WIDE * 0.45} ${mid} ${WIDE} ${mid}`
}

// ── once ──
const EASE = 'cubic-bezier(0.16, 1, 0.3, 1)' // --ease-out (assets/main.css)
// the panel is opening meanwhile: the bars wait until they are in sight
const GROW_AT_MS = 110
const GROW_MS = 260
const LIGHT_AT_MS = 300
const LIGHT_MS = 260
const LIT = 0.4
const draw = ref<HTMLElement | null>(null)
let going: Animation[] = []
const halt = () => { for (const a of going) a.cancel(); going = [] }
onBeforeUnmount(halt)
function light(delay: number) {
  const el = draw.value
  if (!el) return
  const way = el.querySelector('.light')
  if (way) going.push(way.animate([{ strokeDashoffset: LIT }, { strokeDashoffset: -1 }], { duration: LIGHT_MS * (1 + LIT), delay }))
  const lit = '0 0 0 3px color-mix(in srgb, var(--accent-2) 60%, transparent), 0 0 20px color-mix(in srgb, var(--accent-2) 35%, transparent)'
  const answer = el.querySelector('.answer')
  if (answer) going.push(answer.animate([{ offset: 0.25, boxShadow: lit }], { duration: 480, delay: delay + LIGHT_MS, easing: 'ease-out' }))
}
const still = () => !byHand() || document.hidden
onMounted(() => {
  if (still() || !draw.value) return
  for (const bar of draw.value.querySelectorAll('.bar > i')) going.push(bar.animate([{ transform: 'scaleX(0.02)' }, {}], { duration: GROW_MS, delay: GROW_AT_MS, fill: 'backwards', easing: EASE }))
  for (const el of draw.value.querySelectorAll('.bar.other > i, path.other')) going.push(el.animate([{ opacity: 1 }, {}], { duration: 150, delay: LIGHT_AT_MS, fill: 'backwards', easing: 'ease-out' }))
  light(LIGHT_AT_MS)
})
watch(() => props.path, (now, was) => {
  halt()
  if (readTable(now) !== readTable(was) && !still()) light(0)
}, { flush: 'post' })
</script>

<template>
  <div class="path" :class="{ stale }">
    <ul class="sr-only" data-path :aria-label="$t('semanticDesigner.pathTitle')">
      <li v-for="p in path" :key="p.aggregate ?? ''">
        {{ nameOf(p) }}<template v-if="p.rows != null">, {{ rowsText(p.rows) }}</template><template v-if="p.on_server">, {{ $t('semanticDesigner.pathServer') }}</template><template v-if="p.weight != null">, {{ $t('semanticDesigner.pathWeight', { rows: num(p.weight) }) }}</template><template v-if="p.chosen">, {{ $t('semanticDesigner.pathChosen') }}</template>
      </li>
    </ul>
    <div ref="draw" class="draw" aria-hidden="true" :style="{ '--row': `${ROW}px` }">
      <div class="tables">
        <div v-for="(p, i) in path" :key="p.aggregate ?? ''" class="table" :class="{ on: p.chosen }">
          <span class="line">
            <span class="name" :class="{ words: p.aggregate === null }" :title="nameOf(p)">{{ nameOf(p) }}</span>
            <strong v-if="p.chosen" class="read">{{ $t('semanticDesigner.pathChosen') }}</strong>
            <span class="facts">
              <template v-if="p.rows != null">{{ rowsText(p.rows) }}</template>
              <template v-if="p.weight != null"> · {{ $t('semanticDesigner.pathWeight', { rows: num(p.weight) }) }}</template>
              <template v-if="p.on_server"> · {{ $t('semanticDesigner.pathServer') }}</template>
            </span>
          </span>
          <span class="bar" :class="{ other: !p.chosen, none: bars[i] === null }"><i v-if="bars[i] !== null" :style="{ transform: `scaleX(${bars[i]})` }" /></span>
        </div>
      </div>
      <svg class="threads" :width="WIDE" :height="height" :viewBox="`0 0 ${WIDE} ${height}`" focusable="false">
        <template v-for="(p, i) in path" :key="p.aggregate ?? ''">
          <path :d="thread(i)" :class="p.chosen ? 'used' : 'other'" />
          <path v-if="p.chosen" :d="thread(i)" class="light" pathLength="1" />
        </template>
      </svg>
      <div class="answer"><strong>{{ $t('semanticAsk.pathAnswer') }}</strong><span class="facts">{{ rowsText(rows) }}{{ more ? '+' : '' }}</span></div>
    </div>
    <p class="said"><span v-if="said" data-path-said>{{ said }}</span><span class="scale" aria-hidden="true">{{ $t('semanticAsk.pathScale') }}</span></p>
  </div>
</template>

<style scoped>
.path { container-type: inline-size; font-size: 12px; transition: opacity var(--dur-2); }
.path.stale { opacity: 0.65; transition-delay: 0.2s; }
.draw { display: grid; grid-template-columns: minmax(0, 1fr) auto auto; align-items: center; }
.table { height: var(--row); display: flex; flex-direction: column; justify-content: center; gap: 5px; min-width: 0; color: var(--muted); }
.table.on { color: var(--text); }
.line { display: flex; align-items: baseline; gap: 8px; min-width: 0; }
.name { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.name.words { font-family: inherit; }
.on .name { font-weight: 600; }
.read { flex: none; font-size: 11px; line-height: 15px; padding: 0 6px; border-radius: var(--radius-small); background: var(--tint-accent); color: var(--accent-hi); }
.facts { flex: none; margin-left: auto; color: var(--muted); font-variant-numeric: tabular-nums; white-space: nowrap; }
.bar { display: block; height: 6px; border-radius: 3px; background: var(--panel-2); overflow: hidden; }
.bar.none { height: 0; background: none; border-top: 1px dashed var(--control-border); border-radius: 0; }
.bar i { display: block; height: 100%; border-radius: 3px; background: var(--muted); transform-origin: left; }
.on .bar i { background: var(--accent); }
.bar.other i, path.other { opacity: 0.45; }
.threads { display: block; margin: 0 2px 0 8px; overflow: visible; }
path { fill: none; }
path.used { stroke: var(--accent); stroke-width: 2; }
path.other { stroke: var(--muted); stroke-width: 1.5; stroke-dasharray: 3 5; }
/* the light: off either end of the thread but while it goes */
path.light { stroke: var(--accent-2); stroke-width: 3; stroke-dasharray: 0.4 1.4; stroke-dashoffset: 0.4; }
.answer { display: flex; flex-direction: column; gap: 1px; padding: 6px 14px; border: 1px solid var(--accent); border-radius: var(--radius-control); background: var(--panel); white-space: nowrap; }
.answer .facts { margin: 0; }
.said { display: flex; align-items: baseline; gap: 12px; flex-wrap: wrap; margin: 6px 0 0; }
.scale { margin-left: auto; font-size: 11px; color: var(--muted); }
@container (max-width: 700px) {
  .draw { grid-template-columns: minmax(0, 1fr); gap: 6px; }
  .threads { display: none; }
  .answer { flex-direction: row; gap: 8px; align-items: baseline; }
}
@media (prefers-reduced-motion: reduce) { .path { transition: none; } }
</style>
