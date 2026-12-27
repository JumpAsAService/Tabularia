import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { createDeleteQueue, lastTogether } from '../composables/deleteQueue.ts'
import { alwaysAsks, isUsed, mayBeUsed, nameTaken, opensObject, sharedOut } from '../composables/deleteRules.ts'

function harness() {
  const hidden = new Set(), said = [], refused = [], settled = []
  const q = createDeleteQueue({
    hide: (k) => hidden.add(k), show: (k) => hidden.delete(k), settled: (k) => settled.push(k),
    notice: (w) => said.push(w.map((d) => d.key)), refused: (d, e) => refused.push([d.key, e.message]),
  })
  const sent = []
  const item = (key, name = key, fail = false) => ({
    key, name, back: (refused) => sent.push(refused ? ['refused', key] : ['back', key]),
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
  assert.deepEqual(q.undo().map((d) => d.key), ['flow-2'])
  assert.deepEqual([...hidden], ['flow-1'])
  assert.deepEqual(said.at(-1), ['flow-1'])
  await q.flush(true)
  assert.deepEqual(sent, [['back', 'flow-2'], ['send', 'flow-1', true]])
  assert.deepEqual(q.undo(), [])
})

test('a refusal brings the object back and says why', async () => {
  const { q, hidden, refused, sent, item } = harness()
  q.add(item('flow-3', 'c', true))
  await q.flush()
  assert.equal(hidden.size, 0)
  assert.deepEqual(refused, [['flow-3', 'in use']])
  assert.deepEqual(sent.at(-1), ['refused', 'flow-3']) // told apart from «Undo»: the focus stays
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

test('a report or dashboard someone outside opens is not deleted without a question', () => {
  const says = (states, can_manage = true) => sharedOut({ can_manage, links: states.map((state) => ({ state })) })
  for (const state of ['active', 'waiting', 'locked']) assert.equal(says(['revoked', state]), 'shared', state)
  assert.equal(says([]), 'untracked')
  assert.equal(says(['revoked', 'expired']), 'untracked')
  assert.equal(says([], false), 'failed') // the links are not shown to who does not manage the folder
})

test('the wiring: hidden rows, the hidden tab, the sign-out', () => {
  const read = (p) => readFileSync(new URL(`../${p}`, import.meta.url), 'utf8')
  const pending = read('composables/pendingDelete.ts')
  assert.match(pending, /visibilityState === 'hidden'\) sendAll\(\)/)
  assert.match(pending, /function sendAll\(\) \{\n\s*turn\.rush\(\)\n\s*return queue\.flush\(true\)/)
  assert.match(pending, /keepalive: true/)
  assert.match(read('components/ProjectBrowser.vue'), /out\.filter\(\(r\) => !isDeleting\(/)
  assert.match(read('composables/useAuth.ts'), /await flushPendingDeletes\(\)[\s\S]*auth\/logout/)
})

test('all of them come back at once, the last deleted first; one opened elsewhere by itself', async () => {
  const { q, hidden, sent, item } = harness()
  q.add(item('flow-1'))
  q.add(item('flow-2'))
  q.add(item('flow-3'))
  assert.deepEqual(q.takeBack((d) => d.key === 'flow-2').map((d) => d.key), ['flow-2'])
  assert.deepEqual(q.takeBack().map((d) => d.key), ['flow-3', 'flow-1'])
  assert.equal(hidden.size, 0)
  await q.flush()
  assert.deepEqual(sent, [['back', 'flow-2'], ['back', 'flow-3'], ['back', 'flow-1']])
})

test('one already deleted by someone else stays gone, without an error', async () => {
  const hidden = new Set(), refused = [], done = []
  const q = createDeleteQueue({
    hide: (k) => hidden.add(k), show: (k) => hidden.delete(k), settled: () => {}, notice: () => {},
    refused: (d) => refused.push(d.key), gone: (e) => e.status === 404,
  })
  q.add({ key: 'flow-1', name: 'a', send: () => Promise.reject({ status: 404 }), done: () => done.push('flow-1') })
  await q.flush()
  assert.deepEqual([refused, done, [...hidden]], [[], ['flow-1'], ['flow-1']])
})

test('a write that takes a name, or lets the server pick one, sends the deletions first', () => {
  assert.equal(nameTaken('PATCH', '/flows/3', { name: ' Sales ' }), 'Sales')
  assert.equal(nameTaken('POST', '/projects/1/flows', { name: 'Sales', definition: '{}' }), 'Sales')
  assert.equal(nameTaken('POST', '/flows/3/duplicate'), true)
  assert.equal(nameTaken('POST', '/projects/1/flows/import', {}), true)
  assert.equal(nameTaken('POST', '/trash/9/restore', {}), true)
  assert.equal(nameTaken('POST', '/flows/3/run-now?mode=production'), null)
  assert.equal(nameTaken('PATCH', '/flows/3', { project_id: 2 }), null)
  assert.equal(nameTaken('DELETE', '/flows/3'), null)
  assert.equal(nameTaken(undefined, '/flows', { name: 'x' }), null)
})

test('going to an object\'s page calls its deletion off, and no other\'s', () => {
  assert.ok(opensObject('/editor?flow=4', 'flow', 4))
  assert.ok(opensObject('/editor?engine=duckdb&flow=4', 'flow', 4))
  assert.ok(!opensObject('/editor?flow=42', 'flow', 4))
  assert.ok(opensObject('/dashboard-design?id=7', 'dashboard', 7))
  assert.ok(opensObject('/semantic-models/5', 'semantic', 5))
  assert.ok(!opensObject('/explore?folder=4', 'flow', 4))
})

test('what the review found stays fixed', () => {
  const read = (p) => readFileSync(new URL(`../${p}`, import.meta.url), 'utf8')
  const browser = read('components/ProjectBrowser.vue')
  // a key held down does not empty a list
  assert.match(browser, /if \(e\.repeat\) return[^\n]*\n\s*if \(group\.has\(rowKey\(row\)\)\) \{ removeGroup\(\); return \}[^\n]*\n\s*removeRow\(row\)/)
  assert.match(read('pages/flows.vue'), /if \(e\.repeat\) return[^\n]*\n\s*deleteFlow\(f\)/)
  // the server cannot move a folder back to the top: no «Undo» that says it did
  assert.match(browser, /if \(target === from \|\| target == null\) return/)
  assert.match(browser, /action: dragged && from != null/)
  assert.match(browser, /a\.row\.kind === 'folder'[^\n]*await flushPendingDeletes\(\)\n\s*await deleteRow/)
  assert.match(read('composables/useAuth.ts'), /resetToasts\(\)/)
  assert.match(read('components/trash/TrashList.vue'), /showDeleted\(\)/)
  assert.match(read('components/ui/ToastHost.vue'), /matches\(':focus-visible'\)\) return/)
  assert.match(read('composables/useApiClient.ts'), /await waitingDeletes\.send!\(taken\)/)
})

test('several deleted in one gesture have one notice and come back together', async () => {
  const { q, hidden, said, sent, item } = harness()
  q.add(item('flow-1'))
  q.add({ ...item('flow-2'), group: 'g' }, { ...item('view-3'), group: 'g' }, { ...item('flow-1'), group: 'g' })
  assert.deepEqual(said, [['flow-1'], ['flow-1', 'flow-2', 'view-3']]) // said once, and one already waiting is not added again
  assert.deepEqual(lastTogether(q.waiting()).map((d) => d.key), ['flow-2', 'view-3'])
  assert.deepEqual(q.undo().map((d) => d.key), ['view-3', 'flow-2'])
  assert.deepEqual([...hidden], ['flow-1'])
  assert.deepEqual(q.undo().map((d) => d.key), ['flow-1'])
  await q.flush()
  assert.ok(sent.every(([what]) => what === 'back'))
})

test('one of a group opened elsewhere comes back alone, the others still go', async () => {
  const { q, sent, item } = harness()
  q.add({ ...item('flow-1'), group: 'g' }, { ...item('flow-2'), group: 'g' })
  q.takeBack((d) => d.key === 'flow-1')
  await q.flush()
  assert.deepEqual(sent, [['back', 'flow-1'], ['send', 'flow-2', false]])
})

test('used, not used, not known', () => {
  assert.equal(isUsed({ flow: 2 }), true)
  assert.equal(isUsed('shared'), true)
  for (const d of [{}, { flow: 0 }, 'untracked', 'loading', 'failed', null, undefined]) assert.equal(isUsed(d), false, String(d))
  // no answer is not «nobody uses it»
  for (const d of [null, 'failed', 'shared', { flow: 1 }]) assert.equal(mayBeUsed(d), true, String(d))
  for (const d of [{}, 'untracked']) assert.equal(mayBeUsed(d), false, String(d))
})
