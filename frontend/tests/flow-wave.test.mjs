// What goes along a flow one step at a time (composables/flowWave.ts): the order of a run's wave
// and of a flow the assistant builds, the path of what is chosen in the lineage, and the places
// that say when none of it plays. The circle a new theme opens in is at the end.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { readFileSync } from 'node:fs'

register('./alias-hooks.mjs', import.meta.url)
const { runWave, spreadFrom, stepMs } = await import('../composables/flowWave.ts')
const read = (path) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8')

const edges = (...pairs) => pairs.map((p) => { const [source, target] = p.split('>'); return { id: p, source, target } })
const nodesOf = (w) => Object.fromEntries([...w.nodes].sort())
const edgesOf = (w) => Object.fromEntries([...w.edges].map(([id, e]) => [id, e.back ? -e.at - 1 : e.at]))

test('a run’s wave: a node is reached once all that enters it has arrived', () => {
  const w = runWave(edges('a>b', 'b>join', 'c>join', 'join>out'))
  assert.deepEqual(nodesOf(w), { a: 0, b: 1, c: 0, join: 2, out: 3 })
  assert.equal(w.last, 3)
  // the short branch leaves late, and arrives at the join with the long one
  assert.deepEqual(edgesOf(w), { 'a>b': 0, 'b>join': 1, 'c>join': 1, 'join>out': 2 })
})

test('a run’s wave: the order the edges are written in changes nothing, two edges between the same nodes go together', () => {
  const w = runWave(edges('join>out', 'c>join', 'b>join', 'a>b'))
  assert.deepEqual(nodesOf(w), { a: 0, b: 1, c: 0, join: 2, out: 3 })
  const twice = runWave([{ id: '1', source: 'a', target: 'j' }, { id: '2', source: 'a', target: 'j' }])
  assert.deepEqual(nodesOf(twice), { a: 0, j: 1 })
})

test('a run’s wave: a circle ends too, and comes last', () => {
  const w = runWave(edges('a>b', 'b>c', 'c>b'))
  assert.equal(w.nodes.get('a'), 0)
  assert.equal(w.nodes.get('b'), w.last)
  assert.equal(w.nodes.get('c'), w.last)
  assert.equal(w.edges.size, 3)
  assert.deepEqual(runWave([]), { nodes: new Map(), edges: new Map(), last: 0 })
})

test('the lineage’s path goes up and down from the chosen node, never sideways', () => {
  const w = spreadFrom(edges('src>flow', 'flow>data', 'src>other', 'other>data2', 'data>dash', 'lone>dash'), 'flow')
  // not «other», a sister that reads the same source, nor «lone», another parent of the dashboard
  assert.deepEqual(nodesOf(w), { dash: 2, data: 1, flow: 0, src: 1 })
  // the way up runs from the edge's target to its source
  assert.deepEqual([...w.edges], [['flow>data', { at: 0, back: false }], ['data>dash', { at: 1, back: false }], ['src>flow', { at: 0, back: true }]])
  assert.equal(w.last, 2)
})

test('the lineage’s path: a circle ends, and a node with nothing around it is its own path', () => {
  const w = spreadFrom(edges('a>b', 'b>a'), 'a')
  assert.deepEqual(nodesOf(w), { a: 0, b: 1 })
  assert.equal(w.edges.size, 2)
  assert.deepEqual(nodesOf(spreadFrom(edges('a>b'), 'z')), { z: 0 })
})

test('a long flow goes faster, not on for longer', () => {
  assert.equal(stepMs(1), 220) // alone (two nodes just joined), it is all there is to see
  assert.equal(stepMs(2), 130)
  assert.equal(stepMs(6), 130)
  assert.ok(stepMs(40) * 40 <= 780.001)
})

test('a node is built from the inside: the transform of Vue Flow’s own element is its place', () => {
  const build = read('composables/flowWave.ts').split('export function buildFlow')[1]
  assert.match(build, /const card = cardOf\(node\) \?\? node\?\.firstElementChild/)
  assert.doesNotMatch(build, /node\??\.animate/)
})

test('the wave plays only for who is looking and wants motion; the tick is there all the same', () => {
  const editor = read('components/FlowEditor.vue')
  const f = editor.slice(editor.indexOf('function waveAlong('), editor.indexOf('/** Follows a run to its end'))
  assert.match(f, /if \(!edges\.length \|\| !canvasEl\.value \|\| document\.hidden \|\| reducedMotion\(\)\) return null/)
  assert.match(f, /if \(!going\) return tick\(ids\)/)
  assert.match(f, /setTimeout\(\(\) => tick\(\[id\]\)/)
  assert.match(f, /onNodeDragStart\(\(\) => wave\?\.stop\(\)\)/) // a copy of an edge would stay where the edge was
  assert.match(editor, /if \(rest\.length && canvasEl\.value && !reducedMotion\(\)\)/)
  const lineage = read('components/LineageMap.vue') // the map of pages/lineage.vue
  assert.match(lineage, /litFor === id\) return\n  litFor = id/) // once for each choice, not again at every reading
  assert.match(lineage, /if \(root\.value && !window\.matchMedia\('\(prefers-reduced-motion: reduce\)'\)\.matches\)/)
  assert.match(lineage, /@node-drag-start="wave\?\.stop\(\)"/)
  assert.doesNotMatch(lineage, /animated:/) // DESIGN.md «Motion»: nothing moves for ever
})

test('the circle of a new theme opens for a press of the pointer alone, and the theme changes in any case', () => {
  const theme = read('composables/useTheme.ts')
  assert.match(theme, /const from = motionPress\(\)\n  if \(!from \|\| !doc\.startViewTransition\) return change\(\)/)
  assert.match(theme, /\.catch\(\(\) => \{\}\)/)
})
