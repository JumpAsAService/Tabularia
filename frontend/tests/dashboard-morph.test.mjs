// A dashboard's chart going to its new numbers (composables/dashboardMorph.ts).
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const { cubicInOut, extentsOf, fewEnough, firstDrawing, frameOf, morphs, still, takeTurn, valuesOf, MORPH_MS } =
  await import('../composables/dashboardMorph.ts')

const bars = (cats, values, type = 'bar') => ({
  xAxis: { type: 'category', data: cats },
  yAxis: { type: 'value' },
  series: [{ type, name: 'Revenue', data: values.map((v) => (v === null ? null : { value: v, t: `€ ${v}` })) }],
})
const ends = (max) => ({ xAxis: [null], yAxis: [[0, max]] })

test('a bar goes on from where its category was, whatever the order now', () => {
  const from = valuesOf(bars(['North', 'South'], [10, 40]))
  const frame = frameOf(bars(['South', 'North'], [20, 30]), from, ends(40), ends(30), 0)
  assert.deepEqual(frame.series[0].data.map((d) => d.value), [40, 10])
  // the number written on it is already the new one
  assert.equal(frame.series[0].data[0].t, '€ 20')
})

test('values and axis move together, so that a frame reads true', () => {
  const from = valuesOf(bars(['North'], [100]))
  const frame = frameOf(bars(['North'], [500]), from, ends(120), ends(600), 0.5)
  assert.equal(frame.series[0].data[0].value, 300)
  assert.equal(frame.yAxis[0].max, 360)
  assert.equal(frame.yAxis[0].min, 0)
  assert.deepEqual(frame.yAxis[0].axisLabel, { showMinLabel: true, showMaxLabel: false })
  assert.deepEqual(frame.xAxis, [{}])
})

test('an axis whose ends stay is left alone', () => {
  const from = valuesOf(bars(['North'], [100]))
  assert.deepEqual(frameOf(bars(['North'], [90]), from, ends(120), ends(120), 0.5).yAxis, [{}])
})

test('a new bar grows from nothing, a new point of a line is in its place, a hole stays one', () => {
  const from = valuesOf(bars(['North'], [10]))
  const at = (type) => frameOf(bars(['North', 'South', 'East'], [10, 30, null], type), from, ends(30), ends(30), 0).series[0].data
  assert.deepEqual(at('bar').map((d) => d?.value ?? null), [10, 0, null])
  assert.deepEqual(at('line').map((d) => d?.value ?? null), [10, 30, null])
})

test('slices go by their names, plain numbers stay plain', () => {
  const pie = (slices) => ({ series: [{ type: 'pie', name: 'Revenue', data: slices }] })
  const from = valuesOf(pie([{ name: 'Pasta', value: 10 }, { name: 'Bread', value: 2 }]))
  const frame = frameOf(pie([{ name: 'Bread', value: 8 }]), from, { xAxis: [], yAxis: [] }, { xAxis: [], yAxis: [] }, 0.5)
  assert.equal(frame.series[0].data[0].value, 5)
  assert.equal('xAxis' in frame, false)
  const waterfall = { xAxis: { type: 'category', data: ['A'] }, series: [{ type: 'bar', data: [4] }] }
  assert.equal(frameOf(waterfall, new Map(), ends(1), ends(1), 0.5).series[0].data[0], 2)
})

test('nothing moves where nothing changed', () => {
  const option = bars(['North'], [10])
  assert.equal(still(option, valuesOf(option), ends(12), ends(12)), true)
  assert.equal(still(option, valuesOf(option), ends(20), ends(12)), false)
  assert.equal(still(bars(['North'], [11]), valuesOf(option), ends(12), ends(12)), false)
})

test('the ends of the value axes are those ECharts gave them', () => {
  const axes = { xAxis: [{ type: 'category' }], yAxis: [{ type: 'value', ends: [0, 3] }, { type: 'value', ends: [5, 9] }] }
  const chart = { getModel: () => ({ eachComponent: (main, each) => axes[main].forEach((a, i) =>
    each({ get: () => a.type, axis: { scale: { getExtent: () => a.ends } } }, i)) }) }
  assert.deepEqual(extentsOf(chart), { xAxis: [null], yAxis: [[0, 3], [5, 9]] })
})

test('which charts move, how many at once, and how a first drawing is once', () => {
  for (const kind of ['column', 'bar', 'line', 'area', 'combo', 'pie', 'donut', 'waterfall', 'bullet', 'gauge']) assert.ok(morphs(kind), kind)
  for (const kind of ['treemap', 'heatmap', 'funnel', 'scatter', undefined]) assert.ok(!morphs(kind), String(kind))
  assert.equal(fewEnough(bars(Array(300).fill('x'), Array(300).fill(1))), true)
  assert.equal(fewEnough(bars(Array(301).fill('x'), Array(301).fill(1))), false)
  assert.deepEqual([1, 2, 3, 4, 5].map(() => takeTurn(1000)), [true, true, true, true, false])
  assert.equal(takeTurn(1000 + MORPH_MS), true)
  assert.deepEqual([firstDrawing('1:a'), firstDrawing('1:a'), firstDrawing('2:a')], [true, false, true])
  assert.equal(cubicInOut(0), 0)
  assert.equal(cubicInOut(0.5), 0.5)
  assert.equal(cubicInOut(1), 1)
})

test('the designer and a click leave the charts where they are', () => {
  const source = (p) => readFileSync(new URL(`../${p}`, import.meta.url), 'utf8')
  assert.match(source('pages/dashboard.vue'), /:lively="!byClick"/)
  assert.doesNotMatch(source('components/dashboard/designer/DdCanvas.vue'), /lively/)
})

// ── what an update changed ───────────────────────────────────────────────────
const { changedTiles, marksAfter } = await import('../composables/dashboardTiles.ts')
const answer = (value, extra = {}) => ({ type: 'kpi', value, computed_at: '2026-12-24T10:42:00Z', ...extra })
const screen = (answers) => Object.fromEntries(Object.entries(answers).map(([id, a]) => [id, { answer: a, asked: 1, waiting: false, trouble: null }]))

test('an update lights the few tiles it changed, and none when half changed', () => {
  const was = screen({ a: answer(1), b: answer(2), c: answer(3), d: answer(4), e: answer(5) })
  const one = { ...was, a: { ...was.a, answer: answer(9) }, b: { ...was.b, answer: answer(8) } }
  assert.deepEqual(changedTiles(was, one), { changed: ['a', 'b'], lit: ['a', 'b'] })
  const most = { ...one, c: { ...was.c, answer: answer(7) } }
  assert.deepEqual(changedTiles(was, most), { changed: ['a', 'b', 'c'], lit: [] })
  assert.deepEqual(changedTiles(was, was), { changed: [], lit: [] })
})

test('a first answer, numbers recalled from the last visit, a failure and a hidden tile are not news', () => {
  const was = screen({ a: null, b: answer(2), c: answer(3), d: answer(4) })
  was.b.before = true
  const is = screen({ a: answer(1), b: answer(9), c: { error: 'no', code: 'error' }, d: answer(8, { hidden: true }) })
  assert.deepEqual(changedTiles(was, is).changed, [])
})

test('a mark says when, stays until seen, and goes when too much changed to say', () => {
  const slots = screen({ a: answer(1), b: answer(2) })
  const first = marksAfter({}, slots, { changed: ['a'], lit: ['a'] }, 1)
  assert.deepEqual(first, { a: { at: '2026-12-24T10:42:00Z', turn: 1 } })
  assert.equal(marksAfter(first, slots, { changed: [], lit: [] }, 2), first)
  assert.deepEqual(Object.keys(marksAfter(first, slots, { changed: ['b'], lit: ['b'] }, 2)), ['a', 'b'])
  assert.deepEqual(marksAfter(first, slots, { changed: ['a', 'b'], lit: [] }, 3), {})
})

test('a tile asked by a click while the update was on its way did not change for the update', () => {
  const slot = (answer, asked) => ({ answer, asked, waiting: false, trouble: null })
  const n = () => ({ kind: 'kpi', value: 1 })
  const was = { a: slot(n(), 1), b: slot(n(), 1), c: slot(n(), 1) }
  const now = { a: slot(n(), 2), b: slot(n(), 3), c: was.c }
  assert.deepEqual(changedTiles(was, now, [2]).changed, ['a'])
})
