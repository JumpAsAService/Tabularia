// The designer's page of a semantic model, what it does when a read or a question fails and what a reader
// is shown (pages/semantic-models/[id].vue), and that every word the designer's files use is in the five
// languages. No screen here.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, readdirSync } from 'node:fs'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const D = await import('../composables/semanticDesign.ts')
const M = await import('../composables/useSemanticModels.ts')
const langs = {
  en: (await import('../i18n/locales/en.gen.ts')).default, it: (await import('../i18n/locales/it.gen.ts')).default,
  fr: (await import('../i18n/locales/fr.gen.ts')).default, de: (await import('../i18n/locales/de.gen.ts')).default,
  es: (await import('../i18n/locales/es.gen.ts')).default,
}
const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8')

const detail = (over = {}) => ({ id: 1, editable: false, published_version: 2, model: { draft: true }, draft_hash: 'h', ...over })
const fakeApi = (d, pub) => {
  const calls = []
  return {
    calls,
    get: async () => d,
    version: async (_id, v) => { calls.push(v); if (pub instanceof Error) throw pub; return { version: v, model: pub } },
  }
}

test('who only reads is shown the published version, never the draft', async () => {
  const api = fakeApi(detail(), { published: true })
  const d = await M.readableDetail(api, 1)
  assert.deepEqual(d.model, { published: true })
  assert.deepEqual(api.calls, [2])
})

test('when the published version cannot be read, the reader gets the error, not the draft', async () => {
  const api = fakeApi(detail(), Object.assign(new Error('x'), { statusCode: 503 }))
  await assert.rejects(M.readableDetail(api, 1), /x/)
})

test('an editor, or a reader of a model never published, reads the detail as it is, with no second read', async () => {
  for (const d of [detail({ editable: true }), detail({ published_version: null })]) {
    const api = fakeApi(d, { published: true })
    assert.equal(await M.readableDetail(api, 1), d)
    assert.deepEqual(api.calls, [])
  }
})

test('a reader has the keys that repeat of the published version, whatever the draft was last checked as', () => {
  const dw = [{ code: 'key_repeats', table: 'a' }]
  const pw = [{ code: 'key_repeats', table: 'b' }]
  const last = { draft: { draft_hash: 'h', warnings: dw }, published: { version: 3, warnings: pw } }
  assert.deepEqual(D.keyWarningsOf(last, 'h', 3, 'modified'), dw)
  assert.deepEqual(D.keyWarningsOf(last, 'h', 3, 'modified', true), dw)
  assert.deepEqual(D.keyWarningsOf(last, 'h', 3, 'modified', false), pw)
  assert.deepEqual(D.keyWarningsOf(last, 'h', 3, 'published', false), pw)
  assert.deepEqual(D.keyWarningsOf(last, 'h', 4, 'modified', false), [])
})

test('a question that was replaced says nothing; one nobody replaced says why, and a moved model is read again', () => {
  const f = (status) => D.classifyFailure({ response: { status }, data: {} }, () => 'words')
  assert.equal(D.askFailureAction(f(409), true), 'ignore')
  assert.equal(D.askFailureAction(f(502), true), 'ignore')
  // not published any more (409), or gone (404): the model is read again
  assert.equal(D.askFailureAction(f(409), false), 'show-and-refresh')
  assert.equal(D.askFailureAction(f(404), false), 'show-and-refresh')
  for (const s of [403, 422, 500, 502, 503, 504]) assert.equal(D.askFailureAction(f(s), false), 'show', String(s))
})

test('polling of a model stops when the model is gone or no longer seen, not on a hiccup', () => {
  assert.equal(D.isFinalFailure({ response: { status: 404 } }), true)
  assert.equal(D.isFinalFailure({ statusCode: 403 }), true)
  for (const s of [500, 502, 503, 504, 409]) assert.equal(D.isFinalFailure({ response: { status: s } }), false, String(s))
  assert.equal(D.isFinalFailure(new Error('network')), false)
})

// ── the words ────────────────────────────────────────────────────────────────

test('every key the designer\'s files use is in the five languages', () => {
  const files = [
    'pages/semantic-models/[id].vue', ...readdirSync(new URL('../components/semantic/', import.meta.url)).map((f) => `components/semantic/${f}`),
    'composables/semanticCanvas.ts', 'composables/semanticDesign.ts', 'composables/useSemanticModels.ts',
  ]
  const used = new Set()
  for (const f of files) {
    const src = read(`../${f}`)
    for (const m of src.matchAll(/(?<![\w.])\$?t\(\s*(['"])([A-Za-z][\w.]*)\1/g)) used.add(m[2])
    for (const m of src.matchAll(/['"`](semantic(?:Designer|Models)\.[A-Za-z_][\w]*)['"`]/g)) used.add(m[1])
  }
  // the keys built from a value: the values are known
  const families = {
    'semanticDesigner.agg_': ['SUM', 'AVG', 'MIN', 'MAX', 'COUNTDISTINCT'],
    'semanticDesigner.level_': D.DATE_LEVELS,
    'semanticDesigner.semiTake_': D.SEMI_TAKES,
    'semanticDesigner.connect_': ['missing', 'same', 'facts', 'cycle', 'duplicate'],
    'semanticDesigner.valueHint_': ['date', 'list', 'one'],
    'semanticDesigner.op_': D.FILTER_OPS.filter((o) => !['=', '!=', '<', '<=', '>', '>='].includes(o)),
  }
  for (const [p, vs] of Object.entries(families)) for (const v of vs) used.add(p + v)
  assert.ok(used.size > 150)
  for (const [lang, cat] of Object.entries(langs)) {
    const missing = [...used].filter((k) => typeof k.split('.').reduce((o, p) => o?.[p], cat) !== 'string')
    assert.deepEqual(missing, [], `${lang}: keys missing`)
  }
})
