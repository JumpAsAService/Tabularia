<script setup lang="ts">
// The canvas of a semantic model (docs/specs/semantic-models.md, «The designer»): the tables as cards
// with their columns, the joins as arrows from the table a join starts at to the dimension. A join is
// drawn by dragging a column onto a column of another table (or with a column's «Join to…» menu, for
// whoever does not drag); a datasource dragged from the catalog onto the canvas becomes the facts, then
// loose tables: on the canvas, out of the model, until a column is dragged between them and the model.
// The model is the truth and this draws it: every gesture is told to the page, which changes the model.
// Moving a card is a change of layout only (`layout`): it is no new question and clears no problem.
import { computed, nextTick, onBeforeUnmount, provide, ref, shallowReactive, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ConnectionMode, MarkerType, VueFlow, useVueFlow, type Connection, type ViewportTransform } from '@vue-flow/core'
import { Background } from '@vue-flow/background'
import { CircleHelp, Cuboid, Maximize, Minus, PanelLeft, PanelRight, Plus, Wand2, X } from 'lucide-vue-next'
import SmCanvasNode from '~/components/semantic/SmCanvasNode.vue'
import SmDropGhost from '~/components/semantic/SmDropGhost.vue'
import SmJoinThread from '~/components/semantic/SmJoinThread.vue'
import RowMenu, { type RowMenuItem } from '~/components/ui/RowMenu.vue'
import {
  NODE_W, QUICK_AGGREGATES, addColumnMeasure, attributesOfColumn, autoLayout, connectColumns, connectRefusal, edgeTable, freeSpot, joinEdges, joinTargets,
  nodeHeight, parseHandle, positionsFor, widthOf, type QuickAggregate,
} from '~/composables/semanticCanvas'
import { boxesInView, cardMoves, lastSight } from '~/composables/semanticCanvasMotion'
import { SM_CANVAS_VIEW, type SmNodeView } from '~/composables/semanticCanvasView'
import { firstRow, rowFrom, scrollToRow } from '~/composables/semanticThread'
import { readsOf, type SmReads } from '~/composables/semanticReads'
import {
  addAttribute, attributesOf, canvasTables, columnsOfTable, fitWidth, MAX_TABLES, tablesOf, isDateType, isLoose, measuresOf, positionsOf, problemCounts, setPosition, setPositions, setWidth, tableDatasource,
  warningText, type SmDatasource, type SmModel, type SmPoint, type SmSel,
} from '~/composables/semanticDesign'
import { buildFlow, lightEdge, runWave } from '~/composables/flowWave'
import { byHand, motionPress } from '~/composables/lastPress'
import { FIT_PADDING, useCardsOnTheirWay } from '~/composables/useCardsOnTheirWay'
import { useJoinThread } from '~/composables/useJoinThread'
import { LIGHT, useReadsLight } from '~/composables/useReadsLight'
import { datasourceDragOf, draggedDatasource, endDatasourceDrag } from '~/composables/semanticDrag'
import type { SemanticProblem, SemanticWarning } from '~/composables/useSemanticModels'

const props = defineProps<{
  model: SmModel
  datasources: SmDatasource[]
  problems: SemanticProblem[]
  /** the keys that repeat, by table alias */
  keyWarnings: Record<string, SemanticWarning[]>
  editable: boolean
  selection: SmSel
  /** datasources whose first ingestion is not over: their columns come later */
  loadingIds: number[]
  /** a narrow screen: the catalog and the panel are drawers, opened from here */
  narrow?: boolean
  /** the view the canvas was left with, when it is drawn again (the «Question» tab takes its place) */
  view?: ViewportTransform | null
}>()
const emit = defineEmits<{
  (e: 'edit', model: SmModel, structural: boolean, sel?: SmSel): void
  /** only where the cards are: no new question, no problem cleared */
  (e: 'layout', model: SmModel): void
  (e: 'select', sel: SmSel): void
  (e: 'drop-datasource', id: number, onto: string | null, at: SmPoint): void
  /** `toLoose`: the join goes and the table stays on the canvas, loose; else the table goes */
  (e: 'remove-table', alias: string, toLoose?: boolean): void
  (e: 'open-catalog'): void
  (e: 'open-panel'): void
  /** the view, as the canvas goes */
  (e: 'view', view: ViewportTransform): void
}>()
const { t } = useI18n()
const { confirmAction } = useConfirm()
const toast = useToast()

const FLOW_ID = 'sm-canvas'
const root = ref<HTMLElement | null>(null)
const flow = useVueFlow(FLOW_ID)
const {
  fitView, zoomIn, zoomOut, viewport, onNodeClick, onEdgeClick, onPaneClick, onNodeDragStop, onNodesChange, onConnect, getNodes, findNode, getSelectedNodes,
  getSelectedEdges, addSelectedNodes, removeSelectedNodes, removeSelectedEdges, onNodesInitialized, onNodeDragStart, setViewport, updateNodeInternals,
} = flow

// ── what each card says ──────────────────────────────────────────────────────

const counts = computed(() => problemCounts(props.problems))
const datasourceOf = (alias: string) => props.datasources.find((d) => d.id === tableDatasource(props.model, alias))
const colsOf = (alias: string) => columnsOfTable(props.model, props.datasources, alias)
const colNames = (alias: string) => colsOf(alias).map((c) => c.name)

/** The columns of a table the model names: its join keys, the keys of the joins from it, its attributes' columns. */
function namedColumns(alias: string): string[] {
  const out = new Set<string>()
  for (const t of tablesOf(props.model)) {
    for (const [a, b] of t.join?.on ?? []) {
      if (t.join?.from === alias) out.add(a)
      if (t.alias === alias) out.add(b)
    }
  }
  for (const a of attributesOf(props.model)) if (a.table === alias && a.column) out.add(a.column)
  return [...out]
}

// the tables drawn: a loose one is the editor's work in progress, not part of the model a reader reads
const drawn = () => canvasTables(props.model).filter((tb) => props.editable || !isLoose(props.model, tb.alias))

/** What the element chosen reads: its columns are lit, and the joins from their tables to the facts. */
const reads = computed(() => readsOf(props.model, props.selection))
/** What a card says of its table. Its problems, its warning, whether it is chosen and which of its columns are
 * read are asked one by one (`provide`, below): a choice or a check would have every card drawn again. */
const views = computed(() => {
  const out = new Map<string, SmNodeView>()
  const tables = drawn()
  for (let i = 0; i < tables.length; i++) {
    const tb = tables[i]
    const isFacts = props.model.facts?.alias === tb.alias
    const ds = datasourceOf(tb.alias)
    out.set(tb.alias, {
      alias: tb.alias,
      // who only reads the model does not read its tables: said so, not «not available»
      datasourceName: ds?.name ?? (props.editable ? '' : t('semanticDesigner.datasourceNotRead')),
      gone: !ds,
      loading: !!ds && ds.columns.length === 0 && props.loadingIds.includes(ds.id),
      isFacts,
      loose: isLoose(props.model, tb.alias),
      // a datasource the person does not read: the columns the model itself names (joins, attributes)
      columns: (ds?.columns ?? namedColumns(tb.alias).map((name) => ({ name, dtype: '' })))
        .map((c) => ({ name: c.name, dtype: c.dtype, used: attributesOfColumn(props.model, tb.alias, c.name), isDate: isDateType(c.dtype) })),
    })
  }
  return out
})
const problemsOf = (alias: string) => counts.value.get(props.model.facts?.alias === alias ? 'facts:'
  : `tables:${(props.model.tables ?? []).findIndex((x: { alias: string }) => x.alias === alias)}`) ?? 0

// ── the drawing ──────────────────────────────────────────────────────────────

// what a card shows: for a reader, the columns the model names of a datasource it does not read
const shownColumns = (alias: string) => (views.value.get(alias)?.columns ?? []).map((c) => c.name)
// a card of many columns scrolls: the first row in sight of each that has been scrolled
const scrolls = shallowReactive(new Map<string, number>())
/** Its columns are elsewhere on the canvas now: Vue Flow, which reads where the handles are when a card is
 * drawn, is told to read them again, or a thread ends on the column that was there before. */
function scrolled(alias: string, top: number) {
  const first = firstRow(top)
  if (first) scrolls.set(alias, first)
  else scrolls.delete(alias)
  updateNodeInternals([alias])
  thread.rowsMoved()
  light.dim()
}
/** Its columns in sight: a thread to one that is not ends at the card's head. */
const columnsInSight = (alias: string) => shownColumns(alias).filter((_, i, all) => rowFrom(i, all.length, scrolls.get(alias) ?? 0))
/** The card scrolled to a column of its own; done once it is there. */
function showRow(table: string, column: string, smooth: boolean): Promise<void> {
  const body = nodeEls([table])[0]?.querySelector('.smn-body')
  const at = shownColumns(table).indexOf(column)
  if (!body || at < 0) return Promise.resolve()
  body.scrollTo({ top: scrollToRow(at), behavior: smooth ? 'smooth' : 'instant' })
  if (!smooth) return Promise.resolve()
  // still for a moment is there, or was there already: how long a browser scrolls is its own affair
  return new Promise((there) => {
    const over = new AbortController()
    const end = () => { over.abort(); clearTimeout(timer); there() }
    let timer = setTimeout(end, 150)
    body.addEventListener('scroll', () => { clearTimeout(timer); timer = setTimeout(end, 150) }, { passive: true, signal: over.signal })
    body.addEventListener('scrollend', end, { signal: over.signal })
  })
}
/** The cards of a join scrolled to a pair of its keys: to that one when it was pointed at, else to the first
 * where none is in sight. */
function showKeys(alias: string, pair: number | null, smooth: boolean) {
  const join = tablesOf(props.model).find((x) => x.alias === alias)?.join
  if (!join) return
  for (const [table, side] of [[join.from, 0], [alias, 1]] as const) {
    const inSight = new Set(columnsInSight(table))
    const keys = join.on.map((p) => p[side])
    if (pair === null ? keys.some((c) => inSight.has(c)) : inSight.has(keys[pair] ?? '')) continue
    showRow(table, keys[pair ?? 0] ?? '', smooth)
  }
}

const heightOf = (alias: string) => nodeHeight(shownColumns(alias).length, isLoose(props.model, alias))

const at = computed(() => positionsFor(props.model, heightOf))
const tableCount = computed(() => drawn().length)
const shape = computed(() => JSON.stringify([props.editable, drawn().map((x) => [x.alias, at.value[x.alias]?.x, at.value[x.alias]?.y, widthOf(props.model, x.alias), views.value.get(x.alias)?.datasourceName])]))
const { slideTo, slideNodes, finishSlide, facing, seen, viewTo, stopView, endView, glideView, along, leaving, placed, onceThere, handTakes } = useCardsOnTheirWay({ findNode, getNodes, viewport, setViewport }, root, () => props.model, at)
onNodeDragStart(() => { light.drag(true); handTakes() })
/** `from`: where the cards that are about to slide are seen. */
const draw = (from?: ReadonlyMap<string, SmPoint>) => drawn().map((x) => ({
  id: x.alias,
  type: 'sm',
  // a card on its way («Arrange») is drawn where it is: the slide takes it on
  position: from?.get(x.alias) ?? ((slideTo.has(x.alias) && findNode(x.alias)?.position) || undefined) ?? { x: at.value[x.alias]?.x ?? 0, y: at.value[x.alias]?.y ?? 0 },
  // the card's width: the one the person gave it (the height is its columns')
  style: { width: `${widthOf(props.model, x.alias)}px` },
  // the card is dragged by its head: its body holds buttons, a scroll and the handles
  dragHandle: '.smn-head',
  draggable: props.editable,
  selectable: true,
  focusable: true,
  // the card's name for a screen reader is on the element that takes the focus, Vue Flow's own
  ariaLabel: [
    t('semanticDesigner.nodeLabel', { alias: x.alias, datasource: views.value.get(x.alias)?.datasourceName || '…' }),
    ...(views.value.get(x.alias)?.loose ? [t('semanticDesigner.looseNote')] : []),
  ].join('. '),
  data: {},
  selected: props.selection?.kind === 'table' && props.selection.key === x.alias,
}))
const nodes = ref(draw())
const boxOf = (alias: string) => ({ x: at.value[alias]?.x ?? 0, y: at.value[alias]?.y ?? 0, width: widthOf(props.model, alias), height: heightOf(alias) })
const nodeEls = (ids: string[]) => ids.flatMap((id) => [...(root.value?.querySelectorAll(`.vue-flow__node[data-id="${CSS.escape(id)}"]`) ?? [])])

// The tables or their places have changed: what a press of the pointer did is seen happening (the cards
// slide from where they are, a new one grows, one taken off fades); after a key it is all there at once.
// So is what comes of the page still opening: the columns are read after the model, and make the cards taller.
let opened = props.datasources.length > 0
watch(shape, () => {
  const hand = opened && byHand()
  opened = props.datasources.length > 0
  const was = seen()
  const aliases = drawn().map((x) => x.alias)
  const fresh = aliases.filter((a) => !was.has(a))
  // a first table stays under the hand that dropped it: it is not fitted once it is measured
  if (!nodes.value.length) fitted = true
  const gone = hand ? lastSight(nodeEls([...was.keys()].filter((a) => !aliases.includes(a))), true) : null
  if (!hand) finishSlide()
  const changed = cardMoves(was, at.value, aliases)
  // cards already going there («Arrange») go on; if one is to go elsewhere, they all start again from here
  const moves = hand && cardMoves(was, at.value, aliases, slideTo).length ? changed : []
  const step = moves.length || !slideTo.size || fresh.length ? viewFor(fresh, changed.map((m) => m.id), was) : null
  if (moves.length) leaving(moves.map((m) => m.id), was)
  else placed()
  nodes.value = draw(moves.length ? new Map(moves.map((m) => [m.id, was.get(m.id)!])) : undefined)
  void nextTick(() => {
    gone?.play()
    if (moves.length) slideNodes(moves, along(step))
    else if (step && hand && was.size) glideView(step)
    else if (step) { stopView(); step(1) }
    if (hand && fresh.length && (was.size || fresh.length === 1)) growing.value = [...growing.value.filter((a) => findNode(a)), ...fresh]
  })
})
// New cards grow once Vue Flow has measured them, which is before they are first seen: read while they are
// small, their handles are kept where they are not, and a thread ends beside its row.
const growing = shallowRef<string[]>([])
watch(() => growing.value.length > 0 && growing.value.every((a) => findNode(a)?.dimensions.width), (measured) => {
  if (!measured) return
  if (root.value) buildFlow(root.value, runWave([]), { nodes: growing.value, edges: [] })
  growing.value = []
}, { flush: 'post' })
/** The way of the view to all the tables, when a new one, the one chosen or one that was in view would be
 * out of it in its new place; null when the view is good as it is. What the person had left out stays out. */
function viewFor(fresh: string[], moved: string[], was: ReadonlyMap<string, SmPoint>) {
  const pane = root.value?.getBoundingClientRect()
  if (!pane || (!fresh.length && !moved.length)) return null
  const chosen = props.selection?.kind === 'table' || props.selection?.kind === 'join' ? props.selection.key : null
  const matter = [...fresh, ...moved.filter((a) => a === chosen || boxesInView([{ ...boxOf(a), ...was.get(a)! }], viewport.value, pane))]
  if (boxesInView(matter.map(boxOf), viewport.value, pane)) return null
  return viewTo(drawn().map((x) => boxOf(x.alias)))
}

const MARK = 'color-mix(in srgb, var(--muted) 80%, var(--bg))'
/** A join that is not on the way of what is chosen. */
const FAINT = 'color-mix(in srgb, var(--muted) 34%, var(--bg))'
const badTables = computed(() => {
  const s = new Set<string>()
  ;(props.model.tables ?? []).forEach((x: { alias: string }, i: number) => { if (counts.value.get(`tables:${i}`)) s.add(x.alias) })
  return s
})
const path = computed(() => new Set(reads.value?.joins))
const wholeEdges = computed(() => joinEdges(props.model, facing.value, shownColumns))
const edges = computed(() => joinEdges(props.model, facing.value, columnsInSight).map((e, i) => {
  // its column is on the card, but scrolled out of sight: it ends at the card's head, drawn lighter
  const aside = e.sourceHandle !== wholeEdges.value[i]!.sourceHandle || e.targetHandle !== wholeEdges.value[i]!.targetHandle
  const on = props.selection?.kind === 'join' && props.selection.key === e.table
  const classes = [on ? 'sel' : '', badTables.value.has(e.table) ? 'bad' : '', props.keyWarnings[e.table]?.length ? 'warn' : '', e.many ? 'many' : ''].filter(Boolean).join(' ')
  return {
    id: e.id,
    source: e.source,
    target: e.target,
    sourceHandle: e.sourceHandle,
    targetHandle: e.targetHandle,
    selectable: true,
    focusable: true,
    ariaLabel: t(e.many ? 'semanticDesigner.edgeLabelMany' : 'semanticDesigner.edgeLabel', { join: e.label }),
    class: [classes, aside ? 'aside' : '', path.value.has(e.table) ? 'path' : ''].filter(Boolean).join(' '),
    // a many-to-many join is drawn thicker, with the infinity mark on it;
    // always named, empty when it is not: Vue Flow keeps a label an updated edge no longer mentions
    label: e.many ? '∞' : '',
    labelShowBg: e.many,
    ...(e.many ? { labelBgPadding: [3, 1] as [number, number], labelBgBorderRadius: 6 } : {}),
    markerEnd: { type: MarkerType.ArrowClosed, color: on || path.value.has(e.table) ? 'var(--accent)' : path.value.size ? FAINT : MARK, width: 16, height: 16 },
  }
}))

// a join taken off, or that now starts from another table, fades where it was
watch(edges, (now, was) => {
  if (!byHand()) return
  const still = new Set(now.map((e) => `${e.id} ${e.source}`))
  const off = was.filter((e) => !still.has(`${e.id} ${e.source}`))
  if (!off.length) return
  const gone = lastSight(off.flatMap((e) => [...(root.value?.querySelectorAll(`.vue-flow__edge[data-id="${CSS.escape(e.id)}"]`) ?? [])]), false)
  void nextTick(gone.play)
})

// the model is fitted when it first has a table, and again when «Arrange» is pressed
const fit = () => fitView({ padding: FIT_PADDING, maxZoom: 1 })
function fitAsked() {
  const step = byHand() ? viewTo(getNodes.value.map((n) => ({ ...boxOf(n.id), width: n.dimensions.width, height: n.dimensions.height }))) : null
  if (step) glideView(step)
  else void fit()
}
// drawn again with the view it was left with, it is not fitted
let fitted = !!props.view
onNodesInitialized(() => { if (!fitted && getNodes.value.length) { fitted = true; void fit() } })
onBeforeUnmount(() => { endView(); if (fitted) emit('view', { ...viewport.value }) })

// ── what the element chosen reads ────────────────────────────────────────────

const light = useReadsLight(root, {
  model: () => props.model,
  selection: () => props.selection,
  reads: () => reads.value,
  edges: () => wholeEdges.value,
  show: showReads,
  onceThere,
})
/** Each card scrolled to the first of its columns that is read, when it is out of sight; and the view goes to
 * them, with the way to the facts, when not one of their cards is in it. */
async function showReads({ columns, joins }: SmReads, smooth: boolean) {
  const cards = [...columns.keys()].filter((a) => views.value.has(a))
  const box = root.value?.getBoundingClientRect()
  const middle = (alias: string) => { const b = boxOf(alias); return { ...b, x: b.x + b.width / 2, width: 0 } }
  if (box && cards.length && !cards.some((a) => boxesInView([middle(a)], viewport.value, box))) {
    const step = viewTo([...new Set([...cards, ...joins, ...(joins.length ? [props.model.facts?.alias] : [])])].filter((a) => views.value.has(a)).map(boxOf))
    if (step && smooth) glideView(step)
    else if (step) { stopView(); step(1) }
  }
  await Promise.all(cards.map((alias) => {
    const first = [...columns.get(alias)!.keys()].find((c) => shownColumns(alias).includes(c))
    return first && !columnsInSight(alias).includes(first) ? showRow(alias, first, smooth) : undefined
  }))
}

// ── selection ────────────────────────────────────────────────────────────────

onNodeClick(({ node }) => emit('select', { kind: 'table', key: node.id }))
let pointed: string | null = null // the thread of a join that was pointed at, of the several it may have
const pairOf = (id: string) => Number(id.slice(edgeTable(id).length + 1))
onEdgeClick(({ edge }) => {
  const key = edgeTable(edge.id)
  if (props.selection?.kind === 'join' && props.selection.key === key) return showKeys(key, pairOf(edge.id), byHand())
  pointed = edge.id
  emit('select', { kind: 'join', key })
})
onPaneClick(() => { menuOpen.value = false; emit('select', null) })
// Tab then Enter selects through Vue Flow's own keys: its selection is followed as a click is
watch(() => (getSelectedNodes.value.length === 1 ? getSelectedNodes.value[0]!.id : null), (id) => {
  if (id !== null && !(props.selection?.kind === 'table' && props.selection.key === id)) emit('select', { kind: 'table', key: id })
})
watch(() => (getSelectedEdges.value.length === 1 ? getSelectedEdges.value[0]!.id : null), (id) => {
  if (id !== null && !(props.selection?.kind === 'join' && props.selection.key === edgeTable(id))) emit('select', { kind: 'join', key: edgeTable(id) })
})
watch(() => props.selection, (sel) => {
  const wantNode = sel?.kind === 'table' ? sel.key : null
  const wantEdge = sel?.kind === 'join' ? sel.key : null
  if (wantEdge) showKeys(wantEdge, pointed && edgeTable(pointed) === wantEdge ? pairOf(pointed) : null, byHand())
  pointed = null
  const edgesNow = getSelectedEdges.value.filter((e) => edgeTable(e.id) !== wantEdge)
  if (edgesNow.length) removeSelectedEdges(edgesNow)
  const now = getSelectedNodes.value.map((n) => n.id)
  if (wantNode === null ? now.length === 0 : now.length === 1 && now[0] === wantNode) return
  removeSelectedNodes(getSelectedNodes.value)
  const n = wantNode ? findNode(wantNode) : undefined
  if (n) addSelectedNodes([n])
})

// a join selected is removed with Delete or Backspace (with the question that removing it asks)
function onKeyDown(e: KeyboardEvent) {
  if (!props.editable || props.selection?.kind !== 'join') return
  if (e.key !== 'Delete' && e.key !== 'Backspace') return
  const el = e.target as HTMLElement | null
  if (el && (el.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(el.tagName))) return
  e.preventDefault()
  // the join goes, the table stays on the canvas, loose
  emit('remove-table', props.selection.key, true)
}

// ── moving a card ────────────────────────────────────────────────────────────

function moved(at: Record<string, SmPoint>) {
  // the first card moved fixes where all of them are, so that the others do not jump to another layout
  let next = props.model
  const have = positionsOf(next)
  for (const n of getNodes.value) {
    if (at[n.id] || !have[n.id]) next = setPosition(next, n.id, at[n.id] ?? slideTo.get(n.id) ?? n.position)
  }
  emit('layout', next)
}
onNodeDragStop(({ node }) => { light.drag(false); moved({ [node.id]: node.position }) })
// a selected card moved with the arrow keys (Vue Flow's own keys): a move like a drag's, not lost at the next drawing
onNodesChange((changes) => {
  if (!props.editable) return
  const at: Record<string, SmPoint> = {}
  for (const c of changes) if (c.type === 'position' && c.dragging === false && c.position) at[c.id] = { x: c.position.x, y: c.position.y }
  if (Object.keys(at).length) moved(at)
})

/** A card widened (its left edge pulled moves it too): its place and its width are kept, as a move is. */
function resized(alias: string, width: number) {
  if (!props.editable) return
  let next = props.model
  const have = positionsOf(next)
  for (const n of getNodes.value) if (!have[n.id]) next = setPosition(next, n.id, slideTo.get(n.id) ?? n.position)
  const n = findNode(alias)
  if (!n) return
  // a click on the edge that pulled nothing: no change, the draft stays as it was
  const was = positionsOf(props.model)[alias]
  if (fitWidth(width) === widthOf(props.model, alias) && was && was.x === Math.round(n.position.x) && was.y === Math.round(n.position.y)) return
  next = setPosition(next, alias, n.position)
  next = setWidth(next, alias, width)
  emit('layout', next)
}

function arrange() {
  if (!props.editable) return
  light.stop()
  const to = autoLayout(props.model, heightOf)
  const boxes = getNodes.value.filter((n) => to[n.id]).map((n) => ({ id: n.id, ...to[n.id]!, width: n.dimensions.width, height: n.dimensions.height }))
  const slides = !!motionPress() && boxes.length > 0
  // the view goes with the cards: `fitView` would frame the places they are leaving
  if (slides) slideNodes(boxes, along(viewTo(boxes)))
  emit('layout', setPositions(props.model, to))
  if (!slides) void nextTick(() => setTimeout(() => void fit(), 80))
}

// ── linking two columns ──────────────────────────────────────────────────────

async function link(from: { table: string, column: string }, to: { table: string, column: string }) {
  // dragged from the dimension's key to the other table: the ends are swapped (the messages name them right)
  const wrong = connectRefusal(props.model, from.table, to.table)
  if ((wrong === 'facts' || wrong === 'cycle') && !connectRefusal(props.model, to.table, from.table)) [from, to] = [to, from]
  let r = connectColumns(props.model, from, to)
  if (!r.ok && r.reason === 'replace') {
    if (!(await confirmAction(t('semanticDesigner.replaceJoin', { table: to.table, from: r.from, newFrom: from.table }), 'replace'))) return
    r = connectColumns(props.model, from, to, { replace: true })
  }
  if (!r.ok) {
    toast.error(t(`semanticDesigner.connect_${r.reason}`, { table: to.table, from: from.table, n: MAX_TABLES }))
    return
  }
  emit('edit', r.model, true, { kind: 'join', key: r.table })
  const made = r.table
  // the light goes along the join where it stays, not where it is on the way there
  void nextTick(() => onceThere(() => {
    showKeys(made, null, false)
    const edge = edges.value.find((e) => edgeTable(e.id) === made)
    // the join is chosen, so already in the accent: a light of the same colour would not be seen on it
    if (edge) lightEdge(root.value, edge, LIGHT)
  }))
}

/** Vue Flow looks for the nearest handle, and counts those of the rows a card has scrolled out of sight. */
const inSight = (c: Connection) => {
  const column = parseHandle(c.targetHandle)?.column
  return column == null || columnsInSight(c.target).includes(column)
}
const thread = useJoinThread(flow, root, {
  model: () => props.model,
  begin: () => { menuOpen.value = false; light.stop(); handTakes() },
  link: (from, to) => void link(from, to),
})
/** What is aimed at keeps its size when the canvas is seen from afar. */
const near = computed(() => Math.round(Math.min(2.6, Math.max(1, 0.95 / viewport.value.zoom)) * 10) / 10)
/** Said on the row pointed at alone: on the canvas, a step of the zoom would have the style of every card worked out again. */
const nearRow = (e: PointerEvent) => (e.target as Element).closest<HTMLElement>('.col.ed')?.style.setProperty('--near', String(near.value))
// two handles clicked one after the other; one pulled is the thread's, which knows the row it was let go on
onConnect((c: Connection) => {
  if (!props.editable || thread.pressed()) return
  const a = parseHandle(c.sourceHandle)
  const b = parseHandle(c.targetHandle)
  if (!a?.column || !b?.column) { toast.error(t('semanticDesigner.connectColumns')); return }
  void link({ table: c.source, column: a.column }, { table: c.target, column: b.column })
})

// ── a datasource dropped from the catalog ────────────────────────────────────

const over = ref(false)
const ghost = ref<InstanceType<typeof SmDropGhost> | null>(null)
let pane: DOMRect | null = null // read as the drag comes in, not at every move
let ghostFrame = 0
/** Where a card dropped at that point of the screen goes: centred on the hand by its head, or in the free
 * place under a card it would cover (the page looks for one again, and finds this one free). */
function dropAt(e: { clientX: number, clientY: number }, id: number) {
  pane ??= root.value!.getBoundingClientRect()
  const { x, y, zoom } = viewport.value
  const wanted = { x: (e.clientX - pane.left - x) / zoom - NODE_W / 2, y: (e.clientY - pane.top - y) / zoom - 20 }
  const height = nodeHeight(props.datasources.find((d) => d.id === id)?.columns.length ?? 0, !!props.model.facts)
  const taken = drawn().map((t) => { const b = boxOf(t.alias); return { x: b.x, y: b.y, w: b.width, h: b.height } })
  return { wanted, spot: freeSpot(taken, wanted, NODE_W, height), size: { width: NODE_W, height } }
}
function noGhost() {
  cancelAnimationFrame(ghostFrame)
  ghostFrame = 0
  pane = null
  ghost.value?.hide()
}
function onDragOver(e: DragEvent) {
  const id = datasourceDragOf(e)
  if (!props.editable || id == null) return
  e.preventDefault()
  if (e.dataTransfer) e.dataTransfer.dropEffect = 'copy'
  over.value = true
  const hand = { clientX: e.clientX, clientY: e.clientY }
  cancelAnimationFrame(ghostFrame)
  ghostFrame = requestAnimationFrame(() => { const d = dropAt(hand, id); ghost.value?.show(d.spot, d.wanted, d.size) })
}
function onDragLeave(e: DragEvent) {
  // out of the canvas, not from one thing of it onto another
  if (root.value?.contains(e.relatedTarget as Node | null)) return
  over.value = false
  noGhost()
}
watch(draggedDatasource, (id) => { if (id == null) { over.value = false; noGhost() } })
onBeforeUnmount(() => cancelAnimationFrame(ghostFrame))
function onDrop(e: DragEvent) {
  const id = datasourceDragOf(e)
  over.value = false
  if (!props.editable || id == null) return
  e.preventDefault()
  const onto = (e.target as HTMLElement | null)?.closest<HTMLElement>('.vue-flow__node')?.dataset.id ?? null
  emit('drop-datasource', id, onto, dropAt(e, id).spot)
  ghost.value?.land()
  noGhost()
  endDatasourceDrag()
}

// ── the commands of a column ─────────────────────────────────────────────────

interface CanvasMenu { x: number, y: number, label: string, items: RowMenuItem[], act: (id: string) => void }
const menu = ref<CanvasMenu | null>(null)
const menuOpen = ref(false)
async function showMenu(m: CanvasMenu) {
  menuOpen.value = false
  await nextTick()
  menu.value = m
  menuOpen.value = true
}
function onMenuSelect(id: string) {
  const m = menu.value
  menuOpen.value = false
  m?.act(id)
}
const anchor = (el: HTMLElement) => { const r = el.getBoundingClientRect(); return { x: r.left, y: r.bottom + 2 } }

function addColumnAttribute(alias: string, column: string) {
  const dtype = colsOf(alias).find((c) => c.name === column)?.dtype
  const next = addAttribute(props.model, { table: alias, column, dates: isDateType(dtype) })
  const list = attributesOf(next)
  emit('edit', next, true, { kind: 'attribute', key: list[list.length - 1].name })
}

function measureMenu(alias: string, column: string, el: HTMLElement) {
  const items = QUICK_AGGREGATES.map((a) => ({ id: a, label: `${a} · ${t(`semanticDesigner.agg_${a}`, { column })}` }))
  void showMenu({
    ...anchor(el), label: t('semanticDesigner.colMeasure'), items,
    act: (id) => {
      const agg = id as QuickAggregate
      const next = addColumnMeasure(props.model, agg, alias, column, t(`semanticDesigner.agg_${agg}`, { column }))
      const list = measuresOf(next)
      emit('edit', next, true, { kind: 'measure', key: list[list.length - 1].name })
    },
  })
}

function joinMenu(alias: string, column: string, el: HTMLElement) {
  const targets = joinTargets(props.model, { table: alias, column }, colNames).slice(0, 60)
  const items: RowMenuItem[] = targets.length
    ? targets.map((x, i) => ({ id: String(i), label: `${x.table}.${x.column}` }))
    : [{ id: '-', label: t('semanticDesigner.joinNoTarget'), disabled: true }]
  void showMenu({
    ...anchor(el), label: t('semanticDesigner.joinMenu', { column: `${alias}.${column}` }), items,
    act: (id) => { const x = targets[Number(id)]; if (x) void link({ table: alias, column }, { table: x.table, column: x.column }) },
  })
}

provide(SM_CANVAS_VIEW, {
  node: (alias) => views.value.get(alias),
  selected: (alias) => props.selection?.kind === 'table' && props.selection.key === alias,
  turns: (alias) => reads.value?.columns.get(alias),
  problems: problemsOf,
  warning: (alias) => (props.keyWarnings[alias] ?? []).map(warningText).join(' '),
  editable: () => props.editable,
  addAttribute: addColumnAttribute,
  measureMenu,
  joinMenu,
  removeLoose: (alias) => emit('remove-table', alias, false),
  resized,
  scrolled,
})

// ── help ─────────────────────────────────────────────────────────────────────

const helpOpen = ref(false)
const zoomText = computed(() => `${Math.round(viewport.value.zoom * 100)} %`)
defineExpose({ fit })
</script>

<template>
  <div
    ref="root" class="smc" :class="{ over: over || (!!draggedDatasource && editable) }" :data-tracing="path.size ? '' : undefined" :data-hand="light.hand.value ? '' : undefined" @dragover="onDragOver" @dragleave="onDragLeave" @drop="onDrop"
    @keydown="onKeyDown" @wheel.capture.passive="stopView" @pointerdown.capture="stopView" @pointerover.passive="nearRow"
  >
    <VueFlow
      :id="FLOW_ID"
      v-model:nodes="nodes"
      :edges="edges"
      :connection-mode="ConnectionMode.Loose"
      :nodes-draggable="editable"
      :nodes-connectable="editable"
      :elements-selectable="true"
      :elevate-nodes-on-select="false"
      :delete-key-code="null"
      :selection-key-code="null"
      :multi-selection-key-code="null"
      :zoom-on-double-click="false"
      :connection-radius="0"
      :is-valid-connection="inSight"
      :default-viewport="view ?? undefined"
      :min-zoom="0.2"
      :max-zoom="1.6"
      :aria-label="t('semanticDesigner.canvasLabel')"
    >
      <template #node-sm="p">
        <SmCanvasNode :id="p.id" />
      </template>
      <template #zoom-pane>
        <SmDropGhost ref="ghost" />
        <SmJoinThread v-if="editable" :thread="thread" :near="near" />
      </template>
      <template #connection-line />
      <Background :gap="17" :size="1.1" />
    </VueFlow>

    <div class="bar" role="toolbar" :aria-label="t('semanticDesigner.canvasTools')">
      <button v-if="narrow" type="button" class="tb" :title="t('semanticDesigner.openCatalog')" :aria-label="t('semanticDesigner.openCatalog')" @click="emit('open-catalog')"><PanelLeft :size="14" /></button>
      <button type="button" class="tb" :title="t('canvasKeys.zoomIn')" :aria-label="t('canvasKeys.zoomIn')" @click="zoomIn()"><Plus :size="14" /></button>
      <button type="button" class="tb" :title="t('canvasKeys.zoomOut')" :aria-label="t('canvasKeys.zoomOut')" @click="zoomOut()"><Minus :size="14" /></button>
      <button type="button" class="tb" :title="t('canvasKeys.fitView')" :aria-label="t('canvasKeys.fitView')" @click="fitAsked"><Maximize :size="14" /></button>
      <button v-if="editable" type="button" class="tb txt" :disabled="tableCount < 2" :title="t('semanticDesigner.arrangeTitle')" @click="arrange"><Wand2 :size="14" /> {{ t('semanticDesigner.arrange') }}</button>
      <button type="button" class="tb" :class="{ on: helpOpen }" :aria-pressed="helpOpen" :title="t('semanticDesigner.help')" :aria-label="t('semanticDesigner.help')" @click="helpOpen = !helpOpen"><CircleHelp :size="14" /></button>
      <button v-if="narrow" type="button" class="tb" :title="t('semanticDesigner.openPanel')" :aria-label="t('semanticDesigner.openPanel')" @click="emit('open-panel')"><PanelRight :size="14" /></button>
    </div>
    <span class="zoomlbl" aria-hidden="true">{{ zoomText }}</span>

    <section v-if="helpOpen" class="help" :aria-label="t('semanticDesigner.helpTitle')" @keydown.esc.stop="helpOpen = false">
      <header><h2>{{ t('semanticDesigner.helpTitle') }}</h2>
        <button type="button" class="tb" :aria-label="t('semanticDesigner.closeHelp')" @click="helpOpen = false"><X :size="14" /></button>
      </header>
      <ol>
        <li>{{ t('semanticDesigner.step1') }}</li>
        <li>{{ t('semanticDesigner.step2') }}</li>
        <li>{{ t('semanticDesigner.step3') }}</li>
        <li>{{ t('semanticDesigner.helpDirection') }}</li>
        <li>{{ t('semanticDesigner.helpKeys') }}</li>
        <li>{{ t('semanticDesigner.helpSemi') }}</li>
        <li>{{ t('semanticDesigner.helpNoMouse') }}</li>
      </ol>
    </section>

    <div v-if="!tableCount" class="empty" :class="{ drop: over }">
      <Cuboid :size="22" aria-hidden="true" />
      <template v-if="editable">
        <h2>{{ t('semanticDesigner.emptyCanvasTitle') }}</h2>
        <ol>
          <li>{{ t('semanticDesigner.step1') }}</li>
          <li>{{ t('semanticDesigner.step2') }}</li>
          <li>{{ t('semanticDesigner.step3') }}</li>
        </ol>
      </template>
      <h2 v-else>{{ t('semanticDesigner.noFacts') }}</h2>
    </div>

    <RowMenu :open="menuOpen && !!menu" :x="menu?.x ?? 0" :y="menu?.y ?? 0" :items="menu?.items ?? []" :label="menu?.label" @select="onMenuSelect" @close="menuOpen = false" />
  </div>
</template>

<style scoped>
.smc {
  position: relative; width: 100%; height: 100%; min-width: 0; min-height: 280px;
  --sm-edge: color-mix(in srgb, var(--muted) 80%, var(--bg));
  background: var(--bg);
}
.smc.over { box-shadow: inset 0 0 0 2px var(--accent); }
.bar { position: absolute; top: 8px; left: 8px; right: 8px; z-index: 6; display: flex; gap: 4px; align-items: center; pointer-events: none; flex-wrap: wrap; }
.bar > * { pointer-events: auto; }
.tb { display: inline-flex; align-items: center; justify-content: center; gap: 5px; padding: 5px 7px; font-size: 12px; background: var(--panel); border: 1px solid var(--border); border-radius: var(--radius-control); color: var(--text); box-shadow: var(--shadow-1); }
.tb:hover:not(:disabled) { background: var(--panel-2); }
.tb.on { background: var(--tint-accent); }
.tb.txt { padding: 5px 10px; }
.tb:disabled { opacity: 0.45; }
.bar .tb:last-child:not(:only-child) { margin-left: auto; }
.zoomlbl { position: absolute; left: 10px; bottom: 8px; z-index: 6; font-size: 11px; color: var(--muted); font-variant-numeric: tabular-nums; pointer-events: none; }
.help { position: absolute; z-index: 7; top: 46px; right: 10px; width: min(360px, calc(100% - 20px)); max-height: calc(100% - 60px); overflow: auto; background: var(--panel); border: 1px solid var(--border); border-radius: var(--radius); box-shadow: var(--shadow-2); padding: 10px 14px 12px; }
.help header { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.help h2 { margin: 0; font-size: 13.5px; }
.help ol { margin: 6px 0 0; padding-left: 18px; display: flex; flex-direction: column; gap: 6px; font-size: 12.5px; line-height: 1.45; }
.empty { position: absolute; inset: 0; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 8px; padding: 24px; text-align: center; color: var(--muted); pointer-events: none; }
.empty h2 { margin: 0; font-size: 15px; color: var(--text); }
.empty ol { margin: 4px 0 0; padding: 0; list-style: none; counter-reset: step; display: flex; flex-direction: column; gap: 8px; max-width: 420px; font-size: 13px; line-height: 1.45; text-align: left; }
.empty li { counter-increment: step; display: flex; gap: 10px; }
.empty li::before { content: counter(step); flex: none; width: 20px; height: 20px; border-radius: 50%; display: grid; place-items: center; font-size: 11px; font-weight: 600; border: 1px solid var(--border); color: var(--text); background: var(--panel); }
.smc :deep(.vue-flow__background pattern circle) { fill: var(--border-soft); }
.smc :deep(.vue-flow__node-sm) { padding: 0; border: 0; background: none; box-shadow: none; border-radius: var(--radius-control); }
/* the resizer writes a height too: the card's is its columns', whatever was pulled */
.smc :deep(.vue-flow__node-sm) { height: auto !important; }
.smc :deep(.vue-flow__node:focus-visible) { outline: 2px solid var(--accent); outline-offset: 3px; }
.smc :deep(.vue-flow__edge .vue-flow__edge-path) { stroke: var(--sm-edge); stroke-width: 1.5; transition: stroke var(--dur-hover); }
/* its key repeats: the triangle on the card says it in words */
.smc :deep(.vue-flow__edge.warn .vue-flow__edge-path) { stroke: var(--warning); }
@media (hover: hover) and (pointer: fine) { .smc :deep(.vue-flow__edge:hover .vue-flow__edge-path) { stroke: var(--accent); } }
/* the way from what is chosen to the facts, and the other joins behind it: in colour alone (each is as large as
   the canvas: an opacity of its own would be a layer each) */
.smc[data-tracing] :deep(.vue-flow__edge:not(.path):not(.bad)) { --sm-edge: color-mix(in srgb, var(--muted) 34%, var(--bg)); }
.smc :deep(.vue-flow__edge.path .vue-flow__edge-path) { stroke: var(--accent); stroke-width: 2; }
.smc :deep(.vue-flow__edge.sel .vue-flow__edge-path), .smc :deep(.vue-flow__edge.selected .vue-flow__edge-path) { stroke: var(--accent); stroke-width: 2.6; }
.smc :deep(.vue-flow__edge.bad .vue-flow__edge-path) { stroke: var(--danger); }
.smc :deep(.vue-flow__edge.many .vue-flow__edge-path) { stroke-width: 3.5; }
.smc :deep(.vue-flow__edge.aside .vue-flow__edge-path) { stroke-opacity: 0.6; }
.smc :deep(.vue-flow__edge.many .vue-flow__edge-text) { fill: var(--text); font-size: 15px; font-weight: 600; }
.smc :deep(.vue-flow__edge.many .vue-flow__edge-textbg) { fill: var(--bg); }
.smc :deep(.vue-flow__edge:focus-visible) { outline: none; }
.smc :deep(.vue-flow__edge:focus-visible .vue-flow__edge-path) { stroke: var(--accent); stroke-width: 2.6; }
/* after the rules above, which would thin a many-to-many edge back to 2.6 when it is selected or has the focus */
.smc :deep(.vue-flow__edge.many .vue-flow__edge-path), .smc :deep(.vue-flow__edge.many:focus-visible .vue-flow__edge-path) { stroke-width: 3.5; }
.smc :deep(.vue-flow__edge.many.sel .vue-flow__edge-path), .smc :deep(.vue-flow__edge.many.selected .vue-flow__edge-path) { stroke-width: 4; }
</style>
