// The rows of a list that changes (composables/rowsSlide.ts, `v-rows`), the list that stays while
// its next rows are on their way (composables/usePagedList.ts), the columns of the data grid
// (composables/columnsSlide.ts), the light from a flow group's step to the next (composables/
// stepLight.ts) and the nodes that slide (composables/useNodeSlide.ts).
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { readFileSync } from 'node:fs'

register('./alias-hooks.mjs', import.meta.url)
let calm = false
const on = {}
globalThis.window = { addEventListener: (type, f) => { on[type] = f }, matchMedia: () => ({ matches: calm }) }
const R = await import('../composables/rowsSlide.ts')
const C = await import('../composables/columnsSlide.ts')
const { stepsDone } = await import('../composables/stepLight.ts')
const { byHand } = await import('../composables/lastPress.ts')
const read = (path) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8')

// a list of rows 40px high; what is animated is written down
const played = []
const rowEl = (key) => {
  const el = { dataset: { key }, top: 0, getBoundingClientRect: () => ({ left: 0, top: el.top }), animate: (frames) => { played.push([key, frames[0]]); return { cancel() {} } } }
  return el
}
const list = (els) => {
  const box = {
    els,
    getBoundingClientRect: () => ({ left: 0, top: 0 }),
    querySelectorAll: () => { box.els.forEach((el, i) => { el.top = i * 40 }); return box.els },
    animate: (frames) => { played.push(['list', frames[0]]); return { cancel() {} } },
  }
  return box
}
const change = (from, to, opts) => {
  played.length = 0
  const els = new Map([...new Set([...from, ...to])].map((k) => [k, rowEl(k)]))
  const box = list(from.map((k) => els.get(k)))
  const before = R.rowSpots(box)
  box.els = to.map((k) => els.get(k))
  R.moveRows(box, before, opts)
  return played.map(([k, f]) => `${k} ${f.transform ?? 'fade'}`)
}

test('the rows that stay slide, a new one fades in, and the same rows move nothing', () => {
  assert.deepEqual(change(['a', 'b', 'c'], ['a', 'c']), ['c translate(0px, 40px)'])
  assert.deepEqual(change(['a', 'b'], ['x', 'a', 'b']), ['a translate(0px, -40px)', 'b translate(0px, -40px)', 'x fade'])
  assert.deepEqual(change(['a', 'b'], ['a', 'b']), [])
  assert.deepEqual(change([], ['a', 'b']), []) // the first rows arrive (arrive.ts)
  assert.deepEqual(change(['a', 'b'], []), [])
})

test('a page turned comes in from its side as one, and not at all for a key or under reduced motion', () => {
  assert.deepEqual(change(['a', 'b'], ['c', 'd'], { way: 1 }), ['list translateX(14px)'])
  assert.deepEqual(change(['a', 'b'], ['c', 'd'], { way: -1 }), ['list translateX(-14px)'])
  assert.deepEqual(change(['a', 'b'], ['c', 'd'], { way: null }), [])
  calm = true
  assert.deepEqual(change(['a', 'b'], ['b'], {}), [])
  calm = false
})

test('what the hand has just dropped is not moved, nor faded', () => {
  assert.deepEqual(change(['a', 'b'], ['b', 'a'], { held: 'b' }), ['a translate(0px, -40px)'])
  assert.deepEqual(change(['a'], ['a', 'n'], { held: 'n' }), [])
})

test('the pointer counts for as long as a drag takes; a key ends it', () => {
  on.pointerdown({ clientX: 1, clientY: 1 })
  assert.equal(byHand(), true)
  calm = true; assert.equal(byHand(), false); calm = false
  on.keydown()
  assert.equal(byHand(), false)
})

test('a list stays on the page while its next rows are on their way: the skeleton is for an empty one', () => {
  const s = read('composables/usePagedList.ts')
  assert.match(s, /loading\.value = !again && !items\.value\.length/)
  assert.match(s, /turn = motionPress\(\) \? 1 : null/)
  assert.match(s, /turn = motionPress\(\) \? -1 : null/)
  for (const page of ['runs', 'flows', 'datasources', 'dashboards', 'reports', 'connections']) {
    const p = read(`pages/${page}.vue`)
    assert.match(p, /v-rows="way" class="[\w ]*paged" :aria-busy="busy"/, page)
    assert.match(p, /<Pager [^>]*:loading="busy"/, page)
  }
  const css = read('assets/main.css')
  assert.match(css, /\.paged\[aria-busy="true"\] \{ opacity: [\d.]+; transition-delay: 0\.2s; \}/) // a quick answer dims nothing
})

test('the columns that make room move by what separates their places; the one dropped does not', () => {
  const before = new Map([['a', 40], ['b', 140], ['c', 240]])
  const after = new Map([['c', 40], ['a', 140], ['b', 240], ['n', 340]])
  assert.deepEqual([...C.columnShifts(before, after)], [['c', 200], ['a', -100], ['b', -100]])
  assert.deepEqual([...C.columnShifts(before, after, 'c').keys()], ['a', 'b'])
  const s = read('components/ui/DataGrid.vue')
  assert.match(s, /leftsBefore = props\.arrange && [^\n]* && byHand\(\)/) // never by itself in the editor, nor for a key
})

test('the light leaves a step when all of it has gone well, once, and the last step leads nowhere', () => {
  const c = (before, now) => ({ before, now })
  const ok = c(true, true); const just = c(false, true); const no = c(false, false)
  assert.deepEqual(stepsDone([[ok, just], [no], [no]]), [0])
  assert.deepEqual(stepsDone([[ok, ok], [just], [no]]), [1])
  assert.deepEqual(stepsDone([[just], [just], [just]]), [0, 1])
  assert.deepEqual(stepsDone([[just, no], [no]]), [])
  assert.deepEqual(stepsDone([[], [no]]), [])
})

test('«Arrange» slides the tables where they are saved, and a join or a link just made is lit', () => {
  const s = read('components/semantic/SmCanvas.vue')
  const arrange = s.slice(s.indexOf('function arrange()'), s.indexOf('// ── linking two columns'))
  assert.match(arrange, /if \(slides\) slideNodes\(boxes, along\(viewTo\(boxes\)\)\)\s+emit\('layout'/) // what is saved is where they go
  assert.match(s, /onNodeDragStart\(\(\) => \{ light\.drag\(true\); handTakes\(\) \}\)/)
  assert.match(s, /lightEdge\(root\.value, edge, /)
  assert.match(read('components/bayes/BayesCanvas.vue'), /linking = null; lightEdge\(root\.value, edge\)/)
  assert.match(read('composables/flowWave.ts'), /if \(!root \|\| document\.hidden \|\| !byHand\(\)\) return/)
})
