// The page of a semantic model stands still under the hand: what its state says never moves a control
// (pages/semantic-models/[id].vue). The measures themselves are taken in a browser; here, what they rest on.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'

const page = readFileSync(new URL('../pages/semantic-models/[id].vue', import.meta.url), 'utf8')
const bar = page.slice(page.indexOf('<header class="bar">'), page.indexOf('</header>'))

test('what the state says has a room of its own, whose size does not depend on the words', () => {
  assert.match(page, /\.status \{[^}]*flex: 1 1 0; min-width: 170px;[^}]*overflow: hidden/)
  const status = bar.slice(bar.indexOf('<div class="status">'), bar.indexOf('<div class="acts">'))
  for (const what of ['data-state', 'class="tag unsaved"', 'class="loosewarn"']) assert.ok(status.includes(what), what)
  assert.ok(bar.indexOf('class="seg"') < bar.indexOf('<div class="status">'), 'the mode stands before what comes and goes')
  assert.ok(bar.indexOf('class="engine"') < bar.indexOf('<div class="status">'))
  // always there: it is shown and hidden, and a reader is told
  assert.doesNotMatch(status, /v-if="[^"]*dirty/)
  assert.match(status, /<span class="sr-only" role="status">\{\{ dirty \?/)
  assert.match(page, /\.unsaved\.off \{ opacity: 0; visibility: hidden;/)
})

test('the mode is a choice among two, and the tabs have one keeper of the arrows', () => {
  assert.match(bar, /<div v-roving\.slide\.under class="seg" role="radiogroup"/)
  assert.match(bar, /role="radio"[^>]*\n?[^>]*:aria-checked=/)
  assert.doesNotMatch(bar, /aria-pressed/)
  const tabs = page.slice(page.indexOf('class="tabs" role="tablist"') - 30, page.indexOf('id="smpanel-diagram"'))
  assert.match(tabs, /v-roving\.slide /)
  assert.doesNotMatch(tabs, /@keydown/)
})

test('the band and the notices open and close; each has a place of its own', () => {
  for (const what of ['v-if="materialized" class="out"', 'v-if="stale" class="banner warn"', 'v-if="modelProblems.length" class="banner bad"', 'v-if="lostEdit" class="banner bad"', 'v-if="!editable && !lostEdit" class="banner"']) {
    assert.match(page, new RegExp(`<ExpandBody[^>]*(?:"[^"]*")?>\\s*<(?:div|p) ${what.replace(/[.!&]/g, '\\$&')}`), what)
  }
})

test('a draft read again changes the page without taking it away, and nothing is saved meanwhile', () => {
  assert.match(page, /<SkeletonRows v-else-if="loading && !ready"/)
  // opened, the page waits for the datasources too: without them the cards say that theirs is not there
  const load = page.slice(page.indexOf('async function load()'), page.indexOf('async function retry()'))
  assert.ok(load.indexOf('ready.value = true') > load.indexOf('datasources.value = ds.map(smDatasource)'))
  const reload = page.slice(page.indexOf('async function reloadDraft'), page.indexOf('async function overwrite'))
  assert.match(reload, /busy\.value = 'other'\s+try \{\s+if \(await load\(\)\)/)
  assert.match(reload, /finally \{\s+busy\.value = ''/)
  assert.match(page, /async function save\(over = false\): Promise<boolean> \{\s+[^\n]*\n\s+if \(loading\.value\) return false/)
})
