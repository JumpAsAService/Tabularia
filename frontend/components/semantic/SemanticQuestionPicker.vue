<script setup lang="ts">
// The question of a semantic model as its wells make it: «Valori» (measures), «Righe» (attributes, a hierarchy at its first level,
// whose values open in the answer) and «Colonne», each filled by dragging from the model's list (SmFields) or with its buttons,
// ordered by dragging the chips or with the buttons on each; the filters and the sort. Shared by the model's page (its Question tab
// asks and shows the answer) and by the dataset dialog of the report and dashboard designers (the question becomes a dataset),
// so that the same question is made the same way in both. The buttons that ask go in the `actions` slot.
import { computed, nextTick, ref, toRaw, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowDown, ArrowLeft, ArrowRight, ArrowUp, Columns3, Filter, ListTree, Ruler, Hash, X } from 'lucide-vue-next'
import Select from '~/components/ui/Select.vue'
import {
  FILTER_OPS, attributeBeyondMany, dropField, levelChoices, measuresOf, moveField, opArity,
  followsSort, placeHierarchy,
  type PanelArea, type PanelFilter, type PanelQuestion, type SmModel, type ValueKind,
} from '~/composables/semanticDesign'
import { byHand } from '~/composables/lastPress'
import { draggedSemantic, endSemanticDrag, semanticDragOf, startSemanticDrag } from '~/composables/semanticDrag'
import { chipSlot, filterKeys, sameSlot, wellDrop, type ChipSlot } from '~/composables/semanticWells'
import { tint } from '~/composables/tint'

const props = withDefaults(defineProps<{
  model: SmModel
  question: PanelQuestion
  kindOf: (attribute: string) => ValueKind
  /** the «Colonne» well: a matrix is the element's when the question becomes a dataset, which has none */
  columns?: boolean
  /** what changes is seen changing (the model's page; the designers' dialog keeps still) */
  lively?: boolean
}>(), { columns: true, lively: false })
const emit = defineEmits<{ (e: 'update:question', q: PanelQuestion): void }>()
const { t } = useI18n()

const set = (q: PanelQuestion) => emit('update:question', q)
const attrChoices = computed(() => levelChoices(props.model))
const measureNames = computed(() => measuresOf(props.model).map((x) => x.name))
const attrOptions = computed(() => attrChoices.value.map((n) => ({ value: n, label: n, hint: attributeBeyondMany(props.model, n) ? t('semanticDesigner.manyBadge') : undefined })))
// with columns the answer is sorted by the rows' attributes only
// a measure that works in the order of the answer (RUNNING, PREVIOUS) cannot be sorted by
const sortOptions = computed(() => [...props.question.rows, ...(props.question.columns.length ? [] : props.question.values.filter((n) => !followsSort(props.model, n)))].map((n) => ({ value: n, label: n })))
const levelLabel = (n: string) => {
  const cut = n.lastIndexOf('.')
  const lvl = cut > 0 ? n.slice(cut + 1) : ''
  return lvl && ['year', 'quarter', 'month', 'day', 'week'].includes(lvl) ? `${n.slice(0, cut)} · ${t(`semanticDesigner.level_${lvl}`)}` : n
}

// ── the areas ──
const over = ref<PanelArea | null>(null)
const accepts = (area: PanelArea) => {
  const d = draggedSemantic.value
  if (!d) return false
  return area === 'values' ? d.kind === 'measure' : area === 'rows' ? d.kind !== 'measure' : d.kind === 'attribute'
}
// where the field in the air would land, among the chips of the well it is over
const slot = ref<ChipSlot | null>(null)
// a drag given up (Esc) leaves no well lit
watch(draggedSemantic, (d) => { if (!d) over.value = slot.value = null })
// the chip just let go is where the hand left it; the others make room (`v-rows`)
const dropped = ref<string | null>(null)
const chipsOf = (e: DragEvent) => [...(e.currentTarget as HTMLElement).querySelectorAll('.chip')]
const slotAt = (e: DragEvent) => chipSlot(chipsOf(e).map((c) => c.getBoundingClientRect()), e.clientX, e.clientY)
function onOver(e: DragEvent, area: PanelArea) {
  const d = semanticDragOf(e)
  if (!d || !accepts(area)) return
  e.preventDefault()
  if (e.dataTransfer) e.dataTransfer.dropEffect = d.from ? 'move' : 'copy'
  over.value = area
  // a hierarchy goes last, or stays where it is; no mark where nothing would move
  const n = props.question.rows.length
  slot.value = d.kind !== 'hierarchy' ? slotAt(e) : props.question.drills.some((x) => x.hierarchy === d.name) ? null : { at: n, after: true }
  if (slot.value && sameSlot(props.question, area, d.name, slot.value.at)) slot.value = null
}
// passing over a chip leaves nothing: the well is left when what is entered is outside it
function onLeave(e: DragEvent) {
  const to = e.relatedTarget as Node | null
  if (!to || !(e.currentTarget as HTMLElement).contains(to)) { over.value = null; slot.value = null }
}
function onDrop(e: DragEvent, area: PanelArea) {
  const d = semanticDragOf(e)
  over.value = slot.value = null
  if (!d || !accepts(area)) return
  e.preventDefault()
  const next = d.kind === 'hierarchy' ? placeHierarchy(props.question, props.model, d.name) : wellDrop(props.question, area, d.name, slotAt(e).at)
  endSemanticDrag()
  if (next === props.question) return
  dropped.value = d.name
  set(next)
  void nextTick(() => { dropped.value = null })
}
function onChipDrag(e: DragEvent, area: PanelArea, name: string) {
  startSemanticDrag(e, { kind: area === 'values' ? 'measure' : 'attribute', name, from: area })
}
/** What a chip shows while a field is in the air: itself lifted, or the mark of the place beside it. */
const chipState = (area: PanelArea, n: string, i: number) => ({
  lost: !known(area, n),
  lift: draggedSemantic.value?.from === area && draggedSemantic.value.name === n,
  before: over.value === area && !!slot.value && !slot.value.after && slot.value.at === i,
  after: over.value === area && !!slot.value?.after && slot.value.at === i + 1,
})
const chipRows = () => ({ items: '.chip', way: props.lively && byHand() ? 0 as const : null, held: dropped.value, first: true })

// ── the arrows of a chip ──
const buttonOf = (area: PanelArea, name: string, what: string) =>
  root.value?.querySelector<HTMLElement>(`[data-well="${area}"] .chip[data-key="${CSS.escape(name)}"] [data-do="${what}"]`)
const STILL_PX = 3
const AGAIN_MS = 1200
let lastMove: { area: PanelArea, name: string, by: -1 | 1, x: number, y: number, at: number } | null = null
/** The move this press goes on with: a hand that has not moved presses for the same chip. Under the pointer there is now the one
 *  it changed places with, and the press would undo the first, or take that one away. */
function goesOn(e: MouseEvent, area: PanelArea) {
  const was = lastMove
  return was && e.detail > 0 && was.area === area && e.timeStamp - was.at < AGAIN_MS && Math.hypot(e.clientX - was.x, e.clientY - was.y) < STILL_PX
    && props.question[area].includes(was.name) ? was : null
}
/** The chip goes one place and keeps the focus on the arrow pressed. */
function shift(e: MouseEvent, area: PanelArea, name: string, by: -1 | 1) {
  const was = goesOn(e, area)
  if (was) ({ name, by } = was)
  lastMove = e.detail > 0 ? { area, name, by, x: e.clientX, y: e.clientY, at: e.timeStamp } : null
  const to = props.question[area].indexOf(name) + by
  if (to >= 0 && to < props.question[area].length) set(moveField(props.question, area, name, by))
  void nextTick(() => buttonOf(area, name, by < 0 ? 'earlier' : 'later')?.focus({ preventScroll: true }))
}
function remove(e: MouseEvent, area: PanelArea, name: string) {
  const was = goesOn(e, area)
  if (was) return shift(e, area, was.name, was.by)
  const i = props.question[area].indexOf(name)
  set(dropField(props.question, area, name))
  // by key the focus goes to the chip that takes its place, or the one before
  if (e.detail > 0) return
  void nextTick(() => {
    const left = props.question[area]
    const next = left[i] ?? left[left.length - 1]
    if (next) buttonOf(area, next, 'remove')?.focus({ preventScroll: true })
  })
}

// ── a chip that was not there: it is tinted, for an eye that was on the list ──
const GROW_MS = 150 // --dur-2
const chipsNow = () => [...props.question.values.map((n) => `values ${n}`), ...props.question.rows.map((n) => `rows ${n}`), ...props.question.columns.map((n) => `columns ${n}`)]
let chipsWere = new Set(chipsNow())
watch(() => props.question, () => {
  const names = chipsNow()
  const fresh = names.filter((x) => !chipsWere.has(x))
  chipsWere = new Set(names)
  if (!props.lively) return
  for (const x of fresh) {
    const cut = x.indexOf(' ')
    const name = x.slice(cut + 1)
    const chip = root.value?.querySelector<HTMLElement>(`[data-well="${x.slice(0, cut)}"] .chip[data-key="${CSS.escape(name)}"]`)
    if (!chip) continue
    tint(chip)
    if (byHand() && name !== dropped.value) chip.animate([{ transform: 'scale(0.96)' }, { transform: 'none' }], { duration: GROW_MS, easing: 'cubic-bezier(0.16, 1, 0.3, 1)' })
  }
}, { flush: 'post' })
const known = (area: PanelArea, n: string) => (area === 'values' ? measureNames.value : attrChoices.value).includes(n)
const hierarchyOf = (row: string) => props.question.drills.find((d) => d.level === row)?.hierarchy

const root = ref<HTMLElement | null>(null)

// ── filters ──
const OP_LABEL: Record<string, string> = { '=': '=', '!=': '≠', '<': '<', '<=': '≤', '>': '>', '>=': '≥' }
const opOptions = computed(() => FILTER_OPS.map((o) => ({ value: o, label: OP_LABEL[o] ?? t(`semanticDesigner.op_${o}`) })))
// which filter is which: the key is kept here and not in the question, which is saved elsewhere (a report's dataset)
let lastKey = 0
const freshKey = () => ++lastKey
const keys = ref(props.question.filters.map(freshKey))
watch(() => props.question.filters.map((f) => toRaw(f)), (now, was) => { keys.value = filterKeys(was, keys.value, now, freshKey) })
const filterEls = () => [...(root.value?.querySelectorAll<HTMLElement>('.flt') ?? [])]
function addFilter(attribute: string | null) {
  if (!attribute) return
  set({ ...props.question, filters: [...props.question.filters, { attribute, op: '=', text: '' }] })
  // its value is what comes next
  void nextTick(() => filterEls().pop()?.querySelector<HTMLElement>('.fv')?.focus({ preventScroll: true }))
}
function patchFilter(i: number, patch: Partial<PanelFilter>) {
  set({ ...props.question, filters: props.question.filters.map((f, j) => (j === i ? { ...f, ...patch } : f)) })
}
function dropFilter(i: number) {
  set({ ...props.question, filters: props.question.filters.filter((_, j) => j !== i) })
  void nextTick(() => (filterEls()[i]?.querySelector<HTMLElement>('.cb') ?? root.value?.querySelector<HTMLElement>('.frow .fadd'))?.focus({ preventScroll: true }))
}
const hint = (f: PanelFilter) => t(`semanticDesigner.valueHint_${props.kindOf(f.attribute) === 'date' ? 'date' : opArity(f.op) === 'list' ? 'list' : 'one'}`)
const sortBy = computed(() => props.question.sort?.by ?? null)
</script>

<template>
  <div ref="root" class="qp">
    <div class="areas">
      <section
        class="area" :class="{ over: over === 'values', can: draggedSemantic && accepts('values') }" :aria-label="$t('semanticDesigner.values')"
        data-well="values" @dragover="onOver($event, 'values')" @dragleave="onLeave" @drop="onDrop($event, 'values')"
      >
        <h3><Ruler :size="13" aria-hidden="true" /> {{ $t('semanticDesigner.values') }}</h3>
        <ul v-rows="chipRows()" class="chips">
          <li v-for="(n, i) in question.values" :key="n" :data-key="n" class="chip" :class="chipState('values', n, i)">
            <span class="cn" draggable="true" @dragstart="onChipDrag($event, 'values', n)" @dragend="endSemanticDrag">{{ n }}</span>
            <span v-if="followsSort(model, n)" class="tag" data-follows-sort :title="$t('semanticDesigner.followsSortHelp')">{{ $t('semanticDesigner.followsSort') }}</span>
            <button type="button" class="cb arrow" data-do="earlier" :aria-disabled="i === 0" :aria-label="$t('semanticDesigner.moveEarlier') + ': ' + n" @click="shift($event, 'values', n, -1)"><ArrowLeft :size="12" /></button>
            <button type="button" class="cb arrow" data-do="later" :aria-disabled="i === question.values.length - 1" :aria-label="$t('semanticDesigner.moveLater') + ': ' + n" @click="shift($event, 'values', n, 1)"><ArrowRight :size="12" /></button>
            <button type="button" class="cb" data-do="remove" :aria-label="$t('semanticDesigner.removeFromQuestion') + ': ' + n" @click="remove($event, 'values', n)"><X :size="12" /></button>
          </li>
        </ul>
        <p v-if="!question.values.length" class="drop muted">{{ $t('semanticDesigner.dropValues') }}</p>
      </section>
      <section
        class="area" :class="{ over: over === 'rows', can: draggedSemantic && accepts('rows') }" :aria-label="$t('semanticDesigner.rows')"
        data-well="rows" @dragover="onOver($event, 'rows')" @dragleave="onLeave" @drop="onDrop($event, 'rows')"
      >
        <h3><Hash :size="13" aria-hidden="true" /> {{ $t('semanticDesigner.rows') }}</h3>
        <ul v-rows="chipRows()" class="chips">
          <li v-for="(n, i) in question.rows" :key="n" :data-key="n" class="chip" :class="chipState('rows', n, i)">
            <ListTree v-if="hierarchyOf(n)" :size="12" class="hic" :title="hierarchyOf(n)" aria-hidden="true" />
            <span class="cn" draggable="true" @dragstart="onChipDrag($event, 'rows', n)" @dragend="endSemanticDrag">{{ levelLabel(n) }}</span>
            <span v-if="hierarchyOf(n)" class="sr">{{ $t('semanticDesigner.levelOf', { hierarchy: hierarchyOf(n) }) }}</span>
            <button type="button" class="cb arrow" data-do="earlier" :aria-disabled="i === 0" :aria-label="$t('semanticDesigner.moveEarlier') + ': ' + n" @click="shift($event, 'rows', n, -1)"><ArrowLeft :size="12" /></button>
            <button type="button" class="cb arrow" data-do="later" :aria-disabled="i === question.rows.length - 1" :aria-label="$t('semanticDesigner.moveLater') + ': ' + n" @click="shift($event, 'rows', n, 1)"><ArrowRight :size="12" /></button>
            <button type="button" class="cb" data-do="remove" :aria-label="$t('semanticDesigner.removeFromQuestion') + ': ' + n" @click="remove($event, 'rows', n)"><X :size="12" /></button>
          </li>
        </ul>
        <p v-if="!question.rows.length" class="drop muted">{{ $t('semanticDesigner.dropRows') }}</p>
      </section>
      <section
        v-if="columns" class="area" :class="{ over: over === 'columns', can: draggedSemantic && accepts('columns') }" :aria-label="$t('semanticDesigner.columns')"
        data-well="columns" @dragover="onOver($event, 'columns')" @dragleave="onLeave" @drop="onDrop($event, 'columns')"
      >
        <h3><Columns3 :size="13" aria-hidden="true" /> {{ $t('semanticDesigner.columns') }}</h3>
        <ul v-rows="chipRows()" class="chips">
          <li v-for="(n, i) in question.columns" :key="n" :data-key="n" class="chip" :class="chipState('columns', n, i)">
            <span class="cn" draggable="true" @dragstart="onChipDrag($event, 'columns', n)" @dragend="endSemanticDrag">{{ levelLabel(n) }}</span>
            <button type="button" class="cb arrow" data-do="earlier" :aria-disabled="i === 0" :aria-label="$t('semanticDesigner.moveEarlier') + ': ' + n" @click="shift($event, 'columns', n, -1)"><ArrowLeft :size="12" /></button>
            <button type="button" class="cb arrow" data-do="later" :aria-disabled="i === question.columns.length - 1" :aria-label="$t('semanticDesigner.moveLater') + ': ' + n" @click="shift($event, 'columns', n, 1)"><ArrowRight :size="12" /></button>
            <button type="button" class="cb" data-do="remove" :aria-label="$t('semanticDesigner.removeFromQuestion') + ': ' + n" @click="remove($event, 'columns', n)"><X :size="12" /></button>
          </li>
        </ul>
        <p v-if="!question.columns.length" class="drop muted">{{ $t('semanticDesigner.dropColumns') }}</p>
      </section>
    </div>

    <section class="filters" :aria-label="$t('semanticDesigner.filters')">
      <div v-for="(f, i) in question.filters" :key="keys[i]" :data-key="`filter ${keys[i]}`" class="flt">
        <span class="fa">{{ levelLabel(f.attribute) }}</span>
        <Select :model-value="f.op" :options="opOptions" class="fop" :aria-label="$t('semanticDesigner.filterOp')" @update:model-value="(v: PanelFilter['op']) => patchFilter(i, { op: v })" />
        <template v-if="opArity(f.op) !== 0">
          <input :value="f.text" type="text" class="fv" :placeholder="hint(f)" :aria-label="$t('semanticDesigner.filterValue') + ': ' + f.attribute" @input="patchFilter(i, { text: ($event.target as HTMLInputElement).value })">
          <template v-if="opArity(f.op) === 2">
            <span class="muted small">{{ $t('semanticDesigner.and') }}</span>
            <input :value="f.to ?? ''" type="text" class="fv" :placeholder="hint(f)" :aria-label="$t('semanticDesigner.filterValueTo') + ': ' + f.attribute" @input="patchFilter(i, { to: ($event.target as HTMLInputElement).value })">
          </template>
        </template>
        <button type="button" class="cb" :aria-label="$t('semanticDesigner.removeFilter')" @click="dropFilter(i)"><X :size="13" /></button>
      </div>
      <div class="frow">
        <Filter :size="13" class="muted" aria-hidden="true" />
        <Select :model-value="null" :options="attrOptions" searchable :placeholder="$t('semanticDesigner.addFilter')" class="fadd"
                :aria-label="$t('semanticDesigner.addFilter')" @update:model-value="addFilter" />
        <template v-if="sortOptions.length">
          <Select :model-value="sortBy" :options="[{ value: null, label: $t('semanticDesigner.sortNone') }, ...sortOptions]" class="fadd" :aria-label="$t('semanticDesigner.sortBy')"
                  @update:model-value="(v: string | null) => set({ ...question, sort: v ? { by: v, direction: question.sort?.direction ?? 'desc' } : null })" />
          <button v-if="question.sort" type="button" class="cb wide" :aria-label="$t('semanticDesigner.sortDirection')"
                  @click="set({ ...question, sort: { by: question.sort!.by, direction: question.sort!.direction === 'asc' ? 'desc' : 'asc' } })">
            <ArrowUp v-if="question.sort.direction === 'asc'" :size="13" /><ArrowDown v-else :size="13" />
          </button>
        </template>
        <slot name="actions" />
      </div>
    </section>
  </div>
</template>

<style scoped>
.qp { display: flex; flex-direction: column; gap: 10px; min-width: 0; }
.areas { display: grid; grid-template-columns: repeat(v-bind('columns ? 3 : 2'), minmax(0, 1fr)); gap: 10px; }
.area {
  /* as high as with a hint of two lines: the first chip does not change it */
  border: 1px dashed var(--border); border-radius: var(--radius); padding: 8px 10px; min-height: 76px; display: flex; flex-direction: column; gap: 6px; min-width: 0;
  transition: border-color var(--dur-2), background var(--dur-2);
}
.area.can { border-color: var(--control-border); }
.area.over { border-color: var(--accent); background: var(--tint-accent); }
.area h3 { margin: 0; font-size: 12px; font-weight: 600; color: var(--muted); display: flex; gap: 6px; align-items: center; }
.chips { list-style: none; margin: 0; padding: 0; display: flex; flex-wrap: wrap; gap: 5px; }
.chip { position: relative; display: inline-flex; align-items: center; gap: 1px; padding: 2px 3px 2px 9px; border-radius: 999px; background: var(--panel-2); border: 1px solid var(--border); font-size: 12.5px; max-width: 100%; }
.chip.lift { opacity: 0.42; }
/* where the field in the air would land: a line beside a chip, which takes no room, so nothing moves under the hand */
.chip.before::before, .chip.after::after { content: ''; position: absolute; top: 0; bottom: 0; left: -4.5px; width: 2px; border-radius: 1px; background: var(--accent); }
.chip.after::after { left: auto; right: -4.5px; }
.chip.lost { border-color: var(--danger); color: var(--danger-text); }
.cn { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; margin-right: 3px; cursor: grab; }
.cn:active { cursor: grabbing; }
.chip .tag { font-size: 10px; letter-spacing: 0.02em; padding: 0 6px; border-radius: var(--radius-control); background: var(--bg); border: 1px solid var(--border); color: var(--muted); white-space: nowrap; flex: none; margin-right: 3px; }
.cb { border: 0; background: transparent; box-shadow: none; padding: 3px; color: var(--muted); display: inline-grid; place-items: center; border-radius: 50%; }
.cb:hover:not([aria-disabled='true']) { color: var(--text); background: var(--bg-soft); box-shadow: none; }
.arrow { transition: opacity var(--dur-1) ease-out; }
.arrow > svg { display: block; }
.arrow[aria-disabled='true'] > svg { opacity: 0.3; }
.arrow[aria-disabled='true']:hover { background: transparent; box-shadow: none; }
/* the arrows are for the chip in hand; where nothing hovers they are always there */
@media (hover: hover) { .chip:not(:hover, :focus-within) .arrow { opacity: 0; } }
.cb.wide { border-radius: var(--radius-small); }
.drop { margin: 0; font-size: 12px; }
.hic { color: var(--muted); flex: none; margin-right: 4px; }
.sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }
.filters { display: flex; flex-direction: column; gap: 6px; }
.flt { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
.fa { font-size: 12.5px; font-weight: 600; }
.fop { width: 92px; }
.fv { width: 150px; font-size: 12.5px; padding: 5px 8px; }
.frow { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
.fadd { width: 190px; }
.small { font-size: 12px; }
@media (max-width: 760px) { .areas { grid-template-columns: minmax(0, 1fr); } }
</style>
