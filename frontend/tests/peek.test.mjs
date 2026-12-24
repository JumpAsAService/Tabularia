// The quick look's calculations (composables/peek.ts).
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { clampPeek, flowSketch, isPeekKey, isPeekStepKey, peekStep, runBars, PEEK_MAX, PEEK_MIN } from '../composables/peek.ts'

test('the width stays between its bounds and leaves the list in sight', () => {
  assert.equal(clampPeek(560, 1600), 560)
  assert.equal(clampPeek(100, 1600), PEEK_MIN)
  assert.equal(clampPeek(2000, 1600), PEEK_MAX)
  assert.equal(clampPeek(700, 960), 600)
  assert.equal(clampPeek(NaN, 1600), 560)
})

test('only the bare space bar asks for a look', () => {
  assert.equal(isPeekKey({ key: ' ' }), true)
  assert.equal(isPeekKey({ key: ' ', ctrlKey: true }), false)
  assert.equal(isPeekKey({ key: ' ', shiftKey: true }), false)
  assert.equal(isPeekKey({ key: 'Enter' }), false)
})

test('a sketch places what a container holds inside it, and leaves notes out', () => {
  const sketch = flowSketch(JSON.stringify({
    nodes: [
      { id: 'a', type: 'source', position: { x: 100, y: 100 }, data: {} },
      { id: 'box', type: 'foreach', position: { x: 400, y: 100 }, style: { width: '500px', height: '300px' } },
      { id: 'in', type: 'operation', parentNode: 'box', position: { x: 20, y: 40 }, data: { opType: 'filter' } },
      { id: 'note', type: 'comment', position: { x: -500, y: 0 } },
    ],
    edges: [{ id: 'e', source: 'a', target: 'box' }, { id: 'gone', source: 'a', target: 'nowhere' }],
  }))
  assert.equal(sketch.steps, 3)
  const by = Object.fromEntries(sketch.nodes.map((n) => [n.id, n]))
  assert.deepEqual([by.a.x, by.a.y], [0, 0])
  assert.deepEqual([by.in.x, by.in.y, by.in.label], [320, 40, 'filter'])
  assert.equal(sketch.nodes[0].id, 'box')
  assert.deepEqual([sketch.width, sketch.height], [800, 300])
  assert.equal(sketch.edges.length, 1)
  assert.ok(by.a.delay < by.box.delay)
  assert.equal(flowSketch('not json').steps, 0)
  assert.equal(flowSketch('{"nodes":[]}').steps, 0)
})

test('a long flow is all there within 240 ms', () => {
  const nodes = Array.from({ length: 40 }, (_, i) => ({ id: `n${i}`, type: 'operation', position: { x: i * 200, y: 0 } }))
  assert.equal(Math.max(...flowSketch(JSON.stringify({ nodes })).nodes.map((n) => n.delay)), 240)
})

test('the bars go from the oldest to the newest, as tall as they took', () => {
  const run = (id, status, seconds) => ({ id, status, created_at: '2026-01-01T00:00:00Z', started_at: '2026-01-01T00:00:00Z', finished_at: seconds == null ? null : `2026-01-01T00:00:${String(seconds).padStart(2, '0')}Z` })
  const bars = runBars([run(3, 'STARTED', null), run(2, 'FAILURE', 10), run(1, 'SUCCESS', 40)])
  assert.deepEqual(bars.map((b) => [b.id, b.tone]), [[1, 'ok'], [2, 'bad'], [3, 'wip']])
  assert.equal(bars[0].height, 1)
  assert.equal(bars[2].height, 0.25)
})

test('the arrows stop at the ends', () => {
  assert.equal(peekStep(['a', 'b'], 'a', 1), 'b')
  assert.equal(peekStep(['a', 'b'], 'b', 1), 'b')
  assert.equal(peekStep(['a', 'b'], 'a', -1), 'a')
  assert.equal(peekStep(['a', 'b'], 'x', 1), 'a')
  assert.equal(peekStep([], null, 1), null)
})

test('a definition with no positions is drawn in columns, after its sources', () => {
  const sketch = flowSketch(JSON.stringify({
    nodes: [{ id: 'o', type: 'output' }, { id: 's', type: 'source' }, { id: 'f', type: 'operation' }, { id: 'p', type: 'output' }],
    edges: [{ source: 's', target: 'f' }, { source: 'f', target: 'o' }, { source: 'f', target: 'p' }],
  }))
  const by = Object.fromEntries(sketch.nodes.map((n) => [n.id, [n.x, n.y]]))
  assert.deepEqual(by, { s: [0, 0], f: [260, 0], o: [520, 0], p: [520, 110] })
  assert.equal(flowSketch(JSON.stringify({ nodes: [{ id: 'a' }, { id: 'b' }], edges: [{ source: 'a', target: 'b' }, { source: 'b', target: 'a' }] })).steps, 2)
})

test('Shift+Space steps into the panel; the space bar alone does not', () => {
  assert.ok(isPeekStepKey({ key: ' ', shiftKey: true }))
  assert.ok(!isPeekStepKey({ key: ' ' }))
  assert.ok(!isPeekStepKey({ key: ' ', shiftKey: true, ctrlKey: true }))
})

test('no rule of the sheet asks the whole document with :has(): the pages of paper say so', async () => {
  const { readFileSync } = await import('node:fs')
  const read = (p) => readFileSync(new URL(`../${p}`, import.meta.url), 'utf8')
  // the panel puts nodes in and takes them out at every arrow: with :has() on the root each one
  // had the style of every row worked out again
  assert.doesNotMatch(read('assets/main.css'), /:root:not\(:has\(/)
  for (const page of ['report', 'report-design', 'dashboard', 'dashboard-design']) {
    assert.match(read(`pages/${page}.vue`), /useHead\(\{ htmlAttrs: \{ 'data-paper': '' \} \}\)/, page)
  }
})
