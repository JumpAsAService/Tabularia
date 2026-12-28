<script setup lang="ts">
// The middle band of the semantic model designer: the question and its answer. The question is made in the wells of the shared
// SemanticQuestionPicker (also the dataset dialog's): measures and attributes are dragged from the model to «Valori», «Righe» and
// «Colonne» (a hierarchy to «Righe»), or added with their button or Enter; the answer is a table below, where a value of a
// hierarchy opens on the rows of its next level, with «Show chain» (what the engine ran) for whoever may see it.
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { CircleAlert, LoaderCircle, Play, Square, UserRound, Users } from 'lucide-vue-next'
import NodeSeconds from '~/components/nodes/NodeSeconds.vue'
import ExpandBody from '~/components/ui/ExpandBody.vue'
import DataGrid from '~/components/ui/DataGrid.vue'
import SemanticQuestionPicker from '~/components/semantic/SemanticQuestionPicker.vue'
import SmAnswerPath from '~/components/semantic/SmAnswerPath.vue'
import SmAnswerTable from '~/components/semantic/SmAnswerTable.vue'
import SmAskAs from '~/components/semantic/SmAskAs.vue'
import {
  answerWarnings, isAskable, noRowsVisible, type PanelQuestion, type SmAskAs as SmAskAsValue, type SmModel, type ValueKind,
} from '~/composables/semanticDesign'
import { BOARD_MS, slideBoard, spotsOf, type Spots } from '~/composables/boardSlide'
import { byHand } from '~/composables/lastPress'
import { rowSaid } from '~/composables/semanticTree'
import type { AnswerTree } from '~/composables/useAnswerTree'
import { NODE_WORK_SLOW_MS } from '~/composables/nodeWork'
import type { PreviewResult } from '~/composables/useApi'
import type { SemanticAnswer, SemanticAskAsFound } from '~/composables/useSemanticModels'

const props = defineProps<{
  model: SmModel
  question: PanelQuestion
  answer: SemanticAnswer | null
  /** the question that answer is of */
  answeredFor: PanelQuestion | null
  /** what is open under the rows of that answer */
  tree: AnswerTree
  /** why nothing can be opened under them now, in words */
  blocked?: string
  loading: boolean
  /** the question has changed and is about to be asked */
  due: boolean
  /** the last question was stopped: the answer, if there is one, is of the one before */
  stopped: boolean
  /** the words of a failed question */
  error: string
  /** the model was never published and this person cannot ask its draft */
  unpublished: boolean
  /** the answer reads the draft as it was saved, and the page has changes it does not have */
  behind: boolean
  canExplain: boolean
  /** which version is asked: the draft (EDIT) or the published one */
  version: 'draft' | 'published'
  /** the version asked can be chosen (EDIT, and there is a published one) */
  canAskPublished?: boolean
  keyHint: string
  kindOf: (attribute: string) => ValueKind
  /** «ask as» is offered (EDIT, and the model has row rules to try) */
  canAskAs?: boolean
  askAs?: SmAskAsValue | null
  findAskAs?: (q: string, signal: AbortSignal) => Promise<SemanticAskAsFound>
}>()
const emit = defineEmits<{
  (e: 'update:question', q: PanelQuestion): void
  (e: 'ask'): void
  (e: 'stop'): void
  (e: 'explain', on: boolean): void
  (e: 'update:version', v: 'draft' | 'published'): void
  (e: 'update:askAs', v: SmAskAsValue | null): void
}>()

const { t } = useI18n()
const set = (q: PanelQuestion) => emit('update:question', q)

// ── what is under a part that comes, goes or grows slides to its place ──
// The answer moves as one: its rows stay still under the eye.
const box = ref<HTMLElement | null>(null)
const BLOCKS = '.flt, .frow, .as, .ans'
const FADE_MS = 150
/** Reads where `items` are before the change that `of` tells, and slides them after it. */
function slideOn(of: () => unknown, items: string) {
  let before: Spots | null = null
  watch(of, () => { before = box.value && byHand() ? spotsOf(box.value, items) : null })
  watch(of, () => {
    const was = before
    before = null
    if (!was || !box.value) return
    noBar(box.value)
    slideBoard(box.value, was, null, items)
    for (const el of box.value.querySelectorAll<HTMLElement>(items)) if (el.dataset.key && !was.has(el.dataset.key)) el.animate([{ opacity: 0 }, {}], { duration: FADE_MS, easing: 'ease-out' })
  }, { flush: 'post' })
}
// a block that slides up is still low for a moment: where all fits, no scroll bar comes and goes for it
let barTimer: ReturnType<typeof setTimeout> | undefined
function noBar(el: HTMLElement) {
  if (!barTimer && el.scrollHeight > el.clientHeight) return
  clearTimeout(barTimer)
  el.style.overflow = 'hidden'
  barTimer = setTimeout(() => { barTimer = undefined; el.style.overflow = '' }, BOARD_MS + 40)
}
onBeforeUnmount(() => clearTimeout(barTimer))
slideOn(() => props.question, BLOCKS)
// «answer as…» is above the answer, in its own block
slideOn(() => !!props.answer?.as, '.ans > *')
// the table grows and shrinks with what is opened in it, and what is under it follows
slideOn(() => props.tree.openings.value, '.ans > *')

// ── asking ──
// an answer that comes at once changes no button: «Stop» is there for what takes longer, the seconds for what is slow
const STOP_AFTER_MS = 200
const canStop = ref(false)
const slow = ref(false)
const since = ref(0)
const askButton = ref<HTMLButtonElement | null>(null)
const stopButton = ref<HTMLButtonElement | null>(null)
let timers: ReturnType<typeof setTimeout>[] = []
const letGo = () => { timers.forEach(clearTimeout); timers = [] }
// the rows of a value opened are waited for as an answer is
const waiting = computed(() => props.loading || props.tree.waits.value)
watch(waiting, (on) => {
  letGo()
  canStop.value = slow.value = false
  if (!on) return
  since.value = performance.now()
  timers = [setTimeout(() => { canStop.value = true }, STOP_AFTER_MS), setTimeout(() => { slow.value = true }, NODE_WORK_SLOW_MS)]
}, { immediate: true })
onBeforeUnmount(letGo)
// the two buttons share a place: the focus goes from the one that leaves to the one that comes
watch(canStop, async (on) => {
  const [leaves, comes] = on ? [askButton, stopButton] : [stopButton, askButton]
  if (!leaves.value || document.activeElement !== leaves.value) return
  await nextTick()
  comes.value?.focus({ preventScroll: true })
})

// ── the answer ──
// All of it is read from the question ANSWERED: the table changes when an answer comes, never under the old rows.
// The data grid answers, unless there is a hierarchy to open or a header of two lines.
const needsTable = computed(() => !!props.answeredFor?.drills.length || !!props.answer?.columns.some((c) => c.pivot))
const table = ref<InstanceType<typeof SmAnswerTable> | null>(null)
// the table goes when the question fails: the focus goes to what says so, not to the page
const failure = ref<HTMLElement | null>(null)
watch(() => props.error, () => { if (document.activeElement === document.body) failure.value?.focus({ preventScroll: true }) }, { flush: 'post' })
const grid = computed<PreviewResult | null>(() => {
  const a = props.answer
  if (!a) return null
  return { columns: a.columns.map((c) => ({ name: c.name, dtype: c.kind })), rows: a.rows, row_count: a.rows.length, truncated: a.truncated }
})
const hidden = computed(() => noRowsVisible(props.answer?.warnings))
const warnings = computed(() => answerWarnings(props.answer?.warnings))
const told = computed(() => warnings.value.map((w) => w.message ?? w.code ?? ''))
const askable = computed(() => isAskable(props.question))
const needsMeasure = computed(() => props.question.columns.length > 0 && props.question.values.length === 0)
const showChain = ref(false)
function toggleChain() {
  showChain.value = !showChain.value
  emit('explain', showChain.value)
}
// the chain is of the last question made: the answer's, or the rows' opened last
const opened = computed(() => props.tree.lastOpening.value)
const read = computed(() => opened.value?.answer ?? props.answer)
const readOf = computed(() => opened.value && rowSaid(props.tree.shape.value, opened.value.node, (s) => (s.value === null ? t('semanticDesigner.emptyValue') : String(s.value))))
const chainText = computed(() => (read.value?.chain ? JSON.stringify(read.value.chain, null, 2) : ''))
const stepsOpen = ref(false)
watch(() => showChain.value && !!chainText.value, (there) => { if (!there) stepsOpen.value = false })
</script>

<template>
  <div ref="box" class="q">
    <SemanticQuestionPicker lively :model="model" :question="question" :kind-of="kindOf" @update:question="set">
      <template #actions>
        <!-- a question that takes long is stopped here: on the engine too, not only left unread -->
        <span class="asking">
          <span v-if="slow" class="small muted"><NodeSeconds :since="since" /></span>
          <!-- one place, as wide as the wider of the two: what is under the pointer does not move -->
          <span class="swap">
            <button ref="stopButton" type="button" class="ask stop" :class="{ away: !canStop }" :data-stop="waiting || undefined" @click="emit('stop')">
              <LoaderCircle :size="13" class="spin" aria-hidden="true" /><Square :size="11" aria-hidden="true" /> {{ $t('semanticDesigner.stopAsking') }}
            </button>
            <button ref="askButton" type="button" class="ask" :class="{ away: canStop }" :disabled="!askable || unpublished" :title="keyHint" @click="emit('ask')">
              <Play :size="13" /> {{ $t('semanticDesigner.ask') }}
            </button>
          </span>
        </span>
      </template>
    </SemanticQuestionPicker>

    <SmAskAs v-if="canAskAs && findAskAs" :model-value="askAs ?? null" :find="findAskAs" @update:model-value="emit('update:askAs', $event)" />

    <div class="ans" :class="{ explained: stepsOpen }" aria-live="polite">
      <p v-if="answer?.as" class="asband small" role="status" data-as-band><UserRound v-if="answer.as.kind === 'user'" :size="13" aria-hidden="true" /><Users v-else :size="13" aria-hidden="true" /> {{ $t('semanticDesigner.askedAs', { who: answer.as.label }) }}</p>
      <div class="src small muted">
        <template v-if="version === 'draft'">{{ $t('semanticDesigner.askingDraft') }}</template>
        <template v-else>{{ $t('semanticDesigner.askingPublished') }}</template>
        <template v-if="behind"> · <span class="late"><CircleAlert :size="12" aria-hidden="true" /> {{ $t('semanticDesigner.behind') }}</span></template>
        <!-- together: where they do not fit beside the words, they go under them as one -->
        <div class="tools">
          <!-- its room is there as soon as something can be opened: coming, it moves nothing -->
          <button v-if="answeredFor?.drills.length && !error" type="button" class="link" :class="{ away: !tree.openings.value.size }" data-close-all @click="table?.closeAll()">{{ $t('semanticAsk.closeAll') }}</button>
          <button v-if="canExplain && (answer || showChain)" type="button" class="link" :aria-pressed="showChain" @click="toggleChain">{{ showChain ? $t('semanticDesigner.hideChain') : $t('semanticDesigner.showChain') }}</button>
          <div v-if="canAskPublished" v-roving.slide.under class="mode" role="radiogroup" data-ask-version :aria-label="$t('semanticAsk.version')">
            <button v-for="v in (['draft', 'published'] as const)" :key="v" type="button" role="radio" :aria-checked="version === v" :class="{ on: version === v }"
                    :title="v === 'draft' ? $t('semanticDesigner.askTheDraft') : $t('semanticDesigner.askThePublished')" @click="version !== v && emit('update:version', v)">{{ $t(`semanticAsk.version_${v}`) }}</button>
          </div>
        </div>
      </div>

      <div v-if="unpublished" class="state" role="status">
        <p class="big">{{ $t('semanticDesigner.unpublishedTitle') }}</p>
        <p class="muted small">{{ $t('semanticDesigner.unpublishedBody') }}</p>
      </div>
      <div v-else-if="error" ref="failure" class="state bad" role="alert" tabindex="-1"><CircleAlert :size="15" aria-hidden="true" /> <span>{{ error }}</span></div>
      <div v-else-if="needsMeasure" class="state" role="status">
        <p class="big">{{ $t('semanticDesigner.columnsNeedMeasure') }}</p>
        <p class="muted small">{{ $t('semanticDesigner.columnsNeedMeasureBody') }}</p>
      </div>
      <div v-else-if="!askable" class="state" role="status">
        <p class="big">{{ $t('semanticDesigner.emptyTitle') }}</p>
        <p class="muted small">{{ $t('semanticDesigner.emptyBody') }}</p>
      </div>
      <div v-else-if="hidden" class="state" role="status">
        <p class="big">{{ $t('semanticDesigner.noRowsVisible') }}</p>
        <p class="muted small">{{ $t('semanticDesigner.noRowsVisibleBody') }}</p>
      </div>
      <!-- «no group answers» is said of an answer: before there is one, why there is none -->
      <div v-else-if="stopped && !answer" class="state" role="status"><p class="muted small">{{ $t('semanticDesigner.askStopped') }}</p></div>
      <div v-else-if="!answer && !loading && !due" class="state" role="status">
        <p class="big">{{ behind ? $t('semanticAsk.saveToAsk') : $t('semanticAsk.notAsked') }}</p>
      </div>
      <template v-else>
        <p v-if="stopped" class="still small muted" role="status" data-still><Square :size="10" aria-hidden="true" /> {{ $t('semanticAsk.stillBefore') }}</p>
        <p v-for="(w, i) in warnings" :key="i" class="wn small"><CircleAlert :size="13" aria-hidden="true" /> {{ w.message ?? w.code }}</p>
        <p v-if="answer?.truncated" class="wn small" role="status"><CircleAlert :size="13" aria-hidden="true" /> {{ $t('semanticDesigner.truncated', { n: answer.rows.length }) }}</p>
        <SmAnswerTable v-if="needsTable && answer" ref="table" :columns="answer.columns" :tree="tree" :busy="loading" :blocked="blocked" :told="told" class="grid" :class="{ halted: stopped }" />
        <DataGrid v-else :result="grid" :loading="(loading || due) && !grid" :stale="loading && !!grid" soft :empty="$t('semanticDesigner.noGroups')" readable class="grid" :class="{ halted: stopped }" />
        <!-- it opens under the answer, which gives it its room -->
        <ExpandBody :instant="!byHand()">
          <div v-if="showChain && answer && read && (read.path?.length || chainText)" class="how">
            <p v-if="readOf" class="of small" data-chain-of>{{ $t('semanticAsk.chainOf', { value: readOf }) }}</p>
            <SmAnswerPath v-if="read.path?.length" :path="read.path" :rows="read.rows.length" :more="read.truncated" :stale="loading || stopped" />
            <details v-if="chainText" :open="!read.path?.length" @toggle="stepsOpen = ($event.target as HTMLDetailsElement).open">
              <summary>{{ $t('semanticAsk.steps') }}</summary>
              <pre class="chain" tabindex="0" :aria-label="$t('semanticAsk.steps')">{{ chainText }}</pre>
            </details>
          </div>
        </ExpandBody>
      </template>
    </div>
  </div>
</template>

<style scoped>
.q { display: flex; flex-direction: column; min-height: 0; height: 100%; gap: 10px; padding: 12px 14px; min-width: 0; overflow: auto; }
.asking { margin-left: auto; display: inline-flex; align-items: center; gap: 8px; }
.swap { display: inline-grid; }
.ask { grid-area: 1 / 1; display: inline-flex; align-items: center; justify-content: center; gap: 6px; }
.ask.away { visibility: hidden; }
.ask.away .spin { animation: none; }
.still { margin: 0; display: flex; align-items: center; gap: 6px; animation: still-in var(--dur-2) ease-out; }
@keyframes still-in { from { opacity: 0; } }
/* an answer that is not of this question: as while the next one is on its way, without saying that one is */
.halted :deep(tbody) { opacity: 0.65; }
.ans { display: flex; flex-direction: column; gap: 8px; min-height: 0; flex: 1; }
.src { margin: 0; display: flex; align-items: center; gap: 4px; flex-wrap: wrap; }
.tools { margin-left: auto; display: flex; align-items: center; gap: 4px; }
.asband { margin: 0; display: flex; align-items: center; gap: 6px; padding: 6px 10px; border: 1px solid color-mix(in srgb, var(--warning) 50%, var(--border)); border-radius: var(--radius-control); background: var(--bg-soft); color: var(--warning); font-weight: 600; overflow-wrap: anywhere; }
.late { color: var(--warning); display: inline-flex; align-items: center; gap: 4px; }
.link { border: 0; background: transparent; box-shadow: none; color: var(--accent-hi); font-size: 12px; padding: 0 0 0 8px; }
.mode { position: relative; isolation: isolate; display: inline-grid; grid-template-columns: 1fr 1fr; border: 1px solid var(--border); border-radius: var(--radius-control); overflow: hidden; }
.link + .link { margin-left: 4px; }
.link.away { visibility: hidden; }
.link + .mode { margin-left: 10px; }
.mode button { border: 0; border-radius: 0; background: transparent; box-shadow: none; padding: 2px 10px; font-size: 12px; color: var(--muted); }
.mode button.on { background: var(--panel-2); color: var(--text); font-weight: 600; }
.link:hover { box-shadow: none; text-decoration: underline; text-underline-offset: 2px; }
.state { border: 1px solid var(--border-soft); border-radius: var(--radius); padding: 22px 18px; background: var(--bg-soft); display: flex; flex-direction: column; gap: 4px; align-items: flex-start; }
.state.bad { flex-direction: row; gap: 8px; align-items: flex-start; color: var(--danger-text); border-color: color-mix(in srgb, var(--danger) 50%, var(--border)); overflow-wrap: anywhere; }
.state.bad svg { flex: none; margin-top: 2px; }
.state p { margin: 0; }
.big { font-size: 14px; font-weight: 600; }
.wn { margin: 0; color: var(--warning); display: flex; gap: 6px; align-items: flex-start; line-height: 1.4; }
.wn svg { flex: none; margin-top: 2px; }
.small { font-size: 12px; }
.grid { min-height: 120px; }
.grid :deep(.datagrid) { max-height: 100%; }
/* the steps are long: the answer keeps its room above them, and what does not fit scrolls with the page of the question */
.explained { min-height: auto; flex: none; }
.explained .grid { min-height: 0; max-height: 320px; flex: none; }
.how { flex: none; display: flex; flex-direction: column; gap: 8px; padding-top: 10px; border-top: 1px solid var(--border-soft); }
.of { margin: 0; color: var(--muted); overflow-wrap: anywhere; }
.how summary { font-size: 12px; color: var(--muted); cursor: pointer; width: fit-content; }
.chain { margin: 6px 0 0; padding: 10px 12px; max-height: 240px; overflow: auto; border: 1px solid var(--border-soft); border-radius: var(--radius-control); background: var(--bg-soft); font-size: 11.5px; line-height: 1.45; white-space: pre-wrap; overflow-wrap: anywhere; }
</style>
