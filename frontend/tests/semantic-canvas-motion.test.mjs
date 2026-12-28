// The tables of the semantic model's canvas on the way to their places (composables/semanticCanvasMotion.ts,
// composables/useCardsOnTheirWay.ts), and the place a drop from the catalog is promised.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { readFileSync } from 'node:fs'

register('./alias-hooks.mjs', import.meta.url)
globalThis.window = { addEventListener() {}, matchMedia: () => ({ matches: false }) }
const { ref, computed } = await import('vue')
const M = await import('../composables/semanticCanvasMotion.ts')
const C = await import('../composables/semanticCanvas.ts')
const D = await import('../composables/semanticDesign.ts')
const W = await import('../composables/useCardsOnTheirWay.ts')
const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8')

const model = () => {
  let m = D.setFacts(D.emptyModel(), 1, 'sales')
  m = D.addTable(m, { alias: 'customers', datasource_id: 2, from: 'sales', on: [['customer_id', 'id']] })
  return D.addTable(m, { alias: 'products', datasource_id: 3, from: 'sales', on: [['product_id', 'id']] })
}

test('only the cards that were there and have another place go to it', () => {
  const was = new Map([['a', { x: 0, y: 0 }], ['b', { x: 10, y: 10 }], ['c', { x: 5, y: 5 }]])
  const to = { a: { x: 0.4, y: 0 }, b: { x: 200, y: 10 }, c: { x: 50, y: 5 }, d: { x: 1, y: 1 } }
  assert.deepEqual(M.cardMoves(was, to, ['a', 'b', 'd']), [{ id: 'b', x: 200, y: 10 }]) // a has not moved, d is new, c is not drawn
  // one on its way to that very place is in a slide already; one on its way elsewhere is not
  assert.deepEqual(M.cardMoves(was, to, ['b', 'c'], new Map([['b', { x: 200, y: 10 }], ['c', { x: 0, y: 0 }]])), [{ id: 'c', x: 50, y: 5 }])
})

test('a card is in view with its sides and its head in it, however tall it is', () => {
  const pane = { width: 1000, height: 600 }
  const view = { x: 0, y: 0, zoom: 1 }
  const card = (x, y) => ({ x, y, width: 260, height: 284 })
  assert.equal(M.boxesInView([card(0, 0), card(740, 560)], view, pane), true)
  assert.equal(M.boxesInView([card(0, 0), card(-1, 100)], view, pane), false) // out on the left
  assert.equal(M.boxesInView([card(0, 0), card(741, 100)], view, pane), false)
  assert.equal(M.boxesInView([card(0, 561)], view, pane), false) // its head is under the bottom
  assert.equal(M.boxesInView([card(0, 561)], { x: 10, y: 10, zoom: 0.5 }, pane), true)
})

test('the side of the joins changes when a card passes to the other side of its own', () => {
  const m = model()
  const at = { sales: { x: 0, y: 0 }, customers: { x: 380, y: 0 }, products: { x: -380, y: 0 } }
  assert.equal(M.sidesOf(m, at), 'rl')
  assert.equal(M.sidesOf(m, { ...at, customers: { x: 1, y: 0 } }), 'rl')
  assert.equal(M.sidesOf(m, { ...at, customers: { x: -1, y: 0 } }), 'll')
  // and it is the side the joins are drawn from
  assert.deepEqual(C.joinEdges(m, at, () => []).map((e) => e.sourceHandle), ['r', 'l'])
})

test('a free place looked for again is the same place: what the drop is promised is where it goes', () => {
  const taken = [{ x: 0, y: 0, w: 260, h: 284 }, { x: 0, y: 330, w: 260, h: 100 }]
  const spot = C.freeSpot(taken, { x: 40, y: 100 }, 260, 200)
  assert.ok(taken.every((r) => !C.overlaps({ ...spot, w: 260, h: 200 }, r)))
  assert.deepEqual(C.freeSpot(taken, spot, 260, 200), spot)
  assert.deepEqual(C.freeSpot(taken, { x: 900, y: 7 }, 260, 200), { x: 900, y: 7 })
})

test('the view goes with the cards, stops for the person, and what waits for the end comes at the end', () => {
  const views = []
  const cards = new Map([['sales', { id: 'sales', position: { x: 0, y: 0 } }], ['customers', { id: 'customers', position: { x: -500, y: 0 } }], ['products', { id: 'products', position: { x: -380, y: 0 } }]])
  const flow = { findNode: (id) => cards.get(id), getNodes: ref([...cards.values()]), viewport: ref({ x: 0, y: 0, zoom: 1 }), setViewport: (v) => { views.push(v) } }
  const at = ref({ sales: { x: 0, y: 0 }, customers: { x: 380, y: 0 }, products: { x: -380, y: 0 } })
  const root = ref({ getBoundingClientRect: () => ({ width: 1000, height: 600 }) })
  const quiet = console.warn
  console.warn = () => {} // no component is mounted here
  const frames = []
  globalThis.requestAnimationFrame = (f) => frames.push(f)
  globalThis.cancelAnimationFrame = () => {}
  const w = W.useCardsOnTheirWay(flow, root, model, computed(() => at.value))
  console.warn = quiet
  const said = []
  w.onceThere(() => said.push('at once'))
  w.leaving(['customers'], w.seen())
  assert.equal(M.sidesOf(model(), w.facing.value), 'll') // its join leaves from the side the card is seen on
  w.onceThere(() => said.push('there'))
  const first = w.along(w.viewTo([{ x: 0, y: 0, width: 640, height: 300 }]))
  first(0.5)
  assert.equal(views.length, 1)
  assert.equal(M.sidesOf(model(), w.facing.value), 'll')
  cards.get('customers').position = { x: 100, y: 0 }
  first(0.8)
  assert.equal(M.sidesOf(model(), w.facing.value), 'rl')
  w.stopView() // the wheel
  first(0.9)
  assert.equal(views.length, 2)
  const second = w.along(null)
  first(1) // the slide before is told to end as another starts: it says nothing
  assert.deepEqual(said, ['at once'])
  second(1)
  assert.deepEqual(said, ['at once', 'there'])
  assert.equal(w.facing.value, at.value)
  assert.equal(views.length, 2)
  // the canvas goes with its view half way, and only then: once ended, or taken by the hand, it stays
  w.glideView((k) => views.push(k))
  w.endView()
  assert.equal(views.at(-1), 1)
  const n = views.length
  w.endView()
  w.glideView((k) => views.push(k))
  w.stopView()
  w.endView()
  assert.equal(views.length, n)
  // taken by the hand on the way: no light on a join that is being pulled about
  w.leaving(['customers'], w.seen())
  w.onceThere(() => said.push('never'))
  w.along(null)
  w.handTakes()
  assert.deepEqual(said, ['at once', 'there'])
})

test('the canvas slides after a press only, keeps its view, and promises the place of a drop', () => {
  const canvas = read('../components/semantic/SmCanvas.vue')
  assert.match(canvas, /const moves = hand && cardMoves\(was, at\.value, aliases, slideTo\)\.length \? changed : \[\]/)
  assert.doesNotMatch(canvas, /setTimeout\(\(\) => \{ if \(!allInView/)
  assert.match(canvas, /emit\('drop-datasource', id, onto, dropAt\(e, id\)\.spot\)/)
  assert.match(canvas, /root\.value\?\.contains\(e\.relatedTarget as Node \| null\)/)
  // left on its way, the view is kept where it was going
  assert.match(canvas, /onBeforeUnmount\(\(\) => \{ endView\(\); if \(fitted\) emit\('view', \{ \.\.\.viewport\.value \}\) \}\)/)
  // a new card grows once it has been measured: small, its handles would be read where they are not
  assert.match(canvas, /growing\.value\.every\(\(a\) => findNode\(a\)\?\.dimensions\.width\)/)
  assert.equal(canvas.match(/buildFlow\(/g).length, 1)
  // moved while the others are on their way: what is saved is where they go
  assert.equal(canvas.match(/slideTo\.get\(n\.id\) \?\? n\.position/g).length, 2)
  assert.match(read('../pages/semantic-models/[id].vue'), /:view="canvasView" @view="canvasView = \$event"/)
  // Vue writes the ghost once: a drag writes it straight
  assert.match(read('../components/semantic/SmDropGhost.vue'), /if \(!stuck && Math\.abs\(jump\) > 24 && !reducedMotion\(\)\)/)
})
