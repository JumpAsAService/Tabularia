// Run: npm test
// The Output that publishes a datasource: replace / append / delete_insert, its keys, compaction.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8')
const panel = read('../components/ui/NodePanel.vue')
const editor = read('../components/FlowEditor.vue')
const runs = read('../pages/runs.vue')
const useRuns = read('../composables/useRuns.ts')

test('the node panel has publishMode, publishKeys and publishCompact', () => {
  assert.match(panel, /node\.data\.publishMode \?\? 'replace'/)
  assert.match(panel, /emit\('update', \{ publishKeys: cur \}\)/)
  assert.match(panel, /node\.data\.publishCompact/)
  assert.match(panel, /pubWriteModeHelp/)
  assert.match(panel, /capabilities\/write-modes/)
})

test('append and delete_insert lock Overwrite on', () => {
  assert.match(panel, /const publishLocked = computed/)
  assert.match(panel, /:disabled="publishLocked"/)
  assert.match(panel, /pubOverwriteLocked/)
})

test('the flow editor sends mode, keys and compact', () => {
  assert.match(editor, /mode: d\.publishMode \?\? 'replace'/)
  assert.match(editor, /keys: d\.publishMode === 'delete_insert' \? \(d\.publishKeys \?\? \[\]\) : \[\]/)
  assert.match(editor, /compact: d\.publishMode && d\.publishMode !== 'replace' \? !!d\.publishCompact : false/)
  assert.match(editor, /flowEditor\.destPubDeleteInsert/)
  assert.match(useRuns, /compact\?: boolean/)
})

test('the runs page shows the notes of a flow run too', () => {
  assert.match(runs, /!g\.head\.kind \|\| g\.head\.kind === 'flow'/)
})

for (const lang of ['it', 'en', 'fr', 'de', 'es']) {
  test(`the ${lang} messages carry the publish-mode keys`, () => {
    const src = read(`../i18n/locales/${lang}.gen.ts`)
    for (const k of ['pubModeReplace', 'pubModeAppend', 'pubModeDeleteInsert', 'pubWriteModeHelp', 'pubOverwriteLocked', 'pubCompactLabel', 'pubCompactHelp', 'destPubAppend', 'destPubDeleteInsert', 'destPubCompact']) {
      assert.match(src, new RegExp(`"${k}":`), `${lang}: ${k}`)
    }
  })
}
