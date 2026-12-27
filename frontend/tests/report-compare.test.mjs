// Today's report beside a saved version of it (composables/reportCompare.ts, used by
// useReportCompare.ts and components/report/ReportCompare.vue): what is asked for the version,
// where the line rests, and the rules the screen keeps.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { atEdge, compareParams, compareState, drawingStore, hasAiComment, snapAt, stepAt, sweepEase } from '../composables/reportCompare.ts'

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

test('the drawings of the versions are good for one reading of today’s pages', () => {
  const store = drawingStore()
  store.of(1000).set('v1', 'drawn')
  assert.equal(store.of(1000).get('v1'), 'drawn')
  assert.equal(store.of(2000).get('v1'), undefined)
  store.of(2000).set('v1', 'again')
  store.clear()
  assert.equal(store.of(2000).size, 0)
  assert.match(read('../composables/useReportCompare.ts'), /const kept = store\.of\(today\.readAt\)/)
})

test('a line on an edge is brought back for another version', () => {
  assert.equal(atEdge(0), true)
  assert.equal(atEdge(1), true)
  assert.equal(atEdge(0.5), false)
  assert.match(read('../components/report/ReportCompare.vue'), /if \(line\.value && atEdge\(at\.value\)\) go\(0\.5, SWEEP_MS\)/)
})

test('only its own render leaves a comparison on, and the two sides answer the same question', () => {
  const page = read('../pages/report.vue')
  assert.match(page, /if \(!forCompare\) compare\.end\(\)/)
  assert.equal(page.match(/renderScreen\(undefined, true\)/g).length, 2)
  assert.match(page, /!busy\.value[\s\S]{0,120}JSON\.stringify\(applied\.value\) === JSON\.stringify\(toParams\(chosen\.value\)\)/)
  // saved elsewhere: the report is read again before «today» is compared
  assert.match(page, /async todayIsFresh\(\) \{\s*\n\s*await catchUp\(\)/)
})

test('a dialog opened over the drawer takes Esc alone; «Compare» is not offered without room', () => {
  assert.match(read('../composables/useDialogA11y.ts'), /opts\.modal\?\.\(\) === false && \[\.\.\.openDialogs\]\.pop\(\) !== self\) return/)
  const page = read('../pages/report.vue')
  // after the rule that shows the row's buttons, or it loses to it
  assert.ok(page.indexOf('.vacts .cmpbtn { display: none; }') > page.indexOf('.vacts .mini { display: inline-flex'))
  assert.match(page, /if \(e\.detail > 1\) return/)
})
