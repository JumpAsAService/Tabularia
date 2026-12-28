// What Verify, Publish and «Refresh now» tell on the diagram of a semantic model (composables/semanticStory.ts,
// composables/useSemanticStory.ts): the order of the light, the ticks only where the engine counted, the
// problem that is opened, and the page's own side of it.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { readFileSync } from 'node:fs'

register('./alias-hooks.mjs', import.meta.url)
const S = await import('../composables/semanticStory.ts')
const C = await import('../composables/semanticCanvas.ts')
const D = await import('../composables/semanticDesign.ts')
const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8')

/** sales → customers → cities (two columns), sales → products */
const model = () => {
  let m = D.setFacts(D.emptyModel(), 1, 'sales')
  m = D.addTable(m, { alias: 'customers', datasource_id: 2, from: 'sales', on: [['customer_id', 'id']] })
  m = D.addTable(m, { alias: 'cities', datasource_id: 3, from: 'customers', on: [['city', 'name'], ['country', 'country']] })
  return D.addTable(m, { alias: 'products', datasource_id: 4, from: 'sales', on: [['product_id', 'id']] })
}

test('a join has a line for each pair of columns, with the id it is drawn with', () => {
  const m = model()
  const lines = S.joinLines(m)
  assert.deepEqual(lines, [
    { id: 'customers:0', source: 'sales', target: 'customers' },
    { id: 'cities:0', source: 'customers', target: 'cities' },
    { id: 'cities:1', source: 'customers', target: 'cities' },
    { id: 'products:0', source: 'sales', target: 'products' },
  ])
  const at = Object.fromEntries(['sales', 'customers', 'cities', 'products'].map((a, i) => [a, { x: i * 300, y: 0 }]))
  assert.deepEqual(new Set(lines.map((l) => l.id)), new Set(C.joinEdges(m, at, () => []).map((e) => e.id)))
  // a join still without its columns is one line; one that starts from a table that is not there is none
  const bare = { ...m, tables: [{ alias: 'x', datasource_id: 9, join: { from: 'sales', on: [] } }, { alias: 'y', datasource_id: 9, join: { from: 'gone', on: [['a', 'b']] } }, { alias: 'z', datasource_id: 9 }] }
  assert.deepEqual(S.joinLines(bare), [{ id: 'x:0', source: 'sales', target: 'x' }])
})

test('the light goes from the facts to the dimensions, and back the way the tables are joined', () => {
  const out = S.storyWave(model())
  assert.equal(out.last, 2)
  assert.deepEqual(Object.fromEntries(out.nodes), { sales: 0, customers: 1, cities: 2, products: 1 })
  assert.deepEqual(out.edges.get('cities:1'), { at: 1, back: false })
  const back = S.storyWave(model(), true)
  assert.deepEqual(Object.fromEntries(back.nodes), { sales: 2, customers: 1, cities: 0, products: 1 })
  assert.deepEqual(back.edges.get('cities:0'), { at: 0, back: true })
  // each line arrives as its table lights up, whichever the way
  assert.deepEqual(back.edges.get('customers:0'), { at: 1, back: true })
  // the facts alone: their card is all there is
  assert.deepEqual([...S.storyWave(D.setFacts(D.emptyModel(), 1, 'sales'), true).nodes], [['sales', 0]])
})

test('a tick is only for a key the engine counted and found unique', () => {
  assert.equal(S.checkedOf(null).size, 0) // a model with a problem: nothing was counted
  assert.equal(S.checkedOf('no').size, 0)
  const got = S.checkedOf([null, 3, {}, { table: 'a' }, { table: 'b', repeated_keys: '0' }, { table: 'c', repeated_keys: -1 },
    { table: 'ok', repeated_keys: 0 }, { table: 'no', repeated_keys: 4 }, { table: 'no', repeated_keys: 0 }])
  assert.deepEqual([...got], [['ok', 'ok'], ['no', 'repeats']])
})

test('the first problem that is about an element is the one opened', () => {
  let m = model()
  m = D.addAttribute(m, { table: 'products', column: 'category' })
  m = D.addMeasure(m, 'Revenue')
  m = D.addHierarchy(m, 'Goods')
  const at = (...paths) => S.firstProblem(m, paths.map((path) => ({ path, message: 'x' })))
  assert.deepEqual(at('facts.datasource_id'), { kind: 'table', key: 'sales' })
  assert.deepEqual(at('tables[1].datasource_id'), { kind: 'table', key: 'cities' })
  assert.deepEqual(at('tables[1].join.on[0]'), { kind: 'join', key: 'cities' })
  assert.deepEqual(at('attributes[0].column'), { kind: 'attribute', key: D.attributesOf(m)[0].name })
  assert.deepEqual(at('measures[0].expression'), { kind: 'measure', key: D.measuresOf(m)[0].name })
  assert.deepEqual(at('hierarchies[0].levels'), { kind: 'hierarchy', key: 0 })
  assert.deepEqual(at('model', 'measures[0]'), { kind: 'measure', key: D.measuresOf(m)[0].name })
  // about the model as a whole, or about what is not there: the band on top says it
  for (const none of ['model', '', 'materialized.name', 'tables[9]', 'measures[7]', 'hierarchies[4]', 'row_rules[0]', 'aggregates[0]']) assert.equal(at(none), null, none)
  assert.equal(S.firstProblem(m, []), null)
})

test('two versions are the same drawing when their tables and joins are', () => {
  const m = model()
  assert.equal(S.sameTables(m, D.addMeasure(D.setPosition(model(), 'sales', { x: 9, y: 9 }), 'Revenue')), true)
  assert.equal(S.sameTables(m, D.setFacts(m, 7, 'sales')), false)
  assert.equal(S.sameTables(m, D.removeTable(m, 'cities').model), false)
  assert.equal(S.sameTables(m, null), false)
})

test('the seconds of a run already going are its own, and never less than none', () => {
  const today = Date.parse('2026-12-28T10:00:10Z')
  assert.equal(S.runSince('2026-12-28T10:00:03Z', 50_000, today), 43_000)
  assert.equal(S.runSince('2026-12-28T10:00:30Z', 50_000, today), 50_000) // a clock ahead of this one
  for (const none of [null, undefined, 'soon']) assert.equal(S.runSince(none, 50_000, today), 50_000)
})

const page = read('../pages/semantic-models/[id].vue')
const part = (from, to) => page.slice(page.indexOf(from), page.indexOf(to, page.indexOf(from)))

test('the check is told only on the model that was checked, and a save alone opens nothing', () => {
  const verify = part('async function verify()', 'async function publish()')
  // «the one that was checked» is the draft as it was saved: what was typed while it was being saved was not sent
  assert.match(verify, /const sent = savedContent\.value[\s\S]*api\.check\(id, \{ version: 'draft', keys: true \}\)[\s\S]*if \(modelDirty\.value \|\| savedContent\.value !== sent\) return\n[\s\S]*story\.checked\(model\.value, r\.keys\)/)
  assert.doesNotMatch(part('async function saveNow', 'async function refreshMeta'), /openProblem|story\./)
  assert.match(part('async function publish()', 'async function restore'), /if \(!modelDirty\.value\) [^\n]*story\.published\(model\.value\)/)
})

test('the joins are at work only when they are those of the version being written', () => {
  assert.match(page, /const drawsRun = .*w\.version === detail\.value\?\.published_version\) && sameTables\(model\.value, publishedModel\.value\)/)
  assert.match(page, /const writing = computed\(\(\) => lastRun\.value\?\.status === 'STARTED' && drawsRun\(lastRun\.value\)\)/)
})

test('what a run says is under the button that starts it', () => {
  const button = page.indexOf('data-refresh')
  for (const said of ['class="lastrun small"', 'class="err small">{{ lastRun.error }}', 'class="rwarn small"']) assert.ok(page.indexOf(said) > button, said)
  assert.match(page, /\.lastrun \{[^}]*min-height: 2\.9em/)
  // and the list of the aggregates above it, which a run may change, does not push it away
  assert.match(part('watch(runs, async', 'watch([selection, model]'), /panel\.scrollTop \+= \(top\(\) \?\? was\) - was/)
})

test('one light at a time on a diagram, and it stays on the joins that move', async () => {
  const { takeLight } = await import('../composables/flowWave.ts')
  const root = {}, other = {}, out = []
  const a = () => out.push('a'), b = () => out.push('b')
  takeLight(root, a); takeLight(root, a) // one's own is not put out by oneself
  takeLight(other, b)
  assert.deepEqual(out, [])
  takeLight(root, b)
  assert.deepEqual(out, ['a'])
  takeLight(root, a)
  assert.deepEqual(out, ['a', 'b'])
  const story = read('../composables/useSemanticStory.ts')
  assert.equal(story.match(/takeLight\(root, giveWay\)\n    lights\.push\(playWave/g).length, 2)
  // a thread in the hand has the eye: the ticks are put, no light runs under it
  assert.match(story, /const still = .*'linking' in root\.dataset/)
  assert.match(read('../composables/flowWave.ts'), /moved\.observe\(path, \{ attributeFilter: \['d'\] \}\)/)
})
