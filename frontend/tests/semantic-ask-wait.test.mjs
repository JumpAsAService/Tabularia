// The wait of a question of a semantic model: what the page says before the first answer, when the same question comes
// round again, and after «Stop» (pages/semantic-models/[id].vue, components/semantic/SmQuestion.vue).
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const read = (p) => readFileSync(new URL(`../${p}`, import.meta.url), 'utf8')
const page = read('pages/semantic-models/[id].vue')
const panel = read('components/semantic/SmQuestion.vue')
const between = (s, a, b) => s.slice(s.indexOf(a), s.indexOf(b, s.indexOf(a)))

test('«no group answers» is said of an answer only: the pause before the first one is a wait, and no question is neither', () => {
  const watcher = between(page, 'watch(question, ', '{ deep: true }')
  // the pause is on from the change to the asking, and only when something will be asked
  assert.match(watcher, /due\.value = false[\s\S]*modelDirty\.value\) return[\s\S]*due\.value = true\s+askTimer = /)
  assert.match(between(page, 'async function ask(', '\n}\n'), /due\.value = false/)
  assert.match(panel, /<DataGrid v-else :result="grid" :loading="\(loading \|\| due\) && !grid"/)
  assert.ok(panel.indexOf('v-else-if="!answer && !loading && !due"') < panel.indexOf('<DataGrid v-else'), 'the empty words come after the case of no answer')
})

test('only the pause skips a question that asks for the same: whoever asks for it is always answered', () => {
  assert.match(page, /setTimeout\(\(\) => void ask\(true\), 450\)/)
  assert.equal(page.match(/ask\(true\)/g).length, 1)
  assert.match(between(page, 'async function askNow', '\n}\n'), /await ask\(\)/)
  assert.match(page, /watch\(askAs, \(\) => void ask\(\)\)/)
  assert.match(page, /h !== was\) void ask\(\) \}\)/)
  // a failure and a stop leave nothing to compare with
  assert.equal(between(page, 'async function ask(', '/** Stop').match(/askedBody = ''/g).length, 2)
  assert.match(between(page, 'function stopAsk', '\n}\n'), /askedBody = ''/)
})

test('«Stop» keeps the answer that was being read and is no error; in the pause it stops nothing on the engine', () => {
  const stop = between(page, 'function stopAsk', '\n}\n')
  assert.doesNotMatch(stop, /answer\.value = |askError/)
  assert.ok(stop.indexOf('if (!controller && !tree.waits.value) return') > 0)
  assert.ok(stop.indexOf('tree.waits.value) return') < stop.indexOf('halt(version.value)'))
  assert.match(page, /const halt = [^\n]*api\.cancelQuery\(id, v\)/)
  // the rows of a value stopped while they came: the answer above them is the right one, and is not said to be the one before
  // (unless the question had changed already, and was in its pause)
  assert.match(stop, /tree\.stop\(\)\s+if \(controller \|\| paused\) \{[\s\S]*stopped\.value = true\s+\}/)
  assert.match(panel, /v-if="stopped"[^>]*role="status"[^>]*>[\s\S]{0,80}semanticAsk\.stillBefore/)
})

test('the chain put away asks nothing, nor does one that came with its answer', () => {
  const chain = between(page, 'function askChain', '\n}\n')
  assert.match(chain, /if \(!wantChain\.value\) return/)
  assert.match(chain, /answer\.value && !answer\.value\.chain\) void ask\(false, true\)/)
})

test('the rows of a value are waited for as an answer is: «Stop» after a moment, the seconds when they are slow', () => {
  assert.match(panel, /const waiting = computed\(\(\) => props\.loading \|\| props\.tree\.waits\.value\)\nwatch\(waiting, /)
  // but they dim nothing: the rows on screen are right
  assert.match(panel, /<SmAnswerTable [^>]*:busy="loading"/)
})
