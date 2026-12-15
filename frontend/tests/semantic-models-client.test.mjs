// The semantic models in Explore, the search, the recent objects, the trash and the audit page:
// where a model opens, what its row offers, the labels of its states, and that the audit page
// names every action the gateway writes (api/semantic_models.go).
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const L = await import('../composables/exploreList.ts')
const S = await import('../composables/useSearch.ts')
const M = await import('../composables/useSemanticModels.ts')
const langs = {
  en: (await import('../i18n/locales/en.gen.ts')).default, it: (await import('../i18n/locales/it.gen.ts')).default,
  fr: (await import('../i18n/locales/fr.gen.ts')).default, de: (await import('../i18n/locales/de.gen.ts')).default,
  es: (await import('../i18n/locales/es.gen.ts')).default,
}
const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8')

test('a model opens its page from the recent objects and from a search hit', () => {
  assert.equal(L.objectTarget('semantic', 7), '/semantic-models/7')
  assert.equal(S.searchHitTarget({ kind: 'semantic_model', id: 7, name: 'm', project_id: 1, project_name: 'f', detail: '' }), '/semantic-models/7')
})

test('a model\'s row has no favourite, and its lineage is the graph\'s \'semantic\'', () => {
  const ids = L.rowActions({ kind: 'semantic' }).map((a) => a.id)
  assert.ok(!ids.includes('favourite'))
  assert.equal(L.lineageType('semantic'), 'semantic')
})

test('the state of a model is read as a key of the catalogs', () => {
  assert.equal(M.semanticStateKey('published'), 'semanticModels.state_published')
  assert.equal(M.semanticStateKey('modified'), 'semanticModels.state_modified')
  assert.equal(M.semanticStateKey('draft'), 'semanticModels.state_draft')
  assert.equal(M.semanticStateKey('weird'), 'semanticModels.state_draft')
  assert.equal(M.semanticStateKey(null), 'semanticModels.state_draft')
})

test('the problems of a refused model are the ones the gateway lists, and only those', () => {
  const p = [{ path: 'tables[0]', message: 'x' }]
  assert.deepEqual(M.semanticProblems({ data: { detail: 'd', problems: p } }), p)
  assert.deepEqual(M.semanticProblems({ data: { detail: 'd' } }), [])
  assert.deepEqual(M.semanticProblems(null), [])
})

test('every language names the states, the page, the kind and the audit actions', () => {
  const keys = [
    ['semanticModels', ['title', 'state_draft', 'state_published', 'state_modified', 'publish', 'restore', 'versionsTitle', 'restoreConfirm', 'problemsTitle']],
    ['projectBrowser', ['kind_semantic', 'newSemanticModelButton', 'newSemanticModelName', 'confirmDeleteSemanticModel', 'semanticModelDeleted']],
    ['globalSearch', ['kind_semantic_model']],
    ['audit', ['Create', 'Update', 'Publish', 'Restore', 'Delete', 'Query', 'Run', 'Schedule'].map((a) => `semanticModel${a}Action`)],
  ]
  for (const [lang, cat] of Object.entries(langs)) {
    for (const [ns, names] of keys) for (const k of names) {
      assert.equal(typeof cat[ns]?.[k], 'string', `${lang}: ${ns}.${k}`)
      assert.notEqual(cat[ns][k].trim(), '', `${lang}: ${ns}.${k}`)
    }
    assert.equal(typeof cat.trash?.kind?.semantic_model, 'string', `${lang}: trash.kind.semantic_model`)
  }
  assert.notEqual(langs.en.semanticModels.state_draft, langs.it.semanticModels.state_draft)
})

test('the audit page labels every action the gateway writes for a model', () => {
  const page = read('../pages/audit.vue')
  for (const a of ['create', 'update', 'publish', 'restore', 'import', 'export', 'delete', 'query', 'run', 'schedule']) {
    assert.match(page, new RegExp(`'semantic_model\\.${a}': \\{ icon: Cuboid, color: u\\.\\w+, label: t\\('audit\\.semanticModel${a[0].toUpperCase()}${a.slice(1)}Action'\\) \\}`), a)
  }
})

test('Explore lists the models of a folder through the client, one request for the list', () => {
  const page = read('../components/ProjectBrowser.vue')
  assert.match(page, /settle\(semanticApi\.listByProject\(id\)\)/)
  assert.match(read('../composables/useSemanticModels.ts'), /`\/projects\/\$\{projectId\}\/semantic-models`/)
})

test('the trash knows the kind and maps it to the Explore kind', () => {
  assert.match(read('../composables/useTrash.ts'), /semantic_model: 'semantic'/)
  assert.match(read('../components/trash/kindIcon.ts'), /semantic_model: Cuboid/)
})

test('a run\'s line: its rows only when they are told, a group before a schedule, the version written', () => {
  const words = (key, values, plural) => `${key}${plural == null ? '' : `#${plural}`}${JSON.stringify(values)}`
  const fmt = { count: (n) => String(n), dateTime: (s) => s || '?' }
  const run = { run_id: 1, status: 'SUCCESS', trigger_type: 'manual', started_at: 's', finished_at: 'f', error: null,
    launched_by: 'a@x', rows: 3, datasource_id: 9, parent_run_id: null, version: 2, warnings: [] }
  assert.equal(M.semanticRunLine(run, words, fmt),
    'semanticDesigner.runOk#3{"when":"f","rows":"3"} · semanticDesigner.runByPerson{"who":"a@x"} · v2')
  // rows hidden from whoever does not read the datasource: not «no rows»
  const hidden = M.semanticRunLine({ ...run, rows: null }, words, fmt)
  assert.ok(hidden.startsWith('semanticDesigner.runOkUncounted{"when":"f"}'), hidden)
  // a group's cell, the group run by its schedule: the group's
  assert.ok(M.semanticRunLine({ ...run, trigger_type: 'schedule', parent_run_id: 4 }, words, fmt).includes('semanticDesigner.runByGroup'))
  assert.ok(M.semanticRunLine({ ...run, trigger_type: 'schedule' }, words, fmt).includes('semanticDesigner.runBySchedule'))
  assert.equal(M.semanticRunLine({ ...run, status: 'STARTED', version: null, launched_by: null }, words, fmt), 'semanticDesigner.runRunning{}')
  for (const [lang, cat] of Object.entries(langs)) {
    for (const key of ['runOk', 'runOkUncounted', 'runKo', 'runRunning', 'runByGroup', 'runBySchedule', 'runByPerson']) {
      assert.ok(cat.semanticDesigner[key], `${lang}: semanticDesigner.${key}`)
    }
  }
})

test('the next runs of the home show a model\'s schedule with its own icon', () => {
  assert.match(read('../components/home/HomeNextRuns.vue'), /semantic: Cuboid/)
})
