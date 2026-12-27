// Several rows of Explore at once: which are picked, how a group is sent and what comes back
// (composables/useSelection.ts, rowGroup.ts, useRowGroup.ts). Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { NONE_PICKED, keepPicked, pickNext } from '../composables/useSelection.ts'
import { AT_ONCE, byReason, deleteWaves, rowAfter, takeTurns, together } from '../composables/rowGroup.ts'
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
  assert.equal(g.match(/toast\.success\(t\('rowPick\.moved'/g).length, 1)
  assert.match(g, /watch\(host\.here, \(now\) => \{ if \(!carrying\.value && now !== home\) clear\(\) \}\)/)
  // Firefox does not pass a press with Shift on from a label: the box is a bare checkbox
  assert.doesNotMatch(read('components/explore/PickBox.vue'), /<label/)
})
