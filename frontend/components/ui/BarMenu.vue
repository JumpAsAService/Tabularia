<script setup lang="ts">
// The panel under the top bar's menus (Analysis, Scripting, Administration): one for all of them.
// It opens from the button that is pressed; with it open the pointer that rests on another menu's
// button takes it there, and ← → do the same from the keyboard. From a key, and with reduced motion,
// it is there and gone at once. The buttons are the bar's own (components/AppShell.vue).
import { computed, nextTick, onBeforeUnmount, ref, watch, type Component } from 'vue'
import { byHand } from '~/composables/lastPress'
import { goesDown, INTENT_MS, slidePanel } from '~/composables/menuSlide'
import { pointBar } from '~/composables/slideMark'

export interface BarMenuLink { to: string; label: string; icon: Component; keys: string }
export interface BarMenuEntry { menu: string; label: string; links: BarMenuLink[] }

const props = defineProps<{
  menus: BarMenuEntry[]
  /** the button of a menu, in the bar */
  button: (menu: string) => HTMLElement | undefined
  /** the row of the bar's items, which scrolls when it is crowded */
  row: HTMLElement | null
  /** the place one is in */
  here: string
}>()
const emit = defineEmits<{ ahead: [to: string] }>()
const open = defineModel<string | null>({ default: null })

const panel = ref<HTMLElement | null>(null)
const outline = ref<HTMLElement | null>(null)
const list = ref<HTMLElement | null>(null)
const current = computed(() => props.menus.find((m) => m.menu === open.value))

// ── where it is ──
// On the body: the bar scrolls, and would clip it.
const style = ref<Record<string, string>>({})
const below = ref('52px')
function place() {
  const at = open.value ? props.button(open.value)?.getBoundingClientRect() : undefined
  if (!at || !panel.value) return
  // at the button's left, but never off screen on the right
  const left = Math.max(8, Math.min(at.left, window.innerWidth - panel.value.offsetWidth - 8))
  style.value = { left: `${left}px`, top: `${at.bottom + 6}px`, '--from': `${at.left + at.width / 2 - left}px` }
  below.value = `${at.bottom}px`
}

// ── it opens, moves and closes ──
const used = ref(false) // nothing of it is on the page before the first opening
const moves = ref(false)
let stop: (() => void) | undefined
/** It came here for the pointer that rested on the button: the click that follows does not close it. */
let rested: string | null = null

watch(open, async (now, was) => {
  moves.value = byHand()
  forget()
  if (now !== rested) rested = null
  if (!now) return listen(false)
  used.value = true
  listen(true)
  const from = was && moves.value ? outline.value?.getBoundingClientRect() : undefined
  const old = from ? list.value?.cloneNode(true) as HTMLElement : undefined
  stop?.()
  await nextTick()
  place()
  await nextTick()
  if (from && old && outline.value && list.value) stop = slidePanel(outline.value, list.value, old, from)
  item(0)
}, { flush: 'pre' })

function toggle(menu: string) {
  if (open.value === menu && rested === menu) { rested = null; return }
  open.value = open.value === menu ? null : menu
}
function close(refocus = false) {
  const was = open.value
  open.value = null
  if (refocus && was) props.button(was)?.focus({ preventScroll: true })
}

// ── the pointer on the bar, with a menu open ──
let over: string | null = null
let at = { x: 0, y: 0 }
let resting: ReturnType<typeof setTimeout> | undefined
function forget() { clearTimeout(resting); over = null }
function onMove(e: PointerEvent) {
  if (e.pointerType !== 'mouse') return
  const on = props.menus.find((m) => props.button(m.menu)?.contains(e.target as Node))?.menu ?? null
  const down = goesDown(e.clientX - at.x, e.clientY - at.y)
  at = { x: e.clientX, y: e.clientY }
  if (!on || on === open.value) return forget()
  if (on === over && !down) return
  clearTimeout(resting)
  over = on
  resting = setTimeout(() => { if (open.value) { rested = on; open.value = on } }, INTENT_MS)
}
// A press on the rest of the bar closes it and does what it says; on the page (the veil) it only closes it.
function onPress(e: PointerEvent) {
  const el = e.target as Element | null
  if (!el?.closest?.('.topbar') || props.menus.some((m) => props.button(m.menu)?.contains(el))) return
  close()
}
let listening = false
function listen(on: boolean) {
  if (on === listening) return
  listening = on
  const f = on ? 'addEventListener' : 'removeEventListener'
  document[f]('pointermove', onMove as EventListener, { passive: true })
  document[f]('pointerdown', onPress as EventListener, true)
  window[f]('resize', place)
  props.row?.[f]('scroll', place, { passive: true })
}
onBeforeUnmount(() => { forget(); stop?.(); listen(false) })

// ── the keys: a real menu (role=menu) ──
const entries = () => [...(list.value?.querySelectorAll<HTMLElement>('[role="menuitem"]') ?? [])]
function item(i: number) {
  const all = entries()
  if (all.length) all[(i + all.length) % all.length]!.focus({ preventScroll: true })
}
function beside(step: 1 | -1) {
  const i = props.menus.findIndex((m) => m.menu === open.value), n = props.menus.length
  if (n > 1) open.value = props.menus[(i + step + n) % n]!.menu
}
function onKey(e: KeyboardEvent) {
  const i = entries().indexOf(document.activeElement as HTMLElement)
  const act = {
    ArrowDown: () => item(i + 1),
    ArrowUp: () => item(i - 1),
    ArrowRight: () => beside(1),
    ArrowLeft: () => beside(-1),
    Home: () => item(0),
    End: () => item(-1),
    Escape: () => close(true),
  }[e.key]
  if (act) { e.preventDefault(); act() } else if (e.key === 'Tab') close(true) // and Tab goes on from the button
}

defineExpose({ toggle, close })
</script>

<template>
  <Teleport v-if="used" to="body">
    <div v-if="open" class="menu-veil" :style="{ top: below }" @click="close()" />
    <Transition name="pop" appear :css="moves">
      <div v-if="open" ref="panel" class="barmenu" role="menu" :aria-label="current?.label" :style="style" @keydown="onKey" @pointerdown.capture="pointBar">
        <div ref="outline" class="menu outline" aria-hidden="true" />
        <div ref="list" class="list" role="none">
          <NuxtLink
            v-for="l in current?.links"
            :key="l.to"
            v-intent="() => emit('ahead', l.to)"
            :to="l.to"
            class="menu-item"
            :class="{ on: here === l.to }"
            role="menuitem"
            :aria-keyshortcuts="l.keys"
            @click="close()"
          >
            <component :is="l.icon" :size="14" /> {{ l.label }}
            <span class="mkeys" aria-hidden="true"><kbd v-for="k in l.keys.split(' ')" :key="k">{{ k }}</kbd></span>
          </NuxtLink>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<style scoped>
/* under the bar: its other buttons are one press away */
.menu-veil { position: fixed; inset: 0; z-index: 200; }
.barmenu { position: fixed; z-index: 201; min-width: 210px; transform-origin: var(--from, 0) top; }
/* the surface of the settings' panel; its class is what the finishes know it by */
.outline { position: absolute; inset: 0; background: var(--panel); border: 1px solid var(--border); border-radius: var(--radius); box-shadow: var(--shadow-2); transform-origin: 0 0; }
.list { position: relative; display: flex; flex-direction: column; gap: 6px; padding: 5px; }
.menu-item {
  display: flex; align-items: center; justify-content: flex-start; gap: 8px; width: 100%; padding: 7px 9px;
  border-radius: var(--radius-small); font-size: 13px; color: var(--text); text-decoration: none;
}
.menu-item:hover { background: var(--panel-2); }
.menu-item.on { background: var(--tint-accent); color: var(--accent-hi); }
/* the keys that lead to the place, at the item's right (as the list of keys writes them) */
.mkeys { margin-left: auto; padding-left: 14px; display: inline-flex; gap: 3px; }
.mkeys kbd {
  min-width: 17px; padding: 0 4px; font: 500 10.5px/16px ui-monospace, SFMono-Regular, Menlo, monospace; text-align: center;
  color: var(--muted); background: var(--panel-2); border: 1px solid var(--border); border-radius: 4px;
}
.menu-item.on .mkeys kbd { color: var(--accent-hi); border-color: color-mix(in srgb, var(--accent) 35%, var(--border)); }
.pop-enter-active { transform-origin: var(--from, 0) top; }
@media (prefers-reduced-motion: no-preference) { .pop-enter-from { transform: scale(0.96); } }
</style>
