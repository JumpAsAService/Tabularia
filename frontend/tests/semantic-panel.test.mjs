// The panel beside the diagram of a semantic model: the way a change goes, the keys of its rows and the
// row one comes back to (composables/semanticPanel.ts).
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { registerHooks } from 'node:module'
import test from 'node:test'

registerHooks({
  resolve(specifier, context, next) {
    if (specifier.startsWith('~/')) return next(new URL(`../${specifier.slice(2)}.ts`, import.meta.url).href, context)
    return next(specifier, context)
  },
})
const P = await import('../composables/semanticPanel.ts')
const D = await import('../composables/semanticDesign.ts')

const model = {
  facts: { alias: 'f', datasource_id: 1 },
  tables: [{ alias: 'd', datasource_id: 2, join: { from: 'f', on: [['a', 'b']] } }],
  attributes: [{ name: 'City', table: 'd', column: 'city' }],
  measures: [{ name: 'Lines', expression: 'COUNT([f.id])' }, { name: 'Total', expression: 'SUM([f.x])' }],
  hierarchies: [{ name: 'Places', levels: [] }, { name: 'Places', levels: ['City'] }],
  aggregates: [{ name: 'By city', grain: ['City'] }],
  row_rules: [{ attribute: 'City', permissions: { datasource_id: 3, who: 'who', value: 'v' } }],
}
const at = (kind, key) => ({ kind, key })

test('into a part, back to the list, from one to another; the same part moves nothing', () => {
  assert.equal(P.panelWay(null, at('measure', 'Lines'), model, model), 1)
  assert.equal(P.panelWay(at('measure', 'Lines'), null, model, model), -1)
  assert.equal(P.panelWay(at('measure', 'Lines'), at('table', 'd'), model, model), 0)
  assert.equal(P.panelWay(at('hierarchy', 0), at('hierarchy', 1), model, model), 0)
  assert.equal(P.panelWay(at('measure', 'Lines'), at('measure', 'Lines'), model, model), null)
  assert.equal(P.panelWay(null, null, model, model), null)
})

test('a new name is the same part', () => {
  const next = D.renameItem(model, 'Total', 'Sum')
  assert.equal(P.panelWay(at('measure', 'Total'), at('measure', 'Sum'), model, next), null)
  // another measure chosen, while nothing was renamed, is another part
  assert.equal(P.panelWay(at('measure', 'Total'), at('measure', 'Lines'), model, model), 0)
})

test('a row keeps its key when another one goes, and namesakes are told apart', () => {
  assert.deepEqual(P.partKeys(['a', 'b', 'a', 'a']), ['a#0', 'b#0', 'a#1', 'a#2'])
  assert.deepEqual(P.partKeys([]), [])
  const [first, second] = P.rowKeys.measure(model)
  assert.notEqual(first, second)
  assert.deepEqual(P.rowKeys.measure(D.removeMeasure(model, 'Lines')), [second])
  assert.equal(new Set([...P.rowKeys.hierarchy(model), ...P.rowKeys.aggregate(model), ...P.rowKeys.rule(model), first, second]).size, 6)
})

test('the row one comes back to: by name, by place, and none for what has no row', () => {
  assert.equal(P.rowKeyOf(model, at('measure', 'Total')), 'measure:Total#0')
  assert.equal(P.rowKeyOf(model, at('hierarchy', 1)), 'hierarchy:Places#1')
  assert.equal(P.rowKeyOf(model, at('aggregate', 0)), 'aggregate:By city#0')
  assert.equal(P.rowKeyOf(model, at('rule', 0)), 'rule:City:3#0')
  for (const sel of [null, at('measure', 'Gone'), at('hierarchy', 9), at('table', 'd'), at('join', 'd'), at('attribute', 'City')]) assert.equal(P.rowKeyOf(model, sel), null)
})

test('the list stays on the page behind the open part, and its rows are named', () => {
  const page = readFileSync(new URL('../pages/semantic-models/[id].vue', import.meta.url), 'utf8')
  assert.match(page, /<div v-show="!selection" ref="listEl" v-rows=/)
  assert.match(page, /<div v-if="selection" ref="inspectorEl"/)
  const parts = readFileSync(new URL('../components/semantic/SmModelParts.vue', import.meta.url), 'utf8')
  assert.match(parts, /<div class="parts" @click\.capture="followRemoval">/, 'a row taken off with a key leaves the focus on the next one')
  assert.doesNotMatch(parts, /:key="i" class="row"/, 'by its place, taking the first row off would take the last one off the page')
  for (const kind of ['measure', 'hierarchy', 'aggregate', 'rule']) assert.match(parts, new RegExp(`:key="rowKey\\.${kind}\\[\\w\\]" class="row" data-part :data-key="rowKey\\.${kind}\\[\\w\\]"`))
})
