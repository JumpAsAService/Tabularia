<script setup lang="ts">
// The «Tests» tab of the editor: a flow's tests (test rows standing in for its sources, the node
// checked, what its result must be), their last outcome, «New test», «Run the tests». The editor
// hands in what only it knows: the nodes, how to read a source's first rows, and how to compute a
// node's result over a test's rows (to take it as the expected result).
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { CheckCircle2, XCircle, LocateFixed, Play, Plus, Pencil, Trash2, LoaderCircle, Save } from 'lucide-vue-next'
import HelpMark from '~/components/ui/HelpMark.vue'
import Select from '~/components/ui/Select.vue'
import { errMessage } from '~/composables/useApi'
import { useFormat } from '~/composables/useFormat'
import { useConfirm } from '~/composables/useConfirm'
import { byHand } from '~/composables/lastPress'
import { rowKey } from '~/composables/rowKeys'
import {
  useFlows, type FlowTestOut, type TestExpected, type TestOutcome, type TestRule, type TestRuleKind, type TestSourceRows,
} from '~/composables/useFlows'
import type { TestsOnCanvas } from '~/composables/useTestMarks'
import { MAX_TEST_ROWS, draftToRule, emptyDraft, ruleToDraft, ruleSummary, type RuleDraft } from '~/composables/flowTests'

const props = defineProps<{
  flowId: number | null
  /** the nodes a test may check, in the canvas's order */
  nodes: { id: string; label: string }[]
  /** the flow's source nodes, the ones a test brings rows for */
  sources: { id: string; label: string }[]
  /** the node selected in the canvas: the one checked by default */
  selectedId: string | null
  /** whoever only observes: sees and runs, changes nothing */
  readOnly: boolean
  /** the first rows (at most MAX_TEST_ROWS) of a source node, as the preview reads them */
  readSource: (nodeId: string, limit: number) => Promise<TestSourceRows>
  /** the checked node's result over a test's rows */
  readResult: (nodeId: string, test: FlowTestOut, limit: number) => Promise<TestExpected>
  /** changes when the tests ran elsewhere (a publication runs them all): the list is read again */
  refreshKey?: number
  /** the tests run on the SAVED draft: saves what the canvas has first; false = it could not, so nothing goes on */
  beforeRun?: () => Promise<boolean>
  /** what the canvas shows of the tests, on the nodes they check. Not events: an answer may come once this panel is closed */
  canvas: TestsOnCanvas
}>()
const emit = defineEmits<{ (e: 'reveal', node: string): void }>()

const { t } = useI18n()
const flowsApi = useFlows()
const toast = useToast()
const fmt = useFormat()
const { confirmAction } = useConfirm()

const tests = ref<FlowTestOut[]>([])
const loading = ref(false)
const loadError = ref('')
const running = ref<number | 'all' | null>(null)

async function load() {
  if (props.flowId === null) { tests.value = []; return }
  loading.value = true
  loadError.value = ''
  try {
    tests.value = await flowsApi.listTests(props.flowId)
  } catch (e) {
    loadError.value = errMessage(e)
  } finally {
    loading.value = false
  }
}
onMounted(load)
watch(() => props.flowId, load)
watch(() => props.refreshKey, load)

const nodeLabel = (id: string) => props.nodes.find((n) => n.id === id)?.label ?? id

// ── Running ──────────────────────────────────────────────────────────────
function adopt(outcomes: TestOutcome[]) {
  for (const o of outcomes) {
    const x = tests.value.find((v) => v.id === o.test_id)
    if (x) { x.last_outcome = o; x.last_run_at = o.at }
  }
}
async function run(testId?: number) {
  if (props.flowId === null || running.value !== null) return
  running.value = testId ?? 'all'
  let round = 0
  try {
    if (props.beforeRun && !(await props.beforeRun())) return // the draft is not saved: the tests would run on an older one
    round = props.canvas.ask(tests.value.filter((x) => testId === undefined || x.id === testId).map((x) => ({ id: x.id, node: x.node_id })))
    const out = await flowsApi.runTests(props.flowId, testId)
    adopt(out)
    // top to bottom, as the list is; past the tenth they come with it
    const ran = new Set(out.map((o) => o.test_id))
    const inOrder = tests.value.filter((x) => ran.has(x.id))
    told.value = new Map(inOrder.map((x, i) => [x.id, Math.min(i, 9)]))
    // this panel was closed and opened meanwhile, and they run again: the newer round is the one that speaks
    if (!props.canvas.tell(round, inOrder.map((x) => ({ id: x.id, node: x.node_id, outcome: x.last_outcome!, turn: told.value.get(x.id)! })))) return
    const failed = out.filter((o) => !o.passed).length
    if (failed) toast.error(t('flowTests.someFailed', { n: failed }, failed))
    else toast.success(t('flowTests.allPassed', { n: out.length }, out.length))
  } catch (e) {
    props.canvas.tell(round, [])
    toast.error(errMessage(e))
  } finally {
    running.value = null
  }
}
// the tests just run, each with its turn: its mark is drawn then (`.told`), and not when the list is opened again
const told = ref(new Map<number, number>())
const open = ref<number | null>(null) // the test whose outcome is shown rule by rule
const outcomeOf = (x: FlowTestOut) => x.last_outcome

// ── On the canvas: the node of the test under the pointer, or under the focus ──
const onCanvas = (x: FlowTestOut) => props.nodes.some((n) => n.id === x.node_id)
const point = (x: FlowTestOut | null, atOnce = false) => props.canvas.point(x && onCanvas(x) ? x.node_id : null, atOnce)
onBeforeUnmount(() => point(null))
// a sign of the canvas was pressed: its test, open, with the focus on it
const list = ref<HTMLElement | null>(null)
watch([() => props.canvas.look.value, () => tests.value.length], async ([look]) => {
  if (!look || !tests.value.some((x) => x.id === look.id)) return
  props.canvas.look.value = null
  open.value = look.id
  await nextTick()
  const row = list.value?.querySelector<HTMLElement>(`[data-test="${look.id}"]`)
  row?.scrollIntoView({ block: 'nearest' })
  row?.querySelector<HTMLElement>('.ft-name')?.focus({ preventScroll: true })
}, { immediate: true })

// ── The form ─────────────────────────────────────────────────────────────
type ExpectedMode = 'keep' | 'take' | 'clear'
const form = ref<null | { id: number | null; name: string; nodeId: string; rules: RuleDraft[]; expectedMode: ExpectedMode; retake: boolean }>(null)
const saving = ref(false)
const formError = ref('')
const KINDS: TestRuleKind[] = ['row_count', 'not_null', 'unique', 'accepted_values', 'range']
const kindOptions = KINDS.map((k) => ({ value: k, label: t(`flowTests.kind_${k}`) }))
const checkable = computed(() => props.nodes.map((n) => ({ value: n.id, label: n.label })))
const editing = computed(() => (form.value?.id != null ? tests.value.find((x) => x.id === form.value!.id) ?? null : null))

function newTest() {
  const pick = props.selectedId && props.nodes.some((n) => n.id === props.selectedId) ? props.selectedId : props.nodes[props.nodes.length - 1]?.id ?? ''
  formError.value = ''
  form.value = { id: null, name: '', nodeId: pick, rules: [], expectedMode: 'clear', retake: true }
}
function editTest(x: FlowTestOut) {
  formError.value = ''
  form.value = {
    id: x.id, name: x.name, nodeId: x.node_id, rules: x.expectations.map(ruleToDraft),
    expectedMode: x.expected ? 'keep' : 'clear', retake: false,
  }
}
function addRule() { form.value?.rules.push(emptyDraft('row_count')) }
function dropRule(i: number) { form.value?.rules.splice(i, 1) }

async function readSources(): Promise<Record<string, TestSourceRows>> {
  const out: Record<string, TestSourceRows> = {}
  for (const s of props.sources) out[s.id] = await props.readSource(s.id, MAX_TEST_ROWS)
  return out
}

async function save() {
  const f = form.value
  if (!f || props.flowId === null || saving.value) return
  formError.value = ''
  const name = f.name.trim()
  if (!name) { formError.value = t('flowTests.nameRequired'); return }
  if (!f.nodeId) { formError.value = t('flowTests.nodeRequired'); return }
  const rules: TestRule[] = []
  for (const d of f.rules) {
    const r = draftToRule(d)
    if (typeof r === 'string') { formError.value = t(`flowTests.${r}`); return }
    rules.push(r)
  }
  const isNew = f.id === null
  if (isNew && !props.sources.length) { formError.value = t('flowTests.noSources'); return }
  saving.value = true
  try {
    // the rows and the expected result are taken from the canvas, the test runs on the saved draft: saved first
    if (props.beforeRun && !(await props.beforeRun())) { formError.value = t('flowTests.saveDraftFailed'); return }
    let saved: FlowTestOut
    if (isNew || f.retake) {
      const sources = await readSources()
      saved = isNew
        ? await flowsApi.createTest(props.flowId, { name, node_id: f.nodeId, sources, expectations: rules })
        : await flowsApi.updateTest(f.id!, { name, node_id: f.nodeId, sources, expectations: rules })
    } else {
      saved = await flowsApi.updateTest(f.id!, { name, node_id: f.nodeId, expectations: rules })
    }
    // the expected result is the checked node's result over THE TEST ROWS, so it is read once they are stored
    const take = f.expectedMode === 'take' || (f.retake && !isNew && !!saved.expected && f.expectedMode === 'keep')
    if (take) {
      try {
        const expected = await props.readResult(f.nodeId, saved, MAX_TEST_ROWS)
        saved = await flowsApi.updateTest(saved.id, { expected })
      } catch (e) {
        toast.error(t('flowTests.expectedFailed', { error: errMessage(e) }))
      }
    } else if (f.expectedMode === 'clear' && saved.expected) {
      saved = await flowsApi.updateTest(saved.id, { clear_expected: true })
    }
    props.canvas.forget(saved.id) // what it said was of the test as it was
    const at = tests.value.findIndex((x) => x.id === saved.id)
    if (at >= 0) tests.value[at] = saved
    else tests.value.push(saved)
    form.value = null
    toast.success(t('flowTests.saved', { name }))
  } catch (e) {
    formError.value = errMessage(e)
  } finally {
    saving.value = false
  }
}

async function remove(x: FlowTestOut) {
  if (!(await confirmAction(t('flowTests.confirmDelete', { name: x.name }), 'delete'))) return
  try {
    await flowsApi.deleteTest(x.id)
    props.canvas.forget(x.id)
    tests.value = tests.value.filter((v) => v.id !== x.id)
    point(null) // Firefox does not say that the focus has left a row that is taken away
    if (form.value?.id === x.id) form.value = null
  } catch (e) {
    toast.error(errMessage(e))
  }
}

const hasExpected = computed(() => !!editing.value?.expected)
const expectedSummary = (x: FlowTestOut) => (x.expected ? t('flowTests.expectedRows', { n: x.expected.rows.length }, x.expected.rows.length) : '')
const sourceSummary = (x: FlowTestOut) =>
  Object.entries(x.sources).map(([id, s]) => `${nodeLabel(id)}: ${s.rows}`).join(', ')
const canChange = computed(() => !props.readOnly && props.flowId !== null)
</script>

<template>
  <section class="ft" data-testid="flow-tests-panel" :aria-label="$t('flowTests.tab')">
    <p v-if="flowId === null" class="ft-note" data-testid="flow-tests-unsaved">{{ $t('flowTests.saveFirst') }}</p>
    <template v-else>
      <div class="ft-head">
        <span class="ft-title">{{ $t('flowTests.title') }}
          <HelpMark path="capabilities/flows#tests-of-a-flow" :label="$t('flowTests.helpLabel')">{{ $t('flowTests.help') }}</HelpMark>
        </span>
        <span class="ft-actions">
          <button data-testid="flow-tests-run" :disabled="running !== null || !tests.length" @click="run()">
            <LoaderCircle v-if="running === 'all'" :size="14" class="spin" aria-hidden="true" /><Play v-else :size="14" aria-hidden="true" /> {{ $t('flowTests.runAll') }}
          </button>
          <button v-if="canChange" data-testid="flow-tests-new" :disabled="!!form" @click="newTest"><Plus :size="14" aria-hidden="true" /> {{ $t('flowTests.new') }}</button>
        </span>
      </div>

      <p v-if="loadError" class="ft-error" role="alert">{{ loadError }}</p>
      <p v-else-if="loading && !tests.length" class="ft-note">{{ $t('flowTests.loading') }}</p>
      <p v-else-if="!tests.length && !form" class="ft-note" data-testid="flow-tests-empty">{{ canChange ? $t('flowTests.empty') : $t('flowTests.emptyObserver') }}</p>

      <form v-if="form" class="ft-form" data-testid="flow-tests-form" @submit.prevent="save">
        <label class="ft-field">
          <span>{{ $t('flowTests.name') }}</span>
          <input v-model="form.name" type="text" maxlength="120" :placeholder="$t('flowTests.namePlaceholder')" data-testid="flow-tests-name" />
        </label>
        <div class="ft-field">
          <span>{{ $t('flowTests.node') }}</span>
          <Select v-model="form.nodeId" :options="checkable" :aria-label="$t('flowTests.node')" />
        </div>

        <fieldset v-rows="byHand() ? 0 : null" class="ft-group">
          <legend>{{ $t('flowTests.expectations') }}</legend>
          <p v-if="!form.rules.length" class="ft-note">{{ $t('flowTests.noRules') }}</p>
          <div v-for="(d, i) in form.rules" :key="rowKey(d)" class="ft-rule">
            <Select v-model="d.kind" :options="kindOptions" :aria-label="$t('flowTests.ruleKind')" class="ft-kind" />
            <template v-if="d.kind === 'row_count'">
              <label class="ft-mini"><span>{{ $t('flowTests.min') }}</span><input v-model="d.min" type="text" inputmode="numeric" /></label>
              <label class="ft-mini"><span>{{ $t('flowTests.max') }}</span><input v-model="d.max" type="text" inputmode="numeric" /></label>
            </template>
            <template v-else-if="d.kind === 'not_null'">
              <label class="ft-mini wide"><span>{{ $t('flowTests.column') }}</span><input v-model="d.column" type="text" /></label>
            </template>
            <template v-else-if="d.kind === 'unique'">
              <label class="ft-mini wide"><span>{{ $t('flowTests.columns') }}</span><input v-model="d.columns" type="text" :placeholder="$t('flowTests.columnsHint')" /></label>
            </template>
            <template v-else-if="d.kind === 'accepted_values'">
              <label class="ft-mini"><span>{{ $t('flowTests.column') }}</span><input v-model="d.column" type="text" /></label>
              <label class="ft-mini wide"><span>{{ $t('flowTests.values') }}</span><textarea v-model="d.values" rows="2" :placeholder="$t('flowTests.valuesHint')" /></label>
            </template>
            <template v-else>
              <label class="ft-mini"><span>{{ $t('flowTests.column') }}</span><input v-model="d.column" type="text" /></label>
              <label class="ft-mini"><span>{{ $t('flowTests.min') }}</span><input v-model="d.min" type="text" /></label>
              <label class="ft-mini"><span>{{ $t('flowTests.max') }}</span><input v-model="d.max" type="text" /></label>
            </template>
            <button type="button" class="ft-icon" :aria-label="$t('flowTests.removeRule')" :title="$t('flowTests.removeRule')" @click="dropRule(i)"><Trash2 :size="14" aria-hidden="true" /></button>
          </div>
          <button type="button" class="ft-add" data-testid="flow-tests-add-rule" @click="addRule"><Plus :size="13" aria-hidden="true" /> {{ $t('flowTests.addRule') }}</button>
        </fieldset>

        <fieldset class="ft-group">
          <legend>{{ $t('flowTests.expectedResult') }}</legend>
          <label v-if="editing" class="ft-check">
            <input v-model="form.retake" type="checkbox" /> {{ $t('flowTests.retakeRows', { n: MAX_TEST_ROWS }) }}
          </label>
          <label v-if="editing && hasExpected" class="ft-check">
            <input type="radio" value="keep" v-model="form.expectedMode" /> {{ $t('flowTests.keepExpected', { rows: expectedSummary(editing) }) }}
          </label>
          <label class="ft-check">
            <input v-model="form.expectedMode" type="radio" value="take" data-testid="flow-tests-take" /> {{ $t('flowTests.takeExpected') }}
          </label>
          <label class="ft-check">
            <input v-model="form.expectedMode" type="radio" value="clear" /> {{ $t('flowTests.noExpected') }}
          </label>
          <p class="ft-hint">{{ $t('flowTests.takeHint') }}</p>
        </fieldset>

        <p v-if="!editing" class="ft-hint">{{ $t('flowTests.rowsHint', { n: MAX_TEST_ROWS }) }}</p>
        <p v-if="formError" class="ft-error" role="alert">{{ formError }}</p>
        <div class="ft-form-actions">
          <button type="button" :disabled="saving" @click="form = null">{{ $t('flowTests.cancel') }}</button>
          <button type="submit" class="primary" :disabled="saving" data-testid="flow-tests-save">
            <LoaderCircle v-if="saving" :size="14" class="spin" aria-hidden="true" /><Save v-else :size="14" aria-hidden="true" /> {{ $t('flowTests.save') }}
          </button>
        </div>
      </form>

      <ul v-if="tests.length" ref="list" class="ft-list">
        <li
          v-for="x in tests" :key="x.id" class="ft-item" :class="{ bad: outcomeOf(x) && !outcomeOf(x)!.passed }" data-testid="flow-tests-item" :data-test="x.id"
          @pointerenter="point(x)" @pointerleave="point(null)" @focusin="point(x, true)" @focusout="point(null)"
        >
          <div class="ft-row">
            <button type="button" class="ft-name" :aria-expanded="open === x.id" @click="open = open === x.id ? null : x.id">
              <CheckCircle2 v-if="outcomeOf(x)?.passed" :key="`ok ${x.last_run_at}`" :size="15" class="ok" :class="{ told: told.has(x.id) }" :style="{ '--turn': told.get(x.id) }" aria-hidden="true" />
              <XCircle v-else-if="outcomeOf(x)" :key="`ko ${x.last_run_at}`" :size="15" class="ko" :class="{ told: told.has(x.id) }" :style="{ '--turn': told.get(x.id) }" aria-hidden="true" />
              <span v-else class="ft-never" aria-hidden="true" />
              <strong>{{ x.name }}</strong>
              <span class="ft-meta">{{ nodeLabel(x.node_id) }}</span>
              <span class="ft-state">{{ !outcomeOf(x) ? $t('flowTests.neverRun') : outcomeOf(x)!.passed ? $t('flowTests.passed') : $t('flowTests.failed') }}<template v-if="x.last_run_at"> · {{ fmt.dateTime(x.last_run_at) }}</template></span>
            </button>
            <span class="ft-actions">
              <button v-if="onCanvas(x)" class="ft-icon" data-testid="flow-tests-show" :aria-label="$t('testMarks.show', { name: nodeLabel(x.node_id) })" :title="$t('testMarks.show', { name: nodeLabel(x.node_id) })" @click="emit('reveal', x.node_id)"><LocateFixed :size="14" aria-hidden="true" /></button>
              <button class="ft-icon" :disabled="running !== null" :aria-label="$t('flowTests.runOne')" :title="$t('flowTests.runOne')" @click="run(x.id)">
                <LoaderCircle v-if="running === x.id" :size="14" class="spin" aria-hidden="true" /><Play v-else :size="14" aria-hidden="true" />
              </button>
              <template v-if="canChange">
                <button class="ft-icon" :disabled="!!form" :aria-label="$t('flowTests.edit')" :title="$t('flowTests.edit')" @click="editTest(x)"><Pencil :size="14" aria-hidden="true" /></button>
                <button class="ft-icon" :aria-label="$t('flowTests.delete')" :title="$t('flowTests.delete')" @click="remove(x)"><Trash2 :size="14" aria-hidden="true" /></button>
              </template>
            </span>
          </div>
          <div v-if="open === x.id" class="ft-detail">
            <p class="ft-meta">{{ $t('flowTests.rowsOf', { sources: sourceSummary(x) }) }}<template v-if="x.expected"> · {{ expectedSummary(x) }}</template></p>
            <p v-if="outcomeOf(x)?.error" class="ft-error" role="alert">{{ outcomeOf(x)!.error }}</p>
            <ul class="ft-rules">
              <template v-if="outcomeOf(x)">
                <li v-for="(r, i) in outcomeOf(x)!.rules" :key="i" :class="r.passed ? 'ok' : 'ko'">
                  <CheckCircle2 v-if="r.passed" :size="13" aria-hidden="true" /><XCircle v-else :size="13" aria-hidden="true" />
                  <span>{{ ruleSummary(r.rule as TestRule, t) }}<template v-if="r.found"> — {{ $t('flowTests.found', { found: r.found }) }}</template></span>
                </li>
                <li v-if="outcomeOf(x)!.expected" :class="outcomeOf(x)!.expected!.passed ? 'ok' : 'ko'">
                  <CheckCircle2 v-if="outcomeOf(x)!.expected!.passed" :size="13" aria-hidden="true" /><XCircle v-else :size="13" aria-hidden="true" />
                  <span>{{ $t('flowTests.sameAsExpected') }}<template v-if="outcomeOf(x)!.expected!.found"> — {{ $t('flowTests.found', { found: outcomeOf(x)!.expected!.found }) }}</template></span>
                </li>
              </template>
              <template v-else>
                <li v-for="(r, i) in x.expectations" :key="i" class="idle"><span>{{ ruleSummary(r, t) }}</span></li>
              </template>
            </ul>
          </div>
        </li>
      </ul>
    </template>
  </section>
</template>

<style scoped>
.ft { height: 100%; overflow: auto; padding: 10px 14px 14px; display: flex; flex-direction: column; gap: 10px; font-size: 13px; }
.ft-head { display: flex; align-items: center; justify-content: space-between; gap: 10px; flex-wrap: wrap; }
.ft-title { display: inline-flex; align-items: center; gap: 6px; font-weight: 600; }
.ft-actions { display: inline-flex; align-items: center; gap: 6px; }
.ft-actions button { display: inline-flex; align-items: center; gap: 5px; }
.ft-note, .ft-hint { margin: 0; color: var(--muted); line-height: 1.45; }
.ft-hint { font-size: 12px; }
.ft-error { margin: 0; color: var(--danger); font-size: 12.5px; overflow-wrap: anywhere; }
.ft-form { display: flex; flex-direction: column; gap: 10px; border: 1px solid var(--border); border-radius: var(--radius); padding: 10px 12px; }
.ft-field { display: flex; flex-direction: column; gap: 4px; font-size: 12px; }
.ft-field input { width: 100%; }
.ft-group { border: 1px solid var(--border); border-radius: var(--radius); padding: 6px 10px 10px; margin: 0; display: flex; flex-direction: column; gap: 8px; }
.ft-group legend { font-size: 12px; color: var(--muted); padding: 0 4px; }
.ft-rule { display: flex; align-items: flex-end; gap: 8px; flex-wrap: wrap; }
.ft-kind { min-width: 170px; }
.ft-mini { display: flex; flex-direction: column; gap: 2px; font-size: 11px; color: var(--muted); }
.ft-mini input { width: 110px; }
.ft-mini.wide input, .ft-mini.wide textarea { width: 240px; }
.ft-check { display: flex; align-items: center; gap: 6px; font-size: 12.5px; }
.ft-add { align-self: flex-start; display: inline-flex; align-items: center; gap: 4px; }
.ft-form-actions { display: flex; justify-content: flex-end; gap: 8px; }
.ft-form-actions button { display: inline-flex; align-items: center; gap: 5px; }
@media (prefers-reduced-motion: no-preference) {
  .told { animation: ft-told var(--dur-2) ease-out calc(var(--turn) * 40ms) backwards; }
  /* the tick inside the circle, 8.5 units long */
  .ok.told :deep(path:last-child) { stroke-dasharray: 9; animation: ft-tick var(--dur-3) var(--ease-out) calc(var(--turn) * 40ms + 60ms) backwards; }
}
@keyframes ft-told { from { opacity: 0; } }
@keyframes ft-tick { from { stroke-dashoffset: 9; } }
.ft-list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 6px; }
.ft-item { border: 1px solid var(--border); border-radius: var(--radius); }
.ft-item.bad { border-color: color-mix(in srgb, var(--danger) 55%, var(--border)); }
.ft-row { display: flex; align-items: center; justify-content: space-between; gap: 8px; padding: 4px 8px; }
.ft-name { flex: 1; min-width: 0; display: flex; align-items: center; justify-content: flex-start; gap: 8px; background: none; border: 0; padding: 4px 0; text-align: left; cursor: pointer; color: inherit; }
.ft-name:hover, .ft-icon:hover { box-shadow: none; }
.ft-name:active { transform: none; } /* a whole row does not shrink when pressed */
.ft-name strong { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.ft-meta, .ft-state { font-size: 12px; color: var(--muted); }
.ft-never { width: 15px; height: 15px; border-radius: 50%; border: 1px dashed var(--muted); flex-shrink: 0; }
.ok { color: var(--accent-2); }
.ko { color: var(--danger); }
.ft-icon { display: inline-flex; align-items: center; padding: 4px; background: none; border: 0; cursor: pointer; color: var(--muted); }
.ft-icon:hover:not(:disabled) { color: var(--text); }
.ft-detail { padding: 2px 12px 10px 31px; display: flex; flex-direction: column; gap: 6px; }
.ft-detail p { margin: 0; }
.ft-rules { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 4px; }
.ft-rules li { display: flex; align-items: flex-start; gap: 6px; font-size: 12.5px; overflow-wrap: anywhere; }
.ft-rules li svg { flex-shrink: 0; margin-top: 2px; }
.ft-rules li.idle { color: var(--muted); }
.spin { animation: ft-spin 1s linear infinite; }
@keyframes ft-spin { to { transform: rotate(360deg); } }
@media (prefers-reduced-motion: reduce) { .spin { animation-duration: 3s; } }
</style>
