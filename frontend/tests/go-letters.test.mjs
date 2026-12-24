// «g», then a pause: when the bar shows the letters, for how long, and that who types in one go never
// meets them. Without a browser: the rules of composables/goLetters.ts, on a clock of the test's.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const G = await import('../composables/goLetters.ts')
const K = await import('../composables/appKeys.ts')
const read = (p) => readFileSync(new URL(`../${p}`, import.meta.url), 'utf8')

/** A wait with a bar on the page, on a clock moved by hand. */
function wait(t, bar = true) {
  t.mock.timers.enable({ apis: ['setTimeout'] })
  const w = G.goLetterWait()
  return { ...w, left: bar ? w.bar() : () => {}, pass: (ms) => t.mock.timers.tick(ms) }
}

test('the letters come after a pause, and leave when the wait is over', (t) => {
  const w = wait(t)
  w.start(1000)
  w.pass(G.LETTERS_AFTER_MS - 1)
  assert.equal(w.shown.value, false)
  assert.equal(w.patience(), K.SEQUENCE_MS)
  w.pass(1)
  assert.equal(w.shown.value, true)
  assert.equal(w.since(), 1000)
  assert.equal(w.patience(), G.LETTERS_STAY_MS) // time to read them: longer than who knows them needs
  w.pass(G.LETTERS_STAY_MS - G.LETTERS_AFTER_MS - 1)
  assert.equal(w.shown.value, true)
  w.pass(1)
  assert.equal(w.shown.value, false)
  assert.equal(w.since(), null)
})

test('typed in one go nothing is shown, not even later', (t) => {
  const w = wait(t)
  w.start(1000)
  w.pass(120)
  w.choose('f')
  assert.equal(w.lit.value, null)
  assert.equal(w.since(), null)
  w.pass(10_000)
  assert.equal(w.shown.value, false)
})

test('the letter pressed lights for an instant, and no key waits for it', (t) => {
  const w = wait(t)
  w.start(1000)
  w.pass(500)
  w.choose('f')
  assert.equal(w.lit.value, 'f')
  assert.equal(w.since(), null) // the next key is already another one
  w.pass(G.LETTER_LIT_MS)
  assert.equal(w.shown.value, false)
  assert.equal(w.lit.value, null)
})

test('with no bar on the page the wait stays the short one', (t) => {
  const w = wait(t, false)
  w.start(1000)
  w.pass(1000)
  assert.equal(w.shown.value, false)
  assert.equal(w.patience(), K.SEQUENCE_MS)
})

test('a bar that goes takes the letters with it', (t) => {
  const w = wait(t)
  w.start(1000)
  w.pass(500)
  w.left()
  assert.equal(w.shown.value, false)
  assert.equal(w.since(), null)
})

test('«g» held down goes on waiting, and a letter still counts while the letters are in sight', () => {
  const all = K.visibleSections({ scripting: true, observe: true })
  assert.deepEqual(K.appKey({ key: 'g', repeat: true }, 1000, 1500, all), { act: 'swallow', pending: true })
  assert.equal(K.appKey({ key: 'g' }, 1000, 1500, all).pending, false) // pressed again: no more
  assert.equal(K.appKey({ key: 'f' }, 1000, 5000, all).act, null)
  assert.equal(K.appKey({ key: 'f' }, 1000, 5000, all, G.LETTERS_STAY_MS).act, 'goto')
})

test('a crowded bar: what is scrolled out of it has its letter elsewhere', () => {
  const bar = { left: 100, right: 500, top: 0, bottom: 50 }
  const icon = (left) => ({ left, right: left + 14, top: 18, bottom: 32 })
  assert.equal(G.letterInSight(icon(120), bar), true)
  assert.equal(G.letterInSight(icon(495), bar), false)
  assert.equal(G.letterInSight(icon(90), bar), false)
})

test('the lists hang from their menus, inside the window and off each other', () => {
  assert.deepEqual(G.hangLists([100, 400], [150, 150], 1000), [100, 400])
  assert.deepEqual(G.hangLists([100, 950], [150, 150], 1000), [100, 842]) // not past the edge
  assert.deepEqual(G.hangLists([700, 800], [150, 150], 1000), [642, 800]) // not over the next
  assert.deepEqual(G.hangLists([200], [390], 400), [8]) // a window too narrow for it
})

test('the letters are for the eye: the list of the keys says them to a screen reader', () => {
  const layer = read('components/ui/GoLetters.vue')
  assert.match(layer, /class="go-layer" aria-hidden="true"/)
  assert.match(layer, /\.go-layer \{[^}]*pointer-events: none/)
  assert.match(layer, /prefers-reduced-motion: reduce\) \{ \.go-enter-from \{ transform: none; \} \}/)
})
