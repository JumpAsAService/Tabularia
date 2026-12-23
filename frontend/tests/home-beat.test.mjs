// The Home's one clock (composables/homeBeat.ts), and what it does with something new: the tint
// of a new row (`v-rows` with `fresh`) and of a number that changed (`v-news`, composables/tint.ts).
// Run: npm test
import { test, mock } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { readFileSync, readdirSync } from 'node:fs'

register('./alias-hooks.mjs', import.meta.url)
let calm = false
const heard = new Set()
globalThis.window = { addEventListener() {}, matchMedia: () => ({ matches: calm }) }
const show = (on) => { document.hidden = !on; for (const f of [...heard]) f() }
const { HOME_BEAT_MS, joinBeat } = await import('../composables/homeBeat.ts')
const { newsWay, tellNews } = await import('../composables/tint.ts')
const { moveRows, rowSpots } = await import('../composables/rowsSlide.ts')
// only now: Vue, imported above, would take it for a browser's
globalThis.document = {
  hidden: false,
  addEventListener: (_, f) => heard.add(f),
  removeEventListener: (_, f) => heard.delete(f),
}
const settle = async () => { for (let i = 0; i < 5; i++) await Promise.resolve() }

test('every widget reads at once, then all of them together every thirty seconds', async () => {
  mock.timers.enable({ apis: ['setInterval'] })
  const read = []
  const leaveA = joinBeat(async () => { read.push('a') })
  mock.timers.tick(10_000)
  const leaveB = joinBeat(async () => { read.push('b') })
  await settle()
  assert.deepEqual(read, ['a', 'b'])
  mock.timers.tick(HOME_BEAT_MS - 10_000)
  await settle()
  assert.deepEqual(read, ['a', 'b', 'a', 'b'])
  leaveA(); leaveB()
  mock.timers.tick(HOME_BEAT_MS * 3)
  await settle()
  assert.equal(read.length, 4)
  assert.equal(heard.size, 0)
  mock.timers.reset()
})

test('a hidden tab reads nothing, and reads at once when it shows again', async () => {
  mock.timers.enable({ apis: ['setInterval'] })
  let n = 0
  const leave = joinBeat(async () => { n++ })
  await settle()
  show(false)
  mock.timers.tick(HOME_BEAT_MS * 4)
  await settle()
  assert.equal(n, 1)
  show(true)
  await settle()
  assert.equal(n, 2)
  mock.timers.tick(HOME_BEAT_MS - 1)
  await settle()
  assert.equal(n, 2)
  mock.timers.tick(1)
  await settle()
  assert.equal(n, 3)
  leave()
  mock.timers.reset()
})

test('a widget still waiting for its answer skips the beat, one that failed does not stop', async () => {
  mock.timers.enable({ apis: ['setInterval'] })
  let asked = 0
  let answer
  let failures = 0
  const leave = joinBeat(() => { asked++; return new Promise((r) => { answer = r }) })
  const leaveB = joinBeat(async () => { failures++; throw new Error('down') })
  await settle()
  mock.timers.tick(HOME_BEAT_MS)
  await settle()
  assert.equal(asked, 1)
  assert.equal(failures, 2)
  answer()
  await settle()
  mock.timers.tick(HOME_BEAT_MS)
  await settle()
  assert.equal(asked, 2)
  leave(); leaveB()
  mock.timers.reset()
})

test('a number comes from below when it goes up, from above when it goes down', () => {
  assert.equal(newsWay(3, 4), 1)
  assert.equal(newsWay(4, 3), -1)
  assert.equal(newsWay('1-STARTED', '1-SUCCESS'), 0)
})

test('the first value read, the same value and reduced motion are not told', () => {
  const played = []
  const el = { animate: (f) => played.push(f) }
  tellNews(el, undefined, 3)
  tellNews(el, null, 3)
  tellNews(el, 3, 3)
  assert.equal(played.length, 0)
  calm = true
  tellNews(el, 3, 4)
  assert.equal(played.length, 0)
  calm = false
  tellNews(el, 0, 1)
  assert.equal(played.length, 2)
})

const rowEl = (key) => {
  const el = { dataset: key ? { key } : {}, tinted: 0, querySelector: () => null, getBoundingClientRect: () => ({ left: 0, top: 0 }) }
  el.animate = (frames) => { if (frames[0].backgroundColor) el.tinted++; return { cancel() {} } }
  return el
}
const list = (els) => ({ getBoundingClientRect: () => ({ left: 0, top: 0 }), querySelectorAll: () => els })

test('a new row is tinted, the first of an empty list too, a link without a key and an old row are not', () => {
  const [old, fresh, link] = [rowEl('1'), rowEl('2'), rowEl(null)]
  moveRows(list([fresh, old, link]), rowSpots(list([old])), { fresh: true })
  assert.deepEqual([old.tinted, fresh.tinted, link.tinted], [0, 1, 0])
  const first = rowEl('3')
  moveRows(list([first]), rowSpots(list([])), { fresh: true })
  assert.equal(first.tinted, 0) // a list still to be read
  moveRows(list([first]), rowSpots(list([])), { fresh: true, first: true })
  assert.equal(first.tinted, 1)
})

test('rows asked for by the person are not news, nor are those of a list that is not read by itself', () => {
  const [a, b] = [rowEl('1'), rowEl('2')]
  moveRows(list([a, b]), rowSpots(list([a])), { fresh: true, way: null })
  moveRows(list([a, b]), rowSpots(list([a])), {})
  assert.equal(b.tinted, 0)
})

test('no widget of the Home keeps a clock of its own, but the clock', () => {
  const dir = new URL('../components/home/', import.meta.url)
  for (const f of readdirSync(dir).filter((x) => x.endsWith('.vue') && x !== 'HomeClock.vue')) {
    assert.doesNotMatch(readFileSync(new URL(f, dir), 'utf8'), /setInterval|visibilitychange/, f)
  }
})
