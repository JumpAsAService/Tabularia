// A column's shape under its name (composables/columnSketch.ts, components/ui/ColumnSketch.vue):
// what is drawn of its values, the round figures its bars begin and end at, and the filter that
// a stretch of them asks.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const K = await import('../composables/columnSketch.ts')
const R = await import('../composables/headRoom.ts')
const read = (p) => readFileSync(new URL(`../${p}`, import.meta.url), 'utf8')
const rows = (values) => values.map((x) => ({ x }))
const sketch = (values, dtype, name = 'x') => K.columnSketch(values.map((v) => ({ [name]: v })), name, dtype)
const sum = (l) => l.reduce((a, b) => a + b, 0)
const many = (n, f) => Array.from({ length: n }, (_, i) => f(i))

test('the bars of a number begin and end at round figures, and hold every row once', () => {
  const values = many(500, (i) => ((i * 7919) % 48213) / 1.3 + 211.37)
  const s = sketch([...values, null, null], 'Float64')
  assert.equal(s.kind, 'bars')
  assert.equal(sum(s.counts), 500)
  assert.equal(s.nulls, 2)
  assert.ok(s.counts.length <= K.SKETCH_BARS && s.counts.length > 8, String(s.counts.length))
  assert.deepEqual([s.from[0], s.to[0], s.from[1]], [0, 2000, 2000])
  // each bar holds what lies between its ends
  s.counts.forEach((n, i) => assert.equal(n, values.filter((v) => v >= s.from[i] && v < s.to[i]).length))
})

test('whole numbers have whole ends: the last of a bar is not the first of the next', () => {
  const s = sketch(many(300, (i) => (i * 37) % 120), 'Int64')
  assert.deepEqual([s.from[0], s.to[0], s.from[1]], [0, 4, 5])
  const few = sketch([1, 1, 2, 3, 5, 7, 7, 7], 'Int64')
  assert.deepEqual(few.from, few.to) // a bar a value
  assert.deepEqual(few.counts, [2, 1, 1, 0, 1, 0, 3])
  assert.deepEqual(sketch([4, 4, 4], 'Int64').counts, [3])
  assert.deepEqual(sketch([0.5, 0.5], 'Float64').counts, [2])
})

test('small, huge and negative numbers keep their ends tidy', () => {
  for (const values of [many(100, (i) => i / 1000), many(100, (i) => -5000 + i * 101.7), many(100, (i) => 3e12 + i * 7e9), [0.1, 0.2, 0.30000000000000004]]) {
    const s = sketch(values, 'Float64')
    assert.equal(sum(s.counts), values.length)
    assert.ok(s.counts.length <= K.SKETCH_BARS)
    for (const e of [...s.from, ...s.to]) assert.ok(String(Math.abs(e)).replace(/[.]|e.*/g, '').replace(/^0+|0+$/g, '').length <= 5, String(e))
  }
  assert.ok(!Object.is(sketch([-1, 0, 1], 'Float64').from.find((x) => x === 0), -0))
})

test('dates go by days, weeks, months, years, and a bar ends the day before the next', () => {
  const day = (i) => new Date(Date.UTC(2024, 0, 1 + i)).toISOString().slice(0, 10)
  assert.equal(sketch(many(10, day), 'Date').counts.length, 10)
  const months = sketch(many(366, day), 'Date')
  assert.deepEqual([months.counts.length, months.from[1], months.to[1], months.counts[1]], [12, '2024-02-01', '2024-02-29', 29])
  const weeks = sketch(many(100, day), 'Date')
  assert.equal(weeks.from[0], '2024-01-01') // a Monday
  assert.equal(weeks.to[0], '2024-01-07')
  const times = sketch(['2024-03-01T10:00:00', '2024-03-02 23:30:00', '2024-03-04T00:00:00'], "Datetime(time_unit='us', time_zone=None)")
  assert.deepEqual([times.from[1], times.to[1], times.counts, times.cut], ['2024-03-02T00:00', '2024-03-02T23:59:59.999', [1, 1, 0, 1], 10])
  const long = sketch(['1650-01-01', '2024-05-05'], 'Date')
  assert.ok(long.counts.length <= K.SKETCH_BARS && sum(long.counts) === 2)
})

const TIME = "Datetime(time_unit='us', time_zone='UTC')"
const iso = (ms) => new Date(ms).toISOString().slice(0, 23)

test('times of one day, or of one minute, are a shape and not a block', () => {
  const from = Date.UTC(2026, 11, 7)
  const day = sketch(many(300, (i) => iso(from + i * 4.5 * 60_000)), TIME) // midnight to half past ten at night
  assert.deepEqual([day.counts.length, day.from[1], day.to[1], day.cut], [23, '2026-12-07T01:00', '2026-12-07T01:59:59.999', 16])
  const stream = sketch(many(200, (i) => iso(from + 64_620_000 + i * 11_000)), TIME) // 37 minutes of a stream
  assert.ok(stream.counts.length > 12 && stream.counts.length <= K.SKETCH_BARS, String(stream.counts.length))
  const minute = sketch(many(100, (i) => iso(from + i * 500)), TIME)
  assert.deepEqual([minute.from[1], minute.to[1], minute.cut], ['2026-12-07T00:00:05', '2026-12-07T00:00:09.999', 19])
  for (const s of [day, stream, minute]) assert.equal(sum(s.counts), s.of)
  assert.equal(sketch(many(40, () => iso(from + 3_600_000)), TIME).counts.length, 1) // one instant is one bar
  // midnights only are days, whatever the column can hold
  assert.deepEqual(sketch(['2024-03-01T00:00:00', '2024-03-02T00:00:00'], TIME).from, ['2024-03-01T00:00', '2024-03-02T00:00'])
})

test('no row falls between a bar and the next: a stretch keeps the rows its bars hold', () => {
  const from = Date.UTC(2024, 0, 1)
  const values = many(170, (i) => iso(from + i * 86_400_000 - (i % 5 ? i * 977_000 : 400))) // some in the last second of a day
  const s = sketch(values, TIME)
  for (const [a, b] of [[1, 2], [0, 1], [3, s.counts.length - 1], [2, 2]]) assert.equal(K.rangeRows(rows(values), 'x', K.sketchRange(s, a, b)), K.barRows(s, a, b), `${a}-${b}`)
  assert.ok(Math.abs(K.dateOf('2026-12-07T17:57:09.990075') % 1000 - 990.075) < 0.001)
})

test('the ends of a stretch of dates are said by what tells them apart, the day once', () => {
  assert.deepEqual(K.dateEnds('2024-02-01T00:00', '2024-03-31T23:59:59.999', 10), ['2024-02-01', '2024-03-31'])
  assert.deepEqual(K.dateEnds('2024-02-01T10:00', '2024-02-01T10:14:59.999', 16), ['2024-02-01 10:00', '10:14'])
  assert.deepEqual(K.dateEnds('2024-02-01T22:00', '2024-02-02T03:59:59.999', 16), ['2024-02-01 22:00', '2024-02-02 03:59'])
  assert.deepEqual(K.dateEnds('2024-02-01T10:00:05', '2024-02-01T10:00:05.999', 19), ['2024-02-01 10:00:05', '2024-02-01 10:00:05'])
})

test('a text shows its most frequent values, the others as one, and says when there is no telling them apart', () => {
  const s = sketch([...many(60, () => 'a'), ...many(30, () => 'b'), ...many(6, () => 'c'), 'd', 'e', null, null], 'String')
  assert.deepEqual(s.parts, [{ value: 'a', n: 60 }, { value: 'b', n: 30 }, { value: 'c', n: 6 }])
  assert.deepEqual([s.others, s.distinct, s.nulls, s.of], [2, 5, 2, 100])
  // one more than the ones shown is shown as well: «1 other value» says less than its name
  assert.equal(sketch(['a', 'a', 'b', 'c', 'd'], 'String').parts.length, 4)
  assert.equal(sketch(many(100, (i) => `n${i}`), 'String').kind, 'distinct')
  assert.equal(sketch(many(400, (i) => `n${i % 200}`), 'String').kind, 'distinct')
  assert.equal(sketch([true, false, true], 'Boolean').parts[0].value, true)
  assert.equal(sketch([null, null], 'Float64').kind, 'empty')
  assert.equal(sketch([], 'String').kind, 'empty')
})

test('a code is not a measure: it says that its values differ, and draws no bars', () => {
  const ids = many(100, (i) => 1000 + i)
  assert.equal(sketch(ids, 'Int64', 'cliente_id').kind, 'distinct')
  assert.equal(sketch(ids, 'Int64', 'ordini').kind, 'bars')
})

test('a stretch of bars is a filter; its outer ends are open, since the rows here may not be all', () => {
  const s = sketch(many(300, (i) => (i * 37) % 120), 'Int64')
  const last = s.counts.length - 1
  assert.deepEqual(K.sketchRange(s, 2, 4), { lo: 10, hi: 24 })
  assert.deepEqual(K.sketchRange(s, 4, 2), { lo: 10, hi: 24 }) // dragged leftwards
  assert.deepEqual(K.sketchRange(s, 0, 1), { lo: null, hi: 9 })
  assert.deepEqual(K.sketchRange(s, last, last), { lo: s.from[last], hi: null })
  assert.deepEqual(K.sketchRange(s, 0, last), { lo: null, hi: null })
})

test('the rows a stretch keeps are counted as the filter reads them, both ends in', () => {
  const data = rows([1, 2, 2.5, 3, null, 9])
  assert.equal(K.rangeRows(data, 'x', { lo: 2, hi: 3 }), 3)
  assert.equal(K.rangeRows(data, 'x', { lo: 3, hi: null }), 2)
  const dates = rows(['2024-01-31', '2024-02-01', '2024-02-29', '2024-03-01', null])
  assert.equal(K.rangeRows(dates, 'x', { lo: '2024-02-01', hi: '2024-02-29' }), 2)
  // from end to end: every value, of a date as of a number
  assert.equal(K.rangeRows(dates, 'x', { lo: null, hi: null }), 4)
  assert.equal(K.rangeRows(data, 'x', { lo: null, hi: null }), 5)
})

test('the bars fill their box, one that holds a row is always seen, and a place in it is a bar', () => {
  const d = K.barsPath([100, 0, 1], 90, 30)
  assert.equal(d.match(/M/g).length, 2) // nothing for none
  assert.match(d, /^M0\.00 30v-30\.00h29\.00V30z/)
  assert.match(d, /v-1\.50/)
  assert.deepEqual([0, 29, 31, 89, 200, -5].map((x) => K.barAt(x, 90, 3)), [0, 0, 1, 2, 2, 0])
})

test('the ends come out of any range in no more bars than there is room for', () => {
  for (const [lo, hi] of [[0, 1], [0, 24], [3, 27.5], [-1, 1e9], [999, 1001], [0.001, 0.0011], [-3e-9, 4e-9], [5, 5]]) {
    for (const integer of [false, true]) {
      const step = K.roundStep(integer ? Math.floor(lo) : lo, integer ? Math.ceil(hi) : hi, K.SKETCH_BARS, integer)
      assert.ok(step > 0 && Math.floor(hi / step) - Math.floor(lo / step) < K.SKETCH_BARS + 1, `${lo} ${hi} ${step}`)
      if (integer) assert.equal(step, Math.round(step))
    }
  }
})

test('a filter dragged takes the place of the one before it, and keeps the end it leaves open', () => {
  const two = { operator: 'between', value: '20', value2: '40' }
  assert.deepEqual(K.rangeFilter({ lo: 25, hi: 30 }), { operator: 'between', value: '25', value2: '30' })
  assert.deepEqual(K.rangeFilter({ lo: 25, hi: 30 }, two), { operator: 'between', value: '25', value2: '30' })
  // the first bar here begins at 20 because the filter says so: «up to 28» of it is 20 to 28
  assert.deepEqual(K.rangeFilter({ lo: null, hi: 28 }, two), { operator: 'between', value: '20', value2: '28' })
  assert.deepEqual(K.rangeFilter({ lo: 32, hi: null }, two), { operator: 'between', value: '32', value2: '40' })
  assert.deepEqual(K.rangeFilter({ lo: null, hi: 28 }), { operator: 'le', value: '28', value2: '' })
  assert.deepEqual(K.rangeFilter({ lo: '2024-03-01', hi: null }), { operator: 'ge', value: '2024-03-01', value2: '' })
  assert.deepEqual(K.rangeFilter({ lo: 32, hi: null }, { operator: 'le', value: '40', value2: '' }), { operator: 'between', value: '32', value2: '40' })
  assert.deepEqual(K.rangeFilter({ lo: null, hi: 3 }, { operator: 'ge', value: '0', value2: '' }), { operator: 'between', value: '0', value2: '3' })
})

test('a stretch is a Filter step of a flow too, and the same bars again are not another shape', () => {
  assert.deepEqual(K.rangeStep('x', { lo: 350, hi: 650 }), { column: 'x', operator: 'between', value: [350, 650] })
  assert.deepEqual(K.rangeStep('x', { lo: null, hi: 650 }), { column: 'x', operator: 'le', value: 650 })
  assert.deepEqual(K.rangeStep('d', { lo: '2024-02-01', hi: null }), { column: 'd', operator: 'ge', value: '2024-02-01' })
  const data = many(50, (i) => i)
  assert.ok(K.sameSketch(sketch(data, 'Int64'), sketch([...data], 'Int64')))
  assert.ok(!K.sameSketch(sketch(data, 'Int64'), sketch(data.slice(3), 'Int64')))
})

test('the engine\'s figures of a column opened make the same kinds of shape, of every row', () => {
  const s = K.sketchOfHistogram({ lo: 0, hi: 99, counts: [30, 50, 20] }, 12, true)
  assert.deepEqual([s.of, s.nulls, s.from, s.to], [112, 12, [0, 33, 66], [32, 65, 99]])
  assert.equal(K.barRows(s, 2, 1), 70)
  const p = K.sketchOfTop([{ value: 'a', count: 60 }, { value: 'b', count: 20 }, { value: 'c', count: 10 }, { value: 'd', count: 5 }, { value: 'e', count: 1 }], { nulls: 4, of: 100, distinct: 5 })
  assert.deepEqual(p.parts, [{ value: 'a', n: 60 }, { value: 'b', n: 20 }, { value: 'c', n: 10 }])
  assert.deepEqual([p.others, p.distinct, p.nulls], [6, 5, 4])
})

test('the shapes cost no query, are off until asked, and say of which rows they are', () => {
  const grid = read('components/ui/DataGrid.vue')
  const shape = grid.slice(grid.indexOf('function shapeOf('), grid.indexOf('const shapeWidth'))
  assert.match(shape, /columnSketch\(rowsAsCome\.value/)
  assert.doesNotMatch(shape, /columnDetail|profileWhole/)
  assert.match(grid, /v-if="sketched && !pending" class="dg-basis"/)
  // functions made in the template are new at every drawing: twenty shapes drawn again at every key
  assert.match(grid, /:end-text="shapeEnd" :value-text="shown" :takes="valueTakes" :keeps="shapeKeeps"/)
  // «p» in the middle of a closing begun by hand: the closing must not take the room away after it
  assert.match(grid, /if \(on === sketched\.value && !slides\) \{ headRoom\.still\(\); return \}/)
  assert.match(read('composables/useGridSketch.ts'), /const on = ref\(false\)/)
  // a part of the rows: another look, and a filter that waits for a yes
  const drawn = read('components/ui/ColumnSketch.vue')
  assert.match(drawn, /if \(props\.partial\) \{ phase\.value = 'asking'; return \}/)
  assert.match(drawn, /\.partial \.cs-path \{ fill: color-mix/)
})

test('the header opens and closes with the rows under it: at every point the two meet', () => {
  for (const x of [0, 0.3, 1]) {
    const { clip, down } = R.headCut(x, 52)
    assert.equal(Number(/0 0 ([\d.]+)px 0/.exec(clip)[1]) + Number(/\((-?[\d.]+)px/.exec(down)[1]), 0)
  }
  assert.deepEqual(R.headCut(1, 52), { clip: 'inset(0 0 0.0px 0)', down: 'translateY(0.0px)' })
})

test('in the editor a dragged stretch is a Filter step, and a flow kept in Git offers none', () => {
  const editor = read('components/FlowEditor.vue')
  const actions = editor.slice(editor.indexOf('const valueActions = computed'), editor.indexOf('/** «Cancel» on a slow preview'))
  assert.match(actions, /previewIsExpected\.value \|\| gitManaged\.value\) return null/)
  assert.match(actions, /range: \(column: string, r: SketchRange\) => addStepAfter\(id, 'filter', rangeStep\(column, r\)\)/)
})

test('a column moved leaves the shapes alone: they are the rows\'', () => {
  const grid = read('components/ui/DataGrid.vue')
  assert.match(grid, /const shapes = computed\(\(\) => \{\n\s*void rowsAsCome\.value\n/)
  assert.match(grid, /watch\(rowsAsCome, \(\) => \{ if \(wholeShapes\.value\.size\)/)
  // and nothing in a header's shape can take the focus from the cell that has it
  assert.doesNotMatch(read('components/ui/ColumnSketch.vue').split('class="cs-card"')[0], /<button/)
})
