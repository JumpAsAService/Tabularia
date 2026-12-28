// The semantic model's question: attributes spread into columns, hierarchies in the rows, and the header of an answer with
// columns. What opens under a value of a hierarchy is of the answer: tests/semantic-tree.test.mjs. No screen here.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const D = await import('../composables/semanticDesign.ts')

const model = () => ({
  facts: { alias: 'sales', datasource_id: 1 }, tables: [],
  attributes: [
    { name: 'Region', table: 'sales', column: 'region' },
    { name: 'City', table: 'sales', column: 'city', hidden: true },
    { name: 'Shop', table: 'sales', column: 'shop', hidden: true },
    { name: 'Channel', table: 'sales', column: 'channel' },
    { name: 'Order date', table: 'sales', column: 'order_date', dates: true },
    { name: 'Id', table: 'sales', column: 'id' },
  ],
  measures: [{ name: 'Revenue', expression: 'SUM([sales.amount])' }, { name: 'Rows', expression: 'COUNT()' }],
  hierarchies: [
    { name: 'Geography', levels: ['Region', 'City', 'Shop'] },
    { name: 'Calendar', levels: ['Order date.year', 'Order date.quarter', 'Order date.month', 'Order date.day'] },
    { name: 'Short', levels: ['Channel'] },
  ],
})
const type = (alias, column) => ({ 'sales.region': 'Utf8', 'sales.city': 'Utf8', 'sales.id': 'Int64', 'sales.channel': 'Utf8', 'sales.order_date': 'Date' })[`${alias}.${column}`]
const base = () => D.placeField(D.emptyQuestion(), 'values', 'Revenue')

// ── columns ──
test('columns are asked as they are, with the rows and the measures', () => {
  let q = D.placeField(base(), 'rows', 'Region')
  q = D.placeField(q, 'columns', 'Channel')
  q = D.placeField(q, 'columns', 'Order date.year')
  const ask = D.buildAsk(q, model(), type, { version: 'draft' })
  assert.deepEqual(ask.attributes, ['Region'])
  assert.deepEqual(ask.columns, ['Channel', 'Order date.year'])
  assert.deepEqual(ask.measures, ['Revenue'])
  assert.equal('columns' in D.buildAsk(D.placeField(base(), 'rows', 'Region'), model(), type, { version: 'draft' }), false)
})

test('an attribute is in the rows or in the columns, never both, and the last place wins', () => {
  let q = D.placeField(base(), 'rows', 'Region')
  q = D.placeField(q, 'columns', 'Region')
  assert.deepEqual([q.rows, q.columns], [[], ['Region']])
  q = D.placeField(q, 'rows', 'Region')
  assert.deepEqual([q.rows, q.columns], [['Region'], []])
  q = D.moveField(D.placeField(D.placeField(q, 'columns', 'Channel'), 'columns', 'Id'), 'columns', 'Id', -1)
  assert.deepEqual(q.columns, ['Id', 'Channel'])
  assert.deepEqual(D.dropField(q, 'columns', 'Id').columns, ['Channel'])
})

test('columns need a measure to be asked, and with columns the sort is by the rows only', () => {
  const q = D.placeField(D.placeField(D.emptyQuestion(), 'rows', 'Region'), 'columns', 'Channel')
  assert.equal(D.isAskable(q), false)
  assert.equal(D.isAskable(D.placeField(q, 'values', 'Revenue')), true)
  let sorted = { ...D.placeField(D.placeField(q, 'values', 'Revenue'), 'columns', 'Channel'), sort: { by: 'Revenue', direction: 'desc' } }
  assert.equal(D.buildAsk(sorted, model(), type, { version: 'draft' }).sort, undefined)
  sorted = { ...sorted, sort: { by: 'Region', direction: 'asc' } }
  assert.deepEqual(D.buildAsk(sorted, model(), type, { version: 'draft' }).sort, [{ by: 'Region', direction: 'asc' }])
  // placing the first column takes away a sort by a measure; one by a row stays
  const bySum = { ...D.placeField(D.placeField(D.emptyQuestion(), 'rows', 'Region'), 'values', 'Revenue'), sort: { by: 'Revenue', direction: 'desc' } }
  assert.equal(D.placeField(bySum, 'columns', 'Channel').sort, null)
  assert.deepEqual(D.placeField({ ...bySum, sort: { by: 'Region', direction: 'asc' } }, 'columns', 'Channel').sort, { by: 'Region', direction: 'asc' })
})

test('the columns leave the question with the attribute, and follow a rename', () => {
  const q = D.placeField(D.placeField(base(), 'columns', 'Channel'), 'columns', 'Ghost')
  const pruned = D.pruneQuestion(q, model())
  assert.deepEqual(pruned.columns, ['Channel'])
  assert.equal(D.pruneQuestion(pruned, model()), pruned)
  assert.deepEqual(D.renameInQuestion(pruned, 'Channel', 'Via').columns, ['Via'])
  assert.deepEqual(D.renameInQuestion(D.placeField(base(), 'columns', 'Order date.year'), 'Order date', 'Date').columns, ['Date.year'])
})

// ── the answer's header ──
test('the header is one line, or two when columns hold several measures', () => {
  const plain = { name: 'Region' }
  const col = (values, measure) => ({ name: `${values.join('_')}_${measure}`, pivot: { attributes: ['A'], values, measure } })
  assert.deepEqual(D.answerHeader([plain, { name: 'Total' }]), [[
    { text: 'Region', colspan: 1, rowspan: 1, column: 'Region' }, { text: 'Total', colspan: 1, rowspan: 1, column: 'Total' }]])
  // one measure: the combination is the header
  assert.deepEqual(D.answerHeader([plain, { name: '2024', pivot: { values: ['2024'], measure: 'Revenue' } }]), [[
    { text: 'Region', colspan: 1, rowspan: 1, column: 'Region' }, { text: '2024', colspan: 1, rowspan: 1, column: '2024' }]])
  const two = D.answerHeader([plain, col(['2024'], 'Revenue'), col(['2024'], 'Rows'), col(['2025', 'Web'], 'Revenue'), col(['2025', 'Web'], 'Rows')])
  assert.equal(two.length, 2)
  assert.deepEqual(two[0], [
    { text: 'Region', colspan: 1, rowspan: 2, column: 'Region' }, { text: '2024', colspan: 2, rowspan: 1 }, { text: '2025 · Web', colspan: 2, rowspan: 1 }])
  assert.deepEqual(two[1].map((h) => [h.text, h.column]), [['Revenue', '2024_Revenue'], ['Rows', '2024_Rows'], ['Revenue', '2025_Web_Revenue'], ['Rows', '2025_Web_Rows']])
})

// ── hierarchies ──
test('a hierarchy goes to the rows at its first level, hidden or not, and stays there', () => {
  const m = model()
  let q = D.placeField(base(), 'rows', 'Channel')
  q = D.placeHierarchy(q, m, 'Geography')
  assert.deepEqual(q.rows, ['Channel', 'Region'])
  assert.deepEqual(q.drills, [{ hierarchy: 'Geography', level: 'Region' }])
  assert.equal(D.placeHierarchy(base(), m, 'Ghost').rows.length, 0)
  // added again it is there already: the same question, nothing to ask
  assert.equal(D.placeHierarchy(q, m, 'Geography'), q)
  assert.deepEqual(D.placeHierarchy(q, m, 'Geography', 0).rows, ['Region', 'Channel'])
})

test('the question asks the first level and no value of it, whatever is open in the answer', () => {
  const m = model()
  const q = { ...D.placeField(D.placeHierarchy(base(), m, 'Geography'), 'columns', 'Channel'), filters: [{ attribute: 'Id', op: '=', text: '7' }] }
  const ask = D.buildAsk(q, m, type, { version: 'published' })
  assert.deepEqual([ask.attributes, ask.columns, ask.filters], [['Region'], ['Channel'], [{ attribute: 'Id', op: '=', value: 7 }]])
})

test('the level taken from the rows, or moved to the columns, takes the hierarchy with it', () => {
  const m = model()
  const q = D.placeHierarchy(base(), m, 'Geography')
  assert.deepEqual(D.dropField(q, 'rows', 'Region').drills, [])
  assert.deepEqual(D.placeField(q, 'columns', 'Region').drills, [])
  assert.deepEqual(D.placeField(q, 'columns', 'City').drills, q.drills, 'a level below may be a column')
})

test('the filter of a value: a NULL on its own, a number as one even when written as text, a text of digits as text', () => {
  const m = model()
  const f = (a, v) => D.valueFilter(m, a, v, type)
  assert.deepEqual(f('Region', null), { attribute: 'Region', op: 'is_null' })
  assert.deepEqual(f('Region', '007'), { attribute: 'Region', op: '=', value: '007' })
  assert.deepEqual(f('Order date.year', 2025), { attribute: 'Order date.year', op: '=', value: 2025 })
  assert.deepEqual(f('Order date.month', '5'), { attribute: 'Order date.month', op: '=', value: 5 })
  assert.deepEqual(f('Order date.day', '2025-05-03'), { attribute: 'Order date.day', op: '=', value: '2025-05-03' })
  assert.deepEqual(f('Region', ''), { attribute: 'Region', op: '=', value: '' }, 'an empty text is a value')
})

test('a hierarchy that begins with another level, or is gone, leaves the question; renamed levels are followed', () => {
  const m = model()
  const q = D.placeHierarchy(base(), m, 'Geography')
  assert.equal(D.pruneQuestion(q, m), q)
  assert.equal(D.pruneQuestion(q, { ...m, hierarchies: [{ name: 'Geography', levels: ['Region', 'Shop'] }] }), q)
  assert.deepEqual(D.pruneQuestion(q, { ...m, hierarchies: [{ name: 'Geography', levels: ['City', 'Region'] }] }).drills, [])
  assert.deepEqual(D.pruneQuestion(q, { ...m, hierarchies: [] }).drills, [])
  assert.deepEqual(D.renameInQuestion(q, 'Region', 'Area').drills, [{ hierarchy: 'Geography', level: 'Area' }])
})

test('two hierarchies cannot show the same level in the rows', () => {
  const m = { ...model(), hierarchies: [...model().hierarchies, { name: 'Other', levels: ['Region', 'Channel'] }] }
  const q = D.placeHierarchy(D.placeHierarchy(base(), m, 'Geography'), m, 'Other')
  assert.deepEqual(q.drills.map((d) => d.hierarchy), ['Other'])
  assert.deepEqual(q.rows, ['Region'])
})

// ── the words ──
test('every language has the words of the columns and the hierarchies', () => {
  const read = (l) => readFileSync(new URL(`../i18n/locales/${l}.gen.ts`, import.meta.url), 'utf8')
  for (const l of ['en', 'it', 'de', 'fr', 'es']) {
    const text = read(l)
    for (const k of ['columns', 'dropColumns', 'addToColumns', 'hierarchies', 'addHierarchyToRows', 'columnsNeedMeasure', 'showMoreRows']) {
      assert.ok(new RegExp(`\\n    "${k}": `).test(text), `${l}: ${k}`)
    }
  }
})
