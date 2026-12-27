// The figure under the kind of a join and under a write mode (composables/choiceFigure.ts, drawn by
// components/ui/ChoiceFigure.vue) says what the engine does to the rows it shows.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { readFileSync } from 'node:fs'

register('./alias-hooks.mjs', import.meta.url)
const F = await import('../composables/choiceFigure.ts')
const { JOIN_HOWS } = await import('../composables/useFlowModel.ts')
const read = (path) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8')

/** A join as SQL defines it, with the key of the two sides as one column (USING, which the engine
    writes with COALESCE): key, left text, right text; semi and anti have no right columns. */
function sqlJoin(how, left, right) {
  const pairs = left.flatMap((l) => right.filter((r) => r.key === l.key).map((r) => [l.key, l.text, r.text]))
  const alone = left.filter((l) => !right.some((r) => r.key === l.key))
  const others = right.filter((r) => !left.some((l) => l.key === r.key))
  const L = alone.map((l) => [l.key, l.text, null])
  const R = others.map((r) => [r.key, null, r.text])
  return {
    inner: pairs, left: [...pairs, ...L], right: [...pairs, ...R], full: [...pairs, ...L, ...R],
    semi: left.filter((l) => right.some((r) => r.key === l.key)).map((l) => [l.key, l.text]),
    anti: alone.map((l) => [l.key, l.text]),
    cross: left.flatMap((l) => right.map((r) => [l.text, r.text])),
  }[how].sort((a, b) => a[0] - b[0])
}
/** The rows one reads off the figure: a half that is there, an empty cell, or nothing at all. */
const drawn = (how) => F.joinLines(how).filter((l) => l.left?.kept || l.right?.kept).map((l) => {
  const cell = (half, own) => (half?.kept ? [half.text] : l.empty && !own ? [null] : [])
  return [l.key, ...cell(l.left, false), ...cell(l.right, false)]
})

test('six joins, six outcomes: the rows drawn are the rows of the join, its empty cells too', () => {
  for (const how of ['inner', 'left', 'right', 'full', 'semi', 'anti']) {
    assert.deepEqual(drawn(how), sqlJoin(how, F.FIGURE_LEFT, F.FIGURE_RIGHT), how)
  }
  assert.equal(new Set(['inner', 'left', 'right', 'full', 'semi', 'anti'].map((h) => JSON.stringify(F.joinLines(h)))).size, 6)
})

test('and the counts, the cross join’s too', () => {
  assert.deepEqual(Object.fromEntries(JOIN_HOWS.map((h) => [h, F.joinCount(h)])), { inner: 2, left: 3, right: 3, full: 4, semi: 2, anti: 1, cross: 9 })
  for (const how of JOIN_HOWS) assert.equal(F.joinCount(how), sqlJoin(how, F.FIGURE_LEFT, F.FIGURE_RIGHT).length, how)
  assert.equal(F.figureSum('join', 'cross'), '3 × 3')
  assert.equal(F.figureSum('join', 'left'), '')
})

test('a write takes out what docs/capabilities/write-modes.md says, and all that arrives goes in', () => {
  // one key there already and one new, or the modes could not be told apart
  assert.deepEqual(F.FIGURE_COMING.map((r) => F.FIGURE_TABLE.some((t) => t.key === r.key)), [true, false])
  assert.deepEqual(F.writeRemoves('append'), [])
  assert.deepEqual(F.writeRemoves('replace'), [1, 2, 3])
  assert.deepEqual(F.writeRemoves('delete_insert'), [2])
  assert.deepEqual(['append', 'replace', 'delete_insert'].map(F.writeCount), [5, 2, 4])
  assert.deepEqual(['append', 'replace', 'delete_insert'].map((m) => F.figureSum('write', m)), ['3 + 2', '3 − 3 + 2', '3 − 1 + 2'])
  const doc = read('../docs/capabilities/write-modes.md')
  assert.match(doc, /\*\*Replace\*\* \| Empties the table, then inserts all the new rows/)
  assert.match(doc, /\*\*Append\*\* \| Inserts all the new rows beside the ones already there/)
  assert.match(doc, /Deletes the rows whose key is among the new rows' keys, then inserts all the new rows/)
})

test('a choice nobody made is the one the node runs with', () => {
  assert.equal(F.figureJoin(undefined), 'inner')
  assert.equal(F.figureJoin('toString'), 'inner')
  assert.equal(F.figureWrite(undefined), 'replace')
  const panel = read('components/ui/NodePanel.vue')
  assert.match(panel, /:choice="node\.data\.publishMode \?\? 'replace'"/)
  assert.match(panel, /:choice="node\.data\.mode \?\? 'append'"/)
})

test('it plays for a choice of the person’s, never for Undo or another node', () => {
  const s = read('components/ui/ChoiceFigure.vue')
  assert.match(s, /const theirs = props\.picks !== seen\n  seen = props\.picks\n/)
  assert.match(s, /if \(theirs && byHand\(\)\) return play\(/)
  assert.match(s, /const atRest = ref\(true\)/)
  assert.match(s, /onBeforeUnmount\(\(\) => clearTimeout\(timer\)\)/)
  assert.doesNotMatch(s, /@(mouse|pointer)enter/)
  // every place that shows it counts the choices, and only the ones that change something
  assert.match(read('components/ui/ParamForm.vue'), /if \(v !== state\[f\.key\]\) howPicks\+\+/)
  assert.equal(read('components/ui/NodePanel.vue').match(/\) writePicks\+\+; emit\('update'/g).length, 2)
})

test('what goes out can be read, and no sentence moves what is below', () => {
  const s = read('components/ui/ChoiceFigure.vue')
  // the ground of a row that goes out goes, never its words
  assert.doesNotMatch(s, /\.cf-row\.out[^{]*\{[^}]*opacity/)
  assert.match(s, /\.cf-row\.out :is\(i, b:not\(\.hit\)\) \{ color: var\(--danger-text\); background-color: transparent;/)
  // every sentence of its kind keeps the room, unseen and unsaid
  assert.match(s, /<p v-for="s in sayings" :key="s" class="cf-room" aria-hidden="true">/)
  assert.match(s, /\.cf-room \{ visibility: hidden; \}/)
})

for (const lang of ['en', 'it', 'fr', 'de', 'es']) {
  test(`every choice has its words in ${lang}`, async () => {
    const { default: messages } = await import(`../i18n/locales/${lang}.panels.ts`)
    const c = messages.choiceFigure
    for (const how of JOIN_HOWS) {
      assert.ok(c.how[how].startsWith(how), `${how}: the word one looks for comes first`)
      assert.ok(c.join[how].length > 20)
    }
    for (const mode of ['append', 'replace', 'delete_insert']) assert.ok(c.write[mode].length > 20)
    assert.equal(c.rows.split(' | ').length, 2)
  })
}
