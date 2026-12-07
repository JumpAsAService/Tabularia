// Run: npm test
// A flow as a JSON file: the three calls, the export choices, the import window and the
// «to fix» warning on the nodes of an imported flow. Sources read as text, as the other tests do.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8')
const flows = read('../composables/useFlows.ts')
const browser = read('../components/ProjectBrowser.vue')
const flowsPage = read('../pages/flows.vue')
const dialog = read('../components/FlowImportDialog.vue')
const editor = read('../components/FlowEditor.vue')
const panel = read('../components/ui/NodePanel.vue')
const L = await import('../composables/exploreList.ts')

test('the three calls reach the gateway routes', () => {
  assert.match(flows, /exportFlowFile/)
  assert.match(flows, /`\/flows\/\$\{id\}\/export`/)
  assert.match(flows, /\.tabularia-flow\.json/)
  assert.match(flows, /planFlowImport/)
  assert.match(flows, /`\/projects\/\$\{projectId\}\/flows\/import\/plan`/)
  assert.match(flows, /body: \{ file \}/)
  assert.match(flows, /importFlow/)
  assert.match(flows, /`\/projects\/\$\{projectId\}\/flows\/import`/)
})

test('the export choice in Flows and the row command in Explore', () => {
  assert.match(flowsPage, /exportFlowJson\(exportMenuFlow\)/)
  assert.match(flowsPage, /flowImport\.exportTitle/)
  assert.match(flowsPage, /flowImport\.exportHint/)
  assert.deepEqual(L.rowActions({ kind: 'flow' }).map((a) => a.id).filter((a) => a === 'exportJson'), ['exportJson'])
  assert.ok(!L.rowActions({ kind: 'datasource' }).some((a) => a.id === 'exportJson'))
  assert.ok(!L.rowActions({ kind: 'flow', locked: true }).some((a) => a.id === 'exportJson'))
  assert.match(browser, /exportJson: 'flowImport\.menuExport'/)
  assert.match(browser, /case 'exportJson': exportFlowJson\(r\)/)
})

test('«Import a flow…» is in the folder\'s New menu and in the empty folder', () => {
  assert.equal((browser.match(/@click="pickFlowFile"/g) ?? []).length, 2)
  assert.match(browser, /type="file" accept="\.json,application\/json"/)
  assert.match(browser, /JSON\.parse\(await f\.text\(\)\)/)
  assert.match(browser, /flowImport\.notJson/)
  assert.match(browser, /planFlowImport\(projectId, parsed\)/)
  assert.match(browser, /navigateTo\(`\/editor\?flow=\$\{id\}`\)/)
})

test('the matching window: found, candidates, leave to fix, new or version', () => {
  assert.match(dialog, /flowImport\.found/)
  assert.match(dialog, /flowImport\.leaveToFix/)
  assert.match(dialog, /r\.match \? r\.match\.id : FIX/)
  assert.match(dialog, /existing_flow_id != null/)
  assert.match(dialog, /type="radio" value="new"/)
  assert.match(dialog, /type="radio" value="version"/)
  assert.match(dialog, /mode: props\.plan\.existing_flow_git_managed \? 'new' : mode\.value/)
  assert.match(dialog, /flow_id: props\.plan\.existing_flow_id/)
  assert.match(dialog, /matches\[r\.ref\]/)
  assert.match(dialog, /plan\.uploads/)
  assert.match(dialog, /:disabled="busy"/)
  assert.match(dialog, /error\.value = errMessage\(e\)/)
  assert.match(dialog, /' › '/)
})

test('a node with importMissing shows the warning, and choosing an object clears it', () => {
  for (const n of ['SourceNode', 'OutputNode', 'RefreshNode', 'RunFlowNode', 'ScriptNode', 'ContainerNode', 'BayesModelNode']) {
    assert.match(read(`../components/nodes/${n}.vue`), /<ImportMissing :missing="data\.importMissing"/, n)
  }
  const warn = read('../components/nodes/ImportMissing.vue')
  assert.match(warn, /AlertTriangle/)
  assert.match(warn, /flowImport\.missingUpload/)
  assert.match(panel, /<ImportMissing v-if="node\?\.data\?\.importMissing"/)
  assert.match(editor, /importMissingResolved\(current, patch\)/)
  assert.match(read('../composables/flowEditorRules.ts'), /IMPORT_REF_KEYS/)
  assert.match(editor, /importMissing: undefined/)
  // the upload into a source clears it too
  assert.match(editor, /datasourceId: null,[^\n]*\n\s*importMissing: undefined/)
})

for (const lang of ['it', 'en', 'fr', 'de', 'es']) {
  test(`the ${lang} messages carry the flow import keys`, () => {
    const src = read(`../i18n/locales/${lang}.gen.ts`)
    assert.match(src, /"flowImport": \{/)
    const keys = ['title', 'asNew', 'asVersion', 'found', 'leaveToFix', 'uploadsTitle', 'cancel', 'import', 'done', 'doneVersion', 'notJson', 'menuExport', 'menuImport', 'exportTitle', 'exportHint', 'missingRef', 'missingUpload']
    for (const k of ['datasource', 'flow', 'connection', 'folder', 'environment', 'registry', 'saved_script', 'bayes_model']) keys.push(`kind_${k}`, `kindThe_${k}`)
    for (const k of keys) assert.match(src, new RegExp(`"${k}":`), `${lang}: ${k}`)
  })
}
