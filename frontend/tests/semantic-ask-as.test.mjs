// «Ask as», who writes a row rule's permissions, the mode of a published model in the lists, the hash a
// publication sends, and what the page does when it may no longer edit: the pure parts, no screen here.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const D = await import('../composables/semanticDesign.ts')
const M = await import('../composables/useSemanticModels.ts')

const model = (over = {}) => ({ facts: { alias: 'sales', datasource_id: 1 }, tables: [], attributes: [{ name: 'Regione', table: 'sales', column: 'region' }], measures: [{ name: 'Ricavi', expression: 'SUM([sales.amount])' }], ...over })
const withRule = () => model({ row_rules: [{ attribute: 'Regione', permissions: { datasource_id: 5, who: 'utente', value: 'regione' } }] })
const question = { rows: ['Regione'], values: ['Ricavi'], filters: [], sort: null }
const columnType = () => 'String'

test('a question asked as a person sends their id, as a group the group\'s, and as oneself nothing', () => {
  const opts = { version: 'draft' }
  assert.deepEqual(D.buildAsk(question, model(), columnType, { ...opts, as: { kind: 'user', id: 7, label: 'a@x.it' } }).as, { user_id: 7 })
  assert.deepEqual(D.buildAsk(question, model(), columnType, { ...opts, as: { kind: 'group', id: 3, label: 'analisti' } }).as, { group_id: 3 })
  assert.ok(!('as' in D.buildAsk(question, model(), columnType, { ...opts, as: null })))
  assert.ok(!('as' in D.buildAsk(question, model(), columnType, opts)))
})

test('«ask as» is offered only to whoever edits a model that has row rules', () => {
  assert.equal(D.askAsOffered(withRule(), true), true)
  assert.equal(D.askAsOffered(withRule(), false), false)
  assert.equal(D.askAsOffered(model(), true), false)
  assert.equal(D.askAsOffered(model({ row_rules: [] }), true), false)
})

test('the writers of the permissions are one line of names, groups first, and what was not named is counted', () => {
  const line = D.writersLine({
    people: [{ id: 1, email: 'a@x.it', full_name: 'Anna Rossi' }, { id: 2, email: 'b@x.it', full_name: ' ' }],
    groups: [{ id: 9, name: 'payroll' }], more: 4,
  })
  assert.deepEqual(line, { names: ['payroll', 'Anna Rossi', 'b@x.it'], more: 4 })
})

test('a refusal makes the page read-only, and nothing else does', () => {
  const said = () => 'x'
  const fail = (statusCode, data) => D.classifyFailure({ statusCode, data }, said)
  assert.equal(D.lostEditing(fail(403)), true)
  for (const code of [404, 409, 422, 500, 503]) assert.equal(D.lostEditing(fail(code, {})), false, String(code))
})

test('the cells of a flow group may name only the models published as materialized', () => {
  const m = (id, published_version, mode) => ({ id, published_version, mode })
  const got = M.semanticMaterializedModels([m(1, null, null), m(2, 1, 'live'), m(3, 2, 'materialized'), m(4, null, 'materialized')])
  assert.deepEqual(got.map((x) => x.id), [3])
})

test('a publication sends the hash of the draft that was looked at, and none when there is none', async () => {
  const calls = []
  globalThis.useApiClient = () => ({ apiFetch: async (url, opts) => { calls.push([url, opts]); return {} } })
  M.useSemanticModels().publish(4, 'abc')
  M.useSemanticModels().publish(4)
  await Promise.resolve()
  assert.deepEqual(calls[0], ['/semantic-models/4/publish', { method: 'POST', body: { base_hash: 'abc' } }])
  assert.deepEqual(calls[1], ['/semantic-models/4/publish', { method: 'POST' }])
})

test('the page retries a failed first read, sends the hash with a publication and goes read-only on a refusal', async () => {
  const { readFileSync } = await import('node:fs')
  const page = readFileSync(new URL('../pages/semantic-models/[id].vue', import.meta.url), 'utf8')
  assert.match(page, /data-retry @click="retry"/)
  assert.match(page, /api\.publish\(id, baseHash\.value\)/)
  assert.match(page, /noteRefusal\(f\)/)
  assert.match(page, /data-lost-edit/)
})

test('a page that lost the right to edit asks nothing, and the search of «ask as» closes back onto «Change»', async () => {
  const { readFileSync } = await import('node:fs')
  const page = readFileSync(new URL('../pages/semantic-models/[id].vue', import.meta.url), 'utf8')
  // the question is made over the draft: after a refusal it would go to the published version, which may lack its attributes
  assert.match(page, /if \(lostEdit\.value\) return/)
  const askAs = readFileSync(new URL('../components/semantic/SmAskAs.vue', import.meta.url), 'utf8')
  assert.match(askAs, /ref="changeButton"/)
  assert.match(askAs, /changeButton\.value\?\.focus\(\)/)
  assert.doesNotMatch(askAs, /open = false"/, 'every way out of the search goes through close(), which gives the focus back')
})

test('the catalog reads its datasources again with «Refresh», and nothing is joined behind the person back', async () => {
  const { readFileSync } = await import('node:fs')
  const catalog = readFileSync(new URL('../components/semantic/SmCatalog.vue', import.meta.url), 'utf8')
  assert.match(catalog, /@click="emit\('refresh'\)"/)
  assert.match(catalog, /:disabled="refreshing"/)
  const page = readFileSync(new URL('../pages/semantic-models/[id].vue', import.meta.url), 'utf8')
  assert.match(page, /@refresh="refreshDatasources"/)
  const fn = page.slice(page.indexOf('async function refreshDatasources'), page.indexOf('const showDb'))
  assert.match(fn, /dsApi\.list\(\)/)
  assert.doesNotMatch(page, /guess/i, 'no join is guessed any more')
})
