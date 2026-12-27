import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { barShare, FULL_MS, LEAST, rowsBar, rowsLeft, shareText } from '../composables/rowsLeft.ts'

const ask = { count: { state: 'done', rows: 1204, over: false }, counted: 'k', key: 'k', total: 48000, filtered: true, off: false }

test('the bar draws only a count of the filters on screen', () => {
  assert.deepEqual(rowsLeft(ask), { kind: 'show', rows: 1204, total: 48000 })
  assert.equal(rowsLeft({ ...ask, key: 'other' }).kind, 'hold', 'filters changed, not counted yet')
  assert.equal(rowsLeft({ ...ask, count: { state: 'counting' } }).kind, 'hold')
  assert.equal(rowsLeft({ ...ask, count: { state: 'none' } }).kind, 'hold')
  assert.equal(rowsLeft({ ...ask, filtered: false }).kind, 'full', 'the last filter off: it fills and leaves')
  assert.equal(rowsLeft({ ...ask, filtered: false, key: 'none' }).kind, 'hold', 'off, but the rows are still the filtered ones')
  assert.equal(rowsLeft({ ...ask, filtered: false, count: { state: 'counting' } }).kind, 'hold')
})

/** A bar with a clock moved by hand. */
function driven() {
  const at = { bar: null, timers: [], frames: [] }
  const queue = (list) => (fn, ms) => { const job = { fn, ms }; list.push(job); return () => list.splice(list.indexOf(job) >>> 0, list.includes(job) ? 1 : 0) }
  const after = queue(at.timers)
  const bar = rowsBar((b) => { at.bar = b }, { after: (ms, fn) => after(fn, ms), painted: queue(at.frames), reduced: () => false })
  const run = (list) => list.splice(0).forEach((j) => j.fn())
  return { at, take: bar.take, stop: bar.stop, tick: () => run(at.timers), paint: () => run(at.frames) }
}
const full = { kind: 'full' }, hold = { kind: 'hold' }, gone = { kind: 'gone' }
const show = (rows) => ({ kind: 'show', rows, total: 100 })

test('the first filter is born full, then cut', () => {
  const d = driven()
  d.take(full); d.take(hold); d.take(show(60))
  assert.equal(d.at.bar.share, 1)
  d.paint()
  assert.equal(d.at.bar.share, 0.6)
})

test('the last filter off: the full bar leaves, also when the rows come after their count', () => {
  const d = driven()
  d.take(full); d.take(show(60)); d.paint()
  d.take(full)
  assert.deepEqual(d.at.bar, { rows: 100, total: 100, share: 1, up: true })
  assert.equal(d.at.timers[0].ms, FULL_MS)
  d.take({ kind: 'full' }) // the page computes it again, equal
  assert.equal(d.at.timers.length, 1, 'the leaving is not called off')
  d.tick()
  assert.equal(d.at.bar, null)
})

test('a filter back while the full bar was leaving keeps it', () => {
  const d = driven()
  d.take(full); d.take(show(60)); d.take(full); d.take(hold)
  assert.equal(d.at.timers.length, 0)
  d.take(full)
  assert.equal(d.at.timers.length, 1, 'taken off again: it leaves')
})

test('back from the chart or from a failed count the bar is where it was, not cut again', () => {
  const d = driven()
  d.take(full); d.take(show(60)); d.paint()
  d.take(gone)
  assert.equal(d.at.bar, null)
  d.take(show(60))
  assert.equal(d.at.bar.share, 0.6)
  assert.equal(d.at.frames.length, 0)
  const opened = driven() // a saved view with its filters: nothing was cut in front of the person
  opened.take(hold); opened.take(show(60))
  assert.equal(opened.at.bar.share, 0.6)
})

test('in doubt there is no bar', () => {
  for (const doubt of [
    { off: true }, { total: null }, { total: 0 }, { count: { state: 'failed' } },
    { count: { state: 'done', rows: 10_000_000, over: true } }, { total: 1000 },
  ]) assert.equal(rowsLeft({ ...ask, ...doubt }).kind, 'gone', JSON.stringify(doubt))
})

test('a few rows are still seen, and the share never says all or nothing when it is not', () => {
  assert.equal(barShare(0, 100), 0)
  assert.equal(barShare(1, 1_000_000), LEAST)
  assert.equal(barShare(50, 100), 0.5)
  assert.equal(shareText(1204, 48000, 'it-IT'), '2,5%')
  assert.equal(shareText(1, 1_000_000, 'en-US'), '< 0.1%')
  assert.equal(shareText(999_999, 1_000_000, 'en-US'), '> 99.9%')
  assert.equal(shareText(0, 10, 'en-US'), '0%')
})

test('the Viewer keeps the counted filters reactive and the bar out of the animated rows', () => {
  const page = readFileSync(new URL('../pages/viewer.vue', import.meta.url), 'utf8')
  assert.match(page, /const countedKey = ref<string \| null>\(null\)/)
  assert.match(page, /items: ':scope > :not\(\.rl\)'/)
  assert.match(page, /off: view\.value === 'chart' \|\| pivotShown\.value \|\| mode\.value !== 'detail'/)
})
