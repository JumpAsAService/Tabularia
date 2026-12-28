<script setup lang="ts">
// The question of a semantic model as its wells make it: «Valori» (measures), «Righe» (attributes, a hierarchy at its first level,
// to be drilled down) and «Colonne», each filled by dragging from the model's list (SmFields) or with its buttons, ordered with the
// buttons on each chip; the path of a drilled hierarchy; the filters and the sort. Shared by the model's page (its Question tab
// asks and shows the answer) and by the dataset dialog of the report and dashboard designers (the question becomes a dataset),
// so that the same question is made the same way in both. The buttons that ask go in the `actions` slot.
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowDown, ArrowLeft, ArrowRight, ArrowUp, ChevronRight, Columns3, Filter, ListTree, Ruler, Hash, X } from 'lucide-vue-next'
import Select from '~/components/ui/Select.vue'
import {
  FILTER_OPS, attributeBeyondMany, drillTo, drillTrail, dropField, levelChoices, measuresOf, moveField, opArity,
  followsSort, placeField, placeHierarchy,
  type DrillCrumb, type PanelArea, type PanelDrill, type PanelFilter, type PanelQuestion, type SmModel, type ValueKind,
} from '~/composables/semanticDesign'
import { byHand } from '~/composables/lastPress'
import { drillStep } from '~/composables/semanticDrill'
import { draggedSemantic, endSemanticDrag, semanticDragOf } from '~/composables/semanticDrag'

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
function onOver(e: DragEvent, area: PanelArea) {
  if (!semanticDragOf(e) || !accepts(area)) return
  e.preventDefault()
  if (e.dataTransfer) e.dataTransfer.dropEffect = 'copy'
  over.value = area
}
function onDrop(e: DragEvent, area: PanelArea) {
  const d = semanticDragOf(e)
  over.value = null
  if (!d || !accepts(area)) return
  e.preventDefault()
  set(d.kind === 'hierarchy' ? placeHierarchy(props.question, props.model, d.name) : placeField(props.question, area, d.name))
  endSemanticDrag()
}
const known = (area: PanelArea, n: string) => (area === 'values' ? measureNames.value : attrChoices.value).includes(n)
const hierarchyOf = (row: string) => props.question.drills.find((d) => d.level === row)?.hierarchy

// ── going down a hierarchy: the path above ──
const trails = computed(() => props.question.drills.map((d) => ({ d, crumbs: drillTrail(d) })))
function crumbText(c: DrillCrumb): string {
  if (c.depth === 0) return t('semanticDesigner.drillAll')
  if (c.value === null || c.value === undefined) return t('semanticDesigner.emptyValue')
  // the value as the answer's table shows it
  return String(c.value)
}
const root = ref<HTMLElement | null>(null)
watch(() => props.question, (now, was) => {
  const step = drillStep(was, now)
  if (step.way !== 1 || !props.lively || !byHand()) return
  root.value?.querySelector(`.trail[data-key="${CSS.escape(step.hierarchy)}"] li:last-child`)
    ?.animate([{ opacity: 0, transform: 'translateX(-6px)' }, { opacity: 1, transform: 'none' }], { duration: 150, easing: 'cubic-bezier(0.16, 1, 0.3, 1)' })
}, { flush: 'post' })
const goUp = (d: PanelDrill, depth: number) => set(drillTo(props.question, props.model, d.hierarchy, depth))

// ── filters ──
const OP_LABEL: Record<string, string> = { '=': '=', '!=': '≠', '<': '<', '<=': '≤', '>': '>', '>=': '≥' }
const opOptions = computed(() => FILTER_OPS.map((o) => ({ value: o, label: OP_LABEL[o] ?? t(`semanticDesigner.op_${o}`) })))
function addFilter(attribute: string | null) {
  if (!attribute) return
  set({ ...props.question, filters: [...props.question.filters, { attribute, op: '=', text: '' }] })
}
function patchFilter(i: number, patch: Partial<PanelFilter>) {
  set({ ...props.question, filters: props.question.filters.map((f, j) => (j === i ? { ...f, ...patch } : f)) })
}
function dropFilter(i: number) {
  set({ ...props.question, filters: props.question.filters.filter((_, j) => j !== i) })
}
const hint = (f: PanelFilter) => t(`semanticDesigner.valueHint_${props.kindOf(f.attribute) === 'date' ? 'date' : opArity(f.op) === 'list' ? 'list' : 'one'}`)
const sortBy = computed(() => props.question.sort?.by ?? null)
</script>

<template>
  <div ref="root" class="qp">
    <div class="areas">
      <section
        class="area" :class="{ over: over === 'values', can: draggedSemantic && accepts('values') }" :aria-label="$t('semanticDesigner.values')"
        @dragover="onOver($event, 'values')" @dragleave="over = null" @drop="onDrop($event, 'values')"
      >
        <h3><Ruler :size="13" aria-hidden="true" /> {{ $t('semanticDesigner.values') }}</h3>
        <ul class="chips">
          <li v-for="(n, i) in question.values" :key="n" class="chip" :class="{ lost: !known('values', n) }">
            <span class="cn">{{ n }}</span>
            <span v-if="followsSort(model, n)" class="tag" data-follows-sort :title="$t('semanticDesigner.followsSortHelp')">{{ $t('semanticDesigner.followsSort') }}</span>
            <button type="button" class="cb" :disabled="i === 0" :aria-label="$t('semanticDesigner.moveEarlier') + ': ' + n" @click="set(moveField(question, 'values', n, -1))"><ArrowLeft :size="12" /></button>
            <button type="button" class="cb" :disabled="i === question.values.length - 1" :aria-label="$t('semanticDesigner.moveLater') + ': ' + n" @click="set(moveField(question, 'values', n, 1))"><ArrowRight :size="12" /></button>
            <button type="button" class="cb" :aria-label="$t('semanticDesigner.removeFromQuestion') + ': ' + n" @click="set(dropField(question, 'values', n))"><X :size="12" /></button>
          </li>
        </ul>
        <p v-if="!question.values.length" class="drop muted">{{ $t('semanticDesigner.dropValues') }}</p>
      </section>
      <section
        class="area" :class="{ over: over === 'rows', can: draggedSemantic && accepts('rows') }" :aria-label="$t('semanticDesigner.rows')"
        @dragover="onOver($event, 'rows')" @dragleave="over = null" @drop="onDrop($event, 'rows')"
      >
        <h3><Hash :size="13" aria-hidden="true" /> {{ $t('semanticDesigner.rows') }}</h3>
        <ul class="chips">
          <li v-for="(n, i) in question.rows" :key="n" class="chip" :class="{ lost: !known('rows', n) }">
            <ListTree v-if="hierarchyOf(n)" :size="12" class="hic" :title="hierarchyOf(n)" aria-hidden="true" />
            <span class="cn">{{ levelLabel(n) }}</span>
            <span v-if="hierarchyOf(n)" class="sr">{{ $t('semanticDesigner.levelOf', { hierarchy: hierarchyOf(n) }) }}</span>
            <button type="button" class="cb" :disabled="i === 0" :aria-label="$t('semanticDesigner.moveEarlier') + ': ' + n" @click="set(moveField(question, 'rows', n, -1))"><ArrowLeft :size="12" /></button>
            <button type="button" class="cb" :disabled="i === question.rows.length - 1" :aria-label="$t('semanticDesigner.moveLater') + ': ' + n" @click="set(moveField(question, 'rows', n, 1))"><ArrowRight :size="12" /></button>
            <button type="button" class="cb" :aria-label="$t('semanticDesigner.removeFromQuestion') + ': ' + n" @click="set(dropField(question, 'rows', n))"><X :size="12" /></button>
          </li>
        </ul>
        <p v-if="!question.rows.length" class="drop muted">{{ $t('semanticDesigner.dropRows') }}</p>
      </section>
      <section
        v-if="columns" class="area" :class="{ over: over === 'columns', can: draggedSemantic && accepts('columns') }" :aria-label="$t('semanticDesigner.columns')"
        @dragover="onOver($event, 'columns')" @dragleave="over = null" @drop="onDrop($event, 'columns')"
      >
        <h3><Columns3 :size="13" aria-hidden="true" /> {{ $t('semanticDesigner.columns') }}</h3>
        <ul class="chips">
          <li v-for="(n, i) in question.columns" :key="n" class="chip" :class="{ lost: !known('columns', n) }">
            <span class="cn">{{ levelLabel(n) }}</span>
            <button type="button" class="cb" :disabled="i === 0" :aria-label="$t('semanticDesigner.moveEarlier') + ': ' + n" @click="set(moveField(question, 'columns', n, -1))"><ArrowLeft :size="12" /></button>
            <button type="button" class="cb" :disabled="i === question.columns.length - 1" :aria-label="$t('semanticDesigner.moveLater') + ': ' + n" @click="set(moveField(question, 'columns', n, 1))"><ArrowRight :size="12" /></button>
            <button type="button" class="cb" :aria-label="$t('semanticDesigner.removeFromQuestion') + ': ' + n" @click="set(dropField(question, 'columns', n))"><X :size="12" /></button>
          </li>
        </ul>
        <p v-if="!question.columns.length" class="drop muted">{{ $t('semanticDesigner.dropColumns') }}</p>
      </section>
    </div>

    <nav v-for="tr in trails" :key="tr.d.hierarchy" :data-key="tr.d.hierarchy" class="trail small" :aria-label="$t('semanticDesigner.drillPath') + ': ' + tr.d.hierarchy">
      <ListTree :size="13" class="muted" aria-hidden="true" />
      <span class="hn">{{ tr.d.hierarchy }}</span>
      <ol>
        <li v-for="(c, i) in tr.crumbs" :key="c.depth">
          <ChevronRight v-if="i > 0" :size="12" class="sep" aria-hidden="true" />
          <button v-if="i < tr.crumbs.length - 1" type="button" class="up" @click="goUp(tr.d, c.depth)">{{ crumbText(c) }}</button>
          <span v-else class="now" aria-current="location">{{ crumbText(c) }}</span>
        </li>
      </ol>
    </nav>

    <section class="filters" :aria-label="$t('semanticDesigner.filters')">
      <div v-for="(f, i) in question.filters" :key="i" class="flt">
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
  border: 1px dashed var(--border); border-radius: var(--radius); padding: 8px 10px; min-height: 64px; display: flex; flex-direction: column; gap: 6px; min-width: 0;
  transition: border-color var(--dur-2), background var(--dur-2);
}
.area.can { border-color: var(--control-border); }
.area.over { border-color: var(--accent); background: var(--tint-accent); }
.area h3 { margin: 0; font-size: 12px; font-weight: 600; color: var(--muted); display: flex; gap: 6px; align-items: center; }
.chips { list-style: none; margin: 0; padding: 0; display: flex; flex-wrap: wrap; gap: 5px; }
.chip { display: inline-flex; align-items: center; gap: 1px; padding: 2px 3px 2px 9px; border-radius: 999px; background: var(--panel-2); border: 1px solid var(--border); font-size: 12.5px; max-width: 100%; }
.chip.lost { border-color: var(--danger); color: var(--danger-text); }
.cn { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; margin-right: 3px; }
.chip .tag { font-size: 10px; letter-spacing: 0.02em; padding: 0 6px; border-radius: var(--radius-control); background: var(--bg); border: 1px solid var(--border); color: var(--muted); white-space: nowrap; flex: none; margin-right: 3px; }
.cb { border: 0; background: transparent; box-shadow: none; padding: 3px; color: var(--muted); display: inline-grid; place-items: center; border-radius: 50%; }
.cb:hover:not(:disabled) { color: var(--text); background: var(--bg-soft); box-shadow: none; }
.cb:disabled { opacity: 0.3; }
.cb.wide { border-radius: var(--radius-small); }
.drop { margin: 0; font-size: 12px; }
.hic { color: var(--muted); flex: none; margin-right: 4px; }
.sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }
.trail { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; margin: -2px 0; }
.trail ol { list-style: none; margin: 0; padding: 0; display: flex; align-items: center; flex-wrap: wrap; gap: 2px; }
.trail li { display: inline-flex; align-items: center; gap: 2px; }
.hn { font-weight: 600; color: var(--muted); }
.sep { color: var(--muted); }
.up { border: 0; background: transparent; box-shadow: none; color: var(--accent-hi); font-size: 12px; padding: 1px 5px; border-radius: var(--radius-small); }
.up:hover { background: var(--panel-2); box-shadow: none; text-decoration: underline; text-underline-offset: 2px; }
.now { font-weight: 600; padding: 1px 5px; }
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
