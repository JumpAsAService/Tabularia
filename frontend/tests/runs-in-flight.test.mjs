// The runs followed from page to page (composables/runsInFlight.ts): in the bar from the click, told
// once however many read them, looked at by nobody when nobody can see, forgotten with the person.
import { test, mock, beforeEach, afterEach } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const { createRunsInFlight, partDone, ringTime, tookText, plainError, runLeads, leadThere, failureLed, CLAIM_MS, GRACE_MS, TOLD_STAYS_MS, DONE_STAYS_MS } = await import('../composables/runsInFlight.ts')
const read = (p) => readFileSync(new URL(`../${p}`, import.meta.url), 'utf8')

// a browser as small as these rules need
const page = new EventTarget()
page.hidden = false
const kept = new Map()
globalThis.window = globalThis
globalThis.document = page
globalThis.sessionStorage = { getItem: (k) => kept.get(k) ?? null, setItem: (k, v) => kept.set(k, v), removeItem: (k) => kept.delete(k) }

beforeEach(() => { mock.timers.enable({ apis: ['setTimeout', 'Date'], now: 1_000_000 }); kept.clear(); page.hidden = false })
const open = [] // the worlds of a test end with it: their timers would run on in the next one
afterEach(() => { for (const stop of open.splice(0)) stop(); mock.timers.reset() })
const settle = async () => { for (let i = 0; i < 12; i++) await Promise.resolve() }
/** Time goes by in small steps, and what was asked is answered on the way. */
async function pass(ms) { for (let left = ms; left > 0; left -= 100) { mock.timers.tick(Math.min(100, left)); await settle() } }
const AT = '2026-12-24T10:00:00Z', END = '2026-12-24T10:00:04.500Z'

/** A gateway with one run in it, and what was asked and told. */
function world(answers = {}) {
  const asked = [], told = []
  const f = createRunsInFlight(() => Date.now())
  const gate = { status: 'STARTED', refuse: null, ...answers }
  const row = () => ({ id: 7, status: gate.status, started_at: AT, finished_at: gate.status === 'STARTED' ? null : END, error: gate.error ?? null, rows_written: gate.rows ?? null, datasource_id: gate.ds ?? null, progress: gate.progress ?? null })
  const fetch = async (path) => {
    asked.push(path)
    if (gate.refuse) throw { statusCode: gate.refuse }
    if (path.startsWith('/runs?')) return { items: gate.list ?? [{ id: 7, flow_name: 'Margins' }] }
    return path.endsWith('/runs') ? [row()] : row()
  }
  const stop = f.serve({ fetch, tell: (r) => told.push({ ...r }) }, 1)
  open.push(stop)
  const looks = () => asked.filter((p) => !p.startsWith('/runs?')).length
  /** a page that reads its run, as flows.vue does */
  const pageReads = () => f.readRuns({ run: 7 }, Promise.resolve(row()))
  return { f, gate, asked, told, looks, pageReads, stop, row }
}
const start = (w, what = { kind: 'flow', id: 3, published: true }) => w.f.trackRun(what, Promise.resolve({ run_id: 7 }))

test('the ring is there with the click, before the gateway says anything', async () => {
  const w = world()
  let answer
  const going = w.f.trackRun({ kind: 'flow', id: 3 }, new Promise((done) => { answer = done }))
  assert.equal(w.f.live.value.length, 1)
  assert.equal(w.f.runs[0].runId, null)
  answer({ run_id: 7 })
  assert.deepEqual(await going, { run_id: 7 })
  assert.equal(w.f.runs[0].runId, 7)
  await settle()
  assert.equal(w.f.runs[0].name, 'Margins') // the lists know it, the launch does not
})

test('a refused launch leaves nothing in the bar, and the page still gets the refusal', async () => {
  const w = world()
  await assert.rejects(w.f.trackRun({ kind: 'flow', id: 3 }, Promise.reject(new Error('409'))), /409/)
  assert.equal(w.f.runs.length, 0)
})

test('a run nobody reads is followed here to its end, and told once', async () => {
  const w = world()
  await start(w)
  await pass(5000)
  assert.ok(w.looks() >= 3)
  assert.equal(w.told.length, 0)
  Object.assign(w.gate, { status: 'SUCCESS', list: [{ id: 7, flow_name: 'Margins' }, { id: 8, parent_run_id: 7, kind: 'flow', rows_written: 12, datasource_id: 40 }] })
  await pass(3500)
  assert.equal(w.told.length, 1)
  assert.deepEqual([w.told[0].state, w.told[0].seconds, w.told[0].rows, w.told[0].result], ['done', 4.5, 12, 40])
  const looks = w.looks()
  await pass(20_000)
  assert.equal(w.looks(), looks) // nothing is asked of a run that has ended
  assert.equal(w.told.length, 1)
})

test('while a page follows its own run nothing is asked twice, and the page says how it ended', async () => {
  const w = world()
  await start(w)
  for (let i = 0; i < 10; i++) { await w.pageReads(); await pass(1000) }
  assert.equal(w.looks(), 0)
  assert.equal(w.f.live.value.length, 1)
  w.gate.status = 'SUCCESS'
  await w.pageReads()
  assert.equal(w.f.runs[0].state, 'done')
  assert.equal(w.told.length, 0)
  await pass(TOLD_STAYS_MS + 200)
  assert.equal(w.f.runs.length, 0) // said already: the ring does not linger
})

test('the page is left: the run is looked at from here, and the end arrives where one is', async () => {
  const w = world()
  await start(w)
  await w.pageReads()
  const late = w.f.readRuns({ run: 7 }, Promise.resolve(w.row())) // asked by the page that is going
  w.f.pageChanged()
  await late
  await pass(GRACE_MS + 200)
  assert.equal(w.looks(), 1) // an answer that came after its page counts for nobody's following
  w.gate.status = 'FAILURE'
  w.gate.error = "output: run 606 FAILURE — Error in step 2 of the chain ('sort'): no such column"
  await pass(2000)
  assert.equal(w.told.length, 1)
  assert.equal(w.told[0].error, "Error in step 2 of the chain ('sort'): no such column")
})

test('a page opened on something already over says nothing of it: it is told here', async () => {
  const w = world()
  await start(w)
  w.f.pageChanged()
  w.gate.status = 'SUCCESS'
  await w.pageReads() // it was not there when the run began, nor saw it going
  await settle()
  assert.equal(w.told.length, 1)
  const seen = world()
  await start(seen)
  seen.f.pageChanged()
  await seen.pageReads() // this one saw it going: it will say it
  seen.gate.status = 'SUCCESS'
  await seen.pageReads()
  assert.equal(seen.told.length, 0)
})

test('a look that finds the end while a page is reading leaves the word to the page', async () => {
  const w = world()
  await start(w)
  await pass(GRACE_MS) // the look leaves…
  w.gate.status = 'SUCCESS'
  const reading = w.pageReads()
  await reading
  await pass(500)
  assert.equal(w.told.length, 0)
})

test('a page that stops reading without going away is taken over after a while', async () => {
  const w = world()
  await start(w)
  await w.pageReads()
  w.gate.status = 'SUCCESS'
  await pass(CLAIM_MS - 500)
  assert.equal(w.told.length, 0)
  await pass(1500)
  assert.equal(w.told.length, 1)
})

test('in a hidden tab nothing is asked; back on it, at once', async () => {
  const w = world()
  await start(w)
  await pass(2000)
  page.hidden = true
  page.dispatchEvent(new Event('visibilitychange'))
  const looks = w.looks()
  await pass(60_000)
  assert.equal(w.looks(), looks)
  w.gate.status = 'SUCCESS'
  page.hidden = false
  page.dispatchEvent(new Event('visibilitychange'))
  await pass(200)
  assert.equal(w.told.length, 1)
})

test('no answer for a while is said as such, and an answer mends it; a run no longer there goes', async () => {
  const w = world()
  await start(w)
  w.gate.refuse = 503
  await pass(GRACE_MS + 1000)
  assert.equal(w.f.runs[0].lost, false) // a hiccup is not worth a word
  await pass(5000)
  assert.equal(w.f.runs[0].lost, true)
  w.gate.refuse = null
  await pass(3500)
  assert.equal(w.f.runs[0].lost, false)
  w.gate.refuse = 404
  await pass(3500)
  assert.equal(w.f.runs.length, 0)
  assert.equal(w.told.length, 0)
})

test('a datasource just created is followed through itself: its first import has no number yet', async () => {
  const w = world()
  await w.f.trackRun({ kind: 'import', id: null, created: true }, Promise.resolve({ id: 51, name: 'orders' }))
  assert.deepEqual([w.f.runs[0].objectId, w.f.runs[0].runId, w.f.runs[0].name], [51, null, 'orders'])
  Object.assign(w.gate, { status: 'SUCCESS', rows: 9, ds: 51 })
  await pass(GRACE_MS + 200)
  assert.deepEqual(w.asked.filter((p) => !p.startsWith('/runs?')), ['/datasources/51/runs'])
  assert.deepEqual([w.told[0].runId, w.told[0].rows, w.told[0].result], [7, 9, 51])
})

test('a reload finds the runs still going, and only their own person does', async () => {
  const w = world()
  await start(w)
  await settle()
  w.stop()
  const again = createRunsInFlight(() => Date.now()), told = []
  open.push(again.serve({ fetch: async (p) => (p.startsWith('/runs?') ? { items: [] } : { ...w.row(), status: 'SUCCESS', finished_at: END }), tell: (r) => told.push(r) }, 1))
  assert.deepEqual([again.runs[0].name, again.runs[0].runId], ['Margins', 7])
  await pass(200)
  assert.equal(told.length, 1)

  const mine = world()
  await start(mine)
  mine.stop()
  const other = createRunsInFlight(() => Date.now())
  open.push(other.serve({ fetch: async () => assert.fail('nothing to ask'), tell: () => {} }, 2))
  assert.equal(other.runs.length, 0)
  assert.equal(kept.size, 0)
  await pass(3000)
})

test('signing out forgets them all, on the page and in the tab', async () => {
  const w = world()
  await start(w)
  assert.equal(kept.size, 1)
  w.f.reset()
  assert.equal(w.f.runs.length, 0)
  assert.equal(kept.size, 0)
  assert.match(read('composables/useAuth.ts'), /function forgetPerUserCaches\(\) \{[\s\S]*?resetRunsInFlight\(\)[\s\S]*?\n\}/)
})

test('what went well leaves by itself, what failed waits to be looked at', async () => {
  const w = world({ status: 'SUCCESS' })
  await start(w)
  await pass(GRACE_MS + 300)
  await pass(DONE_STAYS_MS)
  assert.equal(w.f.runs.length, 0)
  const bad = world({ status: 'FAILURE', error: 'no' })
  await start(bad)
  await pass(DONE_STAYS_MS * 5)
  assert.equal(bad.f.runs.length, 1)
  bad.f.clearEnded()
  assert.equal(bad.f.runs.length, 0)
})

test('what has ended does not go while it is being read; then its time begins again', async () => {
  const w = world()
  await start(w)
  await w.pageReads()
  w.f.hold(true)
  w.gate.status = 'SUCCESS'
  await w.pageReads() // said by its page: four seconds in the bar, were nobody looking
  await pass(DONE_STAYS_MS * 2)
  assert.equal(w.f.runs.length, 1)
  w.f.hold(false)
  await pass(TOLD_STAYS_MS - 200)
  assert.equal(w.f.runs.length, 1)
  await pass(500)
  assert.equal(w.f.runs.length, 0)
  // nor does an old one make room for the seventh under one's eyes
  const many = world({ status: 'FAILURE', error: 'no' })
  many.f.hold(true)
  for (let i = 0; i < 9; i++) {
    await many.f.trackRun({ kind: 'flow', id: i }, Promise.resolve({ run_id: 100 + i }))
    await many.f.readRuns({ run: 100 + i }, Promise.resolve({ ...many.row(), id: 100 + i }))
  }
  assert.equal(many.f.runs.length, 9)
  many.f.hold(false)
  assert.equal(many.f.runs.length, 6)
})

test('the ring holds what has ended while its list is open or the keyboard is on it', () => {
  const source = read('components/ui/RunBeacon.vue')
  assert.match(source, /watch\(\(\) => open\.value \|\| within\.value, \(on\) => runsInFlight\.hold\(on\)\)/)
  // back on the ring with Esc, in a browser that does not count that focus as the keyboard's
  assert.match(source, /usePopover\(open, tray, \(\) => \{ shut = true; open\.value = false \}/)
  assert.match(source, /within\.value = shut \|\| .*':focus-visible'/)
})

test('a page left while it was asking says nothing: the end is told where one is, once', () => {
  // each page that follows a run in a loop looks whether it is still there after the answer too
  for (const [file, asked] of [['pages/flows.vue', 'run = await runsApi.get(runId)'], ['pages/script.vue', '    await loadRuns()\n    if (pageGone) return'], ['pages/sql-script.vue', 'await api.runs(scriptId.value, 5) } catch { continue }'], ['pages/semantic-models/[id].vue', 'try { runs.value = await api.runs(id, 5) } catch (e) {']]) {
    const source = read(file), at = source.indexOf(asked)
    assert.ok(at > 0, file)
    const rest = source.slice(at), said = rest.indexOf('toast.')
    assert.ok(rest.indexOf('if (pageGone) return') < said && rest.includes('if (pageGone) return'), file)
  }
})

test('what hangs from the editor\'s bar is over the canvas and the panel', () => {
  // the bar's blur makes a layer of it: without a place of its own in the order, all it holds is under what comes after
  assert.match(read('assets/main.css'), /\.app > \.toolbar \{ grid-area: toolbar; position: relative; z-index: 40; \}/)
})

test('the ring fills only for what is counted, and its time stays short', () => {
  const p = (over) => ({ phase: 'running', seconds: 3, ...over })
  assert.equal(partDone(null), null)
  assert.equal(partDone(p()), null)
  assert.equal(partDone(p({ phase: 'reading', rows: 5000 })), null) // of how many, nobody knows
  assert.equal(partDone(p({ phase: 'files', file: 1, files: 4 })), 0)
  assert.equal(partDone(p({ phase: 'files', file: 4, files: 4 })), 0.75) // the last one is being read
  assert.equal(partDone(p({ phase: 'calls', call: 3, calls: 10 })), 0.2)
  assert.equal(partDone(p({ phase: 'calls', call: 1, calls: 1 })), null)
  assert.deepEqual([0, 59_900, 61_000, 3_700_000].map(ringTime), ['0s', '59s', '1m', '1h'])
  assert.equal(tookText(2.35, 'en'), '2.4 s')
  assert.equal(tookText(48.2, 'en'), '48 s')
  assert.equal(tookText(185, 'en'), '3 min 05 s')
  assert.equal(tookText(3725, 'en'), '1 h 02 min')
  assert.equal(plainError('output: run 606 FAILURE — Binder Error'), 'Binder Error')
  assert.equal(plainError('Binder Error — here'), 'Binder Error — here')
})

test('each run leads somewhere: its result, the step that stopped it, or what ran', () => {
  const run = (over) => ({ kind: 'flow', objectId: 3, name: 'a b', state: 'done', result: null, error: '', published: true, ...over })
  assert.deepEqual(runLeads(run({ result: 40 })), { to: '/viewer?ds=40', words: 'runsLive.toResult' })
  assert.deepEqual(runLeads(run()), { to: '/editor?flow=3', words: 'runs.open_flow' })
  const step = "Error in step 2 of the chain ('sort'): no such column"
  assert.deepEqual(runLeads(run({ state: 'failed', error: step })), { to: '/editor?flow=3', words: 'runsLive.toFailed' })
  assert.deepEqual(runLeads(run({ state: 'failed', error: 'out of memory' })).words, 'runs.open_flow')
  assert.equal(runLeads(run({ kind: 'import', state: 'failed', objectId: 9 })).to, '/datasources?q=a%20b&ds=9')
  assert.equal(runLeads(run({ kind: 'group', state: 'live' })).to, '/flow-group?id=3')
  leadThere(run({ state: 'failed', error: step }))
  assert.deepEqual(failureLed.value, { flow: 3, error: step, published: true })
  leadThere(run())
  assert.equal(failureLed.value, null)
})

test('every launch goes through the bar, every page that follows a run is heard', () => {
  const launches = { useFlows: 1, useRuns: 2, useDatasources: 2, useSavedScripts: 1, useSqlScripts: 1, useFlowGroups: 1, useSemanticModels: 1, useScripting: 1 }
  for (const [file, n] of Object.entries(launches)) assert.equal(read(`composables/${file}.ts`).match(/trackRun\(\{/g)?.length, n, file)
  assert.equal(read('composables/useDatasources.ts').match(/creating\(apiFetch/g).length, 6) // each kind of source that is born importing
  for (const file of ['useRuns', 'useDatasources', 'useSavedScripts', 'useSqlScripts', 'useFlowGroups', 'useSemanticModels']) assert.match(read(`composables/${file}.ts`), /readRuns\(\{/, file)
  // the editor says a node is broken only when the canvas is what ran, and what happened in any case
  const editor = read('components/FlowEditor.vue')
  assert.match(editor, /const past = led\.published && hasUnpublished\.value\n\s*setStatus\(t\(past \? 'runsLive\.failedPast' : id \? 'runsLive\.failedHere' : 'runsLive\.failedNowhere'/)
  assert.match(editor, /if \(!past\) failedNodes\.set\(id, led\.error\)/)
})
