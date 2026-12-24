<script setup lang="ts">
// A tile as large as the window, over the dashboard: the same numbers, clicks and time as its place,
// with room for every name and more rows. Opened with a pointer it grows from that place and goes back
// to it (composables/dashboardExpand.ts); from the keyboard, E and Esc, it is there and gone at once;
// with reduced motion it only fades.
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Clock, X } from 'lucide-vue-next'
import { useDialogA11y } from '~/composables/useDialogA11y'
import { GROW_MS, SHRINK_MS, growFrames } from '~/composables/dashboardExpand'
import { clockOf } from '~/composables/screenCache'
import { useFormat } from '~/composables/useFormat'

const props = defineProps<{
  title: string
  /** when the numbers were read, and whether they are those of the last visit */
  read?: string | null
  before?: boolean
  /** the tile's place, asked again at closing: the page may have moved */
  place: () => HTMLElement | null
  /** opened with a pointer */
  moving: boolean
}>()
const emit = defineEmits<{ (e: 'closed'): void }>()

const { t, locale } = useI18n()
const fmtx = useFormat()
const card = ref<HTMLElement | null>(null)
const veil = ref<HTMLElement | null>(null)
const closing = ref(false)
const when = computed(() => {
  if (!props.read) return ''
  return props.before
    ? t('recall.numbers', { time: clockOf(props.read, locale.value) })
    : t('dashboard.dataFrom', { time: fmtx.dateTime(props.read, { seconds: true }) })
})

const still = () => window.matchMedia?.('(prefers-reduced-motion: reduce)').matches
const EASE = 'cubic-bezier(0.32, 0.72, 0, 1)'

/** `out`: towards the tile. Resolves when it is there. */
function move(out: boolean, ms: number): Promise<unknown> {
  const panel = card.value
  const tile = props.place()?.getBoundingClientRect()
  if (!panel?.animate || !tile) return Promise.resolve()
  const fade = [{ opacity: 0 }, { opacity: 1 }]
  const order = <T>(frames: T[]) => (out ? [...frames].reverse() : frames)
  const timing: KeyframeAnimationOptions = { duration: ms, easing: EASE, fill: out ? 'forwards' : 'none' }
  veil.value?.animate(order(fade), timing)
  if (still()) return panel.animate(order(fade), timing).finished
  const { from, to } = growFrames(tile, panel.getBoundingClientRect(), parseFloat(getComputedStyle(panel).borderTopLeftRadius) || 0)
  return panel.animate(order([from, to]), timing).finished
}

// the second click of a double click on the button lands on what has just opened: on the veil it
// would close it again, on a chart it would filter by a bar nobody aimed at
const SETTLED_MS = 450
const openedAt = performance.now()
function secondClick(e: MouseEvent) {
  if (e.detail < 2 || performance.now() - openedAt > SETTLED_MS) return
  e.stopPropagation()
  e.preventDefault()
}

function close(moving: boolean) {
  if (closing.value) return
  closing.value = true
  // the page behind may have been scrolled meanwhile: its place comes back in sight, to go back to
  props.place()?.scrollIntoView?.({ block: 'nearest' })
  if (!moving) return emit('closed')
  move(true, SHRINK_MS).finally(() => emit('closed'))
}
// Esc is the keyboard's: gone at once. The owner gives the focus back, once the tile is there to take it.
useDialogA11y(card, () => !closing.value, () => close(false), { comesBack: () => false })

onMounted(() => { if (props.moving) move(false, GROW_MS) })
onBeforeUnmount(() => { closing.value = true })
</script>

<template>
  <Teleport to="body">
    <div class="tx" :class="{ closing }" @click.capture="secondClick">
      <div ref="veil" class="tx-veil" aria-hidden="true" @click="close(true)" />
      <div ref="card" class="tx-card" role="dialog" aria-modal="true" tabindex="-1" :aria-label="$t('tileZoom.dialog', { title })">
        <header class="tx-head">
          <h2 :title="title">{{ title }}</h2>
          <span v-if="when" class="tx-when"><Clock :size="13" aria-hidden="true" /> {{ when }}</span>
          <button type="button" class="tx-close" :title="$t('tileZoom.closeTitle')" :aria-label="$t('tileZoom.close')" @click="close($event.detail > 0)">
            <X :size="15" aria-hidden="true" />
          </button>
        </header>
        <div class="tx-body"><slot /></div>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
/* over the wall (full screen) as over the page */
.tx { position: fixed; inset: 0; z-index: 320; display: grid; place-items: center; }
/* on its way back it is no longer in anyone's way */
.tx.closing { pointer-events: none; }
.tx-veil { position: absolute; inset: 0; background: color-mix(in srgb, #000 52%, transparent); overscroll-behavior: contain; }
.tx-card {
  position: relative; display: flex; flex-direction: column; box-sizing: border-box; width: min(1180px, calc(100vw - 40px)); height: min(760px, calc(100dvh - 40px));
  background: var(--panel); border: 1px solid var(--border); border-radius: var(--radius); box-shadow: var(--shadow-3, var(--shadow-2)); color: var(--text); outline: none; overflow: hidden;
}
.tx-card:focus-visible { border-color: var(--accent); }
.tx-head { display: flex; align-items: center; gap: 12px; padding: 10px 10px 8px 16px; border-bottom: 1px solid var(--border-soft); min-width: 0; }
.tx-head h2 { margin: 0; flex: 1; min-width: 0; font-size: 15px; font-weight: 600; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.tx-when { display: inline-flex; align-items: center; gap: 5px; font-size: 12px; color: var(--muted); font-variant-numeric: tabular-nums; white-space: nowrap; }
.tx-close { display: inline-flex; padding: 5px; min-height: 0; flex-shrink: 0; }
.tx-body { flex: 1; min-height: 0; display: flex; flex-direction: column; }
/* the tile inside is the card's content, not a card */
.tx-body :deep(.tile) { flex: 1; border: 0; border-radius: 0; box-shadow: none; background: transparent; padding: 14px 16px; }
@media (max-width: 700px) { .tx-when { display: none; } }
</style>
