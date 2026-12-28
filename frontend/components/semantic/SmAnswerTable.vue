<script setup lang="ts">
// The answer of a question when it needs more than the data grid: the values of a hierarchy's level that
// go down when clicked (real buttons, so the keyboard does it too), and a header of two lines when the
// columns hold measures for several combinations. The rows come in chunks, so a wide answer of many
// rows costs what the rows on screen cost.
//
// A value pressed lights its row while its rows are asked for, and they come out of it; coming back up, the row one was in is
// there, tinted, and the others open around it (composables/semanticDrill.ts). From the keyboard the rows just change: the focus
// goes with the step, and says it.
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { readableNumber } from '~/composables/readableNumber'
import { byHand } from '~/composables/lastPress'
import { DOWN_MS, UP_MS, rowsFrom, rowsInSight, type DrillMove } from '~/composables/semanticDrill'
import { tint } from '~/composables/tint'
import { reducedMotion } from '~/composables/useNodeSlide'
import { answerHeader, type DrillValue } from '~/composables/semanticDesign'
import type { SemanticAnswerColumn } from '~/composables/useSemanticModels'

const CHUNK = 200
const { t } = useI18n()
const props = defineProps<{
  columns: SemanticAnswerColumn[]
  rows: Record<string, any>[]
  /** the columns whose values go down a level when clicked */
  drillable: string[]
  /** the step in a hierarchy these rows are the answer to */
  move?: DrillMove
  busy?: boolean
}>()
const emit = defineEmits<{ (e: 'drill', column: string, value: DrillValue): void }>()

const header = computed(() => answerHeader(props.columns))
const drill = computed(() => new Set(props.drillable))
const shown = ref(CHUNK)
watch(() => props.rows, () => { shown.value = CHUNK })
const visible = computed(() => props.rows.slice(0, shown.value))
const isNum = (c: SemanticAnswerColumn) => /^(int|float|number|decimal)/i.test(c.kind)

const numCols = computed(() => new Set(props.columns.filter(isNum).map((c) => c.name)))

function text(v: unknown, c: SemanticAnswerColumn): string {
  if (v === null || v === undefined) return '∅'
  if (typeof v === 'number') return readableNumber(v, c.kind)
  return String(v)
}
/** What a screen reader says for a value: a NULL by its name, not by its sign. */
const spoken = (v: unknown, c: SemanticAnswerColumn) => (v === null || v === undefined ? t('semanticDesigner.emptyValue') : text(v, c))

// ── a step down, and back ──
const EASE = 'cubic-bezier(0.16, 1, 0.3, 1)' // --ease-out (assets/main.css)
const FADE_MS = 150
const box = ref<HTMLElement | null>(null)
const body = ref<HTMLTableSectionElement | null>(null)
/** the row whose value was pressed, until its rows are here */
const opening = ref(-1)
let pressed: { value: DrillValue, y: number } | null = null
let going: Animation[] = []
const halt = () => { for (const a of going) a.cancel(); going = [] }
const release = () => { pressed = null; opening.value = -1 }
onBeforeUnmount(halt)
/** Where a row is seen, from the top of the box. */
const topOf = (el: Element) => el.getBoundingClientRect().top - box.value!.getBoundingClientRect().top

function press(e: MouseEvent, i: number, column: string) {
  // the second press of a double click: its rows may be here already, and it would open one of them
  if (e.detail > 1) return
  const value = (props.rows[i]?.[column] ?? null) as DrillValue
  pressed = { value, y: topOf((e.currentTarget as HTMLElement).closest('tr')!) }
  halt()
  opening.value = i
  emit('drill', column, value)
  // nothing was asked (the model has changes to save first): nothing is being opened
  void nextTick(() => { if (!props.busy) release() })
}

async function arrive() {
  const from = pressed
  const move = props.move
  release()
  halt()
  if (!move?.way || !box.value) return
  // the button pressed went with its rows, or with its step of the path; a focus that is somewhere else stays there
  const lost = !document.activeElement || document.activeElement === document.body
  const column = props.columns.findIndex((c) => c.name === move.level)
  const at = move.way === -1 ? props.rows.findIndex((r) => (r[move.level] ?? null) === move.value) : -1
  if (at >= shown.value) { shown.value = Math.ceil((at + 1) / CHUNK) * CHUNK; await nextTick() }
  const rows = body.value?.rows
  if (!rows || !box.value) return
  const row = at < 0 ? undefined : rows[at]
  const head = box.value.querySelector('thead')!.offsetHeight
  if (move.way === 1) box.value.scrollTop = 0
  else if (row) {
    const y = topOf(row)
    if (y < head || y + row.offsetHeight > box.value.clientHeight) box.value.scrollTop += y - (box.value.clientHeight - row.offsetHeight) / 2
  }
  if (lost) (((row ?? rows[0])?.cells[column]?.querySelector('.dv') as HTMLElement | null | undefined) ?? box.value).focus({ preventScroll: true })
  if (reducedMotion()) {
    if (row) going.push(tint(row))
    going.push(body.value!.animate([{ opacity: 0 }, { opacity: 1 }], { duration: FADE_MS }))
    return
  }
  // these rows are not of the value pressed (another one was, or none: a question asked again)
  if (!byHand() || (move.way === 1 && from?.value !== move.value)) return
  const sight = rows[0] ? rowsInSight(topOf(rows[0]), head, box.value.clientHeight, rows[0].offsetHeight) : { from: 0, to: 0 }
  const near = [...rows].slice(sight.from, sight.to)
  const ys = near.map(topOf)
  const y0 = row ? topOf(row) : from?.y ?? ys[0] ?? 0
  const starts = rowsFrom(ys, y0, move.way)
  for (const [i, el] of near.entries()) {
    if (el === row) continue
    going.push(el.animate([{ opacity: 0, transform: `translateY(${starts[i]!.y}px)` }, { opacity: 1, transform: 'none' }],
      { duration: move.way === 1 ? DOWN_MS : UP_MS, delay: starts[i]!.delay, easing: EASE, fill: 'backwards' }))
  }
  if (row) going.push(tint(row))
  // the words of the header, not its ground: the rows go by under it
  for (const th of box.value.querySelectorAll('th')) going.push(th.animate([{ color: 'transparent' }, {}], { duration: FADE_MS, easing: 'ease-out' }))
}
watch([() => props.rows, () => props.busy], ([rows, busy], [was]) => {
  if (rows !== was) void arrive()
  else if (!busy) release()
}, { flush: 'post' })
// back from a step that failed: the table was gone meanwhile
onMounted(() => { if (props.move?.way) void arrive() })
</script>

<template>
  <div ref="box" class="at" :class="{ busy }" tabindex="0" role="region" :aria-label="$t('semanticDesigner.answerTable')" :aria-busy="busy">
    <table>
      <thead>
        <tr v-for="(line, li) in header" :key="li" :class="`h${li}`">
          <th v-for="(h, i) in line" :key="i" :scope="h.colspan > 1 ? 'colgroup' : 'col'" :colspan="h.colspan" :rowspan="h.rowspan" :class="{ num: !!h.column && numCols.has(h.column), grp: h.colspan > 1 }">{{ h.text }}</th>
        </tr>
      </thead>
      <tbody ref="body" :class="{ opening: opening >= 0 }">
        <tr v-for="(r, i) in visible" :key="i" :class="{ open: i === opening }">
          <td v-for="c in columns" :key="c.name" :class="{ num: isNum(c), nul: r[c.name] === null || r[c.name] === undefined }">
            <button v-if="drill.has(c.name)" type="button" class="dv" :aria-label="$t('semanticDesigner.drillInto', { value: spoken(r[c.name], c) })"
                    :title="$t('semanticDesigner.drillInto', { value: spoken(r[c.name], c) })" @click="press($event, i, c.name)">{{ text(r[c.name], c) }}</button>
            <template v-else>{{ text(r[c.name], c) }}</template>
          </td>
        </tr>
        <tr v-if="!rows.length"><td :colspan="columns.length || 1" class="none">{{ $t('semanticDesigner.noGroups') }}</td></tr>
      </tbody>
    </table>
    <p v-if="rows.length > shown" class="more">
      <button type="button" @click="shown += CHUNK">{{ $t('semanticDesigner.showMoreRows', { n: Math.min(CHUNK, rows.length - shown) }) }}</button>
      <span class="muted">{{ $t('semanticDesigner.rowsShown', { shown, total: rows.length }) }}</span>
    </p>
  </div>
</template>

<style scoped>
.at { overflow: auto; border: 1px solid var(--border-soft); border-radius: var(--radius-control); min-height: 120px; max-height: 100%; background: var(--bg); }
/* as the data grid: an answer that comes at once dims nothing, and the header stays (what is read has not changed yet) */
tbody { transition: opacity var(--dur-2); }
.at.busy tbody:not(.opening) { opacity: 0.65; transition-delay: 0.2s; }
/* the value pressed is being opened: its row says so at once, the others make way */
.at tbody.opening tr { transition: opacity var(--dur-2); }
.at tbody.opening tr:not(.open) { opacity: 0.45; }
.at:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
table { border-collapse: separate; border-spacing: 0; font-size: 12.5px; min-width: 100%; }
th, td { padding: 4px 10px; text-align: left; white-space: nowrap; border-bottom: 1px solid var(--border-soft); }
th { position: sticky; top: 0; z-index: 1; background: var(--panel-2); font-weight: 600; height: 28px; box-sizing: border-box; }
tr.h1 th { top: 28px; font-weight: 500; color: var(--muted); }
th.grp { text-align: center; border-left: 1px solid var(--border-soft); border-right: 1px solid var(--border-soft); }
.num { text-align: right; font-variant-numeric: tabular-nums; }
.nul { color: var(--muted); }
td { transition: background-color var(--dur-tint); }
tbody tr:hover td { background: var(--row-hover); }
.at tbody tr.open td { background: var(--tint-accent); }
.dv { border: 0; background: transparent; box-shadow: none; padding: 1px 4px; margin: -1px -4px; font: inherit; color: var(--accent-hi); border-radius: var(--radius-small); cursor: pointer; text-align: inherit; }
.dv:hover { background: var(--panel-2); text-decoration: underline; text-underline-offset: 2px; box-shadow: none; }
@media (prefers-reduced-motion: reduce) { tbody, .at tbody.opening tr, td { transition: none; } }
.dv:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }
.none { color: var(--muted); padding: 16px 10px; }
.more { display: flex; align-items: center; gap: 10px; margin: 0; padding: 8px 10px; font-size: 12px; position: sticky; left: 0; }
</style>
