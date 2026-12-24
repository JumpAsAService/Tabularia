// Linking two steps by hand, without a browser (composables/flowLinks.ts): where a thread may end,
// why it may not elsewhere, what the hand is aiming at, which edge gives way.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

import { linkAim, linkCircle, linkEnds, linkPlan, linkReplaces, placeBeside } from '../composables/flowLinks.ts'

const read = (p) => readFileSync(new URL(`../${p}`, import.meta.url), 'utf8')
const W = 170
const H = 70
/** A node as the canvas draws it: its inputs on the left border, one or two, its outputs on the right. */
const node = (id, x, y, { type = 'operation', into = ['left'], out = ['out'], width = W, height = H, ...more } = {}) => {
  const side = (ids, at, kind) => ids.map((h, i) => ({ id: h, type: kind, x: at, y: y + height * (ids.length === 1 ? 0.5 : (i + 1) / 3) }))
  return { id, type, x, y, width, height, handles: [...side(into, x, 'target'), ...side(out, x + width, 'source')], ...more }
}
const edge = (source, target, targetHandle = 'left', sourceHandle = 'out') => ({ id: `e-${source}-${targetHandle}-${target}`, source, target, sourceHandle, targetHandle })
const SOURCE = { type: 'source', into: ['seq-in'], out: [null] }
const JOIN = { into: ['left', 'right'] }
const OUTPUT = { type: 'output', into: ['left', 'seq-in'], out: ['seq-out'] }

// source → a → join → sort → out, and b on its own
const FLOW = [node('source', 0, 100, SOURCE), node('a', 230, 100), node('b', 230, 300), node('join', 460, 100, JOIN), node('sort', 690, 100), node('out', 920, 100, OUTPUT), node('note', 0, 300, { type: 'comment', into: [], out: [] })]
const EDGES = [edge('source', 'a', 'left', null), edge('a', 'join'), edge('join', 'sort'), edge('sort', 'out')]
const from = (n, handle = 'out', type = 'source', moving) => ({ node: n, handle, type, ...(moving ? { moving } : {}) })
const spots = (p) => p.spots.map((s) => `${s.node}.${s.handle}`)

test('a thread out of a step may end at any input that comes after it, and nowhere before', () => {
  const p = linkPlan(FLOW, EDGES, from('a'))
  assert.deepEqual(spots(p), ['b.left', 'join.right', 'sort.left', 'out.left'])
  assert.equal(p.refused.get('source'), 'noInput') // a source takes its place in the order, not data
  assert.equal(p.refused.get('note'), 'note')
  const late = linkPlan(FLOW, EDGES, from('sort'))
  assert.deepEqual(spots(late), ['b.left'])
  assert.deepEqual(['a', 'join'].map((id) => late.refused.get(id)), ['cycle', 'cycle'])
  assert.equal(late.refused.get('out'), 'already')
})

test('an input reads one step: the edge that gives way is known beforehand', () => {
  const p = linkPlan(FLOW, EDGES, from('b'))
  const of = (n, h) => p.spots.find((s) => s.node === n && s.handle === h).replaces
  assert.equal(of('join', 'left'), 'e-a-left-join')
  assert.equal(of('join', 'right'), null)
  assert.equal(of('out', 'left'), 'e-sort-left-out')
  assert.deepEqual(linkReplaces(EDGES, { source: 'b', target: 'join', targetHandle: 'left' }), ['e-a-left-join'])
  assert.deepEqual(linkReplaces(EDGES, { source: 'b', target: 'join', targetHandle: 'right' }), [])
  // an edge saved without its handle is the main input's
  assert.deepEqual(linkReplaces([{ id: 'old', source: 'a', target: 'sort' }], { source: 'b', target: 'sort', targetHandle: 'left' }), ['old'])
})

test('the order of execution has its own places, takes many before one, and goes round in no circle either', () => {
  const nodes = [...FLOW, node('refresh', 0, 500, { type: 'refresh', into: ['seq-in'], out: ['seq-out'] })]
  const seq = edge('refresh', 'source', 'seq-in', 'seq-out')
  const p = linkPlan(nodes, EDGES, from('refresh', 'seq-out'))
  assert.equal(p.seq, true)
  assert.deepEqual(spots(p), ['source.seq-in', 'out.seq-in'])
  assert.equal(p.refused.get('a'), 'noSequence')
  assert.deepEqual(linkReplaces([...EDGES, seq, edge('x', 'source', 'seq-in', 'seq-out')], { source: 'refresh', target: 'source', targetHandle: 'seq-in' }), [seq.id])
  // the output of what the refresh starts, before the refresh: neither would ever begin
  assert.equal(linkPlan(nodes, [...EDGES, seq], from('out', 'seq-out')).refused.get('refresh'), 'cycle')
  assert.equal(linkPlan(nodes, [...EDGES, seq], from('out', 'seq-out')).refused.get('source'), 'cycle')
})

test('pulled out of an input, it looks for the step to read: the outputs before it', () => {
  const p = linkPlan(FLOW, EDGES, from('join', 'right', 'target'))
  assert.deepEqual(spots(p), ['source.null', 'a.out', 'b.out'])
  assert.equal(p.refused.get('sort'), 'cycle')
  assert.equal(p.refused.get('out'), 'noOutput')
  assert.ok(p.spots.every((s) => s.replaces === null))
  // of an input that reads one already, whatever is chosen takes its place
  assert.ok(linkPlan(FLOW, EDGES, from('sort', 'left', 'target')).spots.every((s) => s.replaces === 'e-join-left-sort'))
  assert.deepEqual(linkEnds(p.from, p.spots[2]), { source: 'b', sourceHandle: 'out', target: 'join', targetHandle: 'right' })
  assert.deepEqual(linkEnds(from('b'), { node: 'join', handle: 'right' }), { source: 'b', sourceHandle: 'out', target: 'join', targetHandle: 'right' })
})

test('the end of an edge taken elsewhere: where it was is no link «already there», and gives way to nothing', () => {
  const p = linkPlan(FLOW, EDGES, from('a', 'out', 'source', 'e-a-left-join'))
  const was = p.spots.find((s) => s.node === 'join' && s.handle === 'left')
  assert.equal(was.same, true)
  assert.equal(was.replaces, null)
  assert.equal(p.spots.find((s) => s.node === 'sort').replaces, 'e-join-left-sort')
})

test('a loop’s body: its steps are linked among them, the loop itself with the rest', () => {
  const box = node('loop', 460, 60, { type: 'foreach', into: ['left', 'right'], width: 460, height: 280 })
  const inside = (id, x, more) => node(id, x, 120, { parentNode: 'loop', ...more })
  const nodes = [node('source', 0, 100, SOURCE), node('a', 230, 100), box, inside('x', 480), inside('y', 700, JOIN), node('after', 1000, 100)]
  const edges = [edge('source', 'a', 'left', null), edge('a', 'loop'), edge('loop', 'after')]
  const out = linkPlan(nodes, edges, from('source', null))
  assert.deepEqual(spots(out).filter((s) => !s.startsWith('a')), ['loop.left', 'loop.right', 'y.right']) // the table of a join of the body comes from outside
  assert.equal(out.refused.get('x'), 'loopIn')
  const own = linkPlan(nodes, edges, from('x'))
  assert.deepEqual(spots(own), ['y.left', 'y.right'])
  assert.equal(own.refused.get('loop'), 'cycle')
  assert.equal(own.refused.get('a'), 'cycle') // the loop reads it, so its body does
  assert.equal(own.refused.get('after'), 'loopOut')
  // the step beside, in the same box, is not «before» it for that
  assert.deepEqual([...linkCircle(nodes, edges, 'x', true)].sort(), ['a', 'loop', 'source', 'x'])
  assert.deepEqual([...linkCircle(nodes, [...edges, edge('x', 'y')], 'x', false)].sort(), ['after', 'loop', 'x', 'y'])
})

test('the magnet: the nearest place within reach, and the one it has keeps it between two', () => {
  const p = linkPlan(FLOW, EDGES, from('a'))
  const at = (x, y, held) => linkAim(p, { x, y }, 30, held)
  assert.equal(at(300, 500).kind, 'void')
  assert.equal(at(210, 338).spot?.node, 'b') // 20 px before the handle
  assert.equal(at(150, 335).kind, 'void')
  assert.equal(at(250, 130).kind, 'home') // over the step it comes from
  const j = linkPlan(FLOW, EDGES, from('b'))
  const [top, low] = ['left', 'right'].map((h) => j.spots.find((s) => s.node === 'join' && s.handle === h))
  const y = (top.y + low.y) / 2
  assert.equal(linkAim(j, { x: 440, y: y + 2 }, 30, top).spot, top)
  assert.equal(linkAim(j, { x: 440, y: y + 2 }, 30, low).spot, low)
  assert.equal(linkAim(j, { x: 440, y: low.y }, 30, top).spot, low)
})

test('let go on the body of a node: its first free input, or the nearer one when none is', () => {
  const p = linkPlan(FLOW, EDGES, from('b'))
  const body = (y) => linkAim(p, { x: 560, y }, 30).spot
  assert.equal(body(110).handle, 'right') // the main one is taken
  assert.equal(linkAim(linkPlan(FLOW, EDGES.slice(2), from('b')), { x: 560, y: 160 }, 30).spot.handle, 'left') // both free: the main one
  const full = linkPlan(FLOW, [...EDGES, edge('source', 'join', 'right', null)], from('b'))
  assert.equal(linkAim(full, { x: 560, y: 104 }, 30).spot.handle, 'left')
  assert.equal(linkAim(full, { x: 560, y: 166 }, 30).spot.handle, 'right')
  assert.deepEqual(linkAim(linkPlan(FLOW, EDGES, from('sort')), { x: 300, y: 130 }, 30), { kind: 'refused', node: 'a', why: 'cycle' })
})

test('over a loop: from outside its box takes it and a step of it says why not; from inside, its empty part is the void', () => {
  const nodes = [node('a', 0, 100), node('loop', 300, 60, { type: 'foreach', into: ['left', 'right'], width: 460, height: 280 }), node('x', 330, 120, { parentNode: 'loop' }), node('y', 550, 220, { parentNode: 'loop' })]
  const outside = linkPlan(nodes, [], from('a'))
  assert.deepEqual(linkAim(outside, { x: 400, y: 150 }, 30), { kind: 'refused', node: 'x', why: 'loopIn' })
  assert.equal(linkAim(outside, { x: 620, y: 100 }, 30).spot.node, 'loop')
  const inside = linkPlan(nodes, [], from('x'))
  assert.equal(linkAim(inside, { x: 650, y: 100 }, 30).kind, 'void')
  assert.equal(linkAim(inside, { x: 620, y: 250 }, 30).spot.node, 'y')
})

test('sixty nodes: the rules are worked out once, and a movement only looks', () => {
  const nodes = Array.from({ length: 60 }, (_, i) => node(`n${i}`, (i % 10) * 230, Math.floor(i / 10) * 120, i % 5 ? {} : JOIN))
  const edges = Array.from({ length: 59 }, (_, i) => edge(`n${i}`, `n${i + 1}`))
  const p = linkPlan(nodes, edges, from('n30'))
  assert.equal(p.refused.get('n12'), 'cycle')
  const t0 = performance.now()
  for (let i = 0; i < 1000; i++) linkAim(p, { x: i * 2.3, y: (i * 7) % 720 }, 34)
  assert.ok(performance.now() - t0 < 250, 'a thousand movements in a quarter of a second at the very worst')
  const gesture = read('composables/useFlowLink.ts')
  assert.equal(gesture.match(/linkPlan\(/g).length, 1)
  assert.doesNotMatch(gesture.slice(gesture.indexOf('function follow('), gesture.indexOf('/** Let go:')), /linkPlan|getBoundingClientRect|querySelectorAll/)
})

test('the editor: Vue Flow’s own validity is not used (it would also drop saved edges), and a link is one step of the history', () => {
  const editor = read('components/FlowEditor.vue')
  assert.doesNotMatch(editor, /is-valid-connection|isValidConnection/)
  assert.match(editor, /:connection-radius="0"/)
  assert.match(editor, /:nodes-connectable="!held && !gitManaged"/)
  assert.match(editor, /:edges-updatable="nodesConnectable && !held && !gitManaged && !observerOnly"/)
  assert.match(editor, /useFlowLink\(flowStore, canvasEl, \{ begin: \(\) => history\.flush\(\), link: linkNodes, step: openMenuOnThread \}\)/)
  const made = editor.slice(editor.indexOf('function linkNodes('), editor.indexOf('/** The handle that has just taken an edge'))
  assert.match(made, /if \(deniedToGit\(\)\) return/)
  assert.doesNotMatch(made, /history\.flush/) // removed and added in one go
  // the ring opened in any other way knows nothing of a thread
  for (const f of ['function openQuickMenu(', 'function openQuickMenuBeside(']) assert.match(editor.slice(editor.indexOf(f), editor.indexOf(f) + 1300), /threadDrop = null/)
})

test('with a thread taken by a click the zoom, the map and the strip of a run are pressed as ever; the other buttons give it up', () => {
  const hand = read('composables/useFlowLink.ts')
  const looks = hand.match(/const LOOKS = '(.*)'/)[1]
  for (const s of ['controls-zoomin', 'controls-zoomout', 'controls-fitview', 'minimap', '[data-camera]']) assert.ok(looks.includes(s), s)
  const choose = hand.slice(hand.indexOf('const choose ='), hand.indexOf('flow.onClickConnectStart'))
  // both before the click is taken from who it was for
  assert.ok(choose.indexOf('LOOKS)) return') > 0 && choose.indexOf('LOOKS)) return') < choose.indexOf('stopPropagation'))
  assert.ok(choose.indexOf(".vue-flow__panel, .canvas-keys')) return back()") < choose.indexOf('stopPropagation'))
})

test('the words are there in the five languages, for every refusal and every input', () => {
  const keys = (l) => [...read(`i18n/locales/${l}.canvas.ts`).split('flowLink: {')[1].matchAll(/^\s*(\w+): /gm)].map((m) => m[1]).join()
  for (const l of ['en', 'fr', 'de', 'es']) assert.equal(keys(l), keys('it'), l)
  const it = read('i18n/locales/it.canvas.ts')
  for (const why of ['cycle', 'noInput', 'noOutput', 'noSequence', 'loopIn', 'loopOut', 'already']) assert.match(it, new RegExp(`\\b${why}: `))
})

test('the list of the links opens beside its node, never over it, and whole on the canvas', () => {
  const pane = { width: 818, height: 490 }, size = { width: 300, height: 280 }
  const at = (x, y, width = 127, height = 70) => ({ node: { x, y, width, height }, place: placeBeside({ x, y, width, height }, pane, size) })
  assert.deepEqual(at(100, 150).place, { x: 243, y: 150 }, 'after it')
  assert.deepEqual(at(640, 150).place, { x: 324, y: 150 }, 'no room after it: before')
  assert.deepEqual(at(100, 400).place, { x: 243, y: 202 }, 'low: it goes up as much as it needs')
  // a loop as wide as the canvas: under it, or over it
  assert.equal(at(40, 20, 740, 120).place.y, 156)
  assert.equal(at(40, 330, 740, 120).place.y, 34)
  for (let x = -60; x <= 780; x += 20) for (let y = -30; y <= 460; y += 30) {
    const { node: n, place: p } = at(x, y)
    assert.ok(p.x >= 8 && p.y >= 8 && p.x + size.width <= pane.width - 8 && p.y + size.height <= pane.height - 8, `out of the canvas ${x},${y}`)
    assert.ok(p.x >= n.x + n.width || p.x + size.width <= n.x || p.y >= n.y + n.height || p.y + size.height <= n.y, `over its node ${x},${y}`)
  }
  // the size it is reckoned with is the most its style lets it have
  const picker = read('components/ui/LinkPicker.vue')
  assert.match(picker, /const SIZE = \{ width: 300, height: 280 \}/)
  assert.match(picker, /\.link-picker \{\n[^}]*width: 300px; max-height: 280px;/)
  assert.ok(picker.indexOf('  look() // the view may move') < picker.indexOf('placeBeside({'), 'placed where the node is once the view has moved')
})
