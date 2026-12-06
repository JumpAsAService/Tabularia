// Run: npm test
// The datasource refresh mode delete_insert (incremental with replacement by key): the choice on the
// Datasources page, the key columns it sends, the Sync cell and the words in the five languages.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { ingestMode } from '../composables/runGroups.ts'

const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8')
const page = read('../pages/datasources.vue')
const groups = read('../composables/useFlowGroups.ts')
const api = read('../composables/useDatasources.ts')

test('the page offers delete_insert and sends the key columns only for it', () => {
  assert.match(page, /value="delete_insert"/)
  assert.match(page, /function toggleMatchKey\(/)
  assert.match(page, /key_columns: matchKeysOf\(d\)/)
  assert.match(page, /isDeleteInsert\(d\) \? matchKeyDrafts\[d\.id\] \?\? \[\] : \[\]/)
  assert.match(page, /isDeleteInsert\(d\) && !matchKeysOf\(d\)\.length/)
  assert.match(page, /matchKeyBlocked\(d, c\) \? \$t\('refreshMode\.keyUnfit'\)/)
})

test('the types carry the mode and the key', () => {
  assert.match(api, /refresh_mode: 'snapshot' \| 'append' \| 'delete_insert'/)
  assert.match(api, /key_columns\?: string\[\]/)
  assert.match(api, /key_columns: string\[\]/)
})

test('the Sync cell is offered for delete_insert too', () => {
  assert.match(groups, /refresh_mode === 'append' \|\| d\.refresh_mode === 'delete_insert'/)
})

test('the notes of a delete_insert refresh are read', () => {
  assert.deepEqual(ingestMode('{"mode":"delete_insert","rows_added":10,"rows_deleted":4,"parts":3}'), { mode: 'delete_insert', rowsAdded: 10, rowsDeleted: 4, parts: 3 })
  assert.deepEqual(ingestMode('{"mode":"delete_insert","rows_added":0,"rows_deleted":0}'), { mode: 'delete_insert', rowsAdded: 0, rowsDeleted: 0, parts: null })
})

for (const lang of ['it', 'en', 'fr', 'de', 'es']) {
  test(`the ${lang} messages carry the refresh-mode keys`, () => {
    const src = read(`../i18n/locales/${lang}.gen.ts`)
    for (const k of ['deleteInsert', 'deleteInsertHint', 'keys', 'keysNeeded', 'keyUnfit', 'warnCursorDeleteInsert', 'warnKeys', 'rowsReplaced']) {
      assert.match(src, new RegExp(`"${k}":`), `${lang}: ${k}`)
    }
  })
}

test('the datasource key shows saved keys that are gone and never locks a ticked one', () => {
  assert.ok(page.includes('/^(Float|List|Array|Struct|Object)/'))
  assert.match(page, /const matchKeyChoices = /)
  assert.match(page, /refreshMode\.keyGone/)
  assert.match(page, /refreshMode\.keyUnfitShort/)
  assert.match(page, /matchKeyUnfit\(c\.dtype\) && !matchKeysOf\(d\)\.includes\(c\.name\)/)
})

for (const lang of ['it', 'en', 'fr', 'de', 'es']) {
  test(`the ${lang} messages carry the refreshMode key-gone words`, () => {
    const src = read(`../i18n/locales/${lang}.gen.ts`)
    assert.equal((src.match(/"keyUnfitShort":/g) ?? []).length, 2)
  })
}
