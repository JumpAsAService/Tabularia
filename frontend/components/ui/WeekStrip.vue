<script setup lang="ts">
// A week, seven days by twenty-four hours, with how much is already planned in each hour. Two uses:
//
// - alone (the Flows page, ScheduleLoad.vue): the load, in the theme's accent;
// - with `cron` (the schedule dialog): the load goes to grey and the launches of this schedule are
//   the marks over it. Once a day at one time, the marks are a column the hand moves along the day
//   by quarters of an hour; the names of the days put a day in and out. What it says comes back as
//   a cron expression (`change`), so the field and its sentence follow.
//
// Only `transform` and `opacity` move, and only for the pointer: a key, or reduced motion, changes
// everything at once (composables/lastPress.ts).
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { TriangleAlert } from 'lucide-vue-next'
import type { ScheduleLoad } from '~/composables/useApi'
import { byHand } from '~/composables/lastPress'
import {
  changedHours, clockTime, cronWeek, dailyCron, EVERY_DAY, hourCompany, loadShade, nudgeTime, onlyTime,
  QUARTER, quarterAt, toggleCronDay, weekFirings, weekLoad,
} from '~/composables/cronWeek'

const props = defineProps<{
  load: ScheduleLoad | null
  /** the expression being written; without it the strip only shows the load */
  cron?: string
  /** the expression the server has already counted in the load: it is not company for itself */
  counted?: string | null
}>()
const emit = defineEmits<{ (e: 'change', cron: string): void }>()

const { t } = useI18n()
const DAYS = computed(() => (['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'] as const).map((d) => t(`scheduleLoad.weekday${d}`)))
const HOURS = Array.from({ length: 24 }, (_, h) => h)

// ── what is planned already ──
const hours = computed(() => weekLoad(props.load, props.counted ? cronWeek(props.counted) : null))
const most = computed(() => Math.max(0, ...hours.value.map((h) => h.count)))

// ── this schedule ──
const plans = computed(() => props.cron !== undefined)
const week = computed(() => (props.cron === undefined ? null : cronWeek(props.cron)))
const time = computed(() => onlyTime(week.value))
/** Nothing written yet: a press on the week is the first answer, every day at that time. */
const blank = computed(() => plans.value && !props.cron!.trim())
const placeable = computed(() => time.value !== null || blank.value)
/** Not finished yet, or not the same every week (a day of the month): the strip steps back and says so. */
const weekless = computed(() => plans.value && !week.value && !blank.value)
const lit = computed(() => new Set(week.value?.days))
/** Fires several times a day: what lights up is the hour, from its first minute to its last. */
const many = computed(() => (week.value && time.value === null ? week.value : null))
const barOf = (m: number[]) => ({ left: `${(m[0] / 60) * 100}%`, right: `${100 - (m[m.length - 1] / 60) * 100}%` })
/** The last one drawn: it keeps its shape while it goes. */
const bar = ref(barOf(many.value?.minutes ?? [0]))
const fires = (i: number) => !!many.value && many.value.days.includes(Math.floor(i / 24)) && many.value.hours.includes(i % 24)

// the column stays where it last was while it is not there, and comes back in its place
const place = ref(time.value ?? 0)
/** The change of the moment is not the pointer's: nothing travels. */
const still = ref(true)
/** The column was not there: it appears in its place, it does not come from the old one. */
const fresh = ref(false)
/** It has just been let go: it settles, a shorter way. */
const letGo = ref(false)
watch(() => props.cron, (_, was) => {
  still.value = !byHand()
  fresh.value = was === undefined || onlyTime(cronWeek(was)) === null
  if (hand.value === null) letGo.value = false
  if (time.value !== null) place.value = time.value
  if (many.value) bar.value = barOf(many.value.minutes)
})

const company = computed(() => (time.value === null || !props.load ? null : hourCompany(hours.value, time.value, week.value!.days)))
const crowdedOn = (day: number) => time.value !== null && hours.value[day * 24 + Math.floor(time.value / 60)].crowded
const companyText = computed(() => {
  const c = company.value
  if (!c) return ''
  if (!c.most) return t('weekStrip.alone')
  const n = c.every ? t('weekStrip.company', { n: c.most }, c.most) : t('weekStrip.companyUpTo', { n: c.most }, c.most)
  return c.crowded ? `${t('weekStrip.crowded')}: ${n}` : n
})

// ── the hand ──
const field = ref<HTMLElement | null>(null)
const column = ref<HTMLElement | null>(null)
/** Where the held column is along the day, 0 to 1, between one quarter and the next too. */
const hand = ref<number | null>(null)
const holding = ref(false)
let box = { left: 0, top: 0, width: 1, height: 1 }
let grip = 0
let startX = 0
let before = ''
/** How near the column a press takes it instead of calling it (px). */
const NEAR = 9
/** A press that calls the column lets it arrive; only a hand that moves on takes it along (px). */
const STARTS = 3
/** The middle of the column is what comes under the pointer, not its edge (px). */
const MIDDLE = 3.5

const measure = () => { const b = field.value!.getBoundingClientRect(); box = { left: b.left, top: b.top, width: b.width || 1, height: b.height || 1 } }
const onColumn = (e: PointerEvent) => time.value !== null
  && (Math.abs(e.clientX - MIDDLE - box.left - (time.value / 1440) * box.width) <= NEAR || !!(e.target as Element).closest('.ws-say'))
const along = (x: number) => (x - box.left) / box.width

function moveTo(at: number) {
  if (at !== time.value) emit('change', dailyCron(at, week.value?.days ?? EVERY_DAY))
}
function press(e: PointerEvent) {
  if (e.button !== 0 || !placeable.value) return
  measure()
  const onIt = onColumn(e)
  before = props.cron!
  startX = e.clientX
  grip = onIt ? along(e.clientX) - time.value! / 1440 : MIDDLE / box.width
  holding.value = true
  letGo.value = false
  pointed.value = null
  field.value!.setPointerCapture(e.pointerId)
  if (!onIt) moveTo(quarterAt(along(e.clientX - MIDDLE)))
  // for the arrows, once it is there; the press itself gives the focus to nothing (@mousedown)
  void nextTick(() => column.value?.focus({ preventScroll: true }))
  window.addEventListener('keydown', escape, true)
}
function move(e: PointerEvent) {
  if (!holding.value) { point(e); return }
  if (hand.value === null && Math.abs(e.clientX - startX) < STARTS) return
  const part = Math.min((1440 - QUARTER) / 1440, Math.max(0, along(e.clientX) - grip))
  hand.value = part
  moveTo(quarterAt(part))
}
function release() {
  if (!holding.value) return
  holding.value = false
  window.removeEventListener('keydown', escape, true)
  if (hand.value === null) return
  letGo.value = true
  hand.value = null
}
function giveBack() {
  if (!holding.value) return
  release()
  emit('change', before)
}
/** Esc while it is held puts it back where it was, and leaves the dialog open. */
function escape(e: KeyboardEvent) {
  if (e.key !== 'Escape') return
  e.preventDefault()
  e.stopImmediatePropagation()
  giveBack()
}
onBeforeUnmount(() => window.removeEventListener('keydown', escape, true))

function nudge(e: KeyboardEvent) {
  const way = { ArrowRight: 1, ArrowUp: 1, ArrowLeft: -1, ArrowDown: -1 }[e.key]
  if (!way || time.value === null || e.ctrlKey || e.metaKey || e.altKey) return
  e.preventDefault()
  moveTo(nudgeTime(time.value, way * (e.shiftKey ? 60 : QUARTER)))
}
/** A day in or out; the last one stays, a schedule needs one. */
const lastDay = (day: number) => lit.value.size === 1 && lit.value.has(day)
function toggleDay(day: number) {
  if (week.value && !lastDay(day)) emit('change', toggleCronDay(props.cron!, day))
}

// ── an hour looked at ──
const pointed = ref<number | null>(null)
/** The quarter under the pointer, where a press would bring the column. */
const ghost = ref<number | null>(null)
function point(e: PointerEvent) {
  if (e.pointerType === 'touch' && plans.value) return
  if (onColumn(e)) { leave(); return } // about to be taken: nothing over it
  const day = Math.floor(((e.clientY - box.top) / box.height) * 7), hour = Math.floor(along(e.clientX) * 24)
  pointed.value = day >= 0 && day < 7 && hour >= 0 && hour < 24 ? day * 24 + hour : null
  ghost.value = placeable.value && pointed.value !== null ? quarterAt(along(e.clientX - MIDDLE)) : null
}
const leave = () => { pointed.value = null; ghost.value = null }
/** The load alone is walked with the arrows, an hour at a time. */
function walk(e: KeyboardEvent) {
  const step = { ArrowRight: 1, ArrowLeft: -1, ArrowDown: 24, ArrowUp: -24 }[e.key]
  if (e.key === 'Escape' && pointed.value !== null) { pointed.value = null; e.stopPropagation(); return }
  if (!step || e.ctrlKey || e.metaKey || e.altKey) return
  e.preventDefault()
  const next = (pointed.value ?? -1) + step
  pointed.value = pointed.value === null ? 0 : next >= 0 && next < 168 ? next : pointed.value
}
const tip = computed(() => {
  const i = pointed.value
  if (i === null || holding.value || !props.load) return null
  const h = hours.value[i], hour = i % 24, day = Math.floor(i / 24)
  if (plans.value && !h.count) return null
  return {
    day, at: (hour + 0.5) / 24,
    when: `${DAYS.value[day]} ${clockTime(hour * 60)}`,
    what: h.count ? t('weekStrip.launches', { n: h.count }, h.count) : t('weekStrip.free'),
    peak: h.critical ? t('weekStrip.peak', { peak: h.peak, cap: props.load.worker_capacity }) : '',
  }
})

// ── what a schedule just saved has changed: its hours are tinted once ──
const cells = ref<HTMLElement | null>(null)
const TOLD_MS = 900
/** Called by who has read the load again, with the load that was drawn. */
function tellChanges(was: ScheduleLoad | null) {
  if (!was || window.matchMedia('(prefers-reduced-motion: reduce)').matches) return
  for (const i of changedHours(weekLoad(was), hours.value)) {
    cells.value?.children[i]?.animate([{ opacity: 1 }, { opacity: 1, offset: 0.25 }, { opacity: 0 }], { duration: TOLD_MS, easing: 'ease-out', pseudoElement: '::after' })
  }
}
defineExpose({ tellChanges })

const summary = computed(() => DAYS.value.map((name, d) => {
  const busy = HOURS.filter((h) => hours.value[d * 24 + h].count).map((h) => `${clockTime(h * 60)} (${hours.value[d * 24 + h].count})`)
  return `${name}: ${busy.join(', ') || t('weekStrip.free')}`
}))
</script>

<template>
  <div
    class="ws" :class="{ plan: plans, still, fresh, held: holding, dragging: hand !== null, settle: letGo, placeable, weekless }"
    :style="{ '--at': hand ?? place / 1440 }"
  >
    <div v-if="plans" class="ws-days" role="group" :aria-label="$t('weekStrip.days')">
      <button
        v-for="(name, d) in DAYS" :key="d" type="button" class="ws-day" :class="{ on: lit.has(d) }"
        :aria-pressed="lit.has(d)" :disabled="!week" :aria-disabled="lastDay(d) || undefined"
        :title="lastDay(d) ? $t('weekStrip.lastDay') : undefined" @click="toggleDay(d)"
      >{{ name }}</button>
    </div>
    <div v-else class="ws-days" aria-hidden="true"><span v-for="(name, d) in DAYS" :key="d" class="ws-day">{{ name }}</span></div>

    <div
      ref="field" class="ws-field"
      :tabindex="plans ? undefined : 0" :role="plans ? undefined : 'group'" :aria-label="plans ? undefined : $t('weekStrip.loadLabel')"
      @pointerenter="measure" @pointerdown="press" @mousedown="placeable && $event.preventDefault()" @pointermove="move" @pointerup="release" @pointercancel="giveBack"
      @pointerleave="leave" @keydown="!plans && walk($event)" @blur="leave"
    >
      <div ref="cells" class="ws-cells" aria-hidden="true">
        <i
          v-for="(h, i) in hours" :key="i" :class="{ crit: h.critical, fires: fires(i), here: tip && pointed === i }"
          :style="{ '--load': loadShade(h.count, most) }"
        ><b v-if="plans" :style="bar" /></i>
      </div>

      <template v-if="plans">
        <span v-if="ghost !== null && !holding && ghost !== time" class="ws-ghost" :style="{ '--ghost': ghost / 1440 }" aria-hidden="true" />
        <div
          ref="column" class="ws-col" :class="{ off: time === null }" role="slider" :tabindex="time === null ? -1 : 0"
          :aria-hidden="time === null || undefined" :aria-label="$t('weekStrip.time')" aria-valuemin="0" aria-valuemax="1439"
          :aria-valuenow="place" :aria-valuetext="[clockTime(place), companyText].filter(Boolean).join(', ')" @keydown="nudge"
        >
          <span v-for="(_, d) in DAYS" :key="d" class="ws-mark" :class="{ on: time !== null && lit.has(d), warn: crowdedOn(d) }" :style="{ '--d': d }" />
        </div>
        <p class="ws-say" :class="{ off: time === null, warn: company?.crowded }" aria-hidden="true">
          <TriangleAlert v-if="company?.crowded" :size="12" /><b>{{ clockTime(time ?? place) }}</b><span v-if="companyText">{{ companyText }}</span>
        </p>
        <p class="ws-note" :class="{ off: time !== null }">
          {{ many ? $t('weekStrip.perWeek', { n: weekFirings(many) }, weekFirings(many)) : blank ? $t('weekStrip.choose') : weekless ? $t('weekStrip.noWeek') : '' }}
        </p>
      </template>

      <p v-if="tip" class="ws-tip" :class="{ above: tip.day > 3 }" :style="{ '--x': tip.at, '--d': tip.day }" :aria-live="plans ? undefined : 'polite'">
        <b>{{ tip.when }}</b> {{ tip.what }}<span v-if="tip.peak" class="ws-peak">{{ tip.peak }}</span>
      </p>
    </div>

    <div class="ws-hours" aria-hidden="true"><span v-for="h in HOURS" :key="h" :class="{ third: h % 3 === 0 }">{{ String(h).padStart(2, '0') }}</span></div>
    <ul v-if="!plans" class="sr-only"><li v-for="line in summary" :key="line">{{ line }}</li></ul>
  </div>
</template>

<style scoped>
.ws {
  --row: 24px;
  --ink: var(--accent);
  /* softer than --ease-out, which is there in two frames: here the way is what one looks at */
  --move: 240ms cubic-bezier(0.22, 0.61, 0.36, 1);
  position: relative;
  display: grid; grid-template-columns: max-content minmax(0, 1fr); column-gap: 8px;
  user-select: none;
}
.ws.plan { --row: 20px; --ink: var(--muted); padding-top: 28px; }
.ws.settle { --move: 180ms var(--ease-out); }

.ws-days { display: grid; grid-auto-rows: var(--row); align-items: center; }
.ws-day { font-size: 11px; line-height: 1; color: var(--muted); }
.plan .ws-day {
  height: calc(var(--row) - 2px); min-width: 38px; padding: 0 7px; border: 0; border-radius: var(--radius-small);
  background: transparent; box-shadow: none; transition: background-color var(--dur-2), color var(--dur-2), transform var(--dur-1) ease-out;
}
.plan .ws-day.on { background: var(--tint-accent); color: var(--text); font-weight: 600; }
.plan .ws-day:hover:not(:disabled) { color: var(--text); background: color-mix(in srgb, var(--accent) 22%, transparent); }
.plan .ws-day[aria-disabled="true"] { cursor: default; }
.plan .ws-day:disabled { opacity: 1; }

/* the width of the day is the unit everything on it is placed by (cqw) */
.ws-field { position: relative; container-type: inline-size; height: calc(var(--row) * 7); border-radius: var(--radius-small); }
.placeable .ws-field { cursor: pointer; touch-action: pan-y; }
.dragging .ws-field { cursor: grabbing; }
.ws-cells { display: grid; grid-template-columns: repeat(24, minmax(0, 1fr)); grid-auto-rows: var(--row); height: 100%; transition: opacity 150ms ease-out; }
.weekless .ws-cells { opacity: 0.45; }
.ws-cells i { position: relative; border: 1px solid transparent; border-radius: 4px; background: var(--panel-2) padding-box; }
.ws-cells i::before { content: ""; position: absolute; inset: 0; border-radius: 3px; background: var(--ink); opacity: var(--load); transition: opacity 250ms ease-out; }
.plan .ws-cells i::before { opacity: calc(var(--load) * 0.62); }
.ws-cells i::after { content: ""; position: absolute; inset: 0; border-radius: 3px; background: var(--accent-2); opacity: 0; pointer-events: none; }
.ws-cells i.crit { outline: 2px solid var(--danger); outline-offset: -1px; }
.plan .ws-cells i.crit { outline-width: 1.5px; }
.ws-cells i.here { box-shadow: 0 0 0 1.5px var(--text); z-index: 1; }

/* fires several times a day: a bar in each hour, from the first minute to the last */
.ws-cells b {
  position: absolute; top: 5px; bottom: 5px; left: 0; right: 0; margin-right: -4px; border-radius: 2px; background: var(--accent);
  opacity: 0; transform: scaleY(0.6); transition: opacity 120ms ease-out, transform 150ms var(--ease-out);
}
.ws-cells i.fires b { opacity: 1; transform: none; }

/* once a day: one column, moved as one thing */
.ws-col {
  position: absolute; inset: 0 auto 0 0; width: 5px; margin-left: 1px; border-radius: 3px; outline: none;
  transform: translateX(calc(var(--at) * 100cqw)); transition: transform var(--move), opacity 120ms ease-out;
}
.ws-col::before { content: ""; position: absolute; inset: -5px 2px 0; width: 1px; background: var(--accent); opacity: 0.45; transition: opacity 150ms ease-out; }
.ws-col::after { content: ""; position: absolute; inset: 0 -7px; cursor: grab; }
.dragging .ws-col::after { cursor: grabbing; }
.ws-col.off { opacity: 0; pointer-events: none; }
.ws-mark {
  position: absolute; left: 0; top: calc(var(--d) * var(--row) + 2px); width: 5px; height: calc(var(--row) - 4px); border-radius: 2.5px;
  background: var(--accent); box-shadow: 0 0 0 1.5px var(--panel);
  opacity: 0; transform: scale(0.6); transition: opacity 120ms ease-out, transform 150ms var(--ease-out);
}
.ws-mark.on { opacity: 1; transform: none; }
.ws-mark.warn { background: var(--warning); }
@media (hover: hover) and (pointer: fine) { .ws-col:hover .ws-mark.on { transform: scaleX(1.3); } }
.held .ws-col .ws-mark.on { transform: scale(1.4, 1.1); }
.held .ws-col::before { opacity: 0.9; }
.ws-col:focus-visible { box-shadow: 0 0 0 2px var(--panel), 0 0 0 4px var(--accent); }

/* what it says goes along with it, and stops at the edges */
.ws-say {
  position: absolute; left: 0; top: -27px; margin: 0; height: 22px; max-width: 100cqw; display: inline-flex; align-items: center; gap: 6px; padding: 0 8px;
  white-space: nowrap; font-size: 11.5px; color: var(--muted); cursor: grab;
  background: var(--panel-2); border: 1px solid var(--border); border-radius: var(--radius-small);
  transform: translateX(clamp(0px, calc(var(--at) * 100cqw + 3px - 50%), calc(100cqw - 100%)));
  transition: transform var(--move), opacity 120ms ease-out, border-color 150ms ease-out;
}
.ws-say b { color: var(--text); font-variant-numeric: tabular-nums; }
.ws-say span { overflow: hidden; text-overflow: ellipsis; }
.ws-say.off { opacity: 0; pointer-events: none; }
.dragging .ws-say { cursor: grabbing; border-color: var(--accent); }
.ws-say.warn { border-color: var(--warning); }
.ws-say.warn svg { color: var(--warning); flex: none; }
.ws-note { position: absolute; left: 0; top: -24px; margin: 0; font-size: 11.5px; line-height: 18px; color: var(--muted); pointer-events: none; transition: opacity 120ms ease-out; }
.ws-note.off { opacity: 0; }

.ws-ghost {
  position: absolute; top: 0; bottom: 0; left: 0; width: 5px; margin-left: 1px; border-radius: 3px; pointer-events: none;
  background: var(--accent); opacity: 0.28; transform: translateX(calc(var(--ghost) * 100cqw));
}

.ws-tip {
  position: absolute; left: 0; top: 0; z-index: 2; margin: 0; padding: 4px 8px; pointer-events: none; white-space: nowrap; font-size: 11.5px; color: var(--muted);
  background: var(--panel); border: 1px solid var(--border); border-radius: var(--radius-small); box-shadow: var(--shadow-2);
  --y: calc((var(--d) + 1) * var(--row) + 5px);
  transform: translate(clamp(0px, calc(var(--x) * 100cqw - 50%), calc(100cqw - 100%)), var(--y));
}
.ws-tip.above { --y: calc(var(--d) * var(--row) - 5px - 100%); }
.ws-tip b { color: var(--text); font-variant-numeric: tabular-nums; margin-right: 2px; }
.ws-peak { color: var(--danger-text); margin-left: 6px; }

.ws-hours { grid-column: 2; display: grid; grid-template-columns: repeat(24, minmax(0, 1fr)); font-size: 10px; line-height: 16px; color: var(--muted); font-variant-numeric: tabular-nums; }
.ws-hours span { text-align: center; }
.plan .ws-hours span { text-align: left; }
.plan .ws-hours span:not(.third) { visibility: hidden; }
@media (max-width: 760px) { .ws-hours span:not(.third) { visibility: hidden; } }

/* the hand has it: it is where the hand is */
.dragging .ws-col, .dragging .ws-say { transition: opacity 120ms ease-out; }
/* it was not there: it comes in its own place */
.fresh .ws-col, .fresh .ws-say { transition-property: opacity; }
/* a key, or what the page does by itself */
.ws.still :is(.ws-col, .ws-say, .ws-note, .ws-mark, .ws-cells, .ws-cells b, .ws-day) { transition: none; }
@media (prefers-reduced-motion: reduce) {
  .ws :is(.ws-col, .ws-say, .ws-note, .ws-day) { transition: opacity 120ms ease-out; }
  .ws :is(.ws-mark, .ws-cells b) { transform: none !important; transition: opacity 120ms ease-out; }
}
@media (pointer: coarse) { .ws.plan { --row: 26px; } }
@media (forced-colors: active) {
  .ws-cells i::before, .ws-cells b, .ws-mark { forced-color-adjust: none; }
}
</style>
