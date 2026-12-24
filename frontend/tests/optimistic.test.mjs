import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { changeOf, optimistic, refusedStatus, withChanges } from '../composables/optimistic.ts'

const rows = [
  { kind: 'folder', id: 1, name: 'z' },
  { kind: 'flow', id: 1, name: 'alpha' },
  { kind: 'flow', id: 2, name: 'mike' },
  { kind: 'report', id: 1, name: 'beta' },
]
const names = (out) => out.map((r) => r.name)
/** A request held until the test answers it. */
function held() {
  let yes, no
  const promise = new Promise((a, b) => { yes = a; no = b })
  return { send: () => promise, yes, no }
}

test('a rename shows at once, in its alphabetical place among its kind', async () => {
  const ask = held()
  let written = false
  const job = optimistic('flow-1', { name: 'zulu' }, { send: ask.send, done: () => { written = true } })
  assert.deepEqual(names(withChanges(rows, 7)), ['z', 'mike', 'zulu', 'beta'])
  assert.equal(written, false)
  ask.yes()
  assert.deepEqual(await job, { ok: true })
  assert.equal(written, true)
  assert.equal(changeOf('flow-1'), null)
})

test('a refusal takes the change off, and says what was refused', async () => {
  const ask = held()
  let before = null
  const job = optimistic('flow-2', { leftFolder: 7 }, { send: ask.send, refusing: () => { before = names(withChanges(rows, 7)) } })
  assert.deepEqual(names(withChanges(rows, 7)), ['z', 'alpha', 'beta'])
  assert.deepEqual(names(withChanges(rows, 8)), names(rows)) // it has not left another folder
  ask.no({ response: { status: 409 } })
  const sent = await job
  assert.equal(sent.ok, false)
  assert.equal(refusedStatus(sent.error), 409)
  assert.deepEqual(before, ['z', 'alpha', 'beta']) // told before the row comes back
  assert.deepEqual(names(withChanges(rows, 7)), names(rows))
})

test('two changes to one object are sent in order, and the later one shows', async () => {
  const first = held(), second = held()
  const sent = []
  const a = optimistic('report-1', { name: 'one' }, { send: () => { sent.push(1); return first.send() } })
  const b = optimistic('report-1', { name: 'two' }, { send: () => { sent.push(2); return second.send() } })
  assert.equal(changeOf('report-1').name, 'two')
  await new Promise((r) => setImmediate(r))
  assert.deepEqual(sent, [1])
  first.no(new Error('taken'))
  await a
  assert.equal(changeOf('report-1').name, 'two') // the first refusal does not undo the second
  second.yes()
  await b
  assert.equal(changeOf('report-1'), null)
})

test('the wiring: the rows, the star and Run do not wait', () => {
  const read = (p) => readFileSync(new URL(`../${p}`, import.meta.url), 'utf8')
  const browser = read('components/ProjectBrowser.vue')
  assert.match(browser, /return withChanges\(out\.filter/)
  assert.doesNotMatch(browser, /renameBusy/)
  assert.match(read('composables/useHomeFavourites.ts'), /set\(on\)\n[\s\S]*await mine/)
  assert.match(read('pages/flows.vue'), /setStatus\(f\.id, 'PENDING'\)\n  try \{\n    const r = await flowsApi\.runNow/)
})
