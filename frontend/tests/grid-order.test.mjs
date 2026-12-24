// The order given from a table's header (composables/gridOrder.ts, components/ui/DataGrid.vue):
// how values compare (as the engines do), what a click asks next, when the engine is asked, and
// where each row on screen comes from.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const G = await import('../composables/gridOrder.ts')
const { ORDER_MS } = await import('../composables/orderSlide.ts')
const read = (p) => readFileSync(new URL(`../${p}`, import.meta.url), 'utf8')
const by = (column, desc = false) => ({ column, desc })
const put = (values, dtype, desc = false) => {
  const rows = values.map((v) => ({ v }))
  return G.gridOrderOf(rows, by('v', desc), dtype).map((i) => values[i])
}

test('a click asks smallest first, then largest first, then the order the rows came in', () => {
  const a = G.gridNextSort(null, 'x')
  assert.deepEqual(a, by('x'))
  const d = G.gridNextSort(a, 'x')
  assert.deepEqual(d, by('x', true))
  assert.equal(G.gridNextSort(d, 'x'), null)
  assert.deepEqual(G.gridNextSort(d, 'y'), by('y')) // another column starts again
})

test('numbers are numbers, however they come: decimals as text, long ones to the last digit, nulls last both ways', () => {
  assert.deepEqual(put([10, 9, null, 100, -1], 'Int64'), [-1, 9, 10, 100, null])
  assert.deepEqual(put([10, 9, null, 100, -1], 'Int64', true), [100, 10, 9, -1, null])
  assert.deepEqual(put(['10.5', '9.25', '-3.000', '100.1'], 'Decimal(precision=12, scale=3)'), ['-3.000', '9.25', '10.5', '100.1'])
  const long = ['9007199254740993001', '9007199254740993000', '9007199254740993002']
  assert.deepEqual(put(long, 'Decimal(precision=38, scale=0)'), [long[1], long[0], long[2]])
  assert.deepEqual(put(long.map((x) => `-${x}`), 'Decimal(precision=38, scale=0)'), [`-${long[2]}`, `-${long[0]}`, `-${long[1]}`])
  assert.deepEqual(put([1, 'NaN', 'inf', '-inf', null], 'Float64'), ['-inf', 1, 'inf', 'NaN', null]) // as the engines have them
})

test('text compares as the engines compare it, so a whole table and one the engine orders read the same', () => {
  assert.deepEqual(put(['b', 'a', 'B', 'à', '10', '9', ''], 'String'), ['', '10', '9', 'B', 'a', 'b', 'à'])
  assert.deepEqual(put(['\u{1F600}', '\uFF5E', 'z'], 'String'), ['z', '\uFF5E', '\u{1F600}']) // an emoji is past U+FFFF
  assert.deepEqual(put(['2026-07-15', '2023-07-01', null], 'Date', true), ['2026-07-15', '2023-07-01', null])
  assert.deepEqual(put([true, false, null, true], 'Boolean'), [false, true, true, null])
})

test('equal values keep the order they had, both ways', () => {
  const rows = ['a', 'b', 'a', 'b'].map((v, n) => ({ v, n }))
  assert.deepEqual(G.gridOrderOf(rows, by('v'), 'String'), [0, 2, 1, 3])
  assert.deepEqual(G.gridOrderOf(rows, by('v', true), 'String'), [1, 3, 0, 2])
})

test('a list, a struct and a span of time have no arrow', () => {
  for (const t of ['List(Int32)', "Struct({'a': Int64})", "Duration(time_unit='us')", 'Binary']) assert.equal(G.gridCanOrder(t), false, t)
  for (const t of ['Int64', 'String', 'Date', "Datetime(time_unit='us', time_zone=None)", 'Time', 'Boolean', '']) assert.equal(G.gridCanOrder(t), true, t)
})

test('the engine is asked for a table cut at a page, and to give back rows it had put in order', () => {
  assert.equal(G.gridSortAsks(false, by('x'), null), false) // all here: the browser does it
  assert.equal(G.gridSortAsks(true, by('x'), null), true)
  assert.equal(G.gridSortAsks(true, by('x', true), by('x')), true)
  assert.equal(G.gridSortAsks(true, by('x'), by('x')), false)
  assert.equal(G.gridSortAsks(true, null, by('x')), true)
  assert.equal(G.gridSortAsks(false, null, by('x')), true) // whole, but asked in that order
  assert.deepEqual(G.gridSortStep(by('x', true)), [{ type: 'sort', params: { by: ['x'], descending: true } }])
  assert.deepEqual(G.gridSortStep(null), [])
  assert.equal(G.gridSortStep(by('x'), true)[0].params.ignore_missing, true)
})

test('a row that was on screen comes from its own place, another from its side and no farther than two rows', () => {
  const o = { rowH: 20, view: 80, topWas: 0, topNow: 0, from: 0, to: 4 }
  // rows 0…9, four of them on screen; now the last is first
  const now = [9, 1, 0, 3, 2, 4, 5, 6, 7, 8]
  assert.deepEqual(G.gridOrderShifts({ ...o, was: null, now }), [
    { at: 0, y: 40, seen: false }, // from below, two rows at most
    { at: 2, y: -40, seen: true }, // row 0 went down two places
  ])
  // and back: from the order to the rows as they came, scrolled back to where they were
  const back = G.gridOrderShifts({ ...o, was: now, now: null, topNow: 40, from: 2, to: 6 })
  assert.deepEqual(back, [
    { at: 2, y: 40, seen: false }, // at 4 of the order: just under the four on screen
    { at: 3, y: 40, seen: true }, // it stood at 3, the page moved under it
    { at: 4, y: 40, seen: false },
    { at: 5, y: 40, seen: false },
  ])
  // a second click in the middle of the first: from where the row still is
  const mid = G.gridOrderShifts({ ...o, was: now, now: null, mid: new Map([[2, -10]]) })
  assert.deepEqual(mid[0], { at: 0, y: 30, seen: true })
})

test('the new order can be read at once: a short motion, by hand only, and the row numbers stand still', () => {
  assert.ok(ORDER_MS <= 150)
  const grid = read('components/ui/DataGrid.vue')
  assert.match(grid, /const slides = byHand\(\)/)
  assert.match(grid, /if \(!slides\) return\s+const from = /)
  assert.match(read('composables/orderSlide.ts'), /'td\.rn'[\s\S]*translateY\(\$\{-y\}px\)/)
})

test('the grid orders only where it is asked to, and never a part of a table by itself', () => {
  const grid = read('components/ui/DataGrid.vue')
  assert.match(grid, /const canOrder = \(c: GridColumn\) => !!props\.sortable/)
  assert.match(grid, /by && !partial\.value && !pending\.value/)
  assert.doesNotMatch(read('components/FlowEditor.vue'), /sortable=/) // a step's preview is the step's order
  for (const p of ['components/ui/DatasourcePanel.vue', 'pages/sql-script.vue', 'pages/chat.vue']) assert.match(read(p), /sortable="whole"/, p)
  // a column's decimals are read on the rows as they came: ordering them changes no figure
  assert.match(grid, /gridColumnFormatters\(cols\.value, rowsAsCome\.value/)
})

test('the Viewer asks the order before the columns, and its files come out in it', () => {
  const v = read('pages/viewer.vue')
  assert.match(v, /\[\.\.\.ops0, \.\.\.gridSortStep\(sort\), selectStep\(plan\.columns\)\]/)
  assert.match(v, /\[\.\.\.baseOps\.value, \.\.\.order, selectStep\(chosen\.value\)\]/)
  // a refused order says so in words, and the arrow goes back to the rows'
  assert.match(v, /if \(reorders\) \{\s*orderFailed\(e, sort\)/)
  assert.match(v, /trouble\.value = \{ title: sort \? t\('gridSort\.refused'/)
})

// The page's own rule, played as the page plays it: rows on their way, a header pressed before they
// are here. The rows that come were asked without it.
test('an order pressed while other rows are on their way is asked when they are here, never pretended', () => {
  const table = { truncated: false, sorted: null, held: null, asked: [] }
  const ask = (sort) => { table.asked.push(sort); return (rows) => { table.truncated = rows > 500; table.held = sort; settled() } }
  const press = (sort) => { table.sorted = sort; if (G.gridSortAsks(table.truncated, sort, table.held)) return ask(sort) }
  let again = null
  const settled = () => { if (G.gridSortAsks(table.truncated, table.sorted, table.held)) again = ask(table.sorted) }
  const price = by('price')
  const filtered = ask(null) // a filter taken off: more rows are coming
  assert.equal(press(price), undefined, 'the table on screen is whole: ordered here')
  filtered(899)
  assert.deepEqual(table.asked, [null, price], 'the ones that came are a part, in no order: asked in it')
  assert.notDeepEqual(table.held, table.sorted)
  again(899)
  assert.deepEqual(table.held, price)
  assert.equal(table.asked.length, 2, 'and once')

  const v = read('pages/viewer.vue')
  // every way the rows come or do not come ends there, and the page has no other way out
  assert.equal(v.match(/\bsettled\(seq, came\)/g).length, 3)
  assert.equal(v.match(/show\(seen\.result, seen\.at\)\n\s*settled\(seq, true\)/g).length, 2)
  assert.match(v, /if \(!came\) sortAsHeld\(\)\n\s*else if \(gridSortAsks\(truncated\.value, tableSort\.value, heldSort\)\) onSort\(tableSort\.value\)/)
  // rows of before a change that is not asked: ordered as they were asked, not with the change
  assert.match(v, /if \(behind\.value && !replacing\.value\) void orderRowsBefore\(\)/)
  // and the grid says nothing of an order the rows do not have yet
  assert.match(read('components/ui/DataGrid.vue'), /props\.ordering \|\| sorted\.value\?\.column !== c\.name \? 'none'/)
})
