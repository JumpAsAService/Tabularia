<script setup lang="ts">
// The runs started from this tab, in the bar of whatever page one is on: a ring while they work,
// with the time gone by (or how many they are), then a tick or a cross. Pressed, it lists them with
// what each leads to. There only when there is something to say; how a run ended is announced once,
// by its page or by a toast (components/ui/RunsHost.vue), so nothing is announced here.
// With `assistant` it stands for the Assistant at work too (components/agent/AgentPill.vue): alone,
// that is its own ring; with runs in flight it is a dot on this one, and a line of the list.
import { computed, createTextVNode, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowRight, Sparkles } from 'lucide-vue-next'
import AgentPill from '~/components/agent/AgentPill.vue'
import RunRing from '~/components/ui/RunRing.vue'
import { chatWork } from '~/composables/chatSession'
import { useChatSession } from '~/composables/useChatSession'
import { knownError } from '~/composables/knownErrors'
import { motionPress } from '~/composables/lastPress'
import { flyToRing, takeIn } from '~/composables/runFlight'
import { flyingRuns, leadThere, liveRuns, partDone, ringTime, runLeads, runsInFlight, tookText, type FlyingRun } from '~/composables/runsInFlight'
import { usePopover } from '~/composables/usePopover'
import { progressText } from '~/composables/useRunProgress'

const props = withDefaults(defineProps<{ assistant?: boolean }>(), { assistant: false })
const { t, locale } = useI18n()
const fmt = useFormat()
const { toasts, dismiss } = useToast()

const root = ref<HTMLElement | null>(null)
const btn = ref<HTMLButtonElement | null>(null)
const tray = ref<HTMLElement | null>(null)

// ── what the ring says ──
const latest = computed(() => [...flyingRuns].reverse())
const ended = computed(() => latest.value.filter((r) => r.state !== 'live'))
/** With others still at work, a run that ends has the ring for a moment. */
const flash = ref<FlyingRun['state'] | null>(null)
let flashing: ReturnType<typeof setTimeout> | undefined
watch(() => ended.value.map((r) => r.key), (now, was) => {
  const fresh = ended.value.find((r) => now.includes(r.key) && !was.includes(r.key))
  if (!fresh) return
  flash.value = fresh.state
  clearTimeout(flashing)
  flashing = setTimeout(() => { flash.value = null }, 1600)
})
const state = computed(() => {
  if (flash.value) return flash.value
  if (liveRuns.value.length) return liveRuns.value.every((r) => r.lost) ? 'lost' : 'live'
  return ended.value.some((r) => r.state === 'failed') ? 'failed' : 'done'
})
const only = computed(() => (liveRuns.value.length === 1 ? liveRuns.value[0]! : null))
const now = ref(0)
const inside = computed(() => (state.value === 'lost' ? '?' : only.value ? ringTime(now.value - only.value.asked) : String(liveRuns.value.length)))
const Inside = () => createTextVNode(inside.value) // changed where it is, every second: see NodeSeconds.vue
const nameOf = (r: FlyingRun) => r.name || (r.runId === null ? t(`runsLive.kind_${r.kind}`) : `${t(`runsLive.kind_${r.kind}`)} #${r.runId}`)
const title = computed(() => {
  if (only.value?.lost) return t('runsLive.lost')
  if (only.value) return t('runsLive.one', { name: nameOf(only.value) })
  if (liveRuns.value.length) return t('runsLive.many', { n: liveRuns.value.length }, liveRuns.value.length)
  const last = ended.value.find((r) => r.state === state.value)
  return last ? t(`runsLive.${last.state}`, { name: nameOf(last) }) : ''
})

let clock: ReturnType<typeof setInterval> | undefined
const count = () => { now.value = Date.now() }
/** Only while there is a time to show and someone to see it. */
function wind() {
  clearInterval(clock)
  count()
  if (liveRuns.value.length && !document.hidden) clock = setInterval(count, 500)
}
const ready = ref(false) // the first drawing is the server's, which knows of no run
onMounted(() => {
  ready.value = true
  watch(() => liveRuns.value.length > 0, wind, { immediate: true })
  document.addEventListener('visibilitychange', wind)
})

// ── the spark from the button that was pressed ──
watch(() => flyingRuns.at(-1)?.key ?? 0, async (key, before) => {
  count()
  if (key <= before || !btn.value && !ready.value) return
  const from = motionPress()
  if (!from || flyingRuns.at(-1)?.state !== 'live') return
  const at = { x: from.x, y: from.y }
  await nextTick()
  const ring = btn.value?.querySelector('.rr')
  if (!ring) return
  await flyToRing(at, ring)
  if (ring.isConnected) takeIn(ring)
})

// ── the Assistant ──
const chat = useChatSession()
const route = useRoute()
const agent = computed(() => (props.assistant && route.path !== '/chat' ? chatWork(chat.state.value) : null))

// ── the list ──
const open = ref(false)
const byKey = ref(false)
const shown = computed(() => ready.value && flyingRuns.length > 0)
function toggle(e: MouseEvent) {
  if (!open.value) byKey.value = e.detail === 0
  open.value = !open.value
}
let shut = false // not by the ring itself: if the focus is then on the ring, it was Esc that closed the list
usePopover(open, tray, () => { shut = true; open.value = false }, { opener: () => btn.value })
watch(shown, (on) => { if (!on) open.value = false })
// It hangs from the ring, whose place depends on the bar's room, and never leaves the window
const place = ref<Record<string, string>>()
function hang() {
  const at = root.value?.getBoundingClientRect(), width = tray.value?.offsetWidth
  if (!at || !width) return
  const right = Math.max(12 + width, Math.min(at.right + 8, window.innerWidth - 12))
  place.value = { right: `${at.right - right}px`, transformOrigin: `${width - right + at.left + at.width / 2}px top` }
}
watch(open, (on) => {
  if (on) hang()
  window[on ? 'addEventListener' : 'removeEventListener']('resize', hang)
}, { flush: 'post' })
// what has ended does not go while it is being read, nor from under the keyboard
const within = ref(false) // the keyboard's focus: a press leaves one too, and reads nothing
function enters(e: FocusEvent) {
  // after an Esc in a list the pointer had opened, Firefox does not count the focus as the keyboard's
  within.value = shut || (e.target as HTMLElement).matches(':focus-visible')
}
watch(() => open.value || within.value, (on) => runsInFlight.hold(on))
// what has ended was looked at: it goes, once the list is closed and the keyboard is elsewhere
let clearing: ReturnType<typeof setTimeout> | undefined
watch(open, (on) => {
  clearTimeout(clearing)
  if (on) { shut = false; return }
  clearing = setTimeout(() => {
    shut = false
    if (!open.value && document.activeElement !== btn.value) runsInFlight.clearEnded()
  }, 200)
})
let looked = false
watch(open, (on) => { if (on) looked = true })
function left() {
  if (!open.value && looked) { looked = false; runsInFlight.clearEnded() }
}
onBeforeUnmount(() => {
  clearInterval(clock)
  clearTimeout(flashing)
  clearTimeout(clearing)
  document.removeEventListener('visibilitychange', wind)
  window.removeEventListener('resize', hang)
  if (open.value || within.value) runsInFlight.hold(false)
})

function go(run: FlyingRun) {
  leadThere(run)
  open.value = false
  const told = toasts.value.find((x) => x.key === `run ${run.runId}`)
  if (told) dismiss(told.id) // it leads to the same place
}
/** «in corso · 4s»: the same seconds as the ring's. */
const going = (r: FlyingRun) => r.progress && progressText(t, locale.value, { ...r.progress, seconds: Math.max(0, Math.floor((now.value - r.asked) / 1000)) })
const story = (r: FlyingRun) => {
  if (r.state === 'failed') return knownError(r.error, t) || t('flowEditor.unknownError')
  const time = r.seconds === null ? '' : tookText(r.seconds, locale.value)
  return [r.rows === null ? '' : t('runsLive.rows', { n: fmt.count(r.rows) }, r.rows), time].filter(Boolean).join(' · ') || t('runsLive.over')
}
</script>

<template>
  <div ref="root" class="runbeacon" :class="{ busy: shown, opened: open }" @focusin="enters" @focusout="within = false">
    <AgentPill v-if="assistant" />
    <Transition name="rb" :duration="{ enter: 220, leave: 140 }">
      <button
        v-if="shown"
        ref="btn"
        type="button"
        class="rb-pill"
        :class="{ on: open }"
        :title="title"
        :aria-label="`${title}. ${t('runsLive.show')}`"
        aria-haspopup="dialog"
        :aria-expanded="open"
        @click="toggle"
        @blur="left"
      >
        <RunRing :state="state" :part="only ? partDone(only.progress) : null"><span :class="{ small: inside.length > 2 }"><Inside /></span></RunRing>
        <span v-if="agent" class="rb-agent" :class="agent.kind" aria-hidden="true" />
      </button>
    </Transition>
    <Transition name="pop" :css="!byKey">
      <div v-if="open" ref="tray" class="rb-tray" :style="place" role="dialog" :aria-label="t('runsLive.title')">
        <div class="rb-head">
          <span class="rb-title">{{ t('runsLive.title') }}</span>
          <NuxtLink to="/runs" class="rb-all" @click="open = false">{{ t('runsLive.all') }}</NuxtLink>
        </div>
        <ul class="rb-list">
          <li v-if="agent">
            <NuxtLink to="/chat" class="rb-row" @click="open = false">
              <span class="rb-spark" :class="agent.kind"><Sparkles :size="15" aria-hidden="true" /></span>
              <span class="rb-text"><span class="rb-name">{{ t('chatLive.assistant') }}</span><span class="rb-line">{{ t(`chatLive.${agent.kind}`) }}</span></span>
            </NuxtLink>
          </li>
          <li v-for="r in latest" :key="r.key">
            <NuxtLink :to="runLeads(r).to" class="rb-row" :class="r.state" @click="go(r)">
              <RunRing :state="r.lost && r.state === 'live' ? 'lost' : r.state" :part="partDone(r.progress)" :size="22" />
              <span class="rb-text">
                <span class="rb-name">{{ nameOf(r) }}</span>
                <span class="rb-line" :title="r.state === 'failed' ? story(r) : undefined">
                  <template v-if="r.state !== 'live'">{{ story(r) }}</template>
                  <template v-else-if="r.lost">{{ t('runsLive.lost') }}</template>
                  <template v-else-if="r.progress"><span aria-hidden="true">{{ going(r) }}</span><span class="sr-only">{{ t('runsLive.running') }}</span></template>
                  <template v-else>{{ t('runsLive.starting') }}</template>
                </span>
              </span>
              <span class="rb-go">{{ t(runLeads(r).words) }}<ArrowRight :size="12" aria-hidden="true" /></span>
            </NuxtLink>
          </li>
        </ul>
      </div>
    </Transition>
  </div>
</template>

<style scoped>
.runbeacon { position: relative; display: flex; flex: none; }
.runbeacon:not(.busy):not(:has(.pill)) { position: absolute; } /* nothing to say: no place in the bar */
/* one ring only: the Assistant's gives way, and what it says when it ends hangs from this one */
.busy :deep(.agentpill) { position: absolute; top: 0; right: 0; height: 100%; }
.busy :deep(.agentpill .pill), .opened :deep(.agentpill .bubble) { display: none; }
.rb-pill {
  position: relative; display: grid; place-items: center; width: 30px; height: 30px; min-height: 0; padding: 0;
  border: 0; border-radius: 999px; background: var(--panel-2); box-shadow: none;
}
.rb-pill:hover, .rb-pill.on { background: var(--bg-soft); box-shadow: none; }
.small { font-size: 9px; }
.rb-agent { position: absolute; top: -1px; right: -1px; width: 9px; height: 9px; border: 2px solid var(--bg); border-radius: 50%; background: var(--accent-hi); }
.rb-agent.ready { background: var(--accent-2); }
.rb-agent.waiting { background: var(--warning); }
.rb-agent.failed { background: var(--danger); }
/* where the bar is a block of colour the ring is in its ink, as its other buttons are */
:root[data-finish="brutal"] .topbar .rb-pill :deep(:is(.rr, .rr-in)) { color: inherit; }
:root[data-finish="brutal"] .topbar .rb-pill :deep(.rr-track) { stroke: currentColor; opacity: 0.3; }

.rb-tray {
  position: absolute; top: calc(100% + 9px); right: -8px; z-index: 210; width: min(380px, calc(100vw - 24px)); padding: 6px;
  background: var(--panel); border: 1px solid var(--border); border-radius: var(--radius); box-shadow: var(--shadow-2); color: var(--text);
}
.rb-head { display: flex; align-items: baseline; justify-content: space-between; padding: 5px 8px 7px; }
.rb-title { font-size: 12px; font-weight: 600; color: var(--muted); }
.rb-all { font-size: 12px; color: var(--accent-hi); text-decoration: none; }
.rb-all:hover { text-decoration: underline; }
.rb-list { display: flex; flex-direction: column; gap: 1px; max-height: min(420px, 60vh); margin: 0; padding: 0; overflow-y: auto; list-style: none; }
.rb-row {
  display: grid; grid-template-columns: 22px minmax(0, 1fr) auto; align-items: center; gap: 10px; padding: 8px;
  border-radius: var(--radius-small); color: inherit; text-decoration: none;
}
.rb-row:hover, .rb-row:focus-visible { background: var(--panel-2); }
.rb-text { display: flex; flex-direction: column; gap: 1px; min-width: 0; }
.rb-name, .rb-line { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.rb-name { font-size: 13px; font-weight: 500; }
.rb-line { font-size: 12px; color: var(--muted); font-variant-numeric: tabular-nums; }
.rb-row.failed .rb-line { color: var(--danger-text); }
.rb-go { display: inline-flex; align-items: center; gap: 4px; font-size: 12px; font-weight: 500; color: var(--accent-hi); white-space: nowrap; }
.rb-row.live .rb-go { color: var(--muted); }
.rb-spark { display: grid; place-items: center; width: 22px; height: 22px; color: var(--accent-hi); }
.rb-spark.ready { color: var(--accent-2); }
.rb-spark.waiting { color: var(--warning); }
.rb-spark.failed { color: var(--danger); }

.rb-enter-active { transition: opacity 220ms var(--ease-out), transform 220ms var(--ease-out); }
.rb-leave-active { transition: opacity 140ms ease-out, transform 140ms ease-out; pointer-events: none; }
.rb-enter-from, .rb-leave-to { opacity: 0; transform: scale(0.9); }
@media (hover: hover) and (pointer: fine) and (prefers-reduced-motion: no-preference) {
  .rb-go svg { transition: transform var(--dur-hover) var(--ease-out); }
  .rb-row:hover .rb-go svg { transform: translateX(2px); }
}
@media (prefers-reduced-motion: reduce) { .rb-enter-from, .rb-leave-to { transform: none; } }
</style>
