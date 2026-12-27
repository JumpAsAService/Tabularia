// From a count to its place on the lineage map, and from old data to the flow it began at
// (composables/lineageFocus.ts, lineageEvidence.ts).
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const { ref, computed, effectScope, nextTick } = await import('vue')
const { lineageHealth, lineageFocusOf, lineageCause, lineageHops } = await import('../composables/lineageFocus.ts')
const { useLineageEvidence, LINEAGE_REST_MS } = await import('../composables/lineageEvidence.ts')

const ds = (id, hour, meta = {}) => ({ id, type: 'datasource', label: id, meta: { refreshed_at: `2026-12-27T${String(hour).padStart(2, '0')}:00:00Z`, ...meta } })
const flow = (id, hour, meta = {}) => ({ id, type: 'flow', label: id, meta: { last_run_at: `2026-12-27T${String(hour).padStart(2, '0')}:00:00Z`, last_run_status: 'SUCCESS', ...meta } })
const SOURCE = { stale: true, stale_reason: 'source' }
const UP = { stale: true, stale_reason: 'upstream' }
const edge = (source, target, kind = 'read') => ({ source, target, kind })

// a (new), b (as it was) → f1 → c → f2 → d ; e → f2
const chain = {
  nodes: [ds('a', 9), ds('b', 1), flow('f1', 5, SOURCE), ds('c', 5, UP), ds('e', 2), flow('f2', 6, UP), ds('d', 6, UP), ds('far', 1)],
  edges: [edge('a', 'f1'), edge('b', 'f1'), edge('f1', 'c', 'publish'), edge('c', 'f2'), edge('e', 'f2'), edge('f2', 'd', 'publish'), edge('far', 'f2', 'refresh')],
}

test('old data is followed up to the flow it began at, and to what changed under it', () => {
  const c = lineageCause(chain, 'd')
  assert.deepEqual(c.flows.map((f) => [f.flow.id, f.sources.map((s) => s.id), f.sure]), [['f1', ['a'], true]])
  assert.deepEqual([...c.nodes].sort(), ['a', 'c', 'd', 'f1', 'f2'])
  assert.deepEqual([...c.edges].sort(), ['a>f1:read', 'c>f2:read', 'f1>c:publish', 'f2>d:publish'])
  assert.equal(lineageCause(chain, 'a'), null) // it is not stale
})

test('the flow itself is its own cause', () => {
  assert.deepEqual(lineageCause(chain, 'f1').flows.map((f) => f.flow.id), ['f1'])
})

test('nobody is accused when the last run did not go well: everything it reads is listed, the newest first', () => {
  const g = { ...chain, nodes: chain.nodes.map((n) => (n.id === 'f1' ? flow('f1', 5, { ...SOURCE, last_run_status: 'FAILURE' }) : n)) }
  const [f] = lineageCause(g, 'd').flows
  assert.equal(f.sure, false)
  assert.deepEqual(f.sources.map((s) => s.id), ['a', 'b'])
})

test('more than one cause: in the order to run them again; a circle ends', () => {
  const g = {
    nodes: [ds('x', 9), flow('second', 5, SOURCE), ds('a', 9), flow('first', 4, SOURCE), ds('m', 4, UP), ds('out', 5, UP)],
    edges: [edge('x', 'second'), edge('a', 'first'), edge('first', 'm', 'publish'), edge('m', 'second'), edge('second', 'out', 'publish'), edge('out', 'first')],
  }
  assert.deepEqual(new Set(lineageCause(g, 'out').flows.map((f) => f.flow.id)), new Set(['first', 'second']))
  const line = { ...g, edges: g.edges.slice(0, -1) }
  assert.deepEqual(lineageCause(line, 'out').flows.map((f) => f.flow.id), ['first', 'second'])
})

test('what is stale but says no cause has none', () => {
  assert.equal(lineageCause({ nodes: [ds('a', 1, UP)], edges: [] }, 'a'), null)
})

test('a failed run with old data is in both counts', () => {
  const h = lineageHealth([flow('f', 1, { ...UP, last_run_status: 'FAILURE' }), flow('g', 1, { never_run: true }), { id: 'r', type: 'flow', label: 'r', restricted: true }])
  assert.deepEqual(h, { failed: ['f'], stale: ['f'], neverRun: ['g'], restricted: ['r'] })
})

test('in focus: only what is drawn, with its own edges', () => {
  const drawn = { nodes: chain.nodes.filter((n) => n.id !== 'f1'), edges: chain.edges.filter((e) => e.source !== 'f1' && e.target !== 'f1') }
  const cause = lineageCause(chain, 'd')
  const f = lineageFocusOf({ kind: 'cause', of: 'd' }, drawn, null, cause, null)
  assert.deepEqual([[...f.nodes].sort(), f.ring.size, f.lit, f.tone], [['a', 'c', 'd', 'f2'], 0, true, 'warning'])
  // a name the filter hides lights nothing
  assert.equal(lineageFocusOf({ kind: 'way', of: 'f1' }, drawn, 'c', null, null), null)
  const way = lineageFocusOf({ kind: 'way', of: 'f1' }, chain, 'c', null, null)
  assert.deepEqual([[...way.nodes], [...way.edges]], [['f1', 'c'], ['f1>c:publish']])
  const kind = lineageFocusOf({ kind: 'edges', of: 'refresh' }, chain, null, null, null)
  assert.deepEqual([[...kind.nodes], [...kind.edges], kind.ring.size], [['far', 'f2'], ['far>f2:refresh'], 0])
  assert.equal(lineageFocusOf({ kind: 'edges', of: 'write' }, chain, null, null, null), null)
})

test('hops, whichever way the edges go', () => {
  assert.equal(lineageHops(chain, 'f1', 'd'), 3)
  assert.equal(lineageHops(chain, 'd', 'a'), 4)
  assert.equal(lineageHops({ nodes: chain.nodes, edges: [] }, 'a', 'd'), null)
})

/** The page's state over a camera that says what it was asked. */
function page(graph = chain) {
  const asked = []
  let arrive
  const camera = {
    goTo: (ids, o) => { asked.push(['go', ids, o?.ms ?? 0]); return new Promise((done) => { arrive = done }) },
    light: (travel) => asked.push(['light', travel]),
    inOrder: (ids) => [...ids].sort(), settled: async () => true,
  }
  const shown = ref({ graph, key: 'all' }), full = ref(graph), center = ref(null), selected = ref(null)
  const scope = effectScope()
  const e = scope.run(() => useLineageEvidence({ shown: computed(() => shown.value), full, center, selected, camera: ref(camera), follow: (n) => { selected.value = n } }))
  return { e, asked, shown, full, center, selected, arrive: (there) => arrive(there), stop: () => scope.stop(), choose: (id) => { selected.value = graph.nodes.find((n) => n.id === id) ?? null } }
}
const rested = () => new Promise((done) => setTimeout(done, LINEAGE_REST_MS + 20))
const mouse = { pointerType: 'mouse' }

test('one order: what the pointer rests on, then what is pressed; a finger does not rest', async () => {
  const p = page()
  p.e.press({ kind: 'health', of: 'stale' })
  p.e.point({ kind: 'edges', of: 'refresh' }, mouse)
  assert.equal(p.e.focus.value.key, 'health:stale') // it has only passed over
  await rested()
  assert.equal(p.e.focus.value.key, 'edges:refresh')
  p.e.point(null, mouse)
  await rested()
  assert.equal(p.e.focus.value.key, 'health:stale')
  p.e.point({ kind: 'edges', of: 'refresh' }, { pointerType: 'touch' })
  await rested()
  assert.equal(p.e.focus.value.key, 'health:stale')
  p.e.press({ kind: 'health', of: 'stale' }) // again: let go
  assert.equal(p.e.focus.value, null)
  p.stop()
})

test('the light starts once the camera is there, and not at all for what was let go', async () => {
  const p = page()
  p.choose('d')
  const going = p.e.press({ kind: 'cause', of: 'd' })
  assert.deepEqual(p.asked.map((a) => a[0]), ['go'])
  p.arrive(true)
  await going
  assert.deepEqual(p.asked.at(-1), ['light', true])
  p.e.release()
  const again = p.e.press({ kind: 'cause', of: 'd' })
  p.choose('f2') // another object: the question is gone
  p.arrive(false)
  await again
  assert.equal(p.asked.filter((a) => a[0] === 'light').length, 1)
  assert.equal(p.e.pressed.value, null)
  p.stop()
})

test('the arrows go round, and the open panel goes along', () => {
  const p = page()
  p.e.press({ kind: 'health', of: 'stale' })
  assert.deepEqual(p.e.place.value, { at: 0, of: 4 })
  assert.equal(p.e.step(1).id, 'c')
  assert.equal(p.selected.value, null) // no panel: only the camera
  assert.deepEqual(p.asked.at(-1), ['go', ['c'], 260])
  p.choose('d') // one of them, chosen on the map
  assert.deepEqual(p.e.place.value, { at: 2, of: 4 })
  assert.equal(p.e.step(-1).id, 'c')
  assert.equal(p.selected.value.id, 'c')
  assert.equal(p.e.step(-1).id, 'f2')
  p.choose('a') // not one of them: another question
  assert.equal(p.e.pressed.value, null)
  p.stop()
})

test('another centre, or a reading with none of them left, lets the pressed count go', async () => {
  const p = page()
  p.e.press({ kind: 'health', of: 'stale' })
  p.center.value = 'flow:1'
  assert.equal(p.e.pressed.value, null)
  p.e.press({ kind: 'health', of: 'stale' })
  p.shown.value = { graph: { nodes: [ds('a', 1)], edges: [] }, key: 'all' }
  await nextTick()
  assert.equal(p.e.pressed.value, null)
  p.stop()
})

test('past the limit nothing is said to be the cause', () => {
  const p = page({ nodes: [...chain.nodes, ...Array.from({ length: 1600 }, (_, i) => ds(`n${i}`, 1))], edges: chain.edges })
  p.choose('d')
  assert.equal(p.e.tooBig.value, true)
  assert.equal(p.e.cause.value, null)
  p.stop()
})

test('the map: one function writes every mark, and only opacity moves', () => {
  const map = readFileSync(new URL('../components/LineageMap.vue', import.meta.url), 'utf8')
  assert.equal(map.match(/ ln-off'/g).length, 2) // both in mark()
  assert.match(map, /opacity: 0; transition: opacity 120ms ease-out;/)
  assert.match(map, /if \(!byHand\(\) \|\| document\.hidden \|\| nodes\.value\.length > VIRTUAL_PAST \* 4\) \{\n    setViewport\(aim\)/) // at once after a key, or with reduced motion
})
