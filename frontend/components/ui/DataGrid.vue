<script setup lang="ts">
// The one data grid of the product: a step's preview in the flow editor, the Viewer's table,
// a datasource's panel, a SQL script's result, the assistant's tables.
//
// It draws only the rows in view (and a margin around them), and of a wide table only the
// columns in view: thousands of rows and hundreds of columns cost what is on screen, and a row
// already drawn is not looked at again (`v-memo`). The columns get their widths
// once per result, measured in the page's own type on the longest values, so they do not
// move while the rows under them change and no value is cut below a column's cap. The
// header stays in place over its own scroll box.
//
// It is an ARIA grid with one active cell (one tab stop): the arrows, Home and End, Page Up
// and Page Down move it (composables/previewGrid.ts, moveCell), past the rows drawn too;
// Ctrl+C copies its exact value; the headers are its first row.
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowLeft, ArrowRight, ArrowUp, Ban, ChartColumn, Check, CircleAlert, Filter, MousePointerClick, PaintBucket, Search, X } from 'lucide-vue-next'
import CopyMark from '~/components/ui/CopyMark.vue'
import type { ColumnStats, HistogramResult, PreviewResult, ProfileResult, TopValuesResult } from '~/composables/useApi'
import { readableNumber } from '~/composables/readableNumber'
import { copyText } from '~/composables/useCopyText'
import { columnLefts, slideColumns, tintColumns } from '~/composables/columnsSlide'
import { columnSlots, columnStarts, leftToAim, leftToReveal, sameSlots, visibleColumns, type ColumnSlot, type ColumnSpan } from '~/composables/gridColumns'
import { glideLeft } from '~/composables/gridGlide'
import ColumnFinder from '~/components/ui/ColumnFinder.vue'
import ColumnSketch from '~/components/ui/ColumnSketch.vue'
import { barRows, columnSketch, rangeRows, sketchOfHistogram, sketchOfTop, type Sketch, type SketchEnd, type SketchRange } from '~/composables/columnSketch'
import { useGridSketch } from '~/composables/useGridSketch'
import { headRoomMotion } from '~/composables/headRoom'
import { byHand } from '~/composables/lastPress'
import { usePopover } from '~/composables/usePopover'
import { isSuperseded } from '~/composables/usePreviewSlots'
import { draggedField, endFieldDrag, fieldDragOf, fieldDragOutside, startFieldDrag } from '~/composables/fieldDrag'
import { insertionSlot, sameSlot } from '~/composables/viewerColumns'
import { gridCanOrder, gridNextSort, gridOrderOf, gridOrderShifts, gridSameSort, type GridSort } from '~/composables/gridOrder'
import { orderMidway, slideOrder } from '~/composables/orderSlide'
import {
  ariaRowCount, columnDetail, exactText, gridColumnFormatters, groupsThousands, histogramBins, histogramEdges, histogramHeights,
  isIntegerDtype, isNumericDtype, moveCell, nullBarWidth, profileBasisText, profileStep, shareText, shortDtype, toTsv, visibleWindow,
  type CellPos, type ColumnChanges, type ColumnMark, type GridColumn, type RowCount,
} from '~/composables/previewGrid'

const props = withDefaults(defineProps<{
  result: PreviewResult | null
  // no rows to show yet: the skeleton
  loading?: boolean
  // the rows on screen belong to what is being replaced: dimmed and busy until the new ones
  stale?: boolean
  error?: string
  // something to say instead of a table that is not an error (no preview after a Script node)
  note?: string
  // for who reads an answer, not who checks a step (the assistant's tables): thousands
  // grouped, the binary noise of a float gone
  readable?: boolean
  // the values exactly as they come, with no per-column decimals
  raw?: boolean
  // the rows-and-columns sentence, when the surface around says it (the editor's and the
  // Viewer's tab bar); left out, the grid says its own above the table
  summary?: string | null
  summaryId?: string
  // what the step changed against its input: marks in the headers
  changes?: ColumnChanges | null
  // the real row count, when the surface asked for it: the grid's aria-rowcount
  count?: RowCount | null
  // what to say when there is nothing at all
  empty?: string
  // what to say under a header without rows, instead of «No rows» (a model's columns before its Run)
  noRows?: string
  label?: string
  // the columns of what is being computed, when the page knows them already (the node's
  // last preview, a source's schema): the header names them at once, over a skeleton.
  // Not known: the header of the rows on screen dims with them.
  pendingColumns?: GridColumn[] | null
  // the step's column profile (POST /tasks/profile) and where it stands; with `columnDetail`
  // a click on a column's name (or Enter) opens the column's profile
  profile?: ProfileResult | null
  profileState?: 'none' | 'loading' | 'done' | 'failed'
  // why the profile failed, said in its place, with «Try again» (`profileRetry`)
  profileError?: string
  profileRetry?: () => void
  // an opened column's most frequent values, or a number's histogram (one query a column)
  columnDetail?: (column: string, ask: DetailAsk) => Promise<TopValuesResult | HistogramResult>
  // the profile is partial (the footer's nulls) until a column is opened: this asks the whole
  profileWhole?: () => void
  // what a value of the profile can do: keep only its rows or leave them out (the editor
  // adds a Filter step, the Viewer a filter), and the nulls be filled (the editor)
  // (`columns`: the only columns they apply to, all when left out); `range`, a stretch of a
  // column's shape kept; `takes`, whether a value can be asked for (any, when left out)
  valueActions?: { filter: (column: string, value: unknown, exclude: boolean) => void; range?: (column: string, r: SketchRange) => void; fillNulls?: (column: string) => void; columns?: string[]; takes?: (value: unknown) => boolean } | null
  // the surface arranges its columns by hand (the Viewer): a name can be dragged along the
  // header or out of the table, a field dropped between two names, a column moved with
  // Shift+← → and removed with Del; the surface does it (`place`, `shift`, `remove`)
  arrange?: boolean
  // the columns whose values are on their way: named in their place, their cells waiting
  waiting?: string[] | null
  // the header orders the rows (its arrow, `s`): `whole`, here and only a table that has all its
  // rows (a part of one says why not); `asked`, the surface holds the order (`sorted`, `sort`) and
  // asks the engine for it when the table is a part, `ordering` while it does
  sortable?: 'whole' | 'asked' | null
  sorted?: GridSort | null
  ordering?: boolean
  // the surface asks again by itself, often: rows on their way out stay readable, and are only
  // dimmed when the answer takes its time (the editor's say plainly that they are not the answer)
  soft?: boolean
}>(), {
  summary: undefined, summaryId: undefined, changes: null, count: null, empty: undefined, noRows: undefined, label: undefined,
  pendingColumns: null, profile: null, profileState: 'none', profileError: undefined, profileRetry: undefined,
  columnDetail: undefined, profileWhole: undefined, valueActions: null, arrange: false, waiting: null,
  sortable: null, sorted: null, ordering: false, soft: false,
})
const emit = defineEmits<{
  // a field (or a column of the table) dropped at slot `at`: before the column that is there now
  (e: 'place', name: string, at: number): void
  (e: 'shift', name: string, delta: number): void
  (e: 'remove', name: string): void
  // the order asked from the header, null for the rows as they came (`sortable: 'asked'`)
  (e: 'sort', sort: GridSort | null): void
}>()
export type DetailAsk = { kind: 'top' } | { kind: 'histogram'; lo: number; hi: number; bins: number }

const { t, locale } = useI18n()
const uid = `dg-${Math.random().toString(36).slice(2, 9)}`

// ── what is drawn: the result, or the header of what is being computed ──────────
const sameColumns = (a: GridColumn[], b: GridColumn[]) =>
  a.length === b.length && a.every((c, j) => c.name === b[j].name && c.dtype === b[j].dtype)
// the columns being computed are known and are not the ones on screen: their header, a skeleton under it
const pending = computed(() => {
  const next = props.pendingColumns
  if (!next?.length) return false
  if (props.loading && !props.result) return true
  return !!props.stale && !!props.result && !sameColumns(next, props.result.columns)
})
// the rows on screen are being replaced by rows of columns not known: the header dims too
const staleHead = computed(() => !!props.stale && !!props.result && !props.pendingColumns?.length)
const cols = computed<GridColumn[]>(() => (pending.value ? props.pendingColumns! : props.result?.columns ?? []))
const rowsAsCome = computed<Record<string, unknown>[]>(() => (pending.value ? [] : props.result?.rows ?? []))
const isNum = (dtype: string) => isNumericDtype(dtype)

// ── the order given from the header ────────────────────────────────────────────
// A table with all its rows is put in order here, at once; a part of one is never ordered here
// (the largest of the rows on screen are not the largest there are): the engine does it, where
// the surface can ask, and elsewhere the arrow says why not. Everything below reads `rows`, the
// rows as shown: the active cell, the copies and the tooltips follow the order by themselves.
const ownSort = ref<GridSort | null>(null)
const sorted = computed(() => (props.sortable === 'asked' ? props.sorted : ownSort.value))
const partial = computed(() => !!props.result?.truncated)
const order = computed<number[] | null>(() => {
  const by = sorted.value
  const col = by && !partial.value && !pending.value ? cols.value.find((c) => c.name === by.column) : undefined
  return by && col ? gridOrderOf(rowsAsCome.value, by, col.dtype) : null
})
const rows = computed<Record<string, unknown>[]>(() => (order.value ? order.value.map((i) => rowsAsCome.value[i]) : rowsAsCome.value))

// one formatter per column, built once per result (not per order: the decimals stay the same)
const formatters = computed(() => (props.raw || props.readable ? null : gridColumnFormatters(cols.value, rowsAsCome.value, locale.value)))
function text(v: unknown, name: string, dtype: string): string {
  if (v === null || v === undefined) return '∅'
  if (props.readable && typeof v === 'number') return readableNumber(v, dtype)
  const f = formatters.value?.[name]
  return f ? f(v) : exactText(v)
}
// the exact value whenever the cell shows it otherwise: rounded or grouped, or in a column
// whose longest values pass its cap (where a value may be cut)
function tip(v: unknown, name: string, dtype: string, j: number): string | undefined {
  if (v === null || v === undefined) return undefined
  const exact = exactText(v)
  const shown = text(v, name, dtype)
  return shown !== exact || cappedCols.value[j] ? exact : undefined
}

// A cell as drawn (text, tooltip, class), made the first time it comes into view and kept for
// the result: scrolling back and forth formats nothing.
type Cell = { text: string; tip: string | undefined; cls: string; wait?: boolean }
// the columns whose longest values pass the cap (see computeWidths)
const cappedCols = ref<boolean[]>([])
const waitingSet = computed(() => new Set(props.waiting ?? []))
// what was made so far, row by row: another (empty) one as soon as a cell could be drawn otherwise
const cellMemo = computed(() => {
  void [props.result, order.value, formatters.value, props.readable, cappedCols.value, cols.value, waitingSet.value]
  return new Map<number, Cell[]>()
})
function cellOf(i: number, j: number): Cell {
  const memo = cellMemo.value
  let cells = memo.get(i)
  if (!cells) memo.set(i, (cells = []))
  return (cells[j] ??= makeCell(i, j))
}
function makeCell(i: number, j: number): Cell {
  const c = cols.value[j]!
  // a column named before its values came: a skeleton in its cells, never a false ∅
  if (waitingSet.value.has(c.name)) return { text: '', tip: undefined, cls: 'dg-wait' + (isNum(c.dtype) ? ' num' : ''), wait: true }
  const v = rows.value[i]?.[c.name]
  const nul = v === null || v === undefined
  return { text: text(v, c.name, c.dtype), tip: tip(v, c.name, c.dtype, j), cls: (nul ? 'null' : '') + (isNum(c.dtype) ? ' num' : '') }
}

// ── the summary the grid says itself (the surfaces without a tab bar) ─────────────
const ownSummaryId = `${uid}-sum`
const ownSummary = computed(() => {
  if (props.summary !== undefined || !props.result) return null
  const n = props.result.rows.length.toLocaleString(locale.value)
  const rowsText = props.result.truncated ? t('dataGrid.first', { shown: n }) : t('dataGrid.rows', { n })
  return `${rowsText} · ${t('dataGrid.columns', { n: props.result.columns.length }, props.result.columns.length)}`
})
const hintId = `${uid}-hint`
const describedBy = computed(() => [props.summaryId ?? (ownSummary.value ? ownSummaryId : null), hintId].filter(Boolean).join(' '))
// the real total when it is known, -1 («unknown») while it is not: never the rows drawn
const rowCountAria = computed(() =>
  pending.value ? -1 : ariaRowCount(rows.value.length, !!props.result?.truncated, props.count ?? { state: 'none' }))

// ── marks: what the step changed ───────────────────────────────────────────────
function markOf(name: string): ColumnMark | undefined {
  return pending.value ? undefined : props.changes?.marks[name]
}
function markLabel(m: ColumnMark): string {
  return t(m.kind === 'new' ? 'dataGrid.markNew' : m.kind === 'renamed' ? 'dataGrid.markRenamed' : 'dataGrid.markRetyped')
}

// ── the column profile ───────────────────────────────────────────────────────
const profiling = computed(() => props.columnDetail !== undefined)
// a profile speaks for the rows on screen only: none while they are being replaced (`soft`: the
// rows stay the ones they were until the new ones come, and so does what is known of them)
function stats(name: string): ColumnStats | undefined {
  return (props.stale && !props.soft) || pending.value ? undefined : props.profile?.columns?.[name]
}
const fmtCount = (n: number) => n.toLocaleString(locale.value)
function nullsLine(st: ColumnStats): string {
  const share = shareText(st.nulls, st.of, locale.value)
  const sampled = !!props.profile?.sampled && !st.whole.includes('nulls')
  return sampled
    ? t('dataGrid.profileNullShareSample', { share, n: fmtCount(props.profile!.rows) })
    : t('dataGrid.profileNullShare', { share })
}
function headTitle(c: GridColumn): string {
  const m = markOf(c.name)
  const lines = [c.name, c.dtype]
  if (m?.kind === 'new') lines.push(t('dataGrid.markNewTitle'))
  if (m?.kind === 'renamed') lines.push(t('dataGrid.markRenamedTitle', { from: m.from }))
  if (m?.kind === 'retyped') lines.push(t('dataGrid.markRetypedTitle', { from: shortDtype(m.from) }))
  const st = stats(c.name)
  if (st && st.nulls > 0) lines.push(nullsLine(st))
  return lines.join('\n')
}
// the header's null bar: a grey track while the profile is asked (its place kept), nothing
// for a column with no nulls, the null-handling colour in proportion when there are some
function nullBar(name: string): 'wait' | 'on' | 'off' {
  const st = stats(name)
  if (st) return st.nulls > 0 ? 'on' : 'off'
  return props.profileState === 'loading' && !props.profile && !props.stale && !pending.value ? 'wait' : 'off'
}

// ── the press ── (what it is on stays drawn: a selection starts there, or a name's drag)
function onPress(e: PointerEvent) {
  kbd.value = false
  stopGlide()
  const at = ((e.target as HTMLElement).closest?.('td, th') as HTMLElement | null)?.dataset.c
  if (at !== undefined) pressedCol.value = Number(at)
}

// ── copy: a column's name, a cell's exact value, a selection's ──────────────────
const copied = ref('')
const copiedCell = ref('')
let copiedTimer: ReturnType<typeof setTimeout> | undefined
async function copyName(name: string) {
  if (!(await copyText(name))) return
  copied.value = name
  clearTimeout(copiedTimer)
  copiedTimer = setTimeout(() => { copied.value = ''; copiedCell.value = '' }, 1200)
}
async function copyActive() {
  const { r, c } = active.value
  const col = cols.value[c]
  if (!col) return
  if (r < 0) return copyName(col.name)
  if (!(await copyText(exactText(rows.value[r]?.[col.name])))) return
  copiedCell.value = `${r}:${c}`
  clearTimeout(copiedTimer)
  copiedTimer = setTimeout(() => { copied.value = ''; copiedCell.value = '' }, 700)
}
// Selected cells are copied with their exact values, tab-separated, a line per row: what a
// spreadsheet pastes. A part of one text cell is copied as the browser selected it.
function onCopy(e: ClipboardEvent) {
  const sel = window.getSelection()
  const box = scroller.value
  if (!sel || sel.isCollapsed || !box || !e.clipboardData) return
  // the columns that are not drawn are one cell for all of them (`data-from`): selected with it
  const cells = [...box.querySelectorAll<HTMLTableCellElement>('td[data-c], td[data-from]')].filter((td) => sel.containsNode(td, true))
  if (!cells.length) return
  if (cells.length === 1 && !cells[0].classList.contains('num')) return
  const byRow = new Map<number, unknown[]>()
  for (const td of cells) {
    const r = Number(td.dataset.r)
    if (!byRow.has(r)) byRow.set(r, [])
    const from = Number(td.dataset.c ?? td.dataset.from)
    for (const c of cols.value.slice(from, Number(td.dataset.to ?? from + 1))) byRow.get(r)!.push(rows.value[r]?.[c.name])
  }
  e.clipboardData.setData('text/plain', toTsv([...byRow.values()]))
  e.preventDefault()
}

// ── the keyboard: one active cell, the only tab stop ───────────────────────────
const active = ref<CellPos>({ r: -1, c: 0 })
// moved by the keyboard last (not the pointer): the active cell's ring is drawn from a class,
// since Chromium gives no :focus-visible after a key with a modifier (Ctrl+Home, Ctrl+End)
const kbd = ref(false)
// an active cell scrolled out of the rows drawn: its column's header keeps the tab stop
const activeDrawn = computed(() => active.value.r < 0 || (active.value.r >= win.value.start && active.value.r < win.value.end))
// (by its name, not by its place: a header goes with its column, and so does the focus in it)
const heads = computed(() => slots.value.map((s) => ({ key: s.j < 0 ? s.key : `n:${cols.value[s.j]!.name}`, j: s.j, c: s.j < 0 ? null : cols.value[s.j]! })))
const headTab = (j: number) => (active.value.c === j && (active.value.r < 0 || !activeDrawn.value) ? 0 : -1)
/** What a cell of row `i` carries; the columns that are not drawn are one empty cell. */
function cellAttrs(i: number, s: ColumnSlot): Record<string, unknown> {
  const { j } = s
  if (j < 0) return { class: 'dg-gap', 'aria-hidden': 'true', 'data-r': i, 'data-from': s.from, 'data-to': s.to }
  const cell = cellOf(i, j)
  const on = active.value.r === i && active.value.c === j
  return {
    role: 'gridcell', 'aria-colindex': j + 2, 'data-r': i, 'data-c': j, title: cell.tip, tabindex: on ? 0 : undefined,
    class: `${cell.cls}${copiedCell.value === `${i}:${j}` ? ' dg-copied' : ''}${on ? ' dg-act' : ''}`,
  }
}
function headButton(j: number): HTMLButtonElement | null {
  return scroller.value?.querySelector<HTMLButtonElement>(`thead th[aria-colindex="${j + 2}"] .cn`) ?? null
}
function cellEl(p: CellPos): HTMLElement | null {
  if (p.r < 0) return headButton(p.c)
  return scroller.value?.querySelector<HTMLElement>(`tbody tr[aria-rowindex="${p.r + 2}"] td[data-c="${p.c}"]`) ?? null
}
/** Into view by hand: the sticky header and the pinned row numbers would cover a cell the
 *  browser scrolled to an edge. Moves the rows drawn at once, so the cell exists after a tick. */
function reveal(p: CellPos) {
  const box = scroller.value
  if (!box) return
  if (p.r >= 0) {
    const top = headH.value + p.r * rowH.value
    let st = box.scrollTop
    if (top < st + headH.value) st = top - headH.value
    else if (top + rowH.value > st + box.clientHeight) st = top + rowH.value - box.clientHeight
    st = Math.max(0, st)
    if (Math.abs(st - box.scrollTop) > 0.5) {
      box.scrollTop = st
      scrollTop.value = box.scrollTop
    }
  }
  scrollTo(leftToReveal(starts.value, p.c, box.scrollLeft, box.clientWidth - rnWidth.value))
}
/** Sideways, at once: the columns that come into view are drawn with the next tick. */
function scrollTo(left: number) {
  const box = scroller.value
  if (!box || Math.abs(left - box.scrollLeft) < 0.5) return
  box.scrollLeft = left
  scrollLeft.value = box.scrollLeft
}
async function goTo(p: CellPos) {
  stopGlide()
  active.value = p
  reveal(p)
  await nextTick()
  cellEl(p)?.focus({ preventScroll: true })
}
function onGridKey(e: KeyboardEvent) {
  kbd.value = true
  const el = e.target as HTMLElement
  const inHead = !!el.closest?.('thead .cn')
  const inCell = !inHead && !!el.matches?.('td[data-c]')
  if ((!inHead && !inCell) || e.altKey) return
  const mod = e.ctrlKey || e.metaKey
  if (mod && !e.shiftKey && e.key.toLowerCase() === 'c') {
    const sel = window.getSelection()
    if (sel && !sel.isCollapsed && scroller.value?.contains(sel.anchorNode)) return // a selection: onCopy
    e.preventDefault()
    e.stopPropagation() // the editor's Ctrl+C copies nodes
    void copyActive()
    return
  }
  if (props.arrange && !pending.value) {
    const c = cols.value[active.value.c]
    // Shift+← →: the active cell's column one place along (from a cell or from its name)
    if (c && e.shiftKey && !mod && (e.key === 'ArrowLeft' || e.key === 'ArrowRight')) {
      e.preventDefault()
      e.stopPropagation()
      shiftActive(e.key === 'ArrowLeft' ? -1 : 1)
      return
    }
    // Del, or Ctrl/⌘+Backspace where there is no Del: on a column's name, the column leaves
    if (c && inHead && !e.shiftKey && ((e.key === 'Delete' && !mod) || (e.key === 'Backspace' && mod))) {
      e.preventDefault()
      e.stopPropagation()
      removeColumn(active.value.c)
      return
    }
  }
  // s: the active cell's column puts the rows in order
  if (props.sortable && !mod && !e.shiftKey && e.key.toLowerCase() === 's') {
    e.preventDefault()
    e.stopPropagation()
    if (!e.repeat) void askOrder(active.value.c)
    return
  }
  // p: the shape of every column, under its name
  if (canSketch.value && !mod && !e.shiftKey && e.key.toLowerCase() === 'p') {
    e.preventDefault()
    e.stopPropagation()
    if (!e.repeat) toggleSketch()
    return
  }
  // /: a column by its name (the browser's own search finds none of the columns out of view)
  if (canSeek.value && !mod && e.key === '/') {
    e.preventDefault()
    e.stopPropagation()
    openFinder(true)
    return
  }
  // the page's shortcuts (save, undo) but the grid's own: Ctrl/⌘ with Home, End, ↑ and ↓
  if (mod && !['Home', 'End', 'ArrowUp', 'ArrowDown'].includes(e.key)) return
  if (e.key === 'Enter' && inCell && profiling.value) {
    e.preventDefault()
    openProfile(active.value.c)
    return
  }
  const page = Math.max(1, Math.floor((viewport.value - headH.value) / rowH.value) - 1)
  const to = moveCell(active.value, e.key, mod, rows.value.length, cols.value.length, page)
  if (!to) return
  e.preventDefault()
  e.stopPropagation()
  void goTo(to)
}
function onGridFocus(e: FocusEvent) {
  within.value = true
  const td = (e.target as HTMLElement).closest?.('td[data-c]') as HTMLElement | null
  if (td) active.value = { r: Number(td.dataset.r), c: Number(td.dataset.c) }
}
// a click makes its cell the active one (not while selecting text, which the focus would end)
function onGridClick(e: MouseEvent) {
  const td = (e.target as HTMLElement).closest?.('td[data-c]') as HTMLElement | null
  if (!td) return
  const sel = window.getSelection()
  if (sel && !sel.isCollapsed) return
  active.value = { r: Number(td.dataset.r), c: Number(td.dataset.c) }
  nextTick(() => { if (td.isConnected) td.focus({ preventScroll: true }) })
}
// ── columns arranged by hand (`arrange`): moved, removed, a field dropped between two ──
// The surface rearranges the columns, the grid follows: what to do (where the active cell and
// the focus go) once the new columns are drawn, not a tick before them.
let afterArrange: (() => void) | null = null
watch(() => cols.value.map((c) => c.name).join('\u0001'), () => {
  const then = afterArrange
  afterArrange = null
  then?.()
}, { flush: 'post' })
// what makes room slides, for the hand and not for a key; a column that was not there comes in tinted
const calm = () => window.matchMedia('(prefers-reduced-motion: reduce)').matches
const names = computed(() => cols.value.map((c) => c.name))
let leftsBefore: Map<string, number> | null = null
let leftsDrawn = new Map<string, number>()
let heldName = ''
watch(names, (now, was) => {
  leftsBefore = props.arrange && was.length && now.join('\u0001') !== was.join('\u0001') && scroller.value && byHand()
    ? leftsDrawn : null
})
watch(names, (now, had) => {
  const before = leftsBefore
  leftsBefore = null
  leftsDrawn = columnLefts(now, starts.value, rnWidth.value)
  const box = scroller.value
  // another table altogether is not this one arranged
  if (before && box && now.some((n) => before.has(n))) {
    slideColumns(box, now, before, leftsDrawn, heldName)
    tintColumns(box, now, now.filter((n) => !before.has(n)))
  }
  // one column more, out of view: the table goes to it
  const fresh = props.arrange && box && had.length ? now.filter((n) => !had.includes(n)) : []
  if (box && fresh.length === 1 && now.length === had.length + 1) {
    const to = leftToReveal(starts.value, now.indexOf(fresh[0]!), box.scrollLeft, box.clientWidth - rnWidth.value)
    if (byHand()) stopGlide = glideLeft(box, to)
    else scrollTo(to)
  }
  heldName = ''
}, { flush: 'post' })
// the editor: the columns the step has added, when its rows come (the header says «new» as well)
const added = computed(() => (props.arrange ? [] : names.value.filter((n) => markOf(n)?.kind === 'new')))
watch(added, (now, was) => {
  const fresh = now.filter((n) => !was.includes(n))
  if (fresh.length && fresh.length < names.value.length && scroller.value && !calm()) tintColumns(scroller.value, names.value, fresh)
}, { flush: 'post' })
/** The active cell's column one place along; the active cell goes with it. */
function shiftActive(delta: number) {
  const at = active.value
  const c = cols.value[at.c]
  const to = at.c + delta
  if (!c || to < 0 || to >= cols.value.length) return
  emit('shift', c.name, delta)
  afterArrange = () => {
    active.value = { r: at.r, c: to }
    reveal(active.value)
    nextTick(() => cellEl(active.value)?.focus({ preventScroll: true }))
  }
}
function removeColumn(j: number) {
  const c = cols.value[j]
  if (!c) return
  const left = cols.value.length - 1
  popOpen.value = false
  emit('remove', c.name)
  // the focus on the name that takes its place (the last one's, the one before)
  if (left > 0) {
    const back = scroller.value?.contains(document.activeElement) || popEl.value?.contains(document.activeElement)
    afterArrange = () => {
      active.value = { r: -1, c: Math.min(j, left - 1) }
      if (back) headButton(active.value.c)?.focus({ preventScroll: true })
    }
  }
}
// the profile's buttons (the touch's way): the panel follows its column
function shiftFromPop(delta: number) {
  const c = popColumn.value
  const to = popCol.value + delta
  if (!c || to < 0 || to >= cols.value.length) return
  emit('shift', c.name, delta)
  afterArrange = () => {
    popCol.value = to
    active.value = { r: -1, c: to }
    reveal({ r: -1, c: to })
    nextTick(() => place(to))
  }
}
// where a dragged field would land: the slot, and the line drawn there (in the frame's own
// coordinates); null when the drop would change nothing
const dropAt = ref<{ slot: number; x: number } | null>(null)
const frameEl = ref<HTMLElement | null>(null)
function headEdges(): { left: number; right: number }[] {
  const box = scroller.value
  if (!box) return []
  const at = box.getBoundingClientRect().left + rnWidth.value - box.scrollLeft
  return cols.value.map((_, j) => ({ left: at + starts.value[j]!, right: at + starts.value[j + 1]! }))
}
function onFieldOver(e: DragEvent) {
  if (!props.arrange || pending.value) return
  const p = fieldDragOf(e)
  if (!p) return
  e.preventDefault()
  fieldDragOutside.value = false
  if (e.dataTransfer) e.dataTransfer.dropEffect = p.from === 'table' ? 'move' : 'copy'
  const edges = headEdges()
  const slot = insertionSlot(edges, e.clientX)
  if (sameSlot(cols.value.map((c) => c.name), p.name, slot)) { dropAt.value = null; return }
  const box = frameEl.value?.getBoundingClientRect()
  const edge = slot < edges.length ? edges[slot].left : edges.length ? edges[edges.length - 1].right : (box?.left ?? 0) + rnWidth.value
  // never under the pinned row numbers, never past the frame
  const x = Math.max(rnWidth.value, Math.min(edge - (box?.left ?? 0), (box?.width ?? 0) - 2))
  if (dropAt.value?.slot !== slot || dropAt.value.x !== x) dropAt.value = { slot, x }
}
function onFieldLeave(e: DragEvent) {
  const to = e.relatedTarget as Node | null
  if (!to || !scroller.value?.contains(to)) dropAt.value = null
}
function onFieldDrop(e: DragEvent) {
  const p = fieldDragOf(e)
  if (!props.arrange || !p) return
  e.preventDefault()
  const at = dropAt.value
  dropAt.value = null
  endFieldDrag()
  if (!at) return
  if (p.from === 'table') {
    heldName = p.name
    afterArrange = () => { // the one just dropped is where the keys go on from
      active.value = { r: -1, c: Math.max(0, names.value.indexOf(p.name)) }
      nextTick(() => headButton(active.value.c)?.focus({ preventScroll: true }))
    }
  }
  emit('place', p.name, at.slot)
}
// A name dragged: along the header it moves its column, released anywhere outside the table
// it removes it. The window takes the drop outside (a drag ended with Esc drops nowhere,
// and removes nothing); a target that takes the field itself (the filters, the chart) ends
// the drag first, and nothing is removed.
let dragName = ''
function inGrid(e: DragEvent): boolean {
  const r = scroller.value?.getBoundingClientRect()
  return !!r && e.clientX >= r.left && e.clientX <= r.right && e.clientY >= r.top && e.clientY <= r.bottom
}
function onWindowOver(e: DragEvent) {
  if (draggedField.value?.from !== 'table' || inGrid(e)) return
  e.preventDefault()
  if (e.dataTransfer) e.dataTransfer.dropEffect = 'move'
  fieldDragOutside.value = true
}
function onWindowDrop(e: DragEvent) {
  if (draggedField.value?.from !== 'table' || inGrid(e)) return
  e.preventDefault()
  const name = dragName
  endFieldDrag()
  const j = cols.value.findIndex((c) => c.name === name)
  if (j >= 0) removeColumn(j)
}
function listenOutside(on: boolean) {
  window[on ? 'addEventListener' : 'removeEventListener']('dragover', onWindowOver as EventListener)
  window[on ? 'addEventListener' : 'removeEventListener']('drop', onWindowDrop as EventListener)
}
function onHeadDragStart(e: DragEvent, j: number) {
  const c = cols.value[j]
  if (!props.arrange || !c) { e.preventDefault(); return }
  popOpen.value = false
  dragName = c.name
  startFieldDrag(e, { name: c.name, dtype: c.dtype, from: 'table' })
  listenOutside(true)
}
function onHeadDragEnd() {
  listenOutside(false)
  dropAt.value = null
  dragName = ''
  endFieldDrag()
}
onBeforeUnmount(() => listenOutside(false))

function onHeadClick(j: number) {
  const c = cols.value[j]
  if (!c) return
  active.value = { r: -1, c: j }
  if (profiling.value) openProfile(j)
  else void copyName(c.name)
}

// ── the header's order: the arrow beside a name (or anywhere on the header but its name) ──
const canOrder = (c: GridColumn) => !!props.sortable && !pending.value && gridCanOrder(c.dtype)
// a part of a table, on a surface that cannot ask the engine for the rest in order
const orderRefused = computed(() => props.sortable === 'whole' && partial.value)
const refusedSaid = ref(false) // asked all the same: the summary line says why
const orderSaid = ref('')
function sayOrder(text: string) {
  orderSaid.value = ''
  nextTick(() => { orderSaid.value = text })
}
// (while the engine is still at it the rows are in no order yet, whatever the arrow says it was asked)
const sortWay = (c: GridColumn): 'ascending' | 'descending' | 'none' | undefined =>
  !canOrder(c) ? undefined : props.ordering || sorted.value?.column !== c.name ? 'none' : sorted.value.desc ? 'descending' : 'ascending'
/** What the arrow does next, in words. */
function sortTitle(c: GridColumn): string {
  if (orderRefused.value) return t('gridSort.partial')
  const next = gridNextSort(sorted.value, c.name)
  return next ? t(next.desc ? 'gridSort.desc' : 'gridSort.asc', { name: c.name }) : t('gridSort.clear')
}
// where the table was before it was put in order: taking the order off goes back there
let placeWas: { top: number; r: number } | null = null
// the rows asked to the engine: in which order, where the table goes when they come, the column to
// point at, and what is said then
let arrival: { top: number; r: number; column: string; sort: GridSort | null; said: string } | null = null
/**
 * The rows in the order of column `j`: the one a click asks next, or `to`. Smallest or largest,
 * the answer is at the top, and the table goes there; without an order it goes back where it was.
 */
async function askOrder(j: number, to?: GridSort | null) {
  const c = cols.value[j]
  const box = scroller.value
  if (!c || !box || !canOrder(c)) return
  if (orderRefused.value) { refusedSaid.value = true; sayOrder(t('gridSort.partial')); return }
  const next = to === undefined ? gridNextSort(sorted.value, c.name) : to
  const slides = byHand()
  const was = { rows: rowsAsCome.value, order: order.value, top: box.scrollTop, mid: slides ? orderMidway(box) : undefined }
  if (next && !sorted.value) placeWas = { top: was.top, r: active.value.r }
  const goes = next ? { top: 0, r: Math.min(active.value.r, 0) } : placeWas ?? { top: was.top, r: active.value.r }
  if (!next) placeWas = null
  if (props.sortable === 'asked') emit('sort', next)
  else ownSort.value = next
  const focused = box.contains(document.activeElement)
  const said = next ? t(next.desc ? 'gridSort.saidDesc' : 'gridSort.saidAsc', { name: c.name }) : t('gridSort.saidNone')
  // the engine's to do: a part of the table, or rows that were asked in the order now taken off
  const asked = { ...goes, column: next ? c.name : '', sort: next, said }
  const part = partial.value
  if (part) arrival = asked
  else goTop(goes)
  await nextTick()
  if (rowsAsCome.value !== was.rows) return // they were at hand
  if (part || props.ordering) {
    arrival = asked
    sayOrder(t('gridSort.asking')) // and that they are in order when they are
    return
  }
  sayOrder(said)
  if (focused) cellEl(active.value)?.focus({ preventScroll: true })
  if (!slides) return
  const from = Math.max(win.value.start, Math.floor(box.scrollTop / rowH.value))
  const rowsNow = gridOrderShifts({
    was: was.order, now: order.value, from, to: Math.min(win.value.end, from + Math.ceil(box.clientHeight / rowH.value) + 1),
    rowH: rowH.value, view: box.clientHeight - headH.value, topWas: was.top, topNow: box.scrollTop, mid: was.mid,
  })
  slideOrder(box, rowsNow)
  if (next) tintColumns(box, names.value, [c.name])
}
/** Before the rows are drawn: the browser paints once, with the new ones in their place. */
function goTop(place: { top: number; r: number }) {
  if (scroller.value) scroller.value.scrollTop = place.top
  scrollTop.value = place.top
  if (active.value.r >= 0) active.value = { r: Math.max(0, place.r), c: active.value.c }
}
function onHeadCell(e: MouseEvent, j: number) {
  const c = cols.value[j]
  if (!c || !canOrder(c) || (e.target as HTMLElement).closest('.cn, .cx')) return
  active.value = { r: -1, c: j }
  headButton(j)?.focus({ preventScroll: true }) // the name is the header's place in the keyboard's way
  void askOrder(j)
}
/** From the column's profile: that order, or none when it is the one in use. */
function orderFromPop(desc: boolean) {
  const c = popColumn.value
  if (!c) return
  const j = popCol.value
  popOpen.value = false
  void askOrder(j, sorted.value?.column === c.name && sorted.value.desc === desc ? null : { column: c.name, desc })
}
watch(() => props.result, async () => {
  refusedSaid.value = false
  ownSort.value = null // another answer is shown as it came
  const focused = !!scroller.value?.contains(document.activeElement)
  // the same rows, of a column that left while they were asked in another order: not the arrival
  if (arrival && !gridSameSort(arrival.sort, props.sorted)) arrival = null
  if (!arrival) {
    placeWas = null
    await nextTick()
    // the focus was on a row that is not there any more: it stays in the table
    if (focused && document.activeElement === document.body) (cellEl(active.value) ?? headButton(active.value.c))?.focus({ preventScroll: true })
    return
  }
  const { column, said } = arrival
  goTop(arrival)
  sayOrder(said)
  arrival = null
  await nextTick()
  if (focused && active.value.r >= 0) cellEl(active.value)?.focus({ preventScroll: true })
  if (column && scroller.value && names.value.includes(column) && byHand()) tintColumns(scroller.value, names.value, [column])
})
// the engine said no: the rows on screen are the ones they were, and so is their place
watch(() => props.ordering, (on) => { if (!on) arrival = null }, { flush: 'post' })
watch(() => props.sorted, (now) => { if (arrival && !gridSameSort(arrival.sort, now)) arrival = null })

// ── the column under the pointer ─────────────────────────────────────────────
// Tinted like the row, by one band behind the table and a line under its name, which go from a
// column to the next. Moved by hand: a pointer crossing the table draws none of its cells again.
const bandEl = ref<HTMLElement | null>(null)
const lineEl = ref<HTMLElement | null>(null)
let bandAt = -1
function bandTo(j: number, found = false) {
  const comes = bandAt < 0
  if (j === bandAt && !found) return
  bandAt = j
  for (const el of [bandEl.value, lineEl.value]) {
    if (!el) continue
    el.toggleAttribute('data-on', j >= 0)
    el.toggleAttribute('data-found', found)
    if (j < 0) continue
    el.style.transitionProperty = comes || found ? 'opacity' : '' // it comes in where it is wanted, not from where it was last
    el.style.transform = `translateX(${rnWidth.value + starts.value[j]!}px) scaleX(${starts.value[j + 1]! - starts.value[j]!})`
  }
}
function onOver(e: MouseEvent) {
  const cell = (e.target as HTMLElement).closest?.('td, th') as HTMLTableCellElement | null
  const at = cell?.dataset.c === undefined ? -1 : Number(cell.dataset.c)
  bandTo(at)
  // on the header, but not on what in it answers for itself: the press is the order's
  if (cell?.tagName === 'TH') cell.toggleAttribute('data-aim', !(e.target as HTMLElement).closest('.cn, .cx, .cs'))
  // a value wider than its cell without a tooltip of its own gets one, the first time it is pointed at
  if (cell?.tagName === 'TD' && at >= 0) {
    const c = cols.value[at]
    if (!c || cellOf(Number(cell.dataset.r), at).tip) return
    // read again each time: the cell is a place, another row may have come into it
    cell.title = cell.scrollWidth > cell.clientWidth ? exactText(rows.value[Number(cell.dataset.r)]?.[c.name]) : ''
  }
}

// ── which rows are drawn ───────────────────────────────────────────────────────
const scroller = ref<HTMLElement | null>(null)
const rowH = ref(26) // measured on the first row drawn
const headH = ref(41)
const viewport = ref(400)
const viewW = ref(1000)
const scrollTop = ref(0)
// scrolled sideways: the pinned row numbers cast a shadow on the columns under them
const scrolledX = ref(false)
const win = computed(() => visibleWindow(Math.max(0, scrollTop.value - headH.value), viewport.value, rowH.value, rows.value.length))
const shownRows = computed(() => {
  const out: number[] = []
  for (let i = win.value.start; i < win.value.end; i++) out.push(i)
  return out
})
// …and which columns (composables/gridColumns.ts): all of them, or of a wide table the ones in
// view, moving in steps as the rows do. The active cell's and the pressed one's stay drawn: the
// focus, a selection and a name being dragged live in them.
const scrollLeft = ref(0) // where it was when the columns drawn changed last
const starts = computed(() => columnStarts(widths.value))
const pressedCol = ref(-1)
const spanAt = (left: number): ColumnSpan => visibleColumns(starts.value, left, viewW.value - rnWidth.value)
const colSpan = computed<ColumnSpan>((was) => {
  const now = spanAt(scrollLeft.value)
  return was && was.start === now.start && was.end === now.end ? was : now
})
const slots = computed<ColumnSlot[]>((was) => {
  const now = columnSlots(starts.value, colSpan.value, [active.value.c, pressedCol.value])
  return was && sameSlots(was, now) ? was : now
})
const padTop = computed(() => win.value.start * rowH.value)
const padBottom = computed(() => Math.max(0, (rows.value.length - win.value.end) * rowH.value))

let frame = 0
function onScroll() {
  // anchored to a header that moved (not by the profile's own arrows, which take the panel along)
  if (popOpen.value && (scroller.value?.scrollLeft !== popAt.left || scroller.value.scrollTop !== popAt.top)) popOpen.value = false
  if (frame) return
  frame = requestAnimationFrame(() => {
    frame = 0
    const el = scroller.value
    if (!el) return
    // read once a frame, nothing written to the layout: only a change of side flips a class
    const sx = el.scrollLeft > 0
    if (sx !== scrolledX.value) scrolledX.value = sx
    // only a move that changes the rows drawn re-renders (see visibleWindow's snap)
    const next = el.scrollTop
    const before = win.value
    const after = visibleWindow(Math.max(0, next - headH.value), viewport.value, rowH.value, rows.value.length)
    if (after.start !== before.start || after.end !== before.end) scrollTop.value = next
    const span = spanAt(el.scrollLeft)
    if (span.start !== colSpan.value.start || span.end !== colSpan.value.end) scrollLeft.value = el.scrollLeft
  })
}
function measure() {
  const el = scroller.value
  if (!el) return
  viewport.value = el.clientHeight || viewport.value
  viewW.value = el.clientWidth || viewW.value
  const head = el.querySelector('thead') as HTMLElement | null
  if (head?.offsetHeight) headH.value = head.offsetHeight
  const row = el.querySelector('tbody tr[aria-rowindex]') as HTMLElement | null
  const h = row?.getBoundingClientRect().height
  if (h && Math.abs(h - rowH.value) > 0.5) rowH.value = h
}
let resize: ResizeObserver | undefined
let resizeFrame = 0
onMounted(() => {
  if (typeof ResizeObserver !== 'undefined') {
    // measured in the next frame: a re-render inside the observer's own delivery (rows drawn,
    // a scrollbar coming or going) is what browsers report as «ResizeObserver loop»
    resize = new ResizeObserver(() => {
      if (resizeFrame) return
      resizeFrame = requestAnimationFrame(() => { resizeFrame = 0; measure() })
    })
  }
})
watch(scroller, (el, old) => {
  if (old) resize?.unobserve(old)
  if (el) { resize?.observe(el); nextTick(measure) }
})
onBeforeUnmount(() => {
  resize?.disconnect()
  if (frame) cancelAnimationFrame(frame)
  if (resizeFrame) cancelAnimationFrame(resizeFrame)
  clearTimeout(copiedTimer)
})

// a new result with other columns starts from the top-left; the same columns (a parameter
// changed, the same step again) keep the place
let lastShape = ''
watch(cols, async (cs, had) => {
  const shape = cs.map((c) => c.name).join('\u0001')
  // arranged by hand, it is the same table: one more column, one less, and the eye where it was
  const arranged = props.arrange && shape !== lastShape && had.some((c) => cs.some((x) => x.name === c.name))
  if (arranged) {
    lastShape = shape
    pressedCol.value = -1
    const at = cs.findIndex((c) => c.name === had[active.value.c]?.name)
    active.value = { r: Math.min(active.value.r, rows.value.length - 1), c: at >= 0 ? at : Math.min(active.value.c, cs.length - 1) }
    await nextTick()
    if (scroller.value) { scrollTop.value = scroller.value.scrollTop; scrollLeft.value = scroller.value.scrollLeft }
  } else if (shape !== lastShape) {
    lastShape = shape
    active.value = { r: -1, c: 0 }
    pressedCol.value = -1
    scrollTop.value = 0
    scrollLeft.value = 0
    scrolledX.value = false
    await nextTick()
    if (scroller.value) { scroller.value.scrollTop = 0; scroller.value.scrollLeft = 0 }
  } else {
    if (active.value.r >= rows.value.length) active.value = { r: rows.value.length - 1, c: active.value.c }
    await nextTick()
    if (scroller.value) scrollTop.value = scroller.value.scrollTop
  }
  measure()
})
watch(() => props.result, async () => {
  popOpen.value = false
  detail.value = null
  await nextTick()
  measure()
})

// ── the columns' widths, once per result ──────────────────────────────────────
// Measured in the page itself, in the cells' own type (IBM Plex Sans with tabular figures,
// which a canvas does not draw), on the ~8 longest values of each column plus a character
// of air and two pixels, so a value is never cut by a rounding; measured again when the
// fonts finish loading, so a first visit does not keep the widths of a fallback font.
// Capped as a cell is (28em at 12px): a column whose longest values pass the cap gives
// every value its tooltip. The same columns again (another node of the same shape, the
// rows arriving under a header named before them) never narrow: nothing jumps back.
const CAP = 336
const MIN = 44
const PAD = 19 // 9px each side + the rule
const AIR = 2
const CANDIDATES = 8
const SANS = '"IBM Plex Sans", system-ui, sans-serif'
let ctx: CanvasRenderingContext2D | null = null
function measureText(s: string, font: string): number {
  if (!ctx) {
    if (typeof document === 'undefined') return s.length * 7
    ctx = document.createElement('canvas').getContext('2d')
  }
  if (!ctx) return s.length * 7
  ctx.font = font
  return ctx.measureText(s).width
}
/** The k longest strings by characters: the few worth measuring in pixels. */
function longest(values: string[], k = CANDIDATES): string[] {
  const top: string[] = []
  let floor = -1 // the shortest length kept, once the list is full
  for (const s of values) {
    if (top.length === k && s.length <= floor) continue
    top.push(s)
    top.sort((a, b) => b.length - a.length)
    if (top.length > k) top.pop()
    if (top.length === k) floor = top[k - 1].length
  }
  return top
}
type Plan = { cells: string[]; name: string; type: string; mark: string }
/** One hidden table in the page, every candidate in it, read in one layout. */
function measureInPage(plans: Plan[]): { cells: number[]; head: number[]; ch: number } | null {
  if (typeof document === 'undefined' || !document.body) return null
  const table = document.createElement('table')
  table.className = 'data'
  table.setAttribute('aria-hidden', 'true')
  table.style.cssText = 'position:absolute;left:0;top:0;width:auto;visibility:hidden;pointer-events:none;contain:layout style'
  const th = table.createTHead().insertRow().appendChild(document.createElement('th'))
  const td = table.createTBody().insertRow().insertCell()
  td.style.cssText = 'max-width:none;overflow:visible'
  const block = (parent: HTMLElement, text: string, cls = '') => {
    const el = parent.appendChild(document.createElement(cls ? 'span' : 'div'))
    if (cls) el.className = cls
    el.style.cssText = 'display:block;width:max-content'
    el.textContent = text
    return el
  }
  const zero = block(td, '0')
  const cellEls = plans.map((p) => p.cells.map((c) => block(td, c)))
  const nameEls = plans.map((p) => block(th, p.name))
  const typeEls = plans.map((p) => {
    const el = block(th, p.type, 'ct')
    if (p.mark) {
      const mk = el.appendChild(document.createElement('span'))
      mk.style.font = `600 10.5px ${SANS}`
      mk.style.marginLeft = '4px' // the type line's gap (a flex row in the header)
      mk.textContent = `· ${p.mark}`
    }
    return el
  })
  document.body.appendChild(table)
  try {
    const w = (el: HTMLElement) => el.getBoundingClientRect().width
    return {
      ch: w(zero),
      cells: cellEls.map((els) => els.reduce((m, el) => Math.max(m, w(el)), 0)),
      head: plans.map((_, j) => Math.max(w(nameEls[j]) + 16, w(typeEls[j]) + 1)), // + the copied tick; a pixel for the type line's rounding
    }
  } finally {
    table.remove()
  }
}
const fontsEpoch = ref(0) // moves when a font finishes loading: the widths are measured again
const widths = ref<number[]>([])
let widthShape = ''
let refit = false // the fonts changed: the widths may narrow to the real type's
function computeWidths() {
  const rs = rows.value
  const plans: Plan[] = cols.value.map((c) => {
    let cells: string[]
    if (waitingSet.value.has(c.name)) {
      cells = []
    } else if (isNum(c.dtype) && !props.readable) {
      // the longest number is the largest or the smallest one (one count of decimals a column)
      let lo: number | null = null; let hi: number | null = null
      for (const r of rs) {
        const v = r[c.name]
        if (typeof v !== 'number') continue
        if (lo === null || v < lo) lo = v
        if (hi === null || v > hi) hi = v
      }
      cells = [lo, hi].filter((v) => v !== null).map((v) => text(v, c.name, c.dtype))
    } else {
      cells = longest(rs.map((r) => text(r[c.name], c.name, c.dtype)))
    }
    const m = markOf(c.name)
    return { cells, name: c.name, type: shortDtype(c.dtype), mark: m ? markLabel(m) : '' }
  })
  const got = measureInPage(plans)
  let ws: number[] = []; const capped: boolean[] = []
  plans.forEach((p, j) => {
    // no page to measure in (a render on the server): the canvas, in the font asked for
    const cell = got ? got.cells[j] + got.ch : Math.max(0, ...p.cells.map((c) => measureText(c, `400 12px ${SANS}`))) + 7
    const head = got ? got.head[j] : Math.max(measureText(p.name, `600 12px ${SANS}`) + 16, measureText(p.type, '400 11px ui-monospace, monospace') + (p.mark ? measureText(` · ${p.mark}`, `600 10.5px ${SANS}`) : 0))
    capped.push(cell > CAP)
    ws.push(Math.ceil(Math.min(CAP, Math.max(MIN, cell + (p.cells.length ? AIR : 0), head)) + PAD))
  })
  const shape = cols.value.map((c) => `${c.name}\u0002${c.dtype}`).join('\u0001')
  if (shape === widthShape && !refit && widths.value.length === ws.length) ws = ws.map((w, j) => Math.max(w, widths.value[j]))
  widthShape = shape
  refit = false
  widths.value = ws
  if (capped.join() !== cappedCols.value.join()) cappedCols.value = capped
}
// the marks as text: a new object with the same marks (the editor recomputes them) measures nothing
watch([() => props.result, cols, formatters, () => JSON.stringify(props.changes?.marks ?? {}), () => props.readable, fontsEpoch, waitingSet], computeWidths, { immediate: true })
watch(starts, (now) => {
  leftsDrawn = columnLefts(names.value, now, rnWidth.value)
  const at = bandAt
  bandAt = -1
  bandTo(at < cols.value.length ? at : -1)
}, { flush: 'post' })
function onFontsLoaded() { refit = true; fontsEpoch.value++ }
onMounted(() => {
  const fonts = typeof document !== 'undefined' ? document.fonts : undefined
  if (!fonts) return
  fonts.addEventListener?.('loadingdone', onFontsLoaded)
  if (fonts.status !== 'loaded') fonts.ready.then(onFontsLoaded, () => {})
})
onBeforeUnmount(() => {
  if (typeof document !== 'undefined') document.fonts?.removeEventListener?.('loadingdone', onFontsLoaded)
})
// the row numbers' width: of the rows on screen, or of the ones before while the next compute
const rnWidth = computed(() => Math.round(measureText(String(pending.value ? props.result?.rows.length || 100 : rows.value.length), `400 11px ${SANS}`) + 18))
const tableWidth = computed(() => widths.value.reduce((s, w) => s + w, rnWidth.value))

// ── a column by its name ────────────────────────────────────────────────────
// `/` from a cell, or the lens over the row numbers when the table is wider than its place. The
// table goes to the column being found while its name is written; Esc puts it back where it was.
const canSeek = computed(() => cols.value.length > 1 && tableWidth.value > viewW.value + 1)
const within = ref(false) // the focus is in the grid: «/» is its own (components/ui/AppKeys.vue reads it from the lens)
const finderOpen = ref(false)
const finderByKey = ref(false)
const finderStyle = ref<Record<string, string>>({})
const cornerEl = ref<HTMLElement | null>(null)
const FINDER_W = 300
let seekFrom = 0
let stopGlide = () => {}
onBeforeUnmount(() => stopGlide())
function openFinder(byKey: boolean) {
  if (!cornerEl.value || !scroller.value) return
  popOpen.value = false
  stopGlide()
  seekFrom = scroller.value.scrollLeft
  finderByKey.value = byKey
  finderStyle.value = byHeader(cornerEl.value, FINDER_W)
  finderOpen.value = true
}
/** Where the table goes for a column: not under the panel, which covers its left side. */
function aimLeft(j: number): number {
  const box = scroller.value!
  const view = box.clientWidth - rnWidth.value
  return leftToAim(starts.value, j, box.scrollLeft, view, view > FINDER_W * 1.6 ? FINDER_W - rnWidth.value + 8 : 0)
}
function seekShow(j: number) {
  if (!scroller.value) return
  if (j >= 0) scrollTo(aimLeft(j))
  bandTo(j, j >= 0)
}
function seekCancel() {
  finderOpen.value = false
  scrollTo(seekFrom)
  bandTo(-1)
}
async function seekGo(j: number, hand: boolean) {
  finderOpen.value = false
  const box = scroller.value
  const c = cols.value[j]
  if (!box || !c) return
  const to = aimLeft(j)
  const drawn = active.value.r >= win.value.start && active.value.r < win.value.end
  await nextTick() // the panel gives the focus back first
  active.value = { r: drawn ? active.value.r : -1, c: j }
  bandTo(j, true)
  if (hand && !calm()) stopGlide = glideLeft(box, to)
  else scrollTo(to)
  await nextTick()
  cellEl(active.value)?.focus({ preventScroll: true })
  tintColumns(box, names.value, [c.name])
}

// ── the skeleton: the same columns as the last result (clamp 3–8), stable widths ──
const SK_WIDTHS = [64, 40, 88, 52, 72, 46, 60, 78]
const skCols = computed(() => Math.min(8, Math.max(3, props.result?.columns.length ?? 5)))
const skW = (r: number, c: number) => `${SK_WIDTHS[(r * 3 + c) % SK_WIDTHS.length]}px`

// ── a column's profile, in a small panel under its header ──────────────────────
const popOpen = ref(false)
const popCol = ref(-1)
const popEl = ref<HTMLElement | null>(null)
const popStyle = ref<Record<string, string>>({})
// a click on the same header closes it: the focus leaving the panel closed it a moment before
let closed = { col: -1, at: 0 }
// The focus goes to the panel itself, not to its first button: a second Enter must not copy
// the name. Esc gives it back to the header of the column shown (the arrows move it).
usePopover(popOpen, popEl, () => { closed = { col: popCol.value, at: performance.now() }; popOpen.value = false },
  { focus: 'panel', returnTo: () => headButton(popCol.value) })
const popColumn = computed(() => (popOpen.value ? cols.value[popCol.value] ?? null : null))
const popStats = computed(() => (popColumn.value ? stats(popColumn.value.name) ?? null : null))
// what the column shows past its figures, once the whole profile has come (a footer-only
// one does not know the distinct values yet)
const popKind = computed(() => {
  const c = popColumn.value
  const st = popStats.value
  if (!c || !st || !props.profile || props.profile.partial) return null
  return columnDetail(st, c.dtype, props.profile.rows)
})
type Detail = { col: string; kind: 'top' | 'histogram'; state: 'loading' | 'done' | 'failed'; res?: TopValuesResult | HistogramResult }
const detail = ref<Detail | null>(null)
// the column's name and type said when the arrows move the panel to another column
const popSaid = ref('')
watch(() => props.stale, (s) => { if (s) popOpen.value = false })
// the columns rearranged under an open profile: it stays on its column, or closes with it
let popName = ''
watch(popColumn, (c) => { if (c) popName = c.name })
watch(() => cols.value.map((c) => c.name).join('\u0001'), () => {
  if (!popOpen.value || !popName) return
  if (cols.value[popCol.value]?.name === popName) return
  const j = cols.value.findIndex((c) => c.name === popName)
  if (j < 0) popOpen.value = false
  else { popCol.value = j; nextTick(() => place(j)) }
})
let popAt = { left: 0, top: 0 } // where the table was scrolled when the panel was placed
function place(j: number) {
  const th = headButton(j)?.closest('th') as HTMLElement | null
  if (!th) return
  popAt = { left: scroller.value!.scrollLeft, top: scroller.value!.scrollTop }
  popStyle.value = byHeader(th, 300)
}
/** A panel under a header cell; over it when there is no room under. */
function byHeader(th: HTMLElement, W: number): Record<string, string> {
  const r = th.getBoundingClientRect()
  const left = Math.max(8, Math.min(r.left, window.innerWidth - W - 8))
  const below = window.innerHeight - r.bottom - 12
  const above = r.top - 12
  return below >= 260 || below >= above
    ? { left: `${left}px`, top: `${r.bottom + 4}px`, maxHeight: `${Math.max(140, below)}px` }
    : { left: `${left}px`, bottom: `${window.innerHeight - r.top + 4}px`, maxHeight: `${Math.max(140, above)}px` }
}
function openProfile(j: number) {
  const c = cols.value[j]
  if (!c || !props.columnDetail) return
  if (popOpen.value && popCol.value === j) {
    popOpen.value = false
    // the focus given back to the name, as it closes, counts as leaving the panel: that is
    // not a click to swallow, the next one opens it again
    nextTick(() => { closed = { col: -1, at: 0 } })
    return
  }
  if (closed.col === j && performance.now() - closed.at < 400) return
  popCol.value = j
  popSaid.value = ''
  place(j)
  popOpen.value = true
  if (props.profileWhole && (!props.profile || props.profile.partial)) props.profileWhole()
}
/** ← and → with the panel open: the column beside, the panel open on it. */
async function moveProfile(j: number) {
  const c = cols.value[j]
  if (!c) return
  popCol.value = j
  active.value = { r: -1, c: j }
  reveal({ r: -1, c: j })
  await nextTick()
  place(j)
  popSaid.value = `${c.name}, ${shortDtype(c.dtype)}`
}
function onPopKey(e: KeyboardEvent) {
  const to = profileStep(e.key, { alt: e.altKey, ctrl: e.ctrlKey, meta: e.metaKey, shift: e.shiftKey }, popCol.value, cols.value.length)
  if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') { e.preventDefault(); e.stopPropagation() }
  if (to !== null) void moveProfile(to)
}
// The column's most frequent values or its histogram, asked once the whole profile says
// which (a key asks nothing): after the profile, never beside it on the worker.
// keyed by the column too: the arrows (or a click on another name) move the panel from one
// category to another, the kind the same
watch(() => (popColumn.value && popKind.value ? `${popColumn.value.name}\u0001${popKind.value}` : ''), () => { void loadDetail() })
async function loadDetail() {
  const c = popColumn.value
  const st = popStats.value
  const kind = popKind.value
  if (!c || !st || !props.columnDetail || (kind !== 'top' && kind !== 'histogram')) return
  if (detail.value?.col === c.name && detail.value.kind === kind && detail.value.state !== 'failed') return
  let ask: DetailAsk = { kind: 'top' }
  if (kind === 'histogram') {
    const lo = Number(st.min); const hi = Number(st.max)
    ask = { kind: 'histogram', lo, hi, bins: histogramBins(lo, hi, isIntegerDtype(c.dtype)) }
  }
  detail.value = { col: c.name, kind, state: 'loading' }
  try {
    const res = await props.columnDetail(c.name, ask)
    if (detail.value?.col === c.name) detail.value = { col: c.name, kind, state: 'done', res }
  } catch (e) {
    if (detail.value?.col === c.name) detail.value = isSuperseded(e) ? null : { col: c.name, kind, state: 'failed' }
  }
}
const popDetail = computed(() => (popColumn.value && detail.value?.col === popColumn.value.name ? detail.value : null))
const popTop = computed(() => (popDetail.value?.kind === 'top' && popDetail.value.state === 'done' ? (popDetail.value.res as TopValuesResult) : null))
const popHist = computed(() => (popDetail.value?.kind === 'histogram' && popDetail.value.state === 'done' ? (popDetail.value.res as HistogramResult) : null))
function shown(v: unknown, c: GridColumn): string {
  if (v === null || v === undefined) return '—'
  if (v === '') return t('dataGrid.profileEmptyText')
  return text(v, c.name, c.dtype)
}
// «First 100,000 of 42,007,616 rows» / «All 764 rows»: once, under the column's name
const popBasis = computed(() => (props.profile ? profileBasisText(props.profile, props.count, t, fmtCount) : ''))
const popSampled = computed(() => !!props.profile?.sampled)
// a figure of every row, said so when the rest is of the first rows only
const exact = (st: ColumnStats, what: string) => popSampled.value && st.whole.includes(what)
const distinctText = computed(() => {
  const st = popStats.value
  if (!st || st.distinct == null) return ''
  const n = fmtCount(st.distinct)
  const estimated = props.profile?.distinct_exact === false
  if (popSampled.value) return t(estimated ? 'dataGrid.profileDistinctSampleAbout' : 'dataGrid.profileDistinctSample', { n })
  return estimated ? `≈ ${n}` : n
})
// a value's share of the rows seen (the nulls' of the rows they are counted on)
const sampleRows = computed(() => props.profile?.rows ?? 0)
const pctOf = (n: number, of: number) => shareText(n, of, locale.value)
const barOf = (n: number, of: number) => (of > 0 && n > 0 ? `${Math.max(2, Math.min(100, (n / of) * 100)).toFixed(1)}%` : '0%')
const histBars = computed(() => (popHist.value ? histogramHeights(popHist.value.counts) : []))
const histEdges = computed(() => {
  const h = popHist.value
  const c = popColumn.value
  if (!h || !c) return []
  return histogramEdges(h.lo, h.hi, h.counts.length, isIntegerDtype(c.dtype))
})
function histTitle(i: number): string {
  const c = popColumn.value!
  const e = histEdges.value[i]
  const n = popHist.value!.counts[i] ?? 0
  const from = text(e.from, c.name, c.dtype)
  const to = text(e.to, c.name, c.dtype)
  return from === to ? t('dataGrid.profileHistBarOne', { v: from, n: fmtCount(n) }, n) : t('dataGrid.profileHistBar', { from, to, n: fmtCount(n) }, n)
}
const histLabel = computed(() => {
  const h = popHist.value
  const c = popColumn.value
  if (!h || !c) return ''
  const n = h.counts.reduce((a, b) => a + b, 0)
  return t('dataGrid.profileHistLabel', { n: fmtCount(n), bins: h.counts.length, min: text(h.lo, c.name, c.dtype), max: text(h.hi, c.name, c.dtype) })
})
// the value actions of the column open, when the surface has some for it
const popActs = computed(() => {
  const a = props.valueActions
  const c = popColumn.value
  return a && c && (!a.columns || a.columns.includes(c.name)) ? a : null
})
function act(kind: 'keep' | 'exclude' | 'fill', value?: unknown) {
  const c = popColumn.value
  const a = popActs.value
  if (!c || !a) return
  popOpen.value = false
  if (kind === 'fill') a.fillNulls?.(c.name)
  else a.filter(c.name, value, kind === 'exclude')
}

// ── the columns' shapes, under their names (composables/columnSketch.ts) ─────────
// Made of the rows the table has, with no query: only the columns drawn, only with the switch on.
// Of a part of the rows they are hollow, and the header says of how many; a column that has been
// opened has the engine's figures of every row, and its shape is full.
const { on: sketchAsked, toggle: toggleSketch } = useGridSketch()
// (a handful of rows in a chat, or in an answer, has no shape to show: only where there is a bar)
const canSketch = computed(() => !props.readable && (props.summary === undefined ? rowsAsCome.value.length >= 8 : !!props.result || pending.value))
const sketched = ref(sketchAsked.value && canSketch.value) // the header has the room for them
const rising = ref(false) // asked by hand a moment ago: they come up one after the other
// a table with room for a few rows (the editor's panel on a laptop) gives less of it to the shapes
const sketchLow = computed(() => viewport.value < 230)
const sketchRoom = () => (sketchLow.value ? 38 : 52) // .dg-room: their row, and the line that says of which rows
watch(sketchLow, () => { if (sketched.value) void nextTick(measure) })
const headRoom = headRoomMotion()
let riseTimer: ReturnType<typeof setTimeout> | undefined
watch([sketchAsked, canSketch], async ([asked, can], [askedWas, canWas]) => {
  const on = asked && can
  const box = scroller.value
  const slides = asked !== askedWas && can && !!canWas && !!box && byHand()
  if (on === sketched.value && !slides) { headRoom.still(); return } // a key in the middle of a closing: it stays
  popOpen.value = false // anchored to a header that moves
  finderOpen.value = false
  clearTimeout(riseTimer)
  rising.value = on && slides
  if (on) {
    sketched.value = true
    await nextTick()
    measure()
    if (!slides || !sketchAsked.value) return
    headRoom.go(box!, sketchRoom(), true)
    riseTimer = setTimeout(() => { rising.value = false }, 900)
  } else if (slides) {
    headRoom.go(box!, sketchRoom(), false, () => { sketched.value = false; void nextTick(measure) })
  } else {
    headRoom.still()
    sketched.value = false
    void nextTick(measure)
  }
})
// (theirs as long as the rows are these: a column moved leaves every shape where it is)
const shapes = computed(() => {
  void rowsAsCome.value
  return new Map<string, Sketch>()
})
const shapeKey = (c: GridColumn) => `${c.name}\u0001${c.dtype}`
// thousands of rows (a SQL script's result) are read when the page has nothing else to do
const SHAPE_NOW = 2000
const shapeTick = ref(0)
const shapesAsked = new Set<string>()
let idle = 0
const hasIdle = typeof window !== 'undefined' && 'requestIdleCallback' in window // Safari has none
function readShapes() {
  idle = 0
  const until = performance.now() + 10
  for (const name of shapesAsked) {
    shapesAsked.delete(name)
    const c = cols.value.find((x) => x.name === name)
    if (c) shapes.value.set(shapeKey(c), columnSketch(rowsAsCome.value, name, c.dtype))
    if (performance.now() > until) break
  }
  shapeTick.value++
  if (shapesAsked.size) askShapes()
}
function askShapes() {
  if (!idle) idle = hasIdle ? window.requestIdleCallback(readShapes, { timeout: 400 }) : window.setTimeout(readShapes, 40)
}
onBeforeUnmount(() => {
  headRoom.still()
  clearTimeout(riseTimer)
  if (idle) (hasIdle ? window.cancelIdleCallback : window.clearTimeout)(idle)
})
// the opened columns' own, of every row: asked by who opens them, never for a shape
const wholeShapes = shallowRef(new Map<string, Sketch>())
watch(rowsAsCome, () => { if (wholeShapes.value.size) wholeShapes.value = new Map() })
watch(detail, (d) => {
  const st = d ? props.profile?.columns?.[d.col] : undefined
  const c = d ? cols.value.find((x) => x.name === d.col) : undefined
  if (d?.state !== 'done' || !st || !c || !partial.value || props.profile?.sampled) return
  const shape = d.kind === 'histogram'
    ? sketchOfHistogram(d.res as HistogramResult, st.nulls, isIntegerDtype(c.dtype))
    : sketchOfTop((d.res as TopValuesResult).values, { nulls: st.nulls, of: st.of, distinct: st.distinct ?? 0 })
  wholeShapes.value = new Map(wholeShapes.value).set(c.name, shape)
})
/** The shape of a column drawn, null while it is not known: its values are coming, or many. */
function shapeOf(c: GridColumn): Sketch | null {
  if (pending.value || waitingSet.value.has(c.name)) return null
  const whole = wholeShapes.value.get(c.name)
  if (whole) return whole
  const known = shapes.value.get(shapeKey(c))
  if (known) return known
  if (rowsAsCome.value.length <= SHAPE_NOW) {
    const s = columnSketch(rowsAsCome.value, c.name, c.dtype)
    shapes.value.set(shapeKey(c), s)
    return s
  }
  void shapeTick.value
  shapesAsked.add(c.name)
  askShapes()
  return null
}
const shapeWidth = (j: number) => (widths.value[j] ?? 0) - PAD
const shapePartial = (c: GridColumn) => partial.value && !wholeShapes.value.has(c.name)
const shapePicks = (c: GridColumn) => !!props.valueActions && !pending.value && !props.stale && (!props.valueActions.columns || props.valueActions.columns.includes(c.name))
const valueTakes = (v: unknown) => !props.valueActions?.takes || props.valueActions.takes(v)
/** What a shape asks, done: the keys go on from the table, where nothing had the focus before it. */
function fromShape(ask: () => void) {
  ask()
  void nextTick(() => { if (document.activeElement === document.body) cellEl(active.value)?.focus({ preventScroll: true }) })
}
/** The end of a bar: a round figure, with no decimals added to it (a date's is its own, see dateEnds). */
function shapeEnd(v: SketchEnd, c: GridColumn): string {
  return typeof v === 'number' ? v.toLocaleString(locale.value, { maximumFractionDigits: 12, useGrouping: groupsThousands(c.name) }) : v
}
function shapeKeeps(c: GridColumn, r: SketchRange, a: number, b: number): number {
  const whole = wholeShapes.value.get(c.name)
  return whole?.kind === 'bars' ? barRows(whole, a, b) : rangeRows(rowsAsCome.value, c.name, r)
}
const shapeBasis = computed(() => {
  const n = rowsAsCome.value.length
  if (!partial.value) return t('gridSketch.whole', { n: fmtCount(n) }, n)
  return props.count?.state === 'done' && !props.count.over
    ? t('gridSketch.firstOf', { n: fmtCount(n), total: fmtCount(props.count.rows) }) : t('gridSketch.first', { n: fmtCount(n) })
})
</script>

<template>
  <div
    class="datagrid"
    :class="{ 'dg-stale': stale && !!result && !pending, 'dg-stale-head': staleHead, 'dg-profiled': profiling, 'dg-kbd': kbd, 'dg-ordering': ordering && !!result, 'dg-soft': soft, 'dg-sketched': sketched, 'dg-low': sketchLow }"
    tabindex="-1"
    role="region"
    :aria-label="label ?? $t('dataGrid.regionLabel')"
    :aria-busy="stale || loading || ordering ? 'true' : undefined"
  >
    <div v-if="loading && !result && !pending" class="dg-skeleton">
      <!-- the summary's line only where the grid says its own: the surfaces with a tab bar
           say it there, and the table must not jump up by a line when it arrives -->
      <div v-if="summary === undefined" class="pad"><span class="sk" style="width: 150px" /></div>
      <table class="data">
        <thead>
          <tr>
            <th v-for="c in skCols" :key="c">
              <span class="sk" :style="{ width: skW(0, c), height: '11px' }" /><br />
              <span class="sk" :style="{ width: '34px', height: '8px' }" />
            </th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="r in 8" :key="r">
            <td v-for="c in skCols" :key="c"><span class="sk" :style="{ width: skW(r, c) }" /></td>
          </tr>
        </tbody>
      </table>
    </div>
    <div v-else-if="error && !pending" class="dg-state dg-error" role="alert">
      <CircleAlert :size="16" class="dg-state-icon" aria-hidden="true" />
      <span>{{ error }}</span>
    </div>
    <div v-else-if="note && !result && !pending" class="dg-state dg-note-state muted">
      <span>{{ note }}</span>
      <slot name="action" />
    </div>
    <div v-else-if="!result && !pending" class="dg-state dg-empty muted">
      <MousePointerClick :size="16" class="dg-state-icon" aria-hidden="true" />
      <span>{{ empty ?? $t('dataGrid.selectNode') }}</span>
    </div>
    <template v-else>
      <div v-if="note" class="pad dg-note">{{ note }}</div>
      <div v-if="ownSummary" :id="ownSummaryId" class="dg-summary">{{ ownSummary }}<template v-if="refusedSaid"> · {{ $t('gridSort.partialShort') }}</template>
        <button
          v-if="canSketch" type="button" class="dg-shapes" :aria-pressed="sketchAsked"
          :title="`${$t(sketchAsked ? 'gridSketch.hide' : 'gridSketch.show')} (p)`" @click="toggleSketch()"
        ><ChartColumn :size="13" aria-hidden="true" /> {{ $t('gridSketch.button') }}</button></div>
      <div ref="frameEl" class="dg-frame" :class="{ 'dg-sx': scrolledX, 'dg-arrange': arrange }">
        <div
          ref="scroller"
          class="dg-scroll"
          :aria-live="sortable ? 'off' : undefined"
          @scroll.passive="onScroll"
          @copy="onCopy"
          @mouseover="onOver"
          @mouseleave="bandTo(-1)"
          @wheel.passive="stopGlide()"
          @keydown="onGridKey"
          @focusin="onGridFocus"
          @focusout="within = false"
          @click="onGridClick"
          @pointerdown="onPress"
          @dragover="onFieldOver"
          @dragleave="onFieldLeave"
          @drop="onFieldDrop"
        >
          <div class="dg-sheet" :style="{ width: `${tableWidth}px` }">
          <span ref="bandEl" class="dg-band" aria-hidden="true" />
          <span class="dg-rail" aria-hidden="true"><span ref="lineEl" class="dg-line" :style="{ top: `${headH - 2}px` }" />
            <!-- of which rows the shapes are: always there with them, whatever is scrolled -->
            <span v-if="sketched && !pending" class="dg-basis" :class="{ partial, rising, off: !sketchAsked }" :style="{ left: `${rnWidth + 9}px`, marginTop: `${headH - 20}px`, maxWidth: `${viewW - rnWidth - 24}px` }">{{ shapeBasis }}</span></span>
          <table
            class="data dg-table"
            role="grid"
            :style="{ width: `${tableWidth}px` }"
            :aria-label="label ?? $t('dataGrid.regionLabel')"
            :aria-rowcount="rowCountAria"
            :aria-colcount="cols.length + 1"
            :aria-describedby="describedBy"
          >
            <colgroup>
              <col :style="{ width: `${rnWidth}px` }" />
              <col v-for="s in slots" :key="s.key" :style="{ width: `${s.width}px` }" :class="{ 'dg-by': sortable && s.j >= 0 && sorted?.column === cols[s.j].name }" />
            </colgroup>
            <thead>
              <tr role="row" aria-rowindex="1">
                <th ref="cornerEl" class="rn" role="columnheader" aria-colindex="1"><span class="sr-only">{{ $t('dataGrid.rowNumber') }}</span>
                  <!-- the pointer's way to a column by its name (the keyboard has «/», from any cell) -->
                  <button
                    v-if="canSeek"
                    type="button"
                    class="dg-seek"
                    tabindex="-1"
                    aria-haspopup="dialog"
                    :aria-expanded="finderOpen"
                    :aria-label="$t('gridFind.open')"
                    :aria-keyshortcuts="within ? '/' : undefined"
                    :title="`${$t('gridFind.open')} (/)`"
                    @click="finderOpen ? (finderOpen = false) : openFinder($event.detail === 0)"
                  ><Search :size="13" aria-hidden="true" /></button>
                </th>
                <template v-for="({ key, j, c }, k) in heads" :key="key">
                <th v-if="!c" class="dg-gap" aria-hidden="true" />
                <th
                  v-else
                  role="columnheader"
                  :aria-colindex="j + 2"
                  :data-c="j"
                  :class="{ num: isNum(c.dtype), marked: !!markOf(c.name), 'dg-lift': arrange && draggedField?.from === 'table' && draggedField.name === c.name, 'dg-can': canOrder(c) }"
                  :aria-sort="sortWay(c)"
                  :title="headTitle(c)"
                  @click="onHeadCell($event, j)"
                >
                  <div class="hn"><button
                    type="button"
                    class="cn"
                    :class="{ 'dg-act': active.r < 0 && active.c === j }"
                    :tabindex="headTab(j)"
                    :aria-describedby="hintId"
                    :aria-haspopup="profiling ? 'dialog' : undefined"
                    :aria-expanded="profiling ? popOpen && popCol === j : undefined"
                    :draggable="arrange && !pending ? 'true' : undefined"
                    @dragstart="onHeadDragStart($event, j)"
                    @dragend="onHeadDragEnd"
                    @click="onHeadClick(j)"
                    @focus="active = { r: -1, c: j }"
                  >
                    <span class="cn-text">{{ c.name }}</span>
                    <Check v-if="copied === c.name" :size="11" class="cn-done" aria-hidden="true" />
                  </button>
                  <!-- the pointer's way of ordering, in the place the copy's tick takes for a moment (the keyboard has s) -->
                  <button
                    v-if="canOrder(c) && copied !== c.name"
                    type="button"
                    class="so"
                    :class="{ on: sorted?.column === c.name, desc: sorted?.column === c.name && sorted.desc, off: orderRefused }"
                    tabindex="-1"
                    :aria-label="sortTitle(c)"
                    :aria-disabled="orderRefused || undefined"
                    :title="sortTitle(c)"
                  ><ArrowUp :size="12" :stroke-width="2.4" aria-hidden="true" /></button></div>
                  <!-- the pointer's way of removing a column (the keyboard has Del, a touch the profile's button) -->
                  <button
                    v-if="arrange && !pending"
                    type="button"
                    class="cx"
                    tabindex="-1"
                    :aria-label="$t('dataGrid.removeColumn', { name: c.name })"
                    :title="$t('dataGrid.removeColumn', { name: c.name })"
                    @click.stop="removeColumn(j)"
                  ><X :size="12" aria-hidden="true" /></button>
                  <!-- the type, the step's mark, and the share of nulls when there is room for it
                       (a part that does not fit goes to a second line, which is not shown) -->
                  <span class="ct"><span class="ct-type">{{ shortDtype(c.dtype) }}</span><span v-if="markOf(c.name)" class="mk">· {{ markLabel(markOf(c.name)!) }}</span><span
                    v-if="profiling && nullBar(c.name) === 'on'"
                    class="ct-null"
                    aria-hidden="true"
                  >· {{ shareText(stats(c.name)!.nulls, stats(c.name)!.of, locale) }} ∅</span></span>
                  <template v-if="profiling">
                    <span class="nb" :class="nullBar(c.name)" aria-hidden="true"><span
                      v-if="nullBar(c.name) === 'on'"
                      class="nb-fill"
                      :style="{ width: nullBarWidth(stats(c.name)!.nulls, stats(c.name)!.of) }"
                    /></span>
                    <!-- said once, with the column, and only when there are nulls -->
                    <span v-if="nullBar(c.name) === 'on'" class="sr-only">, {{ nullsLine(stats(c.name)!) }}</span>
                  </template>
                  <div v-if="sketched" class="dg-room">
                    <ColumnSketch
                      v-if="widths[j]"
                      :col="c" :sketch="shapeOf(c)" :width="shapeWidth(j)" :num="isNum(c.dtype)" :partial="shapePartial(c)" :low="sketchLow" :rise="rising ? k : null"
                      :picks="shapePicks(c)" :ranges="shapePicks(c) && !!valueActions?.range" :waiting="stale"
                      :end-text="shapeEnd" :value-text="shown" :takes="valueTakes" :keeps="shapeKeeps"
                      @range="(r) => fromShape(() => valueActions?.range?.(c.name, r))" @pick="(v) => fromShape(() => valueActions?.filter(c.name, v, false))"
                    />
                  </div>
                </th>
                </template>
              </tr>
            </thead>
            <tbody>
              <tr v-if="padTop" class="spacer" aria-hidden="true"><td :colspan="slots.length + 1" :style="{ height: `${padTop}px` }" /></tr>
              <!-- a row is drawn again only when something of it has changed -->
              <tr
                v-for="i in shownRows"
                :key="i"
                v-memo="[cellMemo, slots, active.r === i ? active.c : -1, copiedCell.startsWith(`${i}:`) ? copiedCell : '']"
                role="row"
                :aria-rowindex="i + 2"
                :class="{ even: i % 2 === 1 }"
              >
                <td class="rn" role="rowheader" aria-colindex="1">{{ i + 1 }}</td>
                <td v-for="s in slots" :key="s.key" v-bind="cellAttrs(i, s)"><span v-if="s.j >= 0 && cellOf(i, s.j).wait" class="sk" :style="{ width: skW(i, s.j) }" /><template v-else-if="s.j >= 0">{{ cellOf(i, s.j).text }}</template></td>
              </tr>
              <tr v-if="padBottom" class="spacer" aria-hidden="true"><td :colspan="slots.length + 1" :style="{ height: `${padBottom}px` }" /></tr>
              <!-- the rows of what is being computed, under its header -->
              <template v-if="pending">
                <tr v-for="r in 8" :key="`sk${r}`" class="dg-skrow" aria-hidden="true">
                  <td class="rn" />
                  <td v-for="{ key, j, c } in heads" :key="key" :class="{ num: c && isNum(c.dtype) }"><span v-if="c" class="sk" :style="{ width: skW(r, j) }" /></td>
                </tr>
              </template>
            </tbody>
          </table>
          </div>
          <p v-if="!rows.length && !pending" class="dg-norows muted">{{ noRows ?? $t('dataGrid.noRows') }}</p>
        </div>
        <!-- the engine is at work: the rows here are of the order, or of the filters, before -->
        <span v-if="(ordering || (soft && stale && !pending)) && result" class="dg-run" :style="{ top: `${headH - 1}px` }" aria-hidden="true"><span /></span>
        <!-- where a dragged field would land: a line between two names, the table's height -->
        <span v-if="dropAt" class="dg-insert" :style="{ transform: `translateX(${dropAt.x - 1}px)` }" aria-hidden="true" />
        <span :id="hintId" class="sr-only">{{ profiling ? $t('dataGrid.keysHintProfile') : $t('dataGrid.keysHint') }}<template v-if="sortable && !orderRefused"> {{ $t('gridSort.hint') }}</template><template v-if="canSeek"> {{ $t('gridFind.hint') }}</template><template v-if="canSketch"> {{ $t('gridSketch.hint') }}</template><template v-if="arrange"> {{ $t('dataGrid.keysHintArrange') }}</template></span>
        <span v-if="sortable" class="sr-only" role="status" aria-live="polite">{{ orderSaid }}</span>
      </div>
    </template>

    <ColumnFinder
      v-model:open="finderOpen" :columns="cols" :by-key="finderByKey" :place="finderStyle" :opener="cornerEl"
      @show="seekShow" @go="seekGo" @cancel="seekCancel"
    />
    <Teleport to="body">
      <div
        v-if="popOpen && popColumn"
        ref="popEl"
        class="dg-pop"
        role="dialog"
        tabindex="-1"
        :aria-labelledby="`${uid}-pop-t`"
        :aria-describedby="`${uid}-pop-d`"
        :style="popStyle"
        @keydown="onPopKey"
      >
        <div class="dg-pop-head">
          <p :id="`${uid}-pop-t`" class="dg-pop-name">{{ popColumn.name }}</p>
          <span class="dg-pop-type">{{ shortDtype(popColumn.dtype) }}</span>
          <span v-if="canOrder(popColumn) && !orderRefused" class="dg-pop-order">
            <button
              v-for="desc in [false, true]" :key="String(desc)" type="button" class="dg-pop-act"
              :aria-pressed="sorted?.column === popColumn.name && sorted.desc === desc"
              :aria-label="$t(desc ? 'gridSort.desc' : 'gridSort.asc', { name: popColumn.name })"
              :title="$t(desc ? 'gridSort.desc' : 'gridSort.asc', { name: popColumn.name })"
              @click="orderFromPop(desc)"
            ><ArrowUp :size="13" :style="desc ? { transform: 'rotate(180deg)' } : undefined" aria-hidden="true" /></button>
          </span>
        </div>
        <span class="sr-only" aria-live="polite">{{ popSaid }}</span>
        <div :id="`${uid}-pop-d`">
          <!-- which rows the figures are of: once, at the top -->
          <p v-if="popStats && popBasis" class="dg-pop-basis">{{ popBasis }}</p>
          <dl v-if="popStats" class="dg-pop-stats">
            <div v-if="popStats.distinct != null">
              <dt>{{ $t('dataGrid.profileDistinct') }}</dt>
              <dd>{{ distinctText }}</dd>
            </div>
            <template v-if="'min' in popStats && popStats.min != null">
              <div>
                <dt>{{ $t('dataGrid.profileMin') }}</dt>
                <dd><span class="dg-pop-v">{{ shown(popStats.min, popColumn) }}</span><span v-if="exact(popStats, 'min')" class="dg-pop-all">{{ $t('dataGrid.profileAllRowsTag') }}</span></dd>
              </div>
              <div>
                <dt>{{ $t('dataGrid.profileMax') }}</dt>
                <dd><span class="dg-pop-v">{{ shown(popStats.max, popColumn) }}</span><span v-if="exact(popStats, 'max')" class="dg-pop-all">{{ $t('dataGrid.profileAllRowsTag') }}</span></dd>
              </div>
            </template>
            <div v-if="popStats.min_len != null">
              <dt>{{ $t('dataGrid.profileLength') }}</dt>
              <dd>{{ popStats.min_len === popStats.max_len
                ? $t('dataGrid.profileLengthOne', { n: fmtCount(popStats.min_len!) }, popStats.min_len!)
                : $t('dataGrid.profileLengthRange', { min: fmtCount(popStats.min_len!), max: fmtCount(popStats.max_len ?? 0) }) }}</dd>
            </div>
          </dl>
          <p v-if="popKind === 'key'" class="dg-pop-key">{{ popSampled ? $t('dataGrid.profileKeySample') : $t('dataGrid.profileKey') }}</p>
        </div>
        <template v-if="popStats">
          <!-- a number's spread: 20 bars between its min and max -->
          <figure v-if="popHist" class="dg-hist" role="img" :aria-label="histLabel">
            <div class="dg-hist-bars">
              <span v-for="(h, k) in histBars" :key="k" class="dg-hist-bar" :title="histTitle(k)"><span :style="{ height: `${h}%` }" /></span>
            </div>
            <div class="dg-hist-axis" aria-hidden="true">
              <span>{{ shown(popHist.lo, popColumn) }}</span><span>{{ shown(popHist.hi, popColumn) }}</span>
            </div>
          </figure>
          <p v-else-if="popDetail?.kind === 'histogram' && popDetail.state === 'loading'" class="dg-pop-wait">{{ $t('dataGrid.profileHistLoading') }}</p>
          <p v-else-if="popDetail?.kind === 'histogram' && popDetail.state === 'failed'" class="dg-pop-wait">
            {{ $t('dataGrid.profileDetailFailed') }}
            <button type="button" class="dg-pop-link" @click="loadDetail">{{ $t('dataGrid.tryAgain') }}</button>
          </p>
          <!-- the most frequent values, a bar of their share, and what to do with one -->
          <template v-if="popKind === 'top'">
            <p class="dg-pop-sub">{{ $t('dataGrid.profileTop') }}</p>
            <p v-if="!popDetail || popDetail.state === 'loading'" class="dg-pop-wait">{{ $t('dataGrid.profileTopLoading') }}</p>
            <p v-else-if="popDetail.state === 'failed'" class="dg-pop-wait">
              {{ $t('dataGrid.profileDetailFailed') }}
              <button type="button" class="dg-pop-link" @click="loadDetail">{{ $t('dataGrid.tryAgain') }}</button>
            </p>
            <p v-else-if="!popTop?.values.length" class="dg-pop-wait">{{ $t('dataGrid.profileTopNone') }}</p>
          </template>
          <ul v-if="(popTop?.values.length && popKind === 'top') || popStats.nulls > 0" class="dg-pop-top">
            <template v-if="popKind === 'top'">
              <li v-for="(v, k) in popTop?.values ?? []" :key="k" :style="{ '--share': barOf(v.count, sampleRows) }">
                <span class="dg-pop-v">{{ shown(v.value, popColumn) }}</span>
                <span class="dg-pop-n" :title="fmtCount(v.count)">{{ pctOf(v.count, sampleRows) }}</span>
                <span v-if="popActs && valueTakes(v.value)" class="dg-pop-acts">
                  <button type="button" class="dg-pop-act" :aria-label="$t('dataGrid.profileKeepValue', { v: shown(v.value, popColumn) })" :title="$t('dataGrid.profileKeepTitle')" @click="act('keep', v.value)"><Filter :size="12" aria-hidden="true" /></button>
                  <button type="button" class="dg-pop-act" :aria-label="$t('dataGrid.profileExcludeValue', { v: shown(v.value, popColumn) })" :title="$t('dataGrid.profileExcludeTitle')" @click="act('exclude', v.value)"><Ban :size="12" aria-hidden="true" /></button>
                </span>
              </li>
            </template>
            <!-- the nulls, among the values when there are some -->
            <li v-if="popStats.nulls > 0" class="dg-pop-nulls" :style="{ '--share': barOf(popStats.nulls, popStats.of) }">
              <span class="dg-pop-v"><span aria-hidden="true">∅</span><span class="sr-only">{{ $t('dataGrid.profileNulls') }}</span><span v-if="exact(popStats, 'nulls')" class="dg-pop-all">{{ $t('dataGrid.profileAllRowsTag') }}</span></span>
              <span class="dg-pop-n" :title="fmtCount(popStats.nulls)">{{ pctOf(popStats.nulls, popStats.of) }}</span>
              <span v-if="popActs" class="dg-pop-acts">
                <template v-if="popActs.fillNulls">
                  <button type="button" class="dg-pop-act dg-pop-fill" :title="$t('dataGrid.profileFillTitle')" @click="act('fill')"><PaintBucket :size="12" aria-hidden="true" /> {{ $t('dataGrid.profileFill') }}</button>
                </template>
                <template v-else>
                  <button type="button" class="dg-pop-act" :aria-label="$t('dataGrid.profileKeepNulls')" :title="$t('dataGrid.profileKeepTitle')" @click="act('keep', null)"><Filter :size="12" aria-hidden="true" /></button>
                  <button type="button" class="dg-pop-act" :aria-label="$t('dataGrid.profileExcludeNulls')" :title="$t('dataGrid.profileExcludeTitle')" @click="act('exclude', null)"><Ban :size="12" aria-hidden="true" /></button>
                </template>
              </span>
            </li>
          </ul>
          <p v-if="profile?.partial && profileState === 'loading'" class="dg-pop-wait">{{ $t('dataGrid.profileLoading') }}</p>
          <p v-else-if="profile?.partial && profileState === 'failed'" class="dg-pop-wait">
            {{ profileError || $t('dataGrid.profileFailedWhy') }}
            <button v-if="profileRetry" type="button" class="dg-pop-link" @click="profileRetry">{{ $t('dataGrid.tryAgain') }}</button>
          </p>
        </template>
        <p v-else-if="profileState === 'loading' || profileState === 'none'" class="dg-pop-wait">{{ $t('dataGrid.profileLoading') }}</p>
        <p v-else class="dg-pop-wait">
          {{ profileError || (profile ? $t('dataGrid.profileNoColumn') : $t('dataGrid.profileFailedWhy')) }}
          <button v-if="profileRetry && !profile" type="button" class="dg-pop-link" @click="profileRetry">{{ $t('dataGrid.tryAgain') }}</button>
        </p>
        <div class="dg-pop-actions">
          <template v-if="arrange">
            <button type="button" class="mini dg-pop-icon" :disabled="popCol <= 0" :aria-label="$t('dataGrid.moveLeft')" :title="$t('dataGrid.moveLeft')" @click="shiftFromPop(-1)"><ArrowLeft :size="12" aria-hidden="true" /></button>
            <button type="button" class="mini dg-pop-icon" :disabled="popCol >= cols.length - 1" :aria-label="$t('dataGrid.moveRight')" :title="$t('dataGrid.moveRight')" @click="shiftFromPop(1)"><ArrowRight :size="12" aria-hidden="true" /></button>
            <button type="button" class="mini" @click="removeColumn(popCol)"><X :size="12" aria-hidden="true" /> {{ $t('dataGrid.removeFromTable') }}</button>
            <span class="dg-pop-gap" />
          </template>
          <button type="button" class="mini" @click="copyName(popColumn.name)">
            <CopyMark :done="copied === popColumn.name" :size="12" />
            {{ copied === popColumn.name ? $t('dataGrid.copiedName') : $t('dataGrid.copyName') }}
          </button>
        </div>
      </div>
    </Teleport>
  </div>
</template>

<style scoped>
.datagrid { height: 100%; min-height: 0; display: flex; flex-direction: column; --dg-bg: var(--panel); }
/* focused from outside (back to the preview after «Compute again»): a ring on the region */
.datagrid:focus { outline: none; }
.datagrid:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; border-radius: var(--radius-small); }
.datagrid .dg-table { --dg-sans: "IBM Plex Sans", system-ui, -apple-system, "Segoe UI", Roboto, sans-serif; }
.dg-skeleton { overflow: hidden; }
.pad { padding: 8px; }
.dg-note { color: var(--muted); padding-bottom: 0; }
.dg-summary { font-variant-numeric: tabular-nums; font-size: 12px; padding: 7px 9px; color: var(--muted); flex: none; }
.dg-frame { position: relative; flex: 1; min-height: 0; display: flex; flex-direction: column; }
.dg-scroll { flex: 1; min-height: 0; overflow: auto; border-radius: var(--radius-small); }
/* the rows of what is being replaced: still there, plainly not the answer. The header keeps
   its contrast when it names the columns being computed, and dims with the rows when it
   cannot */
.dg-table tbody, .dg-table thead th > * { transition: opacity var(--dur-2) ease-out; }
.dg-stale .dg-table tbody { opacity: 0.42; }
.dg-stale-head .dg-table thead th > *, .dg-stale:not(.dg-soft) .dg-table .dg-room { opacity: 0.42; }
.dg-soft.dg-stale .dg-table tbody { opacity: 0.65; transition-delay: 0.2s; }
.dg-soft.dg-stale-head .dg-table thead th > * { opacity: 1; }
@media (prefers-reduced-motion: reduce) { .dg-table tbody, .dg-table thead th > * { transition: none; } .dg-soft.dg-stale .dg-table tbody { transition: opacity 0s linear 0.2s; } }

.dg-table { table-layout: fixed; }
/* the table and, behind it, the band of the column under the pointer: a pixel wide, stretched */
.dg-sheet { position: relative; isolation: isolate; }
.dg-band, .dg-line {
  position: absolute; left: 0; width: 1px; transform-origin: 0 0; opacity: 0; pointer-events: none;
  transition: transform 90ms var(--ease-out), opacity var(--dur-tint) ease-out;
}
.dg-band { top: 0; bottom: 0; z-index: -1; background: var(--row-hover); }
.dg-band[data-on] { opacity: 1; }
.dg-band[data-found] { background: var(--tint-accent); }
/* and a line under its name, on the header's own rule */
.dg-rail { position: sticky; display: flow-root; top: 0; height: 0; z-index: 3; }
.dg-line { height: 2px; background: var(--accent); }
.dg-line[data-on] { opacity: 0.45; }
.dg-line[data-found] { opacity: 1; }
/* the columns out of view: one cell as wide as they are, with nothing in it */
.dg-table .dg-gap { padding: 0; }
.dg-table td.dg-gap { user-select: none; }
.data th.num, .data td.num { text-align: right; }
/* one line height for every row: a ∅ drawn from a fallback font made its row 3px taller */
.dg-table td { white-space: nowrap; line-height: 15px; }
/* the zebra by the row's own index: drawn rows change as it scrolls, their parity must not */
.dg-table tbody tr:nth-child(n) { background: transparent; }
.dg-table tbody tr.even:nth-child(n) { background: var(--row-even); }
.dg-table tbody tr[aria-rowindex]:nth-child(n):hover { background: var(--row-hover); }
.dg-table tr.spacer td { padding: 0; border: 0; }
/* rows on their way to another place (composables/orderSlide.ts) are opaque */
.dg-scroll[data-moving] .dg-table tbody tr[aria-rowindex]:nth-child(n) { background-color: var(--dg-bg); }
/* the active cell, from the keyboard: its ring drawn from the grid's own state, since
   Chromium gives no :focus-visible after Ctrl+Home or Ctrl+End */
.dg-table td[data-c]:focus { outline: none; }
.dg-table td[data-c]:focus-visible,
.dg-kbd .dg-scroll:focus-within .dg-table td.dg-act { outline: 2px solid var(--accent); outline-offset: -2px; }
.dg-table td.dg-copied { background-image: linear-gradient(var(--tint-accent), var(--tint-accent)); }

/* the row numbers: pinned on the left while the columns scroll, ruled on their right like the
   header (an inset shadow: border-collapse drops a sticky cell's borders), and casting a
   shadow on the columns once they scroll under them */
.dg-table .rn {
  position: sticky; left: 0; z-index: 1;
  background: var(--dg-bg);
  color: var(--muted); font-size: 11px; text-align: right; padding-left: 6px; padding-right: 8px;
  font-variant-numeric: tabular-nums;
  box-shadow: inset -1px 0 0 var(--border);
  transition: box-shadow var(--dur-2) ease-out;
  overflow: visible; /* a cell clips: the cover below must reach past its padding box */
}
/* border-collapse paints a cell's background from the middle of its borders, and the
   collapsed left border stays where the cell was before it stuck: the first pixel of the
   pinned cell let the scrolled cells through. Covered from the box's edge inwards */
.dg-table .rn::before {
  content: ''; position: absolute; top: -1px; bottom: -1px; left: -1px; width: 3px;
  background: inherit; pointer-events: none;
}
.dg-sx .dg-table .rn { box-shadow: inset -1px 0 0 var(--border), var(--shadow-pin); }
.dg-table tbody tr.even td.rn { background-image: linear-gradient(var(--row-even), var(--row-even)); }
.dg-table tbody tr:hover td.rn { background-image: linear-gradient(var(--row-hover), var(--row-hover)); }
.dg-table thead th { z-index: 2; }
.dg-table thead th.rn { z-index: 4; background: var(--panel-2); box-shadow: inset 0 -1px 0 var(--border), inset -1px 0 0 var(--border); }
.dg-sx .dg-table thead th.rn { box-shadow: inset 0 -1px 0 var(--border), inset -1px 0 0 var(--border), var(--shadow-pin); }
/* the lens over the row numbers */
.dg-table thead th.rn { padding: 11px 0 0; vertical-align: top; text-align: center; } /* on the line of the names, however tall the header */
.dg-seek {
  display: inline-flex; align-items: center; justify-content: center; width: 24px; height: 24px; margin: 0; padding: 0;
  border: 0; border-radius: var(--radius-small); background: none; box-shadow: none; color: var(--muted); cursor: pointer;
}
.dg-seek:hover, .dg-seek[aria-expanded="true"] { color: var(--accent-hi, var(--accent)); background: var(--tint-accent); box-shadow: none; }
@media (prefers-reduced-motion: reduce) { .dg-table .rn { transition: none; } .dg-band, .dg-line { transition: opacity var(--dur-tint) ease-out; } }

/* the header: the name (a button: the profile, or a copy of the name) over the short type,
   the step's mark and the share of nulls */
.dg-table th { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.dg-table th .cn {
  display: flex; align-items: center; gap: 4px; max-width: 100%;
  margin: 0; padding: 0; border: 0; background: none; box-shadow: none;
  font: inherit; color: inherit; text-align: inherit; cursor: copy;
}
.dg-profiled .dg-table th .cn { cursor: pointer; }
.dg-table th.num .cn { margin-left: auto; justify-content: flex-end; }
.dg-table th .cn:hover, .dg-table th .cn[aria-expanded="true"] { color: var(--accent-hi, var(--accent)); background: none; box-shadow: none; }
.dg-table th .cn:focus-visible,
.dg-kbd .dg-scroll:focus-within .dg-table th .cn.dg-act:focus { outline: 2px solid var(--accent); outline-offset: 2px; border-radius: 3px; }
.cn-text { overflow: hidden; text-overflow: ellipsis; }
/* the name and, beside it, the arrow that orders the rows: under the pointer it shows what a
   press would do, in the accent it says what was done; a number's is before its name, which
   stays over the figures */
.dg-table th .hn { display: flex; align-items: center; gap: 2px; min-width: 0; }
.dg-table th.num .hn { flex-direction: row-reverse; }
.dg-table th .hn .cn { flex: 0 1 auto; min-width: 0; margin-left: 0; }
.dg-table th.dg-can { cursor: pointer; }
.dg-table th .so {
  flex: none; display: inline-flex; align-items: center; justify-content: center; width: 13px; height: 16px; margin: 0; padding: 0;
  border: 0; border-radius: 3px; background: none; box-shadow: none; color: var(--muted); cursor: pointer;
  opacity: 0; transform: translateY(3px);
  transition: opacity var(--dur-1) ease-out, transform var(--dur-2) var(--ease-out), color var(--dur-2) ease-out;
}
.dg-table th.num .so { justify-content: flex-start; }
.dg-table th .so svg { transition: transform var(--dur-2) var(--ease-out); }
.dg-table th .so.desc svg { transform: rotate(180deg); }
.dg-table th .so.on, .dg-table th .so.on:hover { opacity: 1; transform: none; color: var(--accent-hi, var(--accent)); background: none; box-shadow: none; }
.dg-table th .so:active { transform: none; }
.dg-table th .so.off { cursor: not-allowed; }
.dg-table col.dg-by { background: color-mix(in srgb, var(--accent) 5%, transparent); }
@media (hover: hover) and (pointer: fine) {
  .dg-table th.dg-can:hover .so { opacity: 0.6; transform: none; }
  .dg-table th.dg-can[data-aim]:hover .so:not(.off) { opacity: 1; color: var(--accent-hi, var(--accent)); }
  .dg-table th.dg-can .so:hover { background: none; box-shadow: none; }
  .dg-table th.dg-can:hover .so.off { opacity: 0.35; }
}
@media (hover: none) { .dg-table th .so { opacity: 0.5; transform: none; } .dg-table th .so.off { opacity: 0.25; } }
.dg-kbd .dg-table th .so, .dg-kbd .dg-table th .so svg { transition: none; }
/* the engine puts every row in order: the ones on screen are of the order before, and stay
   readable; a quick answer (two tenths of a second) shows nothing of this */
.dg-ordering .dg-table tbody { opacity: 0.7; transition-delay: 0.2s; }
.dg-run { position: absolute; left: 0; right: 0; height: 2px; z-index: 4; overflow: hidden; pointer-events: none; animation: dg-run-in var(--dur-2) ease-out 0.2s backwards; }
.dg-run > span { display: block; width: 32%; height: 100%; border-radius: 1px; background: linear-gradient(90deg, transparent, var(--accent), transparent); animation: dg-run 1.1s cubic-bezier(0.45, 0, 0.55, 1) infinite; }
@keyframes dg-run-in { from { opacity: 0; } }
@keyframes dg-run { from { transform: translateX(-100%); } to { transform: translateX(313%); } }
@media (prefers-reduced-motion: reduce) {
  .dg-table th .so, .dg-table th .so svg { transition: none; }
  .dg-run > span { width: 100%; animation: none; opacity: 0.6; }
}
/* columns arranged by hand: the name is grabbed and dragged (a click still opens its profile),
   the column being dragged dims in its place, the × removes it */
.dg-arrange .dg-table th .cn[draggable="true"] { cursor: grab; }
.dg-arrange .dg-table th .cn[draggable="true"]:active { cursor: grabbing; }
.dg-table th.dg-lift > * { opacity: 0.42; }
.dg-table th .cx {
  position: absolute; top: 3px; right: 3px; display: none; align-items: center; justify-content: center;
  width: 18px; height: 18px; margin: 0; padding: 0; border: 0; border-radius: 4px;
  background: var(--panel-2); box-shadow: -6px 0 6px -2px var(--panel-2); color: var(--muted); cursor: pointer;
}
.dg-table th .cx:hover { color: var(--danger); background: var(--panel-2); box-shadow: -6px 0 6px -2px var(--panel-2); }
.dg-table th .cx:active { transform: none; }
@media (hover: hover) and (pointer: fine) {
  .dg-table th:hover .cx { display: inline-flex; }
}
/* with the arrow the name is what a press is aimed at: the × goes on the line of the type */
.dg-table th.dg-can .cx { top: auto; bottom: 8px; }
.dg-sketched .dg-table th.dg-can .cx { bottom: 60px; } /* under it, the shapes */
.dg-low.dg-sketched .dg-table th.dg-can .cx { bottom: 46px; }
/* where a dragged field lands: a 2px line in the accent, between two names, down the table */
.dg-insert {
  position: absolute; top: 0; bottom: 0; left: 0; width: 2px; z-index: 4; pointer-events: none;
  background: var(--accent); border-radius: 1px;
  box-shadow: 0 0 0 2px color-mix(in srgb, var(--accent) 14%, transparent);
}
.dg-table td.dg-wait .sk { display: block; }
.dg-table td.dg-wait.num .sk { margin-left: auto; }
.cn-done { flex: none; color: var(--accent-2); }
.dg-table th .mk { font-family: var(--dg-sans, inherit); font-size: 10.5px; font-weight: 600; color: var(--accent-hi); }
/* the type's line: the type, the step's mark, the share of nulls; one line, a part with
   no room going to a second one that is not shown, never cut */
.dg-table th .ct { display: flex; flex-wrap: wrap; column-gap: 4px; height: 1.3em; overflow: hidden; }
.dg-table th.num .ct { justify-content: flex-end; }
.dg-table th .ct-type { flex: none; }
.dg-table th .ct-null { flex: none; color: var(--op-nulls-ink); }
/* the share of nulls: a hairline under the type, filled from the left in the null-handling
   colour (Fill nulls, Drop nulls); no line at all with no nulls; a grey track (its place
   kept, so the header does not grow) only while the profile is asked */
.dg-table th .nb {
  display: block; position: relative; height: 2px; margin-top: 4px; border-radius: 1px; overflow: hidden;
  background: color-mix(in srgb, var(--muted) 24%, transparent);
  visibility: hidden;
}
.dg-table th .nb.on, .dg-table th .nb.wait { visibility: visible; }
.dg-table th .nb-fill { display: block; height: 100%; background: var(--op-nulls-ink); }
.dg-table th .nb.wait::after {
  content: ''; position: absolute; inset: 0; transform: translateX(-100%);
  background: linear-gradient(90deg, transparent, var(--muted), transparent); opacity: 0.5;
  animation: sk-shimmer 1.1s infinite;
}
@media (prefers-reduced-motion: reduce) { .dg-table th .nb.wait::after { animation: none; display: none; } }

/* the columns' shapes (components/ui/ColumnSketch.vue): a row of the header under the names, and in
   its last line, still while the columns scroll, which rows they are of */
.dg-room { display: flow-root; height: 52px; }
.dg-low .dg-room { height: 38px; }
.dg-basis {
  position: sticky; display: block; width: max-content; height: 14px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
  font: 400 10.5px/14px "IBM Plex Sans", system-ui, sans-serif; color: var(--muted); font-variant-numeric: tabular-nums;
  background: var(--panel-2); transition: opacity 90ms ease-out;
}
.dg-basis.partial { color: var(--text); font-weight: 600; }
.dg-basis.off { opacity: 0; }
.dg-basis.rising { animation: dg-run-in 180ms ease-out 140ms backwards; }
.dg-summary { display: flex; align-items: center; gap: 0 4px; min-height: 32px; }
.dg-shapes {
  display: inline-flex; align-items: center; gap: 5px; height: 24px; margin: -4px 0 -4px auto; padding: 0 8px; flex: none;
  border: 1px solid transparent; border-radius: var(--radius-small); background: none; box-shadow: none; color: var(--muted); font-size: 12px;
}
.dg-shapes:hover { color: var(--text); background: var(--panel-2); border-color: var(--border); box-shadow: none; }
.dg-shapes[aria-pressed="true"] { color: var(--accent-hi, var(--accent)); background: var(--tint-accent); border-color: transparent; }

.dg-skrow td { border-color: transparent; }
.dg-skrow td.num .sk { margin-left: auto; display: block; }

.dg-norows { margin: 10px 12px; font-size: 12.5px; }

/* empty, note and error: said in the panel's place of the table, with an icon */
.dg-state { display: flex; align-items: flex-start; gap: 8px; margin: 12px; font-size: 12.5px; line-height: 1.5; }
.dg-state-icon { flex: none; margin-top: 2px; }
.dg-note-state { flex-wrap: wrap; align-items: center; gap: 8px 12px; }
.dg-error {
  padding: 10px 12px;
  border: 1px solid color-mix(in srgb, var(--danger) 45%, transparent);
  border-radius: var(--radius-control);
  background: var(--tint-danger);
  color: var(--danger-text);
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

/* a column's profile: a small panel under its header (teleported: the grid's box clips) */
.dg-pop {
  position: fixed; z-index: 2600; width: 300px; overflow: auto;
  padding: 10px 12px; background: var(--panel); border: 1px solid var(--border);
  border-radius: var(--radius); box-shadow: var(--shadow-2); font-size: 12px; color: var(--text);
  font-variant-numeric: tabular-nums;
}
.dg-pop:focus { outline: none; }
.dg-pop-head { display: flex; align-items: baseline; gap: 8px; min-width: 0; }
.dg-pop-name { margin: 0; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.dg-pop-order { flex: none; align-self: center; margin: -3px 0 -3px auto; display: inline-flex; gap: 2px; }
.dg-pop-order .dg-pop-act[aria-pressed="true"] { color: var(--accent-hi, var(--accent)); border-color: var(--accent); background: var(--tint-accent); }
.dg-pop-type { flex: none; font: 400 11px/1.3 ui-monospace, SFMono-Regular, Menlo, monospace; color: var(--muted); }
/* which rows: under the name, before any figure */
.dg-pop-basis { margin: 2px 0 8px; color: var(--muted); font-size: 11.5px; }
.dg-pop-stats { display: grid; gap: 3px; margin: 0; }
.dg-pop-stats > div { display: flex; justify-content: space-between; gap: 12px; min-width: 0; }
.dg-pop-stats dt { color: var(--muted); flex: none; }
.dg-pop-stats dd { margin: 0; min-width: 0; display: flex; justify-content: flex-end; align-items: baseline; gap: 6px; overflow: hidden; white-space: nowrap; }
.dg-pop-v { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
/* a figure of every row, beside one of the first rows: said small, never in colour */
.dg-pop-all { flex: none; color: var(--muted); font-size: 10.5px; }
.dg-pop-key { margin: 8px 0 0; color: var(--text); }
.dg-pop-sub { margin: 10px 0 3px; color: var(--muted); }
/* a value, its share in figures and as a bar under it, what to do with it */
.dg-pop-top { margin: 6px 0 0; padding: 0; list-style: none; display: grid; gap: 1px; }
.dg-pop-top li {
  position: relative; display: flex; align-items: center; gap: 8px; min-width: 0; min-height: 24px; padding: 0 0 3px;
}
.dg-pop-top li::after {
  content: ''; position: absolute; left: 0; bottom: 0; height: 2px; width: var(--share, 0%);
  border-radius: 1px; background: var(--accent-hi, var(--accent)); opacity: 0.75;
}
.dg-pop-top li.dg-pop-nulls::after { background: var(--op-nulls-ink); opacity: 1; }
.dg-pop-top .dg-pop-v { flex: 1; display: flex; align-items: baseline; gap: 6px; }
.dg-pop-n { flex: none; color: var(--muted); }
.dg-pop-acts { flex: none; display: inline-flex; gap: 2px; }
.dg-pop-act {
  display: inline-flex; align-items: center; justify-content: center; gap: 4px; min-width: 22px; height: 22px; padding: 0 4px;
  border: 1px solid transparent; border-radius: var(--radius-small); background: none; box-shadow: none; color: var(--muted); font-size: 11.5px;
}
.dg-pop-act:hover { color: var(--text); border-color: var(--border); background: var(--panel-2); box-shadow: none; }
.dg-pop-act:focus-visible { outline: 2px solid var(--accent); outline-offset: 0; }
.dg-pop-fill { padding: 0 6px; }
.dg-pop-wait { margin: 6px 0 0; color: var(--muted); }
.dg-pop-link {
  margin: 0 0 0 4px; padding: 0; border: 0; background: none; box-shadow: none; font: inherit; color: var(--accent-hi, var(--accent));
  text-decoration: underline; text-underline-offset: 3px; cursor: pointer;
}
.dg-pop-link:hover { background: none; box-shadow: none; color: var(--text); }
.dg-pop-link:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; border-radius: 3px; }
/* the histogram: bars from the floor, the min and max under them */
.dg-hist { margin: 10px 0 0; }
.dg-hist-bars { display: flex; align-items: flex-end; gap: 1px; height: 44px; border-bottom: 1px solid var(--border); }
.dg-hist-bar { flex: 1; height: 100%; display: flex; align-items: flex-end; }
.dg-hist-bar > span { display: block; width: 100%; border-radius: 1px 1px 0 0; background: var(--accent-hi, var(--accent)); opacity: 0.75; }
.dg-hist-bar:hover > span { opacity: 1; }
.dg-hist-axis { display: flex; justify-content: space-between; gap: 12px; margin-top: 3px; color: var(--muted); font-size: 11px; }
.dg-hist-axis span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.dg-pop-actions { display: flex; justify-content: flex-end; flex-wrap: wrap; gap: 4px; margin-top: 10px; }
.dg-pop-gap { flex: 1; }
.dg-pop-actions .dg-pop-icon { padding-left: 7px; padding-right: 7px; }
.dg-pop-actions .mini { display: inline-flex; align-items: center; gap: 5px; }
</style>
