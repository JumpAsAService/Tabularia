<script setup lang="ts">
// The letters «g» waits for, on the bar: over each item's icon its own, and the places inside a
// closed menu in a list hung from its title. They come only after a pause (composables/goLetters.ts):
// who knows the letters never sees them. One layer over the bar, measured when it shows: nothing of
// the bar moves for it. Said by «?», the list of the keys, to a screen reader: here it is hidden.
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { goLetters, hangLists, letterInSight, type LetterPlace } from '~/composables/goLetters'

const props = defineProps<{
  /** the bar's items in their order: a place, or a menu with its places */
  items: (LetterPlace | { places: LetterPlace[] })[]
  home?: LetterPlace
  /** the row of the items, which scrolls when it is crowded */
  row: HTMLElement | null
}>()

interface Badge { key: string; x: number; y: number; big?: boolean }
interface Hung { x: number; places: LetterPlace[] }
const badges = ref<Badge[]>([])
const lists = ref<Hung[]>([])
const top = ref(0)
const layer = ref<HTMLElement | null>(null)
const { shown, lit } = goLetters

async function place() {
  const row = props.row
  if (!row) return
  const seen = row.getBoundingClientRect()
  const out: Badge[] = []
  const hung: Hung[] = []
  const hidden: LetterPlace[] = []
  const middle = (r: DOMRect) => ({ x: r.left + r.width / 2, y: r.top + r.height / 2 })
  const brand = row.parentElement?.querySelector('.brand svg')?.getBoundingClientRect()
  if (props.home && brand) out.push({ key: props.home.key, big: true, ...middle(brand) }) // as big as the mark it covers
  const links = row.querySelectorAll<HTMLElement>('.navlink')
  props.items.forEach((item, i) => {
    const icon = links[i]?.querySelector('svg')?.getBoundingClientRect()
    if (!icon) return
    const places = 'places' in item ? item.places : [item]
    if (!letterInSight(icon, seen)) hidden.push(...places)
    else if ('places' in item) hung.push({ x: links[i]!.getBoundingClientRect().left + 4, places })
    else out.push({ key: item.key, ...middle(icon) })
  })
  // what is scrolled out of a crowded bar has its letters too, at the row's end
  if (hidden.length) hung.push({ x: seen.right, places: hidden })
  badges.value = out
  lists.value = hung
  top.value = row.parentElement!.getBoundingClientRect().bottom + 6
  await nextTick()
  const widths = [...(layer.value?.querySelectorAll<HTMLElement>('.go-list') ?? [])].map((el) => el.offsetWidth)
  hangLists(hung.map((h) => h.x), widths, window.innerWidth).forEach((x, i) => { if (lists.value[i]) lists.value[i]!.x = x })
}
// anything but a letter ends the wait: a press, a window that changes or is left
const gone = () => goLetters.end()
const ENDS = ['pointerdown', 'resize', 'blur', 'wheel'] as const
const listen = (on: boolean) => ENDS.forEach((e) => (on ? window.addEventListener(e, gone, { capture: true, passive: true }) : window.removeEventListener(e, gone, { capture: true })))
watch(shown, (on) => { listen(on); if (on) place() })

let left: (() => void) | undefined
onMounted(() => { left = goLetters.bar() })
onBeforeUnmount(() => { listen(false); left?.() })
</script>

<template>
  <Transition name="go">
    <div v-if="shown" ref="layer" class="go-layer" aria-hidden="true">
      <kbd v-for="b in badges" :key="b.key" class="go-key" :class="{ lit: lit === b.key, big: b.big }" :style="{ left: `${b.x}px`, top: `${b.y}px` }">{{ b.key }}</kbd>
      <div v-for="(l, i) in lists" :key="i" class="go-list" :style="{ left: `${l.x}px`, top: `${top}px` }">
        <span v-for="p in l.places" :key="p.key" :class="{ lit: lit === p.key }"><kbd class="go-key" :class="{ lit: lit === p.key }">{{ p.key }}</kbd>{{ p.label }}</span>
      </div>
    </div>
  </Transition>
</template>

<style scoped>
.go-layer { position: fixed; inset: 0; z-index: 120; pointer-events: none; }
.go-key {
  display: grid; place-items: center; width: 20px; height: 20px; font: 600 12px/1 ui-monospace, SFMono-Regular, Menlo, monospace;
  color: var(--text); background: var(--panel); border: 1px solid var(--accent); border-radius: 5px; box-shadow: var(--shadow-1);
}
.go-layer > .go-key { position: absolute; translate: -50% -50%; }
.go-key.big { width: 30px; height: 30px; font-size: 15px; border-radius: 7px; }
.go-list {
  position: absolute; display: grid; gap: 5px; padding: 8px 12px 8px 8px; white-space: nowrap; font-size: 12.5px; color: var(--text);
  background: var(--panel); border: 1px solid var(--border); border-radius: var(--radius-control); box-shadow: var(--shadow-2);
}
.go-list > span { display: flex; align-items: center; gap: 8px; color: var(--muted); }
.go-list > .lit { color: var(--text); }
.go-list .go-key { border-color: var(--border); box-shadow: none; }
.go-key.lit, .go-list .go-key.lit { color: var(--on-accent); background: var(--accent); border-color: var(--accent); }

.go-enter-active { transition: opacity 120ms ease-out, transform 120ms cubic-bezier(0.16, 1, 0.3, 1); }
.go-leave-active { transition: opacity 100ms ease-out; }
.go-enter-from { opacity: 0; transform: translateY(-4px); }
.go-leave-to { opacity: 0; }
@media (prefers-reduced-motion: reduce) { .go-enter-from { transform: none; } }
</style>
