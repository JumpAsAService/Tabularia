// Which node of the canvas a failed run stopped at (composables/failedStep.ts): only when the
// engine's words point at one node and no other. And the keys of a form's rows (rowKeys.ts).
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const { failedStep, failedNodeId } = await import('../composables/failedStep.ts')
const { resolveChain } = await import('../composables/useFlowModel.ts')
const { rowKey } = await import('../composables/rowKeys.ts')
const { reactive } = await import('vue')

const said = (n, kind) => `Error in step ${n} of the chain ('${kind}'): column "x" not found`
const src = (id, data = {}) => ({ id, type: 'source', position: { x: 0, y: 0 }, data: { bucket: 'b', parquetKey: `${id}.parquet`, sample: { mode: 'none' }, ...data } })
const op = (id, opType, more = {}) => ({ id, type: 'operation', position: { x: 0, y: 0 }, data: { opType, params: {} }, ...more })
const out = (id) => ({ id, type: 'output', position: { x: 0, y: 0 }, data: {} })
const link = (source, target, targetHandle = 'left') => ({ id: `${source}-${target}`, source, target, sourceHandle: 'out', targetHandle })

test('the message names a place and a kind, or nothing', () => {
  assert.deepEqual(failedStep(said(3, 'filter')), { place: 2, kind: 'filter' })
  assert.equal(failedStep('The worker ran out of memory'), null)
  assert.equal(failedStep(null), null)
})

test('the node in that place of the chain, and none when its kind is another', () => {
  const nodes = [src('s'), op('f', 'filter'), op('g', 'group_by'), op('r', 'sort'), out('o')]
  const edges = [link('s', 'f'), link('f', 'g'), link('g', 'r'), link('r', 'o')]
  assert.equal(failedNodeId(nodes, edges, ['o'], said(2, 'group_by')), 'g')
  assert.equal(failedNodeId(nodes, edges, ['o'], said(2, 'filter')), null)
  assert.equal(failedNodeId(nodes, edges, ['o'], 'something else'), null)
  // a flow without an Output ends at its last step
  assert.equal(failedNodeId(nodes.slice(0, 4), edges.slice(0, 3), ['r'], said(3, 'sort')), 'r')
})

test('the filters and the sample of the source come first, as in the chain that is sent', () => {
  const s = src('s', { filters: [{ id: '1', column: 'a', operator: 'eq', value: 1 }], sample: { mode: 'first', rows: 100 } })
  const nodes = [s, op('f', 'filter'), op('g', 'group_by'), out('o')]
  const edges = [link('s', 'f'), link('f', 'g'), link('g', 'o')]
  const sent = resolveChain(nodes, edges, 'o').operations
  assert.equal(sent.length, 4)
  assert.equal(failedNodeId(nodes, edges, ['o'], said(sent.findIndex((x) => x.type === 'group_by') + 1, 'group_by')), 'g')
  assert.equal(failedNodeId(nodes, edges, ['o'], said(1, 'filter')), null) // the source's own filter is no step
})

test('a branch of a join counts from its own start: one answer is told, two are not', () => {
  const nodes = [src('a'), src('b'), op('fa', 'filter'), op('cb', 'cast'), op('fb', 'filter'), op('j', 'join'), out('o')]
  const edges = [link('a', 'fa'), link('fa', 'j'), link('b', 'cb'), link('cb', 'fb'), link('fb', 'j', 'right'), link('j', 'o')]
  assert.equal(failedNodeId(nodes, edges, ['o'], said(1, 'cast')), 'cb')
  assert.equal(failedNodeId(nodes, edges, ['o'], said(2, 'filter')), 'fb')
  assert.equal(failedNodeId(nodes, edges, ['o'], said(2, 'join')), 'j')
  const twins = nodes.map((n) => (n.id === 'cb' ? op('cb', 'filter') : n))
  assert.equal(failedNodeId(twins, edges, ['o'], said(1, 'filter')), null)
})

test('what does not lead to that Output is not looked at; a loop’s body is', () => {
  const nodes = [src('a'), op('f1', 'filter'), op('f2', 'filter'), out('o1'), out('o2'), { id: 'loop', type: 'foreach', position: { x: 0, y: 0 }, data: { opType: 'foreach', params: {} } }, op('in', 'compute', { parentNode: 'loop' })]
  const edges = [link('a', 'f1'), link('f1', 'o1'), link('a', 'f2'), link('f2', 'loop'), link('loop', 'o2')]
  assert.equal(failedNodeId(nodes, edges, ['o1'], said(1, 'filter')), 'f1')
  assert.equal(failedNodeId(nodes, edges, ['o1', 'o2'], said(1, 'filter')), null)
  assert.equal(failedNodeId(nodes, edges, ['o2'], said(1, 'compute')), 'in')
  assert.equal(failedNodeId(nodes, edges, ['o2'], said(2, 'foreach')), 'loop')
})

test('after a Script the chain starts again from what it wrote', () => {
  const nodes = [src('a'), op('f', 'filter'), { id: 'py', type: 'script', position: { x: 0, y: 0 }, data: {} }, op('g', 'group_by'), out('o')]
  const edges = [link('a', 'f'), link('f', 'py'), link('py', 'g'), link('g', 'o')]
  assert.equal(failedNodeId(nodes, edges, ['o'], said(1, 'group_by')), 'g')
})

test('a row keeps its key wherever it goes, seen through Vue or not', () => {
  const rows = reactive([{ column: 'a' }, { column: 'b' }, { column: 'c' }])
  const before = rows.map(rowKey)
  assert.equal(new Set(before).size, 3)
  rows[1].column = 'other'
  const [moved] = rows.splice(1, 1)
  rows.push(moved)
  assert.deepEqual(rows.map(rowKey), [before[0], before[2], before[1]])
})
