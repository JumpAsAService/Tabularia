// The strip of steps over the table (components/ChainStrip.vue) and the previews asked ahead of the
// person (composables/previewAhead.ts): the road it shows, the step under the finger, what is asked
// and, above all, what is not.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const { chainAlong, nearestFirst, stepUnder, nameCap, LEAST_NAME } = await import('../composables/chainStrip.ts')
const { createPreviewAhead, MOST_AHEAD, REST_ON_NODE_MS } = await import('../composables/previewAhead.ts')
const editor = readFileSync(new URL('../components/FlowEditor.vue', import.meta.url), 'utf8')

const node = (id, x, y = 0, more = {}) => ({ id, type: id.startsWith('s') ? 'source' : 'operation', position: { x, y }, ...more })
const edge = (source, target, targetHandle = 'left') => ({ id: `${source}-${target}`, source, target, targetHandle })
// s1 → a → j → b → out, with s2 → t into the join's right, and b → c beside the output
const nodes = [node('s1', 0), node('a', 1), node('j', 2), node('b', 3), node('out', 4), node('s2', 0, 200), node('t', 1, 200), node('c', 4, 200)]
const edges = [edge('s1', 'a'), edge('a', 'j'), edge('s2', 't'), edge('t', 'j', 'right'), edge('j', 'b'), edge('b', 'out'), edge('b', 'c')]
const ids = (line) => line.map((s) => s.id).join(' ')

test('the strip is the road through the step on screen: the left input, then the nearest step after', () => {
  const line = chainAlong(nodes, edges, 'j')
  assert.equal(ids(line), 's1 a j b out')
  assert.deepEqual(line[2], { id: 'j', before: ['t'], after: [] })
  assert.deepEqual(line[3], { id: 'b', before: [], after: ['c'] })
  assert.deepEqual(chainAlong(nodes, edges, 'gone'), [])
  assert.equal(ids(chainAlong(nodes, [], 'a')), 'a')
})

test('going along it never changes it; at a fork it goes over to the other road, and back', () => {
  const right = chainAlong(nodes, edges, 't', ['s1', 'a', 'j', 'b', 'c'])
  assert.equal(ids(right), 's2 t j b c', 'what follows is still the road one was on')
  for (const at of ['s2', 'j', 'b', 'c']) assert.equal(ids(chainAlong(nodes, edges, at, right.map((s) => s.id))), 's2 t j b c')
  assert.deepEqual(right[2].before, ['a'])
  assert.equal(ids(chainAlong(nodes, edges, 'a', right.map((s) => s.id))), 's1 a j b c')
})

test('a flow that changes changes the strip: a step put in between, an end that goes on, a link gone', () => {
  const kept = ['s1', 'a', 'j', 'b', 'out']
  const more = [...nodes, node('n', 1.5)]
  assert.equal(ids(chainAlong(more, [edge('s1', 'a'), edge('a', 'n'), edge('n', 'j'), ...edges.slice(2)], 'j', kept)), 's1 a n j b out')
  assert.equal(ids(chainAlong(more, [...edges, edge('out', 'n')], 'b', kept)), 's1 a j b out n')
  assert.equal(ids(chainAlong(nodes, edges.filter((e) => e.id !== 'a-j'), 'b', kept)), 's2 t j b out')
})

test('three roads into a step are all reached by pressing its sign; a loop does not go on for ever; orders are no road', () => {
  const three = [node('s1', 0), node('s2', 0, 100), node('s3', 0, 200), node('u', 1)]
  const into = [edge('s1', 'u'), edge('s2', 'u', 'right'), edge('s3', 'u', 'right')]
  const seen = ['s1']
  for (let i = 0; i < 3; i++) seen.push(chainAlong(three, into, 'u', [seen.at(-1), 'u'])[1].before[0])
  assert.deepEqual(seen, ['s1', 's2', 's3', 's1'])
  assert.equal(ids(chainAlong([node('a', 0), node('b', 1)], [edge('a', 'b'), edge('b', 'a')], 'a')).split(' ').length, 2)
  assert.equal(ids(chainAlong([node('a', 0), node('b', 1)], [edge('a', 'b', 'seq-in')], 'a')), 'a')
})

test('inside a loop the strip comes from its container', () => {
  const inner = [node('s1', 0), node('box', 1, 0, { type: 'foreach' }), node('x', 0, 0, { parentNode: 'box' }), node('y', 1, 0, { parentNode: 'box' })]
  const line = chainAlong(inner, [edge('s1', 'box'), edge('x', 'y')], 'y')
  assert.equal(ids(line), 's1 box x y')
  assert.equal(ids(chainAlong(inner, [edge('s1', 'box'), edge('x', 'y')], 'box', line.map((s) => s.id))), 's1 box x y')
})

test('the nearest steps come first, the one after before the one before', () => {
  assert.deepEqual(nearestFirst(['a', 'b', 'c', 'd', 'e'], 'b'), ['c', 'a', 'd', 'e'])
  assert.deepEqual(nearestFirst(['a', 'b'], 'z'), ['a', 'b'])
})

test('the step under the finger: one a notch, and a finger still on a border does not go back and forth', () => {
  const boxes = [[0, 100], [120, 200], [220, 300]] // the borders: 110 and 210
  assert.equal(stepUnder(-50, boxes), 0)
  assert.equal(stepUnder(900, boxes), 2)
  assert.equal(stepUnder(111, boxes, 0), 0, 'just past the border')
  assert.equal(stepUnder(114, boxes, 0), 1)
  assert.equal(stepUnder(109, boxes, 1), 1)
  assert.equal(stepUnder(105, boxes, 1), 0)
  assert.equal(stepUnder(250, boxes, 0), 2, 'a quick finger')
  assert.equal(stepUnder(10, []), -1)
})

test('names that do not fit: the long ones are cut first, and too short to be read they all go', () => {
  assert.equal(nameCap([40, 60, 80], 200), Infinity)
  assert.equal(nameCap([40, 60, 200], 200), 100)
  assert.equal(nameCap([200, 200], 150), 75)
  assert.equal(nameCap([200, 200], LEAST_NAME * 2 - 1), 0)
  assert.equal(nameCap([], 10), Infinity)
})

/** An editor of steps with a cache: what is asked, and by whose will. */
function kitchen({ cached = ['b', 'c', 'd'], near = ['b', 'c', 'd'] } = {}) {
  const asked = []
  const has = new Set()
  const todo = [] // what waits for the page to be at rest, or for a time to pass
  const k = { asked, has, todo, free: true, hidden: false, dropped: 0, key: '' }
  const later = (kind) => (fn, ms) => { const t = { kind, fn, ms }; todo.push(t); return () => { const i = todo.indexOf(t); if (i >= 0) todo.splice(i, 1) } }
  k.ahead = createPreviewAhead({
    near: () => near,
    lacks: (id) => cached.includes(id) && !has.has(id),
    keyOf: (id) => id + k.key,
    ask: (id) => new Promise((ok, no) => asked.push({ id, ok: () => { has.add(id); ok(id) }, no })),
    drop: () => { k.dropped++ },
    free: () => k.free, hidden: () => k.hidden, idle: later('idle'), wait: later('wait'),
  })
  k.run = () => { const t = todo.shift(); t?.fn(); return t }
  k.flush = () => new Promise((r) => setTimeout(r, 0))
  return k
}

test('the steps around come one at a time, once the page is at rest, and only those the server has ready', async () => {
  const k = kitchen({ cached: ['b', 'd'] })
  k.ahead.start()
  assert.equal(k.asked.length, 0, 'not at once')
  k.run()
  assert.deepEqual(k.asked.map((a) => a.id), ['b'])
  assert.equal(k.todo.length, 0, 'one at a time')
  k.asked[0].ok(); await k.flush(); k.run()
  assert.deepEqual(k.asked.map((a) => a.id), ['b', 'd'], 'c is not in the cache: never asked')
  k.asked[1].ok(); await k.flush(); k.run()
  assert.equal(k.asked.length, 2)
})

test('while something the person asked for is on its way nothing starts; on a hidden page neither', () => {
  const k = kitchen()
  k.free = false
  k.ahead.start(); k.run()
  assert.equal(k.asked.length, 0)
  assert.equal(k.todo[0].kind, 'wait')
  k.free = true; k.run()
  assert.equal(k.asked.length, 1)

  const h = kitchen()
  h.hidden = true
  h.ahead.start(); h.run()
  assert.deepEqual([h.asked.length, h.todo.length], [0, 0], 'no timer goes on either')
})

test('a click stops what is on its way, unless it is what was clicked: then its answer is the one waited for', async () => {
  const k = kitchen()
  k.ahead.start(); k.run()
  k.ahead.stop('b')
  assert.equal(k.dropped, 0)
  const early = k.ahead.coming('b')
  k.asked[0].ok()
  assert.equal(await early, 'b')

  const o = kitchen()
  o.ahead.start(); o.run()
  o.ahead.stop('c')
  assert.equal(o.dropped, 1)
  assert.equal(o.ahead.coming('b'), null)
  o.asked[0].no(new Error('aborted')); await o.flush()
  assert.equal(o.todo.length, 0, 'what was stopped does not start again by itself')
  o.ahead.start(); o.run()
  assert.equal(o.asked[1].id, 'b', 'and stopped is not refused')
})

test('a step changed meanwhile does not take the answer of what it was', () => {
  const k = kitchen()
  k.ahead.start(); k.run()
  k.key = '2'
  assert.equal(k.ahead.coming('b'), null)
})

test('a refusal is not asked again until the flow changes', async () => {
  const k = kitchen({ near: ['b'] })
  k.ahead.start(); k.run()
  k.asked[0].no(new Error('500')); await k.flush(); k.run()
  assert.equal(k.asked.length, 1)
  k.ahead.changed(); k.ahead.start(); k.run()
  assert.equal(k.asked.length, 2)
})

test('the pointer resting on a node asks for it first; passing over it asks nothing', () => {
  const k = kitchen()
  k.ahead.start(); k.run() // b is on its way
  k.ahead.over('d')
  assert.deepEqual([k.todo.at(-1).kind, k.todo.at(-1).ms], ['wait', REST_ON_NODE_MS])
  k.ahead.over(null)
  assert.equal(k.todo.length, 0)
  k.ahead.over('d'); k.run()
  assert.deepEqual([k.asked.at(-1).id, k.dropped], ['d', 1])
  k.ahead.over('zz') // not in the cache
  assert.equal(k.todo.length, 0)
})

test('never more steps ahead than the page can remember beside what was seen', () => {
  const many = Array.from({ length: 30 }, (_, i) => `n${i}`)
  const k = kitchen({ cached: many.slice(MOST_AHEAD), near: many })
  k.ahead.start(); k.run()
  assert.equal(k.asked.length, 0)
})

test('the editor: a slot of its own, no pause for rows one read away, the pause kept for whoever only goes past', () => {
  assert.match(editor, /apiPreview\(body!, 'ahead'\)/)
  assert.match(editor, /lacks: \(id\) => cachedNodes\.has\(id\) && !inMemory\(id\)/)
  assert.match(editor, /const now = !passing && oneRead\(nodeId\)/)
  assert.match(editor, /walkGraph\(way, e\.repeat\)/)
  assert.match(editor, /if \(passing\) passingTimer = setTimeout\(count, PROFILE_SETTLE_MS\)/)
  assert.match(editor, /function stopCount\(\) \{\n  countSeq\+\+\n  clearTimeout\(passingTimer\)/)
})

test('with too many steps for their names, the one on screen keeps its own', () => {
  const css = readFileSync(new URL('../components/ChainStrip.vue', import.meta.url), 'utf8').split('<style')[1]
  assert.match(css, /\.tight \.cs-step:not\(\.on\) \.cs-name \{ display: none; \}/)
  assert.doesNotMatch(css, /\.tight \.cs-name \{ display: none/)
})
