import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { GHOST_LINES, ghostFont, ghostHang, ghostLines, ghostParts, handOverGhost } from '../composables/codeGhost.ts'

test('a wrapped line goes on under its own indent', () => {
  assert.equal(ghostHang('SELECT 1', 2), 0)
  assert.equal(ghostHang('    x', 4), 4)
  assert.equal(ghostHang('\tx', 4), 4)
  assert.equal(ghostHang('  \tx', 4), 4)
})

test('a line is cut where the editor may wrap it, and nothing of it is lost', () => {
  const line = 'SUM(ricavo) AS r, a.b FROM "t"'
  assert.deepEqual(ghostParts(line), ['SUM', '(ricavo)', ' ', 'AS ', 'r,', ' ', 'a.', 'b ', 'FROM ', '"t"'])
  assert.equal(ghostParts(line).join(''), line)
})

test('the ghost takes the font and line height Monaco takes on each system', () => {
  assert.equal(ghostFont('Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)').lineHeight, '20px')
  assert.match(ghostFont('Mozilla/5.0 (Windows NT 10.0; Win64)').fontFamily, /^Consolas/)
  assert.match(ghostFont('Mozilla/5.0 (X11; Linux x86_64)').fontFamily, /Droid Sans Mono/)
})

test('the lines of the text, the head of a very long one', () => {
  assert.deepEqual(ghostLines('a\r\nb\n\nc'), ['a', 'b', '', 'c'])
  assert.equal(ghostLines('x\n'.repeat(5000)).length, GHOST_LINES)
})

test('what was done with the ghost goes on in the editor', () => {
  const done = []
  const editor = { setSelection: (s) => done.push(['select', s]), setScrollPosition: (p) => done.push(['scroll', p]), focus: () => done.push(['focus']) }
  handOverGhost(editor, undefined)
  handOverGhost(editor, { top: 0, left: 0, focused: false, selection: null })
  assert.deepEqual(done, [])
  handOverGhost(editor, { top: 36, left: 0, focused: true, selection: { from: { lineNumber: 2, column: 1 }, to: { lineNumber: 3, column: 5 } } })
  assert.deepEqual(done, [
    ['select', { selectionStartLineNumber: 2, selectionStartColumn: 1, positionLineNumber: 3, positionColumn: 5 }],
    ['scroll', { scrollTop: 36, scrollLeft: 0 }],
    ['focus'],
  ])
})

test('the editors show the code at once and do not wait for the suggestions', () => {
  const read = (f) => readFileSync(new URL(`../${f}`, import.meta.url), 'utf8')
  for (const f of ['components/sql/SqlEditor.vue', 'components/scripting/ScriptEditor.vue', 'pages/sql-script.vue']) {
    assert.match(read(f), /<CodeGhost|h\(CodeGhost/, f)
  }
  const editor = read('components/scripting/ScriptEditor.vue')
  assert.doesNotMatch(editor, /Promise\.all\(\[loadMonaco\(\)/)
  assert.match(read('composables/useMonaco.ts'), /saveData/)
})

import { carryGhost, ghostRun, ghostSelectedText, takeGhost } from '../composables/codeGhost.ts'

const lines = (a, b, c = 1, d = 1) => ({ from: { lineNumber: a, column: c }, to: { lineNumber: b, column: d } })
const key = (over) => ({ key: 'Enter', ctrlKey: true, metaKey: false, preventDefault() {}, ...over })

test('only the code selected is run, whichever way it was selected', () => {
  const sql = 'SELECT a,\n       b\r\nFROM t\nWHERE a > 1'
  assert.equal(ghostSelectedText(sql, lines(2, 4)), '       b\r\nFROM t\n')
  assert.equal(ghostSelectedText(sql, lines(4, 2)), '       b\r\nFROM t\n')
  assert.equal(ghostSelectedText(sql, null), '')
  assert.equal(ghostRun(key(), sql, null), sql)
  assert.equal(ghostRun(key(), sql, lines(3, 3, 1, 5)), 'FROM')
  assert.equal(ghostRun(key({ ctrlKey: false }), sql, null), null)
  assert.equal(ghostRun(key({ key: 'a' }), sql, null), null)
})

test('what was done in the first ghost is taken once by the second', () => {
  const was = { top: 4, left: 0, focused: true, selection: null }
  carryGhost(was)
  assert.equal(takeGhost(), was)
  assert.equal(takeGhost(), undefined)
})

test('the code never stands for the page, and a failed re-read closes no editor', () => {
  const read = (f) => readFileSync(new URL(`../${f}`, import.meta.url), 'utf8')
  assert.doesNotMatch(read('components/sql/SqlEditor.vue'), /window\.getSelection/)
  assert.match(read('components/ui/CodeGhost.vue'), /selectAll/)
  assert.match(read('composables/useScripting.ts'), /editorLoading = null; return editorState\.value \}/)
  const show = read('components/scripting/ScriptEditor.vue').split('function show(path: string) {')[1]
  assert.ok(show.indexOf('current.value = path') < show.indexOf('if (!editor.value) return'))
})
