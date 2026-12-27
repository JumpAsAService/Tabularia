import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { bornOnArrival, BIRTH_POINTS, onNewPreview, seriesLeftOut } from '../composables/chartSnapshot.ts'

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

// the editor: whatever is under the chart belongs to the node that was selected when it was asked
test('another preview asks again or clears, whatever the chart shows', () => {
  const next = { manual: false, columns: 4, first: false, sameQuestion: true }
  assert.equal(onNewPreview(next), 'ask', 'drawn, on its way or refused: all three are the node before')
  assert.equal(onNewPreview({ ...next, columns: 0 }), 'clear', 'a node with no preview')
  assert.equal(onNewPreview({ ...next, sameQuestion: false }), 'keep', 'the changed controls ask by themselves')
  assert.equal(onNewPreview({ ...next, first: true }), 'keep')
  assert.equal(onNewPreview({ ...next, manual: true, columns: 0 }), 'keep', 'the Viewer asks by itself')
})

test('a drawing with no size is not photographed', () => {
  assert.match(panel, /!canvas\?\.width \|\| !canvas\.height\) return/)
})
