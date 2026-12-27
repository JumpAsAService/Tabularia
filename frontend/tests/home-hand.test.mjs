// A widget of the Home in the hand (composables/homeHand.ts, pages/index.vue).
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { readFileSync } from 'node:fs'

register('./alias-hooks.mjs', import.meta.url)
const H = await import('../composables/homeHand.ts')
const page = readFileSync(new URL('../pages/index.vue', import.meta.url), 'utf8')

test('the point it was taken by stays under the pointer, whatever cell the grid gives it', () => {
  const pointer = { x: 500, y: 400 }, grab = { x: 30, y: 12 }, board = { x: 24, y: 160 }
  for (const place of [{ x: 0, y: 0 }, { x: 330, y: 150 }, { x: 440, y: 500 }]) {
    const by = H.handShift(pointer, grab, board, place)
    assert.deepEqual({ x: board.x + place.x + by.x + grab.x, y: board.y + place.y + by.y + grab.y }, pointer)
  }
})

test('a page that scrolls under a hand that stands still moves the widget on the board', () => {
  const from = { pointer: { x: 100, y: 300 }, board: { x: 24, y: 160 } }
  assert.deepEqual(H.handWay({ x: 100, y: 300 }, { x: 24, y: 160 }, from), { x: 0, y: 0 })
  assert.deepEqual(H.handWay({ x: 100, y: 300 }, { x: 24, y: -40 }, from), { x: 0, y: 200 })
  assert.deepEqual(H.handWay({ x: 160, y: 310 }, { x: 24, y: 160 }, from), { x: 60, y: 10 })
})

test('the page scrolls at the edges, and not down past the end of the other widgets', () => {
  const never = () => { throw new Error('the page was measured for nothing') }
  assert.equal(H.handScroll(400, 800, never), 0)
  assert.ok(H.handScroll(10, 800, never) < 0)
  assert.ok(H.handScroll(795, 800, () => 1500) > 0)
  assert.equal(H.handScroll(795, 800, () => 600), 0)
})

test('a widget is taken where it is seen, and lands from the hand', () => {
  const canceled = []
  const spot = { left: 124, top: 210 } // seen 30 px higher than its place: it was sliding
  const board = { getBoundingClientRect: () => ({ left: 24, top: 40 }), getAnimations: () => [] }
  const el = {
    offsetLeft: 100, offsetTop: 200, style: { translate: '' },
    getBoundingClientRect() { const [x, y] = this.style.translate ? this.style.translate.split(' ').map(parseFloat) : null ?? [0, spot.top - 240]; return { left: 124 + x, top: 240 + y } },
    getAnimations: () => [{ cancel: () => canceled.push('slide') }, { transitionProperty: 'scale', cancel: () => canceled.push('transition') }],
    animate(frames, o) { this.played = [frames, o]; return {} },
  }
  const hand = H.takeHomeWidget(board, el, { x: 134, y: 220 }, true)
  assert.deepEqual(canceled, ['slide'])
  assert.equal(el.style.translate, '0px -30px') // no jump under the hand
  assert.deepEqual(hand.at({ x: 154, y: 260 }), { x: 20, y: 40 })
  hand.follow()
  assert.equal(el.style.translate, '20px 10px')
  spot.top = 240 // the slide is over
  hand.land(hand.seen(), true)
  assert.equal(el.style.translate, '')
  assert.deepEqual(el.played[0], [{ translate: '20px 10px' }, { translate: '0px 0px' }])
  assert.equal(el.played[1].duration, H.HOME_LAND_MS)
  assert.equal(hand.land({ x: 1, y: 1 }, false), null) // reduced motion: it is there
})

test('Esc puts the layout back and leaves no step in the history; no other key acts on what is in the hand', () => {
  const release = page.slice(page.indexOf('async function release('), page.indexOf('const onUp ='))
  assert.match(release, /widgets\.value = was\.base\s+if \(!back\) \{[^}]*change\(next/)
  const key = page.slice(page.indexOf('function onHandKey('), page.indexOf('// the grid has just given'))
  assert.match(key, /e\.stopPropagation\(\)/)
  assert.match(key, /if \(e\.key !== 'Escape'\) return\s+e\.preventDefault\(\)\s+cancelHand\(\)/)
  // a gesture leaves nothing listening
  const added = [...page.slice(page.indexOf('function begin('), page.indexOf('function onMove(')).matchAll(/addEventListener\('(\w+)'/g)].map((m) => m[1])
  for (const name of added) assert.match(release, new RegExp(`'${name}'`), name)
})

test('in the hand: no scroll anchoring, the others keep their order in the document, and the keys go on from it after', () => {
  assert.match(page, /\.board\.holding \{ overflow-anchor: none; \}/) // Firefox scrolled for ever after the widget
  assert.match(page, /v-for="p in drawn"/)
  const release = page.slice(page.indexOf('async function release('), page.indexOf('const onUp ='))
  assert.match(release, /was\.id\)\}"\]`\)\?\.focus\(\{ preventScroll: true \}\)/)
})

test('the removed widget is a picture: the real one has gone, and the focus with it', () => {
  const src = readFileSync(new URL('../composables/homeHand.ts', import.meta.url), 'utf8')
  assert.match(src, /'data-widget'/)
  assert.match(src, /ghost\.inert = true/)
  assert.match(page, /\.map\(homeGhost\)/)
})

test('a release the page did not hear lets go of the widget at the next move', () => {
  const page = readFileSync(new URL('../pages/index.vue', import.meta.url), 'utf8')
  assert.match(page, /if \(!\(e\.buttons & 1\)\) \{ cancelHand\(\); return \}/)
})
