// The wells of a semantic question under the hand (composables/semanticWells.ts): where a chip lands, what the question becomes,
// and which filter is which when one of them goes.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const W = await import('../composables/semanticWells.ts')
const D = await import('../composables/semanticDesign.ts')
const read = (p) => readFileSync(new URL(`../${p}`, import.meta.url), 'utf8')
const q = (over = {}) => ({ ...D.emptyQuestion(), ...over })

test('a chip let go in its own well goes before the chip it was put before, forwards and back', () => {
  const at = (name, i) => W.wellDrop(q({ values: ['A', 'B', 'C'] }), 'values', name, i).values.join('')
  assert.equal(at('C', 0), 'CAB')
  assert.equal(at('C', 1), 'ACB')
  assert.equal(at('A', 2), 'BAC')
  assert.equal(at('A', 3), 'BCA')
  assert.equal(at('N', 1), 'ANBC', 'one from the list')
  assert.equal(at('N', 3), 'ABCN')
})

test('its own place, or the one after it, changes nothing: the question is the same one and is not asked again', () => {
  const one = q({ rows: ['A', 'B', 'C'] })
  for (const i of [1, 2]) assert.equal(W.wellDrop(one, 'rows', 'B', i), one)
  assert.equal(W.sameSlot(one, 'rows', 'B', 0), false)
  assert.equal(W.sameSlot(one, 'rows', 'N', 1), false)
})

test('from the rows to the columns the name leaves the rows, with its hierarchy', () => {
  const drill = { hierarchy: 'Goods', level: 'Product' }
  const next = W.wellDrop(q({ rows: ['Product', 'Region'], columns: ['Channel'], values: ['Revenue'], drills: [drill], sort: { by: 'Revenue', direction: 'desc' } }), 'columns', 'Product', 0)
  assert.deepEqual([next.rows, next.columns, next.drills, next.sort], [['Region'], ['Product', 'Channel'], [], null])
  const back = W.wellDrop(next, 'rows', 'Channel', 0)
  assert.deepEqual([back.rows, back.columns], [['Channel', 'Region'], ['Product']])
  // moved among the rows it keeps it
  assert.deepEqual(W.wellDrop(q({ rows: ['Product', 'Region'], drills: [drill] }), 'rows', 'Product', 2).drills, [drill])
})

test('the place is found on the line under the pointer, then along it', () => {
  // 100 wide each: two on the first line, one on the second
  const rects = [[0, 0], [105, 0], [0, 30]].map(([left, top]) => ({ left, right: left + 100, top, bottom: top + 25 }))
  assert.deepEqual(W.chipSlot(rects, 10, 10), { at: 0, after: false })
  assert.deepEqual(W.chipSlot(rects, 90, 10), { at: 1, after: false })
  assert.deepEqual(W.chipSlot(rects, 300, 10), { at: 2, after: true }, 'past the first line: marked at its end')
  assert.deepEqual(W.chipSlot(rects, 10, 40), { at: 2, after: false }, 'the same place, marked at the start of the second')
  assert.deepEqual(W.chipSlot(rects, 300, 40), { at: 3, after: true })
  assert.deepEqual(W.chipSlot(rects, 10, -50), { at: 0, after: false }, 'above, on the title')
  assert.deepEqual(W.chipSlot(rects, 300, 400), { at: 3, after: true })
  assert.deepEqual(W.chipSlot([], 10, 10), { at: 0, after: false })
})

test('a filter keeps its key while it is written in, and the one that goes is the one that was taken away', () => {
  let n = 10
  const fresh = () => ++n
  const f = (attribute, text = '') => ({ attribute, op: '=', text })
  const [a, b, c] = [f('A', '1'), f('B', '2'), f('C')]
  assert.deepEqual(W.filterKeys([a, b, c], [1, 2, 3], [b, c], fresh), [2, 3])
  assert.deepEqual(W.filterKeys([a, b, c], [1, 2, 3], [a, { ...b, text: '22' }, c], fresh), [1, 2, 3])
  assert.deepEqual(W.filterKeys([a], [1], [a, b], fresh), [1, 11])
  // two that say the same: the one taken away is told by itself, not by its words
  const twin = f('A', '1')
  assert.deepEqual(W.filterKeys([a, twin], [1, 2], [twin], fresh), [2])
  // the question replaced from outside: the same filters are known by what they say
  assert.deepEqual(W.filterKeys([a, b, c], [1, 2, 3], [f('C'), f('D')], fresh), [3, 12])
  assert.deepEqual(W.filterKeys([a], [1], [], fresh), [])
})

test('the question asked is the one it was: a chip moved by hand is a chip moved with its arrow', () => {
  const one = q({ rows: ['A', 'B'], values: ['X', 'Y', 'Z'], filters: [{ attribute: 'A', op: '=', text: '1' }] })
  const dragged = W.wellDrop(one, 'values', 'Z', 1)
  assert.deepEqual(dragged, D.moveField(one, 'values', 'Z', -1))
})

test('the wells: what a drag does is in both pages, what is only motion is asked for by the model\'s', () => {
  const picker = read('components/semantic/SemanticQuestionPicker.vue')
  assert.doesNotMatch(read('components/report/designer/RdDatasetDialog.vue'), /lively/, 'the designers keep still')
  assert.match(read('components/semantic/SmQuestion.vue'), /<SemanticQuestionPicker lively /)
  assert.match(picker, /way: props\.lively && byHand\(\) \? 0 as const : null/)
  assert.equal(picker.match(/draggable="true"/g).length, 3)
  assert.equal(picker.match(/@dragleave="onLeave"/g).length, 3)
  assert.doesNotMatch(picker, /@dragleave="over = null"/)
  // the last arrow pressed keeps the focus: at the end it says so and does nothing, a disabled button would drop it
  assert.doesNotMatch(picker, /class="cb[^"]*"[^>]*:disabled=/)
  // the key of a filter never goes into the question, which a report keeps
  assert.match(picker, /:key="keys\[i\]"/)
  assert.match(picker, /filters: \[\.\.\.props\.question\.filters, \{ attribute, op: '=', text: '' \}\]/)
})

test('a drag says where it comes from: the list copies, a chip moves', () => {
  const drag = read('composables/semanticDrag.ts')
  assert.match(drag, /effectAllowed = item\.from \? 'copyMove' : 'copy'/)
})

test('a field let go on the value of a filter writes nothing into it', () => {
  const start = read('composables/semanticDrag.ts').split('export function startSemanticDrag')[1].split('\n}\n')[0]
  assert.match(start, /setData\(SEMANTIC_DRAG_TYPE/, 'a drag without data does not start in Firefox')
  assert.doesNotMatch(start, /setData\('text/)
})
