<script setup lang="ts">
// The canvas of a semantic model (docs/specs/semantic-models.md, «The designer»): the tables as cards
// with their columns, the joins as arrows from the table a join starts at to the dimension. A join is
// drawn by dragging a column onto a column of another table (or with a column's «Join to…» menu, for
// whoever does not drag); a datasource dragged from the catalog onto the canvas becomes the facts, then
// loose tables: on the canvas, out of the model, until a column is dragged between them and the model.
// The model is the truth and this draws it: every gesture is told to the page, which changes the model.
// Moving a card is a change of layout only (`layout`): it is no new question and clears no problem.
import { computed, nextTick, provide, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ConnectionMode, MarkerType, VueFlow, useVueFlow, type Connection } from '@vue-flow/core'
import { Background } from '@vue-flow/background'
import { CircleHelp, Cuboid, Maximize, Minus, PanelLeft, PanelRight, Plus, Wand2, X } from 'lucide-vue-next'
import SmCanvasNode from '~/components/semantic/SmCanvasNode.vue'
import RowMenu, { type RowMenuItem } from '~/components/ui/RowMenu.vue'
import {
  NODE_W, QUICK_AGGREGATES, addColumnMeasure, attributesOfColumn, autoLayout, connectColumns, connectRefusal, edgeTable, joinEdges, joinTargets,
  nodeHeight, parseHandle, positionsFor, widthOf, type QuickAggregate,
} from '~/composables/semanticCanvas'
import { SM_CANVAS_VIEW, type SmNodeView } from '~/composables/semanticCanvasView'
import {
  addAttribute, attributesOf, canvasTables, columnsOfTable, fitWidth, MAX_TABLES, tablesOf, isDateType, isLoose, measuresOf, positionsOf, problemCounts, setPosition, setPositions, setWidth, tableDatasource,
  warningText, type SmDatasource, type SmModel, type SmPoint, type SmSel,
} from '~/composables/semanticDesign'
import { lightEdge } from '~/composables/flowWave'
import { motionPress } from '~/composables/lastPress'
import { useNodeSlide } from '~/composables/useNodeSlide'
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
}>()
const { t } = useI18n()
const { confirmAction } = useConfirm()
const toast = useToast()

const FLOW_ID = 'sm-canvas'
const root = ref<HTMLElement | null>(null)
const {
  fitView, zoomIn, zoomOut, viewport, onNodeClick, onEdgeClick, onPaneClick, onNodeDragStop, onNodesChange, onConnect, getNodes, findNode, getSelectedNodes,
  getSelectedEdges, addSelectedNodes, removeSelectedNodes, removeSelectedEdges, screenToFlowCoordinate, onNodesInitialized, onNodeDragStart, setViewport,
} = useVueFlow(FLOW_ID)
const { slideTo, slideNodes, finishSlide } = useNodeSlide(findNode)
onNodeDragStart(finishSlide)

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

const views = computed(() => {
  const out = new Map<string, SmNodeView>()
  const tables = drawn()
  for (let i = 0; i < tables.length; i++) {
    const tb = tables[i]
    const isFacts = props.model.facts?.alias === tb.alias
    const ds = datasourceOf(tb.alias)
    const n = isFacts ? counts.value.get('facts:') : counts.value.get(`tables:${(props.model.tables ?? []).findIndex((x: { alias: string }) => x.alias === tb.alias)}`)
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
      problems: n ?? 0,
      warning: (props.keyWarnings[tb.alias] ?? []).map(warningText).join(' '),
      selected: props.selection?.kind === 'table' && props.selection.key === tb.alias,
    })
  }
  return out
})

// ── the drawing ──────────────────────────────────────────────────────────────

// what a card shows: for a reader, the columns the model names of a datasource it does not read
const shownColumns = (alias: string) => (views.value.get(alias)?.columns ?? []).map((c) => c.name)
const heightOf = (alias: string) => nodeHeight(shownColumns(alias).length, isLoose(props.model, alias))

const at = computed(() => positionsFor(props.model, heightOf))
const tableCount = computed(() => drawn().length)
const shape = computed(() => JSON.stringify([props.editable, drawn().map((x) => [x.alias, at.value[x.alias]?.x, at.value[x.alias]?.y, widthOf(props.model, x.alias), views.value.get(x.alias)?.datasourceName])]))
const draw = () => drawn().map((x) => ({
  id: x.alias,
  type: 'sm',
  // a card on its way («Arrange») is drawn where it is: the slide takes it on
  position: (slideTo.has(x.alias) && findNode(x.alias)?.position) || { x: at.value[x.alias]?.x ?? 0, y: at.value[x.alias]?.y ?? 0 },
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
watch(shape, () => { nodes.value = draw() })

const MARK = 'color-mix(in srgb, var(--muted) 80%, var(--bg))'
const badTables = computed(() => {
  const s = new Set<string>()
  ;(props.model.tables ?? []).forEach((x: { alias: string }, i: number) => { if (counts.value.get(`tables:${i}`)) s.add(x.alias) })
  return s
})
const edges = computed(() => joinEdges(props.model, at.value, shownColumns).map((e) => {
  const on = props.selection?.kind === 'join' && props.selection.key === e.table
  const classes = [on ? 'sel' : '', badTables.value.has(e.table) ? 'bad' : '', e.many ? 'many' : ''].filter(Boolean).join(' ')
  return {
    id: e.id,
    source: e.source,
    target: e.target,
    sourceHandle: e.sourceHandle,
    targetHandle: e.targetHandle,
    selectable: true,
    focusable: true,
    ariaLabel: t(e.many ? 'semanticDesigner.edgeLabelMany' : 'semanticDesigner.edgeLabel', { join: e.label }),
    class: classes,
    // a many-to-many join is drawn thicker, with the infinity mark on it;
    // always named, empty when it is not: Vue Flow keeps a label an updated edge no longer mentions
    label: e.many ? '∞' : '',
    labelShowBg: e.many,
    ...(e.many ? { labelBgPadding: [3, 1] as [number, number], labelBgBorderRadius: 6 } : {}),
    markerEnd: { type: MarkerType.ArrowClosed, color: on ? 'var(--accent)' : MARK, width: 16, height: 16 },
  }
}))

// the model is fitted when it first has a table, and again when «Arrange» is pressed
const PADDING = 0.15
const fit = () => fitView({ padding: PADDING, maxZoom: 1 })
/** From the view of now to what `fit` would show once the cards are in their new places, by `k` of the way. */
function viewTo(boxes: { x: number; y: number; width: number; height: number }[]) {
  const pane = root.value?.getBoundingClientRect()
  if (!pane) return null
  const x = Math.min(...boxes.map((b) => b.x))
  const y = Math.min(...boxes.map((b) => b.y))
  const width = Math.max(...boxes.map((b) => b.x + b.width)) - x
  const height = Math.max(...boxes.map((b) => b.y + b.height)) - y
  const zoom = Math.max(0.2, Math.min(1, pane.width / (width * (1 + PADDING)), pane.height / (height * (1 + PADDING))))
  const from = { ...viewport.value }
  const to = { x: pane.width / 2 - (x + width / 2) * zoom, y: pane.height / 2 - (y + height / 2) * zoom, zoom }
  return (k: number) => void setViewport({ x: from.x + (to.x - from.x) * k, y: from.y + (to.y - from.y) * k, zoom: from.zoom + (to.zoom - from.zoom) * k })
}
let fitted = false
onNodesInitialized(() => { if (!fitted && getNodes.value.length) { fitted = true; void fit() } })
// a card added where it cannot be seen (with its button, or by the layout) brings the view to it
function allInView(): boolean {
  const box = root.value?.getBoundingClientRect()
  if (!box) return true
  const { x, y, zoom } = viewport.value
  return getNodes.value.every((nd) => {
    const left = nd.position.x * zoom + x
    const top = nd.position.y * zoom + y
    const w = (nd.dimensions?.width ?? NODE_W) * zoom
    return left >= 0 && top >= 0 && left + w <= box.width && top + 40 * zoom <= box.height
  })
}
watch(tableCount, (n, was) => {
  if (n === 1 && was === 0) setTimeout(() => void fit(), 80)
  else if (n > was) setTimeout(() => { if (!allInView()) void fit() }, 120)
})

// ── selection ────────────────────────────────────────────────────────────────

onNodeClick(({ node }) => emit('select', { kind: 'table', key: node.id }))
onEdgeClick(({ edge }) => emit('select', { kind: 'join', key: edgeTable(edge.id) }))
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
    if (at[n.id] || !have[n.id]) next = setPosition(next, n.id, at[n.id] ?? n.position)
  }
  emit('layout', next)
}
onNodeDragStop(({ node }) => moved({ [node.id]: node.position }))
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
  for (const n of getNodes.value) if (!have[n.id]) next = setPosition(next, n.id, n.position)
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
  const to = autoLayout(props.model, heightOf)
  const boxes = getNodes.value.filter((n) => to[n.id]).map((n) => ({ id: n.id, ...to[n.id]!, width: n.dimensions.width, height: n.dimensions.height }))
  const slides = !!motionPress() && boxes.length > 0
  // the view goes with the cards: `fitView` would frame the places they are leaving
  if (slides) slideNodes(boxes, viewTo(boxes))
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
  void nextTick(() => {
    const edge = edges.value.find((e) => edgeTable(e.id) === r.table)
    // the join is chosen, so already in the accent: a light of the same colour would not be seen on it
    if (edge) lightEdge(root.value, edge, 'color-mix(in srgb, var(--accent) 25%, var(--text))')
  })
}

onConnect((c: Connection) => {
  if (!props.editable) return
  const a = parseHandle(c.sourceHandle)
  const b = parseHandle(c.targetHandle)
  if (!a?.column || !b?.column) { toast.error(t('semanticDesigner.connectColumns')); return }
  void link({ table: c.source, column: a.column }, { table: c.target, column: b.column })
})

// ── a datasource dropped from the catalog ────────────────────────────────────

const over = ref(false)
function onDragOver(e: DragEvent) {
  if (!props.editable || datasourceDragOf(e) == null) return
  e.preventDefault()
  if (e.dataTransfer) e.dataTransfer.dropEffect = 'copy'
  over.value = true
}
function onDrop(e: DragEvent) {
  const id = datasourceDragOf(e)
  over.value = false
  if (!props.editable || id == null) return
  e.preventDefault()
  const onto = (e.target as HTMLElement | null)?.closest<HTMLElement>('.vue-flow__node')?.dataset.id ?? null
  const p = screenToFlowCoordinate({ x: e.clientX, y: e.clientY })
  emit('drop-datasource', id, onto, { x: p.x - NODE_W / 2, y: p.y - 20 })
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
  editable: () => props.editable,
  addAttribute: addColumnAttribute,
  measureMenu,
  joinMenu,
  removeLoose: (alias) => emit('remove-table', alias, false),
  resized,
})

// ── help ─────────────────────────────────────────────────────────────────────

const helpOpen = ref(false)
const zoomText = computed(() => `${Math.round(viewport.value.zoom * 100)} %`)
defineExpose({ fit })
</script>

<template>
  <div
    ref="root" class="smc" :class="{ over: over || (!!draggedDatasource && editable) }" @dragover="onDragOver" @dragleave="over = false" @drop="onDrop"
    @keydown="onKeyDown"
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
      :connection-radius="28"
      :min-zoom="0.2"
      :max-zoom="1.6"
      :aria-label="t('semanticDesigner.canvasLabel')"
    >
      <template #node-sm="p">
        <SmCanvasNode :id="p.id" />
      </template>
      <Background :gap="17" :size="1.1" />
    </VueFlow>

    <div class="bar" role="toolbar" :aria-label="t('semanticDesigner.canvasTools')">
      <button v-if="narrow" type="button" class="tb" :title="t('semanticDesigner.openCatalog')" :aria-label="t('semanticDesigner.openCatalog')" @click="emit('open-catalog')"><PanelLeft :size="14" /></button>
      <button type="button" class="tb" :title="t('canvasKeys.zoomIn')" :aria-label="t('canvasKeys.zoomIn')" @click="zoomIn()"><Plus :size="14" /></button>
      <button type="button" class="tb" :title="t('canvasKeys.zoomOut')" :aria-label="t('canvasKeys.zoomOut')" @click="zoomOut()"><Minus :size="14" /></button>
      <button type="button" class="tb" :title="t('canvasKeys.fitView')" :aria-label="t('canvasKeys.fitView')" @click="fit()"><Maximize :size="14" /></button>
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
@media (hover: hover) and (pointer: fine) { .smc :deep(.vue-flow__edge:hover .vue-flow__edge-path) { stroke: var(--accent); } }
.smc :deep(.vue-flow__edge.sel .vue-flow__edge-path), .smc :deep(.vue-flow__edge.selected .vue-flow__edge-path) { stroke: var(--accent); stroke-width: 2.6; }
.smc :deep(.vue-flow__edge.bad .vue-flow__edge-path) { stroke: var(--danger); }
.smc :deep(.vue-flow__edge.many .vue-flow__edge-path) { stroke-width: 3.5; }
.smc :deep(.vue-flow__edge.many .vue-flow__edge-text) { fill: var(--text); font-size: 15px; font-weight: 600; }
.smc :deep(.vue-flow__edge.many .vue-flow__edge-textbg) { fill: var(--bg); }
.smc :deep(.vue-flow__edge:focus-visible) { outline: none; }
.smc :deep(.vue-flow__edge:focus-visible .vue-flow__edge-path) { stroke: var(--accent); stroke-width: 2.6; }
/* after the rules above, which would thin a many-to-many edge back to 2.6 when it is selected or has the focus */
.smc :deep(.vue-flow__edge.many .vue-flow__edge-path), .smc :deep(.vue-flow__edge.many:focus-visible .vue-flow__edge-path) { stroke-width: 3.5; }
.smc :deep(.vue-flow__edge.many.sel .vue-flow__edge-path), .smc :deep(.vue-flow__edge.many.selected .vue-flow__edge-path) { stroke-width: 4; }
.smc :deep(.vue-flow__connection-path) { stroke: var(--accent); stroke-width: 1.8; stroke-dasharray: 5 4; }
</style>
