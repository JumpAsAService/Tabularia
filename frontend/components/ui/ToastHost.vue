<script setup lang="ts">
// Rendering the toasts' queue (see composables/useToast.ts). Mounted once only in app.vue: it
// covers every page, the editor included.
// Their time stands still while they are under the pointer, hold the focus, or the tab is hidden.
// Three or more are a pile, which opens like a fan under the hand. One is thrown away to the
// right. Alt+N (or F8) goes to the newest from the keyboard, and back.
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch, nextTick, type ComponentPublicInstance } from 'vue'
import { useI18n } from 'vue-i18n'
import { CheckCircle2, XCircle, TriangleAlert, Info, X } from 'lucide-vue-next'
import { toastLeft, useToast, type Toast } from '~/composables/useToast'
import { PILE_FROM, toastSpots } from '~/composables/toastClock'

const { t } = useI18n()
const { toasts, said, held, dismiss, act, hold } = useToast()
const mac = ref(false) // read once in the browser: it names the chords

const icons = { success: CheckCircle2, error: XCircle, warning: TriangleAlert, info: Info }
const root = ref<HTMLElement | null>(null)

// ── the pile ──
const heights = reactive(new Map<number, number>())
const cardEls = new Map<number, HTMLElement>()
let sizes: ResizeObserver | null = null
function keepCard(id: number, el: Element | ComponentPublicInstance | null) {
  const card = el as HTMLElement | null
  if (card === (cardEls.get(id) ?? null)) return
  const was = cardEls.get(id)
  if (was) sizes?.unobserve(was)
  if (!card) { cardEls.delete(id); return }
  cardEls.set(id, card)
  sizes?.observe(card)
}

const over = ref(false)
const inside = ref(false) // the focus is in the toasts
const open = computed(() => over.value || inside.value)
const layout = computed(() => toastSpots(toasts.value.map((x) => heights.get(x.id) ?? 42), open.value))
const piled = computed(() => toasts.value.length >= PILE_FROM && !open.value)

let leaving: ReturnType<typeof setTimeout> | undefined
function enter() { clearTimeout(leaving); over.value = true; hold('hover', true) }
// a moment's grace: a pointer crossing a corner does not close the fan
function leave() {
  clearTimeout(leaving)
  leaving = setTimeout(() => { over.value = false; hold('hover', false) }, 120)
}
// only the keyboard's focus is someone reading: a button pressed with the mouse keeps a focus
// of its own, and held every toast's time still until a click elsewhere
function focusIn(e: FocusEvent) {
  if (!(e.target as HTMLElement).matches(':focus-visible')) return
  inside.value = true
  hold('focus', true)
}
function focusOut(e: FocusEvent) {
  if (root.value?.contains(e.relatedTarget as Node | null)) return
  inside.value = false
  hold('focus', false)
}

// ── the keyboard ──
let cameFrom: HTMLElement | null = null
const firstControl = (id: number) => cardEls.get(id)?.querySelector<HTMLElement>('.tact, .tx')
function goBack() {
  const to = cameFrom
  cameFrom = null
  if (to?.isConnected) to.focus()
  // nothing to go back to (the page itself): the focus must not stay on a toast that is leaving
  if (root.value?.contains(document.activeElement)) (document.activeElement as HTMLElement).blur()
}
function onKey(e: KeyboardEvent) {
  const reach = e.code === 'F8' || (e.code === 'KeyN' && e.altKey && !e.ctrlKey && !e.metaKey && !e.shiftKey)
  if (!reach || e.defaultPrevented || !toasts.value.length) return
  // F8 writes nothing, so it works from a field too; Alt+N on a Mac is a letter being typed
  if (e.code !== 'F8' && (e.target as HTMLElement | null)?.closest?.('input, textarea, select, [contenteditable="true"]')) return
  e.preventDefault()
  if (root.value?.contains(document.activeElement)) { goBack(); return }
  cameFrom = document.activeElement as HTMLElement | null
  firstControl(toasts.value[toasts.value.length - 1].id)?.focus()
}
/** Closing (or acting on) a toast from the keyboard keeps the keyboard somewhere; with the
 *  mouse the focus is let go, or it would sit on a card that is leaving. */
function leaveFocus(id: number, byKey: boolean) {
  if (!cardEls.get(id)?.contains(document.activeElement)) return
  if (!byKey) { (document.activeElement as HTMLElement).blur(); return }
  const next = [...toasts.value].reverse().find((x) => x.id !== id)
  if (next) firstControl(next.id)?.focus()
  else goBack()
}
function close(id: number, byKey: boolean) { leaveFocus(id, byKey); dismiss(id) }
function doIt(toast: Toast, byKey: boolean, second = false) {
  if (!toast.actionKeeps || second) leaveFocus(toast.id, byKey)
  act(toast.id, second)
  // the owner of a kept toast has taken it away: the keyboard goes back where it was
  if (toast.actionKeeps && !toasts.value.some((x) => x.id === toast.id) && root.value?.contains(document.activeElement)) {
    if (byKey) goBack()
    else (document.activeElement as HTMLElement).blur()
  }
}
const chord = (keys: string) => keys.replace('mod+', mac.value ? '⌘' : 'Ctrl ').toUpperCase().replace('CTRL', 'Ctrl')

// a toast that goes under the pointer or with the focus sends no «leave»: nothing must stay held
watch(() => toasts.value.length, async (n) => {
  await nextTick()
  if (!n) { clearTimeout(leaving); over.value = false; hold('hover', false) }
  if (inside.value && (!n || !root.value?.contains(document.activeElement))) { inside.value = false; hold('focus', false) }
  for (const id of [...heights.keys()]) if (!toasts.value.some((x) => x.id === id)) heights.delete(id)
})

// ── thrown away with the hand ──
const drag = reactive({ id: 0, x: 0 })
let from = { x: 0, at: 0, moved: false, pointer: -1 }
function down(e: PointerEvent, id: number) {
  if (e.button !== 0 || (e.target as HTMLElement).closest('button')) return
  from = { x: e.clientX, at: e.timeStamp, moved: false, pointer: e.pointerId }
  drag.id = id
  drag.x = 0
}
function move(e: PointerEvent, id: number) {
  if (drag.id !== id || e.pointerId !== from.pointer) return
  const dx = e.clientX - from.x
  if (!from.moved) {
    if (Math.abs(dx) < 6) return
    from.moved = true
    ;(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
    hold('drag', true)
  }
  drag.x = dx > 0 ? dx : dx / 8 // to the left it resists
}
function up(e: PointerEvent, id: number) {
  if (drag.id !== id || e.pointerId !== from.pointer) return
  const fast = drag.x / Math.max(1, e.timeStamp - from.at)
  from.pointer = -1
  drag.id = 0
  hold('drag', false)
  // far enough, or a flick: it leaves from where the hand left it
  if (from.moved && e.type === 'pointerup' && (drag.x > 110 || (drag.x > 30 && fast > 0.5))) {
    cardEls.get(id)?.parentElement?.style.setProperty('--tx', '115%')
    close(id, false)
  }
}
function clicked(id: number) {
  if (from.moved) { from.moved = false; return } // the end of a drag, not a click
  close(id, false)
}

// ── reduced motion: the thread becomes a count of the seconds ──
const calm = ref(false)
const left = reactive(new Map<number, number>())
let query: MediaQueryList | null = null
let tick: ReturnType<typeof setInterval> | undefined
const readCalm = () => { calm.value = !!query?.matches }
const count = () => { for (const x of toasts.value) left.set(x.id, Math.ceil(toastLeft(x.id) / 1000)) }
watch(() => calm.value && toasts.value.some((x) => x.ttl), (on) => {
  clearInterval(tick)
  if (on) { count(); tick = setInterval(count, 250) }
})
watch(() => toasts.value, () => { if (calm.value) count() })

const onVisibility = () => hold('hidden', document.visibilityState === 'hidden')
onMounted(() => {
  mac.value = /Mac|iP(hone|ad)/.test(navigator.platform)
  sizes = new ResizeObserver(() => {
    for (const [id, el] of cardEls) if (el.offsetHeight) heights.set(id, el.offsetHeight)
  })
  for (const el of cardEls.values()) sizes.observe(el)
  query = window.matchMedia('(prefers-reduced-motion: reduce)')
  readCalm()
  query.addEventListener('change', readCalm)
  document.addEventListener('keydown', onKey)
  document.addEventListener('visibilitychange', onVisibility)
})
onBeforeUnmount(() => {
  sizes?.disconnect()
  query?.removeEventListener('change', readCalm)
  document.removeEventListener('keydown', onKey)
  document.removeEventListener('visibilitychange', onVisibility)
  clearTimeout(leaving)
  clearInterval(tick)
})

function slotStyle(i: number, toast: Toast) {
  const s = layout.value.spots[i]
  if (!s) return {}
  return {
    '--ty': `${s.y}px`,
    ...(drag.id === toast.id ? { '--tx': `${drag.x}px`, opacity: Math.max(0.3, 1 - Math.max(0, drag.x) / 320) } : {}),
    scale: String(s.scale),
    clipPath: `inset(-32px -32px ${s.clip || -32}px -32px)`,
  }
}
</script>

<template>
  <Teleport to="body">
    <section
      ref="root"
      class="toasts"
      :class="{ piled, held, open, many: toasts.length > 1 }"
      :style="{ height: `${layout.height}px` }"
      :aria-label="t('toastLive.region')"
      @mouseenter="enter"
      @mouseleave="leave"
      @focusin="focusIn"
      @focusout="focusOut"
    >
      <p class="sr-only" role="status">{{ said }}</p>
      <TransitionGroup name="toast" tag="div" aria-live="polite" :duration="{ enter: 340, leave: 220 }">
        <div
          v-for="(toast, i) in toasts"
          :key="toast.id"
          class="tslot"
          :class="{ behind: layout.spots[i]?.behind, gone: layout.spots[i]?.gone, dragged: drag.id === toast.id }"
          :style="slotStyle(i, toast)"
        >
          <div
            :ref="(el) => keepCard(toast.id, el)"
            class="toast"
            :class="[toast.kind, { two: toast.alsoLabel }]"
            @click="clicked(toast.id)"
            @keydown.esc.stop.prevent="close(toast.id, true)"
            @pointerdown="down($event, toast.id)"
            @pointermove="move($event, toast.id)"
            @pointerup="up($event, toast.id)"
            @pointercancel="up($event, toast.id)"
          >
            <component :is="icons[toast.kind]" :size="16" class="ticon" aria-hidden="true" />
            <span class="tmsg">{{ toast.message }}</span>
            <button v-if="toast.actionLabel" type="button" class="tact" :aria-keyshortcuts="toast.actionKeys ? 'Control+Z Meta+Z' : 'Alt+N F8'" :title="t('toastLive.reach')" @click.stop="doIt(toast, $event.detail === 0)">
              {{ toast.actionLabel }}<kbd v-if="toast.actionKeys" class="tkbd" aria-hidden="true">{{ chord(toast.actionKeys) }}</kbd>
            </button>
            <button v-if="toast.alsoLabel" type="button" class="tact" @click.stop="doIt(toast, $event.detail === 0, true)">{{ toast.alsoLabel }}</button>
            <span v-if="toast.actionLabel" class="sr-only">{{ t('toastLive.reach') }}</span>
            <span v-if="calm && toast.ttl" class="tsecs" aria-hidden="true">{{ t('toastLive.seconds', { n: left.get(toast.id) ?? 0 }) }}</span>
            <button type="button" class="tx" :title="t('toastHost.dismiss')" :aria-label="t('toastHost.dismiss')" @click.stop="close(toast.id, $event.detail === 0)"><X :size="13" /></button>
            <span v-if="!calm && toast.ttl" :key="`run ${toast.seq}`" class="tbar" :style="{ animationDuration: `${toast.ttl}ms` }" aria-hidden="true" />
          </div>
        </div>
      </TransitionGroup>
    </section>
  </Teleport>
</template>

<style scoped>
/* The column is only a frame: each card is placed from its foot, so a pile, a fan and a card that
   leaves are all the same thing, a change of `translate` and `scale` */
.toasts {
  position: fixed;
  bottom: 18px;
  right: 18px;
  z-index: 3000;
  width: min(430px, calc(100vw - 36px));
  pointer-events: none;
}
.tslot {
  position: absolute;
  right: 0;
  bottom: 0;
  display: flex;
  justify-content: flex-end;
  width: 100%;
  translate: var(--tx, 0px) var(--ty, 0px);
  transform-origin: 50% 100%;
  transition: translate 220ms var(--ease-out), scale 220ms var(--ease-out), clip-path 220ms var(--ease-out), opacity var(--dur-2) ease-out;
}
/* the gap under a card of the open column belongs to it: the pointer crosses without leaving */
.tslot::after { content: ''; position: absolute; left: 0; right: 0; top: 100%; height: 8px; }
.tslot:last-child::after { content: none; }
.tslot.dragged { transition: none; }
.toast {
  position: relative;
  display: flex;
  align-items: flex-start;
  gap: 9px;
  max-width: 100%;
  overflow: hidden;
  padding: 10px 12px;
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  box-shadow: var(--shadow-2);
  cursor: pointer;
  font-size: 13px;
  pointer-events: auto;
  touch-action: pan-y;
  user-select: none;
}
/* several cards are all as wide as the frame, or their edges would not line up */
.many .toast { width: 100%; }
.toast > * { transition: opacity var(--dur-2) ease-out; }
.behind .toast > * { opacity: 0; }
.gone { opacity: 0; }
.gone .toast { pointer-events: none; }
.toast.success { border-color: rgba(110, 231, 183, 0.45); }
.toast.success .ticon, .toast.success .tbar { color: var(--accent-2); }
.toast.error { border-color: rgba(255, 107, 107, 0.5); }
.toast.error .ticon, .toast.error .tbar { color: var(--danger); }
.toast.warning { border-color: color-mix(in srgb, var(--op-rows, #f59e0b) 45%, transparent); }
.toast.warning .ticon, .toast.warning .tbar { color: var(--op-rows, #f59e0b); }
.toast.info .ticon, .toast.info .tbar { color: var(--accent); }
.ticon { flex: none; margin-top: 1px; }
/* two things to do: they take a line of their own, or the words would stand in a narrow column */
.toast.two { flex-wrap: wrap; }
.two .tmsg { flex-basis: calc(100% - 56px); }
.two .tact { order: 1; margin: 0; }
.two .tact:first-of-type { margin-left: 25px; }
.two .tx { position: absolute; top: 9px; right: 8px; }
.tmsg { flex: 1; line-height: 1.35; overflow-wrap: anywhere; }
/* the action takes no height of its own: a toast with one is as tall as one without */
.tact {
  flex: none;
  margin: -3px 0;
  padding: 2px 9px;
  font-size: 12.5px;
  font-weight: 600;
  line-height: 1.5;
  color: var(--accent);
  background: var(--tint-accent);
  border: 1px solid color-mix(in srgb, var(--accent) 35%, transparent);
}
/* the chord that does the same, where there is a keyboard to have it */
.tkbd { margin-left: 7px; font: inherit; font-size: 11px; font-weight: 500; opacity: 0.65; }
@media (hover: none) { .tkbd { display: none; } }
.tact:hover { border-color: var(--accent); box-shadow: none; }
.tact:active { transform: scale(0.96); }
.tsecs { flex: none; color: var(--muted); font-size: 12px; font-variant-numeric: tabular-nums; }
.tx {
  flex: none;
  padding: 1px 5px;
  background: transparent;
  border: none;
  color: var(--muted);
}
.tx:hover { color: var(--text); box-shadow: none; }

/* the thread: the time that is left, standing still while it is held */
.tbar {
  position: absolute;
  left: 0;
  right: 0;
  bottom: 0;
  height: 2px;
  background: currentColor;
  opacity: 0.75;
  transform-origin: 0 50%;
  animation: toast-run linear forwards;
}
.held .tbar { animation-play-state: paused; }
@keyframes toast-run { to { transform: scaleX(0); } }

/* in from the right edge the stack hugs, and out through the same edge, faster */
.tslot.toast-enter-from { --tx: 110%; opacity: 0; }
.tslot.toast-enter-active { transition: translate 340ms var(--ease-out), scale 220ms var(--ease-out), opacity 100ms ease-out; }
.tslot.toast-leave-active { transition: translate 220ms ease-out, opacity 200ms ease-out; }
.tslot.toast-leave-active .toast { pointer-events: none; }
.tslot.toast-leave-to { --tx: 115%; opacity: 0; }

@media (prefers-reduced-motion: reduce) {
  .tslot { transition: opacity 120ms ease-out; }
  .tslot.toast-enter-active, .tslot.toast-leave-active { transition: opacity 120ms ease-out; }
  .tslot.toast-enter-from, .tslot.toast-leave-to { --tx: 0px; }
  .tact:active { transform: none; }
}
</style>
