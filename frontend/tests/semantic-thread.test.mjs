// The threads of the semantic model's canvas (composables/semanticThread.ts): where a join ends when its
// column has been scrolled out of sight.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { readFileSync } from 'node:fs'

register('./alias-hooks.mjs', import.meta.url)
const T = await import('../composables/semanticThread.ts')
const C = await import('../composables/semanticCanvas.ts')
const D = await import('../composables/semanticDesign.ts')
const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8')

const rows = (count, top) => Array.from({ length: count }, (_, i) => i).filter((i) => T.rowInView(i, count, top))

test('a card shows eight rows, and which ones changes as the middle of a row goes by', () => {
  assert.deepEqual(rows(13, 0), [0, 1, 2, 3, 4, 5, 6, 7]) // the eighth is in sight, the ninth is not
  assert.deepEqual(rows(13, 12)[0], 0) // more than half of the first is still there
  assert.deepEqual(rows(13, 20), [1, 2, 3, 4, 5, 6, 7, 8])
  assert.deepEqual(rows(13, 13 * 28 + 4 - 224), [5, 6, 7, 8, 9, 10, 11, 12]) // to the end
  assert.deepEqual(rows(8, 0).length, 8)
  assert.deepEqual(rows(5, 40), [0, 1, 2, 3, 4]) // fewer than a card holds: nothing to scroll
  // a row asked for is in sight once the card is there
  for (const i of [0, 4, 8, 12]) assert.ok(T.rowInView(i, 13, Math.min(T.scrollToRow(i), 13 * 28 + 4 - 224)), `row ${i}`)
})

test('a join whose column is scrolled out of sight ends at the head of the card, and is back on its row after', () => {
  const wide = Array.from({ length: 13 }, (_, i) => `c${i}`)
  const m = D.addTable(D.setFacts(D.emptyModel(), 1, 'sales'), { alias: 'wide', datasource_id: 2, from: 'sales', on: [['id', 'c12']] })
  const at = { sales: { x: 0, y: 0 }, wide: { x: 500, y: 0 } }
  const ends = (top) => C.joinEdges(m, at, (a) => (a === 'wide' ? wide.filter((_, i) => T.rowInView(i, 13, top)) : ['id'])).map((e) => [e.sourceHandle, e.targetHandle])
  assert.deepEqual(ends(0), [['r:id', 'l']])
  assert.deepEqual(ends(144), [['r:id', 'l:c12']])
})

test('Vue Flow reads the handles again when a card scrolls, and a row out of sight takes no thread', () => {
  const canvas = read('../components/semantic/SmCanvas.vue')
  assert.match(canvas, /updateNodeInternals\(\[alias\]\)/)
  assert.match(canvas, /:is-valid-connection="inSight"/)
  assert.match(read('../components/semantic/SmCanvasNode.vue'), /@scroll\.passive="onScroll"/)
})
