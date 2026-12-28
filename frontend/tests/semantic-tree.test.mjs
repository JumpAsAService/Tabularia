// An answer of a semantic model as a tree (composables/semanticTree.ts): what is asked when a value opens, the lines of the
// table, the columns of the rows opened beside those of the answer, and what stays open when the answer changes. Then the line
// in which the values opened are asked (composables/useAnswerTree.ts), one at a time and never beside the page's question.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const D = await import('../composables/semanticDesign.ts')
const T = await import('../composables/semanticTree.ts')
const { useAnswerTree } = await import('../composables/useAnswerTree.ts')
const { effectScope, nextTick, ref } = await import('vue')
const read = (p) => readFileSync(new URL(`../${p}`, import.meta.url), 'utf8')

const model = {
  facts: { alias: 's', datasource_id: 1 }, tables: [],
  attributes: [...['Region', 'City', 'Shop', 'Channel', 'Kind', 'Item'].map((name) => ({ name, table: 's', column: name.toLowerCase() })), { name: 'Day', table: 's', column: 'day', dates: true }, { name: 'Id', table: 's', column: 'id' }],
  measures: [{ name: 'Revenue', expression: 'SUM([s.amount])' }, { name: 'Mean', expression: 'AVG([s.amount])' }],
  hierarchies: [{ name: 'Places', levels: ['Region', 'City', 'Shop'] }, { name: 'Calendar', levels: ['Day.year', 'Day.month'] }, { name: 'Goods', levels: ['Kind', 'Item'] }],
}
const columnType = (alias, column) => (column === 'id' ? 'Int64' : column === 'day' ? 'Date' : 'Utf8')
const base = { ...D.emptyQuestion(), values: ['Revenue', 'Mean'] }
const places = D.placeHierarchy(base, model, 'Places')
const askedOf = (q, over = {}) => ({ q, model, columnType, version: 'published', as: null, ...over })
/** An answer: the attributes, the rows as lists, the measures counted up. */
const answerOf = (names, rows, over = {}) => ({
  columns: [...names.map((name) => ({ name, kind: /year|month|Id/.test(name) ? 'int' : 'text', format: null })), { name: 'Revenue', kind: 'float', format: null }, { name: 'Mean', kind: 'float', format: null }],
  rows: rows.map((r, i) => ({ ...Object.fromEntries(names.map((n, j) => [n, r[j]])), Revenue: i + 1, Mean: 0.5 })), truncated: false, warnings: [], datasources: [], version: 1, engine: 'duckdb', ...over })
const rootsOf = (q, a) => T.rootNodes(T.treeShape({ q, model }), a)
const opening = (node, row, level, over = {}) => ({ key: T.openingKey(node, row), node, row, level, state: 'waiting', answer: null, nodes: [], old: false, error: '', mine: true, ...over })
/** The openings with the rows of one in them. */
const opened = (shape, openings, o, answer) => T.withRows(shape, new Map(openings).set(o.key, o), o.key, answer)
const always = () => 100
const said = (lines) => lines.map((l) => (l.what === 'note' ? `(${l.note})` : Object.values(l.node.at).map((p) => p.map((s) => s.value).join('>')).join(' ')))

// ── what is asked ──

test('a value opens on the next level alone, kept by its own value, with the same measures, version and asker', () => {
  const q = { ...places, filters: [{ attribute: 'Channel', op: '=', text: 'Web' }] }
  const [north] = rootsOf(q, answerOf(['Region'], [['North']]))
  const ask = T.openAsk(askedOf(q, { version: 'draft', as: { kind: 'group', id: 3, label: 'x' } }), { node: north, row: 'Region', level: 'City' }, true)
  assert.deepEqual(ask, {
    measures: ['Revenue', 'Mean'], attributes: ['Region', 'City'], limit: 1000, version: 'draft', explain: true, as: { group_id: 3 },
    filters: [{ attribute: 'Channel', op: '=', value: 'Web' }, { attribute: 'Region', op: '=', value: 'North' }] })
})

test('every other attribute of the row is kept too: a NULL as itself, a number as a number, a text of digits as text', () => {
  let q = D.placeField(D.placeField(places, 'rows', 'Channel'), 'rows', 'Id')
  const [row] = rootsOf(q, answerOf(['Region', 'Channel', 'Id'], [['007', null, '12']]))
  assert.deepEqual(T.openAsk(askedOf(q), { node: row, row: 'Region', level: 'City' }).filters, [
    { attribute: 'Region', op: '=', value: '007' }, { attribute: 'Channel', op: 'is_null' }, { attribute: 'Id', op: '=', value: 12 }])
  q = D.placeHierarchy(base, model, 'Calendar')
  const [year] = rootsOf(q, answerOf(['Day.year'], [[2025]]))
  assert.deepEqual(T.openAsk(askedOf(q), { node: year, row: 'Day.year', level: 'Day.month' }).filters, [{ attribute: 'Day.year', op: '=', value: 2025 }])
})

test('two hierarchies: a row opened along the first opens along the second, with the steps of both', () => {
  const q = D.placeHierarchy(places, model, 'Goods')
  const shape = T.treeShape({ q, model })
  const [root] = rootsOf(q, answerOf(['Region', 'Kind'], [['North', 'Toys']]))
  const o = opening(root, 'Region', 'City')
  const [turin] = T.nodesUnder(shape, o, answerOf(['City'], [['Turin']]))
  assert.deepEqual([T.levelUnder(shape, turin, 'Region'), T.levelUnder(shape, turin, 'Kind')], ['Shop', 'Item'])
  const ask = T.openAsk(askedOf(q), { node: turin, row: 'Kind', level: 'Item' })
  assert.deepEqual(ask.attributes, ['Region', 'City', 'Kind', 'Item'])
  assert.deepEqual(ask.filters.map((f) => `${f.attribute}=${f.value}`), ['Region=North', 'City=Turin', 'Kind=Toys'])
})

test('two hierarchies: a group reached by two ways is two rows, each opened and closed on its own', () => {
  const q = D.placeHierarchy(places, model, 'Goods')
  const shape = T.treeShape({ q, model })
  const [root] = rootsOf(q, answerOf(['Region', 'Kind'], [['North', 'Toys']]))
  let openings = new Map()
  const open = (node, row, level, value) => { const o = opening(node, row, level); openings = opened(shape, openings, o, answerOf([level], [[value]])); return openings.get(o.key).nodes[0] }
  const a = open(open(root, 'Region', 'City', 'Turin'), 'Kind', 'Item', 'Doll')
  const b = open(open(root, 'Kind', 'Item', 'Doll'), 'Region', 'City', 'Turin')
  const lines = T.answerLines(shape, [root], openings, always)
  assert.deepEqual([lines.length, new Set(lines.map((l) => l.key)).size], [5, 5])
  open(a, 'Region', 'Shop', 'S1')
  assert.ok(!openings.has(T.openingKey(b, 'Region')), 'the other one is still closed')
  // the same rows of a new answer are found again
  assert.deepEqual([...T.carriedOver(shape, shape, [root], openings, true).keys()].sort(), [...openings.keys()].sort())
})

test('the order goes down with the rows: by the level, by the measure, or the usual one', () => {
  const by = (q, sort) => T.openAsk(askedOf({ ...q, sort }), { node: rootsOf(q, answerOf(q.rows, [q.rows.map(() => 'x')]))[0], row: 'Region', level: 'City' }).sort
  assert.deepEqual(by(places, { by: 'Region', direction: 'desc' }), [{ by: 'City', direction: 'desc' }])
  assert.deepEqual(by(places, { by: 'Mean', direction: 'asc' }), [{ by: 'Mean', direction: 'asc' }])
  assert.equal(by(places, null), undefined)
  assert.equal(by(D.placeField(places, 'rows', 'Channel'), { by: 'Channel', direction: 'asc' }), undefined, 'every row under a value has the same channel')
  const wide = D.placeField(places, 'columns', 'Channel')
  assert.equal(by(wide, { by: 'Mean', direction: 'asc' }), undefined)
  assert.deepEqual(by(wide, { by: 'Region', direction: 'desc' }), [{ by: 'City', direction: 'desc' }])
})

test('the values on the way are asked for too, once each and before the level that opens: UNFILTERED and a named TOTAL need them', () => {
  // the level that opens is in the rows already
  const q = D.placeField(D.placeField(places, 'rows', 'City'), 'rows', 'Channel')
  const [row] = rootsOf(q, answerOf(['Region', 'City', 'Channel'], [['North', 'Turin', 'Web']]))
  assert.deepEqual(T.openAsk(askedOf(q), { node: row, row: 'Region', level: 'City' }).attributes, ['Region', 'Channel', 'City'])
  // and none of them is a column more
  const shape = T.treeShape({ q: places, model })
  const main = answerOf(['Region'], [['North']])
  const o = opening(rootsOf(places, main)[0], 'Region', 'City')
  let openings = opened(shape, new Map(), o, answerOf(['Region', 'City'], [['North', 'Turin']]))
  const [turin] = openings.get(o.key).nodes
  assert.deepEqual(turin.at.Region.map((s) => s.value), ['North', 'Turin'])
  openings = opened(shape, openings, opening(turin, 'Region', 'Shop'), answerOf(['Region', 'City', 'Shop'], [['North', 'Turin', 'S1']]))
  assert.deepEqual(T.treeColumns(shape, main.columns, openings.values()).map((c) => c.name), ['Region', 'Revenue', 'Mean'])
})

test('a total of more than the opened value is not known under it, and is said once', () => {
  const m = { ...model, measures: [...model.measures, ...Object.entries({ All: 'TOTAL([Revenue])', Share: '[Revenue] / [All]', Pct: 'PERCENT([Revenue])', Here: 'TOTAL([Revenue], "Region")', PctKind: 'percent([Revenue], "Kind")', Text: 'IF([Revenue] > 1, "TOTAL(", "x")' }).map(([name, expression]) => ({ name, expression }))] }
  const at = (levels) => m.measures.map((x) => x.name).filter((n) => D.totalsBeyond(m, n, levels))
  assert.deepEqual(at(['Region']), ['All', 'Share', 'PctKind'])
  assert.deepEqual(at(['Region', 'City']), ['All', 'Share', 'Here', 'PctKind'])
  const q = { ...places, values: ['Revenue', 'Share', 'Pct'] }
  const shape = T.treeShape({ q, model: m })
  const roots = rootsOf(q, answerOf(['Region'], [['North'], ['South']]))
  assert.deepEqual(T.totalsUnder({ q, model: m }, roots[0]), ['Share'])
  const under = [0, 1].map((i) => opening(roots[i], 'Region', 'City'))
  const openings = under.reduce((all, o) => opened(shape, all, o, answerOf(['City'], [['x']])), new Map())
  assert.deepEqual(said(T.answerLines(shape, roots, openings, always, { beyond: () => 'of these rows' })), ['North', 'North>x', '(warning)', 'South', 'South>x'])
})

test('the last level opens no more, nor does a plain attribute, nor a level that is in the columns', () => {
  const shape = T.treeShape({ q: D.placeField(places, 'rows', 'Channel'), model })
  const [root] = rootsOf(D.placeField(places, 'rows', 'Channel'), answerOf(['Region', 'Channel'], [['North', 'Web']]))
  assert.deepEqual([T.levelUnder(shape, root, 'Region'), T.levelUnder(shape, root, 'Channel'), T.levelUnder(shape, root, 'Ghost')], ['City', null, null])
  const shop = { ...root, at: { ...root.at, Region: ['Region', 'City', 'Shop'].map((level) => ({ level, value: 'x', kind: 'text' })) } }
  assert.equal(T.levelUnder(shape, shop, 'Region'), null)
  assert.deepEqual(T.treeShape({ q: D.placeField(places, 'columns', 'City'), model }).levels.Region, ['Region'])
})

// ── the lines ──

const cities = D.placeField(places, 'rows', 'Channel')
function grown() {
  const shape = T.treeShape({ q: cities, model })
  const roots = rootsOf(cities, answerOf(['Region', 'Channel'], [['North', 'Web'], ['South', 'Web']]))
  const north = opening(roots[0], 'Region', 'City')
  let openings = opened(shape, new Map(), north, answerOf(['City'], [['Turin'], ['Milan']]))
  const [turin] = openings.get(north.key).nodes
  const t = opening(turin, 'Region', 'Shop')
  openings = opened(shape, openings, t, answerOf(['Shop'], [['S1']]))
  return { shape, roots, openings, north, t }
}

test('the rows of a value come under it, a step in, and the row stays with its own numbers', () => {
  const { shape, roots, openings } = grown()
  const lines = T.answerLines(shape, roots, openings, always)
  assert.deepEqual(said(lines), ['North Web', 'North>Turin Web', 'North>Turin>S1 Web', 'North>Milan Web', 'South Web'])
  assert.deepEqual(lines.map((l) => l.under), [null, lines[0].key, lines[1].key, lines[0].key, null])
  assert.equal(T.measureCellAt(lines[0].node, 'Revenue'), 1)
  assert.equal(new Set(lines.map((l) => l.key)).size, 5)
  assert.deepEqual(T.levelsOpen(shape, openings.values()), { Region: 3, Channel: 1 })
  assert.equal(T.rowSaid(shape, lines[2].node, (s) => String(s.value)), 'North › Turin › S1 · Web')
})

test('two groups a text cannot tell apart are two rows', () => {
  const shape = T.treeShape({ q: places, model })
  const keys = T.rootNodes(shape, answerOf(['Region'], [[null], [null], [undefined]])).map((n) => n.key)
  assert.equal(new Set(keys).size, 3)
})

test('each group has its own limit: a value with many rows hides none of the rows of the answer', () => {
  const shape = T.treeShape({ q: places, model })
  const roots = rootsOf(places, answerOf(['Region'], [['North'], ['South']]))
  const north = opening(roots[0], 'Region', 'City')
  const many = Array.from({ length: 1000 }, (_, i) => [`c${i}`])
  const openings = opened(shape, new Map(), north, answerOf(['City'], many, { truncated: true }))
  const few = T.answerLines(shape, roots, openings, (g) => (g ? 3 : 200))
  assert.deepEqual(said(few), ['North', 'North>c0', 'North>c1', 'North>c2', '(more)', 'South'])
  assert.deepEqual([few[4].shown, few[4].total, few[4].text], [3, 1000, '+'])
  // all of them shown: that there are others is still said
  const all = T.answerLines(shape, roots, openings, () => 1000)
  assert.deepEqual([all.length, said(all).at(-2)], [1003, '(cut)'])
})

test('what went wrong, what was stopped, and no rows at all are said under the row', () => {
  const shape = T.treeShape({ q: places, model })
  const roots = rootsOf(places, answerOf(['Region'], [['North'], ['South']]))
  const with_ = (over) => T.answerLines(shape, roots, new Map([[T.openingKey(roots[0], 'Region'), opening(roots[0], 'Region', 'City', over)]]), always)
  assert.deepEqual(said(with_({ state: 'failed', error: 'no memory' })), ['North', '(failed)', 'South'])
  assert.equal(with_({ state: 'failed', error: 'no memory' })[1].text, 'no memory')
  assert.deepEqual(said(with_({ state: 'stopped' })), ['North', '(stopped)', 'South'])
  assert.deepEqual(said(with_({ state: 'here', answer: answerOf(['City'], []) })), ['North', '(empty)', 'South'])
  assert.deepEqual(said(with_({ state: 'waiting' })), ['North', 'South'], 'waiting puts nothing under it')
  const refused = T.answerLines(shape, roots, new Map(), always, { refused: T.openingKey(roots[1], 'Region') })
  assert.deepEqual(said(refused), ['North', 'South', '(refused)'])
  assert.equal(refused[1].open.Region, undefined)
})

test('a warning only the rows opened have is said once, under them', () => {
  const shape = T.treeShape({ q: places, model })
  const roots = rootsOf(places, answerOf(['Region'], [['North'], ['South']]))
  const w = (message) => ({ warnings: [{ code: 'x', message }, { code: 'y', message: 'known' }] })
  let openings = opened(shape, new Map(), opening(roots[0], 'Region', 'City'), answerOf(['City'], [['a']], w('of the month')))
  openings = opened(shape, openings, opening(roots[1], 'Region', 'City'), answerOf(['City'], [['b']], w('of the month')))
  assert.deepEqual(said(T.answerLines(shape, roots, openings, always, { told: ['known'] })), ['North', 'North>a', '(warning)', 'South', 'South>b'])
})

// ── the columns ──

test('with columns the rows opened go under the combinations of the answer; one they lack is empty, one it lacks is not lost', () => {
  const pivot = (values, measure = 'Revenue') => ({ name: values.join('_'), kind: 'float', format: null, pivot: { attributes: ['Channel'], values, measure } })
  const q = D.placeField({ ...places, values: ['Revenue'] }, 'columns', 'Channel')
  const shape = T.treeShape({ q, model })
  const main = { ...answerOf(['Region'], []), columns: [{ name: 'Region', kind: 'text', format: null }, pivot(['Shop']), pivot(['Web'])], rows: [{ Region: 'North', Shop: 5, Web: 6 }] }
  const [north] = T.rootNodes(shape, main)
  const o = opening(north, 'Region', 'City')
  const child = { ...main, columns: [{ name: 'City', kind: 'text', format: null }, pivot(['Web']), pivot(['Phone'])], rows: [{ City: 'Turin', Web: 2, Phone: 9 }] }
  const openings = opened(shape, new Map(), o, child)
  const cols = T.treeColumns(shape, main.columns, openings.values())
  assert.deepEqual(cols.map((c) => c.name), ['Region', 'Shop', 'Web', 'Phone'])
  const [turin] = openings.get(o.key).nodes
  assert.deepEqual(cols.slice(1).map((c) => T.measureCellAt(turin, c.id)), [null, 2, 9])
  assert.deepEqual(cols.slice(1).map((c) => T.measureCellAt(north, c.id)), [5, 6, null])
  // the rows of the question before make no column
  assert.equal(T.treeColumns(shape, main.columns, [{ ...openings.get(o.key), old: true }]).length, 3)
})

// ── what stays open ──

test('a new answer keeps open the values it still has, their rows marked as the ones before, asked from the top', () => {
  const { shape, roots, openings, north, t } = grown()
  const south = opening(roots[1], 'Region', 'City', { state: 'here', answer: answerOf(['City'], []) })
  const all = new Map([[south.key, south], ...openings])
  const now = rootsOf(cities, answerOf(['Region', 'Channel'], [['North', 'Web']]))
  const kept = T.carriedOver(shape, shape, now, all, true)
  assert.deepEqual([...kept.keys()], [north.key, t.key])
  assert.ok([...kept.values()].every((o) => o.state === 'waiting' && o.old && o.nodes.length && !o.mine))
  // the row under one that is not certain waits for it
  assert.equal(T.nextOpening(kept).key, north.key)
  const lines = T.answerLines(shape, now, kept, always)
  assert.deepEqual(lines.filter((l) => l.what === 'row').map((l) => l.old), [false, true, true, true])
  // Turin is no longer there: what was open under it is closed, and nothing is asked for it
  const after = T.withRows(shape, kept, north.key, answerOf(['City'], [['Milan']]))
  assert.deepEqual([...after.keys()], [north.key])
  assert.equal(T.nextOpening(T.withRows(shape, kept, north.key, answerOf(['City'], [['Turin']]))).key, t.key)
})

test('of another version or another person the values stay open, and not one of the rows', () => {
  const { shape, roots, openings } = grown()
  const kept = [...T.carriedOver(shape, shape, roots, openings, false).values()]
  assert.equal(kept.length, 2)
  assert.ok(kept.every((o) => !o.answer && !o.nodes.length && !o.old))
})

test('other rows close everything, and so does a hierarchy that has changed, or whose level went to the columns', () => {
  const { shape, roots, openings } = grown()
  assert.equal(T.carriedOver(shape, { ...shape, rows: ['Region'] }, roots, openings, true).size, 0)
  assert.equal(T.carriedOver(shape, { ...shape, levels: { ...shape.levels, Region: ['Region', 'Shop'] } }, roots, openings, true).size, 0)
  assert.equal(T.carriedOver(shape, { ...shape, levels: { ...shape.levels, Region: ['Region', 'City'] } }, roots, openings, true).size, 1)
})

test('a value closed takes what was open under it, and leaves the others', () => {
  const { openings, north, t } = grown()
  assert.deepEqual([...T.withoutOpening(openings, t.key).keys()], [north.key])
  assert.equal(T.withoutOpening(openings, north.key).size, 0)
})

// ── the line ──

const flush = async () => { for (let i = 0; i < 6; i++) { await nextTick(); await new Promise((r) => setImmediate(r)) } }
/** The tree with an engine whose answers come when the test says. */
function bench({ q = places, rows = [['North'], ['South'], ['East']], explain = false } = {}) {
  const calls = []
  const held = ref(false)
  const halts = []
  const wants = ref(explain)
  const scope = effectScope()
  const tree = scope.run(() => useAnswerTree({
    send: (body, signal) => new Promise((ok, no) => {
      calls.push({ body, signal, of: body.filters.map((f) => f.value).join('>'), ok: (list, over) => ok(answerOf(body.attributes, list.map((x) => [...body.attributes.slice(0, -1).map((n) => body.filters.find((f) => f.attribute === n)?.value ?? null), x]), over)), no })
      signal.addEventListener('abort', () => no(Object.assign(new Error('gone'), { name: 'AbortError' })))
    }),
    halt: (v) => halts.push(v), held: () => held.value, explain: () => wants.value, said: (e) => e.message }))
  const answer = (over = {}, list = rows) => tree.answered(askedOf(q, over), answerOf(q.rows, list))
  answer()
  const open = (i) => tree.open(tree.roots.value[i], 'Region')
  const states = () => [...tree.openings.value.values()].map((o) => `${o.node.at.Region.map((s) => s.value).join('>')} ${o.state}`)
  return { tree, calls, held, halts, wants, open, states, answer, scope }
}

test('the gateway has one place: three values pressed at once are asked one after the other, all three', async () => {
  const b = bench()
  b.open(0); b.open(1); b.open(2)
  assert.equal(b.calls.length, 1)
  assert.deepEqual(b.states(), ['North asking', 'South waiting', 'East waiting'])
  assert.equal(b.tree.waits.value, true)
  b.calls[0].ok(['a']); await flush()
  assert.deepEqual(b.calls.map((c) => c.of), ['North', 'South'])
  b.calls[1].ok(['b']); await flush(); b.calls[2].ok(['c']); await flush()
  assert.deepEqual(b.states(), ['North here', 'South here', 'East here'])
  assert.deepEqual([b.tree.waits.value, b.halts.length], [false, 0])
})

test('closed while in line it is never asked; closed while it runs, the next one takes its place, or the engine is stopped', async () => {
  const b = bench()
  b.open(0); b.open(1); b.open(2)
  const [north, south, east] = [...b.tree.openings.value.keys()]
  b.tree.close(south)
  assert.equal(b.calls.length, 1)
  b.tree.close(north)
  assert.equal(b.calls[0].signal.aborted, true)
  assert.deepEqual([b.calls.map((c) => c.of), b.halts], [['North', 'East'], []])
  b.tree.close(east); await flush()
  assert.deepEqual([b.states(), b.halts], [[], ['published']])
})

test('closed and opened again under the same answer, the rows are there without asking; under a new one they are asked', async () => {
  const b = bench()
  b.open(0); b.calls[0].ok(['a']); await flush()
  b.tree.closeAll(); b.open(0)
  assert.deepEqual([b.calls.length, b.states()], [1, ['North here']])
  b.tree.closeAll(); b.answer(); b.open(0)
  assert.equal(b.calls.length, 2)
})

test('the page\'s question goes first: what was running goes back in line and is asked after it, under the new answer', async () => {
  const b = bench()
  b.open(0); b.open(1)
  b.held.value = true
  b.tree.wait()
  assert.equal(b.calls[0].signal.aborted, true)
  b.open(2); await flush()
  assert.equal(b.calls.length, 1, 'nothing is asked beside it')
  // the new answer has no South
  b.answer({}, [['North'], ['East']]); await flush()
  assert.equal(b.calls.length, 1)
  b.held.value = false; await flush()
  assert.deepEqual([b.calls.length, b.states()], [2, ['North asking', 'East waiting']])
})

test('an answer that comes late, of a question that was left, is thrown away', async () => {
  const calls = []
  const tree = effectScope().run(() => useAnswerTree({ send: (body) => new Promise((ok) => { calls.push(() => ok(answerOf(['City'], [['late']]))) }), halt () {}, held: () => false, explain: () => false, said: () => '' }))
  tree.answered(askedOf(places), answerOf(['Region'], [['North']]))
  tree.open(tree.roots.value[0], 'Region')
  tree.closeAll()
  calls[0](); await flush()
  assert.equal(tree.openings.value.size, 0)
  tree.answered(askedOf(places, { version: 'draft' }), answerOf(['Region'], [['North']]))
  tree.open(tree.roots.value[0], 'Region')
  assert.equal(calls.length, 2, 'the late one was not kept for later either')
})

test('a failure is said under its row and stops nothing else; asked again, it can come', async () => {
  const b = bench()
  b.open(0); b.open(1)
  b.calls[0].no(new Error('no memory')); await flush()
  assert.deepEqual(b.states(), ['North failed', 'South asking'])
  assert.equal([...b.tree.openings.value.values()][0].error, 'no memory')
  b.calls[1].ok(['b']); await flush()
  assert.equal(b.tree.waits.value, false)
  b.tree.retry([...b.tree.openings.value.keys()][0]); b.calls[2].ok(['a']); await flush()
  assert.deepEqual(b.states(), ['North here', 'South here'])
})

test('«Stop» stops all of them: the ones that did not come say so, the ones that did stay', async () => {
  const b = bench()
  b.open(0); b.calls[0].ok(['a']); await flush()
  b.open(1); b.open(2); b.tree.stop(); await flush()
  assert.deepEqual([b.states(), b.calls.length, b.tree.waits.value], [['North here', 'South stopped', 'East stopped'], 2, false])
  // stopped while asked again with a changed question: the rows of the one before do not stay under the new numbers
  b.answer(); b.tree.stop()
  const [north] = b.tree.openings.value.values()
  assert.deepEqual([north.state, north.nodes.length, north.old], ['stopped', 0, false])
})

test('what is open under a value that is stopped, or failed, waits for nothing and is asked with it', async () => {
  const b = bench({ rows: [['North']] })
  b.open(0); b.calls[0].ok(['Turin']); await flush()
  b.tree.open([...b.tree.openings.value.values()][0].nodes[0], 'Region'); b.calls[1].ok(['S1']); await flush()
  b.held.value = true; b.answer({}, [['North']]); b.tree.stop(); b.held.value = false; await flush()
  assert.deepEqual([b.states(), b.calls.length], [['North stopped', 'North>Turin stopped'], 2])
  b.tree.retry([...b.tree.openings.value.keys()][0]); b.calls[2].ok(['Turin']); await flush()
  assert.deepEqual([b.calls.length, b.calls[3].of], [4, 'North>Turin'])
  b.calls[3].no(new Error('x')); await flush()
  assert.equal(b.tree.waits.value, false)
})

test('a question that fails takes the rows, and what was open is open again when one is answered', async () => {
  const b = bench()
  b.open(0); b.calls[0].ok(['a']); await flush()
  b.tree.lost(); await flush()
  assert.deepEqual([b.tree.roots.value.length, b.tree.waits.value, b.calls.length], [0, false, 1])
  b.answer(); b.held.value = true; b.held.value = false; b.tree.askChain(); await flush()
  b.open(1); await flush()
  assert.deepEqual(b.calls.map((c) => c.of).slice(1), ['North'])
  b.tree.clear()
  assert.equal(b.tree.openings.value.size, 0)
})

test('the chain is of the rows opened last, asked for with them only by the person, and of the answer when they are closed', async () => {
  const b = bench({ explain: true })
  b.open(0)
  assert.equal(b.calls[0].body.explain, true)
  b.calls[0].ok(['a'], { chain: [1] }); await flush()
  assert.equal(b.tree.lastOpening.value.node.at.Region[0].value, 'North')
  b.answer(); b.held.value = true; await flush(); b.held.value = false; await flush()
  assert.equal(b.tree.lastOpening.value, null, 'the last question is the page\'s')
  assert.equal(b.calls[1].body.explain, undefined)
  b.calls[1].ok(['a']); await flush()
  assert.equal(b.tree.lastOpening.value, null)
  b.open(1); b.calls[2].ok(['b']); await flush()
  // it came without its chain: asked once more, and its rows stay as they are meanwhile
  b.tree.askChain()
  const south = b.tree.lastOpening.value
  assert.deepEqual([south.state, south.nodes.length, south.old, b.calls.length], ['asking', 1, false, 4])
  b.tree.stop()
  assert.equal(b.tree.lastOpening.value.state, 'here')
  b.tree.close(south.key)
  assert.equal(b.tree.lastOpening.value, null)
})

test('the same question answered with the same rows, for its chain, leaves all that is open as it is', async () => {
  const b = bench()
  b.open(0); b.calls[0].ok(['a']); await flush()
  const turn = b.tree.turn.value
  b.tree.answered(askedOf(places), answerOf(['Region'], [['North'], ['South'], ['East']]), true); await flush()
  assert.deepEqual([b.states(), b.calls.length, b.tree.turn.value], [['North here'], 1, turn])
})

test('another hierarchy that starts with the same level: the answer stands, its rows open on the levels of now', async () => {
  const m = { ...model, hierarchies: [...model.hierarchies, { name: 'Shops', levels: ['Region', 'Shop'] }, { name: 'Deep', levels: ['Region', 'City', 'Item'] }] }
  const of = (h) => askedOf(h ? D.placeHierarchy(base, m, h) : D.placeField(base, 'rows', 'Region'), { model: m })
  const b = bench()
  const turn = b.tree.turn.value
  b.tree.answered(of(null), answerOf(['Region'], [['North'], ['South']]))
  b.open(0)
  assert.equal(b.calls.length, 0, 'a plain attribute opens on nothing')
  b.tree.reshaped(of('Places')); b.open(0); b.calls[0].ok(['Turin']); await flush(); b.open(1)
  // what was opened on a level both have stays, with its rows; the one running goes on
  b.tree.reshaped(of('Deep'))
  assert.deepEqual([b.states(), b.calls.length, b.calls[1].signal.aborted], [['North here', 'South asking'], 2, false])
  b.tree.reshaped(of('Shops')); await flush()
  assert.deepEqual([b.states(), b.calls[1].signal.aborted, b.halts], [[], true, ['published']])
  b.open(0)
  assert.deepEqual([b.calls.length, b.calls[2].body.attributes], [3, ['Region', 'Shop']], 'the cities it had are not shown for its shops')
  assert.equal(b.tree.turn.value, turn + 1, 'the rows of the answer are the same ones')
})

test('the chain that does not come takes no row away: they were right without it', async () => {
  const b = bench()
  b.open(0); b.calls[0].ok(['a']); await flush()
  b.wants.value = true; b.tree.askChain()
  b.calls[1].no(new Error('too long')); await flush()
  const [north] = b.tree.openings.value.values()
  assert.deepEqual([north.state, north.nodes.length, north.error], ['failed', 1, 'too long'])
  const lines = T.answerLines(b.tree.shape.value, b.tree.roots.value, b.tree.openings.value, always)
  assert.deepEqual([said(lines).slice(0, 3), lines[2].shown], [['North', 'North>a', '(failed)'], 1])
  // rows of the question before are not right: those go
  b.answer(); b.held.value = true; await flush(); b.held.value = false; await flush()
  b.calls[2].no(new Error('no')); await flush()
  assert.equal([...b.tree.openings.value.values()][0].nodes.length, 0)
})

// ── the page ──

test('the page: the answer and its tree are written together, a stop is over before the next question goes', () => {
  const page = read('pages/semantic-models/[id].vue')
  assert.match(page, /askedBody = key\n\s+tree\.answered\(of, a, same\)/)
  assert.match(page, /answeredFor\.value = null\n\s+tree\.lost\(\)/)
  assert.match(page, /tree\.wait\(\)\n\s+goingBody = key\n\s+goingFor = asked/)
  // another question that asks for the same: its hierarchy is what opens, on the answer that is here or on its way
  assert.match(page, /key === goingBody\) \{ goingFor = asked; return \}/)
  assert.match(page, /const of = goingFor \?\? asked\n\s+answer\.value = a\n\s+answeredFor\.value = of\.q/)
  assert.match(page, /answeredFor\.value = q\n\s+tree\.reshaped\(asked\)\n\s+return/)
  // «Stop» in the pause of a changed question, with rows on their way: the answer is of the question before, and says so
  assert.match(page, /const paused = due\.value\n\s+due\.value = false/)
  assert.match(page, /if \(controller \|\| paused\) \{[^}]*askedBody = ''\n\s+stopped\.value = true/)
  assert.match(page, /async function send\([^)]*\) \{\s+await halting\s+signal\.throwIfAborted\(\)/)
  assert.equal(page.match(/api\.query\(/g).length, 1, 'every question goes the same way')
  assert.match(page, /held: \(\) => asking\.value \|\| due\.value/)
})

test('the values are real buttons that say what they do, the rows that come are not read out one by one', () => {
  const table = read('components/semantic/SmAnswerTable.vue')
  assert.match(table, /:aria-expanded="isOpen\(line, c\.id\)"/)
  assert.match(table, /aria-live="off"/)
  // a row that stays is drawn again when the levels under it change
  assert.match(table, /v-memo="\[line\.node, line\.sig, shape, /)
  assert.match(table, /role="status">\{\{ came \}\}/)
  // Alt+← is the browser's «back»
  assert.match(table, /e\.altKey \|\| e\.ctrlKey \|\| e\.metaKey \|\| e\.shiftKey\) return/)
})

test('every language has the words of the tree, and none of the path that was', async () => {
  for (const l of ['en', 'it', 'fr', 'de', 'es']) {
    const all = (await import(`../i18n/catalogs/${l}.ts`)).default
    for (const k of ['openRow', 'closeRow', 'closeAll', 'rowsUnder', 'rowFailed', 'rowStopped', 'rowEmpty', 'rowCut', 'totalUnder', 'retry', 'saveToOpen', 'chainOf']) assert.ok(all.semanticAsk[k], `${l}: ${k}`)
    assert.equal(all.semanticAsk.rowsUnder.split(' | ').length, 2)
    for (const k of ['drillPath', 'drillAll', 'drillInto']) assert.equal(all.semanticDesigner[k], undefined, `${l}: ${k}`)
  }
})
