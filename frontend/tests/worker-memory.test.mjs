// The memory of the workers' pods in Administration → Workers.
import test from 'node:test'
import assert from 'node:assert/strict'
import { boundsInGib, gibToBytes, memoryAdjusting, memoryTogether } from '../composables/workerMemory.ts'

const GIB = 1024 ** 3

const group = (kind, more = {}) => ({
  kind, workers: [], memory: { value: null, chart: 4 * GIB, floor: GIB, ceiling: 16 * GIB, resizable: true },
  scaling: { mode: 'kubernetes', autoscaler: null, replicas: 1, saved: false }, ...more,
})
const maintenance = { kind: 'maintenance', workers: [{ memory_limit: GIB / 2 }], memory: null, scaling: { replicas: 1, autoscaler: null, saved: false } }

test('a memory is typed with a dot or a comma', () => {
  assert.equal(gibToBytes('6'), 6 * GIB)
  assert.equal(gibToBytes(' 1,5 '), 1.5 * GIB)
  assert.equal(gibToBytes('1.5'), 1.5 * GIB)
  for (const s of ['', '0', '-1', '1,5,2', '1.', '8 GiB', '1e3']) assert.equal(gibToBytes(s), null, s)
})

test('the bounds shown are accepted when typed', () => {
  const floor = 1300 * 1024 ** 2
  const ceiling = 7000 * 1024 ** 2
  const shown = boundsInGib(floor, ceiling)
  assert.ok(gibToBytes(String(shown.floor)) >= floor)
  assert.ok(gibToBytes(String(shown.ceiling)) <= ceiling)
})

test('all the workers together, with what is typed', () => {
  const groups = [group('run'), group('documents'), maintenance]
  assert.deepEqual(memoryTogether(groups), { total: 8.5 * GIB, ours: false })
  assert.deepEqual(memoryTogether(groups, { run: { pods: 3 } }), { total: 16.5 * GIB, ours: true })
  assert.deepEqual(memoryTogether(groups, { run: { pods: 2, bytes: 6 * GIB } }), { total: 16.5 * GIB, ours: true })
})

test('an autoscaler counts for its maximum, the panel for its own memory', () => {
  const run = group('run', { scaling: { autoscaler: 'hpa', replicas: 1, max: 3, saved: false } })
  assert.equal(memoryTogether([run]).total, 12 * GIB)
  run.memory.value = 2 * GIB
  assert.deepEqual(memoryTogether([run]), { total: 6 * GIB, ours: true })
})

test('a kind without a limit has no sum', () => {
  const run = group('run')
  run.memory.chart = null
  assert.equal(memoryTogether([run, group('documents')]), null)
})

test('a worker that has not its memory yet is adjusting', () => {
  const g = group('run', { workers: [{ memory_limit: 4 * GIB }, { memory_limit: null }] })
  assert.equal(memoryAdjusting(g), false)
  g.memory.value = 6 * GIB
  assert.equal(memoryAdjusting(g), true)
  g.memory.resizable = false
  assert.equal(memoryAdjusting(g), false)
})
