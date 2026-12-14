// The semantic model's question: attributes spread into columns, hierarchies in the rows that go down when a
// value is clicked, and the header of an answer with columns. The pure parts, no screen here.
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
test('a hierarchy goes to the rows at its first level, hidden or not, and is drilled to nothing', () => {
  const m = model()
  let q = D.placeField(base(), 'rows', 'Channel')
  q = D.placeHierarchy(q, m, 'Geography')
  assert.deepEqual(q.rows, ['Channel', 'Region'])
  assert.deepEqual(q.drills, [{ hierarchy: 'Geography', level: 'Region', path: [] }])
  assert.equal(D.canDrillDown(q, m, 'Region'), true)
  assert.equal(D.canDrillDown(q, m, 'Channel'), false)
  // a hierarchy of one level cannot go down
  assert.equal(D.canDrillDown(D.placeHierarchy(base(), m, 'Short'), m, 'Channel'), false)
  assert.equal(D.placeHierarchy(base(), m, 'Ghost').rows.length, 0)
  // asked again it starts again, in the place it was
  const down = D.drillDown(q, m, 'Region', 'North')
  assert.deepEqual(D.placeHierarchy(down, m, 'Geography').rows, ['Channel', 'Region'])
  assert.deepEqual(D.placeHierarchy(down, m, 'Geography').drills[0].path, [])
})

test('going down replaces the level with the next and asks the chosen value, beside the person\'s own filters', () => {
  const m = model()
  let q = D.placeField(D.placeHierarchy(D.placeField(base(), 'rows', 'Channel'), m, 'Geography'), 'rows', 'Id')
  q = { ...q, filters: [{ attribute: 'Channel', op: '=', text: 'Web' }] }
  q = D.drillDown(q, m, 'Region', 'North')
  assert.deepEqual(q.rows, ['Channel', 'City', 'Id'])
  assert.deepEqual(q.drills, [{ hierarchy: 'Geography', level: 'City', path: [{ level: 'Region', value: 'North' }] }])
  assert.deepEqual(q.filters, [{ attribute: 'Channel', op: '=', text: 'Web' }])  // the person's filters are theirs
  const ask = D.buildAsk(q, m, type, { version: 'draft' })
  assert.deepEqual(ask.attributes, ['Channel', 'City', 'Id'])
  assert.deepEqual(ask.filters, [{ attribute: 'Channel', op: '=', value: 'Web' }, { attribute: 'Region', op: '=', value: 'North' }])
  q = D.drillDown(q, m, 'City', 'Turin')
  assert.deepEqual(q.rows, ['Channel', 'Shop', 'Id'])
  assert.deepEqual(D.buildAsk(q, m, type, { version: 'draft' }).filters.slice(1), [
    { attribute: 'Region', op: '=', value: 'North' }, { attribute: 'City', op: '=', value: 'Turin' }])
  // the last level goes no further
  assert.equal(D.canDrillDown(q, m, 'Shop'), false)
  assert.equal(D.drillDown(q, m, 'Shop', 'S1'), q)
  // and a column that is no level does not drill
  assert.equal(D.drillDown(q, m, 'Id', 3), q)
})

test('the sort follows the level it was on, and a level already in the rows is not there twice', () => {
  const m = model()
  let q = { ...D.placeField(D.placeHierarchy(base(), m, 'Geography'), 'rows', 'City'), sort: { by: 'Region', direction: 'asc' } }
  q = D.drillDown(q, m, 'Region', 'North')
  assert.deepEqual(q.rows, ['City'])
  assert.deepEqual(q.sort, { by: 'City', direction: 'asc' })
  // a level that was a column goes out of the columns
  const withCol = D.placeField(D.placeHierarchy(base(), m, 'Geography'), 'columns', 'City')
  const down = D.drillDown(withCol, m, 'Region', 'North')
  assert.deepEqual([down.rows, down.columns], [['City'], []])
})

test('the path goes back to any step: the filters below go and that level is shown again', () => {
  const m = model()
  let q = D.placeHierarchy(base(), m, 'Geography')
  q = D.drillDown(D.drillDown(q, m, 'Region', 'North'), m, 'City', 'Turin')
  assert.deepEqual(D.drillTrail(q.drills[0]).map((c) => [c.depth, c.value, c.level]), [[0, undefined, undefined], [1, 'North', 'Region'], [2, 'Turin', 'City']])
  const mid = D.drillTo(q, m, 'Geography', 1)
  assert.deepEqual(mid.rows, ['City'])
  assert.deepEqual(mid.drills[0], { hierarchy: 'Geography', level: 'City', path: [{ level: 'Region', value: 'North' }] })
  assert.deepEqual(D.buildAsk(mid, m, type, { version: 'draft' }).filters, [{ attribute: 'Region', op: '=', value: 'North' }])
  const top = D.drillTo(q, m, 'Geography', 0)
  assert.deepEqual([top.rows, top.drills[0].path], [['Region'], []])
  assert.equal('filters' in D.buildAsk(top, m, type, { version: 'draft' }), false)
  // nowhere to go: the same question
  assert.equal(D.drillTo(top, m, 'Geography', 0), top)
  assert.equal(D.drillTo(q, m, 'Ghost', 0), q)
})

test('removing the level from the rows ends the drill, and the filters of its steps with it', () => {
  const m = model()
  const q = D.drillDown(D.placeHierarchy(base(), m, 'Geography'), m, 'Region', 'North')
  const gone = D.dropField(q, 'rows', 'City')
  assert.deepEqual(gone.drills, [])
  assert.equal('filters' in D.buildAsk(gone, m, type, { version: 'draft' }), false)
  // moved to the columns, it is not a row any more either
  assert.deepEqual(D.placeField(q, 'columns', 'City').drills, [])
})

test('a null is a filter on its own, a date level is asked with the kind it has', () => {
  const m = model()
  let q = D.placeHierarchy(base(), m, 'Geography')
  q = D.drillDown(q, m, 'Region', null)
  assert.deepEqual(D.buildAsk(q, m, type, { version: 'draft' }).filters, [{ attribute: 'Region', op: 'is_null' }])
  let c = D.placeHierarchy(base(), m, 'Calendar')
  c = D.drillDown(c, m, 'Order date.year', 2025)           // a number stays a number
  c = D.drillDown(c, m, 'Order date.quarter', 2)
  c = D.drillDown(c, m, 'Order date.month', '5')           // a number the answer wrote as text is sent as one
  assert.deepEqual(c.rows, ['Order date.day'])
  assert.deepEqual(D.buildAsk(c, m, type, { version: 'draft' }).filters, [
    { attribute: 'Order date.year', op: '=', value: 2025 }, { attribute: 'Order date.quarter', op: '=', value: 2 },
    { attribute: 'Order date.month', op: '=', value: 5 }])
  assert.deepEqual(D.buildAsk(c, m, type, { version: 'draft' }).attributes, ['Order date.day'])
  // the last level is a date: its value is the ISO text the answer gave
  assert.equal(D.canDrillDown(c, m, 'Order date.day'), false)
})

test('a number in the text of a text attribute stays text', () => {
  const m = model()
  const q = D.drillDown(D.placeHierarchy(base(), m, 'Geography'), m, 'Region', '007')
  assert.deepEqual(D.buildAsk(q, m, type, { version: 'draft' }).filters, [{ attribute: 'Region', op: '=', value: '007' }])
})

test('a drill of a hierarchy that changed, or whose level left the rows, leaves the question', () => {
  const m = model()
  const q = D.drillDown(D.placeHierarchy(base(), m, 'Geography'), m, 'Region', 'North')
  assert.equal(D.pruneQuestion(q, m), q)
  const changed = { ...m, hierarchies: [{ name: 'Geography', levels: ['Region', 'Shop', 'City'] }] }
  assert.deepEqual(D.pruneQuestion(q, changed).drills, [])
  assert.deepEqual(D.pruneQuestion(q, { ...m, hierarchies: [] }).drills, [])
  // its levels renamed: the drill follows
  const r = D.renameInQuestion(q, 'Region', 'Area')
  assert.deepEqual(r.drills[0].path, [{ level: 'Area', value: 'North' }])
  assert.equal(D.renameInQuestion(q, 'City', 'Town').drills[0].level, 'Town')
})

test('two hierarchies cannot show the same level in the rows', () => {
  const m = { ...model(), hierarchies: [...model().hierarchies, { name: 'Other', levels: ['Region', 'Channel'] }] }
  const q = D.placeHierarchy(D.placeHierarchy(base(), m, 'Geography'), m, 'Other')
  assert.deepEqual(q.drills.map((d) => d.hierarchy), ['Other'])
  assert.deepEqual(q.rows, ['Region'])
})

test('a drilled hierarchy beside columns: the steps and the columns are all asked', () => {
  const m = model()
  let q = D.placeField(D.placeHierarchy(base(), m, 'Geography'), 'columns', 'Channel')
  q = D.drillDown(q, m, 'Region', 'North')
  const ask = D.buildAsk(q, m, type, { version: 'published' })
  assert.deepEqual([ask.attributes, ask.columns, ask.filters], [['City'], ['Channel'], [{ attribute: 'Region', op: '=', value: 'North' }]])
})

// ── the words ──
test('every language has the words of the columns and the drill', () => {
  const read = (l) => readFileSync(new URL(`../i18n/locales/${l}.gen.ts`, import.meta.url), 'utf8')
  for (const l of ['en', 'it', 'de', 'fr', 'es']) {
    const text = read(l)
    for (const k of ['columns', 'dropColumns', 'addToColumns', 'hierarchies', 'addHierarchyToRows', 'drillPath', 'drillAll', 'drillInto', 'columnsNeedMeasure', 'showMoreRows']) {
      assert.ok(new RegExp(`\\n    "${k}": `).test(text), `${l}: ${k}`)
    }
  }
})
