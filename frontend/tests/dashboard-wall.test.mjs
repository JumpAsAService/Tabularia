// The whole dashboard going to the wall (composables/dashboardWall.ts).
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const { WALL_IN_MS, WALL_OUT_MS, WALL_MAX_PX, wallMoves, wallTravel } = await import('../composables/dashboardWall.ts')

const spots = (list) => new Map(list.map(([id, left, top]) => [id, { left, top }]))
const read = (path) => readFileSync(new URL(path, import.meta.url), 'utf8')

test('each tile travels its own way, seen from the window', () => {
  const { moves, far } = wallMoves(spots([['a', 24, 275], ['b', 355, 275]]), spots([['a', 16, 88], ['b', 351, 88]]))
  assert.equal(far, false)
  assert.deepEqual(moves.get('a'), { x: 8, y: 187 })
  assert.deepEqual(moves.get('b'), { x: 4, y: 187 })
})

test('a page scrolled far has nowhere to follow them from: they fade in', () => {
  assert.equal(wallMoves(spots([['a', 24, -500]]), spots([['a', 16, 88]])).far, true)
  assert.equal(wallMoves(spots([['a', 24, 88 + WALL_MAX_PX]]), spots([['a', 24, 88]])).far, false)
})

test('a second press takes over from where the tiles are, and the way back is shorter', () => {
  let top = 275
  const log = []
  const el = { dataset: { tile: 'a' }, getBoundingClientRect: () => ({ left: 24, top }), animate: (frames, how) => { log.push([frames[0], how.duration]); return { cancel: () => log.push('cancel') } } }
  const board = { querySelectorAll: () => [el] }
  let go = wallTravel(board, '[data-tile]', WALL_IN_MS)
  top = 88
  go()
  top = 120 // half way, as the animation shows it
  go = wallTravel(board, '[data-tile]', WALL_OUT_MS)
  top = 275
  go()
  assert.deepEqual(log, [[{ transform: 'translate(0px, 187px)' }, WALL_IN_MS], 'cancel', [{ transform: 'translate(0px, -155px)' }, WALL_OUT_MS]])
  assert.ok(WALL_OUT_MS < WALL_IN_MS && WALL_IN_MS <= 300)
})

test('the page: a press moves, Esc and keys change at once, and the screen is asked for after the travel', () => {
  const page = read('../pages/dashboard.vue')
  assert.match(page, /const travel = motionPress\(\) \? grid\.value\?\.travel\(WALL_IN_MS\) : null/)
  assert.match(page, /screenAfter\(travel \? WALL_IN_MS : 0, askFullScreen\)/)
  assert.match(page, /e\.key === 'Escape' && wall\.value\) leaveWall\(true, false\)/)
  assert.match(page, /leaveWall\(!grid\.value\?\.shut\(\), false\)/)
  assert.match(page, /if \(travel\) document\.querySelector\('\.topbar'\)\?\.animate/)
  assert.match(read('../components/dashboard/DashboardGrid.vue'), /defineExpose\(\{ shut, travel \}\)/)
})
