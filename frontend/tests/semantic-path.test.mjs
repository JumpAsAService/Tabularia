// The path of an answer, drawn (composables/semanticPath.ts, components/semantic/SmAnswerPath.vue): the length of the bars and
// the one sentence, which must be true of what the gateway says and of nothing more.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const P = await import('../composables/semanticPath.ts')
const read = (p) => readFileSync(new URL(`../${p}`, import.meta.url), 'utf8')

const small = (over = {}) => ({ aggregate: 'Area', rows: 12, on_server: true, weight: null, chosen: true, ...over })
const wide = (over = {}) => ({ aggregate: null, rows: 1_200_000, on_server: true, weight: null, chosen: false, ...over })

test('a bar is long by the logarithm of its rows, never nothing, and unknown stays unknown', () => {
  assert.equal(P.barOf(1_200_000, 1_200_000), 1)
  assert.equal(P.barOf(0, 1_200_000), 0.02)
  const dozen = P.barOf(12, 1_200_000)
  assert.ok(dozen > 0.15 && dozen < 0.25, String(dozen))
  assert.equal(P.barOf(null, 1_200_000), null)
  assert.equal(P.barOf(12, null), null)
  assert.equal(P.barOf(0, 0), 0.02)
  assert.equal(P.barOf(1, 1), 1)
})

test('the bars show what was weighed when all was, else the rows', () => {
  assert.deepEqual(P.sizesOf([small(), wide()]), [12, 1_200_000])
  assert.deepEqual(P.sizesOf([small({ weight: 12 }), wide({ weight: 300 })]), [12, 300])
  assert.deepEqual(P.sizesOf([small({ weight: 12 }), wide()]), [12, 1_200_000])
})

test('an aggregate read instead of a larger table is told with the rows of the two', () => {
  assert.deepEqual(P.pathSaid([small(), wide()]), { key: 'instead', n: 12, all: 1_200_000 })
  assert.deepEqual(P.pathSaid([small({ weight: 10 }), wide({ weight: 300 })]), { key: 'insteadAbout', n: 10, all: 300 })
  // a file's weight is a cost, not rows: the tables' own rows are told
  assert.deepEqual(P.pathSaid([small({ weight: 200_060, on_server: false }), wide({ weight: 900_000 })]), { key: 'instead', n: 12, all: 1_200_000 })
  assert.equal(P.pathSaid([small({ rows: 1_200_000 }), wide()]), null, 'nothing was spared')
  assert.equal(P.pathSaid([small({ rows: null }), wide()]), null)
  assert.equal(P.pathSaid([small()]), null)
})

test('the materialized table read is told with the reason only when there is one', () => {
  const read = wide({ chosen: true })
  assert.deepEqual(P.pathSaid([small({ chosen: false, weight: 900 }), { ...read, weight: 40 }]), { key: 'lighter', name: 'Area' })
  assert.deepEqual(P.pathSaid([small({ chosen: false }), read]), { key: 'chosen' })
  assert.deepEqual(P.pathSaid([read]), { key: 'alone' })
  assert.equal(P.pathSaid([{ ...read, rows: null }]), null)
  assert.equal(P.pathSaid([wide()]), null)
})

test('the light goes again when another table was read, not when the same one was', () => {
  assert.equal(P.readTable([small(), wide()]), 'Area')
  assert.equal(P.readTable([small({ chosen: false }), wide({ chosen: true })]), '')
  assert.equal(P.readTable([wide()]), undefined)
  assert.equal(P.readTable(undefined), undefined)
})

test('the words are in every language, with the same plural forms, and say nothing of every aggregate', async () => {
  for (const l of ['en', 'it', 'fr', 'de', 'es']) {
    const words = (await import(`../i18n/catalogs/${l}.ts`)).default.semanticAsk
    for (const k of ['instead', 'insteadAbout', 'lighter', 'chosen', 'alone']) assert.equal(words[`path_${k}`]?.split(' | ').length, k.startsWith('instead') ? 2 : 1, `${l}: ${k}`)
    for (const k of ['pathAnswer', 'pathScale', 'steps', 'version', 'version_draft', 'version_published']) assert.ok(words[k], `${l}: ${k}`)
  }
})

test('the drawing is for the eye, the list for a screen reader; the version is one choice of two', () => {
  const path = read('components/semantic/SmAnswerPath.vue')
  assert.match(path, /<ul class="sr-only" data-path /)
  assert.match(path, /class="draw" aria-hidden="true"/)
  const panel = read('components/semantic/SmQuestion.vue')
  assert.match(panel, /class="mode" role="radiogroup" data-ask-version/)
  assert.match(panel, /<SmAnswerPath v-if="read\.path\?\.length"/)
  // the rows opened last have a path of their own, and it says whose it is
  assert.match(panel, /const read = computed\(\(\) => opened\.value\?\.answer \?\? props\.answer\)/)
  assert.match(panel, /v-if="readOf"[^>]*data-chain-of/)
  // with no path (the draft) what ran is there at once, not one more press away
  assert.match(panel, /<details v-if="chainText" :open="!read\.path\?\.length" @toggle=/)
})

test('the steps of an answer do not take its room', () => {
  const panel = readFileSync(new URL('../components/semantic/SmQuestion.vue', import.meta.url), 'utf8')
  assert.match(panel, /\.explained \.grid \{ min-height: 0; max-height: 320px; flex: none; \}/)
  assert.match(panel, /class="ans" :class="\{ explained: stepsOpen \}"/)
})
