// A dataset that asks a semantic model, in the designers (docs/specs/semantic-model-consumers.md, «The designer»): the source
// the wells' question becomes, a dataset found again, the roll-up a measure takes from its class, and the way out offered when a
// tile adds up what does not add up («Ask the model at this grain», «Add the total»). Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const D = await import('../composables/semanticDatasets.ts')
const { fieldOnTile, newTile } = await import('../composables/dashboardDesignModel.ts')
const { emptyDefinition, problemsOf, totalChoices } = await import('../composables/reportDesignModel.ts')
const { emptyQuestion, placeField } = await import('../composables/semanticDesign.ts')

const attr = (name, type = 'string') => ({ name, type, model: { role: 'attribute' } })
const measure = (name, reagg, type = 'float') => ({ name, type, model: { role: 'measure', reagg } })
const FIELDS = [attr('Regione'), attr('Data ordine.year', 'int'), measure('Ricavi', 'sum'), measure('Margine %', null), measure('Primo', 'min'), measure('Clienti', null, 'int')]
const source = (attributes, measures, more = {}) => ({ kind: 'semantic_model', model_id: 7, attributes, measures, ...more })
const dataset = (name, attributes, measures, more) => ({
  name, source: source(attributes, measures, more), calculated: [],
  fields: FIELDS.filter((f) => [...attributes, ...measures].includes(f.name)).sort((a, b) => ([...attributes, ...measures].indexOf(a.name) - [...attributes, ...measures].indexOf(b.name))),
})
const doc = (datasets, tiles = []) => ({ ...emptyDefinition(), datasets, sections: { page_header: { height: 0, items: [] }, body: { items: tiles }, page_footer: { height: 0, items: [] } } })

// ── the class of a measure, in a dropped field ──
test('a measure is rolled up by its class: SUM, MIN, MAX, and the plain reference when it does not add up', () => {
  assert.equal(D.rolledUp(measure('Ricavi', 'sum')), 'SUM([Ricavi])')
  assert.equal(D.rolledUp(measure('Primo', 'min')), 'MIN([Primo])')
  assert.equal(D.rolledUp(measure('Ultimo', 'max')), 'MAX([Ultimo])')
  assert.equal(D.rolledUp(measure('Margine %', null)), '[Margine %]')
  assert.equal(D.rolledUp(measure('A]B', null)), '[A]]B]')
  assert.equal(D.notAdditive(measure('x', null)), true)
  assert.equal(D.notAdditive(measure('x', 'sum')), false)
  assert.equal(D.notAdditive({ name: 'plain', type: 'float' }), false) // a column of no model says nothing
  assert.equal(D.notAdditive(attr('Regione')), false)
  assert.equal(D.reaggOf(attr('Regione')), null)
})

test('dropping the fields of a model dataset on a tile writes the roll-up of the class, and an attribute is never a number', () => {
  const kpi = { id: 'k1', type: 'kpi', dataset: 'm', grid: { x: 0, y: 0, w: 3, h: 3 } }
  assert.equal(fieldOnTile(kpi, 'm', measure('Primo', 'min')), true)
  assert.equal(kpi.value, 'MIN([Primo])')
  fieldOnTile(kpi, 'm', measure('Margine %', null))
  assert.equal(kpi.value, '[Margine %]')
  // a year is a whole number but an attribute of the model: it cannot be a KPI's value, it groups a chart
  const year = attr('Data ordine.year', 'int')
  assert.equal(fieldOnTile({ id: 'k2', type: 'kpi', dataset: 'm' }, 'm', year), false)
  const chart = { id: 'c1', type: 'chart', kind: 'column', dataset: 'm', series: [{ value: '' }] }
  fieldOnTile(chart, 'm', year)
  assert.equal(chart.category, '[Data ordine.year]')
  fieldOnTile(chart, 'm', measure('Margine %', null))
  assert.deepEqual(chart.series[0], { value: '[Margine %]', name: 'Margine %' })
  // a fresh tile over a model dataset adds up the last measure by its class, and groups by the first attribute
  const d = doc([dataset('m', ['Regione'], ['Ricavi', 'Primo'])])
  const made = newTile(d, 'chart', { x: 0, y: 0 }, 'm')
  assert.equal(made.category, '[Regione]')
  assert.equal(made.series[0].value, 'MIN([Primo])')
})

// ── the source of a dataset, from the wells ──
const columnType = () => 'String'
const model = { attributes: [{ name: 'Regione', table: 't', column: 'r' }, { name: 'Anno', table: 't', column: 'y' }], measures: [{ name: 'Ricavi', expression: 'SUM([t.a])' }], tables: [] }

test('the question of the wells is the dataset\'s source: names, filters with their values, a {parameter}, the sort', () => {
  let q = emptyQuestion()
  q = placeField(q, 'rows', 'Regione')
  q = placeField(q, 'values', 'Ricavi')
  q = placeField(q, 'columns', 'Anno')
  q.filters = [
    { attribute: 'Regione', op: 'in', text: '{region}' },
    { attribute: 'Anno', op: 'between', text: '2024', to: '2026' },
    { attribute: 'Regione', op: '!=', text: 'Nord' },
    { attribute: 'Regione', op: 'not_null', text: '' },
    { attribute: 'Regione', op: '=', text: '' }, // not whole: left out
  ]
  q.sort = { by: 'Ricavi', direction: 'desc' }
  const s = D.sourceOfQuestion(7, q, model, columnType)
  assert.deepEqual(s, {
    kind: 'semantic_model', model_id: 7, attributes: ['Regione'], measures: ['Ricavi'], // no columns: a matrix is the element's
    filters: [
      { attribute: 'Regione', op: 'in', value: '{region}' },
      { attribute: 'Anno', op: 'between', value: ['2024', '2026'] },
      { attribute: 'Regione', op: '!=', value: 'Nord' },
      { attribute: 'Regione', op: 'not_null' },
    ],
    sort: [{ by: 'Ricavi', direction: 'desc' }],
  })
  // and the wells show it again as it was typed
  const back = D.questionOfSource(s)
  assert.deepEqual(back.rows, ['Regione'])
  assert.deepEqual(back.values, ['Ricavi'])
  assert.deepEqual(back.filters.map((f) => [f.attribute, f.op, f.text, f.to]), [
    ['Regione', 'in', '{region}', undefined], ['Anno', 'between', '2024', '2026'], ['Regione', '!=', 'Nord', undefined], ['Regione', 'not_null', '', undefined]])
  assert.deepEqual(back.sort, { by: 'Ricavi', direction: 'desc' })
})

test('a dataset is named by its question, as a name may be written, and a question already asked is not made twice', () => {
  assert.equal(D.nameOfQuestion(source(['Regione'], ['Ricavi']), []), 'Ricavi_by_Regione')
  assert.equal(D.nameOfQuestion(source(['Regione', 'Data ordine.year'], ['Ricavi', 'Margine %']), []), 'Ricavi_Margine_by_Regione_Data_ordine_year')
  assert.equal(D.nameOfQuestion(source([], ['Ricavi']), []), 'Ricavi_total')
  assert.equal(D.nameOfQuestion(source(['Città'], ['Fatturato']), []), 'Fatturato_by_Citta')
  assert.equal(D.nameOfQuestion(source(['Regione'], ['Ricavi']), ['Ricavi_by_Regione']), 'Ricavi_by_Regione_2')
  assert.equal(D.nameOfQuestion(source([], ['1 Ricavi']), []), 'm_1_Ricavi_total')
  assert.match(D.nameOfQuestion(source(['x'.repeat(100)], ['y']), []), /^[A-Za-z_][A-Za-z0-9_]{0,63}$/)

  const d = doc([])
  const first = D.ensureDataset(d, source(['Regione'], ['Ricavi']), FIELDS.slice(0, 1))
  assert.deepEqual(first, { dataset: 'Ricavi_by_Regione', created: true })
  // the same question in another order is the same dataset; a different filter, or another model, is not
  assert.deepEqual(D.ensureDataset(d, source(['Regione'], ['Ricavi'])), { dataset: 'Ricavi_by_Regione', created: false })
  assert.equal(D.ensureDataset(d, source(['Regione'], ['Ricavi'], { filters: [{ attribute: 'Regione', op: '=', value: 'Nord' }] })).created, true)
  assert.equal(D.ensureDataset(d, { ...source(['Regione'], ['Ricavi']), model_id: 8 }).created, true)
  assert.equal(d.datasets.length, 3)
  // a definition holds ten datasets
  for (let i = 0; d.datasets.length < D.MAX_DATASETS; i++) D.ensureDataset(d, source([`A${i}`], ['Ricavi']))
  assert.equal(D.ensureDataset(d, source(['Zeta'], ['Ricavi'])), null)
})

// ── what a tile needs ──
const byRegionYear = () => dataset('by_ry', ['Regione', 'Data ordine.year'], ['Ricavi', 'Margine %', 'Clienti'], { filters: [{ attribute: 'Regione', op: 'in', value: '{region}' }] })

test('a chart that groups more coarsely than the dataset over a measure that does not add up needs the model at its grain', () => {
  const chart = { id: 'c1', type: 'chart', kind: 'column', dataset: 'by_ry', category: '[Regione]', series: [{ value: 'SUM([Ricavi])' }, { value: 'AVG([Margine %])' }] }
  const d = doc([byRegionYear()], [chart])
  assert.deepEqual(D.tileNeeds(d, chart), { dataset: 'by_ry', grain: ['Margine %'], total: [] })
  // grouped by every attribute: each group is one row of the model, nothing to say
  chart.split_by = '[Data ordine.year]'
  assert.equal(D.tileNeeds(d, chart), null)
  // a group by an expression has no attribute to name: the grain is the model's to give
  chart.split_by = 'UPPER([Data ordine.year])'
  assert.deepEqual(D.tileNeeds(d, chart)?.grain, ['Margine %'])
  // a tile on a dataset of no attributes, or of another kind, or whose measures all add up, has nothing to say
  assert.equal(D.tileNeeds(doc([dataset('t', [], ['Margine %'])]), { id: 'x', type: 'chart', dataset: 't', category: '', series: [{ value: 'SUM([Margine %])' }] }), null)
  assert.equal(D.tileNeeds(doc([{ name: 'p', source: { kind: 'datasource', datasource_id: 1 }, fields: [{ name: 'a', type: 'float' }] }]), { id: 'x', type: 'kpi', dataset: 'p', value: 'SUM([a])' }), null)
  assert.equal(D.tileNeeds(doc([byRegionYear()]), { id: 'x', type: 'chart', dataset: 'by_ry', category: '[Regione]', series: [{ value: 'SUM([Ricavi])' }] }), null)
})

test('«Ask the model at this grain» makes the dataset of the tile\'s grouping with the measures it reads, keeps the filters and points the tile at it', () => {
  const chart = { id: 'c1', type: 'chart', kind: 'column', dataset: 'by_ry', category: '[Regione]', series: [{ value: 'SUM([Ricavi])' }, { value: 'AVG([Margine %])' }] }
  const d = doc([byRegionYear()], [chart])
  const got = D.askAtThisGrain(d, chart)
  assert.deepEqual(got, { dataset: 'Ricavi_Margine_by_Regione', created: true })
  assert.equal(chart.dataset, 'Ricavi_Margine_by_Regione')
  const made = d.datasets.find((x) => x.name === got.dataset)
  assert.deepEqual(made.source, source(['Regione'], ['Ricavi', 'Margine %'], { filters: [{ attribute: 'Regione', op: 'in', value: '{region}' }] }))
  assert.deepEqual(made.fields.map((f) => f.name), ['Regione', 'Ricavi', 'Margine %']) // what the model said of each stays
  assert.equal(D.tileNeeds(d, chart), null) // each group is now one row: the engine has nothing to refuse
  // a second tile asking the same at the same grain shares the dataset
  const other = { id: 'c2', type: 'chart', kind: 'bar', dataset: 'by_ry', category: '[Regione]', series: [{ value: 'SUM([Ricavi])' }, { value: 'AVG([Margine %])' }] }
  d.sections.body.items.push(other)
  assert.deepEqual(D.askAtThisGrain(d, other), { dataset: 'Ricavi_Margine_by_Regione', created: false })
  assert.equal(d.datasets.length, 2)
  // the dataset it left is found as one nothing reads when no tile does
  assert.deepEqual(D.unusedModelDatasets(d), ['by_ry'])
  // a tile that names a dataset in an aggregate still reads it
  other.series[0].value = 'SUM([Ricavi], "by_ry")'
  assert.deepEqual(D.unusedModelDatasets(d), [])
})

test('a KPI or a grand total of a measure that does not add up needs the total, which the model gives at no grain', () => {
  const kpi = { id: 'k1', type: 'kpi', dataset: 'by_ry', value: '[Margine %]' }
  const table = {
    id: 't1', type: 'table', dataset: 'by_ry', groups: [{ by: '[Regione]' }, { by: '[Data ordine.year]' }], grand_total: true,
    columns: [{ value: '[Regione]' }, { value: '[Ricavi]', total: 'SUM([Ricavi])' }, { value: '[Margine %]' }, { value: '[Clienti]', total: 'COUNTDISTINCT([Clienti])' }],
  }
  const d = doc([byRegionYear()], [kpi, table])
  assert.deepEqual(D.tileNeeds(d, kpi), { dataset: 'by_ry', grain: [], total: ['Margine %'] })
  assert.deepEqual(D.tileNeeds(d, table), { dataset: 'by_ry', grain: [], total: ['Clienti', 'Margine %'] })

  const got = D.addTotals(d, kpi)
  assert.deepEqual(got, { dataset: 'Margine_total', created: true, changed: 1 })
  assert.equal(kpi.value, 'MAX([Margine %], "Margine_total")')
  assert.equal(kpi.dataset, 'by_ry') // the tile keeps its own dataset: the aggregate names the other
  const totals = d.datasets.find((x) => x.name === 'Margine_total')
  assert.deepEqual(totals.source.attributes, [])
  assert.deepEqual(totals.source.measures, ['Margine %'])
  assert.deepEqual(totals.source.filters, [{ attribute: 'Regione', op: 'in', value: '{region}' }]) // the dashboard's filter holds there too
  assert.equal(D.tileNeeds(d, kpi), null)

  // the table: the totals that were asked are read from it, and the footer that was left to add up is written
  const t = D.addTotals(d, table)
  assert.equal(t.dataset, 'Clienti_Margine_total')
  assert.equal(table.columns[3].total, 'MAX([Clienti], "Clienti_Margine_total")')
  assert.equal(table.columns[2].total, 'MAX([Margine %], "Clienti_Margine_total")')
  assert.equal(table.columns[1].total, 'SUM([Ricavi])') // what adds up stays
  assert.equal(D.tileNeeds(d, table), null)
  // nothing needed: nothing made
  assert.equal(D.addTotals(d, kpi), null)
})

test('what a tile already reads from a dataset it names is not asked again, and an aggregate keeps the text around it', () => {
  const names = new Set(['Margine %'])
  assert.equal(D.withTotals('ROUND(SUM([Margine %]), 2) & " %"', names, 'tot'), 'ROUND(MAX([Margine %], "tot"), 2) & " %"')
  assert.equal(D.withTotals('MAX([Margine %], "tot")', names, 'tot'), 'MAX([Margine %], "tot")')
  assert.equal(D.withTotals('SUM([Margine %] * 2)', names, 'tot'), 'SUM([Margine %] * 2)') // not only the measure: left to be said
  assert.deepEqual(D.aggregateCalls('SUM([a]) + MAX([b], "x")').map((c) => [c.fn, c.only, c.scoped]), [['SUM', 'a', false], ['MAX', 'b', true]])
  assert.deepEqual(D.aggregateCalls('SUM([a'), [])
  assert.equal(D.plainField(' [A]]B] '), 'A]B')
  assert.equal(D.plainField('[a] + 1'), null)
  assert.equal(D.plainField('SUM([a])'), null)
})

test('a field dropped from the model asks the question of its tile with one name more', () => {
  const from = source(['Regione'], ['Ricavi'], { sort: [{ by: 'Ricavi' }] })
  assert.deepEqual(D.questionWith(from, 7, { kind: 'measure', name: 'Margine %' }), source(['Regione'], ['Ricavi', 'Margine %']))
  assert.deepEqual(D.questionWith(from, 7, { kind: 'attribute', name: 'Regione' }), source(['Regione'], ['Ricavi']))
  assert.deepEqual(D.questionWith(from, 8, { kind: 'attribute', name: 'Paese' }), { kind: 'semantic_model', model_id: 8, attributes: ['Paese'], measures: [] })
  assert.deepEqual(D.questionWith(null, 7, { kind: 'hierarchy', name: 'Tempo' }, 'Data.year').attributes, ['Data.year'])
})

test('the live check\'s «not additive» comes with its code, to be told from the other problems', () => {
  const definition = doc([byRegionYear()])
  const got = problemsOf(definition, { problems: [{ item: 'c1', field: 'series[1].value', message: '«Margine %» cannot be summed', code: 'not_additive' }, { item: 'c1', field: 'category', message: 'x' }] })
  assert.deepEqual(got.map((p) => p.code), ['not_additive', undefined])
})

// ── the live check's sentences, in the five languages ──
const langs = {
  en: (await import('../i18n/locales/en.gen.ts')).default, it: (await import('../i18n/locales/it.gen.ts')).default,
  fr: (await import('../i18n/locales/fr.gen.ts')).default, de: (await import('../i18n/locales/de.gen.ts')).default,
  es: (await import('../i18n/locales/es.gen.ts')).default,
}
const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8')
const say = (lang) => (key, values = {}) => {
  let v = key.split('.').reduce((o, k) => o?.[k], langs[lang])
  if (typeof v !== 'string') throw new Error(`${lang}: no ${key}`)
  return v.replace(/\{(\w+)\}/g, (_, k) => String(values[k]))
}

test('the engine\'s «not additive» sentences are told in the interface\'s language, with the names in them; the others as they came', () => {
  const grain = '«Margine %» cannot be summed or averaged across rows of the model: add a dataset of the model at the grain of this element'
  const many = '«Tag» of the dataset «by_tag» is beyond a many-to-many join, so its rows overlap and «Ricavi» cannot be added across them: keep «Tag» in the grouping of this element, or ask the model without «Tag»'
  for (const lang of Object.keys(langs)) {
    const t = say(lang)
    assert.match(D.problemSentence({ message: grain, code: 'not_additive' }, t), /Margine %/)
    assert.match(D.problemSentence({ message: many }, t), /Tag.*by_tag.*Ricavi/s)
    if (lang !== 'en') assert.notEqual(D.problemSentence({ message: grain }, t), grain, lang)
  }
  assert.equal(D.problemSentence({ message: 'x', code: 'other' }, say('en')), 'x')
  assert.equal(D.problemSentence({ message: 'there is no field [x]' }, say('en')), 'there is no field [x]')
})

test('every word of the designers\' model kind is in the five languages, the plural ones with their two forms', () => {
  const dataset = ['kindModel', 'model', 'noModels', 'modelNotPublished', 'modelLoading', 'needModel', 'needQuestion', 'modelHelp', 'modelNoColumns', 'modelCost', 'modelCostGo',
    'previewModel', 'previewRows', 'mf_attribute', 'mf_measure', 'mfRollup_sum', 'mfRollup_min', 'mfRollup_max', 'mfNotAdditive', 'mfNotAdditiveWhy', 'notAdditiveSentence', 'manySentence']
  const model = ['title', 'grainWhy', 'totalWhy', 'askAtGrain', 'addTotal', 'cannotMake', 'grainMade', 'grainReused', 'totalMade', 'totalReused', 'notThisTile', 'fieldGone',
    'fieldsTitle', 'fieldsHelp', 'chooseModel']
  for (const [lang, cat] of Object.entries(langs)) {
    for (const k of dataset) assert.ok(cat.reportDesigner.dataset[k], `${lang}: reportDesigner.dataset.${k}`)
    for (const k of model) assert.ok(cat.dashboardDesigner.model[k], `${lang}: dashboardDesigner.model.${k}`)
    for (const k of ['grainWhy', 'totalWhy']) assert.equal(cat.dashboardDesigner.model[k].split(' | ').length, 2, `${lang}: ${k}`)
    // nothing of a competitor or a place on this computer in the words
    assert.doesNotMatch(JSON.stringify([cat.reportDesigner.dataset, cat.dashboardDesigner.model]), /\/home\/|\bPower BI\b|\bLooker\b/i)
  }
})

// ── the components: one picker for both pages, the fifth kind, the badges and the buttons ──
test('the model\'s page and the dataset dialog make the question in the same component', () => {
  const picker = read('../components/semantic/SemanticQuestionPicker.vue')
  const question = read('../components/semantic/SmQuestion.vue')
  const dialog = read('../components/report/designer/RdDatasetDialog.vue')
  // the page\'s Question tab asks through it, and no longer holds the wells itself
  assert.match(question, /<SemanticQuestionPicker /)
  assert.doesNotMatch(question, /placeField|class="areas"|addFilter/)
  assert.match(dialog, /<SemanticQuestionPicker /)
  assert.match(dialog, /<SmFields /)
  // the wells: drag, keys, hierarchies, filters and sort are the picker\'s; the buttons that ask are the host\'s
  assert.match(picker, /<slot name="actions" \/>/)
  assert.match(picker, /placeHierarchy\(props\.question, props\.model, d\.name\)/)
  assert.match(picker, /v-if="columns"/)
  assert.match(dialog, /:columns="false"/)
  // every control is a button or an input: reached with Tab, done with Enter
  assert.doesNotMatch(picker, /@click[^>]*<\/(div|li|span)>/)
})

test('the dialog has the model kind: the published models, the wells, the cost said before the first question, the preview', () => {
  const dialog = read('../components/report/designer/RdDatasetDialog.vue')
  assert.match(dialog, /value: 'semantic_model', label: t\('reportDesigner\.dataset\.kindModel'\)/)
  assert.match(dialog, /published_version != null/)
  assert.match(dialog, /modelApi\.version\(id, listed\.published_version\)/) // the published version, never the draft
  assert.match(dialog, /REMOTE_ENGINES = \['clickhouse', 'bigquery'\]/)
  assert.match(dialog, /remoteEngine\.value && !costConfirmed\.value\) \{ costAsked\.value = true; return \}/)
  assert.match(dialog, /data-model-preview/)
  assert.match(dialog, /sourceOfQuestion\(d\.model_id!/)
  // the fields route answers the preview and the words of what stopped it
  const api = read('../composables/useReportDesign.ts')
  assert.match(api, /preview\?: Record<string, unknown>\[\]/)
  assert.match(api, /preview_error\?: string/)
})

test('the fields list says the role and the roll-up of each column of a model, and a tile that cannot add up offers the way out', () => {
  const side = read('../components/report/designer/RdSidebar.vue')
  assert.match(side, /data-model-rollup/)
  assert.match(side, /reaggOf\(f\)/)
  const tile = read('../components/dashboard/designer/DdTileFields.vue')
  assert.match(tile, /data-action="ask-at-grain"/)
  assert.match(tile, /data-action="add-total"/)
  assert.match(tile, /<button type="button" class="mini"/)
  // the model\'s fields are dragged onto the canvas, and by their button or Enter
  assert.match(read('../components/dashboard/designer/DdCanvas.vue'), /emit\('drop-model'/)
  assert.match(read('../components/dashboard/designer/DdModelFields.vue'), /<SmFields /)
  assert.match(read('../pages/dashboard-design.vue'), /<DdModelFields @use=/)
  // a measure that does not add up has no sum, nor average, among the totals a column offers
  assert.deepEqual(totalChoices({ value: '[Margine %]' }, FIELDS), ['none', 'custom'])
  assert.ok(totalChoices({ value: '[Ricavi]' }, FIELDS).includes('sum'))
})
