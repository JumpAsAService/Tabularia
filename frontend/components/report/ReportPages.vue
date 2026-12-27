<script setup lang="ts">
// A report's pages on screen: the SVG of each page (the render's `svg` format, laid out by
// the same Typst as the PDF) shown as an <img> from a Blob URL, never as markup in the
// page — the SVG holds the data's text. Over each page, where a click does something (a
// column's header sorts, a group's row closes or opens) is a button of its own: it emits
// `hotspot` and the owner renders again with the new view. Shared by the viewer
// (pages/report.vue) and the designer's preview.
//
// - `zoom`: 'fit' fits the page to the width; a number is the scale of the real size
//   (1 = 100%, a millimetre is 96/25.4 px). The scroll position is kept, as a fraction,
//   when the zoom changes, and as it is when new pages replace the old ones (a sort, a
//   group closed): the new images in view are decoded before they are swapped in, so
//   nothing jumps; the others load as they come near. A page that changed fades in over the one it
//   replaces, briefly; not after the keyboard, with reduced motion, or in a quick run of changes.
// - `busy`: a render is running. Without pages yet, a page-shaped skeleton; with pages,
//   they stay readable, a thin bar says something is coming.
// - `definition`: the report the pages come from, to place the hotspots on the table's
//   columns and name them; without it they are a fair guess around the text.
// - `peer`: the sizes of the pages of another version of the report, shown over these one to
//   compare them (ReportCompare.vue): both fit the widest, a page and its peer start at the
//   same height, and a page this side lacks is a dashed sheet saying `endLabel`.
// - `glide`: a change of width is followed with a short movement instead of a jump.
// Emits `page` (the page most in view, from 1), `scale` (the zoom as displayed) and `drawn`
// (new pages are on screen).
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  pageSizeMm, placeHotspots, type PageMm, type PlacedHotspot, type ReportDefinition, type ReportHotspot,
} from '~/composables/useReports'
import { scrollOnSwap } from '~/composables/reportScroll'

const props = withDefaults(defineProps<{
  pages: string[]
  hotspots?: ReportHotspot[]
  zoom?: number | 'fit'
  busy?: boolean
  definition?: ReportDefinition | null
  /** the region's name for assistive technology (the report's name) */
  label?: string
  /** names the document the pages are of: when it changes, the view goes back to the top
   *  (another report); without it, or the same, the place is kept (a sort, a group closed) */
  docKey?: string | null
  /** pages already seen: shown at once, with no skeleton while they are decoded */
  atOnce?: boolean
  peer?: PageMm[]
  endLabel?: string
  /** which half of the sheet this side shows when compared: where the end sheet's words go */
  side?: 'left' | 'right'
  glide?: boolean
}>(), { hotspots: () => [], zoom: 'fit', busy: false, definition: null, label: '', docKey: null, atOnce: false, peer: () => [], endLabel: '', side: 'left', glide: false })

const emit = defineEmits<{
  (e: 'hotspot', h: ReportHotspot): void
  (e: 'page', n: number): void
  (e: 'scale', s: number): void
  (e: 'drawn'): void
}>()

const { t } = useI18n()
const MM_PX = 96 / 25.4
const GUTTER = 24 // px around the pages: the desk under the paper

const scroller = ref<HTMLElement | null>(null)
const width = ref(0)

// ── the images: Blob URLs, swapped once the new ones in view are decoded ─────
const shown = ref<string[]>([])
const shownSvgs = ref<string[]>([])
let generation = 0
// the document the pages on screen are of (see docKey)
let shownDoc: string | null | undefined = props.docKey
// the page most in view, from 1 (see «which page is in view» below)
const current = ref(1)
// the pages decoded before a swap: the one in view and its neighbours. The others load
// as they come near (loading="lazy"): decoding the 167 pages of a long report before
// showing any took some twelve seconds, and the memory of every page at once
const DECODE_AROUND = 2
// new pages on their way in (decoding): the region is still busy, the old pages still dim —
// the owner's render is over, but what is on screen is not its pages yet
const swapping = ref(false)
const pending = computed(() => props.busy || swapping.value)

function revokeLater(urls: string[]) {
  // the <img> has its new source by the next frame; the old URL can go
  if (urls.length) requestAnimationFrame(() => setTimeout(() => urls.forEach((u) => URL.revokeObjectURL(u)), 0))
}

// ── the old page under the new one, for the moment it takes to fade in ────────
const FADE_LOST_MS = 1000
// changes closer than this are somebody going through them: nothing fades in their way
const QUICK_RUN_MS = 500
const under = ref<(string | null)[]>([])
// which <img> a page's place is on: the old page stays in the element that already has it painted
// (a new one would take its time, and show the paper bare), the new one comes in another
const elementOf: number[] = []
function imagesOf(i: number, url: string) {
  const key = elementOf[i] ?? 0
  const old = under.value[i]
  return old ? [{ key: key - 1, src: old, was: true }, { key, src: url, was: false }] : [{ key, src: url, was: false }]
}
let fade: ReturnType<typeof setTimeout> | null = null
let swappedAt = 0
let byKeyboard = false // the next pages answer a key: they are simply there
function endFade() {
  if (fade) clearTimeout(fade)
  fade = null
  const gone = under.value.filter((u): u is string => !!u)
  under.value = []
  revokeLater(gone)
}
function fading(old: string[], svgs: string[], pages: string[], at: number): (string | null)[] {
  const dry = byKeyboard || performance.now() - swappedAt < QUICK_RUN_MS
    || !!window.matchMedia?.('(prefers-reduced-motion: reduce)').matches
  byKeyboard = false
  swappedAt = performance.now()
  // those in view or next to it, and only those that are not as they were
  if (dry) return []
  return old.map((u, i) => {
    if (Math.abs(i - at) > DECODE_AROUND || i >= pages.length || svgs[i] === pages[i]) return null
    elementOf[i] = (elementOf[i] ?? 0) + 1
    return u
  })
}
function onHot(h: ReportHotspot, e: MouseEvent) {
  byKeyboard = e.detail === 0
  emit('hotspot', h)
}

watch(() => props.pages, async (pages) => {
  const mine = ++generation
  const doc = props.docKey
  swapping.value = true
  const urls = pages.map((svg) => URL.createObjectURL(new Blob([svg], { type: 'image/svg+xml' })))
  const at = Math.min(current.value, urls.length) - 1
  if (!(props.atOnce && !shown.value.length)) await Promise.all(urls.slice(Math.max(0, at - 1), at + DECODE_AROUND + 1).map((u) => {
    const img = new Image()
    img.src = u
    return img.decode().catch(() => undefined) // an image that fails shows its alt text
  }))
  if (mine !== generation) {
    urls.forEach((u) => URL.revokeObjectURL(u))
    return
  }
  const old = shown.value
  endFade()
  if (old.length && scrollOnSwap(shownDoc, doc) !== 'top') under.value = fading(old, shownSvgs.value, pages, at)
  shown.value = urls
  shownSvgs.value = pages
  swapping.value = false
  revokeLater(old.filter((u) => !under.value.includes(u)))
  nextTick(() => emit('drawn'))
  // the fade's own end takes the old page away: a timer alone could ring before the new one was
  // painted, after the long frame that lays them out. This one is for a fade that never ran
  if (under.value.some(Boolean)) fade = setTimeout(endFade, FADE_LOST_MS)
  const move = scrollOnSwap(shownDoc, doc)
  shownDoc = doc
  if (move === 'top') {
    nextTick(() => scroller.value?.scrollTo({ top: 0, left: 0, behavior: 'auto' }))
  }
}, { immediate: true })

onBeforeUnmount(() => {
  generation++
  endFade()
  shown.value.forEach((u) => URL.revokeObjectURL(u))
})

// ── sizes and zoom ───────────────────────────────────────────────────────────
const sizes = computed(() => shownSvgs.value.map((svg) => pageSizeMm(svg, props.definition)))
const widest = computed(() => [...sizes.value, ...props.peer].reduce((m, s) => Math.max(m, s.w), 0) || pageSizeMm(undefined, props.definition).w)
// compared: what keeps a page level with its peer, and the sheets for those this side lacks
const below = (i: number) => (props.peer[i] && props.peer[i].h > sizes.value[i].h ? px(props.peer[i].h - sizes.value[i].h) : undefined)
const missing = computed(() => props.peer.slice(shown.value.length))
const scale = computed(() => {
  if (props.zoom !== 'fit') return props.zoom
  const room = width.value - 2 * GUTTER
  return room > 0 ? room / (widest.value * MM_PX) : 1
})
watch(scale, (s) => emit('scale', s), { immediate: true })

// the place in the document stays where it was when the zoom changes: the line at the top
// of the view stays at the top (at the very top, it stays there), the middle stays across
watch(scale, (now, before) => {
  const el = scroller.value
  if (!el || !before || now === before || !el.scrollTop && !el.scrollLeft) return
  const fy = el.scrollTop / el.scrollHeight
  const fx = el.scrollWidth > el.clientWidth ? (el.scrollLeft + el.clientWidth / 2) / el.scrollWidth : 0.5
  nextTick(() => {
    el.scrollTop = Math.max(0, fy * el.scrollHeight)
    el.scrollLeft = Math.max(0, fx * el.scrollWidth - el.clientWidth / 2)
  })
})

const px = (mm: number) => `${Math.round(mm * MM_PX * scale.value * 100) / 100}px`

// the sheet narrowed to make room (or widened again): the pages glide to their new size.
// Drawn once, at the new size; only a transform moves
const stack = ref<HTMLElement | null>(null)
function follow() {
  const el = scroller.value
  if (!el) return
  const before = { scale: scale.value, width: width.value }
  width.value = el.clientWidth
  if (!props.glide || before.width === width.value || !before.width) return
  if (window.matchMedia?.('(prefers-reduced-motion: reduce)').matches) return
  nextTick(() => {
    const k = before.scale / scale.value
    stack.value?.animate?.([
      { transformOrigin: `${el.clientWidth / 2}px ${el.scrollTop}px`, transform: `translateX(${(before.width - el.clientWidth) / 2}px) scale(${k})` },
      { transformOrigin: `${el.clientWidth / 2}px ${el.scrollTop}px`, transform: 'none' },
    ], { duration: 240, easing: 'cubic-bezier(0.16, 1, 0.3, 1)' })
  })
}

let resize: ResizeObserver | null = null
onMounted(() => {
  if (!scroller.value) return
  width.value = scroller.value.clientWidth
  resize = new ResizeObserver(follow)
  resize.observe(scroller.value)
})
onBeforeUnmount(() => resize?.disconnect())

// ── the hotspots ─────────────────────────────────────────────────────────────
// those of the pages on screen: until new pages are swapped in, the old hotspots stay
// with them (they were placed on those)
const shownHotspots = ref<ReportHotspot[]>([])
watch(shown, () => { shownHotspots.value = props.hotspots }, { flush: 'sync' })
watch(() => props.hotspots, (h) => { if (props.pages === shownSvgs.value) shownHotspots.value = h })
const placed = computed(() => placeHotspots(shownHotspots.value, props.definition))
const byPage = computed(() => {
  const out = new Map<number, PlacedHotspot[]>()
  for (const h of placed.value) out.set(h.page, [...(out.get(h.page) ?? []), h])
  return out
})

const pct = (part: number, whole: number) => `${(part / whole) * 100}%`
function boxStyle(h: PlacedHotspot, i: number) {
  const s = sizes.value[i]
  return { left: pct(h.box.x, s.w), top: pct(h.box.y, s.h), width: pct(h.box.w, s.w), height: pct(h.box.h, s.h) }
}

function groupName(h: ReportHotspot): string {
  const key = h.key ?? []
  const last = key[key.length - 1]
  return last === null || last === undefined ? t('report.emptyGroup') : String(last)
}
function hotLabel(h: PlacedHotspot): string {
  if (h.kind === 'sort') {
    const name = h.header ?? t('report.columnN', { n: (h.column ?? 0) + 1 })
    return t('report.sortBy', { name })
  }
  return h.closed ? t('report.expandGroup', { name: groupName(h) }) : t('report.collapseGroup', { name: groupName(h) })
}
// a stable key: Vue keeps the same button across a render, so the focus stays on it
const hotKey = (h: ReportHotspot) => `${h.kind}:${h.item}:${h.column ?? ''}:${JSON.stringify(h.key ?? null)}`

// ── which page is in view, and going to one ──────────────────────────────────
// the page whose top passed a third of the view; the last one when the view is at the end
// a page asked for (scrollToPage): it is the current one at once, and the pages the
// smooth scroll passes on its way do not change it — two quick «next» go two pages on
let seeking: { page: number; until: number } | null = null
let ticking = false
function setCurrent(n: number) {
  if (n === current.value) return
  current.value = n
  emit('page', n)
}
function onScroll() {
  if (ticking) return
  ticking = true
  requestAnimationFrame(() => {
    ticking = false
    const el = scroller.value
    if (!el) return
    const all = el.querySelectorAll<HTMLElement>('.rp-page')
    const mark = el.getBoundingClientRect().top + el.clientHeight / 3
    let n = 1
    all.forEach((p, i) => {
      if (p.getBoundingClientRect().top <= mark) n = i + 1
    })
    if (all.length && el.scrollTop + el.clientHeight >= el.scrollHeight - 2) n = all.length
    if (seeking) {
      if (n !== seeking.page && Date.now() < seeking.until) return
      seeking = null
    }
    setCurrent(n)
  })
}
watch(shown, () => nextTick(onScroll))

function scrollToPage(n: number, behavior: ScrollBehavior = 'smooth') {
  const el = scroller.value
  const page = el?.querySelectorAll<HTMLElement>('.rp-page')[n - 1]
  if (!el || !page) return
  const reduce = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches
  seeking = { page: n, until: Date.now() + 900 }
  setCurrent(n)
  el.scrollTo({ top: page.offsetTop - GUTTER, behavior: reduce ? 'auto' : behavior })
}

defineExpose({ scrollToPage, scroller })

// the skeleton has the page's proportions, at the size the pages will have
const skeleton = computed(() => pageSizeMm(undefined, props.definition))
</script>

<template>
  <div
    ref="scroller"
    class="rp"
    tabindex="0"
    role="region"
    :aria-label="label || $t('report.pagesRegion')"
    :aria-busy="pending ? 'true' : 'false'"
    @scroll.passive="onScroll"
  >
    <div v-if="pending && shown.length" class="rp-progress" aria-hidden="true"><span /></div>
    <div ref="stack" class="rp-stack" :class="{ dim: pending && shown.length }" :style="{ padding: `${GUTTER}px` }">
      <template v-if="shown.length">
        <div
          v-for="(url, i) in shown"
          :key="i"
          class="rp-page"
          :style="{ width: px(sizes[i].w), aspectRatio: `${sizes[i].w} / ${sizes[i].h}`, marginBottom: below(i) }"
        >
          <img
            v-for="image in imagesOf(i, url)"
            :key="image.key"
            :class="image.was ? 'was' : ['now', { in: under[i] }]"
            :src="image.src"
            :alt="image.was ? '' : $t('report.pageAlt', { n: i + 1, total: shown.length })"
            :aria-hidden="image.was || undefined"
            loading="lazy"
            decoding="async"
            draggable="false"
            @animationend="endFade"
          />
          <button
            v-for="h in byPage.get(i + 1) ?? []"
            :key="hotKey(h)"
            type="button"
            class="rp-hot"
            :class="[h.kind, { closed: h.closed }]"
            :style="boxStyle(h, i)"
            :aria-label="hotLabel(h)"
            :title="hotLabel(h)"
            @click="onHot(h, $event)"
          />
        </div>
        <div
          v-for="(s, i) in missing"
          :key="`end-${i}`"
          class="rp-end"
          :class="side"
          :style="{ width: px(s.w), height: px(s.h) }"
        ><span>{{ endLabel }}</span></div>
      </template>
      <div
        v-else-if="pending"
        class="rp-page rp-skeleton"
        :style="{ width: px(skeleton.w), aspectRatio: `${skeleton.w} / ${skeleton.h}` }"
        aria-hidden="true"
      >
        <!-- a header, three figures, a chart, a table's rows: sized by the page's width -->
        <span class="sk" style="width: 46%; aspect-ratio: 46 / 3.4" />
        <span class="sk rule" />
        <div class="sk-row">
          <span v-for="k in 3" :key="k" class="sk" style="width: 31.5%; aspect-ratio: 31.5 / 12" />
        </div>
        <span class="sk" style="width: 100%; aspect-ratio: 100 / 32" />
        <span
          v-for="r in 12"
          :key="r"
          class="sk"
          :style="{ width: r % 4 === 1 ? '100%' : '93%', marginLeft: r % 4 === 1 ? '0' : '7%', aspectRatio: r % 4 === 1 ? '100 / 2.8' : '93 / 2.2' }"
        />
      </div>
    </div>
  </div>
</template>

<style scoped>
.rp {
  position: relative; overflow: auto; min-height: 0; height: 100%;
  /* the desk under the paper: a step off the page's background, so a white page has an
     edge in the light themes too */
  background: color-mix(in srgb, var(--bg) 80%, var(--border)); outline: none; overscroll-behavior: contain;
  /* the scrollbar's room is kept: «fit» does not change width when it comes and goes */
  scrollbar-gutter: stable;
}
.rp:focus-visible { box-shadow: inset 0 0 0 2px var(--accent); }
.rp-stack {
  display: flex; flex-direction: column; align-items: center; gap: 20px;
  width: max-content; min-width: 100%; box-sizing: border-box;
  transition: opacity 0.12s ease;
}
/* a quick render does not blink; new pages are at full strength as soon as they are here */
.rp-stack.dim { opacity: 0.62; transition-delay: 0.15s; }
.rp-page {
  position: relative; flex-shrink: 0; background: #fff;
  border-radius: 2px; box-shadow: var(--shadow-2), 0 0 0 1px var(--border);
}
.rp-page img { display: block; width: 100%; height: 100%; user-select: none; }
.rp-page img.now { position: relative; }
.rp-page img.was { position: absolute; inset: 0; }
.rp-page img.in { animation: rp-in 100ms ease-out both; }
@keyframes rp-in { from { opacity: 0; } }

/* compared with a version that has more pages: the place of the one this side lacks */
.rp-end { flex-shrink: 0; display: flex; align-items: flex-start; justify-content: center; box-sizing: border-box; border: 2px dashed var(--border); border-radius: 2px; color: var(--muted); font-size: 13px; }
/* said in the half of the sheet this side is seen in */
.rp-end span { position: sticky; top: 56px; width: 50%; height: max-content; margin: 56px 0; text-align: center; }
.rp-end.left { justify-content: flex-start; }
.rp-end.right { justify-content: flex-end; }

/* where a click sorts or opens: invisible on the paper until pointed at or focused */
.rp-hot {
  position: absolute; padding: 0; margin: 0; min-height: 0; border: 0; border-radius: 2px;
  background: transparent; box-shadow: none; cursor: pointer;
}
.rp-hot:hover { background: color-mix(in srgb, var(--accent) 12%, transparent); box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--accent) 55%, transparent); }
.rp-hot:active { transform: none; background: color-mix(in srgb, var(--accent) 20%, transparent); }
.rp-hot:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; background: color-mix(in srgb, var(--accent) 10%, transparent); }

/* a render coming: a thin bar at the top of the view, the pages stay readable under it */
.rp-progress { position: sticky; top: 0; left: 0; height: 2px; margin-bottom: -2px; z-index: 2; overflow: hidden; }
.rp-progress span {
  position: absolute; inset: 0; width: 34%; background: var(--accent);
  animation: rp-slide 1.1s cubic-bezier(0.4, 0, 0.2, 1) infinite;
}
@keyframes rp-slide { from { transform: translateX(-100%); } to { transform: translateX(300%); } }

.rp-skeleton {
  background: var(--panel); box-shadow: 0 0 0 1px var(--border); overflow: hidden;
  display: flex; flex-direction: column; align-items: flex-start; padding: 6%; box-sizing: border-box;
}
/* heights from the width (aspect-ratio), spaces from the width (a margin's %): a page at
   any zoom has the same skeleton */
.rp-skeleton .sk { display: block; height: auto; border-radius: 3px; margin-bottom: 1.6%; background: var(--border-soft); }
.rp-skeleton .sk.rule { width: 100%; height: 1px; margin-bottom: 4%; }
.sk-row { display: flex; justify-content: space-between; width: 100%; margin-bottom: 2.4%; }
.sk-row .sk { margin-bottom: 0; }

@media (prefers-reduced-motion: reduce) {
  .rp-progress span { animation: none; width: 100%; opacity: 0.6; }
  .rp-stack { transition: none; }
}
</style>
