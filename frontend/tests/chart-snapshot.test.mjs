import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { bornOnArrival, BIRTH_POINTS, seriesLeftOut } from '../composables/chartSnapshot.ts'

const panel = readFileSync(new URL('../components/ui/ChartPanel.vue', import.meta.url), 'utf8')
const arrival = { from: 'line', to: 'pie', picked: 'pie', rows: 6, reduced: false }

test('a drawing is born only when the pointer chose another kind', () => {
  assert.equal(bornOnArrival(arrival), true)
  assert.equal(bornOnArrival({ ...arrival, picked: null }), false, 'keys, filters, columns')
  assert.equal(bornOnArrival({ ...arrival, from: 'pie' }), false, 'the same kind again')
  assert.equal(bornOnArrival({ ...arrival, from: null }), false, 'nothing was drawn')
  assert.equal(bornOnArrival({ ...arrival, reduced: true }), false)
  assert.equal(bornOnArrival({ ...arrival, rows: BIRTH_POINTS + 1 }), false)
})

test('the series past the slots are counted from the rows drawn', () => {
  const rows = ['a', 'b', 'c', 'a'].map((k) => ({ k }))
  assert.equal(seriesLeftOut(rows, 'k', 2), 1)
  assert.equal(seriesLeftOut(rows, 'k', 5), 0)
  assert.equal(seriesLeftOut(rows, '', 2), 0)
})

// what is drawn reads the answered question only: the controls' refs would draw old rows in a new shape
test('the drawing reads nothing of the controls but the gauge’s scale', () => {
  const drawing = panel.slice(panel.indexOf('const seriesName = computed'), panel.indexOf('// ── from the old drawing'))
  for (const live of ['chartType', 'xCol', 'byCol', 'func', 'yCol', 'xFunc', 'xNumCol', 'yFunc', 'yNumCol', 'topN', 'func2', 'y2Col']) {
    const reads = drawing.match(new RegExp(`\\b${live}\\.value`, 'g'))
    assert.equal(reads, null, `${live}.value in the drawing`)
  }
})
