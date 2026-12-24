// Run: npm test
// A flow's draft and published version: the call, the button and window in the editor, the three
// states, the marks in the lists, the disabled buttons for a flow never published, the marked
// versions, the five languages. Sources read as text, as the other tests do.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8')
const flows = read('../composables/useFlows.ts')
const editor = read('../components/FlowEditor.vue')
const toolbar = read('../components/ui/Toolbar.vue')
const flowsPage = read('../pages/flows.vue')
const browser = read('../components/ProjectBrowser.vue')

test('publishFlow posts the message to the gateway and the types carry the new fields', () => {
  assert.match(flows, /publishFlow/)
  assert.match(flows, /`\/flows\/\$\{id\}\/publish`/)
  assert.match(flows, /\{ message: message\.trim\(\) \}/)
  for (const f of ['published_version', 'published_at', 'has_unpublished_changes', 'published_by_name', 'publish_message', 'is_published']) {
    assert.match(flows, new RegExp(f))
  }
})

test('the editor has the Publish button, enabled for a saved flow that the person may edit', () => {
  assert.match(toolbar, /data-testid="publish-button"/)
  assert.match(toolbar, /!props\.canPublish/)
  assert.match(toolbar, /flowPublish\.button/)
  assert.match(toolbar, /v-if="!readOnly && !gitManaged" data-testid="publish-button"/)
  assert.match(editor, /@publish="startPublish"/)
  assert.match(editor, /const canPublish = computed\(\(\) => !observerOnly\.value && flowId\.value !== null\)/)
})

test('publishing saves first, stops if the save fails, then asks for the message', () => {
  assert.match(editor, /if \(dirty\.value && !\(await saveFlow\(\)\)\) return/)
  assert.match(editor, /function saveFlow\(\): Promise<boolean>/)
  assert.match(editor, /<Modal :open="publishOpen"/)
  assert.match(editor, /flowPublish\.messageLabel/)
  assert.match(editor, /maxlength="500"/)
  assert.match(editor, /flowsApi\.publishFlow\(flowId\.value, publishMessage\.value, /)
  assert.match(editor, /toast\.success\(t\('flowPublish\.published'/)
})

test('the three states beside the name follow the loads and the saves', () => {
  assert.match(toolbar, /props\.publishedVersion == null \? 'never' : props\.hasUnpublished \? 'changes' : 'published'/)
  for (const k of ['statePublished', 'stateChanges', 'stateNever']) assert.match(toolbar, new RegExp(`flowPublish\\.${k}`))
  assert.match(toolbar, /<HelpMark path="capabilities\/flows#draft-and-published-version"/)
  assert.match(editor, /adoptPublishState\(await flowsApi\.update\(/)
  assert.match(editor, /adoptPublishState\(f\)/)
  assert.match(editor, /f\.has_unpublished_changes \?\? true/)
})

test('the lists mark the flows never published or with unpublished changes', () => {
  assert.match(flowsPage, /publishMark\(f\)/)
  assert.match(flowsPage, /flowPublish\.neverShort/)
  assert.match(flowsPage, /flowPublish\.unpublishedShort/)
  assert.match(browser, /r\.raw\.published_version === null/)
  assert.match(browser, /r\.raw\.has_unpublished_changes/)
  assert.match(browser, /flowPublish\.neverShort/)
  assert.match(browser, /flowPublish\.unpublishedShort/)
})

test('Run and Schedule of a flow never published are disabled with the reason', () => {
  assert.match(flowsPage, /const neverPublished = \(f: FlowSummary\) => f\.published_version === null/)
  assert.match(flowsPage, /:disabled="runningProd\.has\(f\.id\) \|\| neverPublished\(f\)"/)
  assert.match(flowsPage, /:disabled="neverPublished\(f\)"/)
  assert.equal((flowsPage.match(/flowPublish\.publishFirst/g) ?? []).length, 3) // two tooltips and the hidden text they point to
  // a 409 from the server still reaches the person
  assert.match(flowsPage, /toast\.error\(errMessage\(e\)\)/)
})

test('the versions mark the running one and show who published, when and why', () => {
  assert.match(flowsPage, /v\.is_published/)
  assert.match(flowsPage, /flowPublish\.running/)
  assert.match(flowsPage, /v\.published_at/)
  assert.match(flowsPage, /v\.published_by_name/)
  assert.match(flowsPage, /v\.publish_message/)
})

const KEYS = ['statePublished', 'stateChanges', 'stateNever', 'helpLabel', 'help', 'button', 'buttonTitle', 'saveFirst',
  'dialogTitle', 'dialogBody', 'messageLabel', 'messagePlaceholder', 'cancel', 'confirm', 'published', 'neverShort',
  'neverTitle', 'unpublishedShort', 'unpublishedTitle', 'publishFirst', 'running', 'publishedTag', 'publishedBy']

test('the five languages have every key', async () => {
  for (const l of ['it', 'en', 'fr', 'de', 'es']) {
    const m = (await import(`../i18n/locales/${l}.gen.ts`)).default.flowPublish
    for (const k of KEYS) assert.ok(typeof m?.[k] === 'string' && m[k].length > 0, `${l}.flowPublish.${k}`)
  }
})
