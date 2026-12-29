// Run: npm test
// The flow's «save memory» option: how it is read and written in the definition, the places of the
// editor that carry it (the canvas, the history, the assistant, the runs) and its switch.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const { readFlowOptions, writeFlowOptions, ignoresSaveMemory } = await import('../composables/flowOptions.ts')

const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8')
const editor = read('../components/FlowEditor.vue')
const toolbar = read('../components/ui/Toolbar.vue')
const options = read('../components/ui/FlowOptions.vue')

test('a flow without the option is written as before; with it, «options» says so', () => {
  assert.equal(writeFlowOptions(readFlowOptions({ nodes: [] })), undefined)
  assert.equal(writeFlowOptions(readFlowOptions({ options: {} })), undefined)
  assert.equal(writeFlowOptions(readFlowOptions({ options: { save_memory: false } })), undefined)
  assert.deepEqual(writeFlowOptions(readFlowOptions({ options: { save_memory: true } })), { save_memory: true })
  assert.equal(readFlowOptions({ options: { save_memory: 'yes' } }).saveMemory, false)
  assert.equal(readFlowOptions({ options: [true] }).saveMemory, false)
})

test('options this version does not know are kept, with the option on or off', () => {
  const kept = readFlowOptions({ options: { save_memory: true, later: 2 } })
  assert.deepEqual(writeFlowOptions(kept), { later: 2, save_memory: true })
  assert.deepEqual(writeFlowOptions({ ...kept, saveMemory: false }), { later: 2 })
})

test('chDB and BigQuery ignore it, the others do not', () => {
  for (const e of ['chdb', 'bigquery']) assert.equal(ignoresSaveMemory(e), true)
  for (const e of ['polars', 'duckdb', 'clickhouse', 'clickhouse:second']) assert.equal(ignoresSaveMemory(e), false)
})

test('the canvas writes it and reads it, and the canvas keeps its own when the assistant proposes a change', () => {
  assert.match(editor, /options: writeFlowOptions\(\{ saveMemory: saveMemory\.value, others: otherOptions \}\)/)
  assert.match(editor, /const options = readFlowOptions\(def\)[^\n]*\n\s*saveMemory\.value = options\.saveMemory\n\s*otherOptions = options\.others/)
  assert.match(editor, /def\.options = writeFlowOptions\([^\n]*\n\s*applyDefinition\(def, true\)/)
})

test('the runs send the canvas\'s value; the flow never saved only when it is on', () => {
  assert.equal(editor.match(/save_memory: saveMemory\.value,/g).length, 3) // run, run per output, trial e-mail
  assert.match(editor, /\.\.\.\(saveMemory\.value \? \{ save_memory: true \} : \{\}\)/)
})

test('the switch is in the editor\'s bar, shut to whoever cannot change the flow', () => {
  assert.match(toolbar, /<FlowOptions[^>]*@update:save-memory="emit\('update:saveMemory', \$event\)"/s)
  assert.match(editor, /@update:save-memory="saveMemory = \$event"/)
  assert.match(editor, /:options-locked="observerOnly \|\| gitManaged \|\| opening !== 'ready'"/)
  assert.match(options, /role="switch"/)
  assert.match(options, /:disabled="readOnly"/)
  assert.match(options, /:aria-expanded="open"/)
  assert.match(options, /e\.key !== 'Escape'/)
  assert.match(options, /button\.value\?\.focus\(\)/)
})

test('what the button is called contains what it shows, in every language', () => {
  for (const lang of ['it', 'en', 'de', 'es', 'fr']) {
    const said = JSON.parse(`{${read(`../i18n/locales/${lang}.gen.ts`).match(/"flowOptions": \{[^}]*\{engine\}[^}]*\}/)[0]}}`).flowOptions
    assert.ok(said.titleOn.toLowerCase().includes(said.saveMemory.toLowerCase()), lang)
  }
})
