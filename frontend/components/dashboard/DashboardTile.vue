<script setup lang="ts">
// One tile: its title, and its numbers, or a skeleton on its first load, or its own error with a
// way to try again, or «no access» without a word about what is behind it. New numbers on their way
// for a new question dim the old ones (they are not its answer); read again they stay as they
// are, with their time. Motion only for that state, and not with reduced motion. An AI comment
// (TileComment) has an answer of its own, which the numbers do not wait for.
// What an update changed lights the tile's edge once and leaves «changed 10:42» on it until it is
// looked at (the pointer or the focus on it).
// Numbers of the last time the page was open say their time until the new ones come; those that
// differ then dissolve in, the others stay still. In the viewer a chart or a table can be made as large as
// the window (TileExpand.vue): its button is always in the same corner, and the chart itself stays for clicks.
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Clock, EyeOff, LoaderCircle, Lock, Maximize2, RefreshCw, TriangleAlert } from 'lucide-vue-next'
import KpiCard from '~/components/ui/KpiCard.vue'
import TileChart from '~/components/dashboard/TileChart.vue'
import TileComment from '~/components/dashboard/TileComment.vue'
import TileTable from '~/components/dashboard/TileTable.vue'
import type { KindCtx } from '~/composables/chartKinds'
import { canFilter, clicksOfTile, type ClickSide, type ClickValue, type TileClick } from '~/composables/dashboardClicks'
import type { CommentSlot } from '~/composables/dashboardComments'
import { tileStyleOf } from '~/composables/dashboardStyle'
import { morphs } from '~/composables/dashboardMorph'
import { compactFigure } from '~/composables/kpiFit'
import { tileStates, type TileMark, type TileSlot } from '~/composables/dashboardTiles'
import { clockOf } from '~/composables/screenCache'
import { useFormat } from '~/composables/useFormat'
import type { TileNumbers } from '~/composables/useDashboards'

const props = defineProps<{
  tile: Record<string, any>
  entry: TileSlot
  ctx: KindCtx
  /** the page says it already: every tile is older, as the whole refresh failed */
  saidAbove?: boolean
  /** another value is chosen and about to be asked for */
  awaiting?: boolean
  /** a chart or a table here may be made large */
  expandable?: boolean
  /** this is the large one, inside the window that says its title */
  big?: boolean
  /** its large one is on screen: the place stays, empty */
  away?: boolean
  clicks?: TileClick[]
  /** on a screen that is read: a chart's numbers move to the new ones */
  lively?: boolean
  /** in the designer: the title as it is being written, which the numbers on screen are older than */
  drawing?: boolean
  /** what an AI comment has to say */
  comment?: CommentSlot | null
  /** an update changed these numbers, and nobody has looked yet */
  mark?: TileMark | null
}>()
const emit = defineEmits<{
  (e: 'retry'): void
  (e: 'sort', column: number): void
  (e: 'toggle', key: unknown[], closed: boolean): void
  (e: 'page', page: number): void
  (e: 'pick', on: ClickSide, value: ClickValue, add: boolean): void
  (e: 'ask-comment'): void
  (e: 'expand', byPointer: boolean): void
  (e: 'seen'): void
}>()

const { t, te, locale } = useI18n()
const fmtx = useFormat()
const state = computed(() => tileStates(props.entry))
const answer = computed(() => props.entry.answer)
const numbers = computed(() => (state.value.numbers ? (answer.value as TileNumbers) : null))
const failure = computed(() => (answer.value && 'error' in answer.value ? answer.value : null))
const kind = computed<string>(() => props.tile.type)
const title = computed(() => (props.drawing ? '' : numbers.value?.title) || props.tile.title || props.tile.label || '')
// a KPI says its name itself, as its card does, when it has a card to show; a text or an image
// with none needs no header
const headed = computed(() => !props.big && !!title.value && (kind.value !== 'kpi' || !numbers.value))
const grows = computed(() => !!props.expandable && !!numbers.value && (kind.value === 'chart' || kind.value === 'table'))
const headingId = computed(() => `tile-${props.tile.id}`)

const errorTitle = computed(() => {
  const code = failure.value?.code ?? 'error'
  return t(te(`dashboard.err_${code}`) ? `dashboard.err_${code}` : 'dashboard.err_error')
})
// the row rules of a semantic model let this reader see none of the rows the tile shows: not an error, said once, in small
const noRows = computed(() => numbers.value?.notice === 'no_rows_visible')
const noAccess = computed(() => failure.value?.code === 'no_access')
// a message longer than a small tile scrolls, and fades at its foot while more of it is below: a
// line cut at the tile's edge looks like the end of the sentence, and a scroll bar is not always drawn
const msg = ref<HTMLElement | null>(null)
const more = ref(false)
function measure() {
  const m = msg.value
  more.value = !!m && m.scrollTop + m.clientHeight < m.scrollHeight - 1
}
let sized: ResizeObserver | null = null
watch(msg, (m) => {
  sized?.disconnect()
  sized = m && typeof ResizeObserver !== 'undefined' ? new ResizeObserver(measure) : null
  if (m) sized?.observe(m)
  measure()
})
watch(() => failure.value?.error, () => nextTick(measure))
onBeforeUnmount(() => sized?.disconnect())
// what the author wrote on a KPI or a text; a KPI's figure takes the size, its label does not
const owned = computed(() => {
  const style = tileStyleOf(props.tile.style, props.ctx.ui.panel)
  if (kind.value !== 'kpi' || !style.fontSize) return style
  const { fontSize, ...rest } = style
  return { ...rest, '--kpi-size': fontSize }
})
const showStale = computed(() => !!state.value.trouble && !!props.tile.dataset && !props.saidAbove)
const staleTime = computed(() => {
  const at = props.entry.read ?? numbers.value?.computed_at
  return at ? fmtx.dateTime(at, { seconds: true }) : ''
})
const from = computed(() => (props.entry.before && props.tile.dataset ? clockOf(props.entry.read ?? numbers.value?.computed_at, locale.value) : ''))
const markedAt = computed(() => (props.mark?.at ? clockOf(props.mark.at, locale.value) : ''))
const look = () => { if (props.mark) emit('seen') }
const body = ref<HTMLElement | null>(null)
const route = useRoute()
// a chart that goes to its new numbers by itself needs no dissolve over them
const moves = computed(() => !!props.lively && kind.value === 'chart' && morphs(numbers.value?.kind))
watch(() => props.entry, (now, was) => {
  // only what is new dissolves in: the same numbers are the same object, and stay as they are
  if (was.before && !now.before && now.answer !== was.answer && !moves.value) {
    body.value?.animate?.([{ opacity: 0.15 }, { opacity: 1 }], { duration: 260, easing: 'ease-out' })
  }
})
const kpiChange = computed(() => (numbers.value?.change
  ? { ratio: numbers.value.change.ratio, text: '', shown: numbers.value.change.text }
  : null))
// the figure in compact notation, in the dashboard's language, for a card too narrow for the whole one
const kpiShort = computed(() => (kind.value === 'kpi' && numbers.value ? compactFigure(numbers.value.text, numbers.value.value, props.ctx.brief) : null))
// a data URL the gateway checked when it was saved; anything else is not drawn
const imageSrc = computed(() => (typeof numbers.value?.src === 'string' && numbers.value.src.startsWith('data:image/') ? numbers.value.src : null))
const FITS: Record<string, 'contain' | 'cover' | 'fill'> = { contain: 'contain', cover: 'cover', stretch: 'fill' }
const chosenRows = computed(() => clicksOfTile(props.clicks ?? [], props.tile.id))
const chosenColumns = computed(() => clicksOfTile(props.clicks ?? [], props.tile.id, 'columns'))
</script>

<template>
  <section
    class="tile"
:class="[`t-${kind}`, { dim: state.dim, awaiting: awaiting && !!tile.dataset && state.numbers, grows, away, marked: markedAt, recalled: from }]"
    @pointerenter="look"
    @focusin="look"
    :aria-labelledby="headed ? headingId : undefined"
    :aria-label="headed ? undefined : title || $t(`dashboard.type_${kind}`)"
    :aria-busy="state.loading ? 'true' : 'false'"
    :data-tile="big ? undefined : tile.id"
    :style="kind === 'kpi' || kind === 'text' ? owned : undefined"
  >
    <header v-if="headed" class="thead">
      <h2 :id="headingId" :title="title">{{ title }}</h2>
    </header>
    <button
      v-if="grows" type="button" class="grow" :title="$t('tileZoom.openTitle')" :aria-label="$t('tileZoom.open', { title })"
      aria-haspopup="dialog" aria-keyshortcuts="e" @click="emit('expand', $event.detail > 0)"
    >
      <Maximize2 :size="13" aria-hidden="true" />
    </button>
    <Transition name="from">
      <p v-if="from" class="from" :class="{ headed }" :title="$t('recall.tileFrom', { time: from })">
        <Clock :size="11" aria-hidden="true" /> <span aria-hidden="true">{{ from }}</span><span class="sr-only">{{ $t('recall.tileFrom', { time: from }) }}</span>
      </p>
    </Transition>
    <!-- keyed: each update lights it anew -->
    <span v-if="mark" :key="mark.turn" class="lit" aria-hidden="true" />
    <Transition name="from">
      <p v-if="markedAt" class="from mark" :class="{ headed }" :title="$t('tileNews.markTitle', { time: markedAt })">
        <i aria-hidden="true" /> <span aria-hidden="true">{{ $t('tileNews.mark', { time: markedAt }) }}</span><span class="sr-only">{{ $t('tileNews.markTitle', { time: markedAt }) }}</span>
      </p>
    </Transition>
    <p v-if="showStale" class="stale" :class="{ over: !headed }" role="status" :title="$t('dashboard.staleTitle', { error: state.trouble! })">
      <Clock :size="11" aria-hidden="true" /> <span>{{ $t('dashboard.staleFrom', { time: staleTime }) }}</span>
    </p>

    <p v-if="noRows" class="norows" :class="{ over: !headed }" role="note" :title="$t('dashboard.noRowsVisible')">
      <EyeOff :size="11" aria-hidden="true" /> <span>{{ $t('dashboard.noRowsVisible') }}</span>
    </p>

    <div ref="body" class="tbody">
      <!-- the first load: the shape of what is coming, in the place it will take -->
      <div v-if="!answer" class="skel" aria-hidden="true">
        <template v-if="kind === 'kpi'">
          <span class="sk" style="width: 46%; height: 11px" />
          <span class="sk" style="width: 62%; height: 26px" />
        </template>
        <template v-else-if="kind === 'chart'">
          <div class="skbars"><span v-for="(h, i) in [46, 72, 58, 88, 64, 40, 76]" :key="i" class="sk" :style="{ height: `${h}%` }" /></div>
        </template>
        <template v-else-if="kind === 'table'">
          <span v-for="i in 6" :key="i" class="sk" style="width: 100%; height: 13px" />
        </template>
        <template v-else-if="kind === 'text' || kind === 'comment'">
          <span class="sk" style="width: 88%" /><span class="sk" style="width: 64%" />
        </template>
        <span v-else class="sk" style="width: 100%; height: 100%" />
      </div>
      <span v-if="!answer" class="sr-only">{{ $t('dashboard.tileLoading') }}</span>

      <!-- no access: that it refuses, and nothing about what -->
      <div v-else-if="noAccess" class="refused" role="note">
        <Lock :size="15" aria-hidden="true" />
        <p>{{ $t('dashboard.err_no_access') }}</p>
      </div>
      <div v-else-if="failure" class="failed" role="alert">
        <p class="ftitle"><TriangleAlert :size="14" aria-hidden="true" /> {{ errorTitle }}</p>
        <p ref="msg" class="fmsg" :class="{ more }" :title="failure.error" @scroll.passive="measure">{{ failure.error }}</p>
        <button type="button" class="mini" :disabled="state.loading" @click="emit('retry')">
          <LoaderCircle v-if="state.loading" :size="12" class="spin" aria-hidden="true" /><RefreshCw v-else :size="12" aria-hidden="true" />
          {{ $t('dashboard.tryAgain') }}
        </button>
      </div>

      <template v-else-if="numbers">
        <KpiCard
          v-if="kind === 'kpi'"
          fit
          :label="numbers.label || title"
          :value="numbers.value"
          :text="numbers.text"
          :short="kpiShort"
          :change="kpiChange"
          :spark="numbers.spark"
        />
        <TileChart
          v-else-if="kind === 'chart'"
          :answer="numbers"
          :ctx="ctx"
          :label="title"
          :small="!big && tile.grid.h < 6"
          :now="big"
          :lively="lively"
          :grows-as="lively && !big && !entry.before ? `${route.query.id ?? route.path}:${tile.id}` : undefined"
          :filters="canFilter(tile)"
          :chosen="chosenRows"
          @pick="(v: ClickValue, add: boolean) => emit('pick', 'rows', v, add)"
        />
        <TileTable
          v-else-if="kind === 'table'"
          :answer="numbers"
          :panel="ctx.ui.panel"
          :label="title"
          :busy="state.loading"
          :filters-rows="canFilter(tile)"
          :filters-columns="canFilter(tile, 'columns')"
          :chosen-rows="chosenRows"
          :chosen-columns="chosenColumns"
          @pick="(on: ClickSide, v: ClickValue, add: boolean) => emit('pick', on, v, add)"
          @sort="(c: number) => emit('sort', c)"
          @toggle="(k: unknown[], closed: boolean) => emit('toggle', k, closed)"
          @page="(p: number) => emit('page', p)"
        />
        <p v-else-if="kind === 'text'" class="ttext">{{ numbers.text }}</p>
        <TileComment v-else-if="kind === 'comment'" :entry="comment" :drawing="drawing" :label="title" @ask="emit('ask-comment')" />
        <img v-else-if="imageSrc" class="timg" :src="imageSrc" :alt="title" :style="{ objectFit: FITS[numbers.fit] ?? 'contain' }" />
      </template>
    </div>
  </section>
</template>

<style scoped>
.tile {
  position: relative; display: flex; flex-direction: column; min-width: 0; min-height: 0; overflow: hidden; box-sizing: border-box;
  padding: 10px 12px; background: var(--panel); border: 1px solid var(--border-soft); border-radius: var(--radius); color: var(--text);
  transition: opacity var(--dur-2) ease;
}
/* not at once: an answer from the cache comes back before the eye would notice. Coming back to full
   waits for nothing: the new numbers are moving */
.tile.dim { opacity: 0.45; transition-delay: 0.15s; }
/* from the moment the value changes, not from the request: the old numbers never sit under a new value */
.tile.awaiting { opacity: 0.45; transition-delay: 0s; }
.t-kpi { justify-content: center; }
.thead { display: flex; align-items: center; gap: 8px; min-width: 0; margin-bottom: 6px; flex-shrink: 0; }
.thead h2 { margin: 0; font-size: 12.5px; font-weight: 600; color: inherit; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; min-width: 0; }
.tbody { flex: 1; display: flex; flex-direction: column; min-height: 0; min-width: 0; justify-content: inherit; }
.stale {
  margin: 0 0 4px; padding: 1px 6px; display: flex; align-items: center; gap: 4px; align-self: flex-start; max-width: 100%; flex-shrink: 0;
  font-size: 11px; color: var(--warning); background: var(--panel-2); border: 1px solid color-mix(in srgb, var(--warning) 40%, var(--border)); border-radius: var(--radius-small);
}
.norows {
  margin: 0 0 4px; padding: 1px 6px; display: flex; align-items: center; gap: 4px; align-self: flex-start; max-width: 100%; flex-shrink: 0;
  font-size: 11px; color: var(--muted); background: var(--panel-2); border: 1px solid var(--border-soft); border-radius: var(--radius-small);
}
.norows span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.norows svg { flex-shrink: 0; }
/* both in the corner of a card with no title: one under the other */
.stale.over + .norows.over { top: 30px; }
/* in the corner, over the card: it takes no room, so nothing moves when it goes */
.from {
  position: absolute; z-index: 3; top: 6px; right: 7px; margin: 0; display: flex; align-items: center; gap: 4px; padding: 1px 6px;
  font-size: 10.5px; line-height: 15px; font-variant-numeric: tabular-nums; white-space: nowrap; color: var(--muted);
  background: var(--panel-2); border: 1px solid var(--border-soft); border-radius: var(--radius-small);
}
.from.headed { top: 8px; }
/* what an update changed: the edge in the accent, over everything and out of the pointer's way, and
   only its opacity moves. 1.6 s (composables/tint.ts, NEWS_MS): nobody asked for this change */
.lit {
  position: absolute; inset: 0; z-index: 5; pointer-events: none; border-radius: inherit; opacity: 0;
  box-shadow: inset 0 0 0 2px var(--accent), inset 0 0 18px color-mix(in srgb, var(--accent) 22%, transparent);
  animation: lit 1.6s ease-in;
}
@keyframes lit { 0% { opacity: 0; } 9%, 35% { opacity: 1; } 100% { opacity: 0; } }
.mark i { width: 6px; height: 6px; border-radius: 50%; background: var(--accent); }
.marked .thead { padding-right: 112px; }
.marked.grows .thead { padding-right: 134px; }
/* a KPI says its name itself, at the top of the card: it steps aside for the same corner */
.t-kpi.recalled :deep(.kpi-label) { padding-right: 56px; }
.t-kpi.marked :deep(.kpi-label) { padding-right: 112px; }
/* the button's corner: the others in it step aside */
.grows .from, .grows .stale.over, .grows .norows.over { right: 36px; }
.grows .thead { padding-right: 26px; }
.grow {
  position: absolute; z-index: 4; top: 6px; right: 7px; display: inline-flex; padding: 4px; min-height: 0; color: var(--muted);
  background: var(--panel-2); border: 1px solid var(--border-soft); border-radius: var(--radius-small); box-shadow: none;
  opacity: 0; transition: opacity 0.14s ease, color 0.14s ease;
}
.tile:hover > .grow, .tile:has(:focus-visible) > .grow { opacity: 1; }
.grow:hover { color: var(--text); }
/* no pointer to rest on a tile: always there */
@media (hover: none) { .grow { opacity: 0.85; } }
.tile.away { visibility: hidden; }
.from-leave-active { transition: opacity 0.22s ease; }
.from-leave-to { opacity: 0; }
.norows.over { position: absolute; top: 8px; right: 10px; margin: 0; z-index: 2; max-width: calc(100% - 20px); }
.stale span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.stale svg { flex-shrink: 0; }
/* where it would push a small card's figure out: over it, in the corner */
.stale.over { position: absolute; top: 8px; right: 10px; margin: 0; z-index: 2; max-width: calc(100% - 20px); }
.skel { flex: 1; display: flex; flex-direction: column; gap: 8px; min-height: 0; justify-content: center; }
.t-table .skel { justify-content: flex-start; }
.skbars { flex: 1; display: flex; align-items: flex-end; gap: 8px; min-height: 0; }
.skbars .sk { flex: 1; }
.refused, .failed { margin: auto; display: flex; flex-direction: column; align-items: center; gap: 6px; max-width: 100%; text-align: center; min-height: 0; }
.refused { color: var(--muted); font-size: 12.5px; line-height: 1.4; }
.refused p, .failed p { margin: 0; }
.ftitle { display: inline-flex; align-items: center; gap: 6px; font-size: 12.5px; font-weight: 600; color: var(--text); }
.ftitle svg { color: var(--warning); flex-shrink: 0; }
/* the whole message, as a text tile's: a small tile scrolls it (a clamp cut it after two lines, with no
   sign that more followed), and its title and its button stay in sight */
.fmsg { font-size: 12px; line-height: 1.4; color: var(--muted); overflow-wrap: anywhere; overflow: auto; min-height: 0; }
.fmsg.more { mask-image: linear-gradient(to bottom, #000 calc(100% - 1.4em), transparent); }
.ftitle, .failed .mini { flex-shrink: 0; }
.failed .mini { display: inline-flex; align-items: center; gap: 4px; }
.ttext { margin: 0; white-space: pre-wrap; overflow-wrap: anywhere; line-height: 1.45; overflow: auto; min-height: 0; }
.timg { flex: 1; min-height: 0; width: 100%; height: 100%; display: block; }
@media (prefers-reduced-motion: reduce) {
  .tile { transition: none; }
  /* there, then gone: nothing fades */
  .lit { animation: lit-held 1.6s step-end; }
}
@keyframes lit-held { from { opacity: 1; } to { opacity: 0; } }
</style>
