// The columns of a wide data grid (composables/gridColumns.ts, components/ui/DataGrid.vue): which
// ones are drawn while it scrolls sideways, where the rest leave their place, and how one is
// found by its name.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readdirSync, readFileSync } from 'node:fs'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const C = await import('../composables/gridColumns.ts')
const { glideStart, glideEase, GLIDE_MS } = await import('../composables/gridGlide.ts')
const { columnLefts, columnShifts } = await import('../composables/columnsSlide.ts')
const read = (p) => readFileSync(new URL(`../${p}`, import.meta.url), 'utf8')
const wide = (n, w = 100) => C.columnStarts(Array.from({ length: n }, () => w))
const drawn = (slots) => slots.filter((s) => s.j >= 0).map((s) => s.j)

test('a table of a few dozen columns is drawn whole, wherever it is scrolled', () => {
  for (const left of [0, 900, 3000]) assert.deepEqual(C.visibleColumns(wide(C.WHOLE_COLUMNS), left, 500), { start: 0, end: C.WHOLE_COLUMNS })
  const slots = C.columnSlots(wide(3), { start: 0, end: 3 }, [2])
  assert.deepEqual(slots.map((s) => s.key), ['c0', 'c1', 'c2']) // no empty cells
  assert.deepEqual(C.visibleColumns([0], 0, 500), { start: 0, end: 0 })
})

test('of a wide one, the columns in view and a margin; the same ones over a few columns of scrolling', () => {
  const starts = wide(250)
  for (let left = 0; left <= 25000 - 800; left += 37) {
    const s = C.visibleColumns(starts, left, 800)
    // never a hole in view, and never many more than what is
    assert.ok(starts[s.start] <= left && starts[s.end] >= Math.min(left + 800, 25000), String(left))
    assert.ok(s.end - s.start <= 9 + 8 + 8, String(s.end - s.start))
  }
  const spans = new Set(Array.from({ length: 40 }, (_, i) => JSON.stringify(C.visibleColumns(starts, 5000 + i * 10, 800))))
  assert.ok(spans.size <= 3)
})

test('a row is as wide as the table, whatever part of it is drawn', () => {
  const widths = Array.from({ length: 120 }, (_, j) => 50 + (j * 37) % 180)
  const starts = C.columnStarts(widths)
  const total = widths.reduce((a, b) => a + b, 0)
  for (const [span, keep] of [[{ start: 0, end: 20 }, []], [{ start: 48, end: 72 }, [3, 3, 50, 119]], [{ start: 100, end: 120 }, [-1, 0, 99, 400]]]) {
    const slots = C.columnSlots(starts, span, keep)
    assert.equal(slots.reduce((a, s) => a + s.width, 0), total)
    slots.forEach((s, i) => assert.equal(s.from, i ? slots[i - 1].to : 0)) // one after the other, none twice
    assert.equal(slots.at(-1).to, 120)
    assert.equal(new Set(slots.map((s) => s.key)).size, slots.length)
  }
  // the column with the focus and the one in the hand stay, with their place
  assert.deepEqual(drawn(C.columnSlots(starts, { start: 48, end: 50 }, [3, 119])), [3, 48, 49, 119])
})

test('the columns drawn are the same object until something of them changes: the rows are not drawn again', () => {
  const starts = wide(100)
  const a = C.columnSlots(starts, { start: 8, end: 28 }, [10])
  assert.ok(C.sameSlots(a, C.columnSlots(starts, { start: 8, end: 28 }, [12, -1])))
  assert.ok(!C.sameSlots(a, C.columnSlots(starts, { start: 8, end: 28 }, [60])))
  assert.ok(!C.sameSlots(a, C.columnSlots(wide(100, 101), { start: 8, end: 28 }, [10])))
  assert.ok(!C.sameSlots(undefined, a))
  const grid = read('components/ui/DataGrid.vue')
  assert.match(grid, /v-memo="\[cellMemo, slots, /)
  // the pointer moves a band by hand: nothing of it is in the template
  assert.doesNotMatch(grid, /hoverCol/)
})

test('a column is shown by moving as little as can be, and aimed at in the middle, clear of the panel', () => {
  const starts = wide(100)
  assert.equal(C.leftToReveal(starts, 10, 900, 500), 900) // in view: the table stays
  assert.equal(C.leftToReveal(starts, 10, 2000, 500), 1000)
  assert.equal(C.leftToReveal(starts, 10, 0, 500), 600)
  assert.equal(C.leftToReveal([0, 900], 0, 0, 500), 0) // wider than the view: its beginning
  assert.equal(C.leftToAim(starts, 50, 4800, 1000), 4800)
  assert.equal(C.leftToAim(starts, 50, 0, 1000), 4550)
  assert.equal(C.leftToAim(starts, 50, 4900, 1000, 300), 4550) // there, but under the panel
  assert.equal(C.leftToAim(starts, 0, 5000, 1000, 300), 0)
  assert.equal(C.leftToAim(starts, 99, 0, 1000, 300), 9000)
})

test('a column is found by its words, in any order, without accents or capitals', () => {
  const names = ['negozio', 'ricavo_gen_2024', 'margineRicavo2024', 'Città', 'costo_ricavo', 'ricavo']
  const f = (q) => C.findColumns(names, q).map((j) => names[j])
  assert.deepEqual(f('ricavo'), ['ricavo', 'ricavo_gen_2024', 'margineRicavo2024', 'costo_ricavo'])
  assert.deepEqual(f('2024 ric'), ['ricavo_gen_2024', 'margineRicavo2024'])
  assert.deepEqual(f('citta'), ['Città'])
  assert.deepEqual(f('gozi'), ['negozio'])
  assert.deepEqual(f('zz'), [])
  assert.equal(f('  ').length, names.length)
})

test('what was asked is lit in the name, and the name is whole', () => {
  const lit = (name, q) => C.columnParts(name, q).filter((p) => p.lit).map((p) => p.text)
  assert.deepEqual(lit('ricavo_gen_2024', '2024 ric'), ['ric', '2024'])
  assert.deepEqual(lit('Città', 'citta'), ['Città'])
  assert.deepEqual(lit('negozio', ''), [])
  for (const q of ['ri', '2024 gen', 'x', 'RICAVO_GEN']) assert.equal(C.columnParts('ricavo_gen_2024', q).map((p) => p.text).join(''), 'ricavo_gen_2024')
})

test('a far column is reached by its last stretch only, and the table settles there', () => {
  assert.equal(glideStart(0, 200, 1000), 0)
  assert.equal(glideStart(0, 20000, 1000), 19450)
  assert.equal(glideStart(20000, 0, 1000), 550)
  assert.equal(glideEase(0), 0)
  assert.equal(glideEase(1), 1)
  assert.ok(glideEase(0.3) > 0.6)
  assert.ok(GLIDE_MS <= 300)
})

test('the columns that slide know their place before and after, drawn or not', () => {
  const before = columnLefts(['a', 'b', 'c'], [0, 100, 220, 300], 40)
  assert.deepEqual([...before], [['a', 40], ['b', 140], ['c', 260]])
  assert.deepEqual([...columnShifts(before, columnLefts(['c', 'a', 'b'], [0, 80, 180, 300], 40))], [['c', 220], ['a', -80], ['b', -80]])
})

test('«/» is the grid\'s only while the focus is in it, and «Esc» takes the table back', () => {
  const grid = read('components/ui/DataGrid.vue')
  assert.match(grid, /:aria-keyshortcuts="within \? '\/' : undefined"/)
  assert.match(grid, /function seekCancel\(\) \{\s+finderOpen\.value = false\s+scrollTo\(seekFrom\)/)
  for (const l of ['it', 'en', 'fr', 'de', 'es']) assert.match(read(`i18n/locales/${l}.grid.ts`), /gridFind: \{[\s\S]*?open: [\s\S]*?none: [\s\S]*?hint: /)
})

test('a :has() asks for a class nothing else has: else every cell that comes into view styles the whole page again', () => {
  // Chromium looks at every element that comes or goes for what is written inside a :has(), and
  // when one could match it styles the page from the top (the sheets have `:root:not(:has(…))`).
  // With a :not() or an attribute in there, ANY element could: on a table of 200 columns it was
  // 120 ms at each step of the scrolling, on every page, for a rule about dialogs. Put a class on
  // the element that holds the other one, or write `:has(.a):not(:has(.b))`.
  const files = ['assets', 'components', 'layouts', 'pages'].flatMap((dir) => readdirSync(new URL(`../${dir}`, import.meta.url), { recursive: true })
    .filter((f) => /\.(vue|css)$/.test(f)).map((f) => `${dir}/${f}`))
  assert.ok(files.length > 100)
  const inside = /:has\(((?:[^()]|\([^()]*\))*)\)/g
  for (const f of files) {
    for (const [rule, what] of read(f).replace(/\/\*[\s\S]*?\*\//g, '').matchAll(inside)) assert.doesNotMatch(what, /:not\(|\[|\*/, `${f}: ${rule}`)
  }
  assert.doesNotMatch(read('components/ui/DataGrid.vue'), /:has\(/)
})
