// Run: npm test
// The database Output's third write mode, delete_insert, and the key columns it needs.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8')
const panel = read('../components/ui/NodePanel.vue')
const editor = read('../components/FlowEditor.vue')

test('the node panel offers delete_insert and the key columns', () => {
  assert.match(panel, /value: 'delete_insert'/)
  assert.match(panel, /function toggleKey\(/)
  assert.match(panel, /emit\('update', \{ keys: cur \}\)/)
  assert.match(panel, /node\.data\.mode === 'delete_insert'/)
  assert.match(panel, /capabilities\/write-modes/)
})

test('the flow editor sends the keys and summarises the mode', () => {
  assert.match(editor, /keys: d\.mode === 'delete_insert' \? \(d\.keys \?\? \[\]\) : \[\]/)
  assert.match(editor, /flowEditor\.destModeDeleteInsert/)
})

for (const lang of ['it', 'en', 'fr', 'de', 'es']) {
  test(`the ${lang} messages carry the write-mode keys`, () => {
    const src = read(`../i18n/locales/${lang}.gen.ts`)
    for (const k of ['modeDeleteInsert', 'keysLabel', 'keysHint', 'keysNeeded', 'keyUnfit', 'writeModeHelp', 'writeModeHelpLabel', 'destModeDeleteInsert']) {
      assert.match(src, new RegExp(`"${k}":`), `${lang}: ${k}`)
    }
  })
}

test('the Output node on the canvas says a delete and insert, for a table and for a datasource', () => {
  const node = readFileSync(new URL('../components/nodes/OutputNode.vue', import.meta.url), 'utf8')
  assert.match(node, /d\.mode === 'delete_insert' \? t\('outputNode\.modeDeleteInsert'/)
  assert.match(node, /d\.publishMode === 'delete_insert' \? t\('outputNode\.modeDeleteInsert'/)
  for (const lang of ['it', 'en', 'fr', 'de', 'es']) {
    const text = readFileSync(new URL(`../i18n/locales/${lang}.ts`, import.meta.url), 'utf8')
    assert.match(text, /modeDeleteInsert: '[^']*\{keys\}[^']*'/, lang)
  }
})
