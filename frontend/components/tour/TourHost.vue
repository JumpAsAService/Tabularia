<script setup lang="ts">
// The guided tour on screen (the machine is composables/useTour.ts). One for the whole app, in
// app.vue: the pages each wrap their own shell and the editor has none, so a host in the shell
// would be rebuilt at every step. It goes to the step's page, WAITS for the anchor (an element
// with `data-tour="…"`), brings it into view, draws a spotlight round it and the card beside it.
//
// The dark is ONE veil for the whole tour, and the spotlight a hole cut in it (composables/tourLight.ts):
// to an anchor of the same page the hole travels, and the card comes when it has landed; when the page
// changes the hole shuts, the veil stays, and it opens on the new anchor once that is there and still.
// From the keyboard, and under reduced motion, everything is in its last place at once.
// An anchor that does not come in time is not a stop: the step stands as a card at the centre. It stands
// there after a second already, and goes to its place when the page has come: nobody is left in the dark
// with no word and no way out.
//
// It is not modal: the app under it stays clickable, and its own keys go on working. A page the
// person reaches by themselves ends the tour (what step it was is remembered, and the settings menu
// offers to resume it). While a dialog or a menu of the app is open the tour steps aside: a menu
// opened under the spotlight would be dimmed by it, and the card would lie on top of it.
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { isNavigationFailure, NavigationFailureType } from 'vue-router'
import {
  TOUR_MIN_WIDTH, tourCardKey, tourIsPublicPath, tourKeepsKey, useTour, tourPlaceCard, tourShouldAutostart, tourSpotBox,
  type TourBox, type TourSide, type TourStep,
} from '~/composables/useTour'
import {
  TOUR_CARD_MS, TOUR_CLOSE_MS, TOUR_TRAVEL_MS, tourHole, tourIsShut, tourLanded, tourRingCut, tourSetOut, tourShut, tourSight, tourVeilCut, type TourWay,
} from '~/composables/tourLight'

const { t } = useI18n()
const { user } = useAuth()
const tour = useTour()
const route = useRoute()
const router = useRouter()

const cardEl = ref<HTMLElement | null>(null)
const veilEl = ref<HTMLElement | null>(null)
const ringEl = ref<HTMLElement | null>(null)
const ready = ref(false) // the step has settled: its anchor is found, or it stands at the centre
const pos = ref<{ x: number; y: number; side: TourSide }>({ x: 0, y: 0, side: 'center' })
const announce = ref('')
const aside = ref(false) // a dialog or a menu of the app is open: the tour is not drawn

const still = ref(false) // this step was asked for with a key, or motion is reduced: nothing travels
const going = ref(false) // the card of the step before is fading: a press on it does not fall on the page below
const early = ref(false) // the card stands at the centre while its page is still coming

const step = tour.current
const isFirst = computed(() => step.value?.id === 'welcome')
// what the card says: it changes when the card is out of sight, not while it fades
const shown = ref<{ id: string; n: number; total: number; first: boolean; last: boolean } | null>(null)
const reduced = () => window.matchMedia('(prefers-reduced-motion: reduce)').matches

// ── Going to the step and finding its anchor ─────────────────────────────────

const POLL_MS = 50 // while the anchor is looked for
const POLL_SETTLED_MS = 250 // once the step stands: the anchor is only followed
const WAIT_MS = 6000 // a page that is slow to arrive: after this the step is a card at the centre
const EARLY_MS = 1000 // with nothing to light yet: the card comes first, at the centre
const WAIT_OPTIONAL_MS = 1500 // a step that is only there when the page has its anchor
const BEST_MS = 400 // for the best anchor, when a worse one is there already (a list before its row)
const STAY_MS = 250 // on the same page the light waits this long on the old anchor for the new one
const STEADY_MS = 700 // at most, for an anchor that is still moving (a page that settles, a scroll)
const BAR_PX = 64 // the top bar, and a little air
const FADE_MS = 100 // the card of the step before goes (the style below)

let token = 0 // the step being entered: an answer for an earlier one is dropped
let expectedPath = ''
let pushing = false
let timer: ReturnType<typeof setTimeout> | undefined
let frame = 0
let target: HTMLElement | null = null // this step's anchor
let aim: HTMLElement | null = null // the one the light is on: the step before's, until this one's is found
let box: TourBox | null = null // where that one is, in the window
let ahead: { box: TourBox; until: number } | null = null // where it will be when the page has scrolled to it
let hurry = false // the next step was asked for with a key
let goingTimer: ReturnType<typeof setTimeout> | undefined
let earlyTimer: ReturnType<typeof setTimeout> | undefined
let fresh = false // the tour has just started: its first card takes the focus
let returnTo: HTMLElement | null = null // where the focus was when it started

const visible = (el: Element) => { const r = el.getBoundingClientRect(); return r.width > 0 && r.height > 0 }
const FIELD = 'input, textarea, select, [contenteditable=""], [contenteditable="true"]'
// what the tour steps aside for (the card is a dialog too, but not a modal one)
const OVERLAY = '[aria-modal="true"], [role="menu"], .menu-pop, .gk-pop, .topbar .menu'
const overlayOpen = () => [...document.querySelectorAll(OVERLAY)].some((el) => !el.closest('[data-tour-layer]') && el.getClientRects().length > 0)
/** The focus is nowhere a person put it: on the page itself, or on the card. */
const focusIsFree = () => {
  const a = document.activeElement
  return !a || a === document.body || a === document.documentElement || !!cardEl.value?.contains(a)
}

function pick(s: TourStep): HTMLElement | null {
  for (const a of s.anchors) {
    const el = document.querySelector<HTMLElement>(`[data-tour="${CSS.escape(a)}"]`)
    if (el && visible(el)) return el
  }
  return null
}

const isBest = (s: TourStep, el: HTMLElement) => el.dataset.tour === s.anchors[0]

function sameBox(a: TourBox | null, b: TourBox | null) {
  return a === b || (!!a && !!b && Math.abs(a.x - b.x) < 0.5 && Math.abs(a.y - b.y) < 0.5 && Math.abs(a.w - b.w) < 0.5 && Math.abs(a.h - b.h) < 0.5)
}

type How = 'glide' | 'follow' | 'still'
const boxOf = (el: HTMLElement | null): TourBox | null => {
  const r = el?.isConnected ? el.getBoundingClientRect() : null
  return r && r.width > 0 && r.height > 0 ? { x: r.left, y: r.top, w: r.width, h: r.height } : null
}

// ── The light ────────────────────────────────────────────────────────────────

let way: TourWay | null = null // null: it has not been lit yet, the veil is whole
let painting = 0
let corner = -1 // the theme's radius, read again at every way

function paint() {
  painting = 0
  if (!way) return
  const now = performance.now()
  if (veilEl.value && ringEl.value) {
    const hole = tourHole(way, now)
    if (corner < 0) corner = parseFloat(getComputedStyle(ringEl.value).borderTopLeftRadius) || 0
    veilEl.value.style.clipPath = tourVeilCut(hole, corner)
    ringEl.value.style.clipPath = tourRingCut(hole, corner)
    if (tourLanded(way, now)) return
  } else if (!step.value) return
  painting = requestAnimationFrame(paint) // on its way, or the veil is not on the page yet
}

/** The light goes there (null: it shuts where it is). `follow`: the anchor moved under it, and it moves with it. */
function light(anchor: TourBox | null, how: How) {
  const now = performance.now()
  const here = way && tourHole(way, now)
  if (!anchor) {
    if (!way || !here || tourIsShut(way.goal)) return
    way = tourSetOut(here, tourShut(here), now, how === 'still' ? 0 : TOUR_CLOSE_MS)
  } else {
    const goal = tourSight(tourSpotBox(anchor), { w: window.innerWidth, h: window.innerHeight })
    if (how === 'follow' && way && !tourIsShut(way.goal)) way = { ...way, goal }
    else way = tourSetOut(!here || tourIsShut(here) ? tourShut(goal) : here, goal, now, how === 'still' ? 0 : TOUR_TRAVEL_MS)
  }
  if (how !== 'follow') corner = -1
  if (painting) cancelAnimationFrame(painting)
  paint()
}

let unseen = false // the card was not on screen when it was last looked at: it has no place to come from
/** The card beside the anchor. One that is in sight goes to a new place, it does not jump there. */
function seat(how: How) {
  const el = cardEl.value
  if (!el) return
  if (!el.offsetWidth) { unseen = true; return } // aside, behind a menu or a dialog
  const p = tourPlaceCard(box, { w: el.offsetWidth, h: el.offsetHeight }, { w: window.innerWidth, h: window.innerHeight })
  const was = pos.value
  const back = unseen
  unseen = false
  if (p.x === was.x && p.y === was.y && p.side === was.side) return
  pos.value = p
  if (back || !ready.value || still.value || (how !== 'glide' && p.side === was.side)) return
  el.animate([{ translate: `${was.x - p.x}px ${was.y - p.y}px` }, { translate: '0 0' }], { duration: TOUR_TRAVEL_MS, easing: 'cubic-bezier(0.16, 1, 0.3, 1)' })
}

/** Where the anchor and the card are now. */
function measure(how: How) {
  let next = boxOf(aim)
  if (ahead) {
    if (sameBox(ahead.box, next)) ahead = null
    else if (performance.now() < ahead.until) next = ahead.box
    else { ahead = null; how = 'glide' }
  }
  if (!sameBox(box, next)) {
    box = next
    light(next, still.value ? 'still' : how)
  }
  if (ready.value) seat(how)
}

function schedule() {
  if (!frame) frame = requestAnimationFrame(() => { frame = 0; measure('follow') })
}

function stopWatching() {
  if (!import.meta.client) return
  if (timer) clearTimeout(timer)
  timer = undefined
  clearTimeout(earlyTimer)
  if (frame) cancelAnimationFrame(frame)
  frame = 0
  window.removeEventListener('resize', schedule)
  window.removeEventListener('scroll', schedule, true)
}

// A step that talks about what a chosen node shows chooses one, when the person has not: the last
// operation of the flow, whose data are the most worked. Pressed as a click, so the editor does
// what it does for a person's own. False while there is no node to press yet (the step's anchor,
// the preview's frame, is on the page before the flow's nodes are).
function press(s: TourStep): boolean {
  if (!s.press || document.querySelector('.vue-flow__node.selected')) return true
  const all = document.querySelectorAll<HTMLElement>(`[data-tour="${CSS.escape(s.press)}"]`)
  const el = all[all.length - 1]
  if (!el) return false
  el.click()
  return true
}

/**
 * Brings an anchor below the bar and inside the window: a taller one by its top, and only if that is not
 * in sight. A page that scrolls there slowly is told at once where the anchor will stop: the light goes
 * straight to that place, and the anchor comes under it.
 */
function bring(el: HTMLElement, smooth: boolean) {
  const r = el.getBoundingClientRect()
  const tall = r.height > window.innerHeight - BAR_PX
  if (r.top >= BAR_PX - 8 && (tall ? r.top < window.innerHeight / 2 : r.bottom <= window.innerHeight)) return
  const was = el.style.scrollMargin
  const go = (behavior: ScrollBehavior) => el.scrollIntoView({ block: tall ? 'start' : 'nearest', behavior })
  const scrolled: [Element, number, number][] = []
  for (let up = el.parentElement; up; up = up.parentElement) scrolled.push([up, up.scrollLeft, up.scrollTop])
  el.style.scrollMargin = `${BAR_PX}px 0 12px`
  go('instant')
  const end = boxOf(el)
  if (smooth && end) {
    for (const [up, left, top] of scrolled) if (up.scrollLeft !== left || up.scrollTop !== top) up.scrollTo({ left, top, behavior: 'instant' })
    go('smooth')
    ahead = { box: end, until: performance.now() + STEADY_MS }
  }
  el.style.scrollMargin = was
}

const pause = (ms: number) => new Promise<void>((done) => setTimeout(done, ms))

/** The light has landed, and what it is on stands still (the page may have scrolled to bring it here). */
async function landed(mine: number) {
  const began = performance.now()
  await pause(TOUR_CARD_MS - 40)
  for (let seen: TourBox | null = null; mine === token && performance.now() - began < STEADY_MS;) {
    const now = boxOf(aim)
    if (ahead || sameBox(seen, now)) return // its last place is known, or it stands in it
    seen = now
    await pause(40)
  }
}

let settling = 0
async function settle(mine: number) {
  if (mine !== token || !step.value || settling === mine) return
  settling = mine
  try { await show(mine) } finally { if (settling === mine) settling = 0 }
}

/** The page is slow: the step is told meanwhile, and the light goes on being waited for. Not over a question of the app. */
function comeEarly(mine: number) {
  if (mine !== token || ready.value || settling === mine) return
  if (overlayOpen()) { earlyTimer = setTimeout(() => comeEarly(mine), POLL_SETTLED_MS); return }
  early.value = true
  void settle(mine)
}

async function show(mine: number) {
  const quick = still.value
  const there = ready.value // it came early: only its place changes, the focus stays where the person has it
  if (target) bring(target, !quick)
  aim = target
  measure('glide')
  if (!quick) {
    if (aim) await landed(mine)
    else if (going.value) await pause(FADE_MS)
    if (mine !== token || !step.value) return
    measure('follow')
  }
  shown.value = { id: step.value!.id, n: tour.index.value + 1, total: tour.total.value, first: isFirst.value, last: tour.index.value + 1 >= tour.total.value }
  await nextTick()
  if (mine !== token || !step.value) return
  seat('still') // the card's own size is known now
  going.value = false
  ready.value = true
  if (there) return
  // The card takes the focus (a dialog's name and description are then read out) unless the person
  // has put it somewhere of their own meanwhile: then the step is only announced.
  const first = fresh
  fresh = false
  const take = focusIsFree() || (first && !document.activeElement?.closest(FIELD))
  announce.value = take ? '' : t('tour.announce', { n: tour.index.value + 1, total: tour.total.value, title: t(`tour.steps.${step.value.id}.title`) })
  await nextTick()
  if (take && mine === token) cardEl.value?.focus({ preventScroll: true })
}

async function enter(s: TourStep) {
  const mine = ++token
  stopWatching()
  still.value = hurry || reduced()
  hurry = false
  // the card goes; for a moment it still takes the presses, or they would fall on the page below
  clearTimeout(goingTimer)
  going.value = !still.value && (ready.value || going.value)
  if (going.value) goingTimer = setTimeout(() => { going.value = false }, TOUR_CARD_MS)
  ready.value = false
  early.value = false
  if (s.anchors.length && !s.optional) earlyTimer = setTimeout(() => comeEarly(mine), EARLY_MS)
  target = null
  ahead = null
  let moved = !aim // the light has to open, on a page that may still be settling
  const shut = () => { aim = null; box = null; ahead = null; light(null, still.value ? 'still' : 'glide') }
  if (!s.anchors.length) shut()
  if (s.route) {
    const want = new URL(s.route, window.location.origin)
    const here = route
    const there = here.path === want.pathname && [...want.searchParams].every(([k, v]) => String(here.query[k]) === v)
    expectedPath = want.pathname
    if (here.path !== want.pathname) { moved = true; shut() }
    // (a page asked for a moment ago and still on its way is called off by asking for this one)
    if (!there || pushing) {
      // A navigation the page refuses does not throw, it answers with a failure: an editor with
      // unsaved changes asked, and the person chose to stay. The step's page is not this one, so
      // the tour ends here, remembering the step (the menu offers to resume it).
      let refused: unknown
      pushing = true
      try { refused = await router.push(s.route) } catch (e) { refused = e }
      if (mine !== token) return
      pushing = false
      if (isNavigationFailure(refused, NavigationFailureType.duplicated)) refused = undefined // here already
      if (refused) { expectedPath = route.path; tour.leave(); return }
    }
  } else {
    expectedPath = route.path
  }
  if (mine !== token) return

  const started = performance.now()
  const limit = s.optional ? WAIT_OPTIONAL_MS : WAIT_MS
  let pressed = false
  let seen: TourBox | null = null
  let found = 0
  window.addEventListener('resize', schedule)
  window.addEventListener('scroll', schedule, true)
  const tick = () => {
    if (mine !== token) return
    const was = aside.value
    aside.value = overlayOpen()
    if (s.anchors.length) {
      // the best anchor may come after a worse one (a node after its canvas): the spotlight moves on
      target = pick(s)
      if (!ready.value || early.value) {
        if (target) {
          // a page that has just come is still finding its place: the light opens on what stands still
          if (moved && settling !== mine) bring(target, false)
          const now = boxOf(target)
          found ||= performance.now()
          const since = performance.now() - found
          const stands = !moved || sameBox(seen, now) || since > STEADY_MS
          if (stands && (isBest(s, target) || since > BEST_MS) && settling !== mine) {
            early.value = false
            void settle(mine)
          }
          seen = now
        } else if (performance.now() - started > limit) {
          if (s.optional) { hurry = still.value; tour.passOver(); return }
          early.value = false
          void settle(mine)
        } else if (aim && (!boxOf(aim) || performance.now() - started > STAY_MS)) {
          moved = true
          shut()
        }
      } else aim = target
    } else if (!ready.value) void settle(mine)
    if (ready.value && !early.value) {
      if (!pressed && performance.now() - started < WAIT_MS) pressed = press(s)
      measure('glide')
    }
    if (ready.value) {
      // back from behind a menu or a dialog that has closed: the card finds its place, and has the focus again if nobody else does
      if (was && !aside.value) void nextTick(() => { seat('still'); if (focusIsFree()) cardEl.value?.focus({ preventScroll: true }) })
    }
    timer = setTimeout(tick, ready.value && !early.value ? POLL_SETTLED_MS : POLL_MS)
  }
  tick()
}

watch(step, (s, old) => {
  if (s) {
    if (!old) { fresh = true; returnTo = document.activeElement as HTMLElement | null }
    void enter(s)
    return
  }
  // The tour is over. The card goes, and a focus that was on it would fall on nothing: it goes back
  // where it was when the tour started, or to the gear, whose menu is where the tour is found again.
  const had = !!cardEl.value?.contains(document.activeElement)
  token++; stopWatching(); ready.value = false; early.value = false; aside.value = false; target = null
  clearTimeout(goingTimer); going.value = false; shown.value = null; hurry = false
  aim = null; box = null; way = null; ahead = null
  if (painting) cancelAnimationFrame(painting)
  painting = 0
  const back = returnTo
  returnTo = null
  if (had) void nextTick(() => {
    const to = back && back !== document.body && back.isConnected && visible(back) ? back : document.querySelector<HTMLElement>('[data-tour="settings"] button')
    to?.focus({ preventScroll: true })
  })
}, { immediate: true })

// the person went to another page by themselves: the tour ends here, remembering the step
watch(() => route.path, (p) => {
  if (tour.active.value && !pushing && p !== expectedPath) tour.leave()
})

// ── Keys ─────────────────────────────────────────────────────────────────────

function onCardKey(e: KeyboardEvent) {
  if (e.defaultPrevented) return
  // the keys that act on a list stay here: the page below has listeners of its own for them
  if (tourKeepsKey(e)) e.stopPropagation()
  const onButton = !!(e.target as HTMLElement | null)?.closest('button')
  const act = tourCardKey(e, { ready: ready.value, first: isFirst.value, onButton })
  if (!act) return
  e.preventDefault()
  if (act === 'leave') { tour.leave(); return }
  hurry = true
  if (act === 'next') tour.next()
  else tour.back()
}

/**
 * «Next» and «Back». A button pressed with a key is like the arrows: at once, and not before the step is
 * there. The second press of a double click is not another «Next»: a step would go by unseen.
 */
function turn(e: MouseEvent, go: () => void) {
  if (e.detail > 1) return
  const key = e.detail === 0
  if (key && !ready.value) return
  hurry = key
  turnedAt = performance.now()
  go()
}
let turnedAt = -Infinity
const DOUBLE_MS = 600
/** The card may have gone elsewhere under a double click: its second press is not one on the page below either. */
function secondPress(e: MouseEvent) {
  if (e.detail < 2 || performance.now() - turnedAt > DOUBLE_MS) return
  e.preventDefault()
  e.stopPropagation()
}

// Esc from the app below leaves the tour too, but only when nothing else is using it: a focus on the page
// itself, not in a field or a menu. It leaves, it does not skip: the menu still offers to resume.
function onDocKey(e: KeyboardEvent) {
  if (!tour.active.value || e.key !== 'Escape' || e.defaultPrevented || e.repeat || aside.value) return
  const a = document.activeElement
  if (cardEl.value?.contains(a)) return
  if (!a || a === document.body || a === document.documentElement) tour.leave()
}

// ── The first visit ──────────────────────────────────────────────────────────

let decided = false
async function maybeAutostart() {
  if (!import.meta.client || decided || !user.value || tourIsPublicPath(route.path)) return
  decided = true
  tour.readStored()
  if (tour.stored.value) return // seen, skipped or left half way: asks nothing
  if (window.innerWidth < TOUR_MIN_WIDTH) return
  if (tour.knowsNoSample()) return // found without one earlier in this session: nothing is asked again
  const who = user.value.id
  if (!(await tour.ensureSample())) return
  await new Promise((r) => setTimeout(r, 900)) // the page settles first
  if (user.value?.id !== who) return
  // someone already typing (a link straight into a page with a field) is not interrupted: the
  // tour waits for the next page
  if (document.activeElement?.closest(FIELD)) { decided = false; return }
  tour.readStored()
  if (tourShouldAutostart({
    stored: tour.stored.value, sampleFound: true, width: window.innerWidth, path: route.path,
    modalOpen: overlayOpen(),
  }) && !tour.active.value) void tour.start()
}
// another person on this tab: a tour on screen was the other's, and what is remembered is read again
watch(() => user.value?.id, () => { decided = false; tour.leave(); tour.readStored(); void maybeAutostart() })
watch(() => route.path, () => { void maybeAutostart() })

let mql: MediaQueryList | null = null
const onNarrow = () => {
  tour.narrow.value = !!mql?.matches
  if (mql?.matches) tour.leave()
}

onMounted(() => {
  mql = window.matchMedia(`(max-width: ${TOUR_MIN_WIDTH - 1}px)`)
  mql.addEventListener('change', onNarrow)
  tour.narrow.value = mql.matches
  document.addEventListener('keydown', onDocKey)
  window.addEventListener('click', secondPress, true)
  window.addEventListener('dblclick', secondPress, true)
  void maybeAutostart()
})
onBeforeUnmount(() => {
  token++
  stopWatching()
  clearTimeout(goingTimer)
  if (painting) cancelAnimationFrame(painting)
  mql?.removeEventListener('change', onNarrow)
  document.removeEventListener('keydown', onDocKey)
  window.removeEventListener('click', secondPress, true)
  window.removeEventListener('dblclick', secondPress, true)
})
</script>

<template>
  <Teleport to="body">
    <Transition name="tour">
      <div v-if="step" v-show="!aside" class="tour" :class="{ ready, going, still }" data-tour-layer>
        <div ref="veilEl" class="tour-veil" aria-hidden="true" />
        <div ref="ringEl" class="tour-ring" aria-hidden="true" />
        <div
          v-if="shown"
          ref="cardEl"
          class="tour-card"
          :class="`side-${pos.side}`"
          role="dialog"
          data-tour-card
          :aria-labelledby="`tour-title-${shown.id}`"
          :aria-describedby="`tour-text-${shown.id}`"
          tabindex="-1"
          :style="{ left: `${pos.x}px`, top: `${pos.y}px` }"
          @keydown="onCardKey"
        >
          <p class="tour-count">{{ t('tour.progress', { n: shown.n, total: shown.total }) }}<span v-if="early" class="tour-coming" role="status"> · {{ t('tourWait.coming') }}</span></p>
          <h2 :id="`tour-title-${shown.id}`">{{ t(`tour.steps.${shown.id}.title`) }}</h2>
          <p :id="`tour-text-${shown.id}`" class="tour-text">{{ t(`tour.steps.${shown.id}.text`) }}</p>
          <div class="tour-actions">
            <!-- at the last step there is nothing left to skip -->
            <button v-if="!shown.last" type="button" class="tour-skip" @click="tour.skip()">{{ shown.first ? t('tour.notNow') : t('tour.skip') }}</button>
            <span class="tour-gap" />
            <button v-if="!shown.first" type="button" @click="turn($event, tour.back)">{{ t('tour.back') }}</button>
            <button type="button" class="primary" @click="turn($event, tour.next)">{{ shown.first ? t('tour.start') : shown.last ? t('tour.done') : t('tour.next') }}</button>
          </div>
        </div>
        <p class="sr-only" role="status" aria-live="polite">{{ announce }}</p>
      </div>
    </Transition>
  </Teleport>
</template>

<style scoped>
.tour { position: relative; z-index: 1790; } /* above the app while it fades too */
/* the dark and the line round the light: two whole sheets, cut by TourHost's paint() */
.tour-veil, .tour-ring { position: fixed; inset: 0; pointer-events: none; }
.tour-veil { background: var(--scrim); }
.tour-ring { background: var(--accent); border-radius: var(--radius); clip-path: path("M0 0z"); }
.tour-card {
  position: fixed; z-index: 10;
  width: min(360px, calc(100vw - 32px)); box-sizing: border-box;
  padding: 16px 18px 14px;
  background: var(--panel); color: var(--text);
  border: 1px solid var(--border); border-radius: 14px; box-shadow: var(--shadow-2);
  opacity: 0; pointer-events: none;
  transition: opacity var(--dur-1) ease-out;
}
.tour.going .tour-card { pointer-events: auto; }
.tour.ready .tour-card { opacity: 1; pointer-events: auto; animation: tour-card-in var(--dur-3) var(--ease-out); }
.tour.still .tour-card { animation: none; transition: none; }
/* the card comes out of what it is about */
.side-below { --out: 0, -8px; }
.side-above, .side-inside { --out: 0, 8px; }
.side-right { --out: -8px, 0; }
.side-left { --out: 8px, 0; }
.side-center { --out: 0, 8px; }
@keyframes tour-card-in { from { opacity: 0; transform: translate(var(--out)); } }
.tour-card:focus { outline: none; }
.tour-count { margin: 0 0 6px; font-size: 10.5px; font-weight: 600; letter-spacing: 0.05em; text-transform: uppercase; color: var(--muted); font-variant-numeric: tabular-nums; }
.tour-coming { animation: tour-coming 1.6s ease-in-out infinite alternate; }
@keyframes tour-coming { to { opacity: 0.45; } }
@media (prefers-reduced-motion: reduce) { .tour-coming { animation: none; } }
.tour-card h2 { margin: 0 0 6px; font-size: 15px; font-weight: 600; line-height: 1.3; }
.tour-text { margin: 0; font-size: 13px; line-height: 1.55; }
.tour-actions { display: flex; align-items: center; gap: 8px; margin-top: 14px; }
.tour-gap { flex: 1; }
.tour-skip { color: var(--muted); border-color: transparent; background: transparent; }
/* the dark comes and goes as one: at the start, at the end, and round a menu it steps aside for */
.tour-enter-active { transition: opacity var(--dur-3) ease-out; }
.tour-leave-active { transition: opacity var(--dur-2) ease-out; pointer-events: none; }
.tour-leave-active .tour-card { pointer-events: none; }
.tour-enter-from, .tour-leave-to { opacity: 0; }
@media (forced-colors: active) { .tour-ring { forced-color-adjust: none; background: Highlight; } }
</style>
