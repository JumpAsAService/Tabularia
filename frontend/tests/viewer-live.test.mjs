// The Viewer's filters that apply by themselves: how long a change waits and which ones wait for the
// person (composables/viewerLive.ts), and what the page remembers having read (composables/viewerMemory.ts).
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { reactive, ref } from 'vue'

const L = await import('../composables/viewerLive.ts')
const M = await import('../composables/viewerMemory.ts')
const read = (path) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8')
const filter = (column, operator, value = '', value2 = '') => ({ column, operator, value, value2 })
const isNumber = (c) => c === 'sales'

test('a choice goes at once, words wait for a pause, longer on the first letter, an expression for the person', () => {
  assert.equal(L.liveWait(null), 0)
  assert.equal(L.liveWait('text', 'R'), 500)
  assert.equal(L.liveWait('text', 'Ro'), 350)
  assert.equal(L.liveWait('text', ''), 350)
  assert.equal(L.liveWait('date', '2026-12-24'), 700)
  assert.equal(L.liveWait('expr', 'a +'), null)
})

test('a number, a list or a year still being written is not asked; a mistake is', () => {
  const half = (op, v, v2) => L.liveHalfWritten(filter('sales', op, v, v2), isNumber)
  for (const v of ['-', '+', '.', '-.', '1e', '1.5e-', '2.e+']) assert.equal(half('gt', v), true, v)
  for (const v of ['', '1', '-1', '1.', '.5', '1e3', 'abc', '12a']) assert.equal(half('gt', v), false, v)
  assert.equal(half('between', '1', '-'), true)
  assert.equal(half('in', '1,'), true)
  assert.equal(half('in', '1, 2'), false)
  assert.equal(L.liveHalfWritten(filter('city', 'eq', '-'), isNumber), false, 'a dash is a text')
  assert.equal(L.liveHalfWritten(filter('city', 'in', 'Rome, '), isNumber), true)
  assert.equal(L.liveHalfWritten(filter('day', 'ge', '0202-12-24'), isNumber), true)
  assert.equal(L.liveHalfWritten(filter('day', 'ge', '2026-12-24'), isNumber), false)
})

test('a word on a column of numbers is named', () => {
  assert.equal(L.liveNotNumber(filter('sales', 'gt', 'abc'), isNumber), 'abc')
  assert.equal(L.liveNotNumber(filter('sales', 'between', '1', 'x'), isNumber), 'x')
  assert.equal(L.liveNotNumber(filter('sales', 'in', '1, two'), isNumber), 'two')
  assert.equal(L.liveNotNumber(filter('sales', 'contains', 'abc'), isNumber), null)
  assert.equal(L.liveNotNumber(filter('city', 'eq', 'abc'), isNumber), null)
})

test('a billed engine, a stop and a slow answer bring «Apply» back', () => {
  const why = (o) => L.liveStop({ billed: false, stopped: false, lastMs: 0, ...o })
  assert.equal(why({}), '')
  assert.equal(why({ lastMs: 3000 }), '')
  assert.equal(why({ lastMs: 3001 }), 'slow')
  assert.equal(why({ stopped: true, lastMs: 9000 }), 'stopped')
  assert.equal(why({ billed: true, stopped: true }), 'billed')
})

test('the age is said by tens of seconds, then by minutes, and not while it is now', () => {
  assert.equal(L.liveAge(9_900), null)
  assert.deepEqual(L.liveAge(47_000), { unit: 's', n: 40 })
  assert.deepEqual(L.liveAge(185_000), { unit: 'min', n: 3 })
})

test('a change taken back gives the same rows of the form, not copies of them', () => {
  const list = ref([filter('city', 'eq', 'Rome'), filter('sales', 'gt', '10')])
  const [city, sales] = list.value
  const kept = L.liveKeep(list.value)
  sales.value = 'abc'
  list.value.push(filter('day', 'eq', 'x'))
  assert.deepEqual(L.liveChanged(list.value, kept).map((f) => f.column), ['sales', 'day'])
  list.value.shift()
  list.value = L.liveBack(kept)
  assert.deepEqual(list.value.map((f) => f.value), ['Rome', '10'])
  assert.equal(list.value[0], city)
  assert.equal(list.value[1], reactive(sales))
  assert.equal(L.liveChanged(list.value, kept).length, 0)
})

const answer = (names, n = 2) => ({ columns: names.map((name) => ({ name, dtype: 'String' })), rows: Array.from({ length: n }, () => ({})), row_count: n, truncated: false })

test('what was seen comes back, for the columns it holds and for ten minutes', () => {
  let now = 0
  const m = M.createViewerMemory(() => now)
  m.keep('k', answer(['a', 'b']))
  assert.equal(m.answer('k', ['b']).at, 0)
  assert.equal(m.answer('k', ['b', 'c']), undefined)
  assert.ok(m.answer('k'))
  now = M.SEEN_FOR_MS + 1
  assert.equal(m.answer('k'), undefined)
})

test('the memory has a size: forty answers, or fewer when they are wide', () => {
  const m = M.createViewerMemory(() => 0)
  for (let i = 0; i <= M.SEEN_ANSWERS; i++) { m.keep(`k${i}`, answer(['a'])); m.answer('k0') }
  assert.ok(m.answer('k0'), 'just shown')
  assert.equal(m.answer('k1'), undefined, 'the least recently shown leaves')
  const wide = Array.from({ length: 500 }, (_, i) => `c${i}`)
  m.keep('w1', answer(wide, 500)); m.keep('w2', answer(wide, 500))
  assert.equal(m.answer('w1'), undefined)
  assert.ok(m.answer('w2'))
  m.keep('huge', answer(wide, 900))
  assert.equal(m.answer('huge'), undefined)
})

test('asked again by hand, the rows, their orders, their count and their profile are forgotten', () => {
  const m = M.createViewerMemory(() => 0)
  m.keep('A one', answer(['a'])); m.keep('A two', answer(['a'])); m.keep('B', answer(['a']))
  m.learn('A', { count: { rows: 9, over: false } })
  m.learn('A', { profile: { rows: 9, columns: {} }, profiled: ['a'] })
  assert.deepEqual(m.facts('A').count, { rows: 9, over: false })
  assert.deepEqual(m.facts('A').profiled, ['a'])
  m.forget('A')
  assert.equal(m.answer('A one'), undefined)
  assert.equal(m.answer('A two'), undefined)
  assert.equal(m.facts('A'), undefined)
  assert.ok(m.answer('B'))
})

test('what kept an answer from coming: only what the engine refused is about the filter', () => {
  const status = (code, detail) => ({ response: { status: code }, statusCode: code, data: detail === undefined ? undefined : { detail } })
  assert.equal(L.liveFailure(status(400, "Could not convert string 'abc' to INT64")), 'change')
  assert.equal(L.liveFailure(status(422, [{ loc: ['body'], msg: 'x' }])), 'change')
  assert.equal(L.liveFailure(status(422, 'The data is too big to read: the worker ran out of memory. Aggregate it first')), 'memory')
  assert.equal(L.liveFailure(status(400, "Could not convert string 'memory' to INT64")), 'change', 'a word the person wrote')
  assert.equal(L.liveFailure(new TypeError('NetworkError when attempting to fetch resource.')), 'network')
  assert.deepEqual([401, 403, 404, 502, 503, 504, 500].map((c) => L.liveFailure(status(c, 'x'))), ['denied', 'denied', 'gone', 'busy', 'busy', 'slow', 'server'])
  // the browser's words for a request that failed are not shown
  assert.equal(L.liveServerWords({ message: '[POST] "/api/tasks/preview": <no response> Failed to fetch' }), '')
  assert.equal(L.liveServerWords(status(400, 'no such column')), 'no such column')
  // every one of them has its words, in every language
  for (const l of ['en', 'it', 'fr', 'de', 'es']) {
    const words = read(`i18n/locales/${l}.grid.ts`)
    for (const k of ['network', 'busy', 'slow', 'memory', 'denied', 'gone', 'server']) assert.match(words, new RegExp(`\\n      ${k}: ".{10,}",`), `${l} ${k}`)
  }
})

test('«Refresh» reads the datasource again before the rows', () => {
  const v = read('pages/viewer.vue')
  const refresh = v.slice(v.indexOf('async function refreshData()'), v.indexOf('let chartFromMemory'))
  const [list, taken, rows] = ['await dsApi.list()', 'datasources.value = list', "await apply('hand')"].map((x) => refresh.indexOf(x))
  assert.ok(list > 0 && taken > list && rows > taken)
  assert.match(v, /needsApply \? apply\('hand'\) : refreshData\(\)/)
})

test('the Viewer: «Apply» always asks the engine, a refusal keeps the rows, files wait for them', () => {
  const v = read('pages/viewer.vue')
  assert.match(v, /const seen = why === 'apply' \? undefined : memory\.answer/)
  assert.match(v, /else if \(hadRows && heldKey\.value !== key\) refused\(e\)/)
  assert.match(v, /if \(!ds \|\| behindHere\.value\) return/)
  // the editor's preview says plainly that its rows are not the answer
  assert.doesNotMatch(read('components/FlowEditor.vue'), /<DataGrid[^>]*\bsoft\b/)
})
