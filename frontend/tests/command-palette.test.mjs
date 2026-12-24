// The palette (Ctrl/⌘+K) without a browser: which commands a few letters find, what is shown before
// the gateway answers and when it need not be asked, where the light goes when rows come and go, how
// the bar's field becomes the card, and the pages that open again when they are chosen twice.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { register } from 'node:module'
import { createMemoryHistory, createRouter } from 'vue-router'

register('./alias-hooks.mjs', import.meta.url)
const P = await import('../composables/paletteRows.ts')
const M = await import('../composables/paletteMotion.ts')
const A = await import('../composables/pageAgain.ts')
const K = await import('../composables/appKeys.ts')
const read = (p) => readFileSync(new URL(`../${p}`, import.meta.url), 'utf8')

const hit = (kind, id, name) => ({ kind, id, name, project_id: 1, project_name: null, detail: '' })
const command = (id, title, words) => ({ id, title, words })

test('a few letters find a command: by its name first, then by the words it answers to', () => {
  const all = [
    command('flows', 'Flussi'), command('new-flow', 'Nuovo flusso', 'crea aggiungi'),
    command('theme-light', 'Tema: Chiaro', 'colori aspetto'), command('finish-wide', 'Finestra più ampia'),
  ]
  const ids = (q) => P.findCommands(all, q).map((c) => c.id)
  assert.deepEqual(ids('flus'), ['flows', 'new-flow']) // the one that begins so comes first
  assert.deepEqual(ids('crea'), ['new-flow'])
  assert.deepEqual(ids('tema ch'), ['theme-light'])
  assert.deepEqual(ids('chiaro tema'), ['theme-light']) // in any order
  assert.deepEqual(ids('PIU AMP'), ['finish-wide']) // without accents nor capitals
  assert.deepEqual(ids('light'), ['theme-light']) // its id, the same in every language
  assert.deepEqual(ids('co'), []) // the words not shown need three letters: «co» must not light a theme
  assert.deepEqual(ids('col'), ['theme-light'])
  assert.deepEqual(ids('lusso'), []) // from the start of a word, never from its middle
  assert.deepEqual(ids('  '), [])
})

test('the gateway is not asked for a part of what is already all here', () => {
  const full = { term: 'mar', items: [hit('flow', 1, 'Margins'), hit('flow', 2, 'Summary')], total: 2, at: 1000 }
  assert.equal(P.answersIt(null, 'mar', 1000), false)
  assert.equal(P.answersIt(full, 'MAR ', 1000), true)
  assert.equal(P.answersIt(full, 'marg', 2000), true)
  assert.equal(P.answersIt(full, 'ma', 2000), false) // wider: there may be more
  assert.equal(P.answersIt(full, 'marg', 1000 + P.PALETTE_FRESH_MS), false) // too old to say what there is
  assert.equal(P.answersIt({ ...full, total: 80 }, 'marg', 2000), false) // it was cut: what was left out may match
})

test('what is known shows while the answer is on its way: once each, a name that begins so first', () => {
  const answer = { term: 'ma', items: [hit('flow', 2, 'Summary'), hit('flow', 1, 'Margins')], total: 90, at: 0 }
  const recent = [hit('flow', 1, 'Margins'), hit('report', 1, 'March'), hit('report', 2, 'Orders')]
  assert.deepEqual(P.knownHits('mar', answer, recent).map((h) => h.name), ['March', 'Margins', 'Summary'])
  assert.deepEqual(P.knownHits('mar', null, []), [])
  assert.equal(P.recentHit({ kind: 'bayes', id: 3, name: 'x', project_id: 1 }).kind, 'bayes_model')
  assert.equal(P.recentHit({ kind: 'flow', id: 3, name: 'x', project_id: 1 }).kind, 'flow')
})

test('the kinds are always in the same order, those with a name that begins so before the others', () => {
  const order = (hits, term) => P.byKind(hits, term).map(([k, h]) => `${k} ${h.length}`)
  const all = [hit('view', 1, 'Margin by month'), hit('flow', 1, 'Margins'), hit('folder', 1, 'Semantic'), hit('flow', 2, 'Summary')]
  assert.deepEqual(order(all, 'Mar'), ['flow 2', 'view 1', 'folder 1'])
  assert.deepEqual(order(all, 'm'), ['flow 2', 'view 1', 'folder 1'])
  assert.deepEqual(order(all, 'a'), ['folder 1', 'flow 2', 'view 1'])
})

test('the light is on the best answer, or where the person has put it', () => {
  const rows = (...keys) => keys.map((k) => ({ key: k.replace('*', ''), on: k.includes('*') }))
  assert.equal(P.litAfter('b', rows('a', 'b', 'c'), false), 'a') // an answer came, and there is a better one: never lit out of sight
  assert.equal(P.litAfter('b', rows('x', 'y', 'b'), true), 'b') // put there with an arrow: it stays on its own
  assert.equal(P.litAfter('b', rows('a', 'c'), true), 'a') // gone
  assert.equal(P.litAfter(null, rows('a'), true), 'a')
  assert.equal(P.litAfter('b', [], false), null)
  assert.equal(P.litAfter(null, rows('dark*', 'light'), false), 'light') // the theme in use is nothing to choose
  assert.equal(P.litAfter(null, rows('dark*'), false), 'dark')
  // Enter pressed as an answer moves the light opens what was being read
  const before = { key: 'b', at: 1000 }
  assert.equal(P.litMeant('a', before, 1100), 'b')
  assert.equal(P.litMeant('a', before, 1000 + P.LIT_READ_MS), 'a')
  assert.equal(P.litMeant('a', null, 1100), 'a')
  assert.equal(P.litStep('c', ['a', 'b', 'c'], 1), 'a')
  assert.equal(P.litStep('a', ['a', 'b', 'c'], -1), 'c')
  assert.equal(P.litStep(null, ['a', 'b', 'c'], 1), 'a')
  assert.equal(P.litStep(null, ['a', 'b', 'c'], -1), 'c')
  assert.equal(P.litStep(null, [], 1), null)
})

test('the letters found are marked in the name, and a name that cannot be cut in places is left whole', () => {
  const said = (n, q) => P.litParts(n, q).map((p) => (p.lit ? `[${p.text}]` : p.text)).join('')
  assert.equal(said('Net Margin', 'marg'), 'Net [Marg]in')
  assert.equal(said('Net Margin', ''), 'Net Margin')
  assert.equal(said('İstanbul', 'stan'), 'İstanbul')
})

test('the field becomes the card: its lens on the card\'s, the card cut to the field', () => {
  const field = { left: 1200, top: 10, width: 144, height: 31 }
  const fieldLens = { left: 1210, top: 18, width: 14, height: 14 }
  const card = { left: 430, top: 112, width: 640, height: 506 }
  const cardLens = { left: 449, top: 130, width: 17.5, height: 17.5 }
  const { transform, clipPath } = M.onTheField(field, fieldLens, card, cardLens, 8)
  const [x, y, k] = transform.match(/-?[\d.]+/g).map(Number)
  assert.equal(k, 0.8)
  // where a point of the card is drawn
  const seen = (px, py) => [card.left + x + k * px, card.top + y + k * py]
  const near = (got, want) => got.forEach((g, i) => assert.ok(Math.abs(g - want[i]) < 0.1, `${got} is not ${want}`))
  near(seen(cardLens.left - card.left, cardLens.top - card.top), [fieldLens.left, fieldLens.top])
  const [top, right, bottom, left, round] = clipPath.match(/-?[\d.]+/g).map(Number)
  near(seen(left, top), [field.left, field.top])
  near(seen(card.width - right, card.height - bottom), [field.left + field.width, field.top + field.height])
  near([round * k], [8])
})

test('a page that reads its address once opens again when it is chosen while one is on it', () => {
  const route = (path, key) => ({ path, meta: { key } })
  assert.equal(A.pageKeyOf(route('/flows')), '/flows')
  assert.equal(A.pageKeyOf(route('/editor', 'mine')), 'mine')
  assert.equal(A.pageKeyOf(route('/report', (r) => `of ${r.path}`)), 'of /report')
  const before = A.pageKeyOf(route('/viewer'))
  A.openPageAgain('/viewer')
  assert.notEqual(A.pageKeyOf(route('/viewer')), before)
  assert.equal(A.pageKeyOf(route('/flows')), '/flows') // the others stay as they are
})

test('such a page opens again for whatever its address asks of it, Back included, and for nothing else', async () => {
  const page = { template: '<i />' }
  const router = createRouter({ history: createMemoryHistory(), routes: ['/', '/viewer', '/datasources', '/connections', '/flows'].map((path) => ({ path, component: page })) })
  A.followAddresses(router)
  const times = () => A.timesOpened('/viewer')
  /** Goes there and says whether the page opened again. */
  const opens = async (go) => { const was = times(); await go(); return times() - was }
  const popped = (step) => () => new Promise((done) => { const off = router.afterEach(() => { off(); done() }); router[step]() })
  await router.push('/flows')
  assert.equal(await opens(() => router.push('/viewer?view=3')), 0) // from another page it opens by itself
  assert.equal(await opens(() => router.push('/viewer?view=4')), 1)
  assert.equal(await opens(popped('back')), 1)
  assert.equal(await opens(popped('forward')), 1)
  assert.equal(await opens(() => router.push('/viewer')), 0) // its own link in the bar: what is being done there stays
  assert.equal(await opens(popped('back')), 1)
  assert.equal(await opens(() => router.push('/viewer?view=4&x=1')), 0) // nothing it reads
  assert.equal(await opens(popped('back')), 0)
  // stopped on the way: nothing opens, and the next address is not taken for a step back
  const stay = router.beforeEach(() => false)
  assert.equal(await opens(popped('back')), 0)
  stay()
  assert.equal(await opens(() => router.push('/viewer')), 0)
  assert.match(read('plugins/page-again.client.ts'), /followAddresses\(useRouter\(\)\)/)
})

test('the pages that read their address once do not write it, nor follow it', () => {
  for (const [path, reads] of Object.entries(A.READ_ONCE)) {
    const source = read(`pages${path}.vue`)
    for (const k of reads) assert.ok(new RegExp(`\\.query\\.${k}\\b`).test(source), `${path} ${k}`)
    assert.doesNotMatch(source, /router\.(replace|push)|replaceState|watch\(\(\) => route\.query/)
    // and nothing else is read of it
    for (const [, k] of source.matchAll(/useRoute\(\)\.query\.(\w+)/g)) assert.ok(reads.includes(k), `${path} ${k}`)
  }
})

test('a row that cannot be opened is no link, and its foot does not say it opens', () => {
  const source = read('components/ui/CommandPalette.vue')
  assert.match(source, /:is="r\.to && !r\.locked \? 'a' : 'div'"/)
  assert.match(source, /:href="r\.to && !r\.locked \?/)
  assert.match(source, /if \(row && !row\.locked\) out\.push\(\[names\.enter/)
  // «run in production» of a flow never published is refused by the gateway in these words
  assert.match(source, /has never been published/)
  assert.match(readFileSync(new URL('../../gateway-go/internal/api/flows_publish.go', import.meta.url), 'utf8'), /neverPublished = "This flow has never been published/)
})

test('leaving a semantic model for another one asks first, as every page with something to save', () => {
  const source = read('pages/semantic-models/[id].vue')
  assert.match(source, /onBeforeRouteLeave\(mayLeave\)/)
  assert.match(source, /onBeforeRouteUpdate\(async \(to, from\) => to\.path === from\.path \|\| await mayLeave\(\)\)/)
  // «Stay»: the question goes with the focus in it, which is given back to who had it before the palette
  assert.match(read('components/ui/CommandPalette.vue'), /if \(!stopped\) return\n\s*await nextTick\(\)[^\n]*\n.*\n.*closest\('\.dlg-leave-active'\)\) && back\?\.isConnected\) back\.focus/)
  for (const f of ['ConfirmHost', 'Modal']) assert.match(read(`components/ui/${f}.vue`), /<Transition name="dlg"/)
})

test('no key of the app and no palette on the pages reached without an account', () => {
  for (const p of ['/login', '/auth/callback', '/share/abc']) assert.match(p, K.PUBLIC_PAGE)
  for (const p of ['/', '/flows', '/authors', '/shared']) assert.doesNotMatch(p, K.PUBLIC_PAGE)
  assert.match(read('app.vue'), /<CommandPalette v-if="signedPage" \/>/)
  assert.match(read('components/ui/AppKeys.vue'), /PUBLIC_PAGE\.test\(route\.path\)/)
})

test('Ctrl+K inside a code editor is the editor\'s own', () => {
  assert.match(read('components/ui/CommandPalette.vue'), /closest\?\.\('\.monaco-editor'\)\) return/)
})
