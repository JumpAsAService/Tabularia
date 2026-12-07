// Run: npm test
// The tests of a flow: the calls, the rule drafts and their words, the swap of the sources for the
// test rows, the «Tests» tab and its panel, the publication window's refusal and the forced
// publication, the five languages. The editor's sources are read as text, as the other tests do.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8')
const flows = read('../composables/useFlows.ts')
const editor = read('../components/FlowEditor.vue')
const panel = read('../components/FlowTestsPanel.vue')
const { publishRefusal, draftToRule, emptyDraft, ruleToDraft, ruleSummary, rowsAsArrays, swapSources, MAX_TEST_ROWS } = await import('../composables/flowTests.ts')

test('the calls reach the gateway and publish passes the forced reason', () => {
  assert.match(flows, /`\/flows\/\$\{id\}\/tests`/)
  assert.match(flows, /`\/flow-tests\/\$\{testId\}`/)
  assert.match(flows, /`\/flows\/\$\{id\}\/tests\/run`/)
  for (const f of ['listTests', 'createTest', 'updateTest', 'deleteTest', 'runTests']) assert.match(flows, new RegExp(f))
  assert.match(flows, /force_reason: forceReason\.trim\(\)/)
  assert.match(flows, /testId === undefined \? \{\} : \{ test_id: testId \}/)
})

test('the 409 of a publication is read, any other error is not', () => {
  const tests = [{ test_id: 1, name: 'a', passed: false, rows: 0, rules: [], at: 'x' }]
  const r = publishRefusal({ response: { status: 409 }, data: { detail: 'no', tests, can_force: true } })
  assert.deepEqual(r, { detail: 'no', tests, can_force: true })
  assert.equal(publishRefusal({ statusCode: 409, data: { detail: 'taken' } }), null)
  assert.equal(publishRefusal({ response: { status: 500 }, data: { tests } }), null)
  assert.equal(publishRefusal(new Error('x')), null)
  assert.equal(publishRefusal({ response: { status: 409 }, data: { tests } })?.can_force, false)
})

test('a rule draft becomes the rule the gateway takes', () => {
  const d = (kind, o = {}) => ({ ...emptyDraft(kind), ...o })
  assert.deepEqual(draftToRule(d('row_count', { min: '3', max: '3' })), { kind: 'row_count', min: 3, max: 3 })
  assert.deepEqual(draftToRule(d('row_count', { max: '10' })), { kind: 'row_count', max: 10 })
  assert.equal(draftToRule(d('row_count')), 'ruleNeedsBound')
  assert.equal(draftToRule(d('row_count', { min: '1.5' })), 'ruleRowsNotNumber')
  assert.equal(draftToRule(d('row_count', { min: '-1' })), 'ruleRowsNotNumber')
  assert.deepEqual(draftToRule(d('not_null', { column: ' id ' })), { kind: 'not_null', column: 'id' })
  assert.equal(draftToRule(d('not_null')), 'ruleNeedsColumn')
  assert.deepEqual(draftToRule(d('unique', { columns: 'a, b ,' })), { kind: 'unique', columns: ['a', 'b'] })
  assert.equal(draftToRule(d('unique')), 'ruleNeedsColumns')
  assert.deepEqual(draftToRule(d('accepted_values', { column: 's', values: 'x\n y \n\n' })), { kind: 'accepted_values', column: 's', values: ['x', 'y'] })
  assert.equal(draftToRule(d('accepted_values', { column: 's' })), 'ruleNeedsValues')
  assert.deepEqual(draftToRule(d('range', { column: 'n', min: '0', max: '9.5' })), { kind: 'range', column: 'n', min: 0, max: 9.5 })
  assert.deepEqual(draftToRule(d('range', { column: 'd', min: '2026-01-01' })), { kind: 'range', column: 'd', min: '2026-01-01' })
  assert.equal(draftToRule(d('range', { column: 'n' })), 'ruleNeedsBound')
})

test('a rule goes to a draft and back unchanged', () => {
  for (const r of [
    { kind: 'row_count', min: 2, max: 5 }, { kind: 'not_null', column: 'id' }, { kind: 'unique', columns: ['a', 'b'] },
    { kind: 'accepted_values', column: 's', values: ['x', 'y'] }, { kind: 'range', column: 'n', min: 1 },
  ]) assert.deepEqual(draftToRule(ruleToDraft(r)), r)
})

test('a rule is said in words, with the keys the languages hold', () => {
  const t = (k, n = {}) => `${k}|${JSON.stringify(n)}`
  assert.match(ruleSummary({ kind: 'row_count', min: 3, max: 3 }, t), /sumRowsEqual/)
  assert.match(ruleSummary({ kind: 'row_count', min: 1, max: 3 }, t), /sumRowsBetween/)
  assert.match(ruleSummary({ kind: 'row_count', min: 1 }, t), /sumRowsMin/)
  assert.match(ruleSummary({ kind: 'row_count', max: 1 }, t), /sumRowsMax/)
  assert.match(ruleSummary({ kind: 'not_null', column: 'id' }, t), /sumNotNull/)
  assert.match(ruleSummary({ kind: 'unique', columns: ['a', 'b'] }, t), /"columns":"a, b"/)
  assert.match(ruleSummary({ kind: 'range', column: 'n', max: 4 }, t), /sumRangeMax/)
})

test('the rows go as arrays in the columns order, at most the limit', () => {
  const cols = [{ name: 'a' }, { name: 'b' }]
  assert.deepEqual(rowsAsArrays(cols, [{ b: 2, a: 1 }, { a: 3 }], 10), [[1, 2], [3, null]])
  assert.equal(rowsAsArrays(cols, Array.from({ length: 300 }, () => ({ a: 1, b: 1 })), MAX_TEST_ROWS).length, 200)
})

test("the sources' files are swapped for the test rows in the joins too", () => {
  const ops = [{ type: 'filter', params: {} }, { type: 'join', params: { right: { source: { bucket: 'b', key: 'k2' }, operations: [{ type: 'x', params: { source: 'plain' } }] } } }]
  const out = swapSources(ops, { k2: { bucket: 'tb', key: 'tk2' } })
  assert.deepEqual(out[1].params.right.source, { bucket: 'tb', key: 'tk2' })
  assert.equal(out[1].params.right.operations[0].params.source, 'plain')
  assert.equal(ops[1].params.right.source.key, 'k2') // the original is not touched
})

test('the Tests tab sits beside the preview and holds the panel', () => {
  assert.match(editor, /viewTab = ref<'table' \| 'chart' \| 'report' \| 'tests'>/)
  assert.match(editor, /data-testid="tests-tab"/)
  assert.match(editor, /@click="viewTab = 'tests'"/)
  assert.match(editor, /<FlowTestsPanel\s+v-else-if="viewTab === 'tests'"/)
  assert.match(editor, /:read-only="observerOnly"/)
  assert.match(editor, /:selected-id="selectedId"/)
  assert.match(editor, /input_key: own\.key/)
  assert.match(editor, /swapSources\(operations, byKey\)/)
})

test('the panel: unsaved flow, new/edit/delete only for who may edit, run for everyone', () => {
  assert.match(panel, /v-if="flowId === null"[^>]*data-testid="flow-tests-unsaved"|data-testid="flow-tests-unsaved"/)
  assert.match(panel, /const canChange = computed\(\(\) => !props\.readOnly && props\.flowId !== null\)/)
  assert.match(panel, /v-if="canChange" data-testid="flow-tests-new"/)
  assert.match(panel, /<template v-if="canChange">/)
  assert.match(panel, /confirmAction\(t\('flowTests\.confirmDelete'.*'delete'\)/)
  assert.match(panel, /<HelpMark path="capabilities\/flows#tests-of-a-flow"/)
  assert.match(panel, /readSource\(s\.id, MAX_TEST_ROWS\)/)
  assert.match(panel, /props\.readResult\(f\.nodeId, saved, MAX_TEST_ROWS\)/)
  assert.match(panel, /flowsApi\.updateTest\(saved\.id, \{ expected \}\)/)
  assert.match(panel, /clear_expected: true/)
  assert.match(panel, /props\.selectedId && props\.nodes\.some/)
  assert.match(panel, /flowsApi\.runTests\(props\.flowId, testId\)/)
})

test('the publication window shows the failed tests, and only an administrator may force', () => {
  assert.match(editor, /const refusal = publishRefusal\(e\)/)
  assert.match(editor, /publishRefused\.value = refusal/)
  assert.match(editor, /data-testid="publish-refused"/)
  assert.match(editor, /v-if="publishRefused\.can_force"/)
  assert.match(editor, /flowsApi\.publishFlow\(flowId\.value, publishMessage\.value, force \? forceReason\.value : ''\)/)
  assert.match(editor, /if \(force && !forceReason\.value\.trim\(\)\) return/)
  assert.match(editor, /:disabled="publishing \|\| !forceReason\.trim\(\)"/)
  assert.match(editor, /flowTests\.publishAnyway/)
})

const KEYS = ['tab', 'title', 'helpLabel', 'help', 'saveFirst', 'runAll', 'runOne', 'new', 'empty', 'name', 'node', 'expectations',
  'kind_row_count', 'kind_not_null', 'kind_unique', 'kind_accepted_values', 'kind_range', 'takeExpected', 'noExpected', 'confirmDelete',
  'passed', 'failed', 'found', 'sameAsExpected', 'someFailed', 'allPassed', 'expectedRows', 'sumRowsEqual', 'sumRowsBetween', 'sumRowsMin',
  'sumRowsMax', 'sumNotNull', 'sumUnique', 'sumAccepted', 'sumRangeBetween', 'sumRangeMin', 'sumRangeMax', 'ruleNeedsColumn',
  'ruleNeedsColumns', 'ruleNeedsValues', 'ruleNeedsBound', 'ruleRowsNotNumber', 'publishRefused', 'forceReason', 'cannotForce',
  'publishAnyway', 'tryAgain', 'sourceNoData', 'noTestRows', 'resultTooBig']

test('the five languages have every key the panel and the window use', async () => {
  const used = new Set([...(panel + editor).matchAll(/flowTests\.([A-Za-z_]+)/g)].map((m) => m[1]).filter((k) => !k.endsWith('_')))
  const dyn = /`flowTests\.\$\{r\}`/
  assert.match(panel, dyn)
  for (const l of ['it', 'en', 'fr', 'de', 'es']) {
    const m = (await import(`../i18n/locales/${l}.gen.ts`)).default.flowTests
    for (const k of [...KEYS, ...used]) assert.ok(typeof m?.[k] === 'string' && m[k].length > 0, `${l}.flowTests.${k}`)
  }
})
