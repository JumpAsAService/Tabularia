// The assistants' live conversation: following the answer only for who is at its end, and the
// seconds of a running step.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { distanceFromBottom, isEndKey, stillStuck, STICK_PX } from '../composables/useStickToBottom.ts'

const read = (p) => readFileSync(new URL(`../${p}`, import.meta.url), 'utf8')
const box = (scrollTop) => ({ scrollTop, scrollHeight: 1000, clientHeight: 400 })

test('the view follows at the end, and lets go as soon as the reader goes up', () => {
  assert.equal(distanceFromBottom(box(600)), 0)
  assert.equal(stillStuck(box(600), 600, true), true)
  // a few pixels up, inside the «near the end» band: already let go, or a slow trackpad is pulled back
  assert.equal(stillStuck(box(590), 600, true), false)
  assert.equal(stillStuck(box(200), 600, true), false)
})

test('coming down near the end takes hold again, further up does not', () => {
  assert.equal(stillStuck(box(600 - STICK_PX + 1), 300, false), true)
  assert.equal(stillStuck(box(600 - STICK_PX), 300, false), false)
  // still following while the answer grows below: the reader has not moved
  assert.equal(stillStuck({ scrollTop: 600, scrollHeight: 1400, clientHeight: 400 }, 600, true), true)
})

test('a content that shrinks moves the view up by itself and it stays at the end', () => {
  assert.equal(stillStuck({ scrollTop: 500, scrollHeight: 900, clientHeight: 400 }, 600, true), true)
})

test('End and ⌘↓ go back to the end, never while typing', () => {
  const at = (tagName, value, inside = false) => ({ tagName, value, closest: () => (inside ? {} : null) })
  const key = (over) => ({ key: 'End', metaKey: false, ctrlKey: false, altKey: false, shiftKey: false, target: at('DIV'), ...over })
  assert.equal(isEndKey(key()), true)
  assert.equal(isEndKey(key({ key: 'ArrowDown', metaKey: true })), true)
  assert.equal(isEndKey(key({ key: 'ArrowDown' })), false)
  assert.equal(isEndKey(key({ ctrlKey: true })), false)
  assert.equal(isEndKey(key({ shiftKey: true })), false)
  assert.equal(isEndKey(key({ target: at('TEXTAREA', 'half a question') })), false)
  assert.equal(isEndKey(key({ target: at('TEXTAREA', '') })), true)
  assert.equal(isEndKey(key({ target: at('INPUT', '', true) })), false)
})

test('every assistant follows through the shared composable, and none pulls down on its own', () => {
  for (const p of ['pages/chat.vue', 'components/FlowAssistant.vue', 'components/scripting/ScriptAssistant.vue', 'components/bayes/BayesAssistant.vue']) {
    const vue = read(p)
    assert.match(vue, /useStickToBottom\(scroller\)/, p)
    assert.match(vue, /<JumpToBottom :show="away"/, p)
    assert.doesNotMatch(vue, /scrollTop = [a-zA-Z.]*scrollHeight/, p)
  }
  assert.doesNotMatch(read('pages/chat.vue'), /scroll-behavior: smooth/)
})
