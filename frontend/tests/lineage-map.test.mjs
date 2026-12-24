// The lineage as a map (composables/lineageGraph.ts): the graph the gateway used to cut, cut in
// the browser; the layout; the camera; what the zoom reads; the folders' lands.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import {
  lineageSubgraph, lineageImpact, lineageLayout, lineageFit, lineageViewAt, lineageLevel, lineageTerritories, lineageEdgeKey,
  LINEAGE_COL_W, LINEAGE_ROW_H, LINEAGE_NODE_W,
} from '../composables/lineageGraph.ts'

const node = (id, type = 'datasource', project_id = 1) => ({ id, type, label: id, project_id })
const edge = (source, target, kind = 'read') => ({ source, target, kind })
const graph = (ids, edges) => ({ nodes: ids.map((id) => node(id)), edges })
const ids = (g) => g.nodes.map((n) => n.id)

// conn → a → flow → b → report ; other → flow ; b → far
const full = graph(['conn', 'a', 'flow', 'b', 'other', 'sink', 'far', 'alone'], [
  edge('conn', 'a', 'ingest'), edge('a', 'flow'), edge('flow', 'b', 'publish'), edge('other', 'flow'), edge('flow', 'sink', 'write'), edge('b', 'far', 'refresh'),
])

test('downstream and upstream go one way only, up to the depth', () => {
  assert.deepEqual(ids(lineageSubgraph(full, 'a', 'downstream', 1)), ['a', 'flow'])
  assert.deepEqual(ids(lineageSubgraph(full, 'a', 'downstream', 2)), ['a', 'flow', 'b', 'sink'])
  assert.deepEqual(ids(lineageSubgraph(full, 'a', 'upstream', 8)), ['conn', 'a'])
})

test('both ways, as the gateway: a neighbour’s neighbour may be reached sideways', () => {
  // two hops from a: up to conn, down to flow, and from flow back to its other source
  const g = lineageSubgraph(full, 'a', 'both', 2)
  assert.deepEqual(ids(g), ['conn', 'a', 'flow', 'b', 'other', 'sink'])
  assert.equal(g.edges.length, 5)
  assert.equal(g.center, 'a')
})

test('an edge is kept once, two kinds between the same objects are two, a circle ends', () => {
  const g = graph(['x', 'y'], [edge('x', 'y'), edge('x', 'y', 'refresh'), edge('y', 'x', 'orchestrate')])
  const cut = lineageSubgraph(g, 'x', 'both', 8)
  assert.equal(cut.edges.length, 3)
  assert.equal(new Set(cut.edges.map(lineageEdgeKey)).size, 3)
})

test('no such object: null; an object with nothing around it is alone', () => {
  assert.equal(lineageSubgraph(full, 'nope', 'both', 3), null)
  assert.deepEqual(ids(lineageSubgraph(full, 'alone', 'both', 3)), ['alone'])
})

test('the impact counts what the data reaches, not what is only refreshed', () => {
  const impact = lineageImpact('a', full)
  assert.equal(impact.total, 3) // flow, b, sink — «far» hangs on a refresh
})

test('layout: left to right, a root beside what it feeds, the same graph always drawn the same', () => {
  const pos = lineageLayout(full)
  for (const e of full.edges) assert.ok(pos.get(e.source).x < pos.get(e.target).x, `${e.source} → ${e.target}`)
  assert.equal(pos.get('other').x, pos.get('a').x)
  assert.deepEqual([...lineageLayout(full)], [...pos])
})

test('layout: a circle does not send nodes off to the far right', () => {
  const g = graph(['a', 'b', 'c', 'd'], [edge('a', 'b'), edge('b', 'c'), edge('c', 'a'), edge('c', 'd')])
  const xs = [...lineageLayout(g).values()].map((p) => p.x)
  assert.ok(Math.max(...xs) <= 3 * LINEAGE_COL_W)
})

test('layout: the barycentre passes undo a crossing, and no two nodes overlap', () => {
  const g = graph(['a', 'b', 'x', 'y'], [edge('a', 'y'), edge('b', 'x')])
  const pos = lineageLayout(g)
  assert.equal(pos.get('a').y < pos.get('b').y, pos.get('y').y < pos.get('x').y)
  assert.ok(Math.abs(pos.get('x').y - pos.get('y').y) >= LINEAGE_ROW_H)
})

test('the camera fits the graph, within its zoom limits, and travels without swerving', () => {
  const points = [{ x: 0, y: 0 }, { x: 2000, y: 0 }]
  const v = lineageFit(points, 1000, 600)
  assert.ok(v.zoom < 1 && v.zoom >= 0.2)
  assert.ok(Math.abs((0 * v.zoom + v.x) - (1000 - ((2000 + LINEAGE_NODE_W) * v.zoom + v.x))) < 1e-6)
  assert.equal(lineageFit([{ x: 0, y: 0 }], 1000, 600).zoom, 1.2)
  const from = { x: 0, y: 0, zoom: 1 }
  const to = { x: 100, y: 50, zoom: 0.25 }
  assert.deepEqual(lineageViewAt(from, to, 1, 800, 600), to)
  assert.ok(Math.abs(lineageViewAt(from, to, 0.5, 800, 600).zoom - 0.5) < 1e-9)
  assert.ok(Math.abs(lineageViewAt(from, to, 0, 800, 600).x) < 1e-9)
})

test('the zoom has three levels, with some play at the thresholds', () => {
  assert.equal(lineageLevel(0.3, 'mid'), 'far')
  assert.equal(lineageLevel(0.47, 'far'), 'far')
  assert.equal(lineageLevel(0.47, 'mid'), 'mid')
  assert.equal(lineageLevel(0.51, 'far'), 'mid')
  assert.equal(lineageLevel(1.07, 'near'), 'near')
  assert.equal(lineageLevel(1.07, 'mid'), 'mid')
  assert.equal(lineageLevel(1.2, 'mid'), 'near')
})

test('a folder’s land: three of its nodes together, and nobody else’s inside', () => {
  const at = (col, row) => ({ x: col * LINEAGE_COL_W, y: row * LINEAGE_ROW_H })
  const nodes = [node('a'), node('b'), node('c'), node('z', 'flow', 2)]
  const together = new Map([['a', at(0, 0)], ['b', at(0, 1)], ['c', at(1, 0)], ['z', at(4, 0)]])
  assert.deepEqual(lineageTerritories(nodes, together).map((l) => [l.folder, l.count]), [[1, 3]])
  // the other folder's node in the middle of the box: no land
  assert.equal(lineageTerritories(nodes, new Map([...together, ['z', at(1, 1)]])).length, 0)
  // two are not a land, and scattered ones make none
  assert.equal(lineageTerritories(nodes, new Map([['a', at(0, 0)], ['b', at(3, 0)], ['c', at(6, 0)], ['z', at(9, 0)]])).length, 0)
})

test('the page cuts the whole graph itself and asks the gateway only past the limit', () => {
  const page = readFileSync(new URL('../composables/lineageReading.ts', import.meta.url), 'utf8')
  assert.match(page, /lineageSubgraph\(g, o\.center\.value, o\.direction\.value, o\.depth\.value\)/)
  assert.match(page, /full\.value\?\.nodes\.length \?\? 0\) > LINEAGE_LOCAL_MAX/)
  const map = readFileSync(new URL('../components/LineageMap.vue', import.meta.url), 'utf8')
  assert.match(map, /const motion = byHand\(\) && !document\.hidden/) // no journey after a key, nor with reduced motion
})

test('a big graph glides by CSS and measures no label while it travels', () => {
  const map = readFileSync(new URL('../components/LineageMap.vue', import.meta.url), 'utf8')
  assert.match(map, /const many = motion && !first && moving\.length > LINEAGE_LIVE_MAX/)
  assert.match(map, /const show = !travelling\.value && level\.value !== 'far'/)
})

test('Backspace takes no node off the map', () => {
  const map = readFileSync(new URL('../components/LineageMap.vue', import.meta.url), 'utf8')
  assert.match(map, /:delete-key-code="null"/)
})
