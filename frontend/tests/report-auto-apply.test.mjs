// The parameters of a dashboard and of a report answer by themselves (composables/reportAutoApply.ts): which
// values, after how long, only the latest, after the choices that follow, one step of history for a run.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const A = await import('../composables/reportAutoApply.ts')
const read = (path) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8')

test('a value chosen is complete at once; a date when its year is; text waits for Enter', () => {
  for (const control of ['choice', 'boolean', 'multi']) assert.equal(A.applyAfter(control, 'x'), 250, control)
  assert.equal(A.applyAfter('date', '2026-12-24'), 700)
  assert.equal(A.applyAfter('date', ''), 700)
  assert.equal(A.applyAfter('date', '0202-12-24'), null)
  assert.equal(A.applyAfter('text', 'North'), null)
  assert.equal(A.applyAfter('number', '12'), null)
})

function rig(o = {}) {
  const timers = new Map(), calls = [], pending = [], taken = []
  let n = 0, clock = 100_000
  const auto = A.createAutoApply({
    ready: o.ready ?? (async () => {}),
    apply: (amend, names) => { calls.push(amend); taken.push(names); return o.applies ?? true },
    pending: (names) => pending.push(names),
    now: () => clock,
    later: (run) => { timers.set(++n, run); return n },
    forget: (id) => timers.delete(id),
  })
  const run = async () => { const due = [...timers.values()]; timers.clear(); await Promise.all(due.map((f) => f())) }
  return { auto, calls, pending, taken, run, tick: (ms) => { clock += ms } }
}

test('two values picked close together are applied once', async () => {
  const r = rig()
  r.auto.commit('area', 250); r.auto.commit('year', 250)
  assert.deepEqual(r.pending.at(-1), ['area', 'year'])
  await r.run()
  assert.deepEqual(r.calls, [false])
  assert.deepEqual(r.pending.at(-1), [])
})

test('a run of choices is one step for Back, a later one another', async () => {
  const r = rig()
  r.auto.commit('area', 250); await r.run()
  r.tick(A.AMEND_MS - 1); r.auto.commit('area', 250); await r.run()
  r.tick(A.AMEND_MS); r.auto.commit('area', 250); await r.run()
  assert.deepEqual(r.calls, [false, true, false])
})

test('the choices that follow are waited for, and a value picked meanwhile takes over', async () => {
  let answer
  const r = rig({ ready: () => new Promise((ok) => { answer = ok }) })
  r.auto.commit('area', 250)
  const first = r.run()
  const settle = answer
  r.auto.commit('agent', 250)
  settle(); await first
  assert.deepEqual(r.calls, [])
  const second = r.run(); answer(); await second
  assert.deepEqual(r.calls, [false])
})

test('«Apply» by hand, or leaving, drops what was waiting', async () => {
  const r = rig()
  r.auto.commit('area', 250); r.auto.cancel(); await r.run()
  assert.deepEqual(r.calls, [])
  assert.deepEqual(r.pending.at(-1), [])
})

test('nothing applied, no step to amend', async () => {
  const r = rig({ applies: false })
  r.auto.commit('area', 250); await r.run(); r.auto.commit('area', 250); await r.run()
  assert.deepEqual(r.calls, [false, false])
})

test('both viewers apply by themselves, never on a share link, and keep their button', () => {
  for (const page of ['pages/dashboard.vue', 'pages/report.vue']) {
    const source = read(page)
    assert.match(source, /const byItself = computed\(\(\) => !host && !slow\.value\)/, page)
    assert.match(source, /@commit="commit"/, page)
  }
  assert.match(read('components/report/ReportParamsBar.vue'), /<button type="submit"/)
})

test('only the fields chosen go: a text still being written stays in the form', () => {
  const chosen = { category: '', note: '' }, form = { category: 'Biscotti', note: 'Ros' }
  assert.deepEqual(A.valuesToApply(chosen, form, ['category']), { category: 'Biscotti', note: '' })
  // the address caught up: what was not applied is still there
  const now = { category: 'Biscotti', note: '' }
  assert.deepEqual(A.formAfter(form, chosen, now), { category: 'Biscotti', note: 'Ros' })
  // a click moved nothing of the form: a value picked and not yet applied stays
  assert.deepEqual(A.formAfter(form, chosen, chosen), form)
  // Back moved that very field: the address wins
  assert.deepEqual(A.formAfter({ category: 'Pane', note: '' }, { category: 'Biscotti', note: '' }, { category: '', note: '' }), { category: '', note: '' })
})

test('a value being written again stops what waited for it', async () => {
  const r = rig()
  r.auto.commit('from', 700); r.auto.hold('from'); await r.run()
  assert.deepEqual(r.calls, [])
  assert.deepEqual(r.pending.at(-1), [])
  r.auto.commit('area', 250); r.auto.commit('from', 700); r.auto.hold('from'); await r.run()
  assert.deepEqual(r.taken, [['area']])
})

test('the fields stay «on their way» until the navigation that applies them is over', async () => {
  let arrived
  const pending = [], timers = []
  const auto = A.createAutoApply({
    ready: async () => {}, apply: () => new Promise((ok) => { arrived = ok }), pending: (names) => pending.push(names),
    later: (run) => timers.push(run), forget: () => {},
  })
  auto.commit('area', 250)
  const going = timers[0]()
  await new Promise((ok) => setImmediate(ok))
  assert.deepEqual(pending.at(-1), ['area'])
  arrived(); await going
  assert.deepEqual(pending.at(-1), [])
})

test('both pages: only the chosen fields, never over a click on the way elsewhere, only their own step amended', () => {
  for (const page of ['pages/dashboard.vue', 'pages/report.vue']) {
    const source = read(page)
    assert.match(source, /if \(pageGoing\.value \|\| route\.path !== here\) return false/, page)
    assert.match(source, /whatListsHold\(valuesToApply\(chosen\.value, form\.value, names\), parameters\.value\)/, page)
    assert.match(source, /amend && queryKey\(route\.query as Record<string, unknown>\) === written/, page)
  }
  assert.match(read('components/report/ReportParamsBar.vue'), /@blur="control\(p\) === 'date' && dateLeft/)
})
