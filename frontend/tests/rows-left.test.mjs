import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { barShare, LEAST, rowsLeft, shareText } from '../composables/rowsLeft.ts'

const ask = { count: { state: 'done', rows: 1204, over: false }, counted: 'k', key: 'k', total: 48000, filtered: true, off: false }

test('the bar draws only a count of the filters on screen', () => {
  assert.deepEqual(rowsLeft(ask), { kind: 'show', rows: 1204, total: 48000 })
  assert.equal(rowsLeft({ ...ask, key: 'other' }).kind, 'hold', 'filters changed, not counted yet')
  assert.equal(rowsLeft({ ...ask, count: { state: 'counting' } }).kind, 'hold')
  assert.equal(rowsLeft({ ...ask, count: { state: 'none' } }).kind, 'hold')
  assert.equal(rowsLeft({ ...ask, filtered: false }).kind, 'full', 'the last filter off: it fills and leaves')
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
