// Into a node and back (composables/useNodeEnter.ts, firstField.ts, components/ui/NodeEnterBack.vue): the focus does
// not wait for the view, Esc is taken after whoever has something open, and a key animates nothing.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { readFileSync } from 'node:fs'

register('./alias-hooks.mjs', import.meta.url)
const { firstField } = await import('../composables/firstField.ts')
const read = (path) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8')

const field = (name, { off = false, hidden = false } = {}) => ({ name, matches: () => off, closest: () => null, getClientRects: () => (hidden ? [] : [1]) })
/** `list`: where in the form a list of columns still loads, counted in fields. */
const panel = (fields, form, list = -1) => ({
  querySelectorAll: () => [...fields, ...(form ?? [])],
  querySelector: () => (form ? { querySelectorAll: () => form, querySelector: () => (list < 0 ? null : { compareDocumentPosition: (f) => (form.indexOf(f) >= list ? 4 : 2) }) } : null),
})
const first = (...of) => { const { field: f, coming } = firstField(panel(...of)); return [f?.name ?? null, coming] }

test('one writes in the first field of the form, not in the kind of the node, that is chosen already', () => {
  assert.deepEqual(first([field('type')], [field('off', { off: true }), field('folded', { hidden: true }), field('column'), field('value')]), ['column', false])
  assert.deepEqual(first([field('type')], []), ['type', false], 'a step without parameters')
  assert.deepEqual(first([field('name')]), ['name', false], 'an Output has no such form')
  assert.deepEqual(first([field('name', { off: true })]), [null, false], 'nothing to write in: a flow only to read')
  assert.deepEqual(firstField(null), { field: null, coming: false })
})
test('columns still on their way are waited for only when they are the first field', () => {
  const how = field('how'), keys = field('keys')
  assert.deepEqual(first([field('type')], [how, keys], 1), ['how', false])
  assert.deepEqual(first([field('type')], [how, keys], 0), ['how', true])
})

const code = read('composables/useNodeEnter.ts')
const part = (from, to) => { const a = code.indexOf(from); assert.ok(a >= 0, from); return code.slice(a, code.indexOf(to, a)) }

test('the focus goes to the field without waiting for the view, and not from under someone who has gone elsewhere', () => {
  const enter = part('function enter(', 'function enterByKey')
  assert.doesNotMatch(enter, /await|\.then|setTimeout/)
  assert.match(enter, /camera\.goTo\([^\n]+ENTER_MS, easeOut\)/)
  assert.match(enter, /write\(id\)/)
  // whoever goes in or comes back is not taken away by the next step of a run
  for (const f of [enter, part('function enterByKey(', '/** The focus to the first field'), part('function leave(', 'function forget(')]) assert.match(f, /camera\.stay\(\)[\s\S]*camera\.goTo\(/)
  assert.match(part('function write(', '/** Back to the view'), /if \(at !== held && at !== document\.body\) return/)
  assert.match(code, /ENTER_MS = 320/)
  assert.match(code, /LEAVE_MS = 260/)
})

test('from the keyboard nothing is animated, and the view moves only when the node is out of it', () => {
  const byKey = part('function enterByKey(', '/** The focus to the first field')
  assert.match(byKey, /const out = !camera\.seen\(box\)/)
  assert.match(byKey, /if \(out\) void camera\.goTo\([^\n]+, 0\)/)
  assert.doesNotMatch(byKey, /stand\(/)
  assert.match(code, /camera\.goTo\(was\.back, was\.quick \? 0 : LEAVE_MS, easeOut\)/)
  const key = part('function key(', 'flow.onNodeDoubleClick')
  for (const m of ['ctrlKey', 'metaKey', 'altKey', 'shiftKey', 'repeat']) assert.match(key, new RegExp(`e\\.${m}`), m)
})

test('Esc is for here after what is open, and after the preview being computed', () => {
  const escape = part('function escape(', '/** Enter on the node')
  assert.match(escape, /e\.defaultPrevented \|\| e\.isComposing/)
  assert.match(escape, /\.nokey, \[role="dialog"\], \[role="menu"\], \[aria-expanded="true"\]/)
  assert.match(escape, /!\(onCanvas && !busy\)/)
  // from the table too: the button that says «Esc» is still on the canvas
  assert.match(escape, /closest\('\.canvas, \.grid'\)/)
  const editor = read('components/FlowEditor.vue')
  const keys = editor.slice(editor.indexOf('function onKeydown('))
  assert.ok(keys.indexOf('nodeEnter.escape(') < keys.indexOf('if (typingInAField()'), 'a field of the panel is one that types')
  assert.match(editor, /nodeEnter\.escape\(e, !!computingNodeId\.value\)/)
  assert.match(editor, /:zoom-on-double-click="false"/)
})

test('the view there was is kept from one node to the next; a note keeps its double click', () => {
  // the double click chooses the next node first, and that leaves the one before: the way back is not lost with it
  assert.match(code, /entered\.value\?\.back \?\? \(left && same\(left\.at, now\) \? left\.back : \{ \.\.\.now \}\)/)
  assert.equal(code.match(/backFrom\(now\)/g).length, 2)
  assert.match(code, /n\.type !== 'comment'/)
  // the others are 0.6: still read, still to be chosen
  const css = read('components/ui/NodeEnterBack.vue')
  assert.match(css, /\{ opacity: 0\.6; \}/)
  assert.match(css, /prefers-reduced-motion: no-preference/)
})

test('its words are in every language', async () => {
  for (const l of ['it', 'en', 'fr', 'de', 'es']) {
    const { nodeEnter } = (await import(`../i18n/locales/${l}.camera.ts`)).default
    assert.deepEqual(Object.keys(nodeEnter), ['back', 'enter', 'leave'], l)
  }
})
