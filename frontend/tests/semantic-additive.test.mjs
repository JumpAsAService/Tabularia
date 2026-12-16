// What a tile asks of a dataset from a model that the model cannot give by adding rows up: the designer's mirror of the engine's
// check (composables/semanticAdditive.ts) judged on the very cases the engine judges (backend/tests/fixtures/
// model_additive_oracle.json, read by backend/tests/test_reports_model_oracle.py), and the way out it offers.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const A = await import('../composables/semanticAdditive.ts')
const { highlightTokens } = await import('../composables/reportExpressions.ts')
const { emptyDefinition } = await import('../composables/reportDesignModel.ts')
const ORACLE = JSON.parse(readFileSync(new URL('../../backend/tests/fixtures/model_additive_oracle.json', import.meta.url), 'utf8'))
const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8')

for (const c of ORACLE.cases) {
  test(`the mirror refuses what the engine does: ${c.name}`, () => {
    // the measure, what is wrong with it and where the tile reads it: the engine's own triples
    const got = [...new Set(A.tileRefusals({ datasets: ORACLE.datasets }, c.tile).map((r) => JSON.stringify([r.measure, r.kind, r.at])))].map((x) => JSON.parse(x))
    assert.deepEqual(got.sort((a, b) => (JSON.stringify(a) < JSON.stringify(b) ? -1 : 1)), c.refused)
  })
}

const doc = (...names) => ({ ...emptyDefinition(), datasets: JSON.parse(JSON.stringify(ORACLE.datasets.filter((d) => names.includes(d.name)))) })
const tile = (name) => JSON.parse(JSON.stringify(ORACLE.cases.find((c) => c.name === name).tile))

test('the calls of an expression are told with their arguments, and a text in a SUMIF is no scope', () => {
  const [c] = A.callsIn(highlightTokens('SUMIF([a], [b] = "x")'))
  assert.equal(c.name, 'SUMIF')
  assert.equal(c.args.length, 2)
  assert.equal(A.scopeOf(c, ['x'], []), null)
  const [m] = A.callsIn(highlightTokens('MAX([a], "rm")'))
  assert.equal(A.scopeOf(m, ['rm'], []), 'rm')
  const [n] = A.callsIn(highlightTokens('COUNT("g")'))
  assert.equal(A.scopeOf(n, [], ['g']), 'g')
  assert.equal(A.scopeOf(A.callsIn(highlightTokens('COUNT("zz")'))[0], [], ['g']), null)
})


test('«Add the total» is offered only where the grand total is the only place that refuses, and writes only that', () => {
  const kpi = tile('a bare ratio in a KPI is read across rows')
  const d = doc('rm')
  const needs = A.tileNeeds(d, kpi)
  assert.deepEqual([needs.total, needs.grain], [['Margine'], []])
  // a table whose group footer reads the column: the sentence stays, no button
  const footers = tile('a footer of an outer group')
  const n2 = A.tileNeeds(d, footers)
  assert.deepEqual([n2.total, n2.grain, n2.why.total?.code], [[], [], 'footer'])
  assert.deepEqual(A.addTotals(d, footers), { problem: 'footer', names: ['Clienti'] })
  assert.equal(footers.columns[1].total, 'COUNTDISTINCT([Clienti])') // nothing was written
  // a footer at the level that covers every attribute passes, and the engine says nothing: neither does the mirror
  assert.equal(A.tileNeeds(d, tile("a footer at the innermost level that covers all attributes")), null)
  // the grand total alone (no footer): the button, and the rewritten total of the column
  const grand = tile('a grand total with no groups')
  const made = A.addTotals(d, grand)
  assert.deepEqual(made, { dataset: 'Margine_total', created: true, changed: 1 })
  assert.equal(grand.columns[0].total, 'MAX([Margine], "Margine_total")')
  assert.equal(A.tileNeeds(d, grand), null)
  // the KPI's value and comparison are both rewritten, the sentence of neither stays
  const both = { id: 'k', type: 'kpi', dataset: 'rm', value: 'SUM([Margine])', compare: '[Margine]' }
  const d2 = doc('rm')
  assert.equal(A.addTotals(d2, both).changed, 2)
  assert.equal(A.tileNeeds(d2, both), null)
})

test('«Add the total» is not offered for a table that filters its rows, nor for what a pie or a top asks beyond its categories', () => {
  const t = { ...tile('a grand total with no groups'), filter: '[Regione] = "Nord"' }
  const n = A.tileNeeds(doc('rm'), t)
  assert.deepEqual([n.total, n.why.total?.code], [[], 'filter'])
  assert.equal(A.addTotals(doc('rm'), t).problem, 'filter')
  // the total of a pie is not a button: the grain of a chart is the person's
  const pie = tile('a pie has a total beyond its slices')
  const np = A.tileNeeds(doc('rm'), pie)
  assert.deepEqual(np.total, [])
})

test('«Ask the model at this grain» holds the attributes the tile reads, the calculated fields it uses, and says why when it cannot', () => {
  const d = doc('rm')
  const chart = tile('a bare series by one of two attributes')
  const needs = A.tileNeeds(d, chart)
  assert.deepEqual(needs.grain, ['Margine'])
  const made = A.askAtThisGrain(d, chart)
  assert.equal(made.dataset, 'Margine_by_Regione')
  assert.equal(chart.dataset, 'Margine_by_Regione')
  assert.equal(d.datasets.some((x) => x.name === 'rm'), false) // nothing reads the one it left
  // a tile that also filters by another attribute would make the grain finer again: no button, and the name of the attribute
  const d2 = doc('rm')
  const filtered = { ...tile('a bare series by one of two attributes'), filter: '[Mese] = "Jan"' }
  const n2 = A.tileNeeds(d2, filtered)
  assert.deepEqual([n2.grain, n2.why.grain], [[], { code: 'reads', names: ['Mese'] }])
  assert.deepEqual(A.askAtThisGrain(d2, filtered), { problem: 'reads', names: ['Mese'] })
  // an expression is no attribute
  const d3 = doc('rm')
  const shout = tile('a key that is an expression leaves its attribute out')
  assert.equal(A.tileNeeds(d3, shout).why.grain.code, 'keys')
  assert.equal(A.askAtThisGrain(d3, shout).problem, 'keys')
  // an alias is the attribute it is: the dataset is asked for the attribute and keeps the calculated field the tile uses
  const d4 = doc('rm')
  const aliased = { id: 'c', type: 'chart', kind: 'column', dataset: 'rm', category: '[Anno2]', series: [{ value: 'SUM([Margine])' }] }
  const m4 = A.askAtThisGrain(d4, aliased)
  const made4 = d4.datasets.find((x) => x.name === m4.dataset)
  assert.deepEqual(made4.source.attributes, ['Mese'])
  assert.deepEqual(made4.calculated.map((c) => c.name), ['Anno2'])
  // a many-to-many attribute is not a way out of the grain: the sentence only
  const d5 = doc('rmt')
  const many = tile('a many-to-many attribute left out of a group')
  const n5 = A.tileNeeds(d5, many)
  assert.deepEqual([n5.grain, n5.total, n5.why.grain.code], [[], [], 'many'])
})

test('a tile whose measure is a calculated field of ratios takes the calculated field and its columns to the new dataset', () => {
  const d = doc('rm')
  const t = { id: 'k', type: 'chart', kind: 'column', dataset: 'rm', category: '[Regione]', series: [{ value: 'SUM([Rapp])' }] }
  const made = A.askAtThisGrain(d, t)
  const ds = d.datasets.find((x) => x.name === made.dataset)
  assert.deepEqual(ds.source.measures.sort(), ['Margine', 'Ricavi'])
  assert.deepEqual(ds.calculated.map((c) => c.name), ['Rapp'])
})

test('the mirror reads a calculated field the engine says is a sum, and one it says is not', () => {
  const info = A.modelInfo(doc('rm').datasets[0])
  assert.equal(info.cols.get('Doppio').reagg, 'sum')
  assert.equal(info.cols.get('Rapp').reagg, null)
  assert.equal(info.cols.get('Solo').reagg, null)
  assert.equal(info.alias.get('Anno2'), 'Mese')
  assert.deepEqual(info.attrs, ['Regione', 'Mese'])
})

// ── a dataset that is not from a model is what it was ──
const R = await import('../composables/reportDesignModel.ts')
const DM = await import('../composables/dashboardDesignModel.ts')
const DS = await import('../composables/semanticDatasets.ts')
const plainDoc = () => ({ ...emptyDefinition(), datasets: [{ name: 'p', source: { kind: 'datasource', datasource_id: 1 }, fields: [{ name: 'Margine', type: 'float' }, { name: 'Regione', type: 'string' }, { name: 'y', type: 'integer' }], calculated: [] }] })

test('nothing is judged, offered or rewritten for the tiles of a dataset that is not from a model', () => {
  const d = plainDoc()
  for (const t of [
    { id: 'k', type: 'kpi', dataset: 'p', value: '[Margine]' }, { id: 'k2', type: 'kpi', dataset: 'p', value: 'COUNTDISTINCT([Margine])' },
    { id: 'c', type: 'chart', kind: 'pie', dataset: 'p', category: '[Regione]', series: [{ value: '[Margine]' }] },
    { id: 't', type: 'table', dataset: 'p', grand_total: true, groups: [{ by: '[Regione]', footer: true }], columns: [{ value: '[Margine]', total: 'SUM([Margine])' }] },
  ]) {
    const before = JSON.stringify(t)
    assert.deepEqual(A.tileRefusals(d, t), [])
    assert.equal(A.tileNeeds(d, t), null)
    assert.equal(JSON.stringify(t), before)
  }
  // the same after a model dataset is added to the definition: a tile on the plain one is still left alone
  d.datasets.push(...JSON.parse(JSON.stringify(ORACLE.datasets.filter((x) => x.name === 'rm'))))
  assert.deepEqual(A.tileRefusals(d, { id: 'k', type: 'kpi', dataset: 'p', value: '[Margine]' }), [])
})

test('the fields a person drops from a dataset that is not from a model are written as they always were', () => {
  const num = { name: 'Margine', type: 'float' }
  const year = { name: 'y', type: 'integer' }
  const kpi = { id: 'k', type: 'kpi', dataset: 'p' }
  assert.equal(DM.fieldOnTile(kpi, 'p', num), true)
  assert.equal(kpi.value, 'SUM([Margine])')
  // a whole number is a number there (a model's attribute is not): a KPI of its sum
  const k2 = { id: 'k2', type: 'kpi', dataset: 'p' }
  assert.equal(DM.fieldOnTile(k2, 'p', year), true)
  assert.equal(k2.value, 'SUM([y])')
  const chart = { id: 'c', type: 'chart', kind: 'column', dataset: 'p', series: [{ value: '' }] }
  DM.fieldOnTile(chart, 'p', { name: 'Regione', type: 'string' })
  DM.fieldOnTile(chart, 'p', num)
  assert.deepEqual([chart.category, chart.series[0].value], ['[Regione]', 'SUM([Margine])'])
  assert.equal(DS.textOfField(num), '[Margine]')
  assert.equal(DS.textOfField({ name: 'A]B', type: 'string' }), '[A]]B]')
  assert.deepEqual(R.totalChoices({ value: '[Margine]' }, [num]), ['none', 'sum', 'avg', 'min', 'max', 'count', 'custom'])
  assert.deepEqual(R.totalChoices({ value: '[Regione]' }, [{ name: 'Regione', type: 'string' }]), ['none', 'min', 'max', 'count', 'custom'])
  const made = DM.newTile(plainDoc(), 'kpi', { x: 0, y: 0 }, 'p')
  assert.equal(made.value, 'SUM([y])') // the last field of numbers, as before
})

test('the problems of the check come as they came, and a message that says «not additive» is told only as the model\'s own', () => {
  const t = (key, v) => key + JSON.stringify(v ?? {})
  for (const m of ['there is no field [x] (at character 5)', 'a column of a table needs a value', '«Margine» cannot be sorted', 'x cannot be summed or averaged']) {
    assert.equal(DS.problemSentence({ message: m }, t), m)
  }
  assert.deepEqual(R.problemsOf(plainDoc(), { problems: [{ item: 'k', field: 'value', message: 'boom' }] }).map((p) => Object.keys(p).sort().join()),
    ['dataset,item,length,message,parameter,path,pos'])
})

test('the requests of the pages carry nothing new for a dataset that is not from a model', () => {
  const api = read('../composables/useReportDesign.ts')
  assert.match(api, /\.\.\.\(opts\.count === false \? \{ count: false \} : \{\}\), \.\.\.\(opts\.slot \? \{ slot: opts\.slot \} : \{\}\)/)
  for (const f of ['../pages/report-design.vue', '../pages/dashboard-design.vue']) {
    const page = read(f)
    assert.match(page, /const modelOnly = store\.doc\.value\.datasets\.find\(\(d\) => d\.name === dataset\)\?\.source\.kind === 'semantic_model'/)
    assert.match(page, /modelOnly \? \{ count: false \} : \{\}/)
  }
  const side = read('../components/report/designer/RdSidebar.vue')
  assert.match(side, /<span v-else class="rds-ftype">\{\{ f\.type \}\}<\/span>/) // the type, as it was, for a column of no model
})

test('a designer that uses no model reads no list of models: the section asks when it is opened, the dialog when the kind is chosen', () => {
  const section = read('../components/dashboard/designer/DdModelFields.vue')
  // nothing is called at setup: the list is asked for by the section's being opened, once
  assert.doesNotMatch(section, /^load\(\)/m)
  assert.match(section, /watch\(open, \(o\) => \{ if \(o\) load\(\) \}\)/)
  assert.match(section, /const open = ref\(false\)/)
  assert.match(section, /data-model-fields-toggle/)
  // an error of the list is a quiet line inside the section, never an alert beside the data
  assert.doesNotMatch(section, /role="alert"|danger/)
  assert.match(section, /v-if="error && !models\.length" class="dmf-help" role="status"/)
  const dialog = read('../components/report/designer/RdDatasetDialog.vue')
  const lists = dialog.slice(dialog.indexOf('async function loadLists()'), dialog.indexOf('/** nothing of the catalog to read'))
  assert.doesNotMatch(lists, /useSemanticModels/)
  assert.match(dialog, /if \(k !== 'semantic_model' \|\| modelsAsked\) return/)
  assert.match(dialog, /catch \(e\) \{ modelError\.value = errMessage\(e\) \} finally \{ modelsLoaded\.value = true \}/)
})

test('a footer turned on later says that a total read from a dataset of no attribute is the whole\'s in every one', () => {
  const d = doc('rm', 't')
  const t = { id: 't1', type: 'table', dataset: 'rm', groups: [{ by: '[Regione]', footer: false }], columns: [{ value: '[Ricavi]', total: 'MAX([Margine], "t")' }] }
  assert.deepEqual(A.totalsInFooters(d, t), []) // no footer: the total is the table's own
  t.groups[0].footer = true
  assert.deepEqual(A.totalsInFooters(d, t), ['t'])
  t.columns[0].total = 'SUM([Ricavi])'
  assert.deepEqual(A.totalsInFooters(d, t), []) // a total of its own dataset
  t.columns[0].total = 'MAX([Margine], "r")'
  assert.deepEqual(A.totalsInFooters(doc('rm', 'r'), t), []) // a dataset with an attribute is a grain of its own
  assert.deepEqual(A.totalsInFooters(plainDoc(), { ...t, dataset: 'p', columns: [{ value: '[x]', total: 'MAX([Margine], "p")' }] }), [])
})

test('a change is recorded as a step only when it is made, and a total that changes nothing leaves no dataset', () => {
  const needs = read('../components/report/designer/RdModelNeeds.vue')
  const tried = needs.slice(needs.indexOf('function tried('), needs.indexOf('function askAtGrain()'))
  // tried on a copy first; recorded, then done for real, only when the copy changed something
  assert.ok(tried.indexOf('JSON.parse(JSON.stringify(store.doc.value))') < tried.indexOf('store.record()'))
  assert.match(tried, /if \('problem' in first \|\| first\.changed === 0\) return/)
  assert.equal(tried.split('store.record()').length - 1, 1)
  // a total with nothing to rewrite is tried on the copy, which is thrown away: no dataset is left on the definition
  const d = doc('rm')
  const copy = JSON.parse(JSON.stringify(d))
  const nothing = { id: 'k', type: 'kpi', dataset: 'rm', value: 'SUM([Margine])', compare: 'SUM([Ricavi])' }
  const first = A.addTotals(copy, nothing)
  assert.equal(first.changed, 1)
  assert.equal(d.datasets.length, 1)
  const page = read('../pages/dashboard-design.vue')
  const fn = page.slice(page.indexOf('async function fromModel('), page.indexOf('// ── dialogs and the data panel'))
  assert.ok(fn.indexOf('if (!ensureDataset(JSON.parse(JSON.stringify(doc)), wanted, fields))') < fn.lastIndexOf('store.record()'))
})
