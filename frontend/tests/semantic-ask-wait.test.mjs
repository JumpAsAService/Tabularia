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
  assert.ok(stop.indexOf('if (!controller) return') < stop.indexOf('api.cancelQuery'))
  assert.match(panel, /v-if="stopped"[^>]*role="status"[^>]*>[\s\S]{0,80}semanticAsk\.stillBefore/)
})

test('the chain put away asks nothing', () => {
  assert.match(between(page, 'function explain', '\n}\n'), /if \(on && !answer\.value\?\.chain\) void ask\(\)/)
})
