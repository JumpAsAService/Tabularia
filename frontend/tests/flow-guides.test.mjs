// The lines a dragged node falls into (composables/flowGuides.ts), without a browser. Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { readFileSync } from 'node:fs'

register('./alias-hooks.mjs', import.meta.url)
const { guideAround, guideFit, guideReach } = await import('~/composables/flowGuides.ts')

const box = (x, y, more = {}) => ({ x, y, width: 170, height: 64, ...more })
const a = box(0, 0)
const b = box(230, 0)

test('on the row of another: tops first, and the line runs from the nearest on each side', () => {
  const fit = guideFit(box(700, 5), [a, b, box(1000, 0)], 8)
  assert.deepEqual([fit.dx, fit.dy], [0, -5])
  assert.deepEqual(fit.row, { x1: 230 - 12, y1: 0, x2: 1170 + 12, y2: 0 })
  assert.equal(fit.column, null)
})

test('the middles, for nodes that are not as tall: nearer than the tops they win, and the link between the two is straight', () => {
  const tall = box(0, 0, { height: 90 })
  assert.equal(guideFit(box(300, 11), [tall], 8).dy, 2) // 13 is the middle of the tall one, less half of its own
  assert.equal(guideFit(box(300, 11), [tall], 8).row.y1, 45)
  assert.equal(guideFit(box(300, 3), [tall], 8).dy, -3)
  assert.equal(guideFit(box(600, 11), [tall], 8).dy, 0) // the middle of one far away is no line to a hand
  // nearly as tall: by the tops, a middle a pixel off would only look wrong
  assert.equal(guideFit(box(300, 2), [box(0, 0, { height: 68 })], 8).dy, -2)
})

test('one step of the chain from the node beside it, on either side, measured under the two', () => {
  const after = guideFit(box(236, 3), [a], 8)
  assert.deepEqual([after.dx, after.dy], [-6, -3])
  assert.deepEqual(after.step, { x1: 170, y1: 74, x2: 230, y2: 74 })
  const before = guideFit(box(-226, 0), [a], 8)
  assert.equal(before.dx, -4)
  assert.deepEqual(before.step, { x1: -60, y1: 74, x2: 0, y2: 74 })
  // after a wide one there is the same air
  assert.equal(guideFit(box(364, 0), [box(0, 0, { width: 300 })], 8).dx, -4)
})

test('in the column of one above or below, by the side or by the middle; a node it lies on gives nothing', () => {
  const fit = guideFit(box(4, 200), [a], 8)
  assert.deepEqual([fit.dx, fit.dy], [-4, 0])
  assert.deepEqual(fit.column, { x1: 0, y1: -12, x2: 0, y2: 264 + 12 })
  assert.equal(guideFit(box(18, 200, { width: 130 }), [a], 8).dx, 2)
  assert.deepEqual(guideFit(box(6, 6), [a], 8), { dx: 0, dy: 0, row: null, column: null, step: null })
})

test('out of reach nothing pulls; of two lines the nearer, and of two as near the one of the nearer node', () => {
  assert.deepEqual(guideFit(box(700, 9), [a], 8), { dx: 0, dy: 0, row: null, column: null, step: null })
  assert.equal(guideFit(box(700, 4), [a, box(2000, 6)], 8).dy, 2)
  assert.equal(guideFit(box(700, 4), [box(480, 0), box(4000, 8)], 8).dy, -4)
  assert.equal(guideFit(box(700, 4), [], 8).dy, 0)
})

test('the reach is the same on the screen, and from far off it does not take the whole canvas', () => {
  assert.equal(guideReach(1), 8)
  assert.equal(guideReach(2), 4)
  assert.equal(guideReach(0.2), 14)
})

test('several nodes in the hand are one box', () => {
  assert.deepEqual(guideAround([box(10, 20), box(240, 100)]), { x: 10, y: 20, width: 400, height: 144 })
  assert.equal(guideAround([]), null)
})

// Vue Flow, as far as a drag goes: it writes where the hand has the node, then tells
test('Esc puts the node back and leaves it there, whatever the hand does after; with the hand empty Esc is not its own', async () => {
  const { useFlowGuides } = await import('~/composables/useFlowGuides.ts')
  globalThis.window ??= new EventTarget()
  globalThis.CSS ??= { escape: (s) => s }
  const node = (id, x, y) => ({ id, position: { x, y }, dimensions: { width: 170, height: 64 } })
  const held = [node('a', 0, 0), node('b', 0, 100)], all = [...held, node('c', 600, 0)]
  const flow = { viewport: { value: { x: 0, y: 0, zoom: 1 } }, dimensions: { value: { width: 2000, height: 900 } }, getNodes: { value: all }, findNode: (id) => all.find((n) => n.id === id) }
  let closed = 0
  const guides = useFlowGuides(flow, { value: null }, () => { closed++ })
  const press = (key) => { const e = Object.assign(new Event('keydown', { cancelable: true, bubbles: true }), { key }); window.dispatchEvent(e); return e.defaultPrevented }
  const to = (x) => { held.forEach((n, i) => { n.position = { x, y: 300 + i * 100 } }); guides.over(false) }
  guides.take(held)
  to(200)
  assert.equal(held[0].position.x, 200)
  assert.equal(press('Escape'), true)
  assert.deepEqual(held.map((n) => n.position), [{ x: 0, y: 0 }, { x: 0, y: 100 }])
  assert.equal(guides.lines.value, null)
  to(420) // the button is still down
  press('Escape')
  assert.deepEqual(held.map((n) => n.position), [{ x: 0, y: 0 }, { x: 0, y: 100 }])
  guides.drop()
  assert.equal(closed, 1) // the link that had opened closes, once
  assert.equal(press('Escape'), false) // the hand is empty: Esc is the others'
  guides.take(held)
  to(200)
  guides.drop()
  assert.equal(held[0].position.x, 200) // and the next drag is a drag
})

test('the lift never touches the transform, which is the node\'s place; with less motion nothing rises', () => {
  const css = readFileSync(new URL('../components/edges/FlowGuides.vue', import.meta.url), 'utf8')
  const rise = css.indexOf('translate: 0 -3px')
  assert.ok(rise > css.indexOf('@media (prefers-reduced-motion: no-preference)'))
  assert.doesNotMatch(css, /[\s;{]transform:|transition:[^;]*transform|transition: all/)
  // the link that opens is the answer then, not the lines
  const editor = readFileSync(new URL('../components/FlowEditor.vue', import.meta.url), 'utf8')
  assert.match(editor, /<FlowGuides :lines="splice\.open\.value \? null : guides\.lines\.value" \/>/)
  // the place in line is written before the links are asked what is under the node
  assert.match(editor, /guides\.over\(event\.altKey\)[\s\S]{0,300}splice\.over\(/)
})
