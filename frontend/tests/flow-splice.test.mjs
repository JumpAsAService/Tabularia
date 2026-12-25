// A step put into a link by taking it there, and one taken out with its neighbours joined
// (composables/flowSplice.ts), without a browser. Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { readFileSync } from 'node:fs'

register('./alias-hooks.mjs', import.meta.url)
const { spliceEdges, spliceLine, spliceUnder, spliceOut, spliceSides } = await import('~/composables/flowSplice.ts')
const { planStep } = await import('~/composables/flowChain.ts')

const node = (id, x, y = 0, more = {}) => ({ id, type: 'operation', position: { x, y }, width: 170, height: 64, ...more })
const edge = (source, target, h = 'left') => ({ id: `e-${source}-${h}-${target}`, source, target, sourceHandle: h === 'seq-in' ? 'seq-out' : 'out', targetHandle: h })
const row = [node('a', 0, 0, { type: 'source' }), node('b', 230), node('c', 460), node('d', 690)]
const chain = [edge('a', 'b'), edge('b', 'c'), edge('c', 'd')]

test('a step linked to nothing may go into every link of its own space; a linked one, a source or a loop into none', () => {
  const free = node('x', 300, 200)
  assert.deepEqual(spliceEdges([...row, free], chain, 'x'), ['e-a-left-b', 'e-b-left-c', 'e-c-left-d'])
  assert.deepEqual(spliceEdges(row, chain, 'b'), [])
  for (const type of ['source', 'output', 'comment', 'foreach', 'refresh']) assert.deepEqual(spliceEdges([...row, { ...free, type }], chain, 'x'), [])
  const loop = [node('box', 800, 0, { type: 'foreach' }), node('i', 20, 40, { parentNode: 'box' }), node('j', 240, 40, { parentNode: 'box' })]
  const inside = edge('i', 'j')
  assert.deepEqual(spliceEdges([...row, ...loop, free], [...chain, inside], 'x'), chain.map((e) => e.id))
  assert.deepEqual(spliceEdges([...row, ...loop, { ...free, parentNode: 'box' }], [...chain, inside], 'x'), ['e-i-left-j'])
})

test('the order of execution is not a table: its links take no step, and may not be turned into a circle', () => {
  const x = node('x', 300, 200, { type: 'script' })
  const before = edge('x', 'c', 'seq-in') // x runs before c
  assert.deepEqual(spliceEdges([...row, x], [...chain, before], 'x'), ['e-a-left-b', 'e-b-left-c'])
})

test('a link’s points are on the curve it is drawn with, from end to end', () => {
  const p = spliceLine('M100,50 C160,50 200,150 260,150', 12)
  assert.deepEqual(p[0], { x: 100, y: 50 })
  assert.deepEqual(p.at(-1), { x: 260, y: 150 })
  const middle = p[(p.length - 1) / 2] ?? p[p.length >> 1]
  assert.ok(Math.abs(middle.x - 180) < 8 && Math.abs(middle.y - 100) < 8)
  assert.ok(p.every((q, i) => !i || Math.hypot(q.x - p[i - 1].x, q.y - p[i - 1].y) < 20))
  assert.deepEqual(spliceLine(''), [])
  assert.equal(spliceLine('M-1.5e2,0 C0,0 10,10 20,1e1').at(-1).y, 10)
})

test('the link under a step: well inside its border to be taken, well outside to be let go; of two, the nearer to its middle', () => {
  const lines = [{ id: 'low', points: spliceLine('M0,100 C100,100 200,100 300,100') }, { id: 'high', points: spliceLine('M0,60 C100,60 200,60 300,60') }]
  const at = (y) => ({ x: 60, y, width: 170, height: 64 })
  assert.equal(spliceUnder(lines, at(64))?.id, 'low') // its middle is at 96
  assert.equal(spliceUnder(lines, at(30))?.id, 'high')
  assert.equal(spliceUnder(lines, at(96)), null) // it only grazes it
  assert.equal(spliceUnder(lines, at(96), 'low')?.id, 'low')
  assert.equal(spliceUnder(lines, at(120), 'low'), null)
  assert.equal(spliceUnder(lines, at(44), 'high')?.id, 'high') // between the two it keeps the one it has
  assert.equal(spliceUnder(lines, { x: 400, y: 90, width: 170, height: 64 }), null)
})

test('taken out of a chain: its neighbours are joined and what follows comes one step back', () => {
  const p = spliceOut(row, chain, 'b')
  assert.deepEqual(p.addEdges, [{ id: 'e-a-left-c', source: 'a', target: 'c', sourceHandle: 'out', targetHandle: 'left' }])
  assert.deepEqual(p.moves, [{ id: 'c', x: 230, y: 0 }, { id: 'd', x: 460, y: 0 }])
  assert.deepEqual([p.from, p.to], ['a', ['c']])
})

test('put in and taken out again, the flow is what it was', () => {
  const plan = planStep([...row, node('x', 400, 90)], chain, 'b', 'x', { edgeId: 'e-b-left-c', at: { x: 400, y: 10 }, snap: true })
  assert.deepEqual(plan.removeEdgeIds, ['e-b-left-c'])
  const place = new Map([...plan.moves, { id: 'x', ...plan.position }].map((m) => [m.id, m]))
  const nodes = [...row, node('x', 0)].map((n) => (place.has(n.id) ? { ...n, position: { x: place.get(n.id).x, y: place.get(n.id).y } } : n))
  const edges = [...chain.filter((e) => !plan.removeEdgeIds.includes(e.id)), ...plan.addEdges]
  const back = spliceOut(nodes, edges, 'x')
  assert.deepEqual(back.addEdges.map((e) => [e.source, e.target]), [['b', 'c']])
  assert.deepEqual(back.moves.map((m) => [m.id, m.x]), [['c', 460], ['d', 690]])
})

test('not joined: an end of the flow, a loop, the second table of a join; the order of execution counts for nothing', () => {
  assert.equal(spliceOut(row, chain, 'a'), null)
  assert.equal(spliceOut(row, chain, 'd'), null)
  assert.equal(spliceOut(row, [edge('a', 'b'), edge('b', 'c', 'right')], 'b'), null)
  assert.equal(spliceOut(row, [edge('a', 'b', 'right'), edge('b', 'c')], 'b'), null)
  assert.equal(spliceOut(row, [edge('a', 'b', 'seq-in'), edge('b', 'c')], 'b'), null)
  assert.equal(spliceSides({ id: 'b', type: 'foreach' }, chain), null)
  assert.equal(spliceSides(undefined, chain), null)
})

test('taken out where the way forks: every branch reads what it read', () => {
  const nodes = [...row.slice(0, 2), node('c', 460, -60), node('e', 460, 60)]
  const p = spliceOut(nodes, [edge('a', 'b'), edge('b', 'c'), edge('b', 'e')], 'b')
  assert.deepEqual(p.addEdges.map((e) => e.id), ['e-a-left-c', 'e-a-left-e'])
  assert.deepEqual(p.moves.map((m) => m.x), [230, 230])
})

test('what follows stays where it is when closing the gap would put it on another node, or before one it reads', () => {
  const other = node('z', 240, 90) // under b: d's other table
  assert.deepEqual(spliceOut([...row.slice(0, 3), node('d', 470, 90), other], [edge('a', 'b'), edge('b', 'd'), edge('z', 'd', 'right')], 'b').moves, [])
  assert.deepEqual(spliceOut([...row, node('z', 200, 0)], chain, 'b').moves, [])
  // far from it the gap closes by one step, not to the end
  assert.deepEqual(spliceOut([row[0], row[1], node('c', 1000)], [edge('a', 'b'), edge('b', 'c')], 'b').moves, [{ id: 'c', x: 770, y: 0 }])
})

test('the editor writes nothing of the canvas under the hand, and a drag whose end is never told lets go all the same', () => {
  const editor = readFileSync(new URL('../components/FlowEditor.vue', import.meta.url), 'utf8')
  assert.match(editor, /watch\(\(\) => inHand\.value \|\| serializeCanvas\(\), \(\) => history\.touch\(\)\)/)
  assert.match(editor, /if \(splice\.taken\(\)\) splice\.cancel\(\); outOfHand\(\)/)
  // Delete goes on taking a step away with its links: joining is Shift's
  assert.match(editor, /e\.shiftKey[^\n]*takeOut|takeOut[^\n]*e\.shiftKey/)
})

test('a drag leaves nothing listening on the window: one way of ending it takes the others away, and so does closing the editor', () => {
  const editor = readFileSync(new URL('../components/FlowEditor.vue', import.meta.url), 'utf8')
  const body = (name) => { const from = editor.indexOf(`function ${name}(`); return editor.slice(from, editor.indexOf('\n}\n', from)) }
  const hand = body('takeInHand')
  assert.match(hand, /handEnds\?\.abort\(\)/)
  assert.match(hand, /const let_ = \(\) => \{\n\s*ends\.abort\(\)/)
  assert.match(hand, /for \(const up of \['pointerup', 'pointercancel'\]\) window\.addEventListener\(up, let_, \{ capture: true, signal: ends\.signal \}\)/)
  assert.match(body('stillHand'), /addEventListener\('pointermove', moved, \{ capture: true, signal: until\.signal \}\)/)
  assert.match(editor, /onBeforeUnmount\(\(\) => \{ handEnds\?\.abort\(\); handStill\?\.abort\(\) \}\)/)
})
