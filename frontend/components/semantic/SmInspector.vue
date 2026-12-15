<script setup lang="ts">
// The right band of the semantic model designer: the item selected on the left. A measure or a
// calculated attribute is written in the report formula language, with the reports' own editor
// (colours, completion of `[alias.column]` and of the measures' names, the mistakes this side
// sees while one types) and the engine's problem, at its characters, after a Verify or a Save.
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowDown, ArrowLeftRight, ArrowUp, CircleAlert, Plus, Trash2, X } from 'lucide-vue-next'
import RdExprInput from '~/components/report/designer/RdExprInput.vue'
import Select from '~/components/ui/Select.vue'
import { reverseJoin } from '~/composables/semanticCanvas'
import { contextCalls, DATE_CALLS, ORDER_CALLS, YTD_CALLS } from '~/composables/reportExpressions'
import {
  addSemiItem, attributeBeyondMany, MAX_MANY_JOINS, aggregatesOf, attributesOf, columnsOfTable, formulaFields, hierarchiesOf, isDateType, MAX_GRAIN, patchAggregate, joinableFrom, levelChoices, measuresOf, moveSemiItem, patchAttribute, patchHierarchy,
  MAX_SEMI_ITEMS, patchSemiItem, removeSemiItem, SEMI_TAKES, semiChoices, semiFocusAfter, semiKeys, semiUses, spotOf,
  addCalculatedAttribute, patchMeasure, patchRowRule, problemOnField, problemsAt, removeAttribute, renameAlias, renameItem, rowRulesOf, allTables, canvasTables, isLoose, manyRefusal, setFacts, setJoin, setLooseDatasource, tablesOf,
  warningText, writersLine, hasDateHierarchy, withDateHierarchy, sortByChoices,
  type SmDatasource, type SmModel, type SmSel,
} from '~/composables/semanticDesign'
import { useSemanticModels, type SemanticProblem, type SemanticRuleWriters, type SemanticWarning } from '~/composables/useSemanticModels'

const props = defineProps<{
  model: SmModel
  /** the model's id: who can write a row rule's permissions is asked of it */
  modelId: number
  datasources: SmDatasource[]
  folderOf: (projectId: number) => string
  selection: NonNullable<SmSel>
  problems: SemanticProblem[]
  editable: boolean
  /** the keys that repeat, by table alias */
  keyWarnings?: Record<string, SemanticWarning[]>
}>()
const emit = defineEmits<{
  (e: 'edit', model: SmModel, structural: boolean, selection?: SmSel): void
  (e: 'select', selection: SmSel): void
  (e: 'remove-table', alias: string, toLoose?: boolean): void
}>()
const { t } = useI18n()
const { confirmAction } = useConfirm()
const semanticApi = useSemanticModels()
const uid = `smi-${Math.random().toString(36).slice(2, 8)}`

const attribute = computed(() => (props.selection.kind === 'attribute' ? attributesOf(props.model).find((a) => a.name === props.selection.key) ?? null : null))
const attributeIndex = computed(() => attributesOf(props.model).findIndex((a) => a.name === props.selection.key))
const measure = computed(() => (props.selection.kind === 'measure' ? measuresOf(props.model).find((x) => x.name === props.selection.key) ?? null : null))
const measureIndex = computed(() => measuresOf(props.model).findIndex((x) => x.name === props.selection.key))
const hierarchy = computed(() => (props.selection.kind === 'hierarchy' ? hierarchiesOf(props.model)[props.selection.key as number] ?? null : null))
const aggregate = computed(() => (props.selection.kind === 'aggregate' ? aggregatesOf(props.model)[props.selection.key as number] ?? null : null))
const rule = computed(() => (props.selection.kind === 'rule' ? rowRulesOf(props.model)[props.selection.key as number] ?? null : null))
const table = computed(() => (props.selection.kind === 'table' ? canvasTables(props.model).find((x) => x.alias === props.selection.key) ?? null : null))
// the join of a dimension: the arc selected on the canvas
const joined = computed(() => (props.selection.kind === 'join' ? tablesOf(props.model).find((x) => x.alias === props.selection.key) ?? null : null))
const isLooseTable = computed(() => !!table.value && isLoose(props.model, table.value.alias))
const isFacts = computed(() => !!table.value && props.model.facts?.alias === table.value.alias)
const tableWarning = computed(() => (table.value ? (props.keyWarnings?.[table.value.alias] ?? []).map(warningText).join(' ') : ''))
const colNames = (alias: string) => columnsOfTable(props.model, props.datasources, alias).map((c) => c.name)
// why this join cannot be made many-to-many, when it cannot (a join that is many already may always be turned off)
const manyNo = computed(() => (joined.value ? manyRefusal(props.model, joined.value.alias) : null))
const reversed = computed(() => (joined.value ? reverseJoin(props.model, joined.value.alias, colNames) : null))
function setDatasource(v: number) {
  const t = table.value
  if (!t) return
  emit('edit', isFacts.value ? setFacts(props.model, v, t.alias) : isLooseTable.value ? setLooseDatasource(props.model, t.alias, v) : setJoin(props.model, t.alias, { datasource_id: v }), false)
}
// the attributes of the table selected: the way back to one of them (the canvas marks only the
// columns, and a calculated attribute has none)
const tableAttributes = computed(() => (table.value ? attributesOf(props.model).filter((a) => a.table === table.value!.alias) : []))
async function dropAttribute() {
  const a = attribute.value
  if (!a || !props.editable) return
  // the row rules on it are named only when there are some: they stay, and stop the saving
  const rules = rowRulesOf(props.model).filter((r) => r.attribute === a.name).length
  const semi = semiUses(props.model, a.name)
  const ask = t('semanticDesigner.removeAttributeConfirm', { name: a.name }) + (rules ? ` ${t('semanticDesigner.removeAttributeRules', { n: rules }, rules)}` : '')
    + (semi ? ` ${t('semanticDesigner.removeAttributeSemi', { n: semi }, semi)}` : '')
  if (!(await confirmAction(ask, 'remove'))) return
  // the model may have changed while the question was open
  if (!attributesOf(props.model).some((x) => x.name === a.name)) return
  emit('edit', removeAttribute(props.model, a.name), true, { kind: 'table', key: a.table })
}
function addCalculated() {
  const t0 = table.value
  if (!t0) return
  const next = addCalculatedAttribute(props.model, t0.alias, t('semanticDesigner.newAttribute'))
  const list = attributesOf(next)
  emit('edit', next, true, { kind: 'attribute', key: list[list.length - 1].name })
}
function setPair(i: number, side: 0 | 1, column: string) {
  const j = joined.value?.join
  if (!j) return
  const on = j.on.map((p) => [...p] as [string, string])
  on[i][side] = column
  emit('edit', setJoin(props.model, joined.value!.alias, { on }), false)
}
function addPair() {
  const j = joined.value?.join
  if (j) emit('edit', setJoin(props.model, joined.value!.alias, { on: [...j.on, ['', '']] }), false)
}
function dropPair(i: number) {
  const j = joined.value?.join
  if (j) emit('edit', setJoin(props.model, joined.value!.alias, { on: j.on.filter((_, k) => k !== i) }), false)
}
function turnRound() {
  if (reversed.value) emit('edit', reversed.value, true)
}
const aliasOptions = computed(() => (joined.value ? joinableFrom(props.model, joined.value.alias).map((a) => ({ value: a, label: a })) : []))

// a name is renamed when the person leaves the field, not at every key: a rename rewrites the
// formulas that name it
const nameText = ref('')
const nameFor = computed(() => (props.selection.kind === 'hierarchy' ? hierarchy.value?.name ?? '' : props.selection.kind === 'aggregate' ? aggregate.value?.name ?? '' : props.selection.kind === 'rule' ? '' : String(props.selection.key)))
watch([nameFor, () => props.selection], () => { nameText.value = nameFor.value }, { immediate: true })
function commitName() {
  const to = nameText.value.trim()
  const sel = props.selection
  if (sel.kind === 'table') {
    const next = renameAlias(props.model, sel.key, to)
    if (next === props.model) { nameText.value = sel.key; return }
    emit('edit', next, true, { kind: 'table', key: to })
  } else if (sel.kind === 'attribute' || sel.kind === 'measure') {
    const next = renameItem(props.model, sel.key, to)
    if (next === props.model) { nameText.value = sel.key; return }
    emit('edit', next, true, { kind: sel.kind, key: to })
  } else if (sel.kind === 'hierarchy') {
    if (to && to !== hierarchy.value?.name) emit('edit', patchHierarchy(props.model, sel.key, { name: to }), false)
  } else if (sel.kind === 'aggregate') {
    if (to && to !== aggregate.value?.name) emit('edit', patchAggregate(props.model, sel.key, { name: to }), false)
  }
}

/** the measure's calls that look outside its cell (TOTAL, PERCENT, UNFILTERED, PREVIOUSYEAR, YTD): the line under its formula */
const outside = computed(() => contextCalls(measure.value?.expression ?? ''))
/** the lines under it for the two that work over the rows of the answer in their order (RUNNING, PREVIOUS), and the one that adds up */
const inOrder = computed(() => outside.value.some((n) => ORDER_CALLS.has(n)))
const addsUp = computed(() => outside.value.includes('RUNNING') || outside.value.includes('YTD'))
/** the one that follows a date: it needs one in the question */
const needsDate = computed(() => outside.value.some((n) => DATE_CALLS.has(n)))
/** and the year to date: a month, a quarter or a day of it, and the year */
const needsFinerDate = computed(() => outside.value.some((n) => YTD_CALLS.has(n)))
const fields = computed(() => formulaFields(props.model, props.datasources, measure.value?.name))
const exprProblem = computed(() => {
  const kind = props.selection.kind === 'measure' ? 'measures' : 'attributes'
  const idx = props.selection.kind === 'measure' ? measureIndex.value : attributeIndex.value
  const p = problemOnField(props.problems, kind, idx, 'expression')
  return p ? { message: p.message, pos: p.pos ?? null, length: p.length ?? 0 } : null
})
const otherProblems = computed(() => {
  const kind = ({ attribute: 'attributes', measure: 'measures', hierarchy: 'hierarchies', rule: 'row_rules', aggregate: 'aggregates', table: 'tables', join: 'tables' } as const)[props.selection.kind]
  const idx = props.selection.kind === 'attribute' ? attributeIndex.value : props.selection.kind === 'measure' ? measureIndex.value
    : props.selection.kind === 'table' || props.selection.kind === 'join' ? tablesOf(props.model).findIndex((x) => x.alias === props.selection.key) : (props.selection.key as number)
  // the problems of a semi-additive item are said beside its row
  return problemsAt(props.problems, kind, idx).filter((p) => !(p.path.endsWith('.expression') && exprProblem.value) && !spotOf(p.path).field.startsWith('semi_additive['))
})

// the semi-additive list of the measure: each row an attribute and what is taken along it, in the author's order
const semiItems = computed(() => measure.value?.semi_additive ?? [])
const semiRowProblems = (j: number) => problemsAt(props.problems, 'measures', measureIndex.value).filter((p) => spotOf(p.path).field.startsWith(`semi_additive[${j}]`))
const takeChoices = computed(() => SEMI_TAKES.map((k) => ({ value: k, label: t(`semanticDesigner.semiTake_${k}`) })))
// a row may keep its own attribute and take any the others do not hold
const semiAttrOptions = (j: number) => {
  const own = semiItems.value[j]?.attribute
  const names = [...(own ? [own] : []), ...semiChoices(props.model, measure.value?.name ?? '')]
  return names.map((n) => ({ value: n, label: n, hint: manyHint(n) }))
}
const canAddSemi = computed(() => props.editable && semiChoices(props.model, measure.value?.name ?? '').length > 0 && semiItems.value.length < MAX_SEMI_ITEMS)
const semiRowKeys = computed(() => semiKeys(semiItems.value))
const semiBox = ref<HTMLElement | null>(null)
// after a move or a removal the focus stays on the list (see semiFocusAfter), not on the page
async function focusSemi(what: 'earlier' | 'later' | 'remove', j: number, length: number) {
  const { row, buttons } = semiFocusAfter(what, j, length)
  await nextTick()
  const li = semiBox.value?.querySelector('ol')?.children[row] as HTMLElement | undefined
  for (const b of buttons) {
    const el = (b === 'add' ? semiBox.value : li)?.querySelector<HTMLButtonElement>(`[data-semi="${b}"]`)
    if (el && !el.disabled) {
      el.focus()
      return
    }
  }
}
function moveSemi(j: number, by: -1 | 1) {
  edit(moveSemiItem(props.model, measure.value!.name, j, by))
  void focusSemi(by < 0 ? 'earlier' : 'later', j, semiItems.value.length)
}
function removeSemi(j: number) {
  const length = semiItems.value.length
  edit(removeSemiItem(props.model, measure.value!.name, j))
  void focusSemi('remove', j, length)
}

const FORMATS = ['#,##0', '#,##0.00', '#,##0.00 €', '0.0"%"', '0%']
const formatOptions = FORMATS.map((f) => ({ value: f, label: f }))

// who can write the permissions datasource of the rule selected (only whoever edits asks: the answer names people)
const writers = ref<SemanticRuleWriters | null>(null)
let writersSeq = 0
watch(() => [props.editable, rule.value?.permissions?.datasource_id] as const, async ([editable, dsId]) => {
  const mine = ++writersSeq
  writers.value = null
  if (!editable || typeof dsId !== 'number') return
  try {
    const w = await semanticApi.ruleWriters(props.modelId, dsId)
    if (mine === writersSeq) writers.value = w
  } catch { /* the line is a help: without it the rule still works */ }
}, { immediate: true })
const writersText = computed(() => {
  const w = writers.value
  if (!w?.listed) return ''
  const l = writersLine(w)
  if (!l.names.length) return t('semanticDesigner.writersNobody', { folder: w.folder?.name ?? '' })
  const base = t('semanticDesigner.writers', { folder: w.folder?.name ?? '', names: l.names.join(', ') })
  return l.more > 0 ? `${base} ${t('semanticDesigner.writersMore', { n: l.more }, l.more)}` : base
})
const widerText = computed(() => {
  const w = writers.value
  if (!w?.open_wider) return ''
  if (!w.listed || !w.without_edit.length) return t('semanticDesigner.writersWider')
  const names = w.without_edit.map((p) => p.full_name?.trim() || p.email).join(', ')
  const rest = w.without_edit_count - w.without_edit.length
  return t('semanticDesigner.writersWiderNamed', { names: rest > 0 ? `${names} ${t('semanticDesigner.writersMore', { n: rest }, rest)}` : names })
})

// the keys an attribute may be ordered by: «no order of its own» first, then those of its table
const sortByOptions = computed(() => attribute.value
  ? [{ value: '', label: t('semanticDesigner.attributeSortByNone') }, ...sortByChoices(props.model, attribute.value.name).map((v) => ({ value: v, label: v }))]
  : [])
const colOptions = (alias: string) => columnsOfTable(props.model, props.datasources, alias).map((c) => ({ value: c.name, label: c.name, hint: c.dtype }))
const tableOptions = computed(() => allTables(props.model).map((x) => ({ value: x.alias, label: x.alias })))
const dsOptions = computed(() => props.datasources.map((d) => ({ value: d.id, label: d.name, hint: props.folderOf(d.project_id) })))
const attrOptions = computed(() => attributesOf(props.model).map((a) => ({ value: a.name, label: a.name, hint: manyHint(a.name) })))
// an attribute beyond a many-to-many join says so, wherever it is chosen
const manyHint = (name: string) => (attributeBeyondMany(props.model, name) ? t('semanticDesigner.manyBadge') : undefined)
const levelOptions = computed(() => levelChoices(props.model).map((l) => ({ value: l, label: l, hint: manyHint(l) })))
const ruleCols = computed(() => {
  const id = rule.value?.permissions?.datasource_id
  return (props.datasources.find((d) => d.id === id)?.columns ?? []).map((c) => ({ value: c.name, label: c.name, hint: c.dtype }))
})
const columnIsDate = computed(() => {
  const a = attribute.value
  return !!a?.column && isDateType(columnsOfTable(props.model, props.datasources, a.table).find((c) => c.name === a.column)?.dtype)
})

const edit = (m: SmModel, structural = false) => emit('edit', m, structural)
const isFormula = computed(() => !!attribute.value && attribute.value.column === undefined)
function toFormula(on: boolean) {
  const a = attribute.value
  if (!a) return
  const patch = on ? { column: undefined, expression: a.expression ?? '', dates: false } : { expression: undefined, column: colOptions(a.table)[0]?.value ?? '' }
  const next = patchAttribute(props.model, a.name, patch)
  // undefined is not JSON: the key must go
  const x = attributesOf(next).find((i) => i.name === a.name)
  if (x) for (const k of Object.keys(patch) as (keyof typeof patch)[]) if (patch[k] === undefined) delete (x as any)[k]
  edit(next)
}
function moveLevel(i: number, by: -1 | 1) {
  const h = hierarchy.value
  if (!h || i + by < 0 || i + by >= h.levels.length) return
  const levels = [...h.levels]
  ;[levels[i], levels[i + by]] = [levels[i + by], levels[i]]
  emit('edit', patchHierarchy(props.model, props.selection.key as number, { levels }), false)
}
// the grain: attributes and date levels, in the author's order; what is in it already is not offered again
function moveGrain(i: number, by: -1 | 1) {
  const a = aggregate.value
  if (!a || i + by < 0 || i + by >= a.grain.length) return
  const grain = [...a.grain]
  ;[grain[i], grain[i + by]] = [grain[i + by], grain[i]]
  emit('edit', patchAggregate(props.model, props.selection.key as number, { grain }), false)
}
// not the attributes beyond a many-to-many join: an aggregate holds one row of the facts in one group (the check refuses them)
const grainOptions = computed(() => levelOptions.value.filter((o: { value: string }) => !aggregate.value?.grain.includes(o.value) && !attributeBeyondMany(props.model, o.value)))
const hid = (s: string) => `${uid}-${s}`
</script>

<template>
  <div class="in">
    <p v-for="(p, i) in otherProblems" :key="i" class="bad" role="alert">{{ p.message }}</p>

    <!-- a table: its alias, its datasource, how it joins -->
    <template v-if="table">
      <h2>{{ $t('semanticDesigner.tableTitle') }}</h2>
      <p v-if="tableWarning" class="warn" role="note"><CircleAlert :size="13" aria-hidden="true" /> {{ tableWarning }}</p>
      <label class="f"><span>{{ $t('semanticDesigner.alias') }}</span>
        <input v-model="nameText" type="text" maxlength="64" :readonly="!editable" @blur="commitName" @keydown.enter.prevent="commitName">
      </label>
      <label class="f"><span>{{ $t('semanticDesigner.datasource') }}</span>
        <Select :model-value="table.datasource_id" :options="dsOptions" searchable :disabled="!editable" :aria-label="$t('semanticDesigner.datasource')" @update:model-value="setDatasource" />
      </label>
      <p v-if="isFacts" class="muted small">{{ $t('semanticDesigner.factsInfo') }}</p>
      <p v-else-if="isLooseTable" class="muted small">{{ $t('semanticDesigner.looseInfo') }}</p>
      <p v-else-if="table.join" class="muted small">
        {{ $t('semanticDesigner.joinSummary', { table: table.alias, from: table.join.from }) }}
        <button type="button" class="linkb" @click="emit('select', { kind: 'join', key: table.alias })">{{ $t('semanticDesigner.joinOpen') }}</button>
      </p>
      <p class="muted small">{{ $t('semanticDesigner.aliasHelp') }}</p>
      <div v-if="tableAttributes.length" class="f" role="group" :aria-label="$t('semanticModels.attributes')">
        <span>{{ $t('semanticModels.attributes') }}</span>
        <ul class="attrs">
          <li v-for="a in tableAttributes" :key="a.name">
            <button type="button" class="linkb" @click="emit('select', { kind: 'attribute', key: a.name })">{{ a.name }}</button>
            <span class="muted small">{{ a.column ?? 'ƒ' }}</span>
          </li>
        </ul>
      </div>
      <button v-if="editable && !isLooseTable" type="button" class="plain-b" @click="addCalculated"><Plus :size="13" /> {{ $t('semanticDesigner.addCalculated') }}</button>
      <button v-if="editable && !isFacts" type="button" class="danger-b" @click="emit('remove-table', table.alias)"><Trash2 :size="13" /> {{ $t(isLooseTable ? 'semanticDesigner.looseRemove' : 'semanticDesigner.removeTable') }}</button>
    </template>

    <!-- a join: the arc between two tables -->
    <template v-else-if="joined">
      <h2>{{ $t('semanticDesigner.joinTitle') }}</h2>
      <p class="muted small">{{ $t('semanticDesigner.joinSummary', { table: joined.alias, from: joined.join?.from ?? '' }) }}</p>
      <label class="f"><span>{{ $t('semanticDesigner.joinFrom') }}</span>
        <Select :model-value="joined.join?.from" :options="aliasOptions" :disabled="!editable" :aria-label="$t('semanticDesigner.joinFrom')"
                @update:model-value="(v: string) => edit(setJoin(model, joined!.alias, { from: v }), true)" />
      </label>
      <div class="f" role="group" :aria-label="$t('semanticDesigner.joinOn')">
        <span>{{ $t('semanticDesigner.joinOn') }}</span>
        <div v-for="(pair, i) in joined.join?.on ?? []" :key="i" class="pair">
          <Select :model-value="pair[0]" :options="colOptions(joined.join?.from ?? '')" :disabled="!editable" searchable :aria-label="$t('semanticDesigner.joinFromColumn')" @update:model-value="(v: string) => setPair(i, 0, v)" />
          <span class="eq" aria-hidden="true">=</span>
          <Select :model-value="pair[1]" :options="colOptions(joined.alias)" :disabled="!editable" searchable :aria-label="$t('semanticDesigner.joinToColumn')" @update:model-value="(v: string) => setPair(i, 1, v)" />
          <button v-if="editable" type="button" class="ib" :aria-label="$t('semanticDesigner.removePair')" @click="dropPair(i)"><X :size="13" /></button>
        </div>
        <p v-if="!(joined.join?.on ?? []).length" class="muted small">{{ $t('semanticDesigner.joinNoPairs') }}</p>
        <button v-if="editable" type="button" class="linkb" @click="addPair"><Plus :size="12" /> {{ $t('semanticDesigner.addPair') }}</button>
      </div>
      <p class="muted small">{{ $t('semanticDesigner.joinDirection') }}</p>
      <label class="chk">
        <input
          type="checkbox" :checked="!!joined.join?.many" :disabled="!editable || (!joined.join?.many && !!manyNo)" :aria-describedby="`${uid}-many`"
          @change="edit(setJoin(model, joined!.alias, { many: ($event.target as HTMLInputElement).checked }), true)"
        >
        <span>{{ $t('semanticDesigner.joinMany') }}</span>
      </label>
      <p :id="`${uid}-many`" class="muted small">{{ manyNo ? $t(({ beyond: 'semanticDesigner.joinManyBeyond', below: 'semanticDesigner.joinManyBelow', full: 'semanticDesigner.joinManyFull' } as const)[manyNo], { from: joined.join?.from ?? '', n: MAX_MANY_JOINS }) : $t('semanticDesigner.joinManyHelp', { from: joined.join?.from ?? '' }) }}</p>
      <div v-if="editable" class="row">
        <button type="button" :disabled="!reversed" :title="reversed ? $t('semanticDesigner.joinReverseHelp', { table: joined.alias, from: joined.join?.from ?? '' }) : $t('semanticDesigner.joinReverseNo')" @click="turnRound"><ArrowLeftRight :size="13" /> {{ $t('semanticDesigner.joinReverse') }}</button>
        <button type="button" class="danger-b" @click="emit('remove-table', joined.alias, true)"><Trash2 :size="13" /> {{ $t('semanticDesigner.joinRemove') }}</button>
      </div>
      <p v-if="editable" class="muted small">{{ $t('semanticDesigner.joinRemoveHelp') }}</p>
    </template>

    <!-- an attribute -->
    <template v-else-if="attribute">
      <h2>{{ $t('semanticDesigner.attributeTitle') }}</h2>
      <label class="f"><span>{{ $t('semanticModels.nameLabel') }}</span>
        <input v-model="nameText" type="text" maxlength="120" :readonly="!editable" @blur="commitName" @keydown.enter.prevent="commitName">
      </label>
      <label class="f"><span>{{ $t('semanticDesigner.table') }}</span>
        <Select :model-value="attribute.table" :options="tableOptions" :disabled="!editable" :aria-label="$t('semanticDesigner.table')" @update:model-value="(v: string) => edit(patchAttribute(model, attribute!.name, { table: v }))" />
      </label>
      <div v-if="editable" class="seg" role="group" :aria-label="$t('semanticDesigner.attributeKind')">
        <button type="button" :class="{ on: !isFormula }" :aria-pressed="!isFormula" @click="isFormula && toFormula(false)">{{ $t('semanticDesigner.fromColumn') }}</button>
        <button type="button" :class="{ on: isFormula }" :aria-pressed="isFormula" @click="!isFormula && toFormula(true)">{{ $t('semanticDesigner.fromFormula') }}</button>
      </div>
      <label v-if="!isFormula" class="f"><span>{{ $t('semanticDesigner.column') }}</span>
        <Select :model-value="attribute.column" :options="colOptions(attribute.table)" searchable :disabled="!editable" :aria-label="$t('semanticDesigner.column')"
                @update:model-value="(v: string) => edit(patchAttribute(model, attribute!.name, { column: v }))" />
      </label>
      <div v-else class="f">
        <label :for="hid('expr')">{{ $t('semanticDesigner.formula') }}</label>
        <RdExprInput :id="hid('expr')" :model-value="attribute.expression ?? ''" :fields="fields" :params="[]" :problem="exprProblem" :disabled="!editable" multiline mode="model"
                     :label="$t('semanticDesigner.formula')" placeholder="IF([table.column] < 10, &quot;A&quot;, &quot;B&quot;)"
                     @update:model-value="(v: string) => edit(patchAttribute(model, attribute!.name, { expression: v }))" />
        <p class="muted small">{{ $t('semanticDesigner.attributeFormulaHelp') }}</p>
      </div>
      <label v-if="!isFormula && (columnIsDate || attribute.dates)" class="chk">
        <input type="checkbox" :checked="!!attribute.dates" :disabled="!editable" @change="edit(patchAttribute(model, attribute!.name, { dates: ($event.target as HTMLInputElement).checked }), true)">
        <span>{{ $t('semanticDesigner.dates') }}</span>
      </label>
      <p v-if="attribute.dates" class="muted small">{{ $t('semanticDesigner.datesHelp') }}</p>
      <button v-if="attribute.dates && editable && !hasDateHierarchy(model, attribute.name)" type="button" class="plain-b"
              :title="$t('semanticDesigner.dateHierarchyHelp')" @click="edit(withDateHierarchy(model, attribute!.name))"><Plus :size="13" aria-hidden="true" /> {{ $t('semanticDesigner.dateHierarchyAdd') }}</button>
      <label class="f"><span>{{ $t('semanticModels.descriptionLabel') }}</span>
        <textarea :value="attribute.description ?? ''" rows="2" maxlength="2000" :readonly="!editable" @input="edit(patchAttribute(model, attribute!.name, { description: ($event.target as HTMLTextAreaElement).value }))" />
      </label>
      <label v-if="attribute.sort_by || sortByOptions.length > 1" class="f" data-sort-by><span>{{ $t('semanticDesigner.attributeSortBy') }}</span>
        <Select :model-value="attribute.sort_by ?? ''" :options="sortByOptions" searchable :disabled="!editable" :aria-label="$t('semanticDesigner.attributeSortBy')"
                @update:model-value="(v: string) => edit(patchAttribute(model, attribute!.name, { sort_by: v }))" />
        <span class="muted small">{{ $t('semanticDesigner.attributeSortByHelp') }}</span>
      </label>
      <label class="chk"><input type="checkbox" :checked="!!attribute.hidden" :disabled="!editable" @change="edit(patchAttribute(model, attribute!.name, { hidden: ($event.target as HTMLInputElement).checked }))"><span>{{ $t('semanticDesigner.hidden') }}</span></label>
      <p v-if="attribute.hidden" class="muted small">{{ $t('semanticDesigner.hiddenHelp') }}</p>
      <button v-if="editable" type="button" class="danger-b" @click="dropAttribute"><Trash2 :size="13" /> {{ $t('semanticDesigner.removeAttribute') }}</button>
    </template>

    <!-- a measure -->
    <template v-else-if="measure">
      <h2>{{ $t('semanticDesigner.measureTitle') }}</h2>
      <label class="f"><span>{{ $t('semanticModels.nameLabel') }}</span>
        <input v-model="nameText" type="text" maxlength="120" :readonly="!editable" @blur="commitName" @keydown.enter.prevent="commitName">
      </label>
      <div class="f">
        <label :for="hid('expr')">{{ $t('semanticDesigner.formula') }}</label>
        <RdExprInput :id="hid('expr')" :model-value="measure.expression" :fields="fields" :params="[]" :problem="exprProblem" :disabled="!editable" multiline mode="model"
                     :label="$t('semanticDesigner.formula')" :placeholder="$t('semanticDesigner.formulaPlaceholder')"
                     @update:model-value="(v: string) => edit(patchMeasure(model, measure!.name, { expression: v }))" />
        <p class="muted small">{{ $t('semanticDesigner.measureFormulaHelp') }}</p>
        <p v-if="outside.length" class="muted small" data-outside>{{ $t('semanticDesigner.looksOutside', { names: outside.join(', ') }) }}</p>
        <p v-if="inOrder" class="muted small" data-outside-order>{{ $t('semanticDesigner.looksOutsideOrder') }}</p>
        <p v-if="addsUp" class="muted small" data-outside-adds>{{ $t('semanticDesigner.looksOutsideAdds') }}</p>
        <p v-if="needsDate" class="muted small" data-outside-date>{{ $t('semanticDesigner.looksOutsideDate') }}</p>
        <p v-if="needsFinerDate" class="muted small" data-outside-ytd>{{ $t('semanticDesigner.looksOutsideYtd') }}</p>
      </div>
      <div class="f">
        <label :for="hid('fmt')">{{ $t('semanticDesigner.format') }}</label>
        <div class="fmt">
          <input :id="hid('fmt')" :value="measure.format ?? ''" type="text" maxlength="100" spellcheck="false" :readonly="!editable" :placeholder="$t('semanticDesigner.formatNone')"
                 @input="edit(patchMeasure(model, measure!.name, { format: ($event.target as HTMLInputElement).value || undefined }))">
          <Select :model-value="null" :options="formatOptions" :disabled="!editable" :placeholder="$t('semanticDesigner.formatPresets')" :aria-label="$t('semanticDesigner.formatPresets')"
                  @update:model-value="(v: string) => edit(patchMeasure(model, measure!.name, { format: v }))" />
        </div>
      </div>
      <label class="f"><span>{{ $t('semanticModels.descriptionLabel') }}</span>
        <textarea :value="measure.description ?? ''" rows="2" maxlength="2000" :readonly="!editable" @input="edit(patchMeasure(model, measure!.name, { description: ($event.target as HTMLTextAreaElement).value }))" />
      </label>
      <!-- semi-additive: the attributes the measure is not added along, in an order that is a choice -->
      <div ref="semiBox" class="f semi" role="group" :aria-labelledby="hid('semi')">
        <span :id="hid('semi')">{{ $t('semanticDesigner.semiTitle') }}</span>
        <p class="muted small">{{ $t('semanticDesigner.semiHelp') }}</p>
        <ol v-if="semiItems.length" class="sl">
          <li v-for="(it, j) in semiItems" :key="semiRowKeys[j]">
            <div class="sr">
              <span class="ord" aria-hidden="true">{{ j + 1 }}</span>
              <Select :model-value="it.attribute" :options="semiAttrOptions(j)" searchable :disabled="!editable" :aria-label="$t('semanticDesigner.semiAttribute') + ' ' + (j + 1)"
                      @update:model-value="(v: string) => edit(patchSemiItem(model, measure!.name, j, { attribute: v }))" />
              <Select :model-value="it.take" :options="takeChoices" :disabled="!editable" :aria-label="$t('semanticDesigner.semiTake') + ': ' + it.attribute"
                      @update:model-value="(v: string) => edit(patchSemiItem(model, measure!.name, j, { take: v as any }))" />
              <template v-if="editable">
                <button type="button" class="ib" data-semi="earlier" :disabled="j === 0" :aria-label="$t('semanticDesigner.semiMoveEarlier') + ': ' + it.attribute" @click="moveSemi(j, -1)"><ArrowUp :size="12" /></button>
                <button type="button" class="ib" data-semi="later" :disabled="j === semiItems.length - 1" :aria-label="$t('semanticDesigner.semiMoveLater') + ': ' + it.attribute" @click="moveSemi(j, 1)"><ArrowDown :size="12" /></button>
                <button type="button" class="ib" data-semi="remove" :aria-label="$t('semanticDesigner.semiRemove') + ': ' + it.attribute" @click="removeSemi(j)"><X :size="12" /></button>
              </template>
            </div>
            <p v-for="(p, k) in semiRowProblems(j)" :key="k" class="bad" role="alert">{{ p.message }}</p>
          </li>
        </ol>
        <p v-else class="muted small">{{ $t('semanticDesigner.semiNone') }}</p>
        <button v-if="editable" type="button" class="linkb own" data-semi="add" :disabled="!canAddSemi" @click="edit(addSemiItem(model, measure!.name))"><Plus :size="12" /> {{ $t('semanticDesigner.semiAdd') }}</button>
        <details class="why">
          <summary>{{ $t('semanticDesigner.semiOrderTitle') }}</summary>
          <p class="small">{{ $t('semanticDesigner.semiOrderBody') }}</p>
          <p class="small">{{ $t('semanticDesigner.semiOrderExample') }}</p>
          <p class="small">{{ $t('semanticDesigner.semiOrderSwapped') }}</p>
          <p class="small">{{ $t('semanticDesigner.semiGrain') }}</p>
        </details>
      </div>
      <label class="chk"><input type="checkbox" :checked="!!measure.certified" :disabled="!editable" @change="edit(patchMeasure(model, measure!.name, { certified: ($event.target as HTMLInputElement).checked }))"><span>{{ $t('semanticDesigner.certified') }}</span></label>
      <label class="chk"><input type="checkbox" :checked="!!measure.hidden" :disabled="!editable" @change="edit(patchMeasure(model, measure!.name, { hidden: ($event.target as HTMLInputElement).checked }))"><span>{{ $t('semanticDesigner.hidden') }}</span></label>
    </template>

    <!-- a hierarchy -->
    <template v-else-if="hierarchy">
      <h2>{{ $t('semanticDesigner.hierarchyTitle') }}</h2>
      <label class="f"><span>{{ $t('semanticModels.nameLabel') }}</span>
        <input v-model="nameText" type="text" maxlength="120" :readonly="!editable" @blur="commitName" @keydown.enter.prevent="commitName">
      </label>
      <div class="f">
        <span>{{ $t('semanticDesigner.levels') }}</span>
        <ol class="lv">
          <li v-for="(l, i) in hierarchy.levels" :key="`${i}-${l}`">
            <span class="ln">{{ l }}</span>
            <button v-if="editable" type="button" class="ib" :disabled="i === 0" :aria-label="$t('semanticDesigner.moveUp') + ': ' + l" @click="moveLevel(i, -1)"><ArrowUp :size="12" /></button>
            <button v-if="editable" type="button" class="ib" :disabled="i === hierarchy.levels.length - 1" :aria-label="$t('semanticDesigner.moveDown') + ': ' + l" @click="moveLevel(i, 1)"><ArrowDown :size="12" /></button>
            <button v-if="editable" type="button" class="ib" :aria-label="$t('semanticDesigner.removeLevel') + ': ' + l"
                    @click="edit(patchHierarchy(model, selection.key as number, { levels: hierarchy!.levels.filter((_, j) => j !== i) }))"><X :size="12" /></button>
          </li>
        </ol>
        <Select v-if="editable" :model-value="null" :options="levelOptions" searchable :placeholder="$t('semanticDesigner.addLevel')" :aria-label="$t('semanticDesigner.addLevel')"
                @update:model-value="(v: string) => edit(patchHierarchy(model, selection.key as number, { levels: [...hierarchy!.levels, v] }))" />
        <p class="muted small"><Plus :size="11" aria-hidden="true" /> {{ $t('semanticDesigner.levelsHelp') }}</p>
      </div>
    </template>

    <!-- an aggregate -->
    <template v-else-if="aggregate">
      <h2>{{ $t('semanticDesigner.aggregateTitle') }}</h2>
      <p class="muted small">{{ $t('semanticDesigner.aggregateHelp') }}</p>
      <label class="f"><span>{{ $t('semanticModels.nameLabel') }}</span>
        <input v-model="nameText" type="text" maxlength="120" :readonly="!editable" @blur="commitName" @keydown.enter.prevent="commitName">
      </label>
      <div class="f">
        <span>{{ $t('semanticDesigner.aggregateGrain') }}</span>
        <ol class="lv">
          <li v-for="(l, i) in aggregate.grain" :key="`${i}-${l}`">
            <span class="ln">{{ l }}</span>
            <button v-if="editable" type="button" class="ib" :disabled="i === 0" :aria-label="$t('semanticDesigner.moveUp') + ': ' + l" @click="moveGrain(i, -1)"><ArrowUp :size="12" /></button>
            <button v-if="editable" type="button" class="ib" :disabled="i === aggregate.grain.length - 1" :aria-label="$t('semanticDesigner.moveDown') + ': ' + l" @click="moveGrain(i, 1)"><ArrowDown :size="12" /></button>
            <button v-if="editable" type="button" class="ib" :aria-label="$t('semanticDesigner.removeGrain') + ': ' + l"
                    @click="edit(patchAggregate(model, selection.key as number, { grain: aggregate!.grain.filter((_, j) => j !== i) }))"><X :size="12" /></button>
          </li>
        </ol>
        <Select v-if="editable && aggregate.grain.length < MAX_GRAIN" :model-value="null" :options="grainOptions" searchable :placeholder="$t('semanticDesigner.addGrain')" :aria-label="$t('semanticDesigner.addGrain')"
                @update:model-value="(v: string) => edit(patchAggregate(model, selection.key as number, { grain: [...aggregate!.grain, v] }))" />
        <p class="muted small"><Plus :size="11" aria-hidden="true" /> {{ $t('semanticDesigner.grainHelp') }}</p>
      </div>
    </template>

    <!-- a row rule -->
    <template v-else-if="rule">
      <h2>{{ $t('semanticDesigner.ruleTitle') }}</h2>
      <p class="muted small">{{ $t('semanticDesigner.ruleHelp') }}</p>
      <label class="f"><span>{{ $t('semanticDesigner.ruleAttribute') }}</span>
        <Select :model-value="rule.attribute" :options="attrOptions" searchable :disabled="!editable" :aria-label="$t('semanticDesigner.ruleAttribute')"
                @update:model-value="(v: string) => edit(patchRowRule(model, selection.key as number, { attribute: v }))" />
      </label>
      <label class="f"><span>{{ $t('semanticDesigner.rulePermissions') }}</span>
        <Select :model-value="rule.permissions?.datasource_id" :options="dsOptions" searchable :disabled="!editable" :aria-label="$t('semanticDesigner.rulePermissions')"
                @update:model-value="(v: number) => edit(patchRowRule(model, selection.key as number, { datasource_id: v, who: '', value: '' }))" />
      </label>
      <label class="f"><span>{{ $t('semanticDesigner.ruleWho') }}</span>
        <Select :model-value="rule.permissions?.who" :options="ruleCols" :disabled="!editable || !ruleCols.length" :aria-label="$t('semanticDesigner.ruleWho')"
                @update:model-value="(v: string) => edit(patchRowRule(model, selection.key as number, { who: v }))" />
      </label>
      <label class="f"><span>{{ $t('semanticDesigner.ruleValue') }}</span>
        <Select :model-value="rule.permissions?.value" :options="ruleCols" :disabled="!editable || !ruleCols.length" :aria-label="$t('semanticDesigner.ruleValue')"
                @update:model-value="(v: string) => edit(patchRowRule(model, selection.key as number, { value: v }))" />
      </label>
      <p class="muted small">{{ $t('semanticDesigner.ruleClosed') }}</p>
      <p v-if="writersText" class="muted small" data-writers>{{ writersText }}</p>
      <p v-if="widerText" class="wider small" role="status" data-writers-wider><CircleAlert :size="13" aria-hidden="true" /> {{ widerText }}</p>
    </template>
  </div>
</template>

<style scoped>
.wider { margin: 0; display: flex; gap: 6px; align-items: flex-start; color: var(--warning); line-height: 1.4; }
.wider svg { flex: none; margin-top: 2px; }
.in { display: flex; flex-direction: column; gap: 12px; padding: 14px; min-width: 0; }
h2 { margin: 0; font-size: 13.5px; }
.f { display: flex; flex-direction: column; gap: 4px; font-size: 12px; color: var(--muted); min-width: 0; }
.f > label, .f > span { font-weight: 500; }
.f input, .f textarea { font-size: 13px; color: var(--text); }
.f textarea { resize: vertical; font: inherit; font-size: 13px; }
.chk { display: flex; gap: 8px; align-items: center; font-size: 12.5px; }
.small { font-size: 11.5px; margin: 0; line-height: 1.45; }
.warn { margin: 0; font-size: 11.5px; color: var(--warning); display: flex; gap: 5px; align-items: flex-start; line-height: 1.35; }
.warn svg { flex: none; margin-top: 2px; }
.linkb { border: 0; background: transparent; box-shadow: none; color: var(--accent-hi); font-size: 12px; padding: 0 0 0 4px; display: inline-flex; align-items: center; gap: 4px; }
.linkb:hover { box-shadow: none; text-decoration: underline; text-underline-offset: 2px; }
.plain-b { display: inline-flex; align-items: center; gap: 6px; font-size: 12px; align-self: flex-start; }
.danger-b { display: inline-flex; align-items: center; gap: 6px; font-size: 12px; align-self: flex-start; color: var(--danger-text); }
.row { display: flex; gap: 8px; flex-wrap: wrap; }
.row button { display: inline-flex; align-items: center; gap: 6px; font-size: 12px; }
.pair { display: grid; grid-template-columns: minmax(0, 1fr) auto minmax(0, 1fr) auto; gap: 4px; align-items: center; }
.eq { color: var(--muted); font-size: 12px; }
.bad { margin: 0; color: var(--danger); font-size: 12px; line-height: 1.4; overflow-wrap: anywhere; }
.seg { display: inline-flex; border: 1px solid var(--border); border-radius: var(--radius-control); overflow: hidden; align-self: flex-start; }
.seg button { border: 0; border-radius: 0; box-shadow: none; background: transparent; font-size: 12px; padding: 4px 10px; color: var(--muted); }
.seg button.on { background: var(--tint-accent); color: var(--text); }
.fmt { display: grid; grid-template-columns: minmax(0, 1fr) 96px; gap: 6px; }
.fmt input { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12px; padding: 5px 8px; }
.attrs { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 2px; }
.attrs li { display: flex; align-items: baseline; gap: 6px; min-width: 0; }
.attrs .linkb { padding: 0; font-size: 12.5px; text-align: left; overflow-wrap: anywhere; }
.attrs .small { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 11px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.lv { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 3px; }
.lv li { display: flex; align-items: center; gap: 2px; padding: 3px 6px; border: 1px solid var(--border-soft); border-radius: var(--radius-small); background: var(--bg-soft); }
.ln { flex: 1; min-width: 0; font-size: 12.5px; color: var(--text); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.semi { gap: 6px; }
.sl { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 6px; }
/* the inspector is narrow: the attribute and the buttons on a line, what is taken under the attribute */
.sr { display: grid; grid-template-columns: auto minmax(0, 1fr) auto auto auto; gap: 3px 3px; align-items: center; }
.sr > :nth-child(3) { grid-column: 2 / 3; grid-row: 2; }
.ord { font-size: 11px; font-weight: 600; color: var(--muted); width: 16px; text-align: center; }
.linkb.own { padding: 0; align-self: flex-start; }
.linkb:disabled { opacity: 0.4; text-decoration: none; }
.why { font-size: 12px; }
.why summary { cursor: pointer; color: var(--accent-hi); }
.why summary:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
.why p { margin: 6px 0 0; }
.ib { border: 0; background: transparent; box-shadow: none; padding: 3px; color: var(--muted); display: inline-grid; place-items: center; border-radius: var(--radius-small); }
.ib:hover:not(:disabled) { color: var(--text); background: var(--panel-2); box-shadow: none; }
.ib:disabled { opacity: 0.3; }
</style>
