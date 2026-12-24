// A dashboard or a report opened again shows what it showed last (composables/screenCache.ts): for one
// person and one address, for a short while, and never past a change of person or a write.
// Run: npm test
import { test, beforeEach } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { readFileSync } from 'node:fs'

register('./alias-hooks.mjs', import.meta.url)
globalThis.window = {}
const S = await import('../composables/screenCache.ts')
const L = await import('../composables/lastSeen.ts')
const T = await import('../composables/dashboardTiles.ts')
const read = (path) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8')
beforeEach(() => L.forgetSeen())

test('a screen is of one object at one address: other values are another screen', () => {
  assert.equal(S.screenKey('dashboard', 4, { id: '4', region: 'North', year: '2026' }), S.screenKey('dashboard', 4, { year: '2026', region: 'North' }))
  assert.notEqual(S.screenKey('dashboard', 4, { region: 'North' }), S.screenKey('dashboard', 4, { region: 'South' }))
  assert.notEqual(S.screenKey('dashboard', 4, {}), S.screenKey('report', 4, {}))
  assert.notEqual(S.screenKey('dashboard', 4, {}), S.screenKey('dashboard', 4, { 'click.by_area': 'North' }))
})

test('it is kept for ten minutes, the few most recent only', () => {
  const key = S.screenKey('dashboard', 1, {})
  S.keepScreen(key, 'numbers', 1000)
  assert.equal(S.keptScreen(key, 1000 + S.SCREEN_MS), 'numbers')
  assert.equal(S.keptScreen(key, 1001 + S.SCREEN_MS), undefined)
  for (let i = 0; i <= S.SCREENS_KEPT; i++) S.keepScreen(`dashboard:${i}:[]`, i)
  assert.equal(S.keptScreen('dashboard:0:[]'), undefined)
  assert.equal(S.keptScreen(`dashboard:${S.SCREENS_KEPT}:[]`), S.SCREENS_KEPT)
})

test('another person in the tab, a sign-out or a change made from here drops every screen', () => {
  S.keepScreen('dashboard:1:[]', 'mine')
  L.forgetSeen()
  assert.equal(S.keptScreen('dashboard:1:[]'), undefined)
  // and a sign-in or a sign-out does call it
  assert.match(read('composables/useAuth.ts'), /function forgetPerUserCaches\(\) \{\s*forgetSeen\(\)/)
  // reading a dashboard or rendering a report is no change
  for (const path of ['/dashboards/1/data', '/dashboards/1/views', '/reports/1/render']) assert.equal(L.changesLists('POST', path), false, path)
})

test('an object gone leaves none of its screens, and the others stay', () => {
  S.keepScreen('dashboard:1:[]', 'a'); S.keepScreen('dashboard:1:[["r",["N"]]]', 'b'); S.keepScreen('dashboard:12:[]', 'c')
  S.dropScreens('dashboard', 1)
  assert.equal(S.keptScreen('dashboard:1:[]'), undefined)
  assert.equal(S.keptScreen('dashboard:1:[["r",["N"]]]'), undefined)
  assert.equal(S.keptScreen('dashboard:12:[]'), 'c')
})

test('the time of numbers of today is the time alone', () => {
  const now = new Date(2026, 11, 24, 15, 0)
  assert.equal(S.clockOf(new Date(2026, 11, 24, 10, 42).toISOString(), 'it', now), '10:42')
  assert.match(S.clockOf(new Date(2026, 11, 23, 10, 42).toISOString(), 'it', now), /23.*10:42/)
  assert.equal(S.clockOf(null, 'it', now), '')
})

const numbers = (text, at = '2026-12-24T10:00:00Z') => ({ type: 'kpi', title: 'Sales', text, computed_at: at, cached: false })
const left = () => T.recalledSlots(T.tookAnswer(T.beginAsking(T.emptySlots(['a', 'b']), ['a', 'b'], 1, true), 1,
  { a: numbers('1'), b: numbers('2') }, { keep: false }))

test('numbers of the last visit are said to be, until their answer comes', () => {
  const slots = left()
  assert.ok(slots.a.before && slots.b.before)
  const asked = T.beginAsking(slots, ['a', 'b'], 7, false)
  assert.ok(asked.a.before)
  const got = T.tookAnswer(asked, 7, { a: numbers('1', '2026-12-24T10:05:00Z'), b: numbers('3') }, { keep: true })
  assert.equal(got.a.before, undefined)
  assert.equal(got.a.answer, asked.a.answer) // the same numbers: the tile is not drawn again
  assert.equal(got.b.answer.text, '3')
})

test('a read that fails keeps them with the reason; rights lost take them away at once', () => {
  const asked = T.beginAsking(left(), ['a', 'b'], 7, false)
  const failed = T.tookFailure(asked, 7, 'down', { keep: true })
  assert.equal(failed.a.trouble, 'down')
  assert.equal(failed.a.before, undefined)
  assert.equal(failed.a.answer.text, '1')
  const refused = T.tookAnswer(asked, 7, { a: { error: 'no', code: 'no_access' }, b: { error: 'busy', code: 'error' } }, { keep: true })
  assert.equal(refused.a.answer.code, 'no_access')
  assert.equal(refused.b.answer.text, '2')
  assert.equal(refused.b.trouble, 'busy')
})

test('a share link keeps no screen: its visitors are anybody', () => {
  for (const page of ['pages/dashboard.vue', 'pages/report.vue']) assert.match(read(page), /const keyHere = \(\) => \(!host &&/, page)
})

test('the share button is asked once an opening', () => {
  assert.equal(read('pages/dashboard.vue').match(/useShareLinks\(\)\.of\(/g).length, 1)
})

test('Back during the first load is left to it: it reads the address at its end', () => {
  // answering it then would read with no parameters yet (a report), or leave the skeletons for good (a dashboard)
  for (const page of ['pages/dashboard.vue', 'pages/report.vue']) assert.match(read(page), /if \(!detail\.value \|\| loading\.value\) return\n\s+turn\+\+/, page)
})
