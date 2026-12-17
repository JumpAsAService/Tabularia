// Run: npm test
// A semantic model as a JSON file (docs/specs/semantic-model-git.md, step 1): the matching window's rules
// (what may be left out, what is never guessed), the calls, the menus and the five languages.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8')
const I = await import('../composables/semanticImport.ts')
const L = await import('../composables/exploreList.ts')

const cand = (id, name, folder = ['Sample']) => ({ id, name, folder })
const ref = (r, extra = {}) => ({ ref: r, kind: 'datasource', where: [], uses: [], missing: [], columns_known: false, match: null, how: '', candidates: [], ...extra })
const plan = (over = {}) => ({
  name: 'Vendite', description: '', existing: null, engine: null, materialized_clash: null,
  references: [
    ref('datasource:1', { name: 'sales', match: cand(11, 'sales'), how: 'path', candidates: [cand(11, 'sales'), cand(12, 'orders')] }),
    ref('datasource:2', { name: 'perm', role: 'row_rule_permissions', candidates: [cand(21, 'permissions', ['Sample', 'Security'])] }),
    ref('folder:3', { kind: 'folder', name: 'Models', role: 'materialized', match: cand(31, 'Models'), how: 'path', candidates: [cand(31, 'Models'), cand(32, 'Other')] }),
  ],
  ...over,
})
const words = { found: (n) => `found: ${n}`, choose: 'Choose…', leaveLive: 'Leave live' }

test('each reference starts from what the plan found, and none where it found nothing', () => {
  assert.deepEqual(I.initialChoice(plan()), { 'datasource:1': 11, 'datasource:2': I.IMPORT_NONE, 'folder:3': 31 })
})

test('the picker offers what was found first, the other candidates, and the way out of its kind', () => {
  const p = plan()
  const sales = I.importOptionsOf(p.references[0], words)
  assert.deepEqual(sales.map((o) => o.label), ['found: sales (Sample)', 'orders'])
  assert.equal(sales[0].value, 11)
  // a datasource not found: «choose…», and never a way to leave it out
  assert.deepEqual(I.importOptionsOf(p.references[1], words).map((o) => o.value), [21, I.IMPORT_NONE])
  assert.equal(I.importOptionsOf(p.references[1], words).at(-1).label, 'Choose…')
  // the materialized folder may be left live
  const folder = I.importOptionsOf(p.references[2], words)
  assert.deepEqual(folder.map((o) => o.value), [31, 32, I.IMPORT_NONE])
  assert.equal(folder.at(-1).label, 'Leave live')
  assert.ok(!sales.some((o) => o.value === I.IMPORT_NONE))
})

test('a datasource must be chosen, the materialized folder need not', () => {
  const p = plan()
  const c = I.initialChoice(p)
  assert.deepEqual(I.unmatched(p, c).map((r) => r.ref), ['datasource:2'])
  assert.equal(I.canImport(p, c, 'new'), false)
  c['datasource:2'] = 21
  assert.equal(I.canImport(p, c, 'new'), true)
  // leaving the folder is allowed, and says the draft will be live
  assert.equal(I.leftLive(p, c), false)
  c['folder:3'] = I.IMPORT_NONE
  assert.equal(I.canImport(p, c, 'new'), true)
  assert.equal(I.leftLive(p, c), true)
  // a facts datasource left out is not
  c['datasource:1'] = I.IMPORT_NONE
  assert.equal(I.canImport(p, c, 'new'), false)
})

test('a row rule\'s permissions are marked, and have no way out', () => {
  const p = plan()
  assert.equal(I.isPermissions(p.references[1]), true)
  assert.equal(I.isPermissions(p.references[0]), false)
  assert.ok(!I.importOptionsOf(p.references[1], words).some((o) => o.label === 'Leave live'))
})

test('the matches sent are the chosen ids, null for none', () => {
  const p = plan()
  const c = { ...I.initialChoice(p), 'datasource:2': 21, 'folder:3': I.IMPORT_NONE }
  assert.deepEqual(I.matchesOf(p, c), { 'datasource:1': 11, 'datasource:2': 21, 'folder:3': null })
})

test('replacing a draft says what would be lost, and sends the hash the plan showed', () => {
  const none = plan()
  assert.equal(I.replaceLoss(none), null)
  assert.equal(I.canImport(none, { ...I.initialChoice(none), 'datasource:2': 21 }, 'replace_draft'), false)
  const withExisting = (e) => plan({ existing: { id: 7, published: true, draft_hash: 'abc', draft_changed: true, ...e } })
  assert.equal(I.replaceLoss(withExisting({})), 'changes')
  assert.equal(I.replaceLoss(withExisting({ draft_changed: false })), 'same')
  assert.equal(I.replaceLoss(withExisting({ published: false })), 'never')
  const p = withExisting({})
  const c = { ...I.initialChoice(p), 'datasource:2': 21 }
  assert.equal(I.canImport(p, c, 'replace_draft'), true)
  const body = I.importBody(p, c, 'replace_draft', { f: 1 }, 'a.json')
  assert.deepEqual(body, { file: { f: 1 }, file_name: 'a.json', mode: 'replace_draft', model_id: 7, base_hash: 'abc', matches: I.matchesOf(p, c) })
  // a new model carries neither
  assert.deepEqual(Object.keys(I.importBody(p, c, 'new', {}, 'a.json')).sort(), ['file', 'file_name', 'matches', 'mode'])
})

test('the columns a matched datasource lacks are warned per datasource, and follow the datasource chosen', () => {
  const p = plan()
  p.references[0].columns_known = true
  p.references[0].missing = ['cost']
  const c = I.initialChoice(p)
  assert.deepEqual(I.withMissingColumns(p, c).map((r) => r.ref), ['datasource:1'])
  // a datasource not chosen has nothing to be missing, and one whose columns are unknown is not guessed
  c['datasource:1'] = I.IMPORT_NONE
  assert.deepEqual(I.withMissingColumns(p, c), [])
  const again = plan()
  again.references[0].columns_known = true
  again.references[0].missing = []
  const merged = I.withColumnsOf(p, again)
  assert.deepEqual(merged.references[0].missing, [])
  assert.equal(merged.references[0].match.id, 11) // what the person was offered stays
})

test('a table another model writes starts the folder as «leave it live», and is warned only while a folder is chosen', () => {
  const clash = { name: 'Vendite table', reason: 'datasource', model: 'Writer' }
  const p = plan({ materialized_clash: clash })
  const c = I.initialChoice(p)
  assert.equal(c['folder:3'], I.IMPORT_NONE) // found, and still proposed live
  assert.equal(c['datasource:1'], 11) // the others are as found
  assert.equal(I.clashOf(p, c), null)
  c['folder:3'] = 31
  assert.deepEqual(I.clashOf(p, c), clash)
  assert.equal(I.canImport(p, { ...c, 'datasource:2': 21 }, 'new'), true) // confirming is allowed
  assert.equal(I.initialChoice(plan())['folder:3'], 31)
  // the next plan's clash replaces the old one
  assert.equal(I.withColumnsOf(p, plan()).materialized_clash, null)
  const dialog = read('../components/semantic/SemanticImportDialog.vue')
  assert.match(dialog, /data-clash/)
  assert.match(dialog, /matchesOf\(plan\.value, choice\), replacing\(\)/)
})

test('an engine that cannot be used is warned, not refused', () => {
  assert.equal(I.engineWarning(plan()), null)
  assert.equal(I.engineWarning(plan({ engine: { name: 'duckdb', available: true, usable: ['duckdb'] } })), null)
  assert.deepEqual(I.engineWarning(plan({ engine: { name: 'clickhouse', available: false, usable: ['duckdb'] } })), { name: 'clickhouse', usable: ['duckdb'] })
})

test('the calls reach the gateway routes', () => {
  const api = read('../composables/useSemanticModels.ts')
  assert.match(api, /`\/semantic-models\/\$\{id\}\/export`/)
  assert.match(api, /\.tabularia-semantic-model\.json/)
  assert.match(api, /`\/projects\/\$\{projectId\}\/semantic-models\/import\/plan`/)
  assert.match(api, /`\/projects\/\$\{projectId\}\/semantic-models\/import`/)
  assert.match(api, /query: \{ version \}/)
})

test('the export command is in the model\'s row menu, and the import in the New menu and the empty folder', () => {
  assert.ok(L.rowActions({ kind: 'semantic' }).some((a) => a.id === 'exportJson'))
  assert.ok(!L.rowActions({ kind: 'bayes' }).some((a) => a.id === 'exportJson'))
  const browser = read('../components/ProjectBrowser.vue')
  assert.match(browser, /case 'exportJson': exportJsonOf\(r\)/)
  assert.match(browser, /r\.kind === 'semantic'\) await semanticApi\.exportFile\(r\.id, r\.name\)/)
  assert.equal((browser.match(/@click="pickSemanticFile"/g) ?? []).length, 2)
  assert.match(browser, /semanticApi\.planImport\(projectId, parsed\)/)
  assert.match(browser, /navigateTo\(`\/semantic-models\/\$\{id\}`\)/)
  assert.match(browser, /<SemanticImportDialog/)
})

test('the designer exports the draft or a version', () => {
  const page = read('../pages/semantic-models/[id].vue')
  assert.match(page, /async function exportFile\(version\?: number\)/)
  assert.match(page, /api\.exportFile\(id, m\.name, version \?\? \(editable\.value \? undefined : m\.published_version \?\? undefined\)\)/)
  assert.match(page, /data-export-version @click="exportFile\(v\.version\)"/)
  assert.match(page, /data-export/)
})

test('the window asks the plan again after a choice and never imports with a datasource missing', () => {
  const dialog = read('../components/semantic/SemanticImportDialog.vue')
  assert.match(dialog, /api\.planImport\(props\.projectId, props\.file, matchesOf\(plan\.value, choice\), replacing\(\)\)/)
  assert.match(dialog, /:disabled="busy \|\| !ready"/)
  assert.match(dialog, /importBody\(plan\.value, choice, mode\.value, props\.file, props\.fileName\)/)
  assert.match(dialog, /error\.value = errMessage\(e\)/)
  assert.match(dialog, /data-permissions/)
  assert.match(dialog, /type="radio" value="replace_draft"/)
})

const KEYS = ['title', 'nameTaken', 'asNew', 'asReplace', 'loss_never', 'loss_changes', 'loss_same', 'referencesTitle', 'referencesHint', 'colKind', 'colInFile', 'colHere',
  'kind_datasource', 'kind_folder', 'found', 'choose', 'leaveLive', 'usedIn', 'permissionsNote', 'clash_datasource', 'clash_origin', 'clash_unseen', 'pickFor', 'mustChoose', 'mustChoosePermissions', 'willBeLive',
  'missingColumns', 'liveNote', 'verifyNote', 'engineWarn', 'engineUsable', 'draftNote', 'stillToChoose', 'cancel', 'import', 'done', 'doneReplaced', 'notJson',
  'menuImport', 'menuExport', 'exportTitle', 'exportDraftTitle', 'exportVersion', 'exportVersionTitle']
for (const lang of ['it', 'en', 'fr', 'de', 'es']) {
  test(`the ${lang} messages carry the semantic import keys`, () => {
    const src = read(`../i18n/locales/${lang}.gen.ts`)
    const block = src.slice(src.indexOf('  "semanticImport": {'), src.indexOf('  "semanticModels": {'))
    for (const k of KEYS) assert.match(block, new RegExp(`"${k}":`), `${lang}: ${k}`)
    // every {placeholder} of the English text is in the translation
    const en = read('../i18n/locales/en.gen.ts')
    const enBlock = en.slice(en.indexOf('  "semanticImport": {'), en.indexOf('  "semanticModels": {'))
    for (const k of KEYS) {
      const want = (enBlock.match(new RegExp(`"${k}": "([^\\n]*)",?\\n`)) ?? [])[1] ?? ''
      const got = (block.match(new RegExp(`"${k}": "([^\\n]*)",?\\n`)) ?? [])[1] ?? ''
      for (const [, name] of want.matchAll(/\{(\w+)\}/g)) assert.ok(got.includes(`{${name}}`), `${lang}: ${k} lacks {${name}}`)
    }
  })
}
