// A press of the pointer opens a motion and a key does not (composables/lastPress.ts), and the
// places that use it: Explore's folders and rows, the preview's «Expand», a publication, two nodes
// joined, the mark of the sign-in.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { readFileSync } from 'node:fs'

register('./alias-hooks.mjs', import.meta.url)
const on = {}
let calm = false
globalThis.window = { addEventListener: (type, f) => { on[type] = f }, matchMedia: () => ({ matches: calm }) }
const { motionPress } = await import('../composables/lastPress.ts')
const { spotsOf, shifts } = await import('../composables/boardSlide.ts')
const read = (path) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8')

test('a press counts, a key takes it back, reduced motion has none', () => {
  assert.equal(motionPress(), null)
  on.pointerdown({ clientX: 3, clientY: 4 })
  assert.equal(motionPress().x, 3)
  calm = true; assert.equal(motionPress(), null); calm = false
  on.keydown()
  assert.equal(motionPress(), null)
})

test('Explore’s rows are told by their key, and the ones under a deleted row go up', () => {
  const row = (key, top) => ({ dataset: { key }, getBoundingClientRect: () => ({ left: 0, top }) })
  const sheet = (rows) => ({ getBoundingClientRect: () => ({ left: 0, top: 100 }), querySelectorAll: () => rows })
  const before = spotsOf(sheet([row('flow-1', 100), row('flow-2', 140), row('flow-3', 180)]), '[data-key]')
  const after = spotsOf(sheet([row('flow-1', 100), row('flow-3', 140)]), '[data-key]')
  assert.deepEqual([...shifts(before, after)], [['flow-3', { x: 0, y: 40 }]])
})

test('every kind of object that is moved or deleted in Explore closes its gap', () => {
  const s = read('components/ProjectBrowser.vue')
  const body = (name, next) => s.slice(s.indexOf(`async function ${name}(`), s.indexOf(next, s.indexOf(`async function ${name}(`)))
  // a move takes the row off before the server answers, and puts it back if it says no
  const move = body('moveRow', '// rename in place')
  assert.match(move, /rowMotion\(\)\n[\s\S]*optimistic\(key, \{ leftFolder: currentId\.value \}/)
  assert.match(move, /refusing: rowMotion/)
  for (const [name, next] of [['deleteRow', '\n}\n']]) {
    const b = body(name, next)
    const lists = b.match(/^ {6}\w+\.value = \w+\.value\.(filter|map)|^ {4}\w+\.value = \w+\.value\.filter/gm).length
    assert.equal(b.match(/rowMotion\(\)/g).length, lists, name)
  }
  assert.match(s, /@after-leave="closeUp"/)
  // not at the next tick from rowMotion(): it runs before the list changes, and that tick comes before the page does
  assert.match(s, /watch\(visibleRows, \(\) => \{\n  if \(filtered && sheet\.value\) moveRows\([^\n]*\n  else closeUp\(\)\n  filtered = null\n\}, \{ flush: 'post' \}\)/)
})

test('a folder shows which way it lies only for a press, and once', () => {
  const s = read('components/ProjectBrowser.vue')
  assert.match(s, /if \(id !== currentId\.value && motionPress\(\)\) way = /)
  const f = s.slice(s.indexOf('function comeIn()'), s.indexOf('function folderOfRoute()'))
  assert.match(f, /way = 0\n\}/)
})

test('the preview grows only from its button, never under the hand', () => {
  const s = read('components/FlowEditor.vue')
  assert.equal(s.match(/gridGrows\.value = true/g).length, 1)
  assert.match(s, /function toggleGridExpanded\(\) \{\n  if \(motionPress\(\)\) \{/)
})

test('a flow found published wears no tick; the light of a connection is on the new edge alone', () => {
  const s = read('components/FlowEditor.vue')
  assert.equal(s.match(/justPublished\.value = true/g).length, 1)
  assert.ok(s.indexOf('justPublished.value = true') > s.indexOf('async function confirmPublish'))
  const f = s.slice(s.indexOf('function linkNodes('), s.indexOf('function autolinkRefreshToSource'))
  assert.match(f, /const id = `e-\$\{source\}-\$\{targetHandle \|\| 'left'\}-\$\{target\}`[\s\S]{0,1500}waveAlong\(getEdges\.value\.filter\(\(e\) => e\.id === id\)/)
})

test('the mark leaves only once the sign-in went well, before the page changes', () => {
  const s = read('pages/login.vue')
  assert.match(s, /else await login\(email\.value, password\.value\)\n    leaveBrand\(card\.value\)\n    await navigateTo\('\/'\)/)
  assert.match(read('composables/brandFlight.ts'), /prefers-reduced-motion/)
})
