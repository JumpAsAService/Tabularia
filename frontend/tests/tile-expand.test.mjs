// A tile as large as the window (components/dashboard/TileExpand.vue): where it grows from, which key asks
// for it, and that it stays out of the designer.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const E = await import('../composables/dashboardExpand.ts')
const read = (path) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8')

test('the panel starts over the tile, at one scale for both sides, cut to its shape', () => {
  const { from, to } = E.growFrames({ left: 0, top: 0, width: 200, height: 200 }, { left: 100, top: 100, width: 1000, height: 500 }, 8)
  // the larger ratio covers the tile: 200/500; the corners meet, and the width beyond the tile is clipped
  assert.equal(from.transform, 'translate(-400px, -250px) scale(0.4)')
  assert.equal(from.clipPath, 'inset(0px 500px 0px 0px round 20px)')
  assert.equal(to.transform, 'translate(0px, 0px) scale(1)')
  assert.match(to.clipPath, /^inset\(-60px -60px /)
})

test('a tile as wide as the window does not grow past the panel', () => {
  assert.match(E.growFrames({ left: 0, top: 0, width: 1400, height: 300 }, { left: 0, top: 0, width: 1000, height: 700 }).from.transform, /scale\(1\)$/)
})

test('a plain «e», away from fields, lists and dialogs, and only if nobody took it', () => {
  const at = (selector) => ({ closest: (list) => (list.includes(selector) ? {} : null) })
  assert.ok(E.asksToGrow({ key: 'e' }))
  assert.ok(E.asksToGrow({ key: 'E' }))
  for (const extra of [{ ctrlKey: true }, { metaKey: true }, { altKey: true }, { repeat: true }, { defaultPrevented: true }]) {
    assert.ok(!E.asksToGrow({ key: 'e', ...extra }), JSON.stringify(extra))
  }
  for (const selector of ['input', 'textarea', '[role="combobox"]', '[role="dialog"]']) assert.ok(!E.asksToGrow({ key: 'e', target: at(selector) }), selector)
  assert.ok(!E.asksToGrow({ key: 'f' }))
})

test('only the viewer lets a tile grow, never the designer', () => {
  assert.match(read('pages/dashboard.vue'), /<DashboardGrid[\s\S]*?\bexpandable\b/)
  assert.ok(!read('components/dashboard/designer/DdCanvas.vue').includes('expandable'))
})
