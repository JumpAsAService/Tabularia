// What changes in a code, seen in the code (composables/textDiffLight.ts): the differences as an
// editor shows them, the edits that write a text without taking the undo or the scroll away, and
// the places of the editors that rest on them. Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { readFileSync } from 'node:fs'

register('./alias-hooks.mjs', import.meta.url)
const { lineDiff } = await import('../composables/lineDiff.ts')
const { diffBlocks, lineEdits, mostlyChanged, sharedLines, firstDiffering, writeText } = await import('../composables/textDiffLight.ts')
const read = (path) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8')

/** Applies edits as an editor does: all at once, on the text as it was. */
function applied(text, edits) {
  const lines = text.split(/\r\n|\n/)
  const eol = text.includes('\r\n') ? '\r\n' : '\n'
  const at = (l, c) => lines.slice(0, l - 1).reduce((n, x) => n + x.length + 1, 0) + c - 1
  let flat = lines.join('\n')
  const spans = edits.map((e) => ({ from: at(e.range.startLineNumber, e.range.startColumn), to: at(e.range.endLineNumber, e.range.endColumn), text: e.text }))
  for (const s of spans) assert.ok(s.from <= s.to && s.to <= flat.length, 'inside the text')
  for (let i = 1; i < spans.length; i++) assert.ok(spans[i - 1].to <= spans[i].from, 'one after the other')
  for (const s of spans.reverse()) flat = flat.slice(0, s.from) + s.text + flat.slice(s.to)
  return flat.replaceAll('\n', eol)
}

test('a difference is one block: what is gone, what has come, and the line it comes after', () => {
  const d = lineDiff('a\nb\nc\nd', 'a\nB\nB2\nc\nd\ne')
  assert.deepEqual(diffBlocks(d), [
    { before: 1, after: 1, gone: [2], come: [2, 3] },
    { before: 4, after: 5, gone: [], come: [6] },
  ])
  assert.deepEqual(diffBlocks(lineDiff('x\na', 'a')), [{ before: 0, after: 0, gone: [1], come: [] }])
  assert.deepEqual(diffBlocks(lineDiff('a', 'a')), [])
  assert.deepEqual([...sharedLines(d)], [[1, 1], [3, 4], [4, 5]])
})

test('the edits make the other text, and touch only what changes', () => {
  const texts = ['', 'a', 'a\n', '\n', '\n\n', 'a\nb', 'b\na', 'a\nb\nc', 'c', 'x\na\nb\nc\n', 'a\nc', 'b\nc', 'a\n\nb\n\n', 'b\nb\na\nb', 'z\ny\nx\nw']
  for (const from of texts) for (const to of texts) assert.equal(applied(from, lineEdits(from, to)), to, JSON.stringify([from, to]))
  // any two texts of few different lines: the hardest to tell apart
  let seed = 7
  const next = (n) => (seed = (seed * 1103515245 + 12345) % 2147483648) % n
  const some = () => Array.from({ length: next(9) }, () => 'abcd '[next(5)].trim()).join('\n')
  for (let i = 0; i < 2000; i++) { const a = some(); const b = some(); assert.equal(applied(a, lineEdits(a, b)), b, JSON.stringify([a, b])) }
  const long = Array.from({ length: 50 }, (_, i) => `line ${i}`)
  const after = [...long]; after[30] = 'changed'
  assert.deepEqual(lineEdits(long.join('\n'), after.join('\n')), [
    { range: { startLineNumber: 31, startColumn: 1, endLineNumber: 31, endColumn: 8 }, text: 'changed' }])
})

test('a text written from outside is one step of the undo, and the text asked for whatever its line ends', () => {
  const steps = []
  const model = {
    value: 'a\nb\nc',
    getValue() { return this.value },
    getFullModelRange: () => 'whole',
    pushStackElement: () => steps.push('stop'),
    pushEditOperations(_, edits) { steps.push('edit'); this.value = edits[0].range === 'whole' ? edits[0].text : applied(this.value, edits) },
  }
  writeText(model, 'a\nX\nc')
  assert.equal(model.value, 'a\nX\nc')
  assert.deepEqual(steps, ['stop', 'edit', 'stop'])
  writeText(model, 'a\rX\nd')
  assert.equal(model.value.replace(/\r/g, '\n'), 'a\nX\nd')
})

test('a long text mostly changed is marked in the margin alone, a short one is tinted', () => {
  const body = (tag, n) => Array.from({ length: n }, (_, i) => `${tag}${i}`).join('\n')
  assert.equal(mostlyChanged(lineDiff(body('a', 60), body('b', 60))), true)
  assert.equal(mostlyChanged(lineDiff(body('a', 5), body('b', 5))), false)
  assert.equal(mostlyChanged(lineDiff(body('a', 200), body('a', 150))), false)
})

test('a rewrite too long to compare says so', () => {
  const body = (tag) => Array.from({ length: 2100 }, (_, i) => `${tag}${i}`).join('\n')
  assert.equal(lineDiff(body('a'), body('b')).whole, true)
  assert.equal('whole' in lineDiff('a', 'b'), false)
})

test('a version opens on the file that runs when it differs, else on the first that does', () => {
  const files = (o) => Object.entries(o).map(([path, content]) => ({ path, content }))
  const own = files({ 'main.py': '1', 'lib/a.py': '1', 'lib/b.py': '1' })
  assert.equal(firstDiffering(files({ 'main.py': '2', 'lib/a.py': '2', 'lib/b.py': '1' }), own, 'main.py'), 'main.py')
  assert.equal(firstDiffering(files({ 'main.py': '1', 'lib/b.py': '2', 'lib/a.py': '2' }), own, 'main.py'), 'lib/a.py')
  assert.equal(firstDiffering(files({ 'main.py': '1', 'new.py': '' }), own, 'main.py'), 'new.py')
  assert.equal(firstDiffering(own, own, 'main.py'), undefined)
  // «the same as your text» is said of a script of one file only
  assert.match(read('components/scripting/DiffStrip.vue'), /file \? 'codeDiff\.sameFile' : 'codeDiff\.same'/)
})

test('the error of a run marks the text that was sent, not the one there now', () => {
  const editor = read('components/sql/SqlEditor.vue')
  assert.match(editor, /sent = \{ text: runText\(\), line: from, model, version: model\.getVersionId\(\) \}/)
  // two models never typed in have the same version number
  assert.match(editor, /model !== sent\.model \|\| model\.getVersionId\(\) !== sent\.version\) return/)
})

test('beside the versions the code brings its result along', () => {
  const page = read('pages/sql-script.vue')
  const desk = page.slice(page.indexOf('<div ref="desk"'), page.indexOf('</section>', page.indexOf('<div ref="desk"')))
  assert.match(desk, /class="card result"/)
  assert.match(page, /\.desk\.beside \{[^}]*max-height: calc\(100vh - 86px\)/)
})

test('one\'s own SQL waits in its own model while a version is looked at, with its undo and its scroll', () => {
  const editor = read('components/sql/SqlEditor.vue')
  assert.doesNotMatch(editor, /setValue\(/)
  assert.match(editor, /model: own,/)
  assert.match(editor, /if \(!before\) ownView = editor\.saveViewState\(\)/)
  assert.match(editor, /if \(ownView\) editor\.restoreViewState\(ownView\)/)
  // what is typed goes to the page only from one's own text, never from a version
  assert.match(editor, /if \(editor!\.getModel\(\) !== own\) return/)
  // «Run» and the export take what is in the editor: the version looked at is the text of its model
  assert.match(editor, /editor\.setModel\(model\)/)
  const page = read('pages/sql-script.vue')
  assert.match(page, /v-model="sql"/)
  assert.match(page, /:version="viewing"/)
  // a late answer is not shown over what was asked for after it
  assert.match(page, /if \(mine !== looks\) return/)
})

test('the script editor writes a proposal as edits, and finds each file where it was left', () => {
  const editor = read('components/scripting/ScriptEditor.vue')
  assert.match(editor, /writeText\(model, c\.content\)/)
  assert.doesNotMatch(editor, /range: model\.getFullModelRange\(\)/)
  assert.match(editor, /views\.set\(at, editor\.value\.saveViewState\(\)\)/)
  for (const page of ['pages/script.vue', 'pages/notebook.vue']) assert.match(read(page), /:compare="viewing \? /, page)
})

test('the marks are read without colours, and the light is still without motion', () => {
  const css = read('assets/diff-light.css')
  assert.match(css, /\.dl-plus::before \{ content: '\+'/)
  assert.match(css, /\.dl-minus::before \{ content: '−'/)
  assert.match(css, /@media \(prefers-reduced-motion: no-preference\) \{\s+\[data-dl-lit\]/)
  assert.match(read('composables/textDiffLight.ts'), /if \(!byHand\(\)\) return/)
  const keys = (l) => [...read(`i18n/locales/${l}.code.ts`).matchAll(/^ {4}(\w+):/gm)].map((m) => m[1])
  for (const l of ['it', 'fr', 'de', 'es']) assert.deepEqual(keys(l), keys('en'), l)
})
