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
const { emptyQuestion, placeField, placeHierarchy } = await import('../composables/semanticDesign.ts')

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

// ── the datasets a tile leaves, and the names ──
test('a dataset nothing reads any more is found, also when only another dataset\'s calculated field names it', () => {
  const d = doc([dataset('a', ['Regione'], ['Ricavi']), dataset('b', ['Regione'], ['Ricavi'], { filters: [{ attribute: 'Regione', op: '=', value: 'Nord' }] })],
    [{ id: 'c1', type: 'chart', kind: 'column', dataset: 'a', category: '[Regione]', series: [{ value: 'SUM([Ricavi])' }] }])
  assert.deepEqual(D.unusedModelDatasets(d), ['b'])
  // a tile naming it in an aggregate, a parameter's list, a calculated field's aggregate or LOOKUP
  d.sections.body.items.push({ id: 'k', type: 'kpi', dataset: 'a', value: 'SUM([Ricavi], "b")' })
  assert.deepEqual(D.unusedModelDatasets(d), [])
  d.sections.body.items.pop()
  d.datasets[0].calculated = [{ name: 'Tot', expr: 'SUM([Ricavi], "b")' }]
  assert.deepEqual(D.unusedModelDatasets(d), [])
  d.datasets[0].calculated = [{ name: 'Look', expr: 'LOOKUP([Regione], [Regione], [Ricavi], "b")' }]
  assert.deepEqual(D.unusedModelDatasets(d), [])
  d.datasets[0].calculated = []
  assert.equal(D.dropIfUnused(d, 'b'), true)
  assert.deepEqual(d.datasets.map((x) => x.name), ['a'])
  assert.equal(D.dropIfUnused(d, 'a'), false)
})

test('a name in another script still tells two datasets apart, the same way each time', () => {
  const a = D.nameOfQuestion(source(['地域'], ['売上']), [])
  const b = D.nameOfQuestion(source(['国'], ['売上']), [])
  assert.match(a, /^[A-Za-z_][A-Za-z0-9_]{0,63}$/)
  assert.notEqual(a, b)
  assert.equal(a, D.nameOfQuestion(source(['地域'], ['売上']), []))
  assert.notEqual(D.nameOfQuestion(source(['地域'], ['売上']), []), 'model') // and it is not the name of a dataset with no attributes
  assert.doesNotMatch(D.nameOfQuestion(source(['地域'], ['売上']), []), /_total$/)
})

test('a hierarchy in the wells is its first level in the dataset, and nothing that was opened', () => {
  const model = { attributes: [{ name: 'Area', table: 'f', column: 'a' }, { name: 'Town', table: 'f', column: 't' }], measures: [{ name: 'Count', expression: 'COUNT()' }], hierarchies: [{ name: 'Places', levels: ['Area', 'Town'] }] }
  const q = placeHierarchy({ ...emptyQuestion(), values: ['Count'] }, model, 'Places')
  assert.deepEqual(D.sourceOfQuestion(7, q, model, () => 'Utf8'), { kind: 'semantic_model', model_id: 7, attributes: ['Area'], measures: ['Count'] })
})

test('a dataset is found again only when its calculated fields are the same too', () => {
  const d = doc([])
  const first = D.ensureDataset(d, source(['Regione'], ['Ricavi']), [], [{ name: 'X', expr: '[Regione]' }])
  assert.equal(D.ensureDataset(d, source(['Regione'], ['Ricavi']), [], [{ name: 'X', expr: '[Regione]' }]).dataset, first.dataset)
  assert.notEqual(D.ensureDataset(d, source(['Regione'], ['Ricavi']), [], []).dataset, first.dataset)
})

test('a field dropped from the model asks the question of its tile with one name more', () => {
  const from = source(['Regione'], ['Ricavi'], { sort: [{ by: 'Ricavi' }] })
  assert.deepEqual(D.questionWith(from, 7, { kind: 'measure', name: 'Margine %' }), source(['Regione'], ['Ricavi', 'Margine %']))
  assert.deepEqual(D.questionWith(from, 7, { kind: 'attribute', name: 'Regione' }), source(['Regione'], ['Ricavi']))
  assert.deepEqual(D.questionWith(from, 8, { kind: 'attribute', name: 'Paese' }), { kind: 'semantic_model', model_id: 8, attributes: ['Paese'], measures: [] })
  assert.deepEqual(D.questionWith(null, 7, { kind: 'hierarchy', name: 'Tempo' }, 'Data.year').attributes, ['Data.year'])
})

test('the live check\'s «not additive» comes with its code, to be told from the other problems', () => {
  const definition = doc([dataset('by_ry', ['Regione'], ['Ricavi'])])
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
    'fieldsTitle', 'fieldsHelp', 'chooseModel', 'why_keys', 'why_reads', 'why_filter', 'why_footer', 'why_many', 'why_measures', 'why_nothing', 'why_footertotals']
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
  // the engine is the gateway's to say (a model with none goes to the installation's), asked for the columns only, before the cost is said
  assert.match(dialog, /probe = await read\(\{ count: false \}\)/)
  assert.match(dialog, /if \(remoteEngine\.value\) \{ costAsked\.value = true; return \}/)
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
  const tile = read('../components/report/designer/RdModelNeeds.vue')
  assert.match(read('../components/dashboard/designer/DdTileFields.vue'), /<RdModelNeeds :item="item" \/>/)
  assert.match(read('../pages/report-design.vue'), /<template #model="\{ item \}"><RdModelNeeds/)
  assert.match(tile, /data-action="ask-at-grain"/)
  assert.match(tile, /data-why="grain"/)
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

test('a field dropped from the model changes nothing until the model has answered, and then in one step', () => {
  const page = read('../pages/dashboard-design.vue')
  const fn = page.slice(page.indexOf('async function fromModel('), page.indexOf('// ── dialogs and the data panel'))
  const asked = fn.indexOf('await api.fields(')
  // what the model says of the field is asked on a copy of the definition, before the first change to the real one
  assert.ok(asked > 0 && fn.indexOf('const probe = JSON.parse(JSON.stringify(store.doc.value))') < asked)
  assert.ok(asked < fn.indexOf('store.record()'))
  assert.ok(fn.indexOf('store.record()') < fn.indexOf('ensureDataset(doc, wanted, fields)'))
  assert.equal(fn.split('store.record()').length - 1, 1) // one step to undo
  // an error of the model says it and returns: no dataset was made
  assert.match(fn, /catch \(e\) \{\s+toast\.error\(errMessage\(e\)\)\s+return\s+\}/)
  // the new tile joins that step: it does not record another
  assert.match(fn, /newFromField\(got\.dataset, field, at \?\? undefined, false\)/)
  // dropped on a tile that cannot take it it is said; added with a button while another kind of tile is selected, a tile of its own
  assert.match(fn, /if \(picked && on && !fits\)/)
})

test('a dataset from a model is asked for its columns only by the pages, and the dialog says the cost of the engine the gateway names', () => {
  assert.match(read('../pages/dashboard-design.vue'), /modelOnly \? \{ count: false \} : \{\}/)
  assert.match(read('../pages/report-design.vue'), /modelOnly \? \{ count: false \} : \{\}/)
  const dialog = read('../components/report/designer/RdDatasetDialog.vue')
  // a model that names no engine goes to the installation's: the engine is the gateway's answer, so the warning does not depend on the model's JSON
  assert.match(dialog, /resolvedEngine\.value = \{ id: draft\.value!\.model_id!, engine: probe\.engine \?\? '' \}/)
  assert.match(dialog, /read\(isModel \? \{ slot: 'dialog' \} : \{\}\)/)
  assert.match(read('../composables/useReportDesign.ts'), /engine\?: string/)
})

// ── the format the model declares for a measure, in what a new tile or column writes ──
const formatted = (name, format, reagg = 'sum', type = 'float') => ({ name, type, model: { role: 'measure', reagg, format } })
test('a tile that adds up a measure of a model takes the format the model declares for it, and no other dataset gets one', () => {
  const fields = [attr('Regione'), formatted('Ricavi', '#,##0.00 €')]
  const d = doc([{ name: 'm', source: source(['Regione'], ['Ricavi']), calculated: [], fields }])
  assert.equal(newTile(d, 'kpi', { x: 0, y: 0 }).format, '#,##0.00 €')
  assert.equal(newTile(d, 'chart', { x: 0, y: 0 }).series[0].format, '#,##0.00 €')
  assert.equal(newTile(d, 'matrix', { x: 0, y: 0 }).matrix.format, '#,##0.00 €')
  const kpi = { id: 'k1', type: 'kpi', dataset: 'm', grid: { x: 0, y: 0, w: 3, h: 3 } }
  assert.equal(fieldOnTile(kpi, 'm', fields[1]), true)
  assert.equal(kpi.format, '#,##0.00 €')
  const own = { id: 'k2', type: 'kpi', dataset: 'm', format: '0.0', grid: { x: 0, y: 0, w: 3, h: 3 } }
  fieldOnTile(own, 'm', fields[1])
  assert.equal(own.format, '0.0') // what its author wrote stays
  // a measure that declares no format, and a dataset that is no model's, add nothing
  const plain = doc([{ name: 'p', source: source(['Regione'], ['Ricavi']), calculated: [], fields: [attr('Regione'), measure('Ricavi', 'sum')] }])
  assert.equal('format' in newTile(plain, 'kpi', { x: 0, y: 0 }), false)
  const sql = doc([{ name: 's', source: { kind: 'sql', sql: 'select 1', connection_id: null, engine: null }, fields: [{ name: 'a', type: 'string' }, { name: 'n', type: 'float' }] }])
  assert.equal('format' in newTile(sql, 'kpi', { x: 0, y: 0 }), false)
})

test('a table column of a model takes the model\'s format, and the others keep the amount default', async () => {
  const { columnFor } = await import('../composables/reportDesignModel.ts')
  assert.equal(columnFor(formatted('Ricavi', '0.0"%"')).format, '0.0"%"')
  assert.equal(columnFor(formatted('Ricavi', '#,##0')).format, '#,##0')
  assert.equal(columnFor(measure('Ricavi', 'sum')).format, '#,##0.00')
  assert.equal(columnFor({ name: 'n', type: 'float' }).format, '#,##0.00')
  assert.equal('format' in columnFor({ name: 'n', type: 'int' }), false)
})

test('the designers name a dataset of a model as one, and the help of the output folder says what a protected table is', () => {
  for (const page of ['../pages/dashboard-design.vue', '../pages/report-design.vue']) {
    const src = readFileSync(new URL(page, import.meta.url), 'utf8')
    assert.match(src, /s\.kind === 'semantic_model'\) return t\('reportDesigner\.dataset\.kindModel'\)/, page)
  }
  const model = readFileSync(new URL('../pages/semantic-models/[id].vue', import.meta.url), 'utf8')
  assert.match(model, /model\.row_rules\?\.length \? 'semanticDesigner\.outHelpRules' : 'semanticDesigner\.outHelp'/)
  for (const l of ['en', 'it', 'de', 'fr', 'es']) {
    const src = readFileSync(new URL(`../i18n/locales/${l}.gen.ts`, import.meta.url), 'utf8')
    assert.match(src, /"outHelpRules": ".*[«»] ?\* ?[«»]/, l)
  }
})

test('a format the model gave goes when the tile shows another measure, and the author\'s own stays', () => {
  const euro = formatted('Ricavi', '#,##0.00 €')
  const orders = formatted('Ordini', '#,##0', 'sum', 'int')
  const plain = measure('Pezzi', 'sum')
  const was = [euro, orders, plain]
  // a KPI: Ricavi in euro, then Ordini, then a measure that declares none
  const kpi = { id: 'k', type: 'kpi', dataset: 'm', value: 'SUM([Ricavi])', format: '#,##0.00 €', grid: { x: 0, y: 0, w: 3, h: 3 } }
  fieldOnTile(kpi, 'm', orders, was)
  assert.equal(kpi.format, '#,##0')
  assert.equal(kpi.value, 'SUM([Ordini])')
  fieldOnTile(kpi, 'm', plain, was)
  assert.equal('format' in kpi, false)
  // the author's format stays whichever measure comes
  const own = { id: 'k2', type: 'kpi', dataset: 'm', value: 'SUM([Ricavi])', format: '0.0', grid: { x: 0, y: 0, w: 3, h: 3 } }
  fieldOnTile(own, 'm', orders, was)
  assert.equal(own.format, '0.0')
  // a matrix
  const mx = { id: 'x', type: 'table', dataset: 'm', matrix: { columns_by: '[A]', value: 'SUM([Ricavi])', format: '#,##0.00 €' }, groups: [], columns: [], grid: { x: 0, y: 0, w: 6, h: 6 } }
  fieldOnTile(mx, 'm', orders, was)
  assert.equal(mx.matrix.format, '#,##0')
  fieldOnTile(mx, 'm', plain, was)
  assert.equal('format' in mx.matrix, false)
  // a series that has none yet takes the field's; one with its own value is not replaced (the field is a new series)
  const ch = { id: 'c', type: 'chart', dataset: 'm', category: '[A]', series: [{ value: '' }], grid: { x: 0, y: 0, w: 6, h: 6 } }
  fieldOnTile(ch, 'm', euro, was)
  assert.equal(ch.series[0].format, '#,##0.00 €')
  fieldOnTile(ch, 'm', orders, was)
  assert.deepEqual(ch.series.map((s) => s.format), ['#,##0.00 €', '#,##0'])
})

test('without the fields it read before, a tile keeps whatever format it has', () => {
  const kpi = { id: 'k', type: 'kpi', dataset: 'm', value: 'SUM([Ricavi])', format: '#,##0.00 €', grid: { x: 0, y: 0, w: 3, h: 3 } }
  fieldOnTile(kpi, 'm', formatted('Ordini', '#,##0', 'sum', 'int'))
  assert.equal(kpi.format, '#,##0.00 €')
})
