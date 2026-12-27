// Several rows of Explore at once: which are picked, how a group is sent and what comes back
// (composables/useSelection.ts, rowGroup.ts, useRowGroup.ts). Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { NONE_PICKED, keepPicked, pickNext } from '../composables/useSelection.ts'
import { AT_ONCE, byReason, createMoveLog, deleteWaves, rowAfter, takeTurns, together } from '../composables/rowGroup.ts'
import { keyCommand } from '../composables/exploreList.ts'

const read = (path) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8')
const order = ['a', 'b', 'c', 'd', 'e']
const tick = () => new Promise((r) => setTimeout(r, 0))

test('a box turns its row on and off; the last one off leaves nothing behind', () => {
  const one = pickNext(NONE_PICKED, 'b', order)
  assert.deepEqual([[...one.keys], one.from], [['b'], 'b'])
  assert.equal(pickNext(one, 'b', order), NONE_PICKED)
})

test('Shift takes all from the last box pressed, both ways, and gives them the state of this one', () => {
  const b = pickNext(NONE_PICKED, 'b', order)
  const bd = pickNext(b, 'd', order, true)
  assert.deepEqual([...bd.keys].sort(), ['b', 'c', 'd'])
  assert.deepEqual([...pickNext(bd, 'a', order, true).keys].sort(), ['a', 'b', 'c', 'd'])
  assert.deepEqual([...pickNext(bd, 'b', order, true).keys], []) // on already: the stretch goes off
  assert.deepEqual([...pickNext(NONE_PICKED, 'c', order, true).keys], ['c']) // no first one yet
})

test('rows that are gone are let go, and a list read again with the same rows changes nothing', () => {
  const p = pickNext(pickNext(NONE_PICKED, 'a', order), 'c', order)
  assert.equal(keepPicked(p, new Set(order)), p)
  const left = keepPicked(p, new Set(['a', 'b']))
  assert.deepEqual([[...left.keys], left.from], [['a'], null])
  assert.equal(keepPicked(p, new Set()), NONE_PICKED)
})

test('at most four requests together, in order, and a refusal does not hold the line', async () => {
  const turn = takeTurns()
  let going = 0, most = 0
  const began = []
  const jobs = Array.from({ length: 11 }, (_, i) => turn(async () => {
    began.push(i)
    most = Math.max(most, ++going)
    await tick()
    going--
    if (i % 3 === 0) throw new Error('no')
    return i
  }).catch(() => null))
  const out = await Promise.all(jobs)
  assert.equal(most, AT_ONCE)
  assert.deepEqual(began, [...began].sort((a, b) => a - b))
  assert.deepEqual(out, [null, 1, 2, null, 4, 5, null, 7, 8, null, 10])
})

test('a page that is going does not leave anyone waiting for a turn', async () => {
  const turn = takeTurns(2)
  const began = [], ends = []
  const jobs = Array.from({ length: 6 }, (_, i) => turn(() => new Promise((r) => { began.push(i); ends.push(r) })))
  await tick()
  assert.deepEqual(began, [0, 1])
  turn.rush()
  await tick()
  assert.deepEqual(began, [0, 1, 2, 3, 4, 5])
  ends.forEach((end) => end())
  await Promise.all(jobs)
  // and the count is right again after: two at a time
  const later = Array.from({ length: 3 }, (_, i) => turn(() => new Promise((r) => { began.push(`later ${i}`); ends.push(r) })))
  await tick()
  assert.deepEqual(began.slice(6), ['later 0', 'later 1'])
  ends.slice(6).forEach((end) => end())
  await tick()
  ends.at(-1)()
  await Promise.all(later)
})

test('every move keeps its own «Undo», and an older one does not touch what has been moved again', () => {
  const dropped = [], own = {}
  const log = createMoveLog((id) => { dropped.push(id); log.forget(id) })
  const say = (id) => (mine) => { own[id] = mine; return id }
  log.moved(['a', 'b'], say(1))
  log.moved(['c', 'd'], say(2))
  assert.deepEqual([dropped, [...own[1]], [...own[2]]], [[], ['a', 'b'], ['c', 'd']])
  log.moved(['b'], say(3)) // one of the first two goes on elsewhere
  assert.deepEqual([dropped, [...own[1]]], [[], ['a']])
  log.moved(['a', 'c'], () => 0) // taken back: there is no notice for it
  assert.deepEqual([dropped, [...own[2]], log.size()], [[1], ['d'], 2])
  log.forget(2)
  log.moved(['d'], say(4))
  assert.deepEqual([dropped, log.size()], [[1], 2])
})

test('the answers of a group land together, the refusals with them', async () => {
  const land = together(3)
  const landed = []
  let last
  const jobs = [
    land(async () => 'a').then(() => landed.push('a')),
    land(async () => { throw new Error('no') }).catch((e) => landed.push(e.message)),
    land(() => new Promise((r) => { last = r })).then(() => landed.push('c')),
  ]
  await tick()
  assert.deepEqual(landed, [])
  last()
  await Promise.all(jobs)
  assert.deepEqual(landed.sort(), ['a', 'c', 'no'])
})

test('one reason is said once, with the names it is for', () => {
  assert.deepEqual(byReason([{ name: 'A', why: 'taken' }, { name: 'B', why: 'closed' }, { name: 'C', why: 'taken' }]),
    [{ why: 'taken', names: ['A', 'C'] }, { why: 'closed', names: ['B'] }])
})

test('a group is deleted from what reads to what is read, folders last', () => {
  const rows = ['folder', 'datasource', 'flow', 'connection', 'view'].map((kind) => ({ kind }))
  assert.deepEqual(deleteWaves(rows).map((w) => w.map((r) => r.kind)), [['flow', 'view'], ['datasource'], ['connection'], ['folder']])
  assert.deepEqual(deleteWaves([]), [])
})

test('the keyboard goes to the row that takes the place of the group', () => {
  assert.equal(rowAfter(order, new Set(['b', 'c'])), 'd')
  assert.equal(rowAfter(order, new Set(['b', 'd'])), 'c')
  assert.equal(rowAfter(order, new Set(['d', 'e'])), 'c')
  assert.equal(rowAfter(order, new Set(order)), null)
  assert.equal(rowAfter(order, new Set(['x'])), null)
})

test('x picks, Shift+X up to here, Esc lets go; never in a field nor with Ctrl, ⌘ or Alt', () => {
  assert.equal(keyCommand({ key: 'x' }), 'pick')
  assert.equal(keyCommand({ key: 'X' }), 'pick') // Caps Lock
  assert.equal(keyCommand({ key: 'X', shiftKey: true }), 'pickTo')
  assert.equal(keyCommand({ key: 'Escape' }), 'unpick')
  for (const k of [{ inField: true }, { ctrlKey: true }, { metaKey: true }, { altKey: true }]) assert.equal(keyCommand({ key: 'x', ...k }), null)
})

test('the wiring: the list and the cards, the bar, one notice, nothing that outlives its folder', () => {
  const b = read('components/ProjectBrowser.vue')
  assert.match(b, /<PickBox v-if="renaming !== rowKey\(r\) && group\.pickable\(r\)"/)
  assert.match(read('components/explore/ExploreCards.vue'), /<PickBox v-if="renaming !== key\(r\) && pickable\(r\)"/)
  assert.match(b, /watch\(\[q, kindFilter\], \(\) => \{ if \(!group\.carrying\.value\) group\.clear\(\) \}\)/)
  assert.match(b, /if \(group\.has\(rowKey\(row\)\)\) \{ removeGroup\(\); return \}/)
  const g = read('composables/useRowGroup.ts')
  assert.equal(g.match(/toast\.success\(says/g).length, 1)
  assert.doesNotMatch(g, /key: 'moved/) // a second move does not take the place, and the «Undo», of the first
  assert.match(g, /watch\(host\.here, \(now\) => \{ if \(!carrying\.value && now !== home\) clear\(\) \}\)/)
  // Firefox does not pass a press with Shift on from a label: the box is a bare checkbox
  assert.doesNotMatch(read('components/explore/PickBox.vue'), /<label/)
})

test('what the review found stays fixed', () => {
  const b = read('components/ProjectBrowser.vue'), g = read('composables/useRowGroup.ts')
  // the folder they go to, opened meanwhile, is not emptied of what has just arrived
  assert.match(g, /if \(arriving \|\| \(row\.kind !== 'folder' && host\.here\.value === target\)\) return/)
  assert.match(b, /if \(row\.kind !== 'folder' && currentId\.value === target\) return/)
  // «here» is said only of the folder on the page
  assert.match(g, /host\.here\.value === from\) tellRefused\(refused, 'rowPick\.notMoved'\)/)
  // Esc and the bar's x call off the check on its way, and the keyboard is not left on a bar that has gone
  assert.match(b, /@clear="group\.letGo\(\)"/)
  assert.match(g, /if \(mineToDo !== round\) return/)
  assert.match(b, /if \(!doomed\.value\.delete\(key\)\) return/)
  // a finger on the icon opens the row: the box it does not see takes no press until something is picked
  assert.match(read('components/explore/PickBox.vue'), /@media \(any-pointer: coarse\) \{\n  \.pickbox \{ pointer-events: none; \}/)
  // where there is no room for both, the notices stand above the bar
  assert.match(read('components/ui/SelectionBar.vue'), /html\[data-selbar\] \.toasts \{ translate:/)
})
