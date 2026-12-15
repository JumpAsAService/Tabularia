<script setup lang="ts">
// The middle band of the semantic model designer: the question and its answer. Measures and
// attributes are dragged from the model to «Valori», «Righe» and «Colonne» (a hierarchy to «Righe»), or
// added with their button or Enter, and ordered with the buttons on each chip; a hierarchy's level in the
// rows goes down when a value of it is clicked, and the path above the answer goes back up; the filters sit above; the answer is a table
// below, with «Show chain» (what the engine ran) for whoever may see it.
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowDown, ArrowLeft, ArrowRight, ArrowUp, ChevronRight, CircleAlert, Columns3, Filter, ListTree, LoaderCircle, Play, Ruler, Square, Hash, UserRound, Users, X } from 'lucide-vue-next'
import DataGrid from '~/components/ui/DataGrid.vue'
import Select from '~/components/ui/Select.vue'
import SmAnswerTable from '~/components/semantic/SmAnswerTable.vue'
import SmAskAs from '~/components/semantic/SmAskAs.vue'
import {
  FILTER_OPS, answerWarnings, attributeBeyondMany, canDrillDown, drillDown, drillTo, drillTrail, dropField, levelChoices, measuresOf, moveField, noRowsVisible, opArity,
  followsSort, isAskable, placeField, placeHierarchy,
  type DrillCrumb, type DrillValue, type PanelArea, type PanelDrill, type PanelFilter, type PanelQuestion, type SmAskAs as SmAskAsValue, type SmModel, type ValueKind,
} from '~/composables/semanticDesign'
import { draggedSemantic, endSemanticDrag, semanticDragOf } from '~/composables/semanticDrag'
import type { PreviewResult } from '~/composables/useApi'
import type { SemanticAnswer, SemanticAskAsFound } from '~/composables/useSemanticModels'

const props = defineProps<{
  model: SmModel
  question: PanelQuestion
  answer: SemanticAnswer | null
  loading: boolean
  /** the words of a failed question */
  error: string
  /** the model was never published and this person cannot ask its draft */
  unpublished: boolean
  /** the answer reads the draft as it was saved, and the page has changes it does not have */
  behind: boolean
  canExplain: boolean
  /** which version is asked: the draft (EDIT) or the published one */
  version: 'draft' | 'published'
  keyHint: string
  kindOf: (attribute: string) => ValueKind
  /** «ask as» is offered (EDIT, and the model has row rules to try) */
  canAskAs?: boolean
  askAs?: SmAskAsValue | null
  findAskAs?: (q: string, signal: AbortSignal) => Promise<SemanticAskAsFound>
}>()
const emit = defineEmits<{
  (e: 'update:question', q: PanelQuestion): void
  (e: 'ask'): void
  (e: 'stop'): void
  (e: 'explain', on: boolean): void
  (e: 'update:askAs', v: SmAskAsValue | null): void
}>()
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

// ── going down a hierarchy ──
const trails = computed(() => props.question.drills.map((d) => ({ d, crumbs: drillTrail(d) })))
function crumbText(c: DrillCrumb): string {
  if (c.depth === 0) return t('semanticDesigner.drillAll')
  if (c.value === null || c.value === undefined) return t('semanticDesigner.emptyValue')
  // the value as the answer's table shows it
  return String(c.value)
}
const drillable = computed(() => props.question.rows.filter((r) => canDrillDown(props.question, props.model, r)))
const onDrill = (column: string, value: DrillValue) => set(drillDown(props.question, props.model, column, value))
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

// ── the answer ──
// the data grid answers, unless the answer needs clickable values or a header of two lines
const needsTable = computed(() => drillable.value.length > 0 || !!props.answer?.columns.some((c) => c.pivot))
const grid = computed<PreviewResult | null>(() => {
  const a = props.answer
  if (!a) return null
  return { columns: a.columns.map((c) => ({ name: c.name, dtype: c.kind })), rows: a.rows, row_count: a.rows.length, truncated: a.truncated }
})
const hidden = computed(() => noRowsVisible(props.answer?.warnings))
const warnings = computed(() => answerWarnings(props.answer?.warnings))
const askable = computed(() => isAskable(props.question))
const needsMeasure = computed(() => props.question.columns.length > 0 && props.question.values.length === 0)
const showChain = ref(false)
function toggleChain() {
  showChain.value = !showChain.value
  emit('explain', showChain.value)
}
const chainText = computed(() => (props.answer?.chain ? JSON.stringify(props.answer.chain, null, 2) : ''))
const sortBy = computed(() => props.question.sort?.by ?? null)
</script>

<template>
  <div class="q">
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
        class="area" :class="{ over: over === 'columns', can: draggedSemantic && accepts('columns') }" :aria-label="$t('semanticDesigner.columns')"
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

    <nav v-for="tr in trails" :key="tr.d.hierarchy" class="trail small" :aria-label="$t('semanticDesigner.drillPath') + ': ' + tr.d.hierarchy">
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
        <!-- a question that takes long is stopped here: on the engine too, not only left unread -->
        <button v-if="loading" type="button" class="ask stop" data-stop @click="emit('stop')">
          <LoaderCircle :size="13" class="spin" aria-hidden="true" /><Square :size="11" aria-hidden="true" /> {{ $t('semanticDesigner.stopAsking') }}
        </button>
        <button v-else type="button" class="ask" :disabled="!askable || unpublished" :title="keyHint" @click="emit('ask')">
          <Play :size="13" /> {{ $t('semanticDesigner.ask') }}
        </button>
      </div>
    </section>

    <SmAskAs v-if="canAskAs && findAskAs" :model-value="askAs ?? null" :find="findAskAs" @update:model-value="emit('update:askAs', $event)" />

    <div class="ans" aria-live="polite">
      <p v-if="answer?.as" class="asband small" role="status" data-as-band><UserRound v-if="answer.as.kind === 'user'" :size="13" aria-hidden="true" /><Users v-else :size="13" aria-hidden="true" /> {{ $t('semanticDesigner.askedAs', { who: answer.as.label }) }}</p>
      <p class="src small muted">
        <template v-if="version === 'draft'">{{ $t('semanticDesigner.askingDraft') }}</template>
        <template v-else>{{ $t('semanticDesigner.askingPublished') }}</template>
        <template v-if="behind"> · <span class="late"><CircleAlert :size="12" aria-hidden="true" /> {{ $t('semanticDesigner.behind') }}</span></template>
        <button v-if="canExplain && answer" type="button" class="link" :aria-pressed="showChain" @click="toggleChain">{{ showChain ? $t('semanticDesigner.hideChain') : $t('semanticDesigner.showChain') }}</button>
      </p>

      <div v-if="unpublished" class="state" role="status">
        <p class="big">{{ $t('semanticDesigner.unpublishedTitle') }}</p>
        <p class="muted small">{{ $t('semanticDesigner.unpublishedBody') }}</p>
      </div>
      <div v-else-if="error" class="state bad" role="alert"><CircleAlert :size="15" aria-hidden="true" /> <span>{{ error }}</span></div>
      <div v-else-if="needsMeasure" class="state" role="status">
        <p class="big">{{ $t('semanticDesigner.columnsNeedMeasure') }}</p>
        <p class="muted small">{{ $t('semanticDesigner.columnsNeedMeasureBody') }}</p>
      </div>
      <div v-else-if="!askable" class="state" role="status">
        <p class="big">{{ $t('semanticDesigner.emptyTitle') }}</p>
        <p class="muted small">{{ $t('semanticDesigner.emptyBody') }}</p>
      </div>
      <div v-else-if="hidden" class="state" role="status">
        <p class="big">{{ $t('semanticDesigner.noRowsVisible') }}</p>
        <p class="muted small">{{ $t('semanticDesigner.noRowsVisibleBody') }}</p>
      </div>
      <template v-else>
        <p v-for="(w, i) in warnings" :key="i" class="wn small"><CircleAlert :size="13" aria-hidden="true" /> {{ w.message ?? w.code }}</p>
        <p v-if="answer?.truncated" class="wn small" role="status"><CircleAlert :size="13" aria-hidden="true" /> {{ $t('semanticDesigner.truncated', { n: answer.rows.length }) }}</p>
        <SmAnswerTable v-if="needsTable && answer" :columns="answer.columns" :rows="answer.rows" :drillable="drillable" :busy="loading" class="grid" @drill="onDrill" />
        <DataGrid v-else :result="grid" :loading="loading && !grid" :stale="loading && !!grid" :empty="$t('semanticDesigner.noGroups')" readable class="grid" />
        <pre v-if="showChain && chainText" class="chain" tabindex="0" :aria-label="$t('semanticDesigner.showChain')">{{ chainText }}</pre>
      </template>
    </div>
  </div>
</template>

<style scoped>
.q { display: flex; flex-direction: column; min-height: 0; height: 100%; gap: 10px; padding: 12px 14px; min-width: 0; overflow: auto; }
.areas { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 10px; }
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
.ask { margin-left: auto; display: inline-flex; align-items: center; gap: 6px; }
.ans { display: flex; flex-direction: column; gap: 8px; min-height: 0; flex: 1; }
.src { margin: 0; display: flex; align-items: center; gap: 4px; flex-wrap: wrap; }
.asband { margin: 0; display: flex; align-items: center; gap: 6px; padding: 6px 10px; border: 1px solid color-mix(in srgb, var(--warning) 50%, var(--border)); border-radius: var(--radius-control); background: var(--bg-soft); color: var(--warning); font-weight: 600; overflow-wrap: anywhere; }
.late { color: var(--warning); display: inline-flex; align-items: center; gap: 4px; }
.link { border: 0; background: transparent; box-shadow: none; color: var(--accent-hi); font-size: 12px; padding: 0 0 0 8px; margin-left: auto; }
.link:hover { box-shadow: none; text-decoration: underline; text-underline-offset: 2px; }
.state { border: 1px solid var(--border-soft); border-radius: var(--radius); padding: 22px 18px; background: var(--bg-soft); display: flex; flex-direction: column; gap: 4px; align-items: flex-start; }
.state.bad { flex-direction: row; gap: 8px; align-items: flex-start; color: var(--danger-text); border-color: color-mix(in srgb, var(--danger) 50%, var(--border)); overflow-wrap: anywhere; }
.state.bad svg { flex: none; margin-top: 2px; }
.state p { margin: 0; }
.big { font-size: 14px; font-weight: 600; }
.wn { margin: 0; color: var(--warning); display: flex; gap: 6px; align-items: flex-start; line-height: 1.4; }
.wn svg { flex: none; margin-top: 2px; }
.small { font-size: 12px; }
.grid { min-height: 120px; }
.grid :deep(.datagrid) { max-height: 100%; }
.chain { margin: 0; padding: 10px 12px; max-height: 240px; overflow: auto; border: 1px solid var(--border-soft); border-radius: var(--radius-control); background: var(--bg-soft); font-size: 11.5px; line-height: 1.45; white-space: pre-wrap; overflow-wrap: anywhere; }
@media (max-width: 760px) { .areas { grid-template-columns: minmax(0, 1fr); } }
</style>
