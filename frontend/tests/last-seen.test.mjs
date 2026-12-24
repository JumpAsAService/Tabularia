// What a page shows before its own reading (composables/lastSeen.ts): it is one person's, it never
// outlives a change made from here, and an answer asked before is not taken for one of after.
// Run: npm test
import { test, beforeEach } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { readFileSync } from 'node:fs'

register('./alias-hooks.mjs', import.meta.url)
globalThis.window = {}
const S = await import('../composables/lastSeen.ts')
const K = await import('../composables/useSkeleton.ts')
const I = await import('../composables/intent.ts')
const read = (path) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8')
const later = () => { let done, fail; const p = new Promise((a, b) => { done = a; fail = b }); return { p, done, fail } }
beforeEach(() => S.forgetSeen())

test('what was read is there the next time, and is read again', async () => {
  let n = 0
  const ask = async () => ++n
  assert.equal(S.lastSeen('a'), undefined)
  assert.equal(await S.readSeen('a', ask), 1)
  assert.equal(S.lastSeen('a'), 1)
  assert.equal(await S.readSeen('a', ask), 2) // never instead of reading
})

test('a page joins the reading the pointer started, not one that has been going for long', async () => {
  let n = 0
  const wait = later()
  const ask = () => { n++; return wait.p }
  S.readAhead('a', ask, 1000)
  const joined = S.readSeen('a', ask, 1300)
  assert.equal(n, 1)
  S.readSeen('a', ask, 60_000)
  assert.equal(n, 2)
  wait.done('x')
  assert.equal(await joined, 'x')
})

test('reading ahead asks nothing when the answer has just come, and is never an error', async () => {
  let n = 0
  await S.readSeen('a', async () => ++n, Date.now())
  S.readAhead('a', async () => ++n)
  assert.equal(n, 1)
  S.readAhead('a', async () => ++n, Date.now() + 60_000)
  assert.equal(n, 2)
  S.readAhead('b', async () => { throw new Error('gone') })
  await new Promise((r) => setTimeout(r))
  assert.equal(S.lastSeen('b'), undefined)
})

test('an answer asked before everything was forgotten is given to who asked, and not kept', async () => {
  const wait = later()
  const asked = S.readSeen('a', () => wait.p)
  S.forgetSeen() // another person, or a change
  wait.done('the one before')
  assert.equal(await asked, 'the one before')
  assert.equal(S.lastSeen('a'), undefined)
})

test('a refusal forgets what was seen: a folder no longer allowed does not come back', async () => {
  await S.readSeen('a', async () => 1)
  await assert.rejects(S.readSeen('a', async () => { throw new Error('403') }, Date.now() + 10_000))
  assert.equal(S.lastSeen('a'), undefined)
})

test('the least recently used goes first', () => {
  for (let i = 0; i < 120; i++) S.keepSeen(`k${i}`, i)
  S.lastSeen('k0')
  S.keepSeen('one more', 1)
  assert.equal(S.lastSeen('k0'), 0)
  assert.equal(S.lastSeen('k1'), undefined)
})

test('a change is told from a question asked with POST', () => {
  for (const [m, p] of [['GET', '/flows'], [undefined, '/flows/1'], ['POST', '/tasks/preview'], ['POST', '/tasks/count'], ['POST', '/tasks/preview/cancel'],
    ['POST', '/dashboards/3/render'], ['POST', '/dashboards/3/data?x=1'], ['POST', '/dashboards/3/views'], ['POST', '/reports/check'], ['POST', '/semantic-models/2/query'],
    ['POST', '/flows/5/presence'], ['DELETE', '/flows/5/presence/abc'], ['POST', '/connections/1/s3/files'], ['POST', '/projects/1/flows/import/plan']]) assert.equal(S.changesLists(m, p), false, `${m} ${p}`)
  for (const [m, p] of [['POST', '/projects/1/flows'], ['POST', '/projects/1/saved-views'], ['PATCH', '/flows/1'], ['DELETE', '/flows/1'], ['PUT', '/home'], ['put', '/home/favourites/flow/3'],
    ['POST', '/flows/1/runs'], ['POST', '/datasources/2/refresh'], ['POST', '/projects/1/flows/import'], ['POST', '/trash/4/restore'], ['POST', '/tasks/exports'], ['POST', '/something/new']]) assert.equal(S.changesLists(m, p), true, `${m} ${p}`)
})

test('it is emptied by a change, by another person and by another language, and only there', () => {
  assert.match(read('composables/useApiClient.ts'), /finally \{[^}]*if \(changesLists\(opts\.method, path\)\) forgetSeen\(\)/)
  assert.match(read('composables/useAuth.ts'), /function forgetPerUserCaches\(\) \{\s*forgetSeen\(\)/)
  assert.match(read('composables/useLocale.ts'), /locale\.value = code\s+forgetSeen\(\)/)
  assert.doesNotMatch(read('composables/lastSeen.ts'), /localStorage|sessionStorage|indexedDB/)
})

test('a link reads the page ahead under the name the page looks for', () => {
  const ahead = read('composables/pagesAhead.ts')
  for (const [page, name] of [['flows', 'flows'], ['datasources', 'datasources'], ['connections', 'connections'], ['reports', 'reports ${sort.value}'], ['dashboards', 'dashboards ${sort.value}']]) {
    assert.ok(read(`pages/${page}.vue`).includes(`seen: () => ${name.includes('$') ? `\`${name}\`` : `'${name}'`}`), page)
    assert.ok(ahead.includes(`'/${page}': list('${name.replace('${sort.value}', 'trending')}'`), page)
  }
  assert.match(read('pages/runs.vue'), /seen: \(\) => \['runs', status\.value\]\.filter\(Boolean\)\.join\(' '\)/)
  assert.match(read('pages/index.vue'), /lastSeen<HomeAnswer>\('home'\)/)
  assert.match(read('components/ProjectBrowser.vue'), /lastSeen<Project\[\]>\('projects'\)/)
})

test('a skeleton is only for a wait one notices, and the stylesheet holds it back as long', () => {
  assert.equal(K.skeletonWait(40), 0) // it never showed
  assert.equal(K.skeletonWait(K.SKELETON_AFTER_MS), 0)
  assert.equal(K.skeletonWait(150), K.SKELETON_AFTER_MS + K.SKELETON_MIN_MS - 150)
  assert.equal(K.skeletonWait(5000), 0)
  const all = K.SKELETON_AFTER_MS + K.SKELETON_MIN_MS
  const css = read('assets/main.css')
  assert.ok(css.includes(`animation: sk-wait ${all}ms linear;`))
  assert.ok(css.includes(`@keyframes sk-wait { from, ${100 * K.SKELETON_AFTER_MS / all}% { opacity: 0; } }`))
  assert.ok(all < 300) // a page that is ready is never kept back longer than it was
})

test('crossing something on the way elsewhere asks nothing; resting on it does, once', () => {
  let due = null, asked = 0
  const timer = I.intentTimer((fn) => { due = fn; return 1 }, () => { due = null })
  timer.start(() => asked++, 80)
  timer.stop()
  assert.equal(due, null)
  timer.start(() => asked++, 80)
  due()
  assert.equal(asked, 1)
})
