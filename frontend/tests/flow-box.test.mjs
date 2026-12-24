// The size of a loop and of a note, as it is saved (composables/flowBox.ts): it is the same before the
// canvas has measured them, so that a flow just opened is not one that was changed.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { readFileSync } from 'node:fs'

register('./alias-hooks.mjs', import.meta.url)
const { boxStyle } = await import('../composables/flowBox.ts')
const { createFlowHistory } = await import('../composables/useFlowHistory.ts')
const editor = readFileSync(new URL('../components/FlowEditor.vue', import.meta.url), 'utf8')

const none = { width: 0, height: 0 } // what the canvas says of a node it has not drawn yet

test('a box not measured yet has the size it came with; a new one, the size of a new one', () => {
  const style = { width: '640px', height: '320px' }
  for (const type of ['foreach', 'comment']) {
    assert.deepEqual(boxStyle({ type, dimensions: none, style }), style, type)
    assert.deepEqual(boxStyle({ type, style }), style, type)
    assert.deepEqual(boxStyle({ type, dimensions: { width: 640, height: 320 }, style }), style, 'measured, it says the same')
  }
  assert.deepEqual(boxStyle({ type: 'foreach', dimensions: none }), { width: '460px', height: '280px' })
  assert.deepEqual(boxStyle({ type: 'comment', dimensions: none, style: { width: 'auto' } }), { width: '220px', height: '120px' })
})

test('one being resized is what the canvas measures, in whole pixels; the other nodes say no size', () => {
  assert.deepEqual(boxStyle({ type: 'comment', dimensions: { width: 300.4, height: 99.6 }, style: { width: '220px', height: '120px' } }), { width: '300px', height: '100px' })
  for (const type of ['source', 'operation', 'output', undefined]) assert.equal(boxStyle({ type, dimensions: { width: 170, height: 60 }, style: { width: '9px' } }), null)
})

test('the catalog comes while the flow is being drawn: no step is born when its boxes are measured', () => {
  for (const type of ['foreach', 'comment']) {
    const node = { type, dimensions: none, style: { width: '640px', height: '320px' } }
    let late = null
    const h = createFlowHistory({ serialize: () => JSON.stringify(boxStyle(node)), restore: () => {}, schedule: (fn) => (late = fn), cancel: () => { late = null } })
    h.touch()
    h.flush() // as it was: the answer of the catalog closed the first still state before its time
    node.dimensions = { width: 640, height: 320 }
    h.touch()
    late?.()
    assert.equal(h.canUndo(), false, type)
  }
})

test('the editor: the catalog’s answer does not close the first still state of a flow just put on the canvas', () => {
  assert.match(editor, /\.\.\.\(\(style\) => style && \{ style \}\)\(boxStyle\(n\)\)/)
  const at = editor.indexOf('async function refreshDatasources')
  const body = editor.slice(at, editor.indexOf('\n}\n', at))
  const early = body.indexOf('if (adoptReference) {')
  assert.ok(early > 0 && early < body.indexOf('history.flush()'))
  assert.match(body.slice(early, body.indexOf('history.flush()')), /syncSourceKeys\(\)\n\s*refreshIfMoved\(\)\n\s*return/)
})
