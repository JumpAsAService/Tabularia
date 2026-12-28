// What an element of a semantic model reads, as its canvas shows it (composables/semanticReads.ts).
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { readFileSync } from 'node:fs'

register('./alias-hooks.mjs', import.meta.url)
globalThis.window = { addEventListener() {}, matchMedia: () => ({ matches: false }) }
const R = await import('../composables/semanticReads.ts')
const D = await import('../composables/semanticDesign.ts')
const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8')

const table = (alias, from) => ({ alias, datasource_id: 1, join: { from, on: [['id', 'id']] } })
const model = (over = {}) => ({
  ...D.emptyModel(),
  facts: { alias: 'sales', datasource_id: 1 },
  tables: [table('customers', 'sales'), table('regions', 'customers'), table('products', 'sales'), table('h', 'sales'), table('h_wide', 'sales')],
  attributes: [
    { name: 'Region', table: 'regions', column: 'name' }, { name: 'Category', table: 'products', column: 'category' }, { name: 'Product', table: 'products', column: 'name' },
    { name: 'Sold on', table: 'sales', column: 'sold_on', dates: true }, { name: 'Full name', table: 'customers', expression: "[customers.first] + ' ' + [customers.last]" },
  ],
  hierarchies: [{ name: 'Goods', levels: ['Category', 'Product'] }, { name: 'Sold on', levels: ['Sold on.year', 'Sold on.month'] }],
  measures: [
    { name: 'Revenue', expression: 'SUM([sales.quantity] * [sales.price])' }, { name: 'Regions', expression: 'COUNTDISTINCT([regions.name])' },
    { name: 'Margin', expression: '[Revenue] - SUM([products.cost])' }, { name: 'Loop', expression: '[Loop] + [Back] + SUM([sales.id])' }, { name: 'Back', expression: '[Loop]' },
    { name: 'Wide', expression: 'MAX([h_wide.Day.year])' }, { name: 'Half', expression: 'SUM([sales.qua' }, { name: 'Wrong', expression: 'SUM([nowhere.x] + [' },
    { name: 'Stock', expression: 'SUM([sales.quantity])', semi_additive: [{ attribute: 'Sold on', take: 'last' }] },
  ],
  aggregates: [{ name: 'By', grain: ['Category', 'Region', 'Sold on.month'] }],
  row_rules: [{ attribute: 'Region', permissions: { datasource_id: null, who: '', value: '' } }],
  ...over,
})
/** Every column in the order of its turn, the joins, where the ways start. */
const reads = (kind, key, m = model()) => {
  const r = R.readsOf(m, { kind, key })
  return r && [[...r.columns].flatMap(([t, cs]) => [...cs].map(([c, n]) => [n, `${t}.${c}`])).sort((a, b) => a[0] - b[0]).map((x) => x[1]), r.joins, r.start]
}

test('a measure reads the columns its formula names, in their order, and the joins up to the facts', () => {
  assert.deepEqual(reads('measure', 'Revenue'), [['sales.quantity', 'sales.price'], [], ['sales']])
  assert.deepEqual(reads('measure', 'Regions'), [['regions.name'], ['regions', 'customers'], ['regions']])
  assert.deepEqual(reads('measure', 'Margin'), [['sales.quantity', 'sales.price', 'products.cost'], ['products'], ['sales', 'products']])
  assert.deepEqual(reads('measure', 'Loop'), [['sales.id'], [], ['sales']]) // it names itself, and one that names it
  assert.deepEqual(reads('measure', 'Wide'), [['h_wide.Day.year'], ['h_wide'], ['h_wide']]) // «h» is a table too
  assert.deepEqual(reads('measure', 'Stock')[0], ['sales.quantity', 'sales.sold_on'])
})

test('attributes, hierarchies, aggregates, row rules and tables', () => {
  assert.deepEqual(reads('attribute', 'Full name'), [['customers.first', 'customers.last'], ['customers'], ['customers']])
  assert.deepEqual(reads('attribute', 'Sold on'), [['sales.sold_on'], [], ['sales']])
  assert.deepEqual(reads('hierarchy', 0), [['products.category', 'products.name'], ['products'], ['products']])
  assert.deepEqual(reads('hierarchy', 1)[0], ['sales.sold_on'])
  assert.deepEqual(reads('aggregate', 0), [['products.category', 'regions.name', 'sales.sold_on'], ['products', 'regions', 'customers'], ['products', 'regions', 'sales']])
  assert.deepEqual(reads('rule', 0)[0], ['regions.name'])
  assert.deepEqual(reads('table', 'regions'), [[], ['regions', 'customers'], ['regions']])
  assert.equal(reads('table', 'sales'), null)
  assert.equal(reads('join', 'customers'), null)
  assert.equal(R.readsOf(model(), null), null)
})

test('a formula half written, a loose table, a circle: nothing breaks', () => {
  assert.doesNotThrow(() => reads('measure', 'Half'))
  assert.equal(reads('measure', 'Wrong'), null)
  assert.equal(reads('measure', 'Gone'), null)
  assert.equal(reads('table', 'loose', D.addLoose(model(), { alias: 'loose', datasource_id: 9 })), null)
  assert.deepEqual(reads('table', 'a', model({ tables: [table('a', 'b'), table('b', 'a')] }))[1], ['a', 'b'])
})

test('the light goes from the nearest table read to the facts, against the joins', () => {
  const m = model()
  const edges = [['customers', 'sales'], ['regions', 'customers'], ['products', 'sales']].map(([t, from]) => ({ id: `${t}:0`, table: t, source: from, target: t }))
  const w = R.readsWave(R.readsOf(m, { kind: 'measure', key: 'Regions' }), edges)
  assert.deepEqual([...w.nodes], [['regions', 0], ['customers', 1], ['sales', 2]])
  assert.deepEqual([...w.edges], [['customers:0', { at: 1, back: true }], ['regions:0', { at: 0, back: true }]])
  assert.equal(w.last, 2)
  assert.equal(R.readsWave(R.readsOf(m, { kind: 'aggregate', key: 0 }), edges).nodes.get('sales'), 0)
})

test('the canvas lights what is read, and the light is for a choice made by hand', () => {
  const canvas = read('../components/semantic/SmCanvas.vue')
  assert.match(canvas, /readsOf\(props\.model, props\.selection\)/)
  // attributes, not classes: a class that changes on the canvas has the style of all its cards worked out again
  assert.match(canvas, /:data-tracing=\"path\.size \? '' : undefined\" :data-hand=/)
  assert.match(canvas, /\.smc\[data-tracing\] :deep/)
  assert.match(read('../components/semantic/SmCanvasNode.vue'), /\[data-hand\] \.col\.read::before/)
  // the light waits for the card to be still, not for a time: a browser that scrolls for longer put it out
  assert.match(canvas, /addEventListener\('scroll', \(\) => \{ clearTimeout\(timer\); timer = setTimeout\(end, 150\) \}/)
  const light = read('../composables/useReadsLight.ts')
  assert.match(light, /if \(mine !== turn \|\| mine === given \|\| !hand\.value \|\| !reads\.joins\.length\) return/)
  // one light at a time: it puts out the one that is there, and gives way to the one that comes; its rows are brought in sight all the same
  assert.match(light, /takeLight\(root\.value, giveWay\)\n    await nextTick\(\)/)
  assert.match(light, /await act\.show\(reads, hand\.value\)\n    if \(mine !== turn \|\| mine === given/)
  assert.match(light, /!selectionIn\(act\.model\(\), was\)/) // renamed: no second light
  assert.match(read('../components/semantic/SmCanvasNode.vue'), /prefers-reduced-motion: no-preference/)
})
