// The rows of an answer when a value of a hierarchy opens or closes (composables/semanticDrill.ts, played by
// components/semantic/SmAnswerTable.vue): where each goes from and to, and what keeps the row pressed under the pointer.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const S = await import('../composables/semanticDrill.ts')
const read = (p) => readFileSync(new URL(`../${p}`, import.meta.url), 'utf8')
const table = read('components/semantic/SmAnswerTable.vue')
const view = { top: 28, bottom: 428 }
const HIGH = 25
/** The rows one under the other, from `top`; a key with `/` is of a row opened under what comes before it. */
const list = (keys, top = 28) => keys.map((key, i) => ({ key, y: top + i * HIGH, high: HIGH, under: key.includes('/') ? key.slice(0, key.lastIndexOf('/')) : null }))
const kids = (n, of = 'a') => Array.from({ length: n }, (_, i) => `${of}/${i}`)
const moves = (was, is, going) => S.rowMoves(was, is, view, going)

test('opening, the rows come out from under the value as one sheet, joined to the ones below', () => {
  const m = moves(list(['0', 'a', 'b', 'c']), list(['0', 'a', ...kids(3), 'b', 'c']))
  assert.equal(m.get('0') ?? m.get('a'), undefined, 'the row pressed, and all above it, stay')
  // all by the same way: no two of them are ever one over the other, nor is there a gap
  for (const k of [...kids(3), 'b', 'c']) assert.deepEqual([m.get(k).y0, m.get(k).y1], [-75, 0])
  assert.deepEqual(['a/0', 'b'].map((k) => m.get(k).fade), [1, 0])
  // what is still behind the value is not seen over it: its edge stays where it is while the row goes by
  assert.deepEqual(kids(3).map((k) => m.get(k).cut), [[75, 0], [50, -25], [25, -50]])
  assert.equal(m.get('b').cut, undefined)
})

test('closing, they go back the same way, quicker', () => {
  const m = moves(list(['0', 'a', ...kids(3), 'b']), list(['0', 'a', 'b']))
  assert.deepEqual(m.get('a/1'), { y0: 0, y1: -75, fade: -1, cut: [-25, 50] })
  assert.deepEqual(m.get('b'), { y0: 75, y1: 0, fade: 0 })
  assert.ok(S.CLOSE_MS < S.OPEN_MS && S.OPEN_MS <= 220)
})

test('only what is seen moves, and never further than the table shows', () => {
  const few = list(['a', 'b'])
  const many = list(['a', ...kids(1000), 'b'])
  const open = moves(few, many)
  assert.equal(open.get('a/900'), undefined)
  // under a value with a thousand rows, the row below leaves by the bottom edge, joined to the last one seen
  assert.deepEqual(open.get('b'), { y0: -25000, y1: -24625, fade: 0 })
  assert.equal(open.get('a/0').y0, -375)
  // and comes back from it
  const shut = moves(many, few)
  assert.deepEqual(shut.get('b'), { y0: 375, y1: 0, fade: 0 })
  assert.equal(shut.get('a/0').y1, -375)
  assert.equal(shut.get('a/900'), undefined)
})

test('more rows of the answer itself come from under no other: they only fade in', () => {
  assert.deepEqual(moves(list(['a']), list(['a', 'b'])).get('b'), { y0: 0, y1: 0, fade: 1, cut: [0, 0] })
})

test('the row under the hand is held by scrolling: what is opened above it comes with its own value', () => {
  // `a` is seen 75 higher than it was
  const m = moves(list(['a', 'b'], 200), list(['a', ...kids(3), 'b'], 125))
  assert.deepEqual(m.get('a'), { y0: 75, y1: 0, fade: 0 })
  assert.equal(m.get('b'), undefined)
  assert.deepEqual([m.get('a/0').y0, m.get('a/0').cut], [0, [75, 0]])
})

test('interrupted, all turns back from where it is seen', () => {
  const half = [...list(['a']), ...list(kids(3), 53 - 30).map((r) => ({ ...r, off: -30, cut: 53 - r.y })), { ...list(['b'], 128 - 30)[0], off: -30 }]
  // closed on the way: what is left to go, and the edge is still the one of the value
  const shut = moves(half, list(['a', 'b']))
  assert.deepEqual(shut.get('a/0'), { y0: 0, y1: -45, fade: -1, cut: [30, 75] })
  assert.deepEqual(shut.get('b'), { y0: 45, y1: 0, fade: 0 })
  // opened again on the way out
  const back = moves(list(['a', 'b']).map((r) => (r.key === 'b' ? { ...r, y: 98 } : r)), list(['a', ...kids(3), 'b']), new Map(kids(3).map((k, i) => [k, 23 + i * HIGH])))
  assert.deepEqual(back.get('a/0'), { y0: -30, y1: 0, fade: 1, cut: [30, 0] })
  assert.deepEqual(back.get('b'), { y0: -30, y1: 0, fade: 0 })
  // another one opened meanwhile: the first go on, still not over their value
  const two = moves(half, list(['a', ...kids(3), 'b', ...kids(1, 'b')]))
  assert.deepEqual(two.get('a/0'), { y0: -30, y1: 0, fade: 0, cut: [30, 0] })
  // and leave together, when it is one above that pushes them all out of sight
  const out = moves([...list(['0']), ...half.map((r) => ({ ...r, y: r.y + HIGH }))], list(['0', ...kids(40, '0'), 'a', ...kids(3), 'b']))
  assert.equal(out.get('a/0').y1, out.get('a').y1)
  assert.deepEqual(out.get('a/0').y0, out.get('a').y0 - 30)
})

test('the room lent under the rows is what lacks to scroll that far, and nothing at the top', () => {
  assert.equal(S.roomLent(300, 400, 650), 50)
  assert.equal(S.roomLent(300, 400, 900), 0)
  assert.equal(S.roomLent(0, 400, 100), 0)
})

test('what is opened never moves the columns, and a long name is all there', () => {
  // it counts for nothing in the width of its column, and goes on the next line
  assert.match(table, /\.kid \.nm, \.note \.nm \{ display: block; width: 0; min-width: 100%; white-space: normal; overflow-wrap: anywhere; \}/)
  assert.equal(table.match(/class="nm"/g).length, 2, 'the values and what is said under them')
  assert.match(table, /\.room \{[^}]*min-width: clamp\(/)
})

test('«Show more» leaves where they are the rows it adds to', () => {
  assert.match(table, /while \(held\?\.classList\.contains\('note'\)\) held = held\.previousElementSibling/)
})

test('all is read before anything moves: one layout, and not one for each row', () => {
  const play = table.slice(table.indexOf('function play('), table.indexOf('watch(lines, (now)'))
  assert.doesNotMatch(play.slice(play.indexOf('const run = ')), /offsetHeight|topOf\(|getBoundingClientRect/)
})

test('the second press of a double click does not close what the first has opened, a later one does', () => {
  assert.match(table, /if \(e\.detail > 1 && e\.timeStamp - pressedAt < DOUBLE_MS\) return/)
  // a value that cannot be opened says why and does not look open
  assert.match(table, /if \(props\.blocked\) \{ refused\.value = /)
})

test('rows of another answer do not move, nor does anything from the keyboard', () => {
  const play = table.slice(table.indexOf('function play('), table.indexOf('watch(lines, (now)'))
  assert.ok(play.indexOf('if (others)') < play.indexOf('hold(was)'))
  assert.match(play, /if \(!byHand\(\) && !reducedMotion\(\)\) return/)
})

test('the picture of the rows that went is not there for a screen reader, nor for the pointer', () => {
  assert.match(table, /<div ref="ghosts" class="ghosts" aria-hidden="true" inert \/>/)
  assert.match(table, /\.ghosts \{[^}]*pointer-events: none/)
})

test('the table is of the question answered', () => {
  const panel = read('components/semantic/SmQuestion.vue')
  assert.match(panel, /needsTable = computed\(\(\) => !!props\.answeredFor\?\.drills\.length/)
  const page = read('pages/semantic-models/[id].vue')
  assert.equal(page.match(/answer\.value = /g).length, page.match(/answer\.value = [^\n]+\n\s+answeredFor\.value = /g).length, 'the two are always written together')
})

test('the designers\' dialog of the reports and dashboards stays still', () => {
  assert.doesNotMatch(read('components/report/designer/RdDatasetDialog.vue'), /lively/)
})
