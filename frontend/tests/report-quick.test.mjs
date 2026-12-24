// A report's render is looked at close together at first (composables/useReports.ts), and a changed
// page fades in over the old one (components/report/ReportPages.vue).
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const source = readFileSync(new URL('../composables/useReports.ts', import.meta.url), 'utf8')
// the pacing alone: the module's other imports are the app's
const { nextPause } = await import('../composables/waits.ts')
const renderPause = new Function('nextPause', `${source.slice(source.indexOf('const FIRST_LOOK_MS'), source.indexOf('// A look that fails'))
  .replace('export function renderPause(previous: number, since: number, now = Date.now()): number', 'return function renderPause(previous, since, now = Date.now())')}`)(nextPause)
const { renderLost, retryPause } = new Function(`${source.slice(source.indexOf('const LOST_AFTER_TRIES'), source.indexOf('function pause(ms'))
  .replace(/export function renderLost\(.*\): boolean/, 'function renderLost(failures, since, now = Date.now())')
  .replace('export function retryPause(failures: number): number', 'function retryPause(failures)')}; return { renderLost, retryPause }`)()

/** When each look happens, from the start of the render. */
function looks(until) {
  const out = []
  const since = Date.now()
  for (let at = 0, pause = 0; ;) {
    pause = renderPause(pause, since, since + at)
    at += pause
    if (at > until) return out
    out.push(at)
  }
}

test('a render ready at any moment of its first seconds is seen within a quarter of a second', () => {
  const at = looks(3000)
  assert.equal(at[0], 120)
  for (let i = 1; i < at.length; i++) assert.equal(at[i] - at[i - 1], 220)
  assert.ok(at.length <= 14, 'and no more looks than that')
})

test('past them the looks spread out, two seconds apart at most', () => {
  const since = Date.now()
  assert.deepEqual([220, 440, 880].map((p) => renderPause(p, since, since + 3000)), [440, 880, 1000])
  assert.equal(renderPause(1000, Date.now() - 31_000), 2000)
})

test('a few seconds without an answer do not lose a render, however close the looks were', () => {
  assert.equal(renderLost(5, 0, 900), false, 'five failures in under a second')
  assert.equal(renderLost(4, 0, 60_000), false)
  assert.equal(renderLost(5, 0, 5000), true)
  // and while it fails the looks spread out, so that the five of them span those seconds
  const pauses = [1, 2, 3, 4, 5].map(retryPause)
  assert.deepEqual(pauses, [300, 600, 1200, 2000, 2000])
  assert.ok(pauses.reduce((a, b) => a + b) >= 5000)
})

test('the old page stays under the new one while it fades, and not after a key', () => {
  const pages = readFileSync(new URL('../components/report/ReportPages.vue', import.meta.url), 'utf8')
  assert.match(pages, /v-for="image in imagesOf\(i, url\)"/)
  assert.match(pages, /byKeyboard = e\.detail === 0/)
  assert.match(pages, /prefers-reduced-motion: reduce/)
})
