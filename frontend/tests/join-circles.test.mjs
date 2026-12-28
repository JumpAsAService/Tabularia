// The kind of a join chosen on two circles (composables/joinCircles.ts, components/ui/JoinCircles.vue).
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { existsSync, readFileSync } from 'node:fs'

register('./alias-hooks.mjs', import.meta.url)
const J = await import('../composables/joinCircles.ts')
const { JOIN_HOWS } = await import('../composables/useFlowModel.ts')
const at = (path) => new URL(`../${path}`, import.meta.url)
const read = (path) => readFileSync(at(path), 'utf8')

test('every kind the engine has can be reached, and nothing else comes out', () => {
  assert.deepEqual(Object.keys(J.JOIN_NAMES).sort(), [...JOIN_HOWS].sort())
  for (const how of JOIN_HOWS) for (const area of J.JOIN_AREAS) assert.ok(JOIN_HOWS.includes(J.joinAfter(how, area)), `${how} ${area}`)
  const seen = new Set(['inner'])
  for (const how of seen) for (const area of J.JOIN_AREAS) seen.add(J.joinAfter(how, area))
  assert.deepEqual([...seen].sort(), ['anti', 'full', 'inner', 'left', 'right'])
})

test('a click keeps an area or leaves it out', () => {
  const clicks = (how) => J.JOIN_AREAS.map((area) => J.joinAfter(how, area))
  assert.deepEqual(clicks('inner'), ['left', 'inner', 'right'])
  assert.deepEqual(clicks('left'), ['inner', 'anti', 'full'])
  assert.deepEqual(clicks('right'), ['full', 'right', 'inner'])
  assert.deepEqual(clicks('full'), ['right', 'full', 'left'])
  assert.deepEqual(clicks('anti'), ['anti', 'left', 'full'])
  // from the two that are no set of areas, the area clicked
  assert.deepEqual(clicks('cross'), ['left', 'inner', 'right'])
  assert.deepEqual(clicks('semi'), ['left', 'inner', 'right'])
  // and what was clicked is always there afterwards, or was there before
  for (const how of JOIN_HOWS) for (const area of J.JOIN_AREAS) {
    const next = J.joinAfter(how, area)
    if (next !== how && !J.joinKeeps(how, area)) assert.ok(J.joinKeeps(next, area), `${how} ${area}`)
  }
})

test('a choice nobody made is the inner join the node runs with', () => {
  for (const nothing of [undefined, null, '', 'toString']) assert.equal(J.joinHow(nothing), 'inner')
})

test('the circles are in the join only, and the example of the rows is nowhere', () => {
  assert.match(read('components/ui/ParamForm.vue'), /<JoinCircles\s+v-else-if="f\.control === 'how'"/)
  for (const file of ['components/ui/ParamForm.vue', 'components/ui/NodePanel.vue']) assert.doesNotMatch(read(file), /ChoiceFigure|Picks/)
  assert.doesNotMatch(read('components/ui/NodePanel.vue'), /JoinCircles/)
  assert.ok(!existsSync(at('components/ui/ChoiceFigure.vue')))
})

for (const lang of ['en', 'it', 'fr', 'de', 'es']) {
  test(`the areas have their words in ${lang}`, async () => {
    const { default: messages } = await import(`../i18n/locales/${lang}.panels.ts`)
    assert.equal(messages.choiceFigure, undefined)
    for (const key of ['leftSide', 'rightSide', ...J.JOIN_AREAS, 'semi', 'cross']) assert.ok(messages.joinCircles[key], key)
  })
}
