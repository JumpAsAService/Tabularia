<script setup lang="ts">
// The lineage as a map (pages/lineage.vue). A new graph is not a new picture: the nodes that stay
// travel to their places with the camera, the new ones come out of the neighbour they hang from,
// the others fade where they were. And the zoom changes what is read: from far the folders' lands,
// from near each object's rows and freshness.
import { ref, shallowRef, watch, nextTick, onBeforeUnmount } from 'vue'
import { VueFlow, useVueFlow, Handle, Position } from '@vue-flow/core'
import type { Node, Edge } from '@vue-flow/core'
import { Background } from '@vue-flow/background'
import { Controls } from '@vue-flow/controls'
import { AlertTriangle, Clock, X } from 'lucide-vue-next'
import { useI18n } from 'vue-i18n'
import type { LineageGraph, LineageNode } from '~/composables/useApi'
import { useFormat } from '~/composables/useFormat'
import { playWave, runWave, spreadFrom } from '~/composables/flowWave'
import { byHand } from '~/composables/lastPress'
import {
  lineageLayout, lineageFit, lineageViewAt, lineageLevel, lineageTerritories, lineageEdgeKey,
  type LineagePoint, type LineageTerritory, type LineageLevel, type LineageView,
  LINEAGE_NODE_W, LINEAGE_NODE_H,
} from '~/composables/lineageGraph'
import { createLineageClick } from '~/composables/lineageClick'
import type { LineageFocus } from '~/composables/lineageFocus'
import { lineageNameSpots, type LineageName, type LineageSpot } from '~/composables/lineageNames'
import { useLineageTravel, LINEAGE_TRAVEL_MS, LINEAGE_LIVE_MAX, LINEAGE_EASE_CSS } from '~/composables/lineageTravel'

const props = defineProps<{
  /** what to draw, and the view it answers: a new key moves the camera too, as does a new `refit`
   *  (show it all again) or `view` (go back to how it was looked at) */
  shown: { graph: LineageGraph; key: string; view?: LineageView | null; refit?: number }
  centerId: string | null
  selected: LineageNode | null
  /** what is brought forward instead of the chosen node's path (composables/lineageEvidence.ts) */
  focus: LineageFocus | null
  nodeMeta: Record<string, { label: string; icon: any; color: string }>
  edgeMeta: Record<string, { label: string; color: string; dashed?: boolean }>
  folderName: (folder: number) => string | undefined
}>()
const emit = defineEmits<{ select: [node: LineageNode, byKey: boolean]; deselect: []; recenter: [node: LineageNode] }>()

const { findNode, findEdge, setViewport, viewport } = useVueFlow()
const { t } = useI18n()
const fmtx = useFormat()
const { travel, halt, arrive } = useLineageTravel()
/** The detail panel's room on the right: the camera keeps clear of it. */
const PANEL_W = 285

const root = ref<HTMLElement | null>(null)
const nodes = shallowRef<Node[]>([])
const edges = shallowRef<Edge[]>([])
const lands = shallowRef<LineageTerritory[]>([])
/** while nodes are on their way the lands wait: a box would stand empty where they are going */
const travelling = ref(false)
/** past VIRTUAL_PAST nodes only those in sight are drawn */
const VIRTUAL_PAST = 150
const virtual = ref(false)
let ready = false
let drawnKey = ''
let usedRefit = 0
let usedView: LineageView | null = null
/** where the layout put each node, to tell a node left where the hand dragged it */
let laid = new Map<string, LineagePoint>()
const dragged = new Set<string>()
/** one took the canvas while it was travelling: the camera is theirs */
let held = false
/** the view the camera is still going to: a redraw on the way (a reading that lands) keeps to it */
let heading: LineageView | null = null
let settle: ReturnType<typeof setTimeout> | undefined
let wave: ReturnType<typeof playWave> | undefined

// ── what the zoom lets one read ──
// What follows the camera is written on the elements by hand: bound in the template, every frame
// of a journey or of a pan would draw the whole map again, node by node.
const level = ref<LineageLevel>('mid')
const landsEl = ref<HTMLElement | null>(null)
const namesEl = ref<HTMLElement | null>(null)
/** the names read from far, in the graph's units */
const names = shallowRef<LineageSpot[]>([])
let ink: CanvasRenderingContext2D | null = null
/** how wide a name is at its size on screen */
function widthOf(text: string) {
  ink ??= document.createElement('canvas').getContext('2d')
  if (!ink || !root.value) return text.length * 7
  ink.font = `700 11.5px ${getComputedStyle(root.value).fontFamily}`
  return Math.ceil(ink.measureText(text).width * 1.06) + 2
}
/** The centre first, then the folders, then the objects with most around them. */
function placeNames() {
  if (level.value !== 'far' || travelling.value || !root.value) return
  const { x, zoom } = viewport.value
  const rect = (b: { x: number; y: number; w: number; h: number }) => ({ x: b.x * zoom, y: b.y * zoom, w: b.w * zoom, h: b.h * zoom })
  const cards = new Map<string, ReturnType<typeof rect>>()
  for (const { id } of nodes.value) {
    const p = findNode(id)?.position
    if (p) cards.set(id, rect({ x: p.x, y: p.y, w: LINEAGE_NODE_W, h: LINEAGE_NODE_H }))
  }
  const label = new Map(props.shown.graph.nodes.map((n) => [n.id, n.label]))
  const degree = new Map<string, number>()
  for (const e of props.shown.graph.edges) for (const id of [e.source, e.target]) degree.set(id, (degree.get(id) ?? 0) + 1)
  const of = (id: string): LineageName[] => {
    const card = cards.get(id)
    const text = label.get(id)
    return card && text ? [{ key: id, text, of: card, width: widthOf(text) }] : []
  }
  const hubs = [...degree].filter(([id, n]) => n >= 3 && id !== props.centerId).sort((a, b) => b[1] - a[1]).slice(0, 4)
  // what is brought forward says its name first, when it is not half the map
  const forward = props.focus ? [...(props.focus.lit ? props.focus.nodes : props.focus.ring)] : []
  const wanted: LineageName[] = [
    ...(props.focus?.now ? of(props.focus.now) : []),
    ...(forward.length <= 16 ? forward.filter((id) => id !== props.focus!.now).flatMap(of) : []),
    ...(props.centerId && !forward.includes(props.centerId) ? of(props.centerId) : []),
    ...[...lands.value].sort((a, b) => b.count - a.count).flatMap((l) => {
      const text = props.folderName(l.folder)
      return text ? [{ key: l.key, text, of: rect(l), width: widthOf(text) }] : []
    }),
    ...hubs.filter(([id]) => !forward.includes(id)).flatMap(([id]) => of(id)),
  ]
  names.value = lineageNameSpots(wanted, [...cards.values()], 15, -x, root.value.clientWidth - x)
    .map((s) => ({ ...s, x: s.x / zoom, y: s.y / zoom, w: s.w / zoom, h: s.h / zoom }))
}
// again at each step of the names' size, after a journey, and when the folders' paths arrive
const inv = ref('1')
watch([inv, level, travelling, lands, () => props.focus, () => lands.value.map((l) => props.folderName(l.folder)).join()], () => placeNames(), { flush: 'post' })
watch(() => [viewport.value.x, viewport.value.y, viewport.value.zoom] as const, ([x, y, zoom]) => {
  level.value = lineageLevel(zoom, level.value)
  const at = `translate(${x}px, ${y}px) scale(${zoom})`
  if (landsEl.value) landsEl.value.style.transform = at
  if (namesEl.value) namesEl.value.style.transform = at
  // the names one reads from far keep their size on screen
  const inverse = level.value === 'far' ? (1 / zoom).toFixed(1) : '1'
  inv.value = inverse
  if (root.value && root.value.style.getPropertyValue('--inv') !== inverse) root.value.style.setProperty('--inv', inverse)
}, { flush: 'post' })

function edgeOf(e: LineageGraph['edges'][number], fresh: boolean): Edge {
  const m = props.edgeMeta[e.kind]
  const color = m?.color ?? '#8b93a7'
  return {
    id: lineageEdgeKey(e),
    source: e.source,
    target: e.target,
    class: fresh ? 'ln-new' : '',
    style: { stroke: color, strokeWidth: 1.8, strokeDasharray: m?.dashed ? '5 5' : undefined },
    // the label is TEXT: the edge's colour mixed with the theme's text as much as AA needs
    labelStyle: { fill: `color-mix(in srgb, ${color} var(--enc-text-mix), var(--text))`, fontSize: 10, fontWeight: 600 },
    labelBgStyle: { fill: 'var(--panel)', fillOpacity: 0.85 },
  } as Edge
}

// the card is narrow: millions are said short, and a date older than a week without its hour
const short = (n: number) => (n < 100_000 ? fmtx.count(n) : new Intl.NumberFormat(fmtx.locale.value, { notation: 'compact', maximumFractionDigits: 1 }).format(n))
const when = (at: string) => (Date.now() - new Date(at).getTime() < 7 * 86_400_000 ? fmtx.ago(at) : fmtx.date(at))
/** The edges' words. Not from far, where nobody reads them, nor during a journey: Vue Flow
 *  measures every label again whenever its edge moves, which is what made a big graph stutter. */
function label() {
  const show = !travelling.value && level.value !== 'far'
  const kind = new Map(props.shown.graph.edges.map((e) => [lineageEdgeKey(e), e.kind]))
  for (const { id } of edges.value) {
    const e = findEdge(id)
    const k = kind.get(id)
    const words = show && k ? props.edgeMeta[k]?.label ?? k : undefined
    if (e && e.label !== words) e.label = words
  }
}

const RUN_WORDS: Record<string, string> = { SUCCESS: 'lineageMap.runOk', FAILURE: 'lineageMap.runFailed', PENDING: 'lineageMap.runGoing', STARTED: 'lineageMap.runGoing' }
const runWord = (status?: string) => (status && RUN_WORDS[status] ? t(RUN_WORDS[status]!) : status)
const failed = (n: LineageNode) => n.meta?.last_run_status === 'FAILURE'
const readOut = (n: LineageNode) => [n.label, props.nodeMeta[n.type]?.label, nearLine(n)].filter(Boolean).join(', ')

/** Another language: the same map, its words said again, nothing moved. */
function reword() {
  for (const n of props.shown.graph.nodes) {
    const drawn = findNode(n.id)
    if (!drawn) continue
    drawn.data = { ...drawn.data, near: nearLine(n) }
    drawn.ariaLabel = readOut(n)
  }
  label()
}
watch([() => props.nodeMeta, () => props.edgeMeta], () => nextTick(reword))

/** What one reads of an object from near. */
function nearLine(n: LineageNode): string {
  const m = n.meta ?? {}
  const parts: (string | null | undefined)[] = []
  if (n.restricted) parts.push(t('lineage.unresolvedRef'))
  else if (n.type === 'datasource') parts.push(m.rows != null ? t('lineageMap.rows', { n: short(Number(m.rows)) }, Number(m.rows)) : null, m.refreshed_at && when(m.refreshed_at))
  else if (n.type === 'flow') parts.push(...(m.last_run_at ? [runWord(m.last_run_status), when(m.last_run_at)] : [t('lineage.neverRun')]))
  else if (n.type === 'connection') parts.push(m.db_type, m.database)
  else if (n.type === 'stream_consumer') parts.push(m.topic)
  else if (n.type === 'data_api') parts.push(m.path)
  else if (n.type === 'flow_group') parts.push(m.cells != null ? `${t('lineage.cells')}: ${m.cells}` : null)
  else parts.push(m.connection_name, m.bucket, m.tag, m.version != null ? `v${m.version}` : null)
  return parts.filter(Boolean).join(' · ')
}

const nodeEl = (id: string) => root.value?.querySelector<HTMLElement>(`.vue-flow__node[data-id="${CSS.escape(id)}"]`)
/** How far each node is from where it goes, counting what an earlier glide still has to cover. */
function offsetsOf(moving: [string, LineagePoint][], from: Map<string, LineagePoint>) {
  return moving.map(([id, to]) => {
    const el = nodeEl(id)
    const [ox = 0, oy = 0] = el ? getComputedStyle(el).translate.split(' ').map((v) => parseFloat(v) || 0) : []
    el?.getAnimations().forEach((a) => a.id === 'ln-glide' && a.cancel())
    return { id, x: from.get(id)!.x - to.x + ox, y: from.get(id)!.y - to.y + oy }
  })
}
/** `translate` adds to Vue Flow's own transform, and the compositor moves it. */
function glide(offsets: ReturnType<typeof offsetsOf>) {
  for (const o of offsets) {
    nodeEl(o.id)?.animate([{ translate: `${o.x}px ${o.y}px` }, { translate: '0px 0px' }], { id: 'ln-glide', duration: LINEAGE_TRAVEL_MS, easing: LINEAGE_EASE_CSS })
  }
}

/** What leaves fades where it was: a copy of what is drawn, taken before Vue Flow takes it away. */
function fadeOut(kind: 'node' | 'edge', ids: string[]) {
  for (const id of ids.slice(0, 120)) {
    const el = root.value?.querySelector(`.vue-flow__${kind}[data-id="${CSS.escape(id)}"]`)
    if (!el) continue
    const ghost = el.cloneNode(true) as HTMLElement
    ghost.removeAttribute('data-id')
    ghost.removeAttribute('tabindex')
    ghost.setAttribute('aria-hidden', 'true')
    ghost.classList.add('ln-ghost')
    el.parentElement!.append(ghost)
    const gone = ghost.animate([{ opacity: getComputedStyle(el).opacity }, { opacity: 0 }], { duration: 120, easing: 'ease-out', fill: 'forwards' })
    gone.onfinish = () => ghost.remove()
    if (kind === 'node') ghost.querySelector('.ln-card')?.animate([{}, { transform: 'scale(0.9)' }], { duration: 120, easing: 'ease-out', fill: 'forwards' })
  }
}

function draw() {
  if (!ready || !root.value) return
  const { graph, key } = props.shown
  opening.cancel() // a panel still waiting was asked of the view before
  trip?.end(false)
  const goal = lineageLayout(graph)
  const layout = new Map(goal)
  // a journey out of or into thousands of objects is not seen, and costs seconds
  const huge = Math.max(nodes.value.length, graph.nodes.length) > VIRTUAL_PAST * 4
  const motion = byHand() && !document.hidden && !huge
  // switched on before a big graph is put in, off only after it is gone: in between, every node
  // of the old one would be drawn at once (seconds of a frozen page with thousands)
  if (graph.nodes.length > VIRTUAL_PAST) virtual.value = true
  else nextTick(() => { virtual.value = false })
  const first = !nodes.value.length
  const now = new Map<string, LineagePoint>()
  for (const { id } of nodes.value) {
    const n = findNode(id)
    if (n) now.set(id, { ...n.position })
  }
  const ids = new Set(graph.nodes.map((n) => n.id))
  const edgeIds = new Set(graph.edges.map(lineageEdgeKey))
  const hadEdges = new Set(edges.value.map((e) => e.id))
  if (motion) {
    fadeOut('edge', [...hadEdges].filter((id) => !edgeIds.has(id)))
    fadeOut('node', [...now.keys()].filter((id) => !ids.has(id)))
  }
  // a new node starts beside one it hangs from that is already there
  const anchor = new Map<string, string>()
  for (const e of graph.edges) {
    if (now.has(e.source) && !now.has(e.target)) anchor.set(e.target, e.source)
    if (now.has(e.target) && !now.has(e.source)) anchor.set(e.source, e.target)
  }
  const from = new Map<string, LineagePoint>()
  for (const [id, to] of layout) {
    const at = now.get(id)
    const was = laid.get(id)
    if (at && dragged.has(id) && was && was.x === to.x && was.y === to.y) goal.set(id, at)
    else dragged.delete(id)
    const by = anchor.get(id)
    if (at) from.set(id, at)
    else if (by) {
      const a = now.get(by)!
      const b = goal.get(by)!
      from.set(id, { x: a.x + (to.x - b.x) * 0.4, y: a.y + (to.y - b.y) * 0.4 })
    } else from.set(id, to)
  }
  laid = layout

  const moving = [...goal].filter(([id, to]) => from.get(id)!.x !== to.x || from.get(id)!.y !== to.y)
  // many on the move: they are put where they go, and glide there by CSS (glide)
  const many = motion && !first && moving.length > LINEAGE_LIVE_MAX
  const offsets = many ? offsetsOf(moving, from) : null

  const left = [...new Set([...goal.values()].map((p) => p.x))].sort((a, b) => a - b)
  nodes.value = graph.nodes.map((n) => {
    const meta = props.nodeMeta[n.type]
    const enter = motion && !now.has(n.id)
    return {
      id: n.id,
      type: 'lineage',
      position: { ...(motion && !many ? from : goal).get(n.id)! },
      data: {
        node: n, near: nearLine(n), enter,
        // the first picture comes level by level, along the way the data goes
        delay: enter && first ? Math.min(240, left.indexOf(goal.get(n.id)!.x) * 60) : 0,
      },
      class: ['ln-node', `ln-${n.type}`, n.restricted ? 'ln-restricted' : '', failed(n) ? 'ln-failed' : '', n.id === props.centerId ? 'ln-center' : ''].join(' '),
      style: { '--c': meta?.color ?? 'var(--muted)' },
      ariaLabel: readOut(n),
    } as Node
  })
  edges.value = graph.edges.map((e) => edgeOf(e, motion && (many || !hadEdges.has(lineageEdgeKey(e)))))
  lands.value = lineageTerritories(graph.nodes, layout)

  const w = root.value.clientWidth
  const h = root.value.clientHeight
  const { view: asBefore = null, refit = 0 } = props.shown
  const back = asBefore && asBefore !== usedView ? asBefore : null
  const view = back ?? (key !== drawnKey || first || refit !== usedRefit ? lineageFit(goal.values(), w - (props.selected ? PANEL_W : 0), h) : null)
  usedView = asBefore
  usedRefit = refit
  drawnKey = graph.nodes.length ? key : ''
  const aim = view ?? (held ? null : heading)
  heading = aim
  held = false

  // a re-reading that changes nothing moves nothing, and hides nothing
  if (motion && !first && (moving.length || aim)) {
    const start = { ...viewport.value }
    travelling.value = true
    if (offsets) nextTick(() => nextTick(() => glide(offsets)))
    travel((k) => {
      if (k >= 1) {
        travelling.value = false // the words come back with it
        heading = null
      }
      if (!many) for (const [id, to] of goal) {
        const n = findNode(id)
        const a = from.get(id)!
        if (n && (a.x !== to.x || a.y !== to.y)) n.position = { x: a.x + (to.x - a.x) * k, y: a.y + (to.y - a.y) * k }
      }
      if (aim && !held) setViewport(lineageViewAt(start, aim, k, w, h))
    })
  } else {
    halt()
    travelling.value = false
    heading = null
    if (aim && graph.nodes.length) nextTick(() => setViewport(aim))
  }
  // once in, a node is not «new» any more: scrolled out of sight and back, it does not come in again
  clearTimeout(settle)
  settle = setTimeout(() => {
    for (const { id } of nodes.value) {
      const n = findNode(id)
      if (n?.data.enter) n.data.enter = false
    }
    for (const { id } of edges.value) {
      const e = findEdge(id)
      if (e?.class) e.class = String(e.class).replace('ln-new', '')
    }
  }, 700)
}
watch([travelling, level, edges], () => nextTick(label), { flush: 'post' })
function onReady() {
  ready = true
  draw()
}
watch(() => props.shown, draw)

// What stays as it is while the rest steps back: what is in focus beside the map, or else the chosen
// node's path, what it comes from and what follows from it. That path is lit outwards from the node,
// one step at a time, once (composables/flowWave.ts).
// Written on what Vue Flow holds: made again, the nodes would lose where they were dragged.
/** the rings the light has already come to, of the focus of this key */
let reached = new Set<string>()
let reachedOf = ''
let rings: ReturnType<typeof setTimeout>[] = []
const MARKS = / ln-(off|ring|now)(?= |$)/g
function mark() {
  const f = props.focus
  if (reachedOf !== (f?.key ?? '')) {
    reachedOf = f?.key ?? ''
    reached = new Set()
    rings.forEach(clearTimeout)
  }
  const all = edges.value.map(({ id, source, target }) => ({ id, source, target }))
  const n = props.selected
  const path = !f && n && nodes.value.some((x) => x.id === n.id) ? spreadFrom(all, n.id) : null
  const keep = f ?? path
  const write = (el: { class?: unknown } | undefined, marks: string) => {
    if (!el) return
    const was = String(el.class ?? '')
    const is = was.replace(MARKS, '') + marks
    if (is !== was) el.class = is
  }
  for (const { id } of nodes.value) {
    const ring = !!f?.ring.has(id) && (!f.lit || reached.has(id))
    write(findNode(id), `${keep && !keep.nodes.has(id) ? ' ln-off' : ''}${ring ? ' ln-ring' : ''}${ring && f!.now === id ? ' ln-now' : ''}`)
  }
  for (const { id } of all) write(findEdge(id), keep && !keep.edges.has(id) ? ' ln-off' : '')
  return path
}
/** A ring that goes out keeps its colour. */
const tone = ref<LineageFocus['tone']>('accent')
watch(() => props.focus?.tone, (t) => { if (t) tone.value = t }, { immediate: true })
/** the node whose path has been lit, or was chosen under something else in focus */
let litFor: string | null = null
watch([() => props.selected?.id ?? null, () => props.focus, nodes, edges], async ([id]) => {
  wave?.stop()
  await nextTick() // Vue Flow has the graph as it is now
  const path = mark()
  if (id !== (props.selected?.id ?? null) || litFor === id) return
  litFor = id
  // a camera on its way there comes first
  if (!path || (trip && !(await trip.done)) || props.focus || props.selected?.id !== id) return
  if (root.value && !window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
    wave = playWave(root.value, path, 'var(--accent)')
  }
}, { flush: 'post' })

// ── asked from beside the map (composables/lineageEvidence.ts) ──
/** The camera's own journey, and who waits for its end. */
let trip: { done: Promise<boolean>; end: (there: boolean) => void } | null = null
const frames = () => new Promise<void>((done) => requestAnimationFrame(() => requestAnimationFrame(() => done())))
/** Room for the panel, when there is one. */
const roomFor = (w: number) => w - (props.selected ? PANEL_W : 0)

/** Whether all of `ids` are in view, clear of the panel. */
function holds(ids: string[]): boolean {
  if (!root.value) return false
  const { x: left, y: top, zoom } = viewport.value
  const w = roomFor(root.value.clientWidth)
  const h = root.value.clientHeight
  return ids.every((id) => {
    const p = findNode(id)?.position
    if (!p) return false
    const x = p.x * zoom + left
    const y = p.y * zoom + top
    return x >= 8 && y >= 8 && x + LINEAGE_NODE_W * zoom <= w - 8 && y + LINEAGE_NODE_H * zoom <= h - 8
  })
}

/** The camera goes where all of `ids` are seen (`ifHidden`: only if they are not already, large
 *  enough to be read). True once it is there and has drawn them; false when a hand took the canvas
 *  or something else was asked. At once after a key or with reduced motion. */
async function goTo(ids: string[], { ms, ifHidden }: { ms?: number; ifHidden?: boolean } = {}): Promise<boolean> {
  await nextTick() // a panel that opens with this takes its room
  const points = ids.flatMap((id) => { const n = findNode(id); return n ? [n.position] : [] })
  if (!points.length || !root.value) return false
  trip?.end(false) // from where it is, not from where it was going
  arrive() // the graph's own journey, instead, has to end: its nodes would stay half way
  const w = root.value.clientWidth
  const h = root.value.clientHeight
  const now = { ...viewport.value }
  if (ifHidden && now.zoom >= 0.5 && holds(ids)) return true
  const aim = lineageFit(points, roomFor(w), h)
  let end!: (there: boolean) => void
  const done = new Promise<boolean>((resolve) => { end = resolve })
  const mine = { done, end: (there: boolean) => { if (trip === mine) trip = null; end(there) } }
  trip = mine
  held = false
  const there = () => { heading = null; frames().then(() => mine.end(true)) }
  // through thousands of objects, each frame draws those that come in sight: seconds, not a journey
  if (!byHand() || document.hidden || nodes.value.length > VIRTUAL_PAST * 4) {
    setViewport(aim)
    there()
  } else {
    heading = aim
    travel((k) => {
      if (held || trip !== mine) return mine.end(false)
      setViewport(lineageViewAt(now, aim, k, w, h))
      if (k >= 1) there()
    }, ms)
  }
  return done
}

/** The light goes down what is in focus, from where it begins, and leaves a ring round what has to
 *  be looked at as it comes to it. Without `travel` the rings alone. */
function light(travel: boolean) {
  const f = props.focus
  if (!f?.lit || !root.value) return
  const all = edges.value.filter((e) => f.edges.has(e.id)).map(({ id, source, target }) => ({ id, source, target }))
  wave?.stop()
  rings.forEach(clearTimeout)
  const way = runWave(all)
  if (!travel || !all.length || !byHand() || document.hidden) {
    reached = new Set(f.ring)
    mark()
    return
  }
  // what it left the last time goes out: it comes again
  reached = new Set()
  mark()
  wave = playWave(root.value, way, `var(--${f.tone})`)
  rings = [...f.ring].map((id) => setTimeout(() => { reached.add(id); mark() }, wave!.step * (way.nodes.get(id) ?? 0) + 60))
}
/** Once nothing is on its way any more. */
function settled(): Promise<boolean> {
  if (trip) return trip.done
  if (!travelling.value) return frames().then(() => true)
  return new Promise((done) => {
    const stop = watch(travelling, (on) => { if (!on) { stop(); frames().then(() => done(true)) } })
  })
}
/** Left to right, and down each column. */
function inOrder(ids: string[]) {
  const at = new Map(ids.map((id) => [id, laid.get(id) ?? { x: 0, y: 0 }]))
  return [...ids].sort((a, b) => at.get(a)!.x - at.get(b)!.x || at.get(a)!.y - at.get(b)!.y)
}

const nodeAt = (ev: any): LineageNode | undefined => ev?.node?.data?.node
// the panel waits out a double click (composables/lineageClick.ts); from the keyboard it is there at once
const opening = createLineageClick()
function onClick(ev: any) {
  const n = nodeAt(ev)
  if (n) opening.click(ev.event?.detail ?? 1, () => emit('select', n, false))
}
function onDouble(ev: any) {
  opening.cancel()
  const n = nodeAt(ev)
  if (n) emit('recenter', n)
}
function onPane() {
  opening.cancel()
  emit('deselect')
}
/** Enter or Space on a focused node does what a click does. */
function onKey(e: KeyboardEvent) {
  if (e.key !== 'Enter' && e.key !== ' ') return
  const id = (e.target as HTMLElement).closest?.('.vue-flow__node')?.getAttribute('data-id')
  const n = props.shown.graph.nodes.find((x) => x.id === id)
  if (!n) return
  e.preventDefault()
  opening.cancel()
  emit('select', n, true)
}
defineExpose({
  goTo, light, settled, inOrder, holds,
  viewNow: (): LineageView => ({ x: viewport.value.x, y: viewport.value.y, zoom: viewport.value.zoom }),
  focusNode(id: string) {
    const el = nodeEl(id)
    el?.focus({ preventScroll: true })
    return !!el
  },
})
// a press on a node leaves the camera to its journey: it is not the canvas being taken
const hold = (e: Event) => { if (!(e.target as HTMLElement).closest?.('.vue-flow__node')) held = true }
function onDragStop(ev: any) {
  for (const n of ev?.nodes ?? []) dragged.add(n.id)
}
function onDragging() {
  arrive()
}
onBeforeUnmount(() => {
  wave?.stop()
  trip?.end(false)
  rings.forEach(clearTimeout)
  opening.cancel()
  clearTimeout(settle)
})
</script>

<template>
  <div ref="root" class="ln-map" :data-zoom="level" :class="[{ 'ln-travelling': travelling, 'ln-focus': focus }, `tone-${tone}`]" @keydown="onKey" @wheel.capture.passive="hold" @pointerdown.capture="hold">
    <div ref="landsEl" class="ln-lands" aria-hidden="true">
      <div v-for="l in lands" :key="l.key" class="ln-land" :style="{ left: `${l.x}px`, top: `${l.y}px`, width: `${l.w}px`, height: `${l.h}px` }" />
    </div>
    <ClientOnly>
      <VueFlow
        :nodes="nodes"
        :edges="edges"
        :nodes-draggable="true"
        :nodes-connectable="false"
        :elements-selectable="true"
        :zoom-on-double-click="false"
        :delete-key-code="null"
        :only-render-visible-elements="virtual"
        :min-zoom="0.2"
        @pane-ready="onReady"
        @node-click="onClick"
        @node-double-click="onDouble"
        @node-drag-start="wave?.stop()"
        @node-drag="onDragging"
        @node-drag-stop="onDragStop"
        @pane-click="onPane"
      >
        <template #node-lineage="{ data }">
          <Handle type="target" :position="Position.Left" />
          <div class="ln-card" :class="{ 'ln-enter': data.enter }" :style="{ animationDelay: `${data.delay}ms` }">
            <component :is="nodeMeta[data.node.type]?.icon" :size="14" class="ln-ic" />
            <div class="ln-txt">
              <span class="ln-name">{{ data.node.label }}</span>
              <span class="ln-meta">{{ nodeMeta[data.node.type]?.label }}<template v-if="data.node.kind"> · {{ data.node.kind }}</template></span>
              <span class="ln-more">{{ data.near }}</span>
            </div>
            <span v-if="data.node.meta?.last_run_status === 'FAILURE'" class="ln-badge restr" :title="$t('lineageMap.runFailed')"><X :size="12" /></span>
            <span v-else-if="data.node.meta?.stale" class="ln-badge stale" :title="data.node.meta?.stale_reason === 'upstream' ? $t('lineage.staleInherited') : $t('lineage.staleDataNewer')"><Clock :size="11" /></span>
            <span v-else-if="data.node.meta?.never_run" class="ln-badge never" :title="$t('lineage.neverRun')"><AlertTriangle :size="11" /></span>
            <span v-else-if="data.node.restricted" class="ln-badge restr" :title="$t('lineage.unresolvedRefTitle')"><AlertTriangle :size="11" /></span>
          </div>
          <span class="ln-peek" aria-hidden="true">{{ data.node.label }}</span>
          <Handle type="source" :position="Position.Right" />
        </template>
        <Background pattern-color="var(--edge)" :gap="18" />
        <Controls />
      </VueFlow>
    </ClientOnly>
    <!-- the names go over the graph, each where it covers no card (composables/lineageNames.ts) -->
    <div ref="namesEl" class="ln-lands ln-names" aria-hidden="true">
      <span v-for="s in names" :key="s.key" class="ln-land-name" :style="{ left: `${s.x}px`, top: `${s.y}px`, maxWidth: `${s.w}px` }">{{ s.text }}</span>
    </div>
  </div>
</template>

<style scoped>
.ln-map { position: absolute; inset: 0; --inv: 1; }

/* the folders' lands, behind the graph and moving with it: read from far */
.ln-lands { position: absolute; left: 0; top: 0; transform-origin: 0 0; pointer-events: none; opacity: 0; transition: opacity var(--dur-2) ease-out; }
[data-zoom='far'] .ln-lands { opacity: 1; }
.ln-travelling .ln-lands { opacity: 0; transition: none; }
.ln-land {
  position: absolute; border-radius: 22px;
  background: color-mix(in srgb, var(--accent) 9%, transparent);
  border: calc(1px * var(--inv)) solid color-mix(in srgb, var(--accent) 34%, transparent);
}
.ln-names { z-index: 4; }
.ln-land-name {
  position: absolute; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--text);
  font-size: calc(11.5px * var(--inv)); font-weight: 700; line-height: 1.2;
  /* over a line of the graph the name still reads */
  text-shadow: 0 0 calc(3px * var(--inv)) var(--bg-soft), 0 0 calc(3px * var(--inv)) var(--bg-soft);
}

/* a node is the card inside Vue Flow's element, whose transform is its position */
:deep(.ln-node) { width: 180px; height: 54px; border-radius: 9px; color: var(--text); }
:deep(.ln-node:focus-visible) { outline: 2px solid var(--accent); outline-offset: 2px; }
.ln-card {
  position: relative; box-sizing: border-box; width: 100%; height: 100%;
  display: flex; align-items: center; gap: 8px; padding: 0 10px 0 9px;
  background: var(--panel); border: 1px solid var(--border); border-left: 3px solid var(--c);
  border-radius: 9px; box-shadow: var(--shadow-1);
  transition: background-color var(--dur-2) ease-out, border-color var(--dur-2) ease-out;
}
:deep(.ln-node.ln-center) .ln-card { box-shadow: 0 0 0 2px var(--accent), var(--shadow-2); }
:deep(.ln-node.ln-restricted) { opacity: 0.65; }
:deep(.ln-node.ln-restricted) .ln-card { border-style: dashed; }
/* not on the chosen node's path: it steps back, and comes forward again under the pointer */
:deep(.ln-node), :deep(.vue-flow__edge) { transition: opacity var(--dur-3) ease-out; }
:deep(.ln-node.ln-off:not(:hover)) { opacity: 0.35; }
:deep(.vue-flow__edge.ln-off) { opacity: 0.18; }
/* asked from beside the map, it answers as quickly as the pointer goes from one thing to the next */
.ln-focus :deep(.ln-node), .ln-focus :deep(.vue-flow__edge) { transition-duration: 120ms; }
.ln-focus :deep(.ln-node.ln-restricted:not(.ln-off)) { opacity: 1; }
/* its ways are drawn heavier, the light on them too: from far a thin line is not followed */
.ln-focus :deep(.vue-flow__edge:not(.ln-off) .vue-flow__edge-path) { stroke-width: calc(2.4px * var(--inv)) !important; }
.ln-focus :deep(.wave-path) { stroke-width: calc(4px * var(--inv)); }
/* the ring round what is looked for: only its opacity moves, and from far it keeps its width on screen */
.tone-danger { --ring: var(--danger); }
.tone-warning { --ring: var(--warning); }
.tone-muted { --ring: var(--muted); }
.tone-accent { --ring: var(--accent); }
.ln-card::after {
  content: ""; position: absolute; inset: -1px -1px -1px -3px; border-radius: inherit; pointer-events: none;
  box-shadow: 0 0 0 calc(2px * var(--inv)) var(--ring), 0 0 calc(16px * var(--inv)) calc(2px * var(--inv)) color-mix(in srgb, var(--ring) 45%, transparent);
  opacity: 0; transition: opacity 120ms ease-out;
}
:deep(.ln-node.ln-ring) .ln-card::after { opacity: 0.75; }
:deep(.ln-node.ln-now) .ln-card::after { opacity: 1; }

.ln-ic { flex-shrink: 0; color: var(--muted); transition: transform var(--dur-2) var(--ease-out), color var(--dur-2) ease-out; }
.ln-txt { display: flex; flex-direction: column; min-width: 0; flex: 1; text-align: left; line-height: 1.25; transition: opacity var(--dur-2) ease-out; }
.ln-name, .ln-meta, .ln-more { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.ln-name { font-size: 12.5px; font-weight: 600; }
.ln-meta { font-size: 10px; color: var(--muted); text-transform: uppercase; letter-spacing: 0.02em; }
.ln-more { font-size: 10px; color: var(--muted); opacity: 0; font-variant-numeric: tabular-nums; }
/* two lines sit in the middle; from near the third one comes and they make room */
.ln-name, .ln-meta { transform: translateY(6px); transition: transform var(--dur-2) var(--ease-out); }
.ln-more { transform: translateY(6px); transition: transform var(--dur-2) var(--ease-out), opacity var(--dur-2) ease-out; }
[data-zoom='near'] :is(.ln-name, .ln-meta, .ln-more) { transform: none; }
[data-zoom='near'] .ln-more { opacity: 1; }

/* from far a node is its kind: the colour and the sign; the name is for the one looked at */
[data-zoom='far'] .ln-card { background: color-mix(in srgb, var(--c) 30%, var(--panel)); border-color: var(--c); }
[data-zoom='far'] .ln-txt { opacity: 0; }
[data-zoom='far'] .ln-ic { color: var(--text); transform: translateX(73px) scale(2.4); }
/* from far the map says where to look: a failed run is red all over */
[data-zoom='far'] :deep(.ln-node.ln-failed) .ln-card { background: color-mix(in srgb, var(--danger) 55%, var(--panel)); border-color: var(--danger); }
.ln-peek {
  position: absolute; left: 50%; bottom: 100%; z-index: 2; pointer-events: none;
  padding: 2px 7px; border-radius: 6px; white-space: nowrap; font-size: 11.5px; font-weight: 600;
  background: var(--panel); border: 1px solid var(--border); box-shadow: var(--shadow-2);
  transform: translateX(-50%) scale(var(--inv)); transform-origin: bottom center;
  opacity: 0; visibility: hidden; transition: opacity var(--dur-1, 120ms) ease-out, visibility 0s linear var(--dur-1, 120ms);
}
[data-zoom='far'] :deep(.vue-flow__node:is(:hover, :focus-visible)) .ln-peek { opacity: 1; visibility: visible; transition-delay: 0s; }
:deep(.vue-flow__edge-textwrapper) { animation: ln-fade 150ms ease-out; }

/* health badges on the graph's nodes */
.ln-badge {
  flex-shrink: 0; display: inline-flex; align-items: center; justify-content: center;
  width: 18px; height: 18px; border-radius: 5px; transition: transform var(--dur-2) var(--ease-out);
}
[data-zoom='far'] .ln-badge { position: absolute; top: 4px; right: 4px; transform: scale(1.5); transform-origin: top right; }
.ln-badge.stale { color: color-mix(in srgb, #d97706 var(--enc-text-mix), var(--text)); background: rgba(217, 119, 6, 0.14); }
.ln-badge.never { color: var(--muted); background: var(--panel-2); }
.ln-badge.restr { color: var(--danger); background: rgba(255, 107, 107, 0.14); }

/* coming in */
:deep(.ln-node:has(.ln-enter) .vue-flow__handle) { animation: ln-fade 200ms ease-out backwards; }
.ln-card.ln-enter { animation: ln-enter 200ms var(--ease-out) backwards; }
:deep(.vue-flow__edge.ln-new) { animation: ln-fade 200ms ease-out 140ms backwards; }
:deep(.ln-ghost) { pointer-events: none !important; transition: none; }
@keyframes ln-enter { from { opacity: 0; transform: scale(0.9); } }
@keyframes ln-fade { from { opacity: 0; } }
@media (prefers-reduced-motion: reduce) {
  .ln-ic, .ln-name, .ln-meta, .ln-more, .ln-badge { transition: none; }
}
</style>
