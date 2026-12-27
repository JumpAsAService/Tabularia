// Today's report beside a saved version of it (composables/reportCompare.ts, used by
// useReportCompare.ts and components/report/ReportCompare.vue): what is asked for the version,
// where the line rests, and the rules the screen keeps.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { compareParams, compareState, hasAiComment, snapAt, stepAt, sweepEase } from '../composables/reportCompare.ts'

const table = (id, columns) => ({ id, type: 'table', columns })
const def = (items, parameters = [], header = []) => ({
  parameters, sections: { page_header: { items: header }, body: { items }, page_footer: { items: [] } },
})
const read = (path) => readFileSync(new URL(path, import.meta.url), 'utf8')

test('a report with a comment written by the AI is not compared, wherever the comment is', () => {
  assert.equal(hasAiComment(def([table('t', [])])), false)
  assert.equal(hasAiComment(def([{ id: 'c', type: 'comment' }])), true)
  assert.equal(hasAiComment(def([], [], [{ id: 'c', type: 'comment' }])), true)
  assert.equal(hasAiComment(null), false)
})

test('the values on screen go to the parameters the version has; the others are its own', () => {
  const then = def([], [{ name: 'region' }, { name: 'year' }])
  assert.deepEqual(compareParams(then, { region: 'North', channel: 'web' }), { region: 'North' })
})

test('a sorted column is carried over only to the same table', () => {
  const today = def([table('a', [{ header: 'x' }, { header: 'y' }]), table('b', [{ header: 'x' }])])
  const then = def([table('a', [{ header: 'x' }, { header: 'y' }]), table('b', [{ header: 'z' }])])
  const sort = { column: 0, dir: 'asc' }
  assert.deepEqual(compareState(today, then, { items: { a: { sort }, b: { sort } } }), { items: { a: { sort } } })
  assert.equal(compareState(today, then, { items: { b: { sort }, gone: { sort }, a: {} } }), null)
})

test('a line let go of near an edge goes to it', () => {
  assert.equal(snapAt(0.02, 900), 0)
  assert.equal(snapAt(0.98, 900), 1)
  assert.equal(snapAt(0.4, 900), 0.4)
  assert.equal(snapAt(1.3, 900), 1)
})

test('the arrows step the line and stay on the sheet', () => {
  assert.equal(stepAt(0.5, 'ArrowLeft'), 0.45)
  assert.equal(stepAt(0.5, 'ArrowRight'), 0.55)
  assert.equal(stepAt(0.02, 'ArrowDown'), 0)
  assert.equal(stepAt(0.5, 'End'), 1)
  assert.equal(stepAt(0.5, 'a'), null)
})

test('the sweep follows its curve: slow, fast, slow', () => {
  assert.equal(sweepEase(0), 0)
  assert.equal(sweepEase(1), 1)
  assert.ok(Math.abs(sweepEase(0.5) - 0.7756) < 0.002)
  assert.ok(sweepEase(0.2) < sweepEase(0.3))
})

test('the viewer: a reading view, a restore that wipes only once accepted, a drawer beside the sheet', () => {
  const page = read('../pages/report.vue')
  assert.match(page, /:hotspots="comparing \? \[\] : screen\.hotspots"/)
  assert.match(page, /detail\.value = await api\.restore\(reportId\.value, v\.version\)\s*\n\s*\/\/[^\n]*\n\s*if \(compare\.version\.value === v\.version\) compare\.wipe\(\)/)
  assert.match(page, /\{ modal: \(\) => !comparing\.value \}/)
  const over = read('../components/report/ReportCompare.vue')
  assert.match(over, /<div v-if="drawing" class="then" inert/)
  assert.match(over, /prefers-reduced-motion: reduce/)
})
