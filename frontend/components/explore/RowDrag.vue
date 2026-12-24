<script setup lang="ts">
// Drag an object of Explore onto a folder: a row or a card of the list, the path's crumbs, or,
// once another folder has been opened on the way, that folder's own sheet. Resting on a folder
// opens it. Pointer events, not the browser's drag and drop: the same ghost on every browser.
// Mouse and pen only; the keyboard moves with «Move to…» in a row's menu.
//
// The listeners are on the window while a drag lasts. What can take the object is marked on the
// page with attributes (`data-can`, `data-over`), which Vue leaves alone when it draws again.
// Nothing here moves anything: `drop` is told, and Explore does the rest.
import { nextTick, onBeforeUnmount, onMounted, ref, watch, type Component } from 'vue'
import { useI18n } from 'vue-i18n'
import { dragStarts, dragVerdict, edgeScroll, SPRING_MS, type Carried, type DragOver } from '~/composables/rowDrag'

export interface DragItem extends Carried {
  key: string
  name: string
  icon: Component
}

const props = defineProps<{
  /** the element that holds the path and the sheet */
  root: HTMLElement | null
  /** the open folder, and how many rows it shows (the marks are drawn again when they change) */
  here: number | null
  count: number
  /** what can be dragged from a row's key, or null */
  pick: (key: string) => DragItem | null
  folderName: (id: number) => string
}>()
const emit = defineEmits<{
  (e: 'drop', key: string, folder: number): void
  (e: 'open', folder: number | null): void
  /** the pointer is on a folder: its content may be read ahead */
  (e: 'ahead', folder: number): void
}>()
const { t } = useI18n()

const ITEM = 'tr[data-key], li[data-key]'
const TARGET = '[data-drop], tr[data-key^="folder-"], li[data-key^="folder-"]'
const NOT_A_HANDLE = 'input, textarea, select, .racts, .movesel, .cruns, [contenteditable="true"]'

const item = ref<DragItem | null>(null)
const ghost = ref<HTMLElement | null>(null)
/** what the ghost says under the name */
const hint = ref('')
const takes = ref(false)
/** set while the ring fills: the key restarts it on every new folder */
const ring = ref(0)
const leaving = ref<'' | 'dropped' | 'back'>('')

let press: { key: string; x: number; y: number; id: number } | null = null
let at = { x: 0, y: 0 }
let frame = 0
let over: HTMLElement | null = null
let overWhat: DragOver = null
let spring: ReturnType<typeof setTimeout> | undefined
/** after a folder has opened under a still pointer, the next one waits for a move */
let sprung: { x: number; y: number } | null = null
let origin: number | null = null
let home: DOMRect | null = null
let gone: ReturnType<typeof setTimeout> | undefined

const calm = () => window.matchMedia('(prefers-reduced-motion: reduce)').matches

function onDown(e: PointerEvent) {
  if (press || e.button !== 0 || e.pointerType === 'touch' || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return
  const el = e.target as HTMLElement
  const row = el.closest<HTMLElement>(ITEM)
  if (!row?.dataset.key || el.closest(NOT_A_HANDLE)) return
  press = { key: row.dataset.key, x: e.clientX, y: e.clientY, id: e.pointerId }
  home = row.getBoundingClientRect()
  listen(true)
}

function start(e: PointerEvent) {
  const found = press && props.pick(press.key)
  if (!found) return end()
  clearGhost()
  item.value = found
  origin = props.here
  window.getSelection()?.removeAllRanges()
  document.documentElement.dataset.rowdrag = ''
  document.documentElement.setPointerCapture?.(e.pointerId)
  nextTick(() => { mark(); place() })
  tick()
}

function onMove(e: PointerEvent) {
  if (!press || e.pointerId !== press.id) return
  at = { x: e.clientX, y: e.clientY }
  // the button was let go where no one told us (another window over this one)
  if (!(e.buttons & 1)) return item.value ? cancel() : end()
  if (!item.value) {
    if (dragStarts(at.x - press.x, at.y - press.y)) start(e)
    return
  }
  e.preventDefault()
}

/** Once a frame: follow the pointer, ask what is under it, scroll at the window's edges. */
function tick() {
  if (!item.value || leaving.value) return
  const by = edgeScroll(at.y, window.innerHeight)
  if (by) window.scrollBy(0, by)
  place()
  look()
  frame = requestAnimationFrame(tick)
}

function place() {
  if (ghost.value) ghost.value.style.transform = `translate3d(${at.x + 14}px, ${at.y + 10}px, 0)`
}

/** The folder an element stands for: a row or card, a crumb, the sheet (the open folder). */
function folderOf(el: HTMLElement): DragOver {
  const drop = el.dataset.drop
  if (drop === 'here') return props.here
  if (drop === 'home') return 'home'
  if (drop) return Number(drop)
  return Number(el.dataset.key!.slice('folder-'.length))
}

function look() {
  const c = item.value!
  const hit = document.elementFromPoint(at.x, at.y)?.closest<HTMLElement>(TARGET) ?? null
  const el = hit && props.root?.contains(hit) ? hit : null
  const what = el ? folderOf(el) : null
  if (sprung && dragStarts(at.x - sprung.x, at.y - sprung.y)) { sprung = null; if (el === over) arm() }
  if (el === over && what === overWhat) return
  over?.removeAttribute('data-over')
  over = el
  overWhat = what
  clearTimeout(spring)
  ring.value = 0
  const v = dragVerdict(what, c, props.here)
  takes.value = v.drop
  // the sheet is a target only once another folder has been opened: its own says nothing
  if (v.drop || v.open) el?.setAttribute('data-over', v.drop ? 'drop' : 'open')
  const name = what === 'home' ? t('projectBrowser.rootCrumb') : what === null ? '' : props.folderName(what)
  hint.value = v.drop ? t('rowDrag.moveTo', { folder: name }) : v.open && el?.dataset.drop !== 'here' ? t('rowDrag.openFolder', { folder: name }) : ''
  if (typeof what === 'number' && el?.dataset.drop !== 'here') emit('ahead', what)
  arm()
}

function arm() {
  clearTimeout(spring)
  ring.value = 0
  const el = over
  const what = overWhat
  if (sprung || !el || el.dataset.drop === 'here' || !dragVerdict(what, item.value!, props.here).open) return
  ring.value = Date.now()
  spring = setTimeout(() => {
    sprung = { ...at }
    ring.value = 0
    el.removeAttribute('data-over')
    emit('open', what === 'home' ? null : (what as number))
  }, SPRING_MS)
}

/** The folders that can take it, lit; the row it left, faded. */
function mark() {
  const c = item.value
  if (!c || leaving.value || !props.root) return // released: nothing is marked any more
  for (const el of props.root.querySelectorAll<HTMLElement>(TARGET)) {
    if (el.dataset.drop !== 'here') el.toggleAttribute('data-can', dragVerdict(folderOf(el), c, props.here).drop)
  }
  for (const el of props.root.querySelectorAll<HTMLElement>(ITEM)) el.toggleAttribute('data-dragging', el.dataset.key === c.key)
}
watch(() => [props.here, props.count], () => {
  if (item.value && !leaving.value) document.documentElement.dataset.rowdrag = props.here === origin ? '' : 'away'
  overWhat = null
  mark()
}, { flush: 'post' })

function onUp(e: PointerEvent) {
  if (!press || e.pointerId !== press.id) return
  if (!item.value) return end()
  at = { x: e.clientX, y: e.clientY }
  cancelAnimationFrame(frame)
  look()
  noClick()
  const c = item.value
  if (takes.value && typeof overWhat === 'number') {
    const folder = overWhat
    finish('dropped')
    emit('drop', c.key, folder)
  } else cancel()
}

/** Nowhere to go: the ghost goes back to where it was taken, and so does the open folder. */
function cancel() {
  if (!item.value) return end()
  const moved = props.here !== origin
  finish('back')
  if (moved) emit('open', origin)
}

/** A drag ends on a click somewhere: that click opens nothing. */
function noClick() {
  const stop = (e: Event) => { e.stopPropagation(); e.preventDefault() }
  window.addEventListener('click', stop, { capture: true, once: true })
  setTimeout(() => window.removeEventListener('click', stop, { capture: true }), 0)
}

function finish(how: 'dropped' | 'back') {
  leaving.value = how
  cancelAnimationFrame(frame)
  end()
  const g = ghost.value
  if (g && how === 'back' && home && props.here === origin && !calm()) {
    g.style.transform = `translate3d(${home.left + 8}px, ${home.top}px, 0)`
  }
  gone = setTimeout(clearGhost, 220)
}

function clearGhost() {
  clearTimeout(gone)
  item.value = null
  leaving.value = ''
  hint.value = ''
  takes.value = false
}

function end() {
  press = null
  listen(false)
  clearTimeout(spring)
  ring.value = 0
  sprung = null
  over = null
  overWhat = null
  delete document.documentElement.dataset.rowdrag
  for (const el of props.root?.querySelectorAll('[data-can], [data-over], [data-dragging]') ?? []) {
    el.removeAttribute('data-can'); el.removeAttribute('data-over'); el.removeAttribute('data-dragging')
  }
}

function onKey(e: KeyboardEvent) {
  if (e.key !== 'Escape' || !item.value) return
  e.preventDefault()
  e.stopPropagation()
  // the button is still down: what its release does is nothing
  window.addEventListener('pointerup', noClick, { capture: true, once: true })
  cancel()
}
const onLost = () => { if (item.value && !leaving.value) cancel(); else if (!item.value) end() }
const noNativeDrag = (e: Event) => { if (press) e.preventDefault() }

let listening = false
function listen(on: boolean) {
  if (on === listening) return
  listening = on
  const to = on ? 'addEventListener' : 'removeEventListener'
  window[to]('pointermove', onMove as EventListener, { passive: false } as any)
  window[to]('pointerup', onUp as EventListener)
  window[to]('pointercancel', onLost)
  window[to]('blur', onLost)
  window[to]('keydown', onKey as EventListener, true)
  window[to]('dragstart', noNativeDrag, true)
}

watch(() => props.root, (now, was) => {
  was?.removeEventListener('pointerdown', onDown)
  now?.addEventListener('pointerdown', onDown)
})
onMounted(() => props.root?.addEventListener('pointerdown', onDown))
onBeforeUnmount(() => {
  props.root?.removeEventListener('pointerdown', onDown)
  cancelAnimationFrame(frame)
  end()
  clearGhost()
})
</script>

<template>
  <ClientOnly>
    <Teleport to="body">
      <div v-if="item" ref="ghost" class="rd-ghost" :class="[leaving, { takes }]" aria-hidden="true">
        <div class="rd-card">
          <span class="rd-icon">
            <component :is="item.icon" :size="16" />
            <svg v-if="ring" :key="ring" class="rd-ring" viewBox="0 0 30 30" :style="{ '--spring': `${SPRING_MS}ms` }">
              <circle cx="15" cy="15" r="13" pathLength="100" />
            </svg>
          </span>
          <span class="rd-words">
            <span class="rd-name">{{ item.name }}</span>
            <span v-if="hint" class="rd-hint">{{ hint }}</span>
          </span>
        </div>
      </div>
    </Teleport>
  </ClientOnly>
</template>

<style>
.rd-ghost { position: fixed; left: 0; top: 0; z-index: 500; pointer-events: none; will-change: transform; }
.rd-ghost .rd-card { /* `.rd-` is also the dialog of a run, and these rules are for the whole page */
  display: flex;
  align-items: center;
  gap: 9px;
  max-width: 320px;
  padding: 7px 14px 7px 7px;
  background: var(--panel);
  color: var(--text);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  box-shadow: var(--shadow-2);
  font-size: 13px;
  line-height: 1.3;
  transform-origin: 0 0;
  transition: border-color var(--dur-1) ease-out;
}
.rd-ghost.takes .rd-card { border-color: var(--accent); }
.rd-icon { position: relative; display: grid; place-items: center; flex: none; width: 30px; height: 30px; color: var(--muted); }
.rd-ghost.takes .rd-icon { color: var(--accent); }
.rd-ring { position: absolute; inset: 0; width: 30px; height: 30px; fill: none; stroke: var(--accent); stroke-width: 2.5; transform: rotate(-90deg); }
.rd-ring circle { stroke-dasharray: 100; stroke-dashoffset: 0; animation: rd-ring var(--spring) linear; }
@keyframes rd-ring { from { stroke-dashoffset: 100; } }
.rd-words { display: flex; flex-direction: column; min-width: 0; }
.rd-name { font-weight: 600; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.rd-ghost .rd-hint { font-size: 11.5px; color: var(--accent); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }

/* released: into the folder (it shrinks where the hand is), or home again */
.rd-ghost.dropped .rd-card { transform: scale(0.9); opacity: 0; transition: transform 160ms var(--ease-out), opacity 160ms ease-out; }
.rd-ghost.back { transition: transform 220ms var(--ease-out), opacity 220ms ease-out; opacity: 0.2; }

/* while dragging: one cursor, no text picked up, no card's detail popping under the ghost */
html[data-rowdrag], html[data-rowdrag] * { cursor: grabbing !important; user-select: none !important; }
html[data-rowdrag] .explore-cards .cdetail { display: none !important; }
/* an empty folder opened on the way is a small sheet: room to let go in it */
html[data-rowdrag="away"] [data-drop="here"] { min-height: 240px; }
[data-dragging] { opacity: 0.4; }
/* what can take it is lit; what the pointer is on answers */
tr[data-can] .kicon, li[data-can] .kicon { color: var(--accent) !important; }
li[data-can], .crumb[data-can] { outline: 1px dashed color-mix(in srgb, var(--accent) 60%, transparent); outline-offset: -1px; }
tr[data-can] > td:first-child { box-shadow: inset 2px 0 0 color-mix(in srgb, var(--accent) 60%, transparent); }
table.rows tr[data-over] > td { background: color-mix(in srgb, var(--accent) 20%, var(--panel)) !important; box-shadow: inset 0 1px 0 var(--accent), inset 0 -1px 0 var(--accent); }
table.rows tr[data-over] > td:first-child { box-shadow: inset 1px 0 0 var(--accent), inset 0 1px 0 var(--accent), inset 0 -1px 0 var(--accent); }
table.rows tr[data-over] > td:last-child { box-shadow: inset -1px 0 0 var(--accent), inset 0 1px 0 var(--accent), inset 0 -1px 0 var(--accent); }
tr[data-over] .asname { transform: scale(1.03); }
tr .asname { transform-origin: 0 50%; transition: transform 150ms var(--ease-out); }
li[data-over] { transform: scale(1.02); border-color: var(--accent) !important; background: color-mix(in srgb, var(--accent) 20%, var(--panel)) !important; }
li[data-key^="folder-"] { transition: transform 150ms var(--ease-out), background 0.12s, border-color 0.12s; }
.crumb[data-over] { background: color-mix(in srgb, var(--accent) 22%, var(--panel)); color: var(--text); outline: 1px solid var(--accent); transform: scale(1.06); }
.crumb { transition: transform 150ms var(--ease-out); }
[data-drop="here"][data-over="drop"] { outline: 2px dashed var(--accent); outline-offset: -5px; }

@media (prefers-reduced-motion: reduce) {
  tr[data-over] .asname, li[data-over], .crumb[data-over], .rd-ghost.dropped .rd-card { transform: none; }
  .rd-ghost.back { transition: opacity 150ms ease-out; opacity: 0; }
}
</style>
