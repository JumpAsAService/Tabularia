<script setup lang="ts">
// The home page (docs/specs/home.md): a grid of widgets each person arranges for themselves, kept
// by the gateway (GET/PUT /home). Reading by default; «Customise» turns on moving, resizing,
// adding and removing, by pointer and by keyboard, each change saved as it is made, with undo.
//
// The grid is the dashboards' (composables/dashboardGrid.ts): 12 columns on a wide window, 6 on a
// medium one, one on a phone, in reading order, which is also the order for the keyboard and for
// whoever listens to the page. Arranging needs the 12 columns, so it is offered on a wide window.
// A widget shows only what its reader may see elsewhere: each asks the page's own endpoint.
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch, type Component } from 'vue'
import { useI18n } from 'vue-i18n'
import { useFormat } from '~/composables/useFormat'
import {
  AlarmClock, CalendarClock, ChartColumn, ChartNoAxesColumn, Check, Clock3, Cpu, Database, DatabaseBackup, GripVertical, History, LoaderCircle,
  Megaphone, Plus, Redo2, RotateCcw, Settings2, Star, StickyNote, Undo2, Users, X, XCircle, Zap,
} from 'lucide-vue-next'
import HomeBackups from '~/components/home/HomeBackups.vue'
import HomeClock from '~/components/home/HomeClock.vue'
import HomeDatasources from '~/components/home/HomeDatasources.vue'
import HomeFailedRuns from '~/components/home/HomeFailedRuns.vue'
import HomeFavourites from '~/components/home/HomeFavourites.vue'
import HomeFlowRuns from '~/components/home/HomeFlowRuns.vue'
import HomeNextRuns from '~/components/home/HomeNextRuns.vue'
import HomeNote from '~/components/home/HomeNote.vue'
import HomeNotices from '~/components/home/HomeNotices.vue'
import HomeOptions from '~/components/home/HomeOptions.vue'
import HomePulse from '~/components/home/HomePulse.vue'
import HomeQueue from '~/components/home/HomeQueue.vue'
import HomeRecent from '~/components/home/HomeRecent.vue'
import HomeRunningNow from '~/components/home/HomeRunningNow.vue'
import HomeRunsByDay from '~/components/home/HomeRunsByDay.vue'
import HomeSessions from '~/components/home/HomeSessions.vue'
import HomeShortcuts from '~/components/home/HomeShortcuts.vue'
import { GRID_GAP_PX, GRID_ROW_PX, MEDIUM_FROM_PX, WIDE_FROM_PX, cellsOf, columnsOf, gridWidth, placeTiles, type GridBox, type GridWidth } from '~/composables/dashboardGrid'
import { slideBoard, spotsOf } from '~/composables/boardSlide'
import { handScroll, homeCome, homeGhost, homeGo, slideHome, takeHomeWidget, type HomeHand } from '~/composables/homeHand'
import { lastSeen, readSeen } from '~/composables/lastSeen'
import {
  HOME_TYPES, added, bodyOf, greetingKey, homeHistory, knownWidgets, moved, removed, resized, tilesOf, withOptions,
  type HomeAnswer, type HomeWidget,
} from '~/composables/homeLayout'

definePageMeta({ layout: 'shell' })

const { t } = useI18n()
const { confirmAction } = useConfirm()
const { apiFetch } = useApiClient()
const toast = useToast()
const fmt = useFormat()
useHead({ title: () => `${t('nav.home')} · Tabularia` })

const FACES: Record<string, Component> = {
  clock: HomeClock, shortcuts: HomeShortcuts, favourites: HomeFavourites, recent: HomeRecent, flow_runs: HomeFlowRuns, runs_by_day: HomeRunsByDay,
  running_now: HomeRunningNow, failed_runs: HomeFailedRuns, next_runs: HomeNextRuns, datasources: HomeDatasources, notices: HomeNotices,
  note: HomeNote, queue: HomeQueue, sessions: HomeSessions, backups: HomeBackups,
}
// each widget's icon, and the tone it wears: the product's own category colours (assets/main.css),
// by what the widget is about — runs, what needs care, time, the person's own, the installation
const ICONS: Record<string, Component> = {
  clock: Clock3, shortcuts: Zap, favourites: Star, recent: History, flow_runs: ChartNoAxesColumn, runs_by_day: ChartColumn,
  running_now: LoaderCircle, failed_runs: XCircle, next_runs: CalendarClock, datasources: Database, notices: Megaphone,
  note: StickyNote, queue: Cpu, sessions: Users, backups: DatabaseBackup,
}
const TONES: Record<string, string> = {
  clock: 'time', next_runs: 'time', shortcuts: 'own', favourites: 'own', recent: 'own', note: 'own', flow_runs: 'runs', runs_by_day: 'runs',
  running_now: 'runs', datasources: 'runs', failed_runs: 'care', notices: 'care', queue: 'admin', sessions: 'admin', backups: 'admin',
}
// widgets that have nothing to set: no gear
const NO_OPTIONS = new Set(['favourites', 'running_now', 'notices', 'queue', 'sessions', 'backups'])
const { user } = useAuth()
// a page left open says the right part of the day, and the right day after midnight
const now = ref(new Date())
let clock: ReturnType<typeof setInterval> | undefined
const greeting = computed(() => {
  const first = (user.value?.full_name || '').trim().split(/\s+/)[0]
  const key = `home.greeting.${greetingKey(now.value.getHours())}`
  return first ? t(`${key}Name`, { name: first }) : t(key)
})
const today = computed(() => fmt.date(now.value, { weekday: 'long', day: 'numeric', month: 'long' }))

const widgets = ref<HomeWidget[]>([])
/** widgets of a type this interface cannot draw (a newer gateway's): kept as they are, and saved back */
let beyond: HomeWidget[] = []
const available = ref<string[]>([])
const isDefault = ref(true)
const state = ref<'loading' | 'ready' | 'failed'>('loading')

function take(a: HomeAnswer) {
  widgets.value = knownWidgets(a.widgets)
  beyond = a.widgets.filter((w) => !widgets.value.includes(w))
  available.value = a.available.filter((x) => (HOME_TYPES as readonly string[]).includes(x))
  isDefault.value = a.is_default
}
// the page as it was last seen, at once; what the gateway answers takes its place, unless the
// person has begun to arrange it meanwhile
const known = lastSeen<HomeAnswer>('home')
if (known) {
  take(known)
  state.value = 'ready'
}
async function load() {
  if (state.value !== 'ready') state.value = 'loading'
  try {
    const answer = await readSeen('home', () => apiFetch<HomeAnswer>('/home'))
    if (editing.value) return
    take(answer)
    state.value = 'ready'
  } catch {
    state.value = 'failed'
  }
}

// ── the width: three layouts, and arranging on the widest ──
const width = ref<GridWidth>('wide')
let queries: MediaQueryList[] = []
const measure = () => {
  width.value = gridWidth(window.innerWidth)
  if (width.value !== 'wide' && editing.value) done()
}
const placed = computed(() => placeTiles(tilesOf(widgets.value), width.value))
const byId = computed(() => new Map(widgets.value.map((w) => [w.id, w])))
// while a widget is in the hand the others keep their order in the page: an element that is moved
// about in the document starts its charts and its scroll again
let orderHeld: string[] | null = null
const drawn = computed(() => {
  if (!dragging.value || !orderHeld) return placed.value
  const at = new Map(orderHeld.map((id, i) => [id, i]))
  return [...placed.value].sort((a, b) => at.get(a.id)! - at.get(b.id)!)
})
const gridStyle = computed(() => ({
  gridTemplateColumns: `repeat(${columnsOf(width.value)}, minmax(0, 1fr))`,
  // on a phone a widget is as tall as what it holds: a height drawn for twelve columns would cut it
  gridAutoRows: width.value === 'narrow' ? 'auto' : `${GRID_ROW_PX}px`,
  gap: `${GRID_GAP_PX}px`,
}))

// ── arranging ──
const editing = ref(false)
const arranged = ref(false) // once in this visit: the charts have already come in, they do not again
const selected = ref<string | null>(null)
const optionsOf = ref<HomeWidget | null>(null)
const said = ref('') // what a screen reader is told of a change
const saving = ref<'idle' | 'saving' | 'saved' | 'failed'>('idle')
const hist = homeHistory<HomeWidget[]>()
const canUndo = ref(false)
const canRedo = ref(false)
const board = ref<HTMLElement | null>(null)
const addBtn = ref<HTMLElement | null>(null)
const catalogue = ref(false)
const nameOf = (w: HomeWidget) => t(`home.widgets.${w.type}`)
// the catalogue is a menu: a press anywhere else closes it
const addWrap = ref<HTMLElement | null>(null)
const pressedOutside = (e: PointerEvent) => { if (!addWrap.value?.contains(e.target as Node)) catalogue.value = false }
watch(catalogue, (open) => {
  if (open) document.addEventListener('pointerdown', pressedOutside, true)
  else document.removeEventListener('pointerdown', pressedOutside, true)
})
const refreshHistory = () => { canUndo.value = hist.canUndo(); canRedo.value = hist.canRedo() }

let saveTimer: ReturnType<typeof setTimeout> | undefined
let unsaved = false // a change waits for its save
let saveAgain = false
let inFlight = false
let flying: Promise<void> | null = null
function scheduleSave() {
  unsaved = true
  clearTimeout(saveTimer)
  saveTimer = setTimeout(save, 500)
}
function save() {
  clearTimeout(saveTimer)
  unsaved = false
  if (inFlight) { saveAgain = true; return }
  flying = put()
}
async function put() {
  inFlight = true
  saving.value = 'saving'
  try {
    await apiFetch('/home', { method: 'PUT', body: bodyOf([...widgets.value, ...beyond]) })
    isDefault.value = false
    saving.value = 'saved'
  } catch (e) {
    saving.value = 'failed'
    toast.error(t('home.saveFailed'))
  } finally {
    inFlight = false
    if (saveAgain) { saveAgain = false; save() }
  }
}
/** A change of the layout: one step of the history, shown at once, saved a moment later. */
function change(next: HomeWidget[] | null, announce = '', from?: HomeWidget[]) {
  if (!next) return false
  hist.record(from ?? widgets.value)
  widgets.value = next
  refreshHistory()
  if (announce) said.value = announce
  scheduleSave()
  return true
}
function undo() {
  const p = hist.undo(widgets.value)
  if (!p) return
  widgets.value = p; refreshHistory(); said.value = t('home.undone'); scheduleSave()
}
function redo() {
  const f = hist.redo(widgets.value)
  if (!f) return
  widgets.value = f; refreshHistory(); said.value = t('home.redone'); scheduleSave()
}
const calm = () => byKeyboard || window.matchMedia('(prefers-reduced-motion: reduce)').matches
const quick = ref(false) // asked for with a key: nothing fades
const customBtn = ref<HTMLElement | null>(null)
/** Between reading and arranging the page around the board changes, and the board goes along with it. */
async function arrange(on: boolean) {
  const el = board.value
  const top = el?.getBoundingClientRect().top ?? 0
  const key = byKeyboard
  quick.value = key
  editing.value = on
  if (on) arranged.value = true
  await nextTick()
  // the button that was pressed is gone: the keyboard goes on from the one that took its place
  if (key) (on ? addBtn : customBtn).value?.focus({ preventScroll: true })
  if (el && board.value === el && !calm()) slideHome(el, top, on ? 220 : 180)
}
function customise() {
  said.value = t('home.editingOn')
  void arrange(true)
}
function done() {
  cancelHand()
  selected.value = null
  catalogue.value = false
  void arrange(false)
  if (unsaved) save()
}
async function add(type: string) {
  catalogue.value = false
  const r = added(widgets.value, type)
  if (!r) { toast.error(t('home.tooMany')); return }
  change(r.widgets, t('home.added', { name: t(`home.widgets.${type}`) }))
  selected.value = r.id
  await nextTick()
  const el = board.value?.querySelector<HTMLElement>(`[data-widget="${CSS.escape(r.id)}"]`)
  el?.scrollIntoView({ block: 'nearest' })
  el?.focus()
}
async function remove(w: HomeWidget) {
  const i = placed.value.findIndex((p) => p.id === w.id)
  change(removed(widgets.value, w.id), t('home.removed', { name: nameOf(w) }))
  selected.value = null
  // the focus goes to the widget that follows, or to «+ Widget» when none is left
  await nextTick()
  const next = placed.value[Math.min(i, placed.value.length - 1)]
  const el = next ? board.value?.querySelector<HTMLElement>(`[data-widget="${CSS.escape(next.id)}"]`) : addBtn.value
  // removed with the pointer, the page stays where it is, even if the next one is further down
  el?.focus({ preventScroll: !byKeyboard })
}
function saveOptions(options: Record<string, any>) {
  const w = optionsOf.value
  optionsOf.value = null
  if (w) change(withOptions(widgets.value, w.id, options), t('home.optionsSaved', { name: nameOf(w) }))
}
async function reset() {
  if (!(await confirmAction(t('home.resetConfirm'), 'reset'))) return
  try {
    clearTimeout(saveTimer)
    unsaved = false // what waited to be saved is what the reset throws away
    saveAgain = false
    await flying // a save on its way lands first: after the reset it would bring the old layout back
    take(await apiFetch<HomeAnswer>('/home/reset', { method: 'POST' }))
    hist.clear(); refreshHistory()
    saving.value = 'idle'
    said.value = t('home.resetDone')
  } catch {
    toast.error(t('home.saveFailed'))
  }
}

// ── the keyboard, on a widget being arranged ──
const where = (w: HomeWidget) => t('home.at', { name: nameOf(w), col: w.x + 1, row: w.y + 1, w: w.w, h: w.h })
function onWidgetKey(e: KeyboardEvent, w: HomeWidget) {
  if (!editing.value || e.target !== e.currentTarget || e.ctrlKey || e.metaKey || e.altKey) return
  const arrows: Record<string, [number, number]> = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] }
  const dir = arrows[e.key]
  if (dir) {
    e.preventDefault()
    const next = e.shiftKey ? resized(widgets.value, w.id, 'se', dir[0], dir[1]) : moved(widgets.value, w.id, dir[0], dir[1])
    const now = next?.find((x) => x.id === w.id)
    if (now && (now.x !== w.x || now.y !== w.y || now.w !== w.w || now.h !== w.h)) change(next, where(now))
    else said.value = t('home.edge', { name: nameOf(w) })
    // the widget keeps the focus where it lands
    nextTick(() => board.value?.querySelector<HTMLElement>(`[data-widget="${CSS.escape(w.id)}"]`)?.focus())
  } else if (e.key === 'Delete' || e.key === 'Backspace') {
    e.preventDefault()
    remove(w)
  } else if (e.key === 'Enter' && !NO_OPTIONS.has(w.type)) {
    e.preventDefault()
    optionsOf.value = w
  }
}
function onPageKey(e: KeyboardEvent) {
  if (!editing.value || optionsOf.value) return
  const el = e.target as HTMLElement
  if (el.closest('input, textarea, select, [contenteditable]')) return
  const mod = e.ctrlKey || e.metaKey
  if (mod && !e.altKey && e.key.toLowerCase() === 'z') { e.preventDefault(); if (e.shiftKey) redo(); else undo() }
  else if (mod && !e.altKey && e.key.toLowerCase() === 'y') { e.preventDefault(); redo() }
  else if (e.key === 'Escape' && catalogue.value) { catalogue.value = false; addBtn.value?.focus() }
}

// ── the pointer: a press on the head moves, the corner resizes; one gesture is one step ──
interface Gesture { kind: 'move' | 'resize'; id: string; start: GridBox; base: HomeWidget[]; hand: HomeHand; width: number; cols: number; rows: number; x: number; y: number; moved: boolean; changed: boolean }
let g: Gesture | null = null
const dragging = ref<string | null>(null)
const carried = ref(false) // it is in the hand (not a corner being pulled): its cells are shown by the dashed place
const landing = ref<string | null>(null) // let go, and still on its way above the others
const place = computed(() => (carried.value ? placed.value.find((p) => p.id === dragging.value) : undefined))
const placeEl = ref<HTMLElement | null>(null)
let edging = 0
function begin(e: PointerEvent, w: HomeWidget, kind: 'move' | 'resize') {
  if (!editing.value || e.button !== 0 || !board.value || g) return
  if (kind === 'move' && (e.target as HTMLElement).closest('button')) return
  const el = (e.currentTarget as HTMLElement).closest<HTMLElement>('[data-widget]')
  if (!el) return
  e.preventDefault()
  selected.value = w.id
  const at = { x: e.clientX, y: e.clientY }
  g = { kind, id: w.id, start: { x: w.x, y: w.y, w: w.w, h: w.h }, base: widgets.value, hand: takeHomeWidget(board.value, el, at, kind === 'move'), width: board.value.clientWidth, cols: 0, rows: 0, ...at, moved: false, changed: false }
  orderHeld = placed.value.map((p) => p.id)
  landing.value = null
  dragging.value = w.id
  carried.value = kind === 'move'
  window.addEventListener('pointermove', onMove)
  window.addEventListener('pointerup', onUp)
  window.addEventListener('pointercancel', cancelHand)
  window.addEventListener('scroll', track, true)
  window.addEventListener('keydown', onHandKey, true)
}
function onMove(e: PointerEvent) {
  if (!g) return
  // let go where the page could not hear it (over another window, a native menu): nothing is held any more
  if (!(e.buttons & 1)) { cancelHand(); return }
  if (Math.hypot(e.clientX - g.x, e.clientY - g.y) >= 1) g.moved = true
  g.x = e.clientX
  g.y = e.clientY
  track()
  if (!edging) edging = requestAnimationFrame(edge)
}
/** The hand has moved, or the page has scrolled under it. */
function track() {
  if (!g) return
  const way = g.hand.at({ x: g.x, y: g.y })
  g.hand.follow()
  const cells = cellsOf(way.x, way.y, g.width)
  if (cells.cols === g.cols && cells.rows === g.rows) return
  g.cols = cells.cols
  g.rows = cells.rows
  // always from the layout the gesture started with: what was pushed goes back when the widget moves on
  const next = g.kind === 'move' ? moved(g.base, g.id, cells.cols, cells.rows, g.start) : resized(g.base, g.id, 'se', cells.cols, cells.rows, g.start)
  if (next) { widgets.value = next; g.changed = true }
}
/** Held near the top or the bottom of the window, the page scrolls by itself. */
function edge() {
  edging = 0
  if (!g?.moved || !board.value) return
  const el = board.value
  const held = g.id
  // down to the end of what the others take, or an empty page would go on for ever under the hand
  const others = () => el.getBoundingClientRect().top + Math.max(0, ...[...el.querySelectorAll<HTMLElement>(':scope > [data-widget]')].filter((x) => x.dataset.widget !== held).map((x) => x.offsetTop + x.offsetHeight))
  const by = handScroll(g.y, window.innerHeight, others)
  if (!by) return
  window.scrollBy({ top: by, behavior: 'instant' }) // `track` hears it
  edging = requestAnimationFrame(edge)
}
/** The hand lets go: of the layout it was showing, or (`back`) of nothing at all, and the widget is where it was. */
async function release(back: boolean) {
  for (const [name, fn] of [['pointermove', onMove], ['pointerup', onUp], ['pointercancel', cancelHand]] as const) window.removeEventListener(name, fn as EventListener)
  window.removeEventListener('scroll', track, true)
  window.removeEventListener('keydown', onHandKey, true)
  if (edging) cancelAnimationFrame(edging)
  edging = 0
  const was = g
  if (!was) return
  g = null
  const from = was.hand.seen()
  const next = widgets.value
  if (was.changed) {
    widgets.value = was.base
    if (!back) {
      const now = next.find((x) => x.id === was.id)
      change(next, now ? where(now) : '', was.base)
    }
  }
  await nextTick() // the grid has its last word, and the others have begun to slide
  if (g) return // taken again already
  const glide = was.kind === 'move' ? was.hand.land(from, !window.matchMedia('(prefers-reduced-motion: reduce)').matches) : null
  dragging.value = null
  carried.value = false
  orderHeld = null
  if (glide) {
    landing.value = was.id
    glide.onfinish = glide.oncancel = () => { if (landing.value === was.id) landing.value = null }
  }
  // the keys go on from the widget that was in the hand: the arrows, Delete, Ctrl+Z
  await nextTick()
  if (!g && editing.value) board.value?.querySelector<HTMLElement>(`[data-widget="${CSS.escape(was.id)}"]`)?.focus({ preventScroll: true })
}
const onUp = () => { void release(false) }
const cancelHand = () => { void release(true) }
function onHandKey(e: KeyboardEvent) {
  if (['Shift', 'Control', 'Alt', 'Meta'].includes(e.key)) return
  e.stopPropagation() // what is in the hand is not moved, removed or undone by a key as well
  if (e.key !== 'Escape') return
  e.preventDefault()
  cancelHand()
}
// the grid has just given the widget another cell: under the hand again before the page is painted
watch(widgets, () => g?.hand.follow(), { flush: 'post' })

// ── what a change moves slides to its new place (composables/boardSlide.ts) ──
// Not from the keyboard (arrows, Ctrl+Z), where it is there at once, nor under reduced motion.
let byKeyboard = false
const lastInput = (keyboard: boolean) => { byKeyboard = keyboard }
watch(widgets, async () => {
  const el = board.value
  if (!el || !editing.value || byKeyboard || window.matchMedia('(prefers-reduced-motion: reduce)').matches) return
  const before = spotsOf(el) // the page still shows the layout of before
  const held = dragging.value
  const gone = [...el.querySelectorAll<HTMLElement>(':scope > [data-widget]')].filter((x) => !widgets.value.some((w) => w.id === x.dataset.widget)).map(homeGhost)
  const cells = placeEl.value?.getBoundingClientRect()
  await nextTick()
  if (board.value !== el) return
  slideBoard(el, before, held)
  for (const ghost of gone) homeGo(el, ghost)
  for (const x of el.querySelectorAll<HTMLElement>(':scope > [data-widget]')) if (!before.has(x.dataset.widget!)) homeCome(x)
  if (cells && placeEl.value) {
    const to = placeEl.value.getBoundingClientRect()
    placeEl.value.animate([{ translate: `${cells.left - to.left}px ${cells.top - to.top}px` }, { translate: '0px 0px' }], { duration: 120, easing: 'cubic-bezier(0.16, 1, 0.3, 1)' })
  }
})

onMounted(() => {
  queries = [WIDE_FROM_PX, MEDIUM_FROM_PX].map((px) => window.matchMedia(`(min-width: ${px}px)`))
  queries.forEach((q) => q.addEventListener('change', measure))
  measure()
  load()
  clock = setInterval(() => { now.value = new Date() }, 60_000)
})
onBeforeUnmount(() => {
  queries.forEach((q) => q.removeEventListener('change', measure))
  clearInterval(clock)
  document.removeEventListener('pointerdown', pressedOutside, true)
  onUp()
  if (unsaved) save() // a change made a moment before leaving is not lost
})
</script>

<template>
  <BannerBar />
  <div class="home" :class="{ quick }" data-tour="home-widgets" @keydown.capture="lastInput(true)" @pointerdown.capture="lastInput(false)" @keydown="onPageKey">
    <header class="home-head">
      <div class="hello">
        <h1>{{ greeting }}</h1>
        <p class="today">{{ today }}</p>
      </div>
      <span class="status" role="status">
        <template v-if="editing">{{ saving === 'saving' ? $t('home.saving') : saving === 'saved' ? $t('home.saved') : saving === 'failed' ? $t('home.saveFailed') : '' }}</template>
      </span>
      <template v-if="state === 'ready'">
        <template v-if="editing">
          <div ref="addWrap" class="addwrap">
            <button ref="addBtn" type="button" :aria-expanded="catalogue" aria-controls="home-catalogue" @click="catalogue = !catalogue">
              <Plus :size="14" aria-hidden="true" /> {{ $t('home.add') }}
            </button>
            <Transition name="pop"><div v-if="catalogue" id="home-catalogue" class="menu">
              <button v-for="type in available" :key="type" type="button" class="menu-item" :data-tone="TONES[type]" @click="add(type)">
                <span class="chip" aria-hidden="true"><component :is="ICONS[type]" :size="14" /></span>
                <span class="mi-text">
                  <span class="mi-name">{{ $t(`home.widgets.${type}`) }}</span>
                  <span class="mi-what">{{ $t(`home.about.${type}`) }}</span>
                </span>
              </button>
            </div></Transition>
          </div>
          <button type="button" :disabled="!canUndo" :title="$t('home.undo')" :aria-label="$t('home.undo')" @click="undo"><Undo2 :size="14" aria-hidden="true" /></button>
          <button type="button" :disabled="!canRedo" :title="$t('home.redo')" :aria-label="$t('home.redo')" @click="redo"><Redo2 :size="14" aria-hidden="true" /></button>
          <button type="button" :disabled="isDefault" @click="reset"><RotateCcw :size="14" aria-hidden="true" /> {{ $t('home.reset') }}</button>
          <button type="button" class="primary" @click="done"><Check :size="14" aria-hidden="true" /> {{ $t('home.done') }}</button>
        </template>
        <button v-else-if="width === 'wide'" ref="customBtn" type="button" class="custom" @click="customise"><Settings2 :size="14" aria-hidden="true" /> {{ $t('home.customise') }}</button>
      </template>
    </header>
    <!-- what goes fades where it was, out of the way: the board does not wait for it -->
    <Transition name="around"><HomePulse v-if="state === 'ready' && !editing" /></Transition>
    <Transition name="around"><p v-if="editing" class="help">{{ $t('home.editHelp') }}</p></Transition>
    <p class="sr-only" aria-live="polite">{{ said }}</p>

    <p v-if="state === 'loading'" v-skeleton class="msg" aria-busy="true"><span class="sk" style="width: 240px" /></p>
    <p v-else-if="state === 'failed'" class="msg" role="alert">
      {{ $t('home.loadFailed') }} <button type="button" @click="load">{{ $t('home.retry') }}</button>
    </p>
    <div v-else-if="!widgets.length" class="empty">
      <p>{{ $t('home.empty') }}</p>
      <button v-if="!editing && width === 'wide'" type="button" class="primary" @click="customise">{{ $t('home.customise') }}</button>
    </div>

    <div v-else ref="board" class="board" :class="{ editing, arranged, holding: dragging }" :style="gridStyle">
      <div v-if="place" ref="placeEl" class="place" aria-hidden="true" :style="{ gridColumn: `${place.x + 1} / span ${place.w}`, gridRow: `${place.y + 1} / span ${place.h}` }" />
      <section
        v-for="p in drawn"
        :key="p.id"
        class="hw"
        :class="{ selected: editing && selected === p.id, dragging: dragging === p.id, carried: carried && dragging === p.id, landing: landing === p.id }"
        :data-widget="p.id"
        :data-type="byId.get(p.id)!.type"
        :data-tone="TONES[byId.get(p.id)!.type]"
        :aria-labelledby="`hw-${p.id}`"
        :aria-describedby="editing ? 'home-keys' : undefined"
        :tabindex="editing ? 0 : undefined"
        :style="width === 'narrow' ? undefined : { gridColumn: `${p.x + 1} / span ${p.w}`, gridRow: `${p.y + 1} / span ${p.h}` }"
        @focus="selected = p.id"
        @keydown="onWidgetKey($event, byId.get(p.id)!)"
      >
        <header class="hw-head" @pointerdown="begin($event, byId.get(p.id)!, 'move')">
          <Transition name="tool"><GripVertical v-if="editing" :size="14" class="grip" aria-hidden="true" /></Transition>
          <span class="chip" aria-hidden="true"><component :is="ICONS[byId.get(p.id)!.type]" :size="13" /></span>
          <h2 :id="`hw-${p.id}`">{{ nameOf(byId.get(p.id)!) }}</h2>
          <Transition name="tool"><button v-if="editing && !NO_OPTIONS.has(byId.get(p.id)!.type)" type="button" class="tool" :title="$t('home.options')" :aria-label="$t('home.optionsOf', { name: nameOf(byId.get(p.id)!) })" @click="optionsOf = byId.get(p.id)!"><Settings2 :size="14" aria-hidden="true" /></button></Transition>
          <Transition name="tool"><button v-if="editing" type="button" class="tool" :title="$t('home.remove')" :aria-label="$t('home.removeOf', { name: nameOf(byId.get(p.id)!) })" @click="remove(byId.get(p.id)!)"><X :size="14" aria-hidden="true" /></button></Transition>
        </header>
        <!-- while arranging, the widget's own links are out of reach: a press moves it -->
        <div class="hw-body" :inert="editing">
          <component :is="FACES[byId.get(p.id)!.type]" :options="byId.get(p.id)!.options" />
        </div>
        <Transition name="tool"><span v-if="editing" class="hw-resize" aria-hidden="true" @pointerdown="begin($event, byId.get(p.id)!, 'resize')" /></Transition>
      </section>
    </div>
    <p v-if="editing" id="home-keys" class="sr-only">{{ $t('home.keys') }}</p>
  </div>
  <HomeOptions :widget="optionsOf" @save="saveOptions" @close="optionsOf = null" />
</template>

<style scoped>
.home { position: relative; flex: 1; min-width: 0; padding: 22px 24px 32px; }
.home-head { display: flex; align-items: flex-end; gap: 8px; margin-bottom: 16px; flex-wrap: wrap; }
.hello { min-width: 0; }
.hello h1 { margin: 0; font-size: 24px; font-weight: 700; line-height: 1.15; letter-spacing: -0.015em; text-wrap: balance; }
.today { margin: 4px 0 0; color: var(--muted); font-size: 13px; }
.today::first-letter { text-transform: uppercase; }
.status { flex: 1; min-width: 0; color: var(--muted); font-size: 12.5px; text-align: right; }
.custom { color: var(--muted); }
.help { margin: -6px 0 14px; color: var(--muted); font-size: 12.5px; }
.msg { color: var(--muted); font-size: 13px; }
.msg .sk { display: inline-block; height: 14px; }
.empty { display: grid; place-items: center; gap: 12px; padding: 60px 0; color: var(--muted); font-size: 14px; }
.empty p { margin: 0; }

/* the tone of a widget: one of the product's category colours, on its icon alone */
[data-tone="runs"] { --tone: var(--accent-2); }
[data-tone="care"] { --tone: var(--danger); }
[data-tone="time"] { --tone: var(--violet); }
[data-tone="own"] { --tone: var(--accent); }
[data-tone="admin"] { --tone: var(--warning); }
.chip {
  display: grid; place-items: center; width: 22px; height: 22px; border-radius: var(--radius-small); flex-shrink: 0;
  color: var(--tone, var(--accent)); background: color-mix(in srgb, var(--tone, var(--accent)) 14%, transparent);
}

.addwrap { position: relative; }
.menu {
  position: absolute; right: 0; top: calc(100% + 6px); z-index: 50; width: 340px; max-height: min(70vh, 560px); overflow: auto; padding: 6px;
  background: var(--panel); border: 1px solid var(--border); border-radius: 12px; box-shadow: var(--shadow-2);
}
.menu-item { display: flex; align-items: flex-start; justify-content: flex-start; gap: 10px; width: 100%; padding: 8px 10px; border: none; border-radius: var(--radius-control); background: none; text-align: left; }
.menu-item:hover, .menu-item:focus-visible { background: var(--tint-accent); box-shadow: none; }
.mi-text { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
.mi-name { font-size: 13px; font-weight: 600; color: var(--text); }
.mi-what { font-size: 12px; color: var(--muted); white-space: normal; }

.board { position: relative; display: grid; min-width: 0; }
.hw {
  display: flex; flex-direction: column; min-width: 0; min-height: 0; overflow: hidden; container-type: inline-size;
  background: var(--panel); border: 1px solid var(--border-soft); border-radius: 14px;
}
.hw-head { display: flex; align-items: center; gap: 8px; padding: 12px 14px 6px; min-height: 40px; }
.hw-head h2 { flex: 1; min-width: 0; margin: 0; font-size: 13px; font-weight: 650; color: var(--text); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.hw-body { flex: 1; min-height: 0; padding: 4px 14px 14px; }
.board:not(.editing) .hw:hover { border-color: var(--border); }
.hw { position: relative; }
.board.editing .hw { border-style: dashed; border-color: var(--border); }
.board.editing .hw-head { cursor: grab; touch-action: none; user-select: none; }
/* in the hand: above the others, following the pointer (composables/homeHand.ts); the dashed place is where it will fall */
.board.editing .hw.carried { will-change: translate; }
.board.editing .hw.landing { z-index: 2; }
/* a widget that changes cell in the hand must not make the browser scroll after it (scroll anchoring): it would never end */
.board.holding { overflow-anchor: none; }
.place { border: 1.5px dashed var(--accent); border-radius: 14px; background: var(--tint-accent); }
/* a widget that has been removed: a picture of it, going (homeGhost) */
.board .hw.gone { pointer-events: none; }
.board .hw.gone, .board .hw.gone :deep(*) { animation: none; transition: none; }
/* an element that changes place in the document starts its animations again: the bars have already grown */
.board.arranged :deep(.cols li), .board.arranged :deep(.bar:not(.t-live)) { animation: none; }
.board.editing .hw.dragging { box-shadow: var(--shadow-pin, var(--shadow-2)); border-color: var(--accent); z-index: 2; }
.board.editing .hw.dragging .hw-head { cursor: grabbing; }
.board.editing .hw.selected, .board.editing .hw:focus-visible { border-style: solid; border-color: var(--accent); outline: 2px solid var(--accent); outline-offset: 1px; }
.board.editing .hw-body { opacity: 0.7; }
/* in the margin of the head: the icon and the title do not move aside for it */
.grip { position: absolute; left: 0; color: var(--muted); }
.tool { display: grid; place-items: center; width: 26px; height: 26px; min-height: 0; padding: 0; border: none; border-radius: 7px; background: none; color: var(--muted); }
.tool:hover, .tool:focus-visible { background: var(--panel-2); color: var(--text); box-shadow: none; }
.hw-resize {
  position: absolute; right: 0; bottom: 0; width: 18px; height: 18px; cursor: nwse-resize; touch-action: none;
  background: linear-gradient(135deg, transparent 50%, var(--muted) 50%, var(--muted) 60%, transparent 60%, transparent 72%, var(--muted) 72%, var(--muted) 82%, transparent 82%);
  border-bottom-right-radius: 13px;
}
@media (prefers-reduced-motion: no-preference) {
  .hw { transition: border-color var(--dur-hover, 120ms) ease, scale 120ms var(--ease-out), box-shadow 120ms ease-out; }
  .board.editing .hw.carried { scale: 1.015; }
}
/* the tools of every widget, together: they come in place, nothing travels */
.tool-enter-active, .around-enter-active { transition: opacity var(--dur-2) ease-out; }
.tool-leave-active, .around-leave-active { transition: opacity var(--dur-1) ease-out; pointer-events: none; }
.tool-enter-from, .tool-leave-to, .around-enter-from, .around-leave-to { opacity: 0; }
.quick .tool-enter-active, .quick .tool-leave-active, .quick .around-enter-active, .quick .around-leave-active, .quick .hw-body { transition: none; }
.around-leave-active { position: absolute; left: 24px; right: 24px; }
.hw-body { transition: opacity var(--dur-2) ease-out; }
@media (max-width: 699px) {
  .hw-body { max-height: 440px; overflow: auto; }
  /* the charts are whole or they say nothing: the flows' bars are never cut at the fourth flow */
  .hw[data-type="flow_runs"] .hw-body { max-height: none; }
  /* these two fill the height they are given and have none of their own: `flex: none`, or the
     body's `flex: 1` (a basis of zero in a widget as tall as its content) leaves them a line */
  .hw[data-type="runs_by_day"] .hw-body { flex: none; height: 220px; }
  .hw[data-type="clock"] .hw-body { flex: none; height: 110px; }
  .home { padding: 16px 14px 24px; }
  .hello h1 { font-size: 20px; }
}
</style>
