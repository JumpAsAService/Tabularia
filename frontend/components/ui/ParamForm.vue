<script setup lang="ts">
import { isSuperseded } from '~/composables/usePreviewSlots'
import { reactive, computed, watch, ref, shallowRef, nextTick, onBeforeUnmount, onUpdated } from 'vue'
import { useI18n } from 'vue-i18n'
import { Info, X, Calendar, Play, GripVertical, Search, ArrowUpNarrowWide, ArrowDownWideNarrow, ChevronUp, ChevronDown } from 'lucide-vue-next'
import type { ColumnInfo } from '~/composables/useApi'
import { typedValue, typedValueText } from '~/composables/typedValue'
import ChoiceFigure from '~/components/ui/ChoiceFigure.vue'
import { keyNames, platformIsMac } from '~/composables/appKeys'
import { byHand } from '~/composables/lastPress'
import { createHandSort, handIndex } from '~/composables/handSort'
import { rowKey } from '~/composables/rowKeys'
import {
  OP_SPECS,
  FILTER_OPERATORS,
  AGG_FUNCS,
  DTYPES,
  JOIN_HOWS,
  NO_VALUE_OPERATORS,
  OPERATOR_LABELS,
  AGG_LABELS,
  DTYPE_LABELS,
  STRATEGY_LABELS,
  type FieldSpec,
} from '~/composables/useFlowModel'

const props = defineProps<{
  nodeId: string
  opType: string
  params: Record<string, any>
  inputColumns: ColumnInfo[]
  rightColumns?: ColumnInfo[]
  // the node's columns are being resolved (preview upstream in progress)
  columnsLoading?: boolean
  // inside a foreach container: {{...}} placeholders usable everywhere
  placeholders?: string[]
  // loads a column's distinct values (for the in/not_in picker)
  fetchDistinct?: (column: string) => Promise<any[]>
}>()
const emit = defineEmits<{
  (e: 'update', params: Record<string, any>): void
  (e: 'preview'): void // MANUAL preview (SQL node): not on every key
}>()
const { t } = useI18n()
const keys = keyNames(platformIsMac())
const moveKeys = keys.chord(keys.shift, '↑ ↓')

const spec = computed<FieldSpec[]>(() => OP_SPECS[props.opType] ?? [])
const leftNames = computed(() => props.inputColumns.map((c) => c.name))
const rightNames = computed(() => (props.rightColumns ?? []).map((c) => c.name))
// placeholder options ready to use ("{{column}}") for the selectors
const phOptions = computed(() => (props.placeholders ?? []).map((p) => `{{${p}}}`))

// columns selectable for a field (for the join's 'on' = intersection)
function optionsFor(field: FieldSpec): string[] {
  if (props.opType === 'join' && field.key === 'on') {
    const r = new Set(rightNames.value)
    return leftNames.value.filter((n) => r.has(n))
  }
  return leftNames.value
}

// ── Filter on time columns → calendar input ────────────────────────
// dtype (from the backend: 'Date', "Datetime(...)", 'Time') of the chosen column
const temporalInputType = computed<'date' | 'datetime-local' | 'time' | null>(() => {
  const dt = props.inputColumns.find((c) => c.name === state.column)?.dtype ?? ''
  if (dt.startsWith('Datetime')) return 'datetime-local'
  if (dt === 'Date') return 'date'
  if (dt === 'Time') return 'time'
  return null
})
// single-value operators that make sense with the calendar
const SINGLE_DATE_OPERATORS = new Set(['eq', 'ne', 'gt', 'ge', 'lt', 'le'])

// diagnostic message when the join has no key columns available
const joinOnDiag = computed(() => {
  if (!leftNames.value.length) return t('paramForm.joinDiagNoLeft')
  if (!rightNames.value.length) return t('paramForm.joinDiagNoRight')
  return t('paramForm.joinDiagNoCommon')
})

function emptyMessage(field: FieldSpec): string {
  if (props.opType === 'join' && field.key === 'on') return joinOnDiag.value
  return t('paramForm.noColumnsAvailable')
}

// ── Local editable state ────────────────────────────────────────────────
const state = reactive<Record<string, any>>({})
const castRows = reactive<{ column: string; dtype: string }[]>([])
const renameRows = reactive<{ from: string; to: string }[]>([])
const fillRows = reactive<{ column: string; value: string }[]>([])
const aggRows = reactive<{ column: string; func: string; alias: string }[]>([])
const exprRows = reactive<{ name: string; expr: string }[]>([])
// join: left key → right key pairs (different names too)
const joinRows = reactive<{ left: string; right: string }[]>([])
// sort: the keys in order, a direction each
const sortRows = reactive<{ column: string; desc: boolean }[]>([])
// reorder: the columns' current order (drag-and-drop)
const reorderCols = reactive<string[]>([])

// the stored type of a column, as the engine reports it ('' while unknown)
function dtypeOf(column: string | undefined): string {
  return props.inputColumns.find((c) => c.name === column)?.dtype ?? ''
}

// what the form last sent, or last showed (see the watchers below rebuild)
let lastEmitted = ''
const paramsKey = (p: Record<string, any> | null | undefined) => JSON.stringify({ ...(p ?? {}), id: undefined })

// The rows a press adds, takes away or moves make room for each other (`v-rows`). A form rebuilt
// (another node, Undo) has other rows, not rows that moved: it stands there at once. Nor does a
// row put down by hand move the others: they had made room already (composables/handSort.ts).
let rebuilt = false
let landed = false
onUpdated(() => { rebuilt = landed = false })
const slides = () => ({ way: byHand() && !rebuilt && !landed ? 0 as const : null })

// ── Rows put in order by hand ───────────────────────────────────────────────
function putInPlace<T>(rows: T[], from: number, to: number) {
  const [moved] = rows.splice(from, 1)
  rows.splice(to, 0, moved!)
}
/** said to a screen reader, which sees no row move */
const placeSaid = ref('')
const tellPlace = (name: string, to: number, total: number) => { placeSaid.value = t('handSort.place', { name, n: to + 1, total }) }
const columnHand = createHandSort({
  rows: '.reorder-row',
  drop(from, to) {
    landed = true
    putInPlace(reorderCols, from, to)
    tellPlace(reorderCols[to]!, to, reorderCols.length)
    emitUpdate()
  },
})
// the numbers of the sort follow the hand: the row held over the first place says 1
const sortHeld = shallowRef<{ from: number; to: number } | null>(null)
const sortHand = createHandSort({
  rows: '.sortrow',
  over: (held) => { sortHeld.value = held },
  drop(from, to) {
    landed = true
    putInPlace(sortRows, from, to)
    tellPlace(sortRows[to]!.column || t('paramForm.columnPlaceholder'), to, sortRows.length)
    emitUpdate()
  },
})
onBeforeUnmount(() => { clearTimeout(carrying); columnHand.stop(); sortHand.stop() })

// The same by the keyboard: ↑ and ↓ walk the columns (one stop of Tab for all of them), with Shift
// they carry the one in focus. A key held down goes on; the node hears of it when it is let go.
const stopAt = ref('')
const reorderStop = computed(() => (reorderCols.includes(stopAt.value) ? stopAt.value : reorderCols[0]))
let carrying: ReturnType<typeof setTimeout> | undefined
function onReorderKey(e: KeyboardEvent, i: number) {
  if (e.ctrlKey || e.metaKey || e.altKey) return
  const last = reorderCols.length - 1
  const to = e.key === 'ArrowUp' ? i - 1 : e.key === 'ArrowDown' ? i + 1 : e.key === 'Home' ? 0 : e.key === 'End' ? last : null
  if (to === null) return
  e.preventDefault()
  e.stopPropagation()
  if (to < 0 || to > last || to === i) return
  const row = e.currentTarget as HTMLElement
  if (!e.shiftKey) return focusRow([...row.parentElement!.children][to] as HTMLElement)
  putInPlace(reorderCols, i, to)
  tellPlace(reorderCols[to]!, to, reorderCols.length)
  clearTimeout(carrying)
  carrying = undefined
  if (e.repeat) carrying = setTimeout(onReorderRelease, 250)
  else emitUpdate()
  void nextTick(() => focusRow(row))
}
function onReorderRelease() {
  if (!carrying) return
  clearTimeout(carrying)
  carrying = undefined
  emitUpdate()
}
function focusRow(row: HTMLElement | undefined) {
  row?.focus({ preventScroll: true })
  row?.scrollIntoView({ block: 'nearest' })
}

// rebuilds the local state from the params when the node/operation changes
function rebuild() {
  rebuilt = true
  clearTimeout(carrying)
  columnHand.stop()
  sortHand.stop()
  lastEmitted = paramsKey(props.params) // the form now shows these: Redo after Undo differs again
  for (const k of Object.keys(state)) delete state[k]
  castRows.length = renameRows.length = fillRows.length = aggRows.length = exprRows.length = joinRows.length = 0
  sortRows.length = 0
  reorderCols.length = 0
  const p = props.params ?? {}

  for (const f of spec.value) {
    switch (f.control) {
      case 'columns':
        // a single value saved when the field was a dropdown (e.g. pivot `on` before the
        // multi-column) becomes a one-item list
        state[f.key] = Array.isArray(p[f.key]) ? [...p[f.key]] : (typeof p[f.key] === 'string' && p[f.key] ? [p[f.key]] : [])
        break
      case 'value':
        state.__value = typedValueText(p.value)
        // bounds of the time between (when the saved value is a pair)
        state.__lo = Array.isArray(p.value) ? String(p.value[0] ?? '') : ''
        state.__hi = Array.isArray(p.value) ? String(p.value[1] ?? '') : ''
        // values of the in/not_in picker (saved list)
        state.__inValues = Array.isArray(p.value) ? [...p.value] : []
        // free-text mode: turned on again when the saved value uses placeholders
        state.__phmode = JSON.stringify(p.value ?? '').includes('{{')
        break
      case 'json':
        state[`__json_${f.key}`] = p[f.key] != null ? JSON.stringify(p[f.key]) : ''
        break
      case 'castlist':
        for (const [c, d] of Object.entries(p.columns ?? {})) castRows.push({ column: c, dtype: String(d) })
        break
      case 'renamelist':
        for (const [from, to] of Object.entries(p.mapping ?? {})) renameRows.push({ from, to: String(to) })
        break
      case 'filllist':
        for (const [c, v] of Object.entries(p.columns ?? {})) fillRows.push({ column: c, value: typedValueText(v) })
        break
      case 'agglist':
        for (const a of p.aggregations ?? []) aggRows.push({ column: a.column, func: a.func, alias: a.alias ?? '' })
        break
      case 'exprlist':
        for (const c of p.columns ?? []) exprRows.push({ name: c.name ?? '', expr: c.expr ?? '' })
        if (!exprRows.length) exprRows.push({ name: '', expr: '' }) // start with a row ready
        break
      case 'joinkeys':
        // accepts both 'on' (equal names, existing flows) and 'left_on'/'right_on'
        if (Array.isArray(p.left_on) && Array.isArray(p.right_on)) {
          const n = Math.min(p.left_on.length, p.right_on.length)
          for (let i = 0; i < n; i++) joinRows.push({ left: String(p.left_on[i]), right: String(p.right_on[i]) })
        } else if (Array.isArray(p.on)) {
          for (const c of p.on) joinRows.push({ left: String(c), right: String(c) })
        }
        if (!joinRows.length) joinRows.push({ left: '', right: '' }) // a row ready
        break
      case 'reorder':
        syncReorder() // saved order + any new columns upstream (at the end)
        break
      case 'sortlist': {
        // `by` one column or a list; `descending` one yes/no for all (flows saved
        // before) or one per column
        const by: string[] = Array.isArray(p.by) ? p.by : p.by ? [p.by] : []
        by.forEach((c, i) => sortRows.push({ column: String(c), desc: Array.isArray(p.descending) ? !!p.descending[i] : !!p.descending }))
        if (!sortRows.length) sortRows.push({ column: '', desc: false }) // a row ready
        break
      }
      default:
        state[f.key] = p[f.key]
    }
  }
}
// Rebuilt for another node, another operation type, and whenever the node's params
// change from outside the form: Undo and Redo restore an older version of the same
// node. Rebuilt only for a new node id, the form kept showing values the node no
// longer had, and the next edit wrote them back. A source filter's `id` is the
// panel's, not a parameter: it does not count.
watch(() => [props.nodeId, props.opType], rebuild, { immediate: true })
watch(
  () => props.params,
  (p) => {
    if (paramsKey(p) !== lastEmitted) rebuild()
  },
  { deep: true },
)

// reorder: keeps the current order for the existing columns and appends the new ones.
// The columns upstream arrive async → resynchronize when they change.
function syncReorder() {
  const all = leftNames.value
  if (!all.length) return
  const basis = reorderCols.length ? [...reorderCols] : (Array.isArray(props.params?.columns) ? props.params.columns : [])
  const kept = basis.filter((c: string) => all.includes(c))
  const added = all.filter((c) => !kept.includes(c))
  if (added.length || kept.length !== reorderCols.length) columnHand.stop()
  reorderCols.splice(0, reorderCols.length, ...kept, ...added)
}
watch(leftNames, () => { if (props.opType === 'reorder') syncReorder() })

// ── Picker of the distinct values for in/not_in ──────────────────────────────
const IN_OPERATORS = new Set(['in', 'not_in'])
const isInOperator = computed(() => IN_OPERATORS.has(state.operator))
const distinctValues = ref<any[] | null>(null)
const distinctLoading = ref(false)
const distinctCache = new Map<string, any[]>() // per column, within this node

async function loadDistinct(column: string) {
  if (!props.fetchDistinct || !column) return
  if (distinctCache.has(column)) {
    distinctValues.value = distinctCache.get(column)!
    return
  }
  distinctLoading.value = true
  try {
    const vals = await props.fetchDistinct(column)
    distinctCache.set(column, vals)
    distinctValues.value = vals
  } catch (e) {
    if (!isSuperseded(e)) distinctValues.value = []
  } finally {
    distinctLoading.value = false
  }
}

watch(
  () => [state.operator, state.column],
  () => {
    if (isInOperator.value && state.column) loadDistinct(state.column)
  },
  { immediate: true },
)

function onInValues(values: any[]) {
  state.__inValues = values
  emitUpdate()
}

// ── Building the params from the form ───────────────────────────────────────
function build(): Record<string, any> {
  const out: Record<string, any> = {}
  for (const f of spec.value) {
    switch (f.control) {
      case 'columns': {
        const arr = state[f.key] ?? []
        if (arr.length) out[f.key] = arr
        break
      }
      case 'value':
        if (NO_VALUE_OPERATORS.has(state.operator)) break
        if (IN_OPERATORS.has(state.operator)) {
          // list from the picker (the types stay the data's original ones)
          if ((state.__inValues ?? []).length) out.value = [...state.__inValues]
        } else if (temporalInputType.value && !state.__phmode && state.operator === 'between') {
          // pair of dates from the calendars: sent only when both are there
          if (state.__lo && state.__hi) out.value = [state.__lo, state.__hi]
        } else if (temporalInputType.value && !state.__phmode && SINGLE_DATE_OPERATORS.has(state.operator)) {
          if (state.__value) out.value = state.__value // ISO string from the calendar
        } else {
          // read as the column stores values; an empty box sends nothing
          const value = typedValue(state.__value, dtypeOf(state.column))
          if (value !== undefined) out.value = value
        }
        break
      case 'number':
        if (state[f.key] !== '' && state[f.key] != null) out[f.key] = Number(state[f.key])
        break
      case 'boolean':
        out[f.key] = !!state[f.key]
        break
      case 'json': {
        const raw = (state[`__json_${f.key}`] ?? '').trim()
        if (raw) {
          try {
            out[f.key] = JSON.parse(raw)
          } catch {
            /* invalid JSON: do not send the field until it is correct */
          }
        }
        break
      }
      case 'castlist':
        out.columns = Object.fromEntries(castRows.filter((r) => r.column && r.dtype).map((r) => [r.column, r.dtype]))
        break
      case 'renamelist':
        out.mapping = Object.fromEntries(renameRows.filter((r) => r.from && r.to).map((r) => [r.from, r.to]))
        break
      case 'filllist':
        out.columns = Object.fromEntries(
          fillRows
            .map((r) => [r.column, typedValue(r.value, dtypeOf(r.column))] as const)
            .filter(([column, value]) => column && value !== undefined),
        )
        break
      case 'agglist':
        out.aggregations = aggRows
          .filter((r) => r.column && r.func)
          .map((r) => ({ column: r.column, func: r.func, ...(r.alias ? { alias: r.alias } : {}) }))
        break
      case 'exprlist':
        out.columns = exprRows
          .filter((r) => r.name.trim() && r.expr.trim())
          .map((r) => ({ name: r.name.trim(), expr: r.expr.trim() }))
        break
      case 'joinkeys': {
        const rows = joinRows.filter((r) => r.left && r.right)
        if (rows.length) {
          if (rows.every((r) => r.left === r.right)) {
            out.on = rows.map((r) => r.left) // equal names → 'on' (compatible, cross-engine)
          } else {
            out.left_on = rows.map((r) => r.left)
            out.right_on = rows.map((r) => r.right)
          }
        }
        break
      }
      case 'reorder':
        if (reorderCols.length) out.columns = [...reorderCols]
        break
      case 'sortlist': {
        const rows = sortRows.filter((r) => r.column)
        if (rows.length) {
          out.by = rows.map((r) => r.column)
          out.descending = rows.map((r) => r.desc)
        }
        break
      }
      default:
        if (state[f.key] !== undefined && state[f.key] !== '') out[f.key] = state[f.key]
    }
  }
  return out
}
function emitUpdate() {
  const out = build()
  lastEmitted = paramsKey(out)
  emit('update', out)
}
// SQL node: the preview is launched ONLY on command (button / Cmd-Ctrl+Enter), never at
// every key. First it saves the current text in the params, then asks for the run.
function emitPreviewNow() {
  emitUpdate()
  emit('preview')
}

// helper toggle per multi-select a checkbox
function toggleColumn(key: string, name: string) {
  const arr: string[] = state[key] ?? (state[key] = [])
  const i = arr.indexOf(name)
  if (i >= 0) arr.splice(i, 1)
  else arr.push(name)
  emitUpdate()
}
function isChecked(key: string, name: string): boolean {
  return (state[key] ?? []).includes(name)
}

// handling the lists' rows
function addCast() { castRows.push({ column: '', dtype: 'int' }); }
function addRename() { renameRows.push({ from: '', to: '' }); }
function addFill() { fillRows.push({ column: '', value: '' }); }
function addAgg() { aggRows.push({ column: '', func: 'sum', alias: '' }); aggQuery.value = '' }

// search among the columns to TICK (the `columns` control: group by keys, select,
// drop, …): with wide tables the checkbox list is long. It filters only the view; the
// ticks given already stay (even when hidden by the filter).
const COL_SEARCH_THRESHOLD = 8
const colQuery = reactive<Record<string, string>>({})
function filterCols(key: string, names: string[]): string[] {
  const q = (colQuery[key] ?? '').trim().toLowerCase()
  return q ? names.filter((n) => n.toLowerCase().includes(q)) : names
}
function checkedCount(key: string): number {
  const v = state[key]
  return Array.isArray(v) ? v.length : 0
}

// search among the aggregation rows (with many fields the list is long): filters by
// column / function / alias keeping the original INDEX, so removal and v-model work on
// the right row. It shows past a threshold.
const AGG_SEARCH_THRESHOLD = 2
const aggQuery = ref('')
const visibleAggRows = computed(() => {
  const q = aggQuery.value.trim().toLowerCase()
  const rows = aggRows.map((r, i) => ({ r, i }))
  if (!q) return rows
  return rows.filter(({ r }) =>
    [r.column, r.func, r.alias].some((v) => String(v ?? '').toLowerCase().includes(q)),
  )
})
function addExpr() { exprRows.push({ name: '', expr: '' }); }
function addJoinKey() { joinRows.push({ left: '', right: '' }); }
function removeRow(rows: any[], i: number) { rows.splice(i, 1); emitUpdate() }

// sort: the first row decides, the next ones break the ties; the arrows move a key
function addSort() { sortRows.push({ column: '', desc: false }) }
function removeSort(i: number) {
  sortRows.splice(i, 1)
  if (!sortRows.length) sortRows.push({ column: '', desc: false })
  emitUpdate()
}
function moveSort(i: number, by: number) {
  const j = i + by
  if (j < 0 || j >= sortRows.length) return
  const arrow = document.activeElement as HTMLElement | null
  putInPlace(sortRows, i, j)
  tellPlace(sortRows[j]!.column || t('paramForm.columnPlaceholder'), j, sortRows.length)
  emitUpdate()
  // the arrow pressed keeps the focus, which a row that changes place loses; at the end of the
  // list it is the other arrow, the only one left
  void nextTick(() => {
    if (!arrow?.closest('.mv')) return
    const now = (arrow as HTMLButtonElement).disabled ? arrow.parentElement?.querySelector<HTMLElement>('.mv:enabled') : arrow
    if (now && document.activeElement !== now) now.focus({ preventScroll: true })
  })
}
function flipSort(r: { desc: boolean }) { r.desc = !r.desc; emitUpdate() }

// column options for the two sides of the join (distinct schemas)
const leftColOptions = computed(() => leftNames.value.map((n) => ({ value: n, label: n })))
const rightColOptions = computed(() => rightNames.value.map((n) => ({ value: n, label: n })))

// ── Options for the custom Select ──────────────────────────────────────────
// columns (+ grouped placeholders); withEmpty adds the "—" item
function columnSelectOptions(f?: FieldSpec, withEmpty = false) {
  const cols = (f ? optionsFor(f) : leftNames.value).map((n) => ({ value: n, label: n }))
  const ph = phOptions.value.map((p) => ({ value: p, label: p, group: 'placeholder' }))
  return [...(withEmpty ? [{ value: undefined, label: '—' }] : []), ...cols, ...ph]
}
const OPERATOR_OPTIONS = FILTER_OPERATORS.map((op) => ({ value: op, label: OPERATOR_LABELS[op] ?? op }))
// the word one looks for first, then what it does (the figure under it shows it)
const howOptions = computed(() => JOIN_HOWS.map((h) => ({ value: h, label: t(`choiceFigure.how.${h}`) })))
const howPicks = ref(0)
const DTYPE_OPTIONS = DTYPES.map((d) => ({ value: d, label: DTYPE_LABELS[d] ?? d }))
const FUNC_OPTIONS = AGG_FUNCS.map((fn) => ({ value: fn, label: AGG_LABELS[fn] ?? fn }))
const STRATEGY_OPTIONS = Object.entries(STRATEGY_LABELS).map(([value, label]) => ({ value, label }))
</script>

<template>
  <div class="paramform">
    <!-- columns being resolved: a skeleton in place of the false "no column" -->
    <div v-if="columnsLoading && !inputColumns.length" class="skcols" aria-busy="true">
      <span class="sk" style="width: 68%" />
      <span class="sk" style="width: 52%" />
      <span class="sk" style="width: 61%" />
    </div>
    <div v-else-if="!inputColumns.length" class="hint">
      <Info :size="13" /> {{ $t('paramForm.noUpstreamColumns') }}
    </div>

    <div v-for="f in spec" :key="f.key" class="field">
      <label>{{ $t(f.label) }}</label>

      <!-- column multi-select (+ the foreach's placeholders, if any) -->
      <div v-if="f.control === 'columns'" class="checks-wrap">
        <!-- search among the columns to tick (e.g. group by keys on wide tables): filters the
             list, the ticks all stay -->
        <div v-if="optionsFor(f).length + phOptions.length > COL_SEARCH_THRESHOLD" class="rowsearch">
          <Search :size="13" />
          <input v-model="colQuery[f.key]" type="text" :placeholder="$t('paramForm.searchColumnsPlaceholder')" />
          <span class="muted count">{{ checkedCount(f.key) }}/{{ optionsFor(f).length + phOptions.length }}</span>
          <button v-if="colQuery[f.key]" class="x" :title="$t('paramForm.clearSearch')" :aria-label="$t('paramForm.clearSearch')" @click="colQuery[f.key] = ''"><X :size="12" /></button>
        </div>
        <div class="checks">
          <label v-for="name in filterCols(f.key, optionsFor(f))" :key="name" class="chk">
            <input type="checkbox" :checked="isChecked(f.key, name)" @change="toggleColumn(f.key, name)" />
            {{ name }}
          </label>
          <label v-for="ph in filterCols(f.key, phOptions)" :key="ph" class="chk ph">
            <input type="checkbox" :checked="isChecked(f.key, ph)" @change="toggleColumn(f.key, ph)" />
            {{ ph }}
          </label>
          <span
            v-if="(optionsFor(f).length || phOptions.length) && !filterCols(f.key, optionsFor(f)).length && !filterCols(f.key, phOptions).length"
            class="muted nomatch"
          >{{ $t('paramForm.noColumnMatch') }}</span>
          <template v-if="!optionsFor(f).length && !phOptions.length">
            <span v-if="columnsLoading" class="sk" style="width: 130px" aria-busy="true" />
            <span v-else class="muted">{{ emptyMessage(f) }}</span>
          </template>
        </div>
      </div>

      <!-- single column select (+ the foreach's placeholders, if any) -->
      <Select
        v-else-if="f.control === 'column'"
        :model-value="state[f.key]"
        :options="columnSelectOptions(f, true)"
        searchable
        placeholder="—"
        @update:model-value="(v: any) => { state[f.key] = v; emitUpdate() }"
      />

      <!-- enumerated selects (readable labels, value = backend id) -->
      <Select
        v-else-if="f.control === 'operator'"
        :model-value="state.operator"
        :options="OPERATOR_OPTIONS"
        @update:model-value="(v: any) => { state.operator = v; emitUpdate() }"
      />
      <template v-else-if="f.control === 'how'">
        <Select
          :model-value="state[f.key]"
          :options="howOptions"
          @update:model-value="(v: any) => { if (v !== state[f.key]) howPicks++; state[f.key] = v; emitUpdate() }"
        />
        <ChoiceFigure kind="join" :choice="state[f.key]" :picks="howPicks" />
      </template>
      <Select
        v-else-if="f.control === 'func'"
        :model-value="state[f.key] ?? 'sum'"
        :options="FUNC_OPTIONS"
        @update:model-value="(v: any) => { state[f.key] = v; emitUpdate() }"
      />
      <Select
        v-else-if="f.control === 'strategy'"
        :model-value="state[f.key] ?? 'relaxed'"
        :options="STRATEGY_OPTIONS"
        @update:model-value="(v: any) => { state[f.key] = v; emitUpdate() }"
      />

      <!-- filter value -->
      <template v-else-if="f.control === 'value'">
        <span v-if="NO_VALUE_OPERATORS.has(state.operator)" class="muted">{{ $t('paramForm.noValueRequired') }}</span>

        <!-- in / not_in → multiselect with search on the real distinct values -->
        <ValuePicker
          v-else-if="isInOperator"
          :model-value="state.__inValues ?? []"
          :options="distinctValues"
          :loading="distinctLoading"
          :dtype="dtypeOf(state.column)"
          @update:model-value="onInValues"
        />

        <!-- time column + between → double calendar (from → to, inclusive) -->
        <div v-else-if="temporalInputType && !state.__phmode && state.operator === 'between'" class="daterange">
          <input :type="temporalInputType" v-model="state.__lo" @change="emitUpdate" />
          <span class="muted">→</span>
          <input :type="temporalInputType" v-model="state.__hi" @change="emitUpdate" />
          <button v-if="phOptions.length" class="phbtn" :title="$t('paramForm.usePlaceholder')" @click="state.__phmode = true">{&#8288;{ }&#8288;}</button>
        </div>

        <!-- time column + single comparison → calendar -->
        <div v-else-if="temporalInputType && !state.__phmode && SINGLE_DATE_OPERATORS.has(state.operator)" class="daterange">
          <input :type="temporalInputType" v-model="state.__value" @change="emitUpdate" />
          <button v-if="phOptions.length" class="phbtn" :title="$t('paramForm.usePlaceholder')" @click="state.__phmode = true">{&#8288;{ }&#8288;}</button>
        </div>

        <!-- every other case → free text (numbers, strings, lists, placeholders) -->
        <div v-else class="daterange">
          <input
            type="text"
            v-model="state.__value"
            :placeholder="phOptions.length ? $t('paramForm.valuePlaceholderPh', { ph: `{{${placeholders![0]}}}` }) : $t('paramForm.valuePlaceholderPlain')"
            @change="emitUpdate"
          />
          <button
            v-if="temporalInputType && state.__phmode"
            class="phbtn"
            :title="$t('paramForm.backToCalendar')"
            @click="state.__phmode = false"
          ><Calendar :size="13" /></button>
        </div>
      </template>

      <!-- free JSON (e.g. the foreach's static iterations) -->
      <textarea
        v-else-if="f.control === 'json'"
        v-model="state[`__json_${f.key}`]"
        rows="3"
        :placeholder="$t('paramForm.jsonPlaceholderExample')"
        @change="emitUpdate"
      />

      <!-- Execute SQL: the whole query; MANUAL preview (never at every key) -->
      <div v-else-if="f.control === 'sqltext'" class="sqlblock">
        <textarea
          v-model="state[f.key]"
          rows="9"
          spellcheck="false"
          class="sqlarea"
          :placeholder="$t('paramForm.sqlQueryPlaceholder')"
          @change="emitUpdate"
          @keydown.meta.enter.prevent="emitPreviewNow"
          @keydown.ctrl.enter.prevent="emitPreviewNow"
        />
        <div class="sqlactions">
          <button class="previewbtn" type="button" @click="emitPreviewNow">
            <Play :size="12" /> {{ $t('paramForm.previewButton') }}
          </button>
          <span class="sqlhint">
            {{ $t('paramForm.sqlInputTable') }} <code>self</code> {{ $t('paramForm.sqlInputAlias') }} <code>input</code>{{ $t('paramForm.sqlDialect') }}
            <br />{{ $t('paramForm.sqlManualPreview') }} <kbd>Ctrl/Cmd</kbd>+<kbd>Enter</kbd>.
          </span>
        </div>
      </div>

      <!-- plain scalars -->
      <input v-else-if="f.control === 'number'" type="number" v-model="state[f.key]" @change="emitUpdate" />
      <label v-else-if="f.control === 'boolean'" class="chk">
        <input type="checkbox" role="switch" v-model="state[f.key]" @change="emitUpdate" /> {{ $t('paramForm.yesLabel') }}
      </label>
      <input v-else-if="f.control === 'text'" type="text" v-model="state[f.key]" @change="emitUpdate" />

      <!-- cast: column → dtype rows -->
      <div v-else-if="f.control === 'castlist'" v-rows="slides()" class="rows">
        <div v-for="(r, i) in castRows" :key="rowKey(r)" class="row">
          <Select
            :model-value="r.column"
            :options="columnSelectOptions()"
            searchable
            :placeholder="$t('paramForm.columnPlaceholder')"
            @update:model-value="(v: any) => { r.column = v; emitUpdate() }"
          />
          <Select
            :model-value="r.dtype"
            :options="DTYPE_OPTIONS"
            class="funcsel"
            @update:model-value="(v: any) => { r.dtype = v; emitUpdate() }"
          />
          <button class="x" @click="removeRow(castRows, i)"><X :size="13" /></button>
        </div>
        <button @click="addCast">{{ $t('paramForm.addRow') }}</button>
      </div>

      <!-- rename: from → to rows -->
      <div v-else-if="f.control === 'renamelist'" v-rows="slides()" class="rows">
        <div v-for="(r, i) in renameRows" :key="rowKey(r)" class="row">
          <Select
            :model-value="r.from"
            :options="columnSelectOptions()"
            searchable
            :placeholder="$t('paramForm.columnPlaceholder')"
            @update:model-value="(v: any) => { r.from = v; emitUpdate() }"
          />
          <input type="text" v-model="r.to" :placeholder="$t('paramForm.newNamePlaceholder')" @change="emitUpdate" />
          <button class="x" @click="removeRow(renameRows, i)"><X :size="13" /></button>
        </div>
        <button @click="addRename">{{ $t('paramForm.addRow') }}</button>
      </div>

      <!-- fill_null: column → value rows -->
      <div v-else-if="f.control === 'filllist'" v-rows="slides()" class="rows">
        <div v-for="(r, i) in fillRows" :key="rowKey(r)" class="row">
          <Select
            :model-value="r.column"
            :options="columnSelectOptions()"
            searchable
            :placeholder="$t('paramForm.columnPlaceholder')"
            @update:model-value="(v: any) => { r.column = v; emitUpdate() }"
          />
          <input type="text" v-model="r.value" :placeholder="$t('paramForm.valuePlaceholder')" @change="emitUpdate" />
          <button class="x" @click="removeRow(fillRows, i)"><X :size="13" /></button>
        </div>
        <button @click="addFill">{{ $t('paramForm.addRow') }}</button>
      </div>

      <!-- compute: name → SQL expression rows -->
      <div v-else-if="f.control === 'exprlist'" v-rows="slides()" class="rows">
        <div v-for="(r, i) in exprRows" :key="rowKey(r)" class="exprrow">
          <div class="exprhead">
            <input type="text" v-model="r.name" :placeholder="$t('paramForm.columnNamePlaceholder')" @change="emitUpdate" />
            <button class="x" @click="removeRow(exprRows, i)"><X :size="13" /></button>
          </div>
          <textarea
            v-model="r.expr"
            rows="2"
            spellcheck="false"
            :placeholder="$t('paramForm.exprPlaceholder')"
            @change="emitUpdate"
          />
        </div>
        <button @click="addExpr">{{ $t('paramForm.addRow') }}</button>
        <p class="sqlhint">
          {{ $t('paramForm.exprHint') }}
        </p>
      </div>

      <!-- join: left key → right key pairs (different names too) -->
      <div v-else-if="f.control === 'joinkeys'" v-rows="slides()" class="rows">
        <div v-for="(r, i) in joinRows" :key="rowKey(r)" class="row">
          <Select
            :model-value="r.left"
            :options="leftColOptions"
            :placeholder="$t('paramForm.joinLeftKey')"
            @update:model-value="(v: any) => { r.left = v; emitUpdate() }"
          />
          <span class="jarrow">→</span>
          <Select
            :model-value="r.right"
            :options="rightColOptions"
            :placeholder="$t('paramForm.joinRightKey')"
            @update:model-value="(v: any) => { r.right = v; emitUpdate() }"
          />
          <button class="x" @click="removeRow(joinRows, i)"><X :size="13" /></button>
        </div>
        <button @click="addJoinKey">{{ $t('paramForm.addRow') }}</button>
        <span v-if="!leftNames.length || !rightNames.length" class="muted">{{ joinOnDiag }}</span>
      </div>

      <!-- reorder: the columns in order, put in place by hand or with Shift+↑ ↓ -->
      <template v-else-if="f.control === 'reorder'">
      <div v-rows="slides()" class="reorder" role="listbox" :aria-label="$t(f.label)" @keyup="onReorderRelease">
        <div
          v-for="(name, i) in reorderCols"
          :key="name"
          :data-key="name"
          class="reorder-row"
          role="option"
          :aria-selected="false"
          :aria-posinset="i + 1"
          :aria-setsize="reorderCols.length"
          aria-keyshortcuts="Shift+ArrowUp Shift+ArrowDown"
          :tabindex="name === reorderStop ? 0 : -1"
          @focus="stopAt = name"
          @keydown="onReorderKey($event, i)"
          @pointerdown="columnHand.take"
        >
          <span class="grip" data-grip aria-hidden="true"><GripVertical :size="13" /></span>
          <span class="reorder-name">{{ name }}</span>
        </div>
        <template v-if="!reorderCols.length">
          <span v-if="columnsLoading" class="sk" style="width: 130px" aria-busy="true" />
          <span v-else class="muted">{{ $t('paramForm.noColumnsAvailable') }}</span>
        </template>
      </div>
      <p v-if="reorderCols.length > 1" class="sqlhint">{{ $t('handSort.hint', { keys: moveKeys }) }}</p>
      <p class="sr-only" role="status">{{ placeSaid }}</p>
      </template>

      <!-- sort: columns in order, a direction each -->
      <div v-else-if="f.control === 'sortlist'" v-rows="slides()" class="rows">
        <div v-for="(r, i) in sortRows" :key="rowKey(r)" class="row sortrow">
          <span v-if="sortRows.length > 1" class="grip" data-grip aria-hidden="true" :title="$t('handSort.grip')" @pointerdown="sortHand.take"><GripVertical :size="13" /></span>
          <span class="sortn" aria-hidden="true">{{ handIndex(i, sortHeld) + 1 }}</span>
          <Select
            :model-value="r.column"
            :options="columnSelectOptions()"
            searchable
            :placeholder="$t('paramForm.columnPlaceholder')"
            @update:model-value="(v: any) => { r.column = v; emitUpdate() }"
          />
          <button
            type="button"
            class="dirbtn"
            :title="$t('paramForm.sortFlip')"
            :aria-label="`${r.column || $t('paramForm.columnPlaceholder')}: ${r.desc ? $t('paramForm.sortDesc') : $t('paramForm.sortAsc')}. ${$t('paramForm.sortFlip')}`"
            @click="flipSort(r)"
          >
            <ArrowDownWideNarrow v-if="r.desc" :size="13" />
            <ArrowUpNarrowWide v-else :size="13" />
            {{ r.desc ? $t('paramForm.sortDesc') : $t('paramForm.sortAsc') }}
          </button>
          <span v-if="sortRows.length > 1" class="moves">
            <button type="button" class="mv" :disabled="i === 0" :title="$t('paramForm.sortUp')" :aria-label="$t('paramForm.sortUp')" @click="moveSort(i, -1)"><ChevronUp :size="12" /></button>
            <button type="button" class="mv" :disabled="i === sortRows.length - 1" :title="$t('paramForm.sortDown')" :aria-label="$t('paramForm.sortDown')" @click="moveSort(i, 1)"><ChevronDown :size="12" /></button>
          </span>
          <button type="button" class="x" :title="$t('paramForm.sortRemove')" :aria-label="$t('paramForm.sortRemove')" @click="removeSort(i)"><X :size="13" /></button>
        </div>
        <button type="button" @click="addSort">{{ $t('paramForm.sortAdd') }}</button>
        <p v-if="sortRows.length > 1" class="sqlhint">{{ $t('paramForm.sortHint') }}</p>
        <p class="sr-only" role="status">{{ placeSaid }}</p>
      </div>

      <!-- group_by: column/function/alias rows -->
      <div v-else-if="f.control === 'agglist'" v-rows="slides()" class="rows">
        <div v-if="aggRows.length > AGG_SEARCH_THRESHOLD" class="rowsearch">
          <Search :size="13" />
          <input v-model="aggQuery" type="text" :placeholder="$t('paramForm.searchAggPlaceholder')" />
          <span class="muted count">{{ visibleAggRows.length }}/{{ aggRows.length }}</span>
          <button v-if="aggQuery" class="x" :title="$t('paramForm.clearSearch')" :aria-label="$t('paramForm.clearSearch')" @click="aggQuery = ''"><X :size="12" /></button>
        </div>
        <p v-if="aggRows.length && !visibleAggRows.length" class="muted nomatch">{{ $t('paramForm.noAggMatch') }}</p>
        <div v-for="{ r, i } in visibleAggRows" :key="rowKey(r)" class="row">
          <Select
            :model-value="r.column"
            :options="columnSelectOptions()"
            searchable
            :placeholder="$t('paramForm.columnPlaceholder')"
            @update:model-value="(v: any) => { r.column = v; emitUpdate() }"
          />
          <Select
            :model-value="r.func"
            :options="FUNC_OPTIONS"
            class="funcsel"
            @update:model-value="(v: any) => { r.func = v; emitUpdate() }"
          />
          <input type="text" v-model="r.alias" :placeholder="$t('paramForm.aliasPlaceholder')" @change="emitUpdate" />
          <button class="x" @click="removeRow(aggRows, i)"><X :size="13" /></button>
        </div>
        <button @click="addAgg">{{ $t('paramForm.addRow') }}</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.paramform { display: flex; flex-direction: column; gap: 10px; }
.skcols { display: flex; flex-direction: column; gap: 8px; padding: 2px 0; }
.field { display: flex; flex-direction: column; gap: 4px; }
label { font-size: 12px; color: var(--muted); }
.hint { font-size: 12px; color: var(--muted); display: flex; align-items: center; gap: 5px; }
.checks-wrap { display: flex; flex-direction: column; gap: 6px; }
.checks { display: flex; flex-direction: column; gap: 2px; max-height: 180px; overflow-y: auto; }
.chk { display: flex; align-items: center; gap: 6px; color: var(--text); font-size: 13px; }
.chk input { width: auto; }
.daterange { display: flex; align-items: center; gap: 6px; }
.phbtn { padding: 4px 8px; font-size: 11px; white-space: nowrap; flex-shrink: 0; }
.chk.ph { color: color-mix(in srgb, #f472b6 var(--enc-text-mix), var(--text)); font-family: ui-monospace, monospace; font-size: 12px; }
.rows { display: flex; flex-direction: column; gap: 6px; }
.rowsearch { display: flex; align-items: center; gap: 6px; padding: 4px 8px; border: 1px solid var(--border); border-radius: var(--radius-control); background: var(--panel-2); color: var(--muted); }
.rowsearch input { flex: 1; border: none; background: transparent; outline: none; color: var(--text); font-size: 12.5px; min-width: 0; }
.rowsearch .count { font-size: 11px; font-variant-numeric: tabular-nums; }
.rowsearch .x { padding: 1px 6px; }
.nomatch { font-size: 12px; margin: 0; }
.row { display: flex; gap: 4px; align-items: center; }
.row .x { padding: 2px 8px; }
.jarrow { color: var(--muted); flex-shrink: 0; font-size: 13px; }
/* sort: priority number, direction toggle, move arrows */
.sortrow > :deep(.sortn + *) { flex: 1; min-width: 0; }
.sortn { flex-shrink: 0; width: 14px; text-align: right; font-size: 11px; color: var(--muted); font-variant-numeric: tabular-nums; }
.dirbtn { display: inline-flex; align-items: center; gap: 4px; flex-shrink: 0; min-width: 8.6em; padding: 4px 8px; font-size: 12px; white-space: nowrap; }
.dirbtn svg { color: var(--accent); }
.moves { display: flex; flex-direction: column; flex-shrink: 0; }
.moves .mv { padding: 0 4px; line-height: 0; border-radius: 4px; }
.moves .mv:disabled { opacity: 0.3; cursor: default; }
/* a list put in order by hand (composables/handSort.ts): the room round the rows is for the one in
   the hand, a little larger than its place, which the list would cut */
.reorder {
  display: flex; flex-direction: column; gap: 3px; max-height: 268px;
  margin: -4px -6px; padding: 4px 6px; overflow-x: hidden; overflow-y: auto; overflow-anchor: none;
}
.reorder[data-sorting="free"] { overflow: visible; }
.reorder-row {
  display: flex; align-items: center; gap: 8px; padding: 6px 8px; flex-shrink: 0;
  background: var(--bg-soft); border: 1px solid var(--border); border-radius: 7px;
  font-size: 13px; color: var(--text); cursor: grab; user-select: none; -webkit-user-select: none;
  transition: border-color 0.12s, scale var(--dur-1) ease-out, box-shadow var(--dur-1) ease-out;
}
.reorder-row:hover { border-color: var(--accent); }
.reorder-row:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }
.reorder-name { min-width: 0; overflow-wrap: anywhere; }
.grip { display: inline-flex; flex-shrink: 0; color: var(--muted); touch-action: none; position: relative; }
.grip::after { content: ""; position: absolute; inset: -9px -8px; }
.sortrow { position: relative; border-radius: var(--radius-control); transition: scale var(--dur-1) ease-out, box-shadow var(--dur-1) ease-out; }
.sortrow .grip { cursor: grab; margin-right: -2px; }
.sortrow .grip:hover { color: var(--accent); }
/* in the hand: off the sheet, over the others, and nearer to the light (on a dark theme the shadow
   alone does not show); the sort's row, which has no ground of its own, takes one */
.reorder-row[data-held], .sortrow[data-held] { scale: 1.02; }
[data-held], [data-settling] { position: relative; z-index: 2; }
.reorder-row[data-held] { border-color: var(--accent); background: var(--hand-ground); box-shadow: var(--hand-shadow); }
.sortrow[data-settling] { background: var(--panel); }
.sortrow[data-held] { background: var(--hand-ground); box-shadow: 0 0 0 5px var(--hand-ground), 0 0 0 6px var(--accent), var(--hand-shadow); }
.paramform { --hand-shadow: 0 10px 22px -6px color-mix(in srgb, #000 45%, transparent); --hand-ground: color-mix(in srgb, #fff 9%, var(--panel)); }
@media (prefers-reduced-motion: reduce) {
  .reorder-row, .sortrow { transition: border-color 0.12s; }
  .reorder-row[data-held], .sortrow[data-held] { scale: none; }
}
.exprrow { display: flex; flex-direction: column; gap: 4px; }
.exprrow textarea { font-family: ui-monospace, monospace; font-size: 12px; resize: vertical; }
.exprhead { display: flex; gap: 4px; align-items: center; }
.exprhead input { flex: 1; }
.exprhead .x { padding: 2px 8px; }
.sqlhint { font-size: 11.5px; color: var(--muted); margin: 2px 0 0; }
.sqlblock { display: flex; flex-direction: column; gap: 6px; }
.sqlarea { font-family: ui-monospace, monospace; font-size: 12.5px; line-height: 1.5; resize: vertical; tab-size: 2; }
.sqlactions { display: flex; align-items: flex-start; gap: 10px; }
.previewbtn { display: inline-flex; align-items: center; gap: 5px; white-space: nowrap; flex-shrink: 0; }
.sqlblock kbd { font-family: ui-monospace, monospace; font-size: 10.5px; background: var(--panel-2); border: 1px solid var(--border); border-radius: 3px; padding: 0 4px; }
.sqlblock code { font-family: ui-monospace, monospace; font-size: 11.5px; }
</style>

<style>
html[data-handsort], html[data-handsort] * { cursor: grabbing !important; user-select: none !important; -webkit-user-select: none !important; }
</style>
