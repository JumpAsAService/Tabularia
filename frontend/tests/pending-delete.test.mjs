import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { createDeleteQueue } from '../composables/deleteQueue.ts'
import { alwaysAsks } from '../composables/deleteRules.ts'

function harness() {
  const hidden = new Set(), said = [], refused = [], settled = []
  const q = createDeleteQueue({
    hide: (k) => hidden.add(k), show: (k) => hidden.delete(k), settled: (k) => settled.push(k),
    notice: (w) => said.push(w.map((d) => d.key)), refused: (d, e) => refused.push([d.key, e.message]),
  })
  const sent = []
  const item = (key, name = key, fail = false) => ({
    key, name, back: () => sent.push(['back', key]),
    send: (leaving) => { sent.push(['send', key, leaving]); return fail ? Promise.reject(new Error('in use')) : Promise.resolve() },
  })
  return { q, hidden, said, refused, settled, sent, item }
}

test('what is deleted leaves at once and nothing is sent until the flush', async () => {
  const { q, hidden, sent, item, settled } = harness()
  q.add(item('flow-1'))
  q.add(item('flow-2'))
  q.add(item('flow-1')) // pressed twice
  assert.deepEqual([...hidden], ['flow-1', 'flow-2'])
  assert.deepEqual(sent, [])
  await q.flush()
  assert.deepEqual(sent, [['send', 'flow-1', false], ['send', 'flow-2', false]])
  assert.deepEqual(settled, ['flow-1', 'flow-2'])
  assert.equal(q.waiting().length, 0)
  assert.equal(hidden.size, 2) // still left out: an old answer may arrive
})

test('undo takes back the last one, which is never sent', async () => {
  const { q, hidden, sent, said, item } = harness()
  q.add(item('flow-1'))
  q.add(item('flow-2'))
  assert.equal(q.undo().key, 'flow-2')
  assert.deepEqual([...hidden], ['flow-1'])
  assert.deepEqual(said.at(-1), ['flow-1'])
  await q.flush(true)
  assert.deepEqual(sent, [['back', 'flow-2'], ['send', 'flow-1', true]])
  assert.equal(q.undo(), null)
})

test('a refusal brings the object back and says why', async () => {
  const { q, hidden, refused, sent, item } = harness()
  q.add(item('flow-3', 'c', true))
  await q.flush()
  assert.equal(hidden.size, 0)
  assert.deepEqual(refused, [['flow-3', 'in use']])
  assert.deepEqual(sent.at(-1), ['back', 'flow-3'])
})

test('a name about to be taken again is deleted now; another person drops the rest', async () => {
  const { q, hidden, sent, item } = harness()
  q.add(item('flow-1', 'Sales'))
  q.add(item('flow-2', 'Costs'))
  await q.flush(false, (d) => d.name === 'Sales')
  assert.deepEqual(sent, [['send', 'flow-1', false]])
  q.drop()
  assert.equal(q.waiting().length, 0)
  assert.ok(!hidden.has('flow-2'))
})

test('the question stays where the app cannot be sure', () => {
  for (const kind of ['folder', 'connection', 'datasource']) assert.equal(alwaysAsks({ kind, raw: {} }), true, kind)
  assert.equal(alwaysAsks({ kind: 'flow', raw: {} }), false)
  assert.equal(alwaysAsks({ kind: 'flow', raw: { run_schedule: '0 6 * * *' } }), true)
  assert.equal(alwaysAsks({ kind: 'dataapi', raw: { state: 'published' } }), true)
  assert.equal(alwaysAsks({ kind: 'stream', raw: { state: 'draft' } }), false)
  assert.equal(alwaysAsks({ kind: 'semantic', raw: { published_version: 2 } }), true)
  assert.equal(alwaysAsks({ kind: 'bayes', raw: { uses: 1 } }), true)
})

test('the wiring: hidden rows, the hidden tab, the sign-out', () => {
  const read = (p) => readFileSync(new URL(`../${p}`, import.meta.url), 'utf8')
  const pending = read('composables/pendingDelete.ts')
  assert.match(pending, /visibilityState === 'hidden'\) queue\.flush\(true\)/)
  assert.match(pending, /keepalive: leaving/)
  assert.match(read('components/ProjectBrowser.vue'), /out\.filter\(\(r\) => !isDeleting\(/)
  assert.match(read('composables/useAuth.ts'), /await flushPendingDeletes\(\)[\s\S]*auth\/logout/)
})
