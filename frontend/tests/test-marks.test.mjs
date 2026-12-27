// The tests of the flow on the nodes they check (composables/testMarks.ts, useTestMarks.ts,
// components/ui/TestMarks.vue): one sign for each node, true for as long as it is there. Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { readFileSync } from 'node:fs'

register('./alias-hooks.mjs', import.meta.url)
const { readTested, testMarks, testedPart } = await import('../composables/testMarks.ts')
const read = (path) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8')

const node = (id, data = {}, more = {}) => ({ id, type: 'operation', position: { x: 0, y: 0 }, data, ...more })
const edge = (source, target, targetHandle = 'left') => ({ source, target, sourceHandle: 'out', targetHandle })
// s → a → b, and s → c beside them; r joins in b; k only comes first, by sequence
const canvas = () => ({
  nodes: ['s', 'a', 'b', 'c', 'r', 'k'].map((id) => node(id, { v: 1 })),
  edges: [edge('s', 'a'), edge('a', 'b'), edge('r', 'b', 'right'), edge('s', 'c'), edge('k', 'b', 'seq-in')],
})
const outcome = (id, passed = true) => ({ test_id: id, name: `t${id}`, passed, rows: 1, rules: [], at: '' })
const told = (id, node, passed = true) => ({ id, node, part: '', outcome: outcome(id, passed) })

test('one sign for each node: passed when all are, failed with those that did, in their order', () => {
  const marks = testMarks([told(1, 'a'), told(2, 'b', false), told(3, 'b'), told(4, 'b', false)], [])
  assert.deepEqual(marks.map((m) => [m.node, m.state, m.failed.map((x) => x.id), m.of]), [['a', 'passed', [], 1], ['b', 'failed', [2, 4], 3]])
})

test('while one of its tests is to answer the node gives no verdict, and a test asked again counts once', () => {
  const marks = testMarks([told(1, 'a', false), told(2, 'a', false)], [{ id: 1, node: 'a' }])
  assert.deepEqual(marks.map((m) => [m.state, m.failed.map((x) => x.id), m.of]), [['asked', [2], 2]])
})

test('an outcome depends on the node and on all that comes before it, on nothing else', () => {
  const was = testedPart(canvas(), 'b')
  const after = (change) => { const c = canvas(); change(c, (id) => c.nodes.find((n) => n.id === id)); return testedPart(c, 'b') }
  assert.equal(after((c, n) => { n('b').position = { x: 9, y: 9 } }), was, 'moved')
  assert.equal(after((c, n) => { n('c').data.v = 2 }), was, 'a branch beside it')
  assert.equal(after((c, n) => { n('k').data.v = 2 }), was, 'only a sequence')
  assert.equal(after((c) => { c.nodes.reverse(); c.edges.reverse() }), was, 'written in another order')
  for (const id of ['s', 'a', 'b', 'r']) assert.notEqual(after((c, n) => { n(id).data.v = 2 }), was, id)
  assert.notEqual(after((c) => { c.edges.splice(0, 1) }), was, 'a link less')
  assert.notEqual(after((c) => { c.edges[2].source = 'c' }), was, 'a link from elsewhere')
  assert.equal(after((c) => { c.nodes.splice(2, 1) }), null, 'gone')
})

test('a loop is its body too, and a circle does not go on for ever', () => {
  const c = { nodes: [node('s'), node('loop', {}, { type: 'foreach' }), node('in', { v: 1 }, { parentNode: 'loop' })], edges: [edge('s', 'loop'), edge('loop', 's')] }
  const was = testedPart(c, 'loop')
  c.nodes[2].data.v = 2
  assert.notEqual(testedPart(c, 'loop'), was)
  assert.equal(readTested('{'), null)
  assert.equal(readTested('{"nodes":[]}'), null)
  assert.equal(testedPart(null, 'loop'), null)
})

// ── kept true ──
async function marksOf(more = {}) {
  const { effectScope, nextTick, ref } = await import('vue')
  const { useTestMarks } = await import('../composables/useTestMarks.ts')
  globalThis.document ??= { hidden: false }
  const lights = []
  const scope = effectScope()
  const now = ref(JSON.stringify(canvas()))
  globalThis.window = { matchMedia: () => ({ matches: !!more.still }) }
  const marks = scope.run(() => useTestMarks({
    saved: () => more.saved ?? now.value, now, light: (ids) => { lights.push(ids); return () => 5 },
    tests: async () => [{ id: 1, node_id: 'a' }, { id: 2, node_id: 'b' }],
  }))
  const seen = () => marks.marks.value.map((m) => `${m.node} ${m.state}`)
  const change = async (id) => { const c = JSON.parse(now.value); c.nodes.find((n) => n.id === id).data.v++; now.value = JSON.stringify(c); await nextTick() }
  return { marks, seen, change, lights, now, scope }
}
const both = [{ id: 1, node: 'a' }, { id: 2, node: 'b' }]
const wait = (ms) => new Promise((r) => setTimeout(r, ms))

test('asked, told one after the other, then one light to what failed', async () => {
  const { marks, seen, lights } = await marksOf()
  const first = marks.ask(both)
  assert.deepEqual(seen(), ['a asked', 'b asked'])
  marks.tell(first, [{ ...both[0], outcome: outcome(1, false), turn: 0 }, { ...both[1], outcome: outcome(2, false), turn: 1 }])
  assert.deepEqual(seen(), ['a failed', 'b asked'])
  await wait(260)
  assert.deepEqual(seen(), ['a failed', 'b failed'])
  assert.deepEqual(lights, [['a', 'b']])
  assert.deepEqual([...marks.hits], ['a', 'b'])
  // one asked by itself: the light goes to it, not to what had failed before
  marks.tell(marks.ask([both[0]]), [{ ...both[0], outcome: outcome(1, false), turn: 0 }])
  assert.deepEqual([...marks.hits], ['b'])
  await wait(200)
  assert.deepEqual(lights.slice(1), [['a']])
  marks.tell(marks.ask(both), [])
  await wait(200)
  assert.equal(lights.length, 2, 'no answer, no light')
})

test('a sign goes when its node changes, or anything before it, and does not come back', async () => {
  const { marks, seen, change, now } = await marksOf({ still: true })
  const was = now.value
  marks.tell(marks.ask(both), both.map((x, i) => ({ ...x, outcome: outcome(x.id, false), turn: i })))
  assert.deepEqual(seen(), ['a failed', 'b failed'], 'under reduced motion, at once')
  await change('c')
  assert.equal(seen().length, 2)
  await change('b')
  assert.deepEqual(seen(), ['a failed'])
  await change('s')
  assert.deepEqual(seen(), [])
  now.value = was
  assert.deepEqual(seen(), [])
})

test('the canvas has gone past the draft the tests ran on: nothing is said of what changed', async () => {
  const old = canvas()
  old.nodes.find((n) => n.id === 'b').data.v = 7
  const { marks, seen } = await marksOf({ still: true, saved: JSON.stringify(old) })
  marks.tell(marks.ask(both), both.map((x, i) => ({ ...x, outcome: outcome(x.id, false), turn: i })))
  assert.deepEqual(seen(), ['a failed'])
})

test('the tests could not run: the signs are what they were', async () => {
  const { marks, seen } = await marksOf({ still: true })
  marks.tell(marks.ask(both), [{ ...both[0], outcome: outcome(1, false), turn: 0 }])
  assert.deepEqual(seen(), ['a failed'], 'one that did not answer waits no longer')
  marks.tell(marks.ask(both), [])
  assert.deepEqual(seen(), ['a failed'])
  marks.forget(1)
  assert.deepEqual(seen(), [])
})

test('the tests are asked again before the first answer is here: it is let go when it comes', async () => {
  const { marks, seen, change } = await marksOf({ still: true })
  const answers = (passed) => both.map((x, i) => ({ ...x, outcome: outcome(x.id, passed), turn: i }))
  const old = marks.ask(both)
  await change('s')
  const now = marks.ask(both)
  assert.equal(marks.tell(old, answers(true)), false, 'before the newer one')
  assert.deepEqual(seen(), ['a asked', 'b asked'], 'still waiting for the newer one')
  assert.equal(marks.tell(now, answers(false)), true)
  assert.equal(marks.tell(old, answers(true)), false, 'after it')
  assert.deepEqual(seen(), ['a failed', 'b failed'])
  // it could not run: nothing is taken from those that wait
  const next = marks.ask(both)
  marks.tell(now, [])
  assert.deepEqual(seen(), ['a asked', 'b asked'])
  marks.tell(next, answers(true))
  // a publication ran them meanwhile
  const late = marks.ask(both)
  await marks.refused([outcome(1), outcome(2, false)], null, () => true)
  assert.equal(marks.tell(late, answers(true)), false)
})

test('a stopped publication: the signs under its window, the light once it is closed, and one only', async () => {
  const { marks, seen, lights, now } = await marksOf()
  await marks.refused([outcome(1), outcome(2, false)], now.value, () => true)
  assert.ok(seen().includes('b failed'))
  await wait(200)
  assert.equal(lights.length, 0)
  marks.uncovered()
  await wait(200)
  assert.deepEqual(lights, [['b']])
  marks.uncovered()
  await wait(200)
  assert.equal(lights.length, 1)
  marks.published(true)
  assert.ok(seen().includes('b failed'), 'published all the same: it still fails')
  marks.published(false)
  assert.deepEqual(seen(), [])
})

test('the pointer rests before a node is lit, the focus does not wait', async () => {
  const { marks } = await marksOf()
  marks.point('a')
  assert.equal(marks.pointed.value, null)
  marks.point(null)
  await wait(150)
  assert.equal(marks.pointed.value, null, 'only crossed')
  marks.point('a', true)
  assert.equal(marks.pointed.value, 'a')
  marks.point(null)
  marks.point('b')
  assert.equal(marks.pointed.value, 'b', 'from one test to the next')
})

test('nothing is written in the flow, and no node knows', () => {
  for (const f of ['composables/useTestMarks.ts', 'composables/testMarks.ts', 'components/ui/TestMarks.vue'])
    assert.doesNotMatch(read(f), /\b(addNodes|addEdges|setNodes|setEdges|removeNodes|removeEdges|updateNode|updateNodeData|applyNodeChanges)\b/, f)
  const editor = read('components/FlowEditor.vue')
  assert.match(editor, /<TestMarks :tests="testsOnCanvas" :name="nodeName" @open="openTest" \/>/)
  assert.match(editor, /watch\(publishOpen, \(open\) => \{ if \(!open\) testsOnCanvas\.uncovered\(\) \}\)/)
  // published first, then the window closes: no light of what failed goes with the one of the publication
  const f = editor.slice(editor.indexOf('async function confirmPublish('), editor.indexOf('// Leaving with unsaved changes asks'))
  assert.ok(f.indexOf('testsOnCanvas.published(force)') < f.indexOf('publishOpen.value = false'))
  // the draft is saved before the canvas is told that the tests run on it
  const panel = read('components/FlowTestsPanel.vue')
  const run = panel.slice(panel.indexOf('async function run('))
  assert.ok(run.indexOf('props.beforeRun()') < run.indexOf('props.canvas.ask('))
  assert.ok(run.indexOf('props.canvas.ask(') < run.indexOf('flowsApi.runTests('))
  assert.match(run, /catch \(e\) \{\n\s+props\.canvas\.tell\(round, \[\]\)/)
  // an answer that is late says nothing, in a toast neither
  assert.match(run, /if \(!props\.canvas\.tell\(round, [^\n]*\) return\n/)
})

test('what failed can be put away with Esc, and a test that is deleted lights nothing', () => {
  const marks = read('components/ui/TestMarks.vue')
  assert.match(marks, /if \(e\.key !== 'Escape' \|\| e\.defaultPrevented\) return\n\s+e\.preventDefault\(\)\n\s+open\.value = null/)
  assert.match(marks, /onBeforeUnmount\(\(\) => document\.removeEventListener\('keydown', putAway\)\)/)
  assert.match(read('components/FlowTestsPanel.vue'), /tests\.value = tests\.value\.filter\(\(v\) => v\.id !== x\.id\)\n\s+point\(null\)/)
})

test('without motion nothing turns, grows or shakes', () => {
  const css = read('components/ui/TestMarks.vue').split('<style scoped>')[1]
  assert.doesNotMatch(css.slice(0, css.indexOf('@media (prefers-reduced-motion: no-preference)')), /animation:/)
})

test('the five languages have its words', async () => {
  const used = new Set([...(read('components/ui/TestMarks.vue') + read('components/FlowTestsPanel.vue')).matchAll(/testMarks\.([A-Za-z]+)/g)].map((m) => m[1]))
  assert.ok(used.size >= 5)
  for (const l of ['it', 'en', 'fr', 'de', 'es']) {
    const words = (await import(`../i18n/locales/${l}.work.ts`)).default.testMarks
    assert.deepEqual(Object.keys(words).sort(), [...used].sort(), l)
  }
})
