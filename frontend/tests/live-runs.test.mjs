// The runs going on, on the Runs and Flows pages (composables/liveRuns.ts, useLiveRuns.ts).
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const { beatMs, inTurn, LIVE_BUSY_MS, LIVE_IDLE_MS, liveOf, runTime, secondsSince, withoutCards } = await import('../composables/liveRuns.ts')
const read = (path) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8')
const run = (id, status, parent = null) => ({ id, status, parent_run_id: parent, started_at: '2026-12-24T10:00:00' })

test('quick while something runs, slow when nothing does', () => {
  assert.equal(beatMs(2), LIVE_BUSY_MS)
  assert.equal(beatMs(0), LIVE_IDLE_MS)
})

test('one card for each execution, the latest on top', () => {
  const live = liveOf([run(10, 'STARTED'), run(11, 'STARTED', 10), run(12, 'STARTED')], [run(13, 'PENDING'), run(12, 'PENDING'), run(9, 'SUCCESS')])
  assert.deepEqual(live.map((r) => r.id), [13, 12, 10])
  assert.equal(live[1].status, 'STARTED') // the two answers crossed: the later state
})

test('the server’s times are UTC, and no clock counts backwards', () => {
  assert.equal(runTime('2026-12-24T10:00:00'), Date.UTC(2026, 11, 24, 10))
  assert.equal(runTime('2026-12-24T10:00:00+00:00'), Date.UTC(2026, 11, 24, 10))
  assert.equal(secondsSince('2026-12-24T10:00:00', Date.UTC(2026, 11, 24, 10, 1, 5)), 65)
  assert.equal(secondsSince('2026-12-24T10:00:00', Date.UTC(2026, 11, 24, 9)), 0)
  assert.equal(secondsSince(null, 5), 0)
})

test('the history does not repeat what a card shows, and many cards are looked at in turn', () => {
  const rows = [run(1, 'STARTED'), run(2, 'STARTED', 1), run(3, 'FAILURE')]
  assert.deepEqual(withoutCards(rows, new Set([1])).map((r) => r.id), [3])
  assert.equal(withoutCards(rows, new Set()), rows)
  assert.deepEqual(inTurn([1, 2, 3, 4, 5, 6, 7], 5, 3), [6, 7, 1])
  assert.deepEqual(inTurn([1, 2], 9, 3), [1, 2])
})

test('a running card is asked by itself, and nothing moves while the page is held', () => {
  const s = read('composables/useLiveRuns.ts')
  assert.match(s, /runsApi\.get\(c\.run\.id\)/) // the search does not reconcile
  assert.match(s, /if \(!asked && !first && page\.held\(\)\) \{\n      counted\.value = count\(\)\n      return/)
  const page = read('pages/runs.vue')
  assert.match(page, /held: \(\) => pointed\.value \|\| \(focused\.value && !!board\.value\?\.contains\(document\.activeElement\)\) \|\| expanded\.value !== null/)
  // the pill goes with the focus in it: from the keyboard the focus goes to what came in
  assert.match(page, /@click="letIn\(\$event\.detail === 0\)"/)
  assert.match(page, /:key="groupKey\(g\)"/)
  assert.match(page, /:data-key="`run-\$\{g\.head\.id\}`"/)
  assert.match(read('components/runs/LiveBand.vue'), /:data-key="`run-\$\{c\.run\.id\}`"/)
})

test('one beat for both pages, stopped in a hidden tab', () => {
  const beat = read('composables/liveRuns.ts')
  assert.match(beat, /document\.hidden/)
  assert.match(beat, /onBeforeUnmount[\s\S]*clearTimeout[\s\S]*removeEventListener/)
  assert.match(read('pages/flows.vue'), /useLiveBeat\(async/)
  assert.doesNotMatch(read('pages/flows.vue'), /setInterval/)
})
