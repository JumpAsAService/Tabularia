// The spotlight of the guided tour (composables/tourLight.ts): one hole in one veil, that travels.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { readFileSync } from 'node:fs'

register('./alias-hooks.mjs', import.meta.url)
const L = await import('../composables/tourLight.ts')
const host = readFileSync(new URL('../components/tour/TourHost.vue', import.meta.url), 'utf8')

const A = { x: 0, y: 0, w: 100, h: 40 }
const B = { x: 600, y: 300, w: 200, h: 80 }

test('the hole sets out from where it is and lands exactly on the anchor', () => {
  const way = L.tourSetOut(A, B, 1000, 320)
  assert.deepEqual(L.tourHole(way, 1000), A)
  assert.deepEqual(L.tourHole(way, 1320), B)
  assert.equal(L.tourLanded(way, 1319), false)
  assert.equal(L.tourLanded(way, 1320), true)
  const mid = L.tourHole(way, 1030)
  assert.ok(mid.x > A.x && mid.x < B.x && mid.w > A.w && mid.w < B.w)
})

test('a second «Next» on the way goes on from there, with no jump', () => {
  const C = { x: 20, y: 500, w: 50, h: 50 }
  const first = L.tourSetOut(A, B, 0, 320)
  const here = L.tourHole(first, 40)
  const second = L.tourSetOut(here, C, 40, 320)
  assert.deepEqual(L.tourHole(second, 40), here)
  assert.deepEqual(L.tourHole(second, 360), C)
})

test('an anchor that moves while the light is on its way is where the light lands', () => {
  const way = L.tourSetOut(A, B, 0, 320)
  const scrolled = { ...way, goal: { ...B, y: B.y - 200 } }
  assert.equal(L.tourHole(scrolled, 100).y, L.tourHole(way, 100).y - 200) // with it, not after it
  assert.equal(L.tourHole(scrolled, 320).y, 100)
})

test('with no time to take it is there at once: the keyboard and reduced motion', () => {
  assert.deepEqual(L.tourHole(L.tourSetOut(A, B, 5, 0), 5), B)
  assert.match(host, /still\.value = hurry \|\| reduced\(\)/)
  assert.match(host, /hurry = key\n/) // a button pressed with Enter is a key too
})

test('shut, there is no hole and no line; the size never goes below nothing', () => {
  const way = L.tourSetOut(B, L.tourShut(B), 0, 160)
  const end = L.tourHole(way, 160)
  assert.deepEqual(end, { x: 700, y: 340, w: 0, h: 0 })
  assert.equal(L.tourIsShut(end), true)
  assert.equal(L.tourRingCut(end, 10), 'path("M0 0z")')
  assert.equal((L.tourVeilCut(end, 10).match(/M/g) ?? []).length, 1) // the veil is whole
  assert.equal((L.tourVeilCut(B, 10).match(/M/g) ?? []).length, 2)
})

test('the corners never ask for more than the hole has, nor write a number the browser refuses', () => {
  const tiny = L.tourVeilCut({ x: 10, y: 10, w: 6, h: 4 }, 10)
  assert.match(tiny, /a2 2 0 0 1 2 2/)
  for (const cut of [tiny, L.tourRingCut({ x: 1 / 3, y: 1e-9, w: 7.77777, h: 9 }, 10), L.tourVeilCut(B, 0)]) assert.doesNotMatch(cut, /NaN|e-|undefined/)
  assert.match(L.tourRingCut(B, 0), /a0 0 0 0 1 0 0/) // a theme with square corners has a square line
})

test('of an anchor taller than the window counts what is in sight', () => {
  const vp = { w: 1000, h: 600 }
  assert.deepEqual(L.tourSight({ x: 10, y: 100, w: 900, h: 7000 }, vp), { x: 10, y: 100, w: 900, h: 524 })
  assert.deepEqual(L.tourSight(B, vp), B)
  const away = { x: 10, y: 5000, w: 900, h: 50 }
  assert.deepEqual(L.tourSight(away, vp), away) // out of sight altogether: left as it is
})

test('one veil for the whole tour: a step does not take it off, and the hole shuts when the page changes', () => {
  assert.match(host, /<div v-if="step" v-show="!aside" class="tour"/)
  assert.match(host, /<div ref="veilEl" class="tour-veil" aria-hidden="true" \/>/) // no v-if of its own
  assert.match(host, /if \(here\.path !== want\.pathname\) \{ moved = true; shut\(\) \}/)
  assert.doesNotMatch(host, /transition:[^;]*(left|top|width|height)/)
})

test('a double click is one «Next»; on a slow page the card comes first and the light after', () => {
  assert.match(host, /function turn\([^)]*\) => void\) \{\n\s*if \(e\.detail > 1\) return/)
  assert.match(host, /window\.addEventListener\('click', secondPress, true\)/) // nor does it fall on the page below
  assert.match(host, /if \(s\.anchors\.length && !s\.optional\) earlyTimer = setTimeout/) // an optional step may not be there at all
  assert.match(host, /if \(overlayOpen\(\)\) \{ earlyTimer/) // never over a question of the app
  assert.match(host, /if \(there\) return/) // the focus is not taken a second time
})
