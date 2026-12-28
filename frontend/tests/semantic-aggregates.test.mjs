// The designer's aggregates (docs/specs/semantic-models.md, «Aggregates»): the edits of the model's `aggregates`, what
// follows a rename or a removal, where their problems are shown, what the designer says of each (written for the
// published version or not) and the words in the five languages.
// Run: npm test
import { readFileSync } from 'node:fs'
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

const base = () => {
  let m = D.setFacts(D.emptyModel(), 41, 'sales')
  m = D.addAttribute(m, { table: 'sales', column: 'region', name: 'Area' })
  m = D.addAttribute(m, { table: 'sales', column: 'day', name: 'Giorno', dates: true })
  return { ...m, hierarchies: [] }
}

test('an aggregate is added with a name of its own, edited in place and removed; a model with none has no key', () => {
  let m = D.addAggregate(base(), 'Aggregate', ['Area'])
  m = D.addAggregate(m, 'Aggregate')
  assert.deepEqual(D.aggregatesOf(m).map((a) => a.name), ['Aggregate', 'Aggregate 2'])
  m = D.patchAggregate(m, 1, { grain: ['Area', 'Giorno.year'] })
  assert.deepEqual(D.aggregatesOf(m)[1].grain, ['Area', 'Giorno.year'])
  assert.deepEqual(D.aggregatesOf(m)[0].grain, ['Area'], 'the other is untouched')
  m = D.removeAggregate(D.removeAggregate(m, 0), 0)
  assert.equal('aggregates' in m, false)
  assert.deepEqual(D.aggregatesOf(base()), [])
})

test('an edit leaves the model it was made on alone', () => {
  const m = D.addAggregate(base(), 'A', ['Area'])
  D.patchAggregate(m, 0, { grain: [] })
  D.renameItem(m, 'Area', 'Zona')
  assert.deepEqual(D.aggregatesOf(m)[0].grain, ['Area'])
})

test('a renamed attribute is renamed in the grains, with the levels of a date', () => {
  let m = D.addAggregate(base(), 'A', ['Area', 'Giorno.year', 'Giorno'])
  m = D.renameItem(m, 'Giorno', 'Data')
  m = D.renameItem(m, 'Area', 'Zona')
  assert.deepEqual(D.aggregatesOf(m)[0].grain, ['Zona', 'Data.year', 'Data'])
})

test('a removed attribute leaves a grain, and a date that stops being one takes its levels with it', () => {
  let m = D.addAggregate(base(), 'A', ['Area', 'Giorno.year', 'Giorno'])
  assert.deepEqual(D.aggregatesOf(D.removeAttribute(m, 'Area'))[0].grain, ['Giorno.year', 'Giorno'])
  m = D.patchAttribute(m, 'Giorno', { dates: false })
  assert.deepEqual(D.aggregatesOf(m)[0].grain, ['Area', 'Giorno'], 'the level goes, the attribute stays')
  assert.deepEqual(D.aggregatesOf(D.removeAttribute(D.addAggregate(base(), 'B', ['Area']), 'Area'))[0].grain, [], 'an empty grain is for the check to refuse')
})

test('the problems of an aggregate are at its place, and its selection follows the list', () => {
  const problems = [{ path: 'aggregates[1].grain[0]', item: 'x', message: 'no attribute' }, { path: 'aggregates[0].name', item: 'x', message: 'twice' }]
  assert.equal(D.spotOf('aggregates[1].grain[0]').kind, 'aggregates')
  assert.deepEqual(D.problemsAt(problems, 'aggregates', 1).map((p) => p.message), ['no attribute'])
  assert.deepEqual(D.problemOnField(problems, 'aggregates', 1, 'grain')?.message, 'no attribute')
  const m = D.addAggregate(D.addAggregate(base(), 'A', ['Area']), 'B', ['Area'])
  assert.deepEqual(D.selectionIn(m, { kind: 'aggregate', key: 1 }), { kind: 'aggregate', key: 1 })
  assert.equal(D.selectionIn(D.removeAggregate(m, 1), { kind: 'aggregate', key: 1 }), null)
  assert.deepEqual(D.spotOfSelection(m, { kind: 'aggregate', key: 1 }), { kind: 'aggregates', index: 1 })
})

test('an aggregate is written for the published version only when the published version has it with this grain and the latest successful run wrote it', () => {
  const m = { ...base(), mode: 'materialized' }
  const run = (status, version, aggregates) => ({ status, version, aggregates })
  const A = { name: 'A', grain: ['Area'] }
  const published = [A]
  const written = [run('SUCCESS', 2, [{ name: 'A', rows: 40 }])]
  assert.deepEqual(D.aggregateState(m, 2, written, A, published), { state: 'written', version: 2, rows: 40 })
  assert.deepEqual(D.aggregateState(m, 3, written, A, published), { state: 'toWrite', version: 3 }, 'published again since')
  assert.deepEqual(D.aggregateState(m, 2, written, { name: 'B', grain: ['Area'] }, published), { state: 'notPublished' }, 'added in the draft after the publication')
  assert.deepEqual(D.aggregateState(m, 2, written, { name: 'A', grain: ['Area', 'Giorno'] }, published), { state: 'changed' }, 'the draft changed its grain')
  assert.deepEqual(D.aggregateState(m, 2, written, { name: 'A', grain: ['Area'] }, [{ name: 'A', grain: ['Giorno'] }]), { state: 'changed' }, 'or the published one has another')
  assert.deepEqual(D.aggregateState(m, 2, written, { name: 'A', grain: ['Area', 'Giorno'] }, [{ name: 'A', grain: ['Giorno', 'Area'] }]), { state: 'written', version: 2, rows: 40 }, 'the order is not the grain')
  assert.deepEqual(D.aggregateState(m, 2, [run('FAILURE', 2, []), ...written], A, published), { state: 'written', version: 2, rows: 40 }, 'a failed run does not erase it')
  assert.deepEqual(D.aggregateState(m, 2, [run('SUCCESS', 3, [{ name: 'A', rows: 1 }]), ...written], A, published), { state: 'toWrite', version: 2 }, 'the latest success decides')
  assert.deepEqual(D.aggregateState(m, null, [], A, []), { state: 'toWrite', version: null })
  assert.deepEqual(D.aggregateState({ ...m, mode: 'live' }, 2, written, A, published), { state: 'needsMaterialized' })
  assert.deepEqual(D.aggregateState(m, 2, [run('SUCCESS', 2, undefined)], A, published), { state: 'toWrite', version: 2 }, 'a run of before the aggregates')
})

test('the words of the aggregates are in the five languages, with the same placeholders and no example of a domain', () => {
  const keys = Object.keys(langs.en.semanticDesigner).filter((k) => /^aggregate|^addAggregate|^removeAggregate|^newAggregate|^noAggregates|Grain$|^grainHelp$/.test(k))
  assert.ok(keys.length >= 12, keys.join())
  const holes = (s) => [...s.matchAll(/\{(\w+)\}/g)].map((x) => x[1]).sort().join()
  for (const k of keys) {
    for (const [lang, bundle] of Object.entries(langs)) {
      const v = bundle.semanticDesigner[k]
      assert.equal(typeof v, 'string', `${lang}.${k}`)
      assert.equal(holes(v), holes(langs.en.semanticDesigner[k]), `${lang}.${k}`)
      assert.doesNotMatch(v, /vendit|sales|ricav|revenue|client|customer|Umsatz|ventas|ventes/i, `${lang}.${k} holds an example of a domain`)
    }
  }
  assert.equal(langs.en.semanticDesigner.aggregateWritten.split('|').length, 3)
  assert.equal(typeof langs.en.semanticDesigner.aggregates, 'string')
})

test('a materialized model lets its runs choose aggregates unless the author said no, and a live one has no such word', () => {
  const on = D.setMode(base(), 'materialized', 7)
  assert.equal(on.auto_aggregates, true)
  assert.equal('auto_aggregates' in D.setMode(on, 'live', 7), false, 'a live version is refused with it')
  const off = D.setAutoAggregates(on, false)
  assert.equal(on.auto_aggregates, true, 'the model given is untouched')
  assert.equal(D.setMode(D.setMode(off, 'live', 7), 'materialized', 7).auto_aggregates, false, 'the author said no')
})

test('the aggregates a run chose are those of the last successful run of the published version, apart from the author\'s', () => {
  const run = (version, status = 'SUCCESS') => ({ status, version, aggregates: [{ name: 'Area', rows: 3 }, { name: 'Area', rows: 9, auto: true }] })
  assert.deepEqual(D.automaticAggregates(2, true, [run(2, 'FAILURE'), run(2)]).map((a) => a.rows), [9])
  assert.equal(D.automaticAggregates(3, true, [run(2)]), null)
  assert.equal(D.automaticAggregates(null, true, []), null)
  assert.deepEqual(D.automaticAggregates(2, true, [{ status: 'SUCCESS', version: 2 }]), [])
  assert.equal(D.automaticAggregates(2, false, [run(2)]), null, 'switched on in the draft: the published version did not ask for any')
  const m = D.setMode(D.addAggregate(base(), 'Area', ['Area']), 'materialized', 7)
  const onlyAuto = [{ status: 'SUCCESS', version: 2, aggregates: [{ name: 'Area', rows: 9, auto: true }] }]
  assert.equal(D.aggregateState(m, 2, onlyAuto, D.aggregatesOf(m)[0], D.aggregatesOf(m)).state, 'toWrite')
})

test('the words of the automatic aggregates and of the path are in every language', () => {
  for (const [lang, all] of Object.entries(langs)) {
    for (const k of ['autoAggregates', 'autoAggregatesHelp', 'autoAggregatesNext', 'autoAggregatesNone', 'pathTitle', 'pathTable', 'pathRows', 'pathServer', 'pathWeight', 'pathChosen', 'askThePublished', 'askTheDraft']) {
      assert.ok(all.semanticDesigner[k], `${lang}: ${k}`)
    }
    assert.equal(all.semanticDesigner.pathRows.split('|').length, 3, lang)
  }
})

// The draft is never read from the table, so it has no path: without this choice nobody could see one in the designer
// (who only reads asks the published version, and has no «Show chain»).
test('who edits a published model can ask its published version, the one that has a path to show', () => {
  const page = readFileSync(new URL('../pages/semantic-models/[id].vue', import.meta.url), 'utf8')
  const panel = readFileSync(new URL('../components/semantic/SmQuestion.vue', import.meta.url), 'utf8')
  assert.match(page, /canAskPublished = computed\(\(\) => editable\.value && detail\.value\?\.published_version != null && publishedModel\.value != null\)/)
  assert.match(page, /version = computed<[^>]+>\(\(\) => \(editable\.value && !\(askPublished\.value && canAskPublished\.value\) \? 'draft' : 'published'\)\)/)
  assert.match(page, /:can-ask-published="canAskPublished" @update:version="askPublished = \$event === 'published'"/)
  assert.match(panel, /v-if="canAskPublished"[^>]*data-ask-version/)
})
