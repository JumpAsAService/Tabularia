// A list put in order by hand (composables/handSort.ts) and where it is used: the columns of
// «Reorder columns» and the keys of a sort (components/ui/ParamForm.vue).
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { readFileSync } from 'node:fs'

register('./alias-hooks.mjs', import.meta.url)
const { BOUNCE_PX, SETTLE_MS, createHandSort, handIndex, handPlace, handPull, handRest, handSettle, handShift, handStretch } = await import('../composables/handSort.ts')
const form = readFileSync(new URL('../components/ui/ParamForm.vue', import.meta.url), 'utf8')

/** Rows of these heights, 4px apart, the first at 100. */
const stack = (...heights) => { let top = 100; return heights.map((height) => { const b = { top, height }; top += height + 4; return b }) }
/** Where every row is seen, in the order of the page once let go. */
const seen = (boxes, from, to) => {
  const order = boxes.map((_, i) => i)
  order.splice(to, 0, ...order.splice(from, 1))
  return order.map((i) => boxes[i].top + (i === from ? handRest(boxes, from, to) : handShift(boxes, from, to, i)))
}

test('what is seen while a row is held is where the rows are once it is let go, whatever their heights', () => {
  const heights = [30, 48, 30, 64, 30]
  const boxes = stack(...heights)
  for (let from = 0; from < 5; from++) {
    for (let to = 0; to < 5; to++) {
      const then = [...heights]
      then.splice(to, 0, ...then.splice(from, 1))
      assert.deepEqual(seen(boxes, from, to), stack(...then).map((b) => b.top), `${from} to ${to}`)
    }
  }
})

test('the others make room at half the way, and a trembling hand does not flutter them', () => {
  const boxes = stack(30, 30, 30, 30)
  assert.equal(handPlace(boxes, 0, 16, 0), 0)
  assert.equal(handPlace(boxes, 0, 20, 0), 1)
  // just back over the half: still there, and home a little further
  assert.equal(handPlace(boxes, 0, 16, 1), 1)
  assert.equal(handPlace(boxes, 0, 14, 1), 0)
  // a fast hand crosses more than one between two frames, and never leaves the list
  assert.equal(handPlace(boxes, 0, 90, 0), 3)
  assert.equal(handPlace(boxes, 3, -500, 3), 0)
})

test('the numbers follow the hand', () => {
  assert.deepEqual([0, 1, 2, 3].map((i) => handIndex(i, null)), [0, 1, 2, 3])
  assert.deepEqual([0, 1, 2, 3].map((i) => handIndex(i, { from: 3, to: 0 })), [1, 2, 3, 0])
  assert.deepEqual([0, 1, 2, 3].map((i) => handIndex(i, { from: 1, to: 2 })), [0, 2, 1, 3])
})

test('past the ends the row resists, and stays near', () => {
  assert.equal(handStretch(40, -10, 90), 40)
  const a = handStretch(93, -10, 90) - 90
  assert.ok(a > 0.8 && a < 1.1, `a third of the hand at first: ${a}`)
  assert.ok(handStretch(900, -10, 90) <= 98)
  assert.ok(handStretch(-900, -10, 90, 4) >= -14)
})

test('the list goes on by itself at its edges, faster nearer to them', () => {
  assert.equal(handPull(300, 100, 500), 0)
  assert.ok(handPull(490, 100, 500) > handPull(475, 100, 500))
  assert.ok(handPull(110, 100, 500) < 0)
  assert.equal(handPull(900, 100, 500), handPull(2000, 100, 500)) // there is a most
  assert.equal(handPull(130, 100, 160), 0) // a short list still has a middle
})

test('a row lands from where it is, ends in its place and never goes far past it', () => {
  // it is let go at most half a row from its place, and the tallest row is a form's
  for (const dy of [-34, -16, -3, 0, 5, 16, 34]) {
    for (const speed of [-4000, -200, 0, 200, 4000]) {
      const path = handSettle(dy, speed)
      assert.equal(path[0], dy)
      assert.equal(path.at(-1), 0)
      assert.ok(Math.abs(path.at(-2)) < 1, `${dy} at ${speed}: ${path.at(-2)} just before the end`)
      const past = Math.max(...path.map((y) => (dy > 0 ? -y : dy < 0 ? y : Math.abs(y))))
      assert.ok(past <= BOUNCE_PX + 0.01, `${dy} at ${speed}: ${past} past its place`)
    }
  }
  assert.ok(SETTLE_MS <= 300)
  // it does take the hand's speed: thrown towards its place it is there sooner
  assert.ok(handSettle(16, -200)[3] < handSettle(16, 0)[3])
})

test('the node hears of the new order once, when the row lands', () => {
  for (const hand of ['columnHand', 'sortHand']) {
    const body = form.slice(form.indexOf(`const ${hand} = createHandSort(`), form.indexOf('\n})\n', form.indexOf(`const ${hand} = `)))
    assert.equal(body.match(/emitUpdate\(\)/g).length, 1, hand)
    // and v-rows does not move again what has made room already
    assert.match(body, /landed = true/)
    assert.doesNotMatch(body.slice(0, body.indexOf('drop(')), /emitUpdate/)
  }
  assert.match(form, /way: byHand\(\) && !rebuilt && !landed \? 0 as const : null/)
  // a form rebuilt under the hand lets it go
  assert.match(form, /function rebuild\(\) \{\n  rebuilt = true\n  clearTimeout\(carrying\)\n  columnHand\.stop\(\)\n  sortHand\.stop\(\)/)
  assert.doesNotMatch(form, /draggable="true"|@dragstart/)
})

test('the columns are put in order by the keyboard too, with one stop of Tab', () => {
  assert.match(form, /role="listbox"[^>]*@keyup="onReorderRelease"/)
  assert.match(form, /:tabindex="name === reorderStop \? 0 : -1"/)
  assert.match(form, /aria-keyshortcuts="Shift\+ArrowUp Shift\+ArrowDown"/)
  assert.match(form, /if \(e\.repeat\) carrying = setTimeout\(onReorderRelease, 250\)\n  else emitUpdate\(\)/)
})

/** Just enough of a page for the hand: a list of rows 30px tall, 4px apart, whose animations end when told to. */
function page(names) {
  const heard = {}
  const doc = { documentElement: { dataset: {} }, body: null, activeElement: null }
  doc.body = doc.activeElement = { name: 'body' }
  const list = { dataset: {}, scrollHeight: 100, clientHeight: 100, parentElement: null, rows: [], querySelectorAll: () => [...list.rows] }
  const going = new Set()
  const row = (name) => {
    const el = {
      name, dataset: {}, style: { translate: '' }, parentElement: list, isConnected: true,
      closest: (s) => (s === '.row' || s === '[data-grip]' ? el : null),
      contains: (x) => x === el,
      focus: () => { doc.activeElement = el },
      blur: () => { if (doc.activeElement === el) doc.activeElement = doc.body },
      setPointerCapture() {}, releasePointerCapture() {},
      getAnimations: () => [],
      animate: () => { const a = { playState: 'running', cancel: () => going.delete(a) }; going.add(a); return a },
      getBoundingClientRect: () => ({ top: 100 + list.rows.indexOf(el) * 34 + (parseFloat(el.style.translate.split(' ')[1]) || 0), height: 30 }),
    }
    return el
  }
  list.rows = names.map(row)
  const globals = {
    document: doc,
    window: {
      innerHeight: 800, matchMedia: () => ({ matches: false }), getSelection: () => null,
      addEventListener: (type, fn) => { heard[type] = fn }, removeEventListener: (type) => { delete heard[type] },
    },
    getComputedStyle: (el) => ({ transform: 'none', translate: el.style?.translate || 'none' }),
    requestAnimationFrame: () => 1, cancelAnimationFrame() {},
  }
  const before = Object.fromEntries(Object.keys(globals).map((k) => [k, globalThis[k]]))
  Object.assign(globalThis, globals)
  const pointer = (y, more) => ({ button: 0, buttons: 1, pointerId: 1, pointerType: 'mouse', clientY: y, timeStamp: y, ...more })
  return {
    doc, list,
    order: () => list.rows.map((r) => r.name).join(''),
    row: (name) => list.rows.find((r) => r.name === name),
    /** the press gives the focus after `pointerdown`, as a browser does */
    press(hand, name, y) { const target = this.row(name); hand.take(pointer(y, { target })); target.focus() },
    move: (y) => heard.pointermove?.(pointer(y)),
    async up(y) { heard.pointerup?.(pointer(y, { buttons: 0 })); await null; await null },
    key(key, more) { const e = { key, taken: false, preventDefault() {}, stopPropagation() { this.taken = true }, ...more }; heard.keydown?.(e); return e.taken },
    land: () => { for (const a of [...going]) { going.delete(a); a.playState = 'finished'; a.onfinish?.() } },
    leave: () => Object.assign(globalThis, before),
  }
}
const handOn = (p) => createHandSort({ rows: '.row', drop: (from, to) => { p.list.rows.splice(to, 0, ...p.list.rows.splice(from, 1)) } })

test('a row taken while another lands leaves no mark on it, which would stay over the others', async () => {
  const p = page(['a', 'b', 'c', 'd', 'e'])
  try {
    const hand = handOn(p)
    p.press(hand, 'b', 149); p.move(190); await p.up(190)
    assert.equal(p.order(), 'acbde')
    assert.ok('settling' in p.row('b').dataset)
    p.press(hand, 'e', 251); p.move(245)
    assert.ok(!('settling' in p.row('b').dataset), 'taken while it was landing')
    await p.up(245)
    p.land()
    assert.deepEqual(p.list.rows.filter((r) => 'settling' in r.dataset || 'held' in r.dataset), [])
    assert.ok(!('sorting' in p.list.dataset))
  } finally { p.leave() }
})

test('no key reaches a list with a row in the hand, but Undo does', async () => {
  const p = page(['a', 'b', 'c', 'd'])
  try {
    const hand = handOn(p)
    p.press(hand, 'b', 149)
    assert.equal(p.key('ArrowDown', { shiftKey: true }), false, 'pressed, not yet in the hand')
    // that key put «b» after «c»: the hand takes the order it finds as it lifts
    p.list.rows.splice(2, 0, ...p.list.rows.splice(1, 1))
    p.move(183)
    for (const key of ['ArrowDown', 'Home', 'Enter', 'Delete']) assert.equal(p.key(key), true, key)
    assert.equal(p.key('z', { ctrlKey: true }), false)
    await p.up(183)
    assert.equal(p.order(), 'acdb')
  } finally { p.leave() }
})

test('a drag gives nobody the focus: Esc still stops the preview it started', async () => {
  const p = page(['a', 'b', 'c'])
  try {
    const hand = handOn(p)
    p.press(hand, 'a', 115); p.move(150); await p.up(150)
    assert.equal(p.doc.activeElement, p.doc.body)
    // a press alone gives it (then Shift+arrow), and a row that had it keeps it
    p.press(hand, 'c', 183); await p.up(183)
    assert.equal(p.doc.activeElement.name, 'c')
    p.press(hand, 'c', 183); p.move(140); await p.up(140)
    assert.equal(p.doc.activeElement.name, 'c')
  } finally { p.leave() }
  // from the keyboard the focus stays on the column, and there Esc is the preview's too
  const editor = readFileSync(new URL('../components/FlowEditor.vue', import.meta.url), 'utf8')
  assert.match(editor, /!el\.closest\('\.grid, \.canvas, \.reorder'\)\) return\n    e\.preventDefault\(\)\n    cancelPreview\(\)/)
})
