// The one that moves the view of the canvas (composables/canvasCamera.ts, useCanvasCamera.ts): what is in sight, where
// the view goes and in how long; and that it goes only when asked, one mover for all, stopped by a hand.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { readFileSync } from 'node:fs'

register('./alias-hooks.mjs', import.meta.url)
const { boxInView, viewOn, nearZoom, viewsApart, followMs, FOLLOW_MS, wayTo, stripAbove, stripFoot } = await import('../composables/canvasCamera.ts')
const read = (path) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8')

const pane = { width: 800, height: 500 }
const box = { x: 100, y: 100, width: 200, height: 60 }
const still = { x: 0, y: 0, zoom: 1 }

test('a node is in sight when the whole of it is', () => {
  assert.equal(boxInView(box, still, pane), true)
  assert.equal(boxInView(box, { x: -100, y: 0, zoom: 1 }, pane), false, 'at the very edge')
  assert.equal(boxInView(box, { x: 510, y: 0, zoom: 1 }, pane), false, 'half out')
  assert.equal(boxInView(box, { x: 0, y: 0, zoom: 3 }, pane), false)
})
test('what is larger than the pane is in sight when it holds its middle: there is nowhere better to go', () => {
  const loop = { x: 0, y: 100, width: 1200, height: 60 }
  assert.equal(boxInView(loop, still, pane), true)
  assert.equal(boxInView(loop, { x: 500, y: 0, zoom: 1 }, pane), false)
})
test('the view on a node puts its middle where it is asked, and that is in sight', () => {
  const v = viewOn(box, pane, 1.5, { x: 0.4, y: 0.5 })
  assert.deepEqual([200 * 1.5 + v.x, 130 * 1.5 + v.y], [320, 250])
  assert.equal(boxInView(box, v, pane), true)
})
test('to work on a node the zoom comes near and never goes back; a large one is taken whole', () => {
  assert.equal(nearZoom(box, pane, 0.5, 1.1), 1.1)
  assert.equal(nearZoom(box, pane, 1.4, 1.1), 1.4)
  const whole = nearZoom({ ...box, width: 1600, height: 900 }, pane, 0.5, 1.1)
  assert.ok(whole < 0.5 && whole * 1600 <= pane.width)
})
test('a step beside takes under half a second, the other end of the flow never three quarters of one', () => {
  const beside = viewsApart(still, { x: -400, y: 0, zoom: 1 }, pane)
  assert.equal(beside, 0.5)
  assert.equal(followMs(beside), FOLLOW_MS)
  assert.ok(followMs(3) > FOLLOW_MS && followMs(40) === 720)
})
test('the arrow points where the node is', () => {
  const at = (x, y) => wayTo({ x: x - 100, y: y - 30, width: 200, height: 60 }, still, pane)
  assert.deepEqual([at(2000, 250), at(400, 2000), at(-900, 250), at(400, -900)], [0, 90, 180, -90])
})

test('one mover: nothing of a run touches the view but the camera, and it goes only when asked', () => {
  const cam = read('composables/useCanvasCamera.ts')
  for (const f of ['composables/useRunSteps.ts', 'components/ui/RunSteps.vue', 'components/ui/RunFollow.vue']) assert.doesNotMatch(read(f), /setViewport|setCenter|fitView/, f)
  assert.equal(cam.match(/setViewport\(/g).length, 1)
  assert.match(cam, /const following = ref\(false\)/)
  assert.match(cam, /reducedMotion\(\) \? 0 : ms/)
  // in sight already: it stays where it is
  assert.match(cam, /if \(!box \|\| boxInView\(/)
  const strip = read('components/ui/RunFollow.vue')
  assert.match(strip, /if \(following\.value && \(broke \?\? id\)\) props\.camera\.show/)
})
test('a hand on the canvas stops it where it is, on a node too; what asks the camera something does not', () => {
  const cam = read('composables/useCanvasCamera.ts')
  const hand = cam.slice(cam.indexOf('function stay'), cam.indexOf('return { following'))
  assert.match(hand, /closest\?\.\('\[data-camera\]'\)\) return/)
  assert.match(hand, /following\.value = false/)
  assert.match(hand, /interrupt\(\)/)
  // a step carried from the palette and a file from the desktop press nothing on the canvas: they come over it
  for (const kind of ['pointerdown', 'wheel', 'dragenter']) assert.equal(hand.match(new RegExp(`EventListener\\('${kind}', handOn`, 'g')).length, 2, `${kind}: put and taken away`)
})
test('what opens at a point of the canvas, or moves a node, without a press there keeps the view still under it', () => {
  const editor = read('components/FlowEditor.vue')
  const body = (name) => { const from = editor.indexOf(`function ${name}(`); return editor.slice(from, editor.indexOf('\n}\n', from)) }
  // the ring from the keyboard and from «+ Operation», the list of the links, Shift with an arrow, a node gone to
  for (const name of ['openQuickMenuBeside', 'openLinkPicker', 'onCanvasKeys', 'revealNode']) assert.match(body(name), /camera\.stay\(\)/, name)
  // before the place it opens at is read
  assert.ok(body('openQuickMenuBeside').indexOf('camera.stay()') < body('openQuickMenuBeside').indexOf('getViewport()'))
  assert.ok(body('openLinkPicker').indexOf('camera.stay()') < body('openLinkPicker').indexOf('.show(id)'))
})
test('on a narrow canvas the strip of a run lies over the minimap, and no step is «in sight» under it', () => {
  const at = (width) => ({ width, height: 490 })
  for (const w of [330, 480, 599]) assert.equal(stripAbove(at(w)), true, String(w))
  for (const w of [0, 600, 818, 1400]) assert.equal(stripAbove(at(w)), false, String(w)) // 0: not measured yet
  assert.ok(stripFoot(at(480)) > stripFoot(at(818)))
  const strip = read('components/ui/RunFollow.vue')
  const over = Number(strip.match(/\.run-follow\.above \{ right: 14px; bottom: (\d+)px; \}/)[1])
  assert.ok(over + 34 <= stripFoot(at(480)), 'the strip is within the foot that is kept clear')
  assert.match(read('composables/useCanvasCamera.ts'), /height - stripFoot\(\{ width, height \}\)/)
})
