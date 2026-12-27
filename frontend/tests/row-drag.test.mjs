// Dragging an object of Explore onto a folder (composables/rowDrag.ts and components/explore/RowDrag.vue).
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const { DRAG_PX, EDGE_PX, PILE_MOST, carryAll, dragStarts, dragVerdict, edgeScroll, pileCopies } = await import('../composables/rowDrag.ts')
const read = (path) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8')

test('a press is a click until the pointer has gone a few pixels', () => {
  assert.equal(dragStarts(DRAG_PX - 2, 0), false)
  assert.equal(dragStarts(DRAG_PX, 0), true)
  assert.equal(dragStarts(-5, -5), true)
})

test('the page scrolls only at its edges, faster nearer to them', () => {
  assert.equal(edgeScroll(400, 800), 0)
  assert.equal(edgeScroll(EDGE_PX, 800), 0)
  assert.ok(edgeScroll(40, 800) < 0)
  assert.ok(edgeScroll(2, 800) < edgeScroll(40, 800))
  assert.ok(edgeScroll(798, 800) > edgeScroll(760, 800))
  assert.equal(edgeScroll(-200, 800), edgeScroll(0, 800))
})

test('a folder takes what may move there, and opens under a rest', () => {
  const flow = { from: 1, into: new Set([2, 3]), banned: new Set() }
  assert.deepEqual(dragVerdict(2, flow, 1), { drop: true, open: true })
  // the folder it is already in takes nothing, and is open already
  assert.deepEqual(dragVerdict(1, flow, 1), { drop: false, open: false })
  // gone into another folder, the way back opens and the sheet there takes it
  assert.deepEqual(dragVerdict(1, flow, 2), { drop: false, open: true })
  assert.deepEqual(dragVerdict(2, flow, 2), { drop: true, open: false })
  assert.deepEqual(dragVerdict(null, flow, 1), { drop: false, open: false })
  // the top level holds folders only: one goes there, nothing is dropped on it
  assert.deepEqual(dragVerdict('home', flow, 2), { drop: false, open: true })
  assert.deepEqual(dragVerdict('home', flow, null), { drop: false, open: false })
})

test('a folder is never dropped into itself, nor opened while it is carried', () => {
  const folder = { from: null, into: new Set([7]), banned: new Set([4, 5]) }
  assert.deepEqual(dragVerdict(4, folder, null), { drop: false, open: false })
  assert.deepEqual(dragVerdict(5, folder, null), { drop: false, open: false })
  assert.deepEqual(dragVerdict(7, folder, null), { drop: true, open: true })
})

test('what Explore drags is what its menu moves, and the drop can be taken back', () => {
  const s = read('components/ProjectBrowser.vue')
  assert.match(s, /function pickDrag[\s\S]*?a\.id === 'move'\)\) return null/)
  assert.match(s, /into: new Set\(moveTargets\(row\)\.map/)
  assert.match(s, /group\.move\(carried, folder\)\n\s*else if \(carried\[0\]\) moveRow\(carried\[0\], folder, true\)/)
  assert.match(s, /run: \(\) => moveRow\(moved, from, false\)/)
  // the path and the sheet are places to drop on
  for (const mark of ['data-drop="home"', ':data-drop="p.id"', 'data-drop="here"']) assert.ok(s.includes(mark), mark)
})

test('mouse and pen only, one look a frame, no listener left behind', () => {
  const d = read('components/explore/RowDrag.vue')
  assert.match(d, /e\.pointerType === 'touch'/)
  assert.equal(d.match(/elementFromPoint/g).length, 1)
  assert.match(d, /onBeforeUnmount\([\s\S]*cancelAnimationFrame[\s\S]*end\(\)/)
  assert.match(d, /e\.key !== 'Escape'/)
  assert.match(d, /prefers-reduced-motion: reduce/)
  // its rules are for the whole page: the classes the dialog of a run has too are named under the ghost
  const css = d.slice(d.indexOf('<style>'))
  for (const c of ['rd-card', 'rd-hint']) assert.doesNotMatch(css, new RegExp(`^\\.${c}\\b`, 'm'), c)
})

test('a folder takes a pile only if it can take every one of them', () => {
  const flow = { from: 1, into: new Set([2, 3, 4, 5]), banned: new Set() }
  const folder = { from: 1, into: new Set([3, 6]), banned: new Set([4, 5]) } // 5 is inside 4
  const all = carryAll([flow, folder])
  assert.equal(all.from, 1)
  assert.deepEqual([...all.into], [3])
  assert.deepEqual([...all.banned], [4, 5])
  assert.deepEqual(dragVerdict(3, all, 1), { drop: true, open: true })
  assert.deepEqual(dragVerdict(2, all, 1), { drop: false, open: true }) // the folder may not go there
  assert.deepEqual(dragVerdict(5, all, 1), { drop: false, open: false })
  assert.deepEqual([...carryAll([flow]).into], [2, 3, 4, 5])
})

test('the pile is gathered from the rows in sight, the nearest first, six cards at most', () => {
  const rows = Array.from({ length: 12 }, (_, i) => ({ key: `r${i}`, top: i * 40, bottom: i * 40 + 34 }))
  const copies = pileCopies(rows, 'r5', 400)
  assert.equal(copies.length, PILE_MOST - 1)
  assert.deepEqual(copies.slice(0, 2).map((c) => c.key).sort(), ['r4', 'r6'])
  assert.ok(copies.every((c) => c.flies && c.key !== 'r5'))
  // the others scrolled away: they are in the pile, and fly from nowhere
  const far = pileCopies([{ key: 'a', top: 10, bottom: 44 }, { key: 'b', top: -300, bottom: -266 }, { key: 'c', top: 900, bottom: 934 }, { key: 'd', top: 940, bottom: 974 }], 'a', 400)
  assert.deepEqual(far, [{ key: 'b', flies: false }, { key: 'c', flies: false }])
})

test('the pile is made of copies, already made with reduced motion, and dealt back by Esc', () => {
  const d = read('components/explore/RowDrag.vue')
  assert.match(d, /v-for="\(c, i\) in copies"/)
  assert.match(d, /if \(!item\.value\?\.pile \|\| calm\(\)\) return/)
  assert.match(d, /how === 'back' && props\.here === origin && !calm\(\)\) \{ deal\(\)/)
})
