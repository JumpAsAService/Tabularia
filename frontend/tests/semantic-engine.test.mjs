// The model's engine (docs/specs/semantic-models.md, «The engine»): the choice kept in the model's `engine`, the
// choices offered (the default, the SQL engines the administrator allows, the model's own when turned off) and the
// words in the five languages.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const D = await import('../composables/semanticDesign.ts')
const langs = {
  en: (await import('../i18n/locales/en.gen.ts')).default, it: (await import('../i18n/locales/it.gen.ts')).default,
  fr: (await import('../i18n/locales/fr.gen.ts')).default, de: (await import('../i18n/locales/de.gen.ts')).default,
  es: (await import('../i18n/locales/es.gen.ts')).default,
}

const catalog = [
  { id: 'polars', label: 'Polars', available: true },
  { id: 'duckdb', label: 'DuckDB', available: true },
  { id: 'chdb', label: 'chDB', available: true, disabled_by_admin: true },
  { id: 'clickhouse', label: 'ClickHouse', available: false },
  { id: 'bigquery', label: 'BigQuery', available: true },
]
const words = { byDefault: 'default', unavailable: (l) => `${l} (off)` }

test('the engine is kept in the model, and the default is no key at all', () => {
  const m = D.setEngine(D.emptyModel(), 'chdb')
  assert.equal(m.engine, 'chdb')
  const back = D.setEngine(m, null)
  assert.equal('engine' in back, false)
  assert.equal(D.emptyModel().engine, undefined)
})

test('the choices are the default and the SQL engines that can be used, never Polars', () => {
  assert.deepEqual(D.engineChoices(catalog, undefined, words).map((o) => o.value), [null, 'duckdb', 'bigquery'])
})

test('an engine the model names that is turned off stays shown, and said so', () => {
  const got = D.engineChoices(catalog, 'chdb', words)
  assert.deepEqual(got.map((o) => o.value), [null, 'duckdb', 'bigquery', 'chdb'])
  assert.equal(got.at(-1).label, 'chDB (off)')
})

test('the words of the engine choice are in the five languages', () => {
  for (const [lang, bundle] of Object.entries(langs)) {
    for (const key of ['engine', 'engineDefault', 'engineUnavailable', 'engineHelp']) {
      assert.ok(bundle.semanticDesigner[key], `${lang}: semanticDesigner.${key}`)
    }
    assert.match(bundle.semanticDesigner.engineUnavailable, /\{engine\}/, lang)
  }
})
