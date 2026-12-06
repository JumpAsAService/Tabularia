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

test('the key type check is anchored at the start of the type', () => {
  assert.ok(panel.includes('/^(float|double|real|list|array|struct|map|object)/i'))
  assert.ok(panel.includes('/\\[\\]$/'))
  assert.ok(!panel.includes('/float|double|real|list'))
})

test('a key no longer among the columns stays visible and can be unticked', () => {
  assert.match(panel, /function keyChoices\(/)
  assert.match(panel, /nodePanel\.keyGone/)
  assert.match(panel, /nodePanel\.keyUnfitShort/)
  assert.match(panel, /nodePanel\.keysNoColumns/)
  // disabled only when unfit AND not ticked
  assert.match(panel, /:disabled="keyUnfit\(c\.dtype\) && !\(node\.data\.keys \?\? \[\]\)\.includes\(c\.name\)"/)
  assert.match(panel, /:disabled="keyUnfit\(c\.dtype\) && !\(node\.data\.publishKeys \?\? \[\]\)\.includes\(c\.name\)"/)
  assert.equal((panel.match(/<fieldset class="keysfs">/g) ?? []).length, 2)
})

test('no HelpMark sits inside a label', () => {
  const lines = panel.split('\n')
  lines.forEach((l, i) => {
    if (l.includes('<HelpMark')) {
      assert.ok(!/<label\b[^>]*>(?!.*<\/label>)/.test(l), `line ${i + 1}`)
      // the line above must not open a label that is still unclosed
      assert.ok(!/<label\b[^>]*>[^<]*$/.test(lines[i - 1] ?? ''), `line ${i + 1}: label open above`)
    }
  })
  assert.match(panel, /nodePanel\.pubCompactHelpLabel/)
})

test('describeOutput blocks a database delete_insert without keys', () => {
  const body = editor.slice(editor.indexOf('function describeOutput'))
  assert.match(body, /d\.mode === 'delete_insert' && !\(d\.keys \?\? \[\]\)\.length\) error = t\('nodePanel\.keysNeeded'\)/)
})

for (const lang of ['it', 'en', 'fr', 'de', 'es']) {
  test(`the ${lang} messages carry the key-column accessibility keys`, () => {
    const src = read(`../i18n/locales/${lang}.gen.ts`)
    for (const k of ['keyGone', 'keyUnfitShort', 'keysNoColumns', 'pubCompactHelpLabel']) {
      assert.match(src, new RegExp(`"${k}":`), `${lang}: ${k}`)
    }
    assert.equal((src.match(/"keyGone":/g) ?? []).length, 2, `${lang}: keyGone in both namespaces`)
  })
}
