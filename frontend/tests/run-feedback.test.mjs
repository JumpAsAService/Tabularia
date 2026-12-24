import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { errorLine, runClockSince, runClockText, sentLine } from '../composables/runFeedback.ts'

test('the stopwatch counts in tenths, then in minutes and hours', () => {
  assert.equal(runClockText(0, 'en'), '0.0 s')
  assert.equal(runClockText(1279, 'en'), '1.2 s')
  assert.equal(runClockText(1279, 'it'), '1,2 s')
  assert.equal(runClockText(59999, 'en'), '59.9 s')
  assert.equal(runClockText(65000, 'en'), '1 min 05 s')
  assert.equal(runClockText(3_725_000, 'en'), '1 h 02 min')
  assert.equal(runClockText(-50, 'en'), '0.0 s')
})

test('a live run counts from its start, and before that from the click', () => {
  const now = Date.parse('2026-01-01T10:00:10Z')
  assert.equal(runClockSince(null, 5, now), 5)
  assert.equal(runClockSince('2026-01-01T10:00:07+00:00', 5, now), now - 3000)
  // a server clock ahead of the browser's
  assert.equal(runClockSince('2026-01-01T10:01:00+00:00', 5, now), 5)
})

test('the line an error names, in the editor', () => {
  const sql = 'SELECT *\nFROM t\nWHER x = 1'
  assert.equal(errorLine('The SQL could not be read: Invalid expression. Line 3, Col: 6.', sql, 1), 3)
  assert.equal(errorLine('Binder Error: nope\nLINE 2: FROM t', sql, 1), 2)
  assert.equal(errorLine("line 1:15: Column 'x' cannot be resolved", sql, 1), 1)
  // a selection starting at line 5, with a blank line in front that is not sent
  assert.equal(sentLine('\n  SELECT 1', 5), 6)
  assert.equal(errorLine('Line 1, Col: 2', '\n  SELECT 1', 5), 6)
  assert.equal(errorLine('Line 9, Col: 1', sql, 1), null)
  assert.equal(errorLine('no datasource «x»', sql, 1), null)
  assert.equal(errorLine('the pipeline 3 failed', sql, 1), null)
})

test('SQL and Python scripts answer the click', () => {
  const read = (f) => readFileSync(new URL(`../${f}`, import.meta.url), 'utf8')
  const sql = read('pages/sql-script.vue')
  // the rows of before stay, dimmed, until the new ones come
  assert.match(sql, /:stale="running && !!result"/)
  // a failed run keeps them, and says they are old
  assert.match(sql, /outdated\.value = result\.value \? 'failed' : ''/)
  assert.doesNotMatch(sql, /result\.value = null\n\s+runError\.value = errMessage/)
  // a late answer for another script is not shown
  assert.match(sql, /async function load\(\) \{\n {2}stop\(\)/)
  // the queued row is replaced by the run's own, not added beside it
  assert.match(read('pages/script.vue'), /runs\.value = runs\.value\.map\(\(r\) => \(r\.run_id === queued\.run_id/)
})
