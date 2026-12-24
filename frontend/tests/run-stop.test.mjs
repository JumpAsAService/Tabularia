// A run no longer waited for: its line does not close as one whose answer arrived.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const read = (p) => readFileSync(new URL(`../${p}`, import.meta.url), 'utf8')

test('a stopped run dissolves its line where it is', () => {
  assert.match(read('components/ui/RunLine.vue'), /props\.stopped \? 'left' : 'done'/)
  assert.match(read('pages/sql-script.vue'), /:stopped="halted"/)
})
