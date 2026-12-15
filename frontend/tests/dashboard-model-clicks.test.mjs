// A click and a parameter on the datasets of a semantic model (docs/specs/semantic-model-consumers.md, «Filters, parameters and
// clicks»): which tiles can filter and which they change (composables/dashboardClicks.ts), what the strip refuses, and the
// definition the designer writes when a choice filters the datasets of a model (composables/reportDesignModel.ts).
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const {
  askedAfterClicks, canFilter, clicksInQuery, markModelTiles, modelValuesProblem, namingTheDataset, tilesItChanges,
} = await import('../composables/dashboardClicks.ts')
const {
  alignFilterOps, dropParamFilters, modelAttributes, modelFilteredBy, modelFilteredNow, modelTargets, setModelFilters, usesOfParam,
} = await import('../composables/reportDesignModel.ts')

const attr = (name) => ({ name, type: 'string', model: { role: 'attribute' } })
const measure = (name) => ({ name, type: 'float', model: { role: 'measure', reagg: 'sum' } })
const model = (name, id, attributes, measures, more = {}) => ({
  name, source: { kind: 'semantic_model', model_id: id, attributes, measures, ...more },
  fields: [...attributes.map(attr), ...measures.map(measure)], calculated: [],
})
const DATASETS = [
  model('by_region', 7, ['Regione', 'Anno'], ['Ricavi']),
  model('company', 7, [], ['Ricavi']),
  model('costs', 8, [], ['Costi']),
  { name: 'plain', source: { kind: 'datasource', datasource_id: 3 }, fields: [{ name: 'area', type: 'string' }], calculated: [] },
]
const TILES = [
  { id: 'bars', type: 'chart', kind: 'bar', dataset: 'by_region', category: '[Regione]', split_by: '[Anno]' },
  { id: 'table', type: 'table', dataset: 'by_region', groups: [{ by: '[Regione]' }] },
  { id: 'shout', type: 'chart', kind: 'bar', dataset: 'by_region', category: 'UPPER([Regione])' },
  { id: 'kpi', type: 'kpi', dataset: 'company' },
  { id: 'elsewhere', type: 'kpi', dataset: 'costs' },
  { id: 'rows', type: 'chart', kind: 'bar', dataset: 'plain', category: '[area]' },
]
const marked = markModelTiles(TILES, DATASETS)
const byId = Object.fromEntries(marked.map((t) => [t.id, t]))
const on = (tile, ...values) => ({ tile, on: 'rows', values })

test('a tile of a model says which model it reads, and cannot filter by what is not an attribute of it', () => {
  assert.equal(byId.bars.model, 7)
  assert.equal(byId.kpi.model, 7)
  assert.equal(byId.elsewhere.model, 8)
  assert.equal(byId.rows.model, undefined, 'a datasource is no model')
  assert.ok(canFilter(byId.bars) && canFilter(byId.table))
  assert.ok(!canFilter(byId.shout), 'an expression names no attribute')
  assert.equal(canFilter(byId.rows), true, 'a plain dataset filters by an expression as before')
  // the tiles as they came are not touched
  assert.equal(TILES[2].filters_others, undefined)
  assert.equal(markModelTiles(TILES, [DATASETS[3]]), TILES, 'no model, nothing marked')
})

test('a calculated field or a measure is not an attribute to filter by', () => {
  const tiles = markModelTiles([{ id: 'c', type: 'chart', kind: 'bar', dataset: 'by_region', category: '[Doppio]' },
    { id: 'd', type: 'chart', kind: 'bar', dataset: 'by_region', category: '[Ricavi]' }],
  [{ ...DATASETS[0], calculated: [{ name: 'Doppio', expr: '[Ricavi]*2' }] }])
  assert.deepEqual(tiles.map(canFilter), [false, false])
})

test('a click on a tile of a model changes every tile of that model, whatever its grain, and none of another', () => {
  assert.deepEqual(tilesItChanges(marked, 'bars').sort(), ['bars', 'kpi', 'shout', 'table'])
  assert.deepEqual(tilesItChanges(marked, 'elsewhere'), ['elsewhere'])
  assert.deepEqual(tilesItChanges(marked, 'rows'), ['rows'], 'a plain dataset: the tiles on it')
  const before = [], after = [on('bars', 'Nord')]
  const asked = askedAfterClicks(marked, before, after)
  assert.deepEqual(asked.ids.sort(), ['bars', 'kpi', 'shout', 'table'])
  assert.deepEqual(asked.still, ['bars'], 'the tile clicked keeps its bars: only what is chosen is asked of it')
  // two clicks on one model: the one just made keeps its rows, the others are narrowed
  const both = askedAfterClicks(marked, [on('bars', 'Nord')], [on('bars', 'Nord'), on('table', 'Sud')])
  assert.deepEqual(both.ids.sort(), ['bars', 'kpi', 'shout', 'table'])
  assert.deepEqual(both.still, ['table'], 'the new click: the table keeps its rows, which its own click does not filter')
})

test('naming the dataset marks the model of the tiles that read the dashboard\'s only dataset unnamed', () => {
  const only = [DATASETS[0]]
  const named = namingTheDataset([{ id: 't', type: 'text' }, { id: 'c', type: 'chart', kind: 'bar', category: '[Regione]' }], only)
  assert.equal(named[0].dataset, 'by_region')
  assert.equal(named[1].model, 7)
})

test('the empty group is chosen alone on a model, and the values go together in every combination', () => {
  assert.equal(modelValuesProblem([]), null)
  assert.equal(modelValuesProblem([null]), null)
  assert.equal(modelValuesProblem(['Nord', 'Sud']), null)
  assert.equal(modelValuesProblem([null, 'Nord']), 'empty')
  assert.equal(modelValuesProblem([['Nord', 2024], ['Nord', 2025], ['Sud', 2024], ['Sud', 2025]]), null)
  assert.equal(modelValuesProblem([['Nord', 2024], ['Sud', 2025]]), 'grid')
  assert.equal(modelValuesProblem([['Nord', 2024], 'Sud']), 'grid')
  assert.equal(modelValuesProblem([[null, 2024]]), null)
  assert.equal(modelValuesProblem([[null, 2024], ['Nord', 2024]]), 'empty')
  // a text of an address and the number it writes are one value
  assert.equal(modelValuesProblem([['Nord', 2024], ['Nord', '2024']]), null)
})

test('a link whose click the server would refuse on a model opens without it', () => {
  const query = { 'click.bars': ['{none}', 'x'], 'click.table': ['{none}', 'Nord'], 'click.kpi': 'x' }
  const got = clicksInQuery(query, marked)
  assert.deepEqual(got, [], 'the empty group beside another value, and a tile that cannot filter')
  assert.deepEqual(clicksInQuery({ 'click.table': ['{none}'] }, marked), [{ tile: 'table', on: 'rows', values: [null] }])
  assert.deepEqual(clicksInQuery({ 'click.table': ['Nord', 'Sud'] }, marked), [{ tile: 'table', on: 'rows', values: ['Nord', 'Sud'] }])
  // a plain dataset's tile keeps both, as it always did
  assert.equal(clicksInQuery({ 'click.rows': ['{none}', 'x'] }, marked).length, 1)
})

// ── a choice that filters the datasets of a model ───────────────────────────
const def = (datasets, parameters = []) => ({ v: 1, datasets: structuredClone(datasets), parameters })
const filtersOf = (d, name) => d.datasets.find((x) => x.name === name).source.filters

test('the datasets of the model that have the attribute are what a choice may filter, the list\'s own first', () => {
  const d = def([...DATASETS, model('another', 7, ['Regione'], ['Righe']), model('nobody', 7, ['Anno'], [])])
  assert.deepEqual(modelAttributes(d.datasets[0]), ['Regione', 'Anno'])
  assert.deepEqual(modelTargets(d, 'by_region', 'Regione'), ['by_region', 'another'])
  assert.deepEqual(modelTargets(d, 'another', 'Regione'), ['another', 'by_region'])
  assert.deepEqual(modelTargets(d, 'costs', 'Regione'), [], 'another model')
  assert.deepEqual(modelTargets(d, 'plain', 'area'), [], 'not a model')
  assert.deepEqual(modelTargets(d, 'company', 'Regione'), ['by_region', 'another'], 'the model\'s datasets that have it, whichever dataset asks')
})

test('the same filter is written into each dataset of the model that is ticked, and taken off those that are not', () => {
  const d = def([...DATASETS, model('another', 7, ['Regione'], ['Righe'])], [{ name: 'area', type: 'text', multi: true }])
  setModelFilters(d, { param: 'area', multi: true, dataset: 'by_region', attribute: 'Regione', ticked: ['by_region', 'another'] })
  const entry = { attribute: 'Regione', op: 'in', value: '{area}' }
  assert.deepEqual(filtersOf(d, 'by_region'), [entry])
  assert.deepEqual(filtersOf(d, 'another'), [entry])
  assert.equal(d.datasets.find((x) => x.name === 'company').source.filters, undefined, 'no attribute: untouched')
  assert.equal(d.datasets.find((x) => x.name === 'costs').source.filters, undefined, 'another model: untouched')
  assert.deepEqual(modelFilteredNow(d, 'by_region', 'Regione', 'area').sort(), ['another', 'by_region'])
  // again: nothing is written twice
  setModelFilters(d, { param: 'area', multi: true, dataset: 'by_region', attribute: 'Regione', ticked: ['by_region', 'another'] })
  assert.equal(filtersOf(d, 'another').length, 1)
  // one is left whole, as a company total: its filter goes and the others stay
  setModelFilters(d, { param: 'area', multi: true, dataset: 'by_region', attribute: 'Regione', ticked: ['by_region'] })
  assert.deepEqual(filtersOf(d, 'another'), [])
  assert.deepEqual(filtersOf(d, 'by_region'), [entry])
  assert.ok(modelFilteredBy(d.datasets[0], 'area') && !modelFilteredBy(d.datasets.find((x) => x.name === 'another'), 'area'))
})

test('the filters the author wrote by hand stay, and a list that moves to another attribute leaves none behind', () => {
  const own = { attribute: 'Anno', op: 'between', value: [2024, 2026] }
  const d = def([model('by_region', 7, ['Regione', 'Anno'], ['Ricavi'], { filters: [own] })], [{ name: 'area', type: 'text' }])
  setModelFilters(d, { param: 'area', multi: false, dataset: 'by_region', attribute: 'Regione', ticked: ['by_region'] })
  assert.deepEqual(filtersOf(d, 'by_region'), [own, { attribute: 'Regione', op: '=', value: '{area}' }])
  setModelFilters(d, { param: 'area', multi: false, dataset: 'by_region', attribute: 'Anno', ticked: ['by_region'],
    was: { dataset: 'by_region', attribute: 'Regione' } })
  assert.deepEqual(filtersOf(d, 'by_region'), [own, { attribute: 'Anno', op: '=', value: '{area}' }])
  // a filter on the same attribute by another parameter is not this one's to remove
  const other = { attribute: 'Anno', op: '=', value: '{year}' }
  const e = def([model('m', 1, ['Anno'], [], { filters: [other] })])
  setModelFilters(e, { param: 'area', multi: false, dataset: 'm', attribute: 'Anno', ticked: [] })
  assert.deepEqual(filtersOf(e, 'm'), [other])
})

test('a parameter that becomes a list or one value moves the operator of the filters of the models, and goes with them when removed', () => {
  const d = def([model('m', 1, ['Regione'], ['Ricavi'])], [{ name: 'area', type: 'text' }])
  setModelFilters(d, { param: 'area', multi: false, dataset: 'm', attribute: 'Regione', ticked: ['m'] })
  alignFilterOps(d, 'area', true)
  assert.equal(filtersOf(d, 'm')[0].op, 'in')
  alignFilterOps(d, 'area', false)
  assert.equal(filtersOf(d, 'm')[0].op, '=')
  assert.deepEqual(usesOfParam(d, 'area'), { filters: ['m'], sql: [] })
  dropParamFilters(d, 'area')
  assert.deepEqual(filtersOf(d, 'm'), [])
})

test('a matrix whose columns are an expression still filters by its rows, as the server judges each side', () => {
  const matrix = (cols) => ({ id: 'm', type: 'table', dataset: 'by_region', groups: [{ by: '[Regione]' }], matrix: { columns_by: cols, value: 'SUM([Ricavi])' } })
  const [both, columnsExpr, rowsExpr] = markModelTiles([matrix('[Anno]'), matrix('UPPER([Anno])'),
    { ...matrix('[Anno]'), groups: [{ by: 'UPPER([Regione])' }] }], DATASETS)
  assert.ok(canFilter(both) && canFilter(both, 'columns'))
  assert.ok(canFilter(columnsExpr), 'the rows are attributes')
  assert.ok(!canFilter(columnsExpr, 'columns'))
  assert.ok(!canFilter(rowsExpr) && canFilter(rowsExpr, 'columns'))
  // a link keeps the click on the side that can
  assert.deepEqual(clicksInQuery({ 'click.m': 'Nord', 'click.m.columns': '2024' }, [columnsExpr]), [{ tile: 'm', on: 'rows', values: ['Nord'] }])
})

test('a list that no longer reads the attribute of the model takes its filters off the datasets', () => {
  const d = def([...DATASETS, model('another', 7, ['Regione'], ['Righe'])], [{ name: 'area', type: 'text' }])
  setModelFilters(d, { param: 'area', multi: false, dataset: 'by_region', attribute: 'Regione', ticked: ['by_region', 'another'] })
  // the list now reads a datasource, or fixed values: no dataset, no attribute, and what it was
  setModelFilters(d, { param: 'area', multi: false, dataset: null, attribute: null, ticked: [], was: { dataset: 'by_region', attribute: 'Regione' } })
  assert.deepEqual(filtersOf(d, 'by_region'), [])
  assert.deepEqual(filtersOf(d, 'another'), [])
  // nothing it did not write moves
  const own = { attribute: 'Anno', op: '=', value: 2024 }
  const e = def([model('m', 1, ['Regione', 'Anno'], [], { filters: [own, { attribute: 'Regione', op: '=', value: '{area}' }] })])
  setModelFilters(e, { param: 'area', multi: false, dataset: null, attribute: null, ticked: [], was: { dataset: 'm', attribute: 'Regione' } })
  assert.deepEqual(filtersOf(e, 'm'), [own])
})
