<script setup lang="ts">
// Under the kind of a join and under a write mode: a few rows that do what the choice does, once,
// when it is chosen, and then stay on its result (composables/choiceFigure.ts says which rows).
// It never plays by itself: not when the panel opens, nor when Undo or another node changes the
// choice. The small button plays it again. From the keyboard it is on the result at once.
//
// Transitions and not keyframes: another choice half way starts from where the rows are.
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { ChevronDown, RotateCcw } from 'lucide-vue-next'
import { useI18n } from 'vue-i18n'
import ExpandBody from '~/components/ui/ExpandBody.vue'
import { byHand } from '~/composables/lastPress'
import { JOIN_HOWS } from '~/composables/useFlowModel'
import {
  FIGURE_COMING, FIGURE_LEFT, FIGURE_RIGHT, FIGURE_TABLE,
  figureJoin, figureSum, figureWrite, joinCount, joinLines, writeCount, writeRemoves,
} from '~/composables/choiceFigure'

const props = defineProps<{
  kind: 'join' | 'write'
  choice: unknown
  /** how many times the person has chosen: the choice that comes with a new one is theirs */
  picks: number
}>()
const { t } = useI18n()

const how = computed(() => figureJoin(props.choice))
const mode = computed(() => figureWrite(props.choice))
const crossed = computed(() => how.value === 'cross')
// a cross join leaves the other drawing as it was: it only fades
const lines = ref(joinLines('inner'))
watch(how, (now) => { if (now !== 'cross') lines.value = joinLines(now) }, { immediate: true })
const removed = computed(() => writeRemoves(mode.value))
const says = computed(() => t(props.kind === 'join' ? `choiceFigure.join.${how.value}` : `choiceFigure.write.${mode.value}`))
const sayings = computed(() => (props.kind === 'join' ? JOIN_HOWS : ['append', 'replace', 'delete_insert']).map((c) => t(`choiceFigure.${props.kind}.${c}`)))

/** `before`: the two tables as they are; `after`: what the choice makes of them. */
const phase = ref<'before' | 'after'>('after')
const atRest = ref(true)
/** The outcome in figures: the last one goes out as it was, and the new one comes with its rows. */
const total = ref({ sum: '', rows: 0 })
function settle() {
  phase.value = 'after'
  total.value = { sum: figureSum(props.kind, props.choice), rows: props.kind === 'join' ? joinCount(how.value) : writeCount(mode.value) }
}
settle()
let timer: ReturnType<typeof setTimeout> | undefined
/** The rows go back to their places, are seen there, and the choice is carried out. */
function play(rest: number) {
  clearTimeout(timer)
  atRest.value = false
  phase.value = 'before'
  timer = setTimeout(settle, rest)
}
let seen = props.picks
watch(() => props.choice, () => {
  const theirs = props.picks !== seen
  seen = props.picks
  // the list it was chosen from is over the figure while it closes: the rest counts from after it
  if (theirs && byHand()) return play(340)
  clearTimeout(timer)
  atRest.value = true
  settle()
})
// asked for: it plays whatever the button was pressed with; with reduced motion nothing travels,
// and the time is for reading the rows as they were
const again = () => play(window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 1100 : 380)
onBeforeUnmount(() => clearTimeout(timer))

const FOLDED = 'tabularia.choiceFigure'
const open = ref(true)
try { open.value = localStorage.getItem(FOLDED) !== 'folded' } catch { /* no storage: it is open */ }
function fold() {
  open.value = !open.value
  atRest.value = true
  try { localStorage.setItem(FOLDED, open.value ? 'open' : 'folded') } catch { /* not remembered */ }
}
</script>

<template>
  <div class="cf">
    <div class="cf-head">
      <button type="button" class="cf-fold" :aria-expanded="open" @click="fold">
        <ChevronDown :size="13" class="cf-chev" :class="{ shut: !open }" aria-hidden="true" /> {{ $t('choiceFigure.title') }}
      </button>
      <button v-if="open" type="button" class="cf-again" :title="$t('choiceFigure.again')" :aria-label="$t('choiceFigure.again')" @click="again"><RotateCcw :size="12" /></button>
    </div>
    <ExpandBody>
      <div v-if="open" class="cf-body">
        <div class="cf-stage" aria-hidden="true" :data-phase="phase" :data-still="atRest ? '' : undefined">
          <div v-if="kind === 'join'" class="cf-draw">
            <div class="cf-layer" :class="{ off: crossed }">
              <span class="cf-name l">{{ $t('choiceFigure.left') }}</span>
              <span class="cf-name r">{{ $t('choiceFigure.right') }}</span>
              <template v-for="(line, i) in lines" :key="line.key">
                <!-- the key is in the middle, where the two halves meet: it is one cell once they do -->
                <span v-if="line.right" class="cf-half r" :class="{ out: !line.right.kept }" :style="{ '--line': i }"><b>{{ line.key }}</b><i>{{ line.right.text }}</i></span>
                <span v-if="line.left" class="cf-half l" :class="{ out: !line.left.kept }" :style="{ '--line': i }"><i>{{ line.left.text }}</i><b>{{ line.key }}</b></span>
                <span v-if="!line.left || !line.right" class="cf-empty" :class="[line.left ? 'r' : 'l', { on: line.empty }]" :style="{ '--line': i }" />
              </template>
            </div>
            <div class="cf-layer cross" :class="{ off: !crossed }">
              <template v-for="(l, i) in FIGURE_LEFT" :key="l.key">
                <span v-for="(r, j) in FIGURE_RIGHT" :key="r.key" class="cf-pair" :style="{ '--line': i, '--col': j }"><i class="l">{{ l.text }}</i><i class="r">{{ r.text }}</i></span>
              </template>
            </div>
          </div>
          <div v-else class="cf-draw write" :class="{ takes: removed.length }">
            <span class="cf-name t">{{ $t('choiceFigure.there') }}</span>
            <span class="cf-name c">{{ $t('choiceFigure.coming') }}</span>
            <span v-for="(r, i) in FIGURE_TABLE" :key="r.key" class="cf-row t" :class="{ out: removed.includes(r.key), keyed: mode === 'delete_insert' }" :style="{ '--line': i }"><b :class="{ hit: mode === 'delete_insert' && removed.includes(r.key) }">{{ r.key }}</b><i>{{ r.text }}</i><i class="n">{{ r.n }}</i></span>
            <template v-for="(r, i) in FIGURE_COMING" :key="r.key">
              <span class="cf-slot" :style="{ '--line': FIGURE_TABLE.length + i }" />
              <span class="cf-row c" :style="{ '--line': FIGURE_TABLE.length + i }"><b :class="{ hit: mode === 'delete_insert' && removed.includes(r.key) }">{{ r.key }}</b><i>{{ r.text }}</i><i class="n">{{ r.n }}</i></span>
            </template>
          </div>
          <div class="cf-count"><small>{{ total.sum }}</small><strong>{{ total.rows }}</strong><span>{{ $t('choiceFigure.rows', total.rows) }}</span></div>
        </div>
      </div>
    </ExpandBody>
    <!-- the longest of the sentences keeps the room, at any width: no choice moves what is below -->
    <div class="cf-says">
      <p v-for="s in sayings" :key="s" class="cf-room" aria-hidden="true">{{ s }}</p>
      <p aria-live="polite">{{ says }}</p>
    </div>
  </div>
</template>

<style scoped>
.cf { display: flex; flex-direction: column; gap: 4px; }
.cf-head { display: flex; align-items: center; justify-content: space-between; min-height: 24px; }
.cf-fold, .cf-again { display: inline-flex; align-items: center; gap: 4px; padding: 3px 6px; margin-left: -6px; border: 0; background: none; box-shadow: none; color: var(--muted); font-size: 12px; cursor: pointer; }
.cf-fold::before, .cf-again::before { display: none; }
.cf-again { margin: 0 -4px 0 0; min-width: 24px; min-height: 24px; justify-content: center; }
.cf-fold:hover, .cf-again:hover { color: var(--text); }
.cf-chev { transition: rotate var(--dur-2) var(--ease-out); }
.cf-chev.shut { rotate: -90deg; }
.cf-says { display: grid; font-size: 12px; line-height: 1.45; color: var(--muted); }
.cf-says p { grid-area: 1 / 1; min-width: 0; margin: 0; }
.cf-room { visibility: hidden; }

.cf-stage {
  display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 4px 10px;
  padding: 8px 12px 10px; border: 1px solid var(--border-soft); border-radius: var(--radius-control); background: var(--bg-soft);
  /* the way of a row, seen: --ease-out is there at the second frame */
  --cf-go: cubic-bezier(0.2, 0, 0, 1);
}
.cf-draw { position: relative; flex: none; width: 204px; height: 98px; font-size: 11px; line-height: 1; }
.cf-draw.write { width: 210px; height: 106px; }
.cf-layer { position: absolute; inset: 0; transition: opacity 0.14s ease-out; }
.cf-layer.off { opacity: 0; }

/* a row, or half of one: cells side by side */
.cf-half, .cf-pair, .cf-row, .cf-empty, .cf-slot { position: absolute; top: calc(15px + var(--line) * 21px); display: flex; height: 18px; }
.write .cf-row, .write .cf-slot { top: calc(15px + var(--line) * 18.5px); height: 16.5px; }
.cf-draw i, .cf-draw b { display: grid; place-items: center; font-style: normal; font-weight: 500; border: 1px solid transparent; color: var(--text); font-variant-numeric: tabular-nums; }
.cf-draw b { width: 24px; font-weight: 650; background: var(--panel-2); border-color: var(--border); border-radius: 3px; }
.cf-half i { width: 62px; }
.cf-draw .l i, .cf-draw i.l { background: color-mix(in srgb, var(--accent) 20%, var(--bg-soft)); border-color: color-mix(in srgb, var(--accent) 45%, transparent); }
.cf-draw .r i, .cf-draw i.r { background: color-mix(in srgb, var(--accent-2) 20%, var(--bg-soft)); border-color: color-mix(in srgb, var(--accent-2) 45%, transparent); }
.cf-half.l i, .cf-pair .l { border-radius: 4px 0 0 4px; border-right: 0; }
.cf-half.r i, .cf-pair .r { border-radius: 0 4px 4px 0; border-left: 0; }
.cf-name { position: absolute; top: 0; font-size: 10px; color: var(--muted); white-space: nowrap; transition: translate 0.26s var(--cf-go), opacity 0.14s ease-out; }

/* ── the join: the halves meet on the key ── */
.cf-half, .cf-pair, .cf-row { transition: translate 0.26s var(--cf-go), opacity 0.16s ease-out, scale 0.16s ease-out; }
.cf-half.l { left: 27px; }
.cf-half.r { left: 89px; }
.cf-name.l { left: 29px; }
.cf-name.r { left: 115px; }
.cf-half.l.out, [data-phase="before"] .cf-half.l, [data-phase="before"] .cf-name.l { translate: -27px 0; }
.cf-half.r.out, [data-phase="before"] .cf-half.r, [data-phase="before"] .cf-name.r { translate: 27px 0; }
[data-phase="after"] .cf-half.out { opacity: 0.16; scale: 0.96; }
.cf-empty { width: 62px; border: 1px dashed var(--control-border); border-radius: 4px; opacity: 0; transition: opacity 0.14s ease-out; }
.cf-empty.l { left: 27px; }
.cf-empty.r { left: 113px; }
[data-phase="after"] .cf-empty.on { opacity: 0.7; transition-delay: 0.16s; }

/* ── the cross join: every row of the left opens into three ── */
.cf-pair { left: calc(var(--col) * 70px); transition-delay: calc(var(--col) * 30ms); }
/* the city takes a little more than the name */
.cf-pair .l { width: 29px; }
.cf-pair .r { width: 36px; }
.cf-pair i { transition: opacity 0.16s ease-out 0.12s; }
[data-phase="before"] .cf-pair { translate: calc(var(--col) * -70px) 0; transition-delay: 0s; }
[data-phase="before"] .cf-pair .r { opacity: 0; transition-delay: 0s; }

/* ── the write: what goes out first, then all that arrives comes in ── */
.cf-draw.write { --wait: 0s; }
.cf-draw.write.takes { --wait: 0.2s; }
.cf-row b { width: 22px; border-radius: 4px 0 0 4px; }
.cf-row i { width: 38px; background: var(--panel-2); border-color: var(--border); border-left: 0; }
.cf-row i.n { width: 36px; border-radius: 0 4px 4px 0; }
.cf-row.t { left: 0; }
.cf-row.c { left: 0; transition-delay: var(--wait); }
.cf-row.c i, .cf-row.c b { background: color-mix(in srgb, var(--accent) 20%, var(--bg-soft)); border-color: color-mix(in srgb, var(--accent) 45%, transparent); }
.cf-row b.hit { color: var(--on-accent); background: var(--accent); border-color: var(--accent); }
.cf-name.t { left: 0; }
.cf-name.c, .cf-slot { left: 112px; }
.cf-slot { width: 96px; box-sizing: border-box; border: 1px dashed var(--border); border-radius: 4px; }
[data-phase="before"] .cf-row.c { translate: 112px 0; transition-delay: 0s; }
/* what goes out is what one must read: its ground goes and a line is drawn across it, the words stay */
[data-phase="after"] .cf-row.out { scale: 0.97; }
.cf-row.t i, .cf-row.t b { transition: color 0.16s ease-out, background-color 0.16s ease-out, border-color 0.16s ease-out; }
[data-phase="after"] .cf-row.out :is(i, b:not(.hit)) { color: var(--danger-text); background-color: transparent; border-color: color-mix(in srgb, var(--danger) 30%, transparent); }
.cf-row.t::after { content: ''; position: absolute; inset: calc(50% - 0.5px) 4px auto; height: 1px; background: color-mix(in srgb, var(--danger-text) 80%, transparent); transform-origin: 0 50%; scale: 0 1; transition: scale 0.18s var(--cf-go); }
/* the key it goes for stays whole: it is the same as the one that arrives */
.cf-row.keyed::after { left: 26px; }
[data-phase="after"] .cf-row.out::after { scale: 1; }

.cf-count { flex: 1; display: flex; flex-direction: column; align-items: center; min-width: 54px; color: var(--muted); font-size: 11px; line-height: 1.25; transition: opacity 0.16s ease-out 0.24s; }
.cf-count small { font-size: 11px; font-variant-numeric: tabular-nums; white-space: nowrap; }
.cf-count strong { font-size: 20px; line-height: 1.15; color: var(--text); font-variant-numeric: tabular-nums; }
[data-phase="before"] .cf-count { opacity: 0; transition: opacity 0.1s ease-out; }

/* back to the start quickly: it is the way there that says something */
[data-phase="before"] :is(.cf-half, .cf-pair, .cf-row, .cf-name) { transition-duration: 0.15s; }
[data-still], [data-still] *, [data-still] *::after { transition: none !important; }
@media (prefers-reduced-motion: reduce) {
  .cf-stage *, .cf-stage *::after, .cf-chev { transition-property: opacity !important; transition-delay: 0s !important; }
}
</style>
