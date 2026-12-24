// The lineage page's readings (composables/lineageReading.ts), its click that waits for a double
// one, and the names read from far.
import test from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
globalThis.window ??= {} // lastSeen keeps nothing on the server
const { ref, computed, effectScope, nextTick } = await import('vue')
const { useLineageReading, LINEAGE_STALE_MS } = await import('../composables/lineageReading.ts')
const { lastSeen, forgetSeen } = await import('../composables/lastSeen.ts')
const { createLineageClick } = await import('../composables/lineageClick.ts')
const { lineageNameSpots } = await import('../composables/lineageNames.ts')

const node = (id) => ({ id, type: 'datasource', label: id, project_id: 1 })
const small = (name) => ({ nodes: [node(`ds:1`), node(`ds:2`)].map((n) => ({ ...n, label: name })), edges: [] })
const big = () => ({ nodes: Array.from({ length: 1600 }, (_, i) => node(`ds:${i + 1}`)), edges: [] })
const tick = () => new Promise((done) => setTimeout(done, 0))

/** The composable with a gateway that answers when told to. */
function page() {
  forgetSeen()
  const asked = []
  const read = (cut) => new Promise((resolve, reject) => asked.push({ cut, resolve, reject }))
  const centerId = ref(null)
  const view = { centerType: ref(null), centerId, direction: ref('both'), depth: ref(3), showingAll: ref(false) }
  const scope = effectScope()
  const r = scope.run(() => useLineageReading({
    ...view, read, message: (e) => e.message, center: computed(() => (centerId.value == null ? null : `ds:${centerId.value}`)),
  }))
  const center = async (id) => { view.centerType.value = 'datasource'; view.showingAll.value = false; centerId.value = id; await nextTick() }
  const all = async () => { centerId.value = null; view.showingAll.value = true; await nextTick() }
  return { r, view, asked, center, all, stop: () => scope.stop() }
}

test('an answer asked before a sign-out or a change is not remembered', async () => {
  const p = page()
  await p.all()
  forgetSeen() // someone signs out while the graph is on its way
  p.asked[0].resolve(small('first secret'))
  await tick()
  assert.equal(lastSeen('lineage'), undefined)
  p.stop()
})

test('what is read is remembered with the time of the question', async () => {
  const p = page()
  const before = Date.now()
  await p.all()
  await new Promise((done) => setTimeout(done, 20))
  p.asked[0].resolve(small('a'))
  await tick()
  assert.ok(lastSeen('lineage').at - before < 15)
  p.stop()
})

test('a change of depth or direction reads again once the reading is old, not before', async () => {
  const p = page()
  await p.center(1)
  p.asked[0].resolve(small('a'))
  await tick()
  p.view.depth.value = 4
  await nextTick()
  assert.equal(p.asked.length, 1)
  const now = Date.now
  Date.now = () => now() + LINEAGE_STALE_MS + 1
  try {
    p.view.direction.value = 'upstream'
    await nextTick()
    assert.equal(p.asked.length, 2)
  } finally { Date.now = now }
  p.stop()
})

test('a big graph: another centre’s cut is never passed off as the one asked for', async () => {
  const p = page()
  await p.center(1)
  p.asked[0].resolve(big())
  await tick()
  p.asked[1].resolve(small('cut of 1'))
  await tick()
  assert.equal(p.r.behind.value, false)
  await p.center(2)
  assert.equal(p.r.behind.value, true)
  assert.equal(p.r.readAt.value, 0)
  p.asked[2].reject(new Error('boom'))
  await tick()
  assert.equal(p.r.behind.value, true)
  assert.equal(p.r.error.value, 'boom')
  // the whole graph read again behind does not wipe the refusal of the cut
  const now = Date.now
  Date.now = () => now() + LINEAGE_STALE_MS + 1
  try {
    await p.center(3)
    p.asked.find((a, i) => i > 2 && a.cut).reject(new Error('boom again'))
    p.asked.find((a, i) => i > 2 && !a.cut).resolve(big())
    await tick()
  } finally { Date.now = now }
  assert.equal(p.r.error.value, 'boom again')
  assert.equal(p.r.readAt.value, 0)
  p.stop()
})

test('«whole graph» while a cut is on its way: nothing keeps turning, no old cut comes back', async () => {
  const p = page()
  await p.center(1)
  p.asked[0].resolve(big())
  await tick()
  p.asked[1].resolve(small('cut of 1'))
  await tick()
  await p.center(2)
  await p.all()
  assert.equal(p.r.reading.value, false)
  assert.equal(p.r.source.value.key, 'all')
  p.asked[2].resolve(small('late')) // arrives for nobody
  await tick()
  await p.center(3)
  assert.equal(p.r.source.value.key, 'all') // not the cut of centre 1
  p.stop()
})

test('the panel waits out a double click', async (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] })
  let opened = 0
  const open = () => opened++
  const clicks = createLineageClick(240)
  clicks.click(1, open)
  t.mock.timers.tick(100)
  clicks.click(2, open) // the second of a pair
  t.mock.timers.tick(1000)
  assert.equal(opened, 0)
  clicks.click(1, open)
  t.mock.timers.tick(241)
  assert.equal(opened, 1)
  clicks.click(1, open)
  clicks.cancel()
  t.mock.timers.tick(1000)
  assert.equal(opened, 1)
})

test('a name from far covers no card and no other name, or is not written', () => {
  const land = { x: 100, y: 100, w: 60, h: 100 }
  const name = (key, of = land, width = 80) => ({ key, text: key, of, width })
  const spot = (names, cards = [], left = 0, right = 1000) => lineageNameSpots(names, cards, 15, left, right)
  assert.deepEqual(spot([name('a')]).map((s) => [s.x, s.y]), [[100, 84]])
  // a card above: it goes elsewhere, and two names never meet
  const card = { x: 90, y: 80, w: 100, h: 18 }
  const [a, b] = spot([name('a'), name('b')], [card])
  for (const s of [a, b]) assert.ok(!(s.x < 190 && s.x + s.w > 90 && s.y < 98 && s.y + s.h > 80))
  assert.ok(a.y !== b.y || a.x + a.w <= b.x || b.x + b.w <= a.x)
  // no room anywhere, or only off the canvas
  assert.equal(spot([name('a')], [{ x: 0, y: 0, w: 1000, h: 1000 }]).length, 0)
  assert.equal(spot([name('a')], [], 500, 1000).length, 0)
})
