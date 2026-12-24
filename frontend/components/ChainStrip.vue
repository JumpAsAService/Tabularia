<script setup lang="ts">
// The chain of the step on screen, over its table: from the source to the flow's end, one step after
// the other. Pressed, or gone along with the finger down, the table and the node on the canvas follow
// a step at a time; a dot fills when that step's rows are here already. At a fork a sign goes over to
// the other road. The roads are composables/chainStrip.ts's.
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch, type Component } from 'vue'
import { useI18n } from 'vue-i18n'
import type { VueFlowStore } from '@vue-flow/core'
import { BrainCircuit, Container, FileCode2, FileText, GitFork, HardDriveDownload, Repeat, Sigma, Sparkles } from 'lucide-vue-next'
import { chainAlong, nameCap, stepUnder, type StripStep } from '~/composables/chainStrip'
import type { ChainEdge } from '~/composables/flowChain'
import { opMeta } from '~/composables/useOpIcons'

const props = defineProps<{
  flow: VueFlowStore
  at: string | null
  name: (id: string) => string
  /** its rows are in the page: going there asks nothing */
  ready: (id: string) => boolean
}>()
/** `passing`: on the way to another one; `still`: from the keyboard, nothing moves */
const emit = defineEmits<{ (e: 'go', id: string, passing: boolean, still: boolean): void }>()
const { t } = useI18n()

const line = shallowRef<StripStep[]>([])
const shape = computed(() => JSON.stringify([
  props.flow.getNodes.value.map((n) => [n.id, n.parentNode]),
  props.flow.getEdges.value.map((e) => [e.source, e.target, e.targetHandle, e.sourceHandle]),
]))
watch([shape, () => props.at], () => {
  line.value = props.at ? chainAlong(
    props.flow.getNodes.value.map((n) => ({ id: n.id, type: n.type, position: n.position, parentNode: n.parentNode })),
    props.flow.getEdges.value as unknown as ChainEdge[], props.at, line.value.map((s) => s.id),
  ) : []
}, { immediate: true })

const KINDS: Record<string, { icon: Component; color: string }> = {
  source: { icon: FileText, color: 'var(--accent-2)' },
  output: { icon: HardDriveDownload, color: 'var(--accent)' },
  foreach: { icon: Repeat, color: '#f472b6' },
  script: { icon: FileCode2, color: '#34d399' },
  container: { icon: Container, color: '#818cf8' },
  model: { icon: BrainCircuit, color: '#2dd4bf' },
  bayes_model: { icon: Sigma, color: '#2dd4bf' },
  model_predict: { icon: Sparkles, color: '#2dd4bf' },
}
const ENDS: Record<string, string> = { database: 'outputNode.titleDatabase', s3: 'outputNode.titleS3', email: 'outputNode.titleEmail', sftp: 'sftp.outputTitle' }
const steps = computed(() => line.value.map((s) => {
  const n = props.flow.findNode(s.id)
  const full = props.name(s.id)
  const given = String(n?.data?.label ?? '').trim()
  if (n?.type === 'operation') {
    const m = opMeta(String(n.data?.opType ?? ''))
    return { ...s, icon: m.icon as Component, color: m.color, name: given || t(m.label), full }
  }
  if (n?.type === 'output') {
    const name = given || t(ENDS[String(n.data?.destType)] ?? 'outputNode.titleDatasource')
    return { ...s, ...KINDS.output!, name, full: name }
  }
  return { ...s, ...(KINDS[n?.type ?? ''] ?? KINDS.output!), name: full, full }
}))
const here = computed(() => line.value.findIndex((s) => s.id === props.at))

// ── The mark on the step on screen ──
const strip = ref<HTMLElement | null>(null)
const road = ref<HTMLElement | null>(null)
const clip = ref('')
const slides = ref(false)
const tight = ref(false) // the names do not fit, even cut: the one of the step on screen, the icons of the others
const cap = ref('')
const buttons = () => [...(road.value?.querySelectorAll<HTMLElement>('.cs-step') ?? [])]
let pressed = -Infinity
const press = () => { pressed = performance.now() }

function place() {
  const el = buttons()[here.value]
  if (!el || !road.value || !strip.value) { clip.value = ''; return }
  const r = road.value.getBoundingClientRect()
  const b = el.getBoundingClientRect()
  // it slides after a press, wherever that was; from the keyboard, or the first time, it is there
  slides.value = !!clip.value && performance.now() - pressed < 1000
  clip.value = `inset(0px ${r.right - b.right}px 0px ${b.left - r.left}px round min(7px, var(--radius)))`
  // a chain longer than the strip: the step on screen and the one beside it are seen
  const s = strip.value.getBoundingClientRect()
  if (b.left - 34 < s.left) strip.value.scrollLeft += b.left - 34 - s.left
  else if (b.right + 34 > s.right) strip.value.scrollLeft += b.right + 34 - s.right
}
async function measure() {
  if (!strip.value) return
  tight.value = false
  cap.value = ''
  await nextTick()
  if (!strip.value || !road.value) return
  const names = [...road.value.querySelectorAll('.cs-name')].map((n) => n.getBoundingClientRect().width)
  const rest = road.value.getBoundingClientRect().width - names.reduce((a, w) => a + w, 0)
  const most = nameCap(names, strip.value.clientWidth - rest)
  tight.value = !most
  cap.value = most && most < Infinity ? `${most}px` : ''
  await nextTick()
  place()
}
let room = 0
const sized = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(([e]) => {
  const now = Math.round(e!.contentRect.width)
  if (now !== room) { room = now; void measure() }
})
watch(strip, (el, was) => { if (was) sized?.unobserve(was); if (el) { room = 0; sized?.observe(el) } }, { flush: 'post' })
watch(() => steps.value.map((s) => `${s.id} ${s.name} ${s.before.length} ${s.after.length}`).join('\n'), measure, { flush: 'post' })
watch(here, place, { flush: 'post' })
onMounted(() => { window.addEventListener('pointerdown', press, true); void measure() })
onBeforeUnmount(() => {
  window.removeEventListener('pointerdown', press, true)
  sized?.disconnect()
  cancelAnimationFrame(frame)
})

// ── Along it with the finger down ──
const held = ref(false)
let on = -1
let x = 0
let frame = 0
const boxes = () => buttons().map((b) => { const { left, right } = b.getBoundingClientRect(); return [left, right] as const })
function go(i: number, passing = false, still = false) {
  const to = line.value[i]
  if (to && to.id !== props.at) emit('go', to.id, passing, still)
}
function down(ev: PointerEvent) {
  if (ev.button !== 0 || (ev.target as Element).closest('.cs-fork')) return
  road.value?.setPointerCapture(ev.pointerId)
  held.value = true
  on = stepUnder(ev.clientX, boxes())
  go(on)
}
function move(ev: PointerEvent) {
  if (!held.value) return
  x = ev.clientX
  press() // a finger that goes on for long is still a press
  frame ||= requestAnimationFrame(() => {
    frame = 0
    if (!held.value) return
    const i = stepUnder(x, boxes(), on)
    if (i === on) return
    on = i
    go(i, true)
  })
}
function up() {
  if (!held.value) return
  held.value = false
  // the arrows go on from here
  buttons()[here.value]?.focus({ preventScroll: true })
}

function keys(ev: KeyboardEvent) {
  if (ev.ctrlKey || ev.metaKey || ev.altKey || ev.shiftKey || (ev.target as Element).closest('.cs-fork')) return
  const last = line.value.length - 1
  const to = { ArrowLeft: here.value - 1, ArrowRight: here.value + 1, Home: 0, End: last }[ev.key]
  if (to === undefined) return
  ev.preventDefault()
  ev.stopPropagation()
  if (to < 0 || to > last) return
  pressed = -Infinity
  go(to, ev.repeat, true)
  nextTick(() => buttons()[here.value]?.focus({ preventScroll: true }))
}
/** Over to the other road of a fork. */
function fork(to: string, ev: MouseEvent) {
  emit('go', to, false, ev.detail === 0)
}
</script>

<template>
  <nav v-if="steps.length > 1" ref="strip" class="chain-strip" :class="{ tight, held }" :aria-label="$t('chainStrip.name')">
    <div
      ref="road" class="cs-road" :style="{ '--here': steps[here]?.color, '--cap': cap || undefined }"
      @pointerdown="down" @pointermove="move" @pointerup="up" @pointercancel="up" @lostpointercapture="up" @keydown="keys"
    >
      <span class="cs-mark" :class="{ slides }" :style="{ clipPath: clip || 'inset(0 100% 0 0)' }" aria-hidden="true" />
      <ol>
        <li v-for="(s, i) in steps" :key="s.id" :class="{ past: i <= here }">
          <button
            v-if="s.before.length" type="button" class="cs-fork in" :title="$t('chainStrip.comes', { name: name(s.before[0]!) })"
            :aria-label="$t('chainStrip.comes', { name: name(s.before[0]!) })" @click="fork(s.before[0]!, $event)"
          ><GitFork :size="13" aria-hidden="true" /></button>
          <button
            type="button" class="cs-step" :class="{ on: i === here }" :style="{ '--own': s.color }" :title="s.full"
            :aria-label="s.full" :aria-current="i === here ? 'step' : undefined" :tabindex="i === here ? 0 : -1"
            @click="$event.detail === 0 && go(i, false, true)"
          >
            <component :is="s.icon" :size="13" aria-hidden="true" />
            <span class="cs-name">{{ s.name }}</span>
            <i class="cs-dot" :class="{ ready: ready(s.id) }" aria-hidden="true" />
          </button>
          <button
            v-if="s.after.length" type="button" class="cs-fork" :title="$t('chainStrip.leaves', { name: name(s.after[0]!) })"
            :aria-label="$t('chainStrip.leaves', { name: name(s.after[0]!) })" @click="fork(s.after[0]!, $event)"
          ><GitFork :size="13" aria-hidden="true" /></button>
        </li>
      </ol>
    </div>
  </nav>
</template>

<style scoped>
.chain-strip { flex: none; min-width: 0; margin: 0 0 6px; overflow-x: auto; overflow-y: hidden; scrollbar-width: none; }
.chain-strip::-webkit-scrollbar { display: none; }
.cs-road { position: relative; width: max-content; touch-action: pan-y; user-select: none; -webkit-user-select: none; }
.held, .held * { cursor: grabbing !important; }
ol { position: relative; z-index: 1; display: flex; margin: 0; padding: 0; list-style: none; }
li { display: flex; align-items: center; }
/* the thread from step to step: lit as far as the step on screen */
li + li::before {
  content: ''; flex: none; width: 14px; height: 2px; border-radius: 1px;
  background: color-mix(in srgb, var(--muted) 38%, transparent); transition: background-color 0.18s ease-out;
}
li.past + li.past::before { background: color-mix(in srgb, var(--accent) 75%, transparent); }
.cs-mark { position: absolute; inset: 0; background: color-mix(in srgb, var(--here, var(--accent)) 24%, var(--panel-2)); }
.cs-step {
  display: inline-flex; align-items: center; gap: 6px; height: 26px; padding: 0 9px; border: 0; border-radius: 7px;
  background: none; box-shadow: none; color: var(--muted); font-size: 12px; font-weight: 500; line-height: 1; white-space: nowrap;
  transform: none; transition: color 0.18s ease-out, background-color 0.12s ease-out;
}
.cs-step svg { flex: none; color: var(--own); }
.cs-step.on { color: var(--text); }
.cs-step:hover, .cs-fork:hover { border: 0; box-shadow: none; color: var(--text); background: color-mix(in srgb, var(--text) 7%, transparent); }
.cs-step.on:hover, .held .cs-step:hover { background: none; }
.cs-step:active, .cs-fork:active { transform: none; }
.cs-step:focus-visible, .cs-fork:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
/* many steps: the long names give way first, down to a few letters; past that, the icons alone but for the step on screen (tight) */
.cs-name { overflow: hidden; max-width: var(--cap, 150px); text-overflow: ellipsis; }
/* empty: going there asks the server; full: its rows are here */
.cs-dot { position: relative; flex: none; width: 6px; height: 6px; border-radius: 50%; box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--muted) 75%, transparent); }
.cs-dot::after {
  content: ''; position: absolute; inset: 0; border-radius: 50%; background: var(--accent-2);
  opacity: 0; transform: scale(0.4); transition: opacity 0.16s ease-out, transform 0.2s var(--ease-out);
}
.cs-dot.ready::after { opacity: 1; transform: none; }
.tight .cs-step:not(.on) .cs-name { display: none; }
.tight .cs-step { gap: 4px; padding: 0 7px; }
.tight .cs-step.on { gap: 6px; }
.tight li + li::before { width: 8px; }
.cs-fork {
  flex: none; display: inline-flex; align-items: center; justify-content: center; width: 20px; height: 20px; margin: 0 1px; padding: 0;
  border: 0; border-radius: 50%; background: color-mix(in srgb, var(--text) 9%, transparent); box-shadow: none; color: var(--text);
}
/* one road into two, and two into one, the way the strip goes */
.cs-fork svg { rotate: 90deg; }
.cs-fork.in svg { rotate: -90deg; }
@media (prefers-reduced-motion: no-preference) {
  .cs-mark.slides { transition: clip-path 0.18s var(--ease-out), background-color 0.18s ease-out; }
}
@media (prefers-reduced-motion: reduce) {
  .cs-dot::after { transform: none; }
}
</style>
