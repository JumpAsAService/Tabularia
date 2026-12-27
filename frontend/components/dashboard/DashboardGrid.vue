<script setup lang="ts">
// The grid: 12 columns on a wide screen, 6 on a medium one, one on a phone
// (composables/dashboardGrid.ts says where each tile goes). The page's order is the reading order,
// so the keyboard and a screen reader go through the tiles as the eye does. The width is the
// window's: the breakpoints are asked of the browser, which says when one is crossed, so
// resizing costs nothing in between.
//
// A tile hidden or shown again by its condition makes the others slide (composables/boardSlide.ts).
//
// In the viewer (`expandable`) one tile at a time can be as large as the window: its button, or E on the
// tile under the pointer or the focus.
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useKeyGroups } from '~/composables/useKeyHelp'
import DashboardTile from '~/components/dashboard/DashboardTile.vue'
import TileExpand from '~/components/dashboard/TileExpand.vue'
import { slideBoard, spotsOf } from '~/composables/boardSlide'
import { asksToGrow } from '~/composables/dashboardExpand'
import { wallTravel } from '~/composables/dashboardWall'
import type { KindCtx } from '~/composables/chartKinds'
import { GRID_GAP_PX, GRID_ROW_PX, MEDIUM_FROM_PX, WIDE_FROM_PX, columnsOf, gridWidth, placeTiles, type GridWidth } from '~/composables/dashboardGrid'
import type { ClickSide, ClickValue, TileClick } from '~/composables/dashboardClicks'
import type { CommentSlots } from '~/composables/dashboardComments'
import type { TileMark, TileSlots } from '~/composables/dashboardTiles'

const props = defineProps<{ tiles: Record<string, any>[]; slots: TileSlots; ctx: KindCtx; saidAbove?: boolean; awaiting?: boolean; expandable?: boolean; lively?: boolean; clicks?: TileClick[]; comments?: CommentSlots; marks?: Record<string, TileMark> }>()
const emit = defineEmits<{
  (e: 'retry', id: string): void
  (e: 'sort', id: string, column: number): void
  (e: 'toggle', id: string, key: unknown[], closed: boolean): void
  (e: 'page', id: string, page: number): void
  (e: 'pick', id: string, on: ClickSide, value: ClickValue, add: boolean): void
  (e: 'ask-comment', id: string): void
  (e: 'seen', id: string): void
}>()

const { t } = useI18n()
useKeyGroups(() => (props.expandable
  ? [{ title: t('tileZoom.keysTitle'), keys: [['E', t('tileZoom.keyOpen')], ['Esc', t('tileZoom.keyClose')]] }]
  : []))

const TILES = ':scope > [data-tile]'
const width = ref<GridWidth>(import.meta.client ? gridWidth(window.innerWidth) : 'wide')
let queries: MediaQueryList[] = []
const measure = () => { width.value = gridWidth(window.innerWidth) }
// ── one tile large ───────────────────────────────────────────────────────────
const board = ref<HTMLElement | null>(null)
const large = ref<{ id: string; moving: boolean; turn: number } | null>(null)
let turns = 0
const placeOf = (id: string) => board.value?.querySelector<HTMLElement>(`[data-tile="${CSS.escape(id)}"]`) ?? null
function expand(id: string, moving: boolean) {
  // the focus goes back to where it was asked: on the button, which not every browser focuses on a click
  placeOf(id)?.querySelector<HTMLElement>('.grow')?.focus({ preventScroll: true })
  large.value = { id, moving, turn: ++turns }
  emit('seen', id)
}
function closed() {
  const id = large.value?.id
  large.value = null
  // the tile is shown again before it can take the focus
  if (id) nextTick(() => placeOf(id)?.querySelector<HTMLElement>('.grow')?.focus({ preventScroll: true }))
}
/** The browser left full screen: the large tile goes with the wall. True when there was one. */
function shut(): boolean {
  if (!large.value) return false
  closed()
  return true
}
/** Read before the dashboard goes to the wall, or comes back; what it gives moves the tiles after. */
const travel = (ms: number) => (board.value ? wallTravel(board.value, TILES, ms) : null)
defineExpose({ shut, travel })
function onKey(e: KeyboardEvent) {
  if (!props.expandable || large.value || !asksToGrow(e) || document.querySelector('[aria-modal="true"]')) return
  const tile = document.activeElement?.closest?.<HTMLElement>('[data-tile]') ?? board.value?.querySelector<HTMLElement>('[data-tile]:hover')
  if (!tile || !board.value?.contains(tile) || !tile.querySelector('.grow')) return
  e.preventDefault()
  expand(tile.dataset.tile!, false)
}
onMounted(() => document.addEventListener('keydown', onKey))
onBeforeUnmount(() => document.removeEventListener('keydown', onKey))

onMounted(() => {
  queries = [WIDE_FROM_PX, MEDIUM_FROM_PX].map((px) => window.matchMedia(`(min-width: ${px}px)`))
  queries.forEach((q) => q.addEventListener('change', measure))
  measure()
})
onBeforeUnmount(() => queries.forEach((q) => q.removeEventListener('change', measure)))

const byId = computed(() => new Map(props.tiles.map((t) => [t.id as string, t])))
const hidden = computed(() => new Set(Object.entries(props.slots)
  .filter(([, slot]) => slot.answer && !('error' in slot.answer) && slot.answer.hidden).map(([id]) => id)))
const placed = computed(() => placeTiles(props.tiles as any, width.value, hidden.value))
// a tile its condition hides, or shows again: the others slide to their places
watch(hidden, (now, was) => {
  const el = board.value
  if (!el || !props.lively || (now.size === was.size && [...now].every((id) => was.has(id)))) return
  if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) return
  const spots = spotsOf(el, TILES)
  nextTick(() => slideBoard(el, spots, null, TILES))
})
const enlarged = computed(() => {
  const at = large.value
  const slot = at ? props.slots[at.id] : undefined
  const tile = at ? byId.value.get(at.id) : undefined
  if (!at || !slot?.answer || !tile || hidden.value.has(at.id)) return null
  const answer = slot.answer
  const numbers = 'error' in answer ? null : answer
  return {
    ...at, tile, slot, title: numbers?.title || tile.title || tile.label || '',
    read: tile.dataset ? slot.read ?? numbers?.computed_at ?? null : null,
  }
})
// a dashboard read anew, or a tile its own condition hides: the large one goes with it
watch(enlarged, (now) => { if (!now) large.value = null })
const gridStyle = computed(() => ({
  gridTemplateColumns: `repeat(${columnsOf(width.value)}, minmax(0, 1fr))`,
  gridAutoRows: `${GRID_ROW_PX}px`,
  gap: `${GRID_GAP_PX}px`,
}))
</script>

<template>
  <div ref="board" class="board" :style="gridStyle">
    <DashboardTile
      v-for="p in placed"
      :key="p.id"
      :tile="byId.get(p.id)!"
      :entry="slots[p.id]"
      :ctx="ctx"
      :said-above="saidAbove"
      :awaiting="awaiting"
      :expandable="expandable"
      :lively="lively"
      :mark="marks?.[p.id]"
      @seen="emit('seen', p.id)"
      :away="large?.id === p.id"
      @expand="(byPointer: boolean) => expand(p.id, byPointer)"
      :clicks="clicks"
      :comment="comments?.[p.id]"
      :style="{ gridColumn: `${p.x + 1} / span ${p.w}`, gridRow: `${p.y + 1} / span ${p.h}` }"
      @retry="emit('retry', p.id)"
      @sort="(c: number) => emit('sort', p.id, c)"
      @toggle="(k: unknown[], closed: boolean) => emit('toggle', p.id, k, closed)"
      @page="(n: number) => emit('page', p.id, n)"
      @pick="(on: ClickSide, v: ClickValue, add: boolean) => emit('pick', p.id, on, v, add)"
      @ask-comment="emit('ask-comment', p.id)"
    />
    <TileExpand
      v-if="enlarged" :key="enlarged.turn" :title="enlarged.title" :read="enlarged.read" :before="enlarged.slot.before"
      :place="() => placeOf(enlarged!.id)" :moving="enlarged.moving" @closed="closed"
    >
      <DashboardTile
        big
        :lively="lively"
        :tile="enlarged.tile"
        :entry="enlarged.slot"
        :ctx="ctx"
        :said-above="saidAbove"
        :awaiting="awaiting"
        :clicks="clicks"
        @retry="emit('retry', enlarged.id)"
        @sort="(c: number) => emit('sort', enlarged!.id, c)"
        @toggle="(k: unknown[], closed: boolean) => emit('toggle', enlarged!.id, k, closed)"
        @page="(n: number) => emit('page', enlarged!.id, n)"
        @pick="(on: ClickSide, v: ClickValue, add: boolean) => emit('pick', enlarged!.id, on, v, add)"
      />
    </TileExpand>
  </div>
</template>

<style scoped>
.board { display: grid; min-width: 0; }
/* brought back in sight when its large one closes: clear of the top bar */
.board > [data-tile] { scroll-margin: 64px 0 12px; }
</style>
