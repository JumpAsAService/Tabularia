// The sign of a node at work (composables/nodeWork.ts, components/nodes/NodeWork.vue): one for every
// kind of node, on the node that was clicked, and never something the answer waits for.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { readFileSync } from 'node:fs'

register('./alias-hooks.mjs', import.meta.url)
const W = await import('../composables/nodeWork.ts')
const { effect } = await import('vue')
const read = (path) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8')

/** The nodes at work, with a clock moved by hand. */
function work() {
  const late = []
  const w = W.createNodeWork((fn, ms) => late.push([fn, ms]))
  return { ...w, late, pass: () => { for (const [fn] of late.splice(0)) fn() } }
}

test('a node at work, then done: the sign closes for a moment and is gone', () => {
  const w = work()
  const cancel = () => {}
  w.start('a', 100, cancel)
  assert.deepEqual(w.at.get('a'), { since: 100, cancel })
  w.end('a', true)
  assert.deepEqual(w.at.get('a'), { since: 100, done: true }) // nothing left to cancel
  assert.equal(w.late[0][1], W.NODE_WORK_DONE_MS)
  assert.ok(W.NODE_WORK_DONE_MS <= 300)
  w.pass()
  assert.equal(w.at.has('a'), false)
})

test('stopped, or over an error: it just goes', () => {
  const w = work()
  w.start('a', 0)
  w.end('a', false)
  assert.equal(w.at.size, 0)
  assert.equal(w.late.length, 0)
  w.end('never', true)
  assert.equal(w.at.size, 0)
})

test('a node asked again while its sign closes is at work, and the old end does not take it away', () => {
  const w = work()
  w.start('a', 0)
  w.end('a', true)
  w.start('a', 500)
  w.pass()
  assert.deepEqual(w.at.get('a'), { since: 500, cancel: undefined })
})

test('a node that starts or ends redraws itself, not the others', () => {
  const w = work()
  const drawn = { a: 0, b: 0 }
  for (const id of ['a', 'b']) effect(() => { w.at.get(id); drawn[id]++ })
  w.start('a', 0)
  w.end('a', false)
  assert.deepEqual(drawn, { a: 3, b: 1 })
})

test('the seconds: whole ones, and when the next is due', () => {
  assert.deepEqual(W.secondsSince(1000, 1000), { seconds: 0, next: 1000 })
  assert.deepEqual(W.secondsSince(1000, 3250), { seconds: 2, next: 750 })
  assert.deepEqual(W.secondsSince(1000, 900), { seconds: 0, next: 1000 }) // never less than none
})

test('every node whose rows are computed wears the same sign', () => {
  for (const kind of ['Source', 'Operation', 'Output', 'Foreach', 'Script', 'Container', 'Model', 'Predict', 'BayesModel'])
    assert.match(read(`components/nodes/${kind}Node.vue`), /<NodeWork :id="id" \/>/, kind)
  const editor = read('components/FlowEditor.vue')
  assert.match(editor, /provide\(NODE_WORK_KEY, nodeWork\.at\)/)
  assert.match(editor, /nodeWork\.start\(now, since, cancelPreview\)/)
  // it closes only over the rows of that very node: another click, an error, a Cancel are no success
  assert.match(editor, /nodeWork\.end\(was, !now && previewNodeId\.value === was && !!preview\.value\)/)
})

test('the sign: late enough not to flash, still for who asks for no motion, one turning thing', () => {
  const sign = read('components/nodes/NodeWork.vue')
  assert.ok(W.NODE_WORK_AFTER_MS >= 250)
  assert.match(sign, /class="node-wait nodrag nopan"/)
  assert.match(sign, /@click\.stop="work\.cancel\(\)"/)
  assert.equal((sign.match(/infinite/g) ?? []).length, 1)
  assert.match(sign, /@media \(prefers-reduced-motion: no-preference\) \{\n {2}\.node-work > i \{ animation: node-work-turn/)
  // the clock is a component of its own, and stops with the page out of sight
  const clock = read('components/nodes/NodeSeconds.vue')
  assert.match(clock, /if \(!document\.hidden\) timer = setTimeout/)
  assert.match(clock, /removeEventListener\('visibilitychange', tick\)/)
})

test('a node whose rows could not be computed keeps a cross, until it is computed again or is not the same step', () => {
  const w = work()
  w.start('a', 100)
  w.end('a', false)
  w.fail('a', 'no column «area»', 'k1')
  assert.equal(w.at.get('a').failed, 'no column «area»')
  w.pass()
  assert.ok(w.at.has('a'), 'nothing takes it away by itself')
  w.start('b', 200)
  const same = (id, of) => id === 'a' && of === 'k1'
  w.keep(same)
  assert.deepEqual([...w.at.keys()], ['a', 'b'], 'another at work is not touched')
  w.keep((id, of) => id === 'a' && of === 'k2') // its parameters, or those of a step before it, have changed
  assert.deepEqual([...w.at.keys()], ['b'])
  w.fail('a', 'no column «area»', 'k1')
  w.start('a', 300)
  assert.equal(w.at.get('a').failed, undefined)

  const sign = read('components/nodes/NodeWork.vue')
  assert.match(sign, /v-if="work\?\.failed !== undefined" class="node-tick node-cross no-rows"[^>]*:title="work\.failed" role="img" :aria-label="\$t\('nodeWork\.failed'\)"/)
  const editor = read('components/FlowEditor.vue')
  assert.match(editor, /if \(was && !now && previewNodeId\.value === was && previewError\.value\) nodeWork\.fail\(was, previewError\.value, previewBody\(was\)\.key\)/)
  assert.match(editor, /nodeWork\.keep\(\(id, of\) => !!findNode\(id\) && previewBody\(id\)\.key === of\)/)
})
