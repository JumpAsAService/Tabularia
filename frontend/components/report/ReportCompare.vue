<script setup lang="ts">
// A saved version over today's report, on the same sheet: on the left of a line today's
// pages (the viewer's own, underneath), on its right the version's, scrolled to the same
// place. The line comes from the right edge once both are drawn, then it is the hand's:
// dragged, or moved with the arrow keys; let go of near an edge it goes to it. It is a
// reading view: nothing on either side is clicked.
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ChevronsLeftRight } from 'lucide-vue-next'
import { useI18n } from 'vue-i18n'
import { atEdge, snapAt, stepAt, sweepEase } from '~/composables/reportCompare'
import type { CompareDrawing, ComparePhase } from '~/composables/useReportCompare'
import type { PageMm } from '~/composables/useReports'
import ReportPages from '~/components/report/ReportPages.vue'

const props = defineProps<{
  phase: ComparePhase
  version: number
  /** null: being drawn */
  drawing: CompareDrawing | null
  /** today's pages' sizes: the two sheets are paired page by page */
  peer: PageMm[]
  zoom: number | 'fit'
  /** today's scrolling view: this one follows it */
  today: HTMLElement | null
  todayLabel: string
  thenLabel: string
  /** asked with the keyboard: the line is simply there */
  atOnce: boolean
}>()
const emit = defineEmits<{ (e: 'done'): void; (e: 'ready'): void }>()
const { t } = useI18n()

const SWEEP_MS = 320
const SNAP_MS = 180
const WIPE_MS = 260
const BACK_MS = 160

const at = ref(1) // where the line is, 0..1 of the sheet
const line = ref(false) // the line has come in
const drawn = ref(false) // the version's pages are painted
const gutter = ref(0) // today's scrollbar: the line stops at it
const root = ref<HTMLElement | null>(null)
const handle = ref<HTMLElement | null>(null)
const pages = ref<InstanceType<typeof ReportPages> | null>(null)

const still = () => props.atOnce || !!window.matchMedia?.('(prefers-reduced-motion: reduce)').matches
let moving = 0
function halt() {
  cancelAnimationFrame(moving)
}
/** Takes the line to `to` in `time` ms, from wherever it is; how long it will take. */
function go(to: number, time: number): number {
  halt()
  if (still() || !time) {
    at.value = to
    return 0
  }
  const from = at.value
  let start = 0
  const step = (now: number) => {
    start ||= now
    const k = Math.min(1, (now - start) / time)
    at.value = from + (to - from) * sweepEase(k)
    if (k < 1) moving = requestAnimationFrame(step)
  }
  moving = requestAnimationFrame(step)
  return time
}

function follow() {
  const from = props.today
  const to = pages.value?.scroller
  if (!from || !to) return
  to.scrollTop = from.scrollTop
  to.scrollLeft = from.scrollLeft
}
let frame = 0
const followSoon = () => { cancelAnimationFrame(frame); frame = requestAnimationFrame(follow) }
watch(() => props.today, (el, before) => {
  before?.removeEventListener('scroll', follow)
  el?.addEventListener('scroll', follow, { passive: true })
  gutter.value = el ? el.offsetWidth - el.clientWidth : 0
}, { immediate: true })

// another version: its place is empty until it is drawn, never the one before under its name
watch(() => props.drawing, () => { drawn.value = false })
// asked with the line on an edge: back to the middle, or nothing would show that it was
watch(() => props.version, () => { if (line.value && atEdge(at.value)) go(0.5, SWEEP_MS) })

// the pages in view painted: a sheet swept in before them would come in blank
async function painted() {
  const view = pages.value?.scroller
  if (!view) return
  const box = view.getBoundingClientRect()
  const seen = Array.from(view.querySelectorAll('img')).filter((img) => {
    const r = img.getBoundingClientRect()
    return r.bottom > box.top && r.top < box.bottom
  })
  await Promise.race([
    Promise.all(seen.map((img) => { img.loading = 'eager'; return img.decode().catch(() => undefined) })),
    new Promise((done) => setTimeout(done, 800)),
  ])
}
async function onDrawn() {
  const of = props.drawing
  await nextTick()
  follow()
  await painted()
  if (props.drawing !== of) return // another one was asked for meanwhile
  drawn.value = true
  if (!line.value) {
    // one frame at the edge first, or there is nothing to sweep from
    requestAnimationFrame(() => requestAnimationFrame(() => {
      line.value = true
      if (props.phase !== 'on') return
      go(0.5, SWEEP_MS)
      nextTick(() => emit('ready')) // the grip is shown by then, and can take the focus
    }))
  } else emit('ready')
}

let timer: ReturnType<typeof setTimeout> | null = null
watch(() => props.phase, (phase, before) => {
  if (timer) clearTimeout(timer)
  // asked again while the line was leaving: it comes in anew
  if (phase === 'on' && before && before !== 'on') line.value = false
  if (phase !== 'closing' && phase !== 'wiping') return
  letGo()
  const takes = go(phase === 'closing' ? 1 : 0, phase === 'closing' ? BACK_MS : WIPE_MS)
  timer = setTimeout(() => emit('done'), line.value && takes ? takes + 30 : 0)
}, { immediate: true })

// ── the hand ─────────────────────────────────────────────────────────────────
let held: { id: number; left: number; width: number; off: number } | null = null
const dragging = ref(false)
function onDown(e: PointerEvent) {
  if (e.button !== 0 || props.phase !== 'on' || !root.value) return
  e.preventDefault()
  const box = root.value.getBoundingClientRect()
  const width = box.width - gutter.value
  halt() // caught while moving: it stays where the eye has it
  held = { id: e.pointerId, left: box.left, width, off: e.clientX - box.left - at.value * width }
  dragging.value = true
  ;(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
  handle.value?.focus({ preventScroll: true })
}
function onMove(e: PointerEvent) {
  if (!held || e.pointerId !== held.id) return
  at.value = Math.min(1, Math.max(0, (e.clientX - held.left - held.off) / held.width))
}
function letGo() {
  held = null
  dragging.value = false
}
function onUp(e: PointerEvent) {
  if (!held || e.pointerId !== held.id) return
  const to = snapAt(at.value, held.width)
  letGo()
  if (to !== at.value) go(to, SNAP_MS)
}
function onKey(e: KeyboardEvent) {
  if (e.ctrlKey || e.metaKey || e.altKey) return
  const to = stepAt(at.value, e.key)
  if (to === null) return
  e.preventDefault()
  e.stopPropagation() // not the viewer's pages and zoom
  halt()
  at.value = to
}
// the wheel over the line scrolls the sheet, as it does beside it
function onWheel(e: WheelEvent) {
  props.today?.scrollBy({ left: e.deltaX, top: e.deltaY * (e.deltaMode === 1 ? 16 : 1) })
}

// the slider's value is where the line is: the arrow to the right raises it, Home is its least
const percent = computed(() => Math.round(at.value * 100))
onMounted(() => { gutter.value = props.today ? props.today.offsetWidth - props.today.clientWidth : 0 })
onBeforeUnmount(() => {
  props.today?.removeEventListener('scroll', follow)
  cancelAnimationFrame(frame)
  halt()
  if (timer) clearTimeout(timer)
})

defineExpose({ focus: () => handle.value?.focus({ preventScroll: true }) })
</script>

<template>
  <div
    ref="root"
    class="cmp"
    :class="{ dragging, fresh: atOnce, wiping: phase === 'wiping' }"
    :style="{ '--at': at, '--gut': `${gutter}px` }"
  >
    <!-- the version's place while it is drawn: the right of the line, or of the middle -->
    <div v-if="!drawn && phase === 'on'" class="wait" :class="{ first: !line }" aria-hidden="true">
      <div class="paper">
        <span class="sk" style="width: 52%" /><span v-for="k in 9" :key="k" class="sk" :style="{ width: k % 3 === 0 ? '64%' : '92%' }" />
      </div>
    </div>
    <div v-if="drawing" class="then" inert aria-hidden="true">
      <ReportPages
        :key="version"
        ref="pages"
        :pages="drawing.pages"
        :definition="drawing.definition"
        :zoom="zoom"
        :peer="peer"
        :end-label="t('reportCompare.thenEnds', { n: version })"
        side="right"
        at-once
        @drawn="onDrawn"
        @scale="followSoon"
      />
    </div>

    <span class="tag left" :class="{ away: at < 0.24 && line }">{{ todayLabel }}</span>
    <span class="tag right" :class="{ away: at > 0.72 && line }">{{ drawn ? thenLabel : t('reportCompare.drawing', { n: version }) }}</span>

    <div class="rail" :class="{ unborn: !line }">
      <div class="bar" :class="{ low: at <= 0.02, high: at >= 0.98 }" @pointerdown="onDown" @pointermove="onMove" @pointerup="onUp" @pointercancel="onUp" @wheel.prevent="onWheel">
        <span
          ref="handle"
          class="grip"
          role="slider"
          tabindex="0"
          aria-orientation="horizontal"
          aria-valuemin="0"
          aria-valuemax="100"
          :aria-valuenow="percent"
          :aria-valuetext="t('reportCompare.shown', { n: version, pct: percent })"
          :aria-label="t('reportCompare.line')"
          @keydown="onKey"
        ><ChevronsLeftRight :size="15" aria-hidden="true" /></span>
      </div>
    </div>
  </div>
</template>

<style scoped>
.cmp { position: absolute; inset: 0; overflow: hidden; pointer-events: none; z-index: 3; }
.then, .wait { position: absolute; inset: 0; }
.then { clip-path: inset(0 0 0 calc((100% - var(--gut)) * var(--at))) }
.then :deep(.rp) { height: 100%; }
.wait { right: var(--gut); background: color-mix(in srgb, var(--bg) 80%, var(--border)); clip-path: inset(0 0 0 calc(100% * var(--at))) }
/* before the line: the right half says something is coming, unless it takes no time at all */
.wait.first { clip-path: inset(0 0 0 50%); animation: cmp-late 0.15s ease-out 0.12s both; }
.paper { position: absolute; top: 24px; bottom: 0; left: calc(50% + 24px); right: 24px; background: var(--panel); box-shadow: 0 0 0 1px var(--border); padding: 24px; display: flex; flex-direction: column; gap: 14px; overflow: hidden; }
.paper .sk { display: block; flex-shrink: 0; height: 12px; border-radius: 3px; background: var(--border-soft); }
@keyframes cmp-late { from { opacity: 0; } }

.tag {
  position: absolute; top: 4px; max-width: calc(50% - 30px); overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
  padding: 2px 9px; font-size: 11.5px; line-height: 16px; font-weight: 600; font-variant-numeric: tabular-nums;
  border-radius: var(--radius-control); background: var(--panel); color: var(--text); border: 1px solid var(--border); box-shadow: var(--shadow-2);
  transition: opacity 0.12s ease; animation: cmp-late 0.15s ease-out both;
}
.tag.left { left: 10px; }
.tag.right { right: calc(var(--gut) + 10px); border-color: color-mix(in srgb, var(--accent) 60%, var(--border)); }
.tag.away { opacity: 0; }
/* restored: once the sheet is covered, the line and its names have nothing left to say */
.wiping .rail, .wiping .tag { opacity: 0; transition: opacity 0.14s ease 0.2s; }
.wiping .bar { pointer-events: none; }

.rail { position: absolute; inset: 0 var(--gut) 0 0; transform: translateX(calc(var(--at) * 100%)); }
/* not shown yet, but in place: the first sweep starts from where it stands */
.rail.unborn { visibility: hidden; }
.bar { position: absolute; top: 0; bottom: 0; left: -9px; width: 18px; cursor: ew-resize; pointer-events: auto; touch-action: none; }
.unborn .bar { pointer-events: none; }
.bar::before { content: ''; position: absolute; top: 0; bottom: 0; left: 8px; width: 2px; background: var(--accent); box-shadow: 0 0 0 1px color-mix(in srgb, #fff 55%, transparent), 0 0 10px color-mix(in srgb, #000 22%, transparent); }
.grip {
  position: absolute; top: 50%; left: 9px; width: 30px; height: 30px; margin: -15px 0 0 -15px; box-sizing: border-box;
  display: flex; align-items: center; justify-content: center; border-radius: 50%; outline: none; user-select: none;
  background: var(--accent); color: #fff; border: 2px solid #fff; box-shadow: var(--shadow-2);
  transition: transform var(--dur-2) var(--ease-out);
}
.bar:hover .grip, .dragging .grip { transform: scale(1.12); }
/* at an edge the grip steps inside, to be caught again */
.bar.low .grip { transform: translateX(13px); }
.bar.high .grip { transform: translateX(-13px); }
.grip:focus-visible { box-shadow: 0 0 0 3px color-mix(in srgb, var(--accent) 55%, transparent), var(--shadow-2); }
@media (prefers-reduced-motion: reduce) {
  .grip { transition: none; }
  .bar:hover .grip, .dragging .grip { transform: none; }
  .then { animation: cmp-late 0.12s ease-out; }
}
</style>
