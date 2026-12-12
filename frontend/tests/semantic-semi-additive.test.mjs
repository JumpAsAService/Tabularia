// The semi-additive lists of the semantic model designer (composables/semanticDesign.ts): add, change,
// remove and reorder the items of a measure's list, what a rename or a removal does to them, and the words
// of the section in the five languages. No screen here.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const D = await import('../composables/semanticDesign.ts')
const langs = {
  en: (await import('../i18n/locales/en.gen.ts')).default, it: (await import('../i18n/locales/it.gen.ts')).default,
  fr: (await import('../i18n/locales/fr.gen.ts')).default, de: (await import('../i18n/locales/de.gen.ts')).default,
  es: (await import('../i18n/locales/es.gen.ts')).default,
}
const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8')

const stock = () => {
  let m = D.setFacts(D.emptyModel(), 1, 'stock')
  m = D.addAttribute(m, { table: 'stock', column: 'warehouse', name: 'Magazzino' })
  m = D.addAttribute(m, { table: 'stock', column: 'scenario', name: 'Scenario' })
  m = D.addAttribute(m, { table: 'stock', column: 'day', name: 'Data', dates: true })
  m = D.addMeasure(m, 'Giacenza', 'SUM([stock.qty])')
  return m
}
const list = (m, name = 'Giacenza') => D.semiOf(m, name)

test('a list starts empty and the first item is the first date, taking the last value', () => {
  const m = stock()
  assert.deepEqual(list(m), [])
  assert.equal(D.isSemiAdditive(D.measuresOf(m)[0]), false)
  // the dates come first among the attributes still free, whatever their place in the model
  assert.deepEqual(D.semiChoices(m, 'Giacenza'), ['Data', 'Magazzino', 'Scenario'])
  const one = D.addSemiItem(m, 'Giacenza')
  assert.deepEqual(list(one), [{ attribute: 'Data', take: 'last' }])
  assert.equal(D.isSemiAdditive(D.measuresOf(one)[0]), true)
  assert.deepEqual(list(m), [], 'the model it came from is not touched')
})

test('items are added at the end, each attribute once, the choices shrink', () => {
  let m = D.addSemiItem(stock(), 'Giacenza')
  m = D.addSemiItem(m, 'Giacenza', 'Scenario', 'max')
  assert.deepEqual(list(m), [{ attribute: 'Data', take: 'last' }, { attribute: 'Scenario', take: 'max' }])
  assert.deepEqual(D.semiChoices(m, 'Giacenza'), ['Magazzino'])
  // the same attribute twice is refused: the model is returned as it was
  assert.equal(D.addSemiItem(m, 'Giacenza', 'Data'), m)
  m = D.addSemiItem(m, 'Giacenza')
  assert.equal(list(m).length, 3)
  assert.equal(D.addSemiItem(m, 'Giacenza'), m, 'no attribute left to add')
})

test('the list is never longer than the gateway allows', () => {
  let m = stock()
  for (let i = 0; i < D.MAX_SEMI_ITEMS + 2; i++) m = D.addAttribute(m, { table: 'stock', column: `c${i}`, name: `A${i}` })
  for (let i = 0; i < D.MAX_SEMI_ITEMS + 5; i++) m = D.addSemiItem(m, 'Giacenza')
  assert.equal(list(m).length, D.MAX_SEMI_ITEMS)
})

test('an item changes its attribute or its take, and cannot take another item\'s attribute', () => {
  let m = D.addSemiItem(D.addSemiItem(stock(), 'Giacenza'), 'Giacenza', 'Scenario', 'max')
  m = D.patchSemiItem(m, 'Giacenza', 1, { take: 'avg' })
  assert.deepEqual(list(m)[1], { attribute: 'Scenario', take: 'avg' })
  m = D.patchSemiItem(m, 'Giacenza', 1, { attribute: 'Magazzino' })
  assert.deepEqual(list(m)[1], { attribute: 'Magazzino', take: 'avg' })
  assert.equal(D.patchSemiItem(m, 'Giacenza', 1, { attribute: 'Data' }), m)
  assert.equal(D.patchSemiItem(m, 'Giacenza', 7, { take: 'first' }), m)
  // an item keeps its own attribute when only the take is patched to the same value
  assert.deepEqual(list(D.patchSemiItem(m, 'Giacenza', 0, { attribute: 'Data', take: 'first' }))[0], { attribute: 'Data', take: 'first' })
})

test('the order is edited in place: one place earlier or later, never past the ends, never sorted', () => {
  let m = D.addSemiItem(D.addSemiItem(D.addSemiItem(stock(), 'Giacenza'), 'Giacenza', 'Scenario', 'max'), 'Giacenza', 'Magazzino', 'avg')
  const order = (x) => list(x).map((i) => i.attribute)
  assert.deepEqual(order(m), ['Data', 'Scenario', 'Magazzino'])
  assert.deepEqual(order(D.moveSemiItem(m, 'Giacenza', 2, -1)), ['Data', 'Magazzino', 'Scenario'])
  assert.deepEqual(order(D.moveSemiItem(m, 'Giacenza', 0, 1)), ['Scenario', 'Data', 'Magazzino'])
  assert.equal(D.moveSemiItem(m, 'Giacenza', 0, -1), m)
  assert.equal(D.moveSemiItem(m, 'Giacenza', 2, 1), m)
  // the take travels with its item
  const moved = list(D.moveSemiItem(m, 'Giacenza', 1, -1))
  assert.deepEqual(moved[0], { attribute: 'Scenario', take: 'max' })
  // and moving twice the other way gives the list back
  assert.deepEqual(list(D.moveSemiItem(D.moveSemiItem(m, 'Giacenza', 1, -1), 'Giacenza', 0, 1)), list(m))
})

test('removing the last item takes the key out of the JSON, not an empty list', () => {
  let m = D.addSemiItem(D.addSemiItem(stock(), 'Giacenza'), 'Giacenza', 'Scenario', 'max')
  m = D.removeSemiItem(m, 'Giacenza', 0)
  assert.deepEqual(list(m), [{ attribute: 'Scenario', take: 'max' }])
  m = D.removeSemiItem(m, 'Giacenza', 0)
  assert.equal('semi_additive' in D.measuresOf(m)[0], false)
  assert.equal(D.removeSemiItem(m, 'Giacenza', 0), m)
  assert.equal(D.removeSemiItem(m, 'Nowhere', 0), m)
})

test('renaming an attribute renames it in every list; renaming a measure leaves the lists alone', () => {
  let m = D.addMeasure(D.addSemiItem(stock(), 'Giacenza'), 'Saldo', 'SUM([stock.balance])')
  m = D.addSemiItem(m, 'Saldo', 'Data', 'first')
  const renamed = D.renameItem(m, 'Data', 'Giorno')
  assert.deepEqual(list(renamed), [{ attribute: 'Giorno', take: 'last' }])
  assert.deepEqual(list(renamed, 'Saldo'), [{ attribute: 'Giorno', take: 'first' }])
  assert.deepEqual(list(D.renameItem(m, 'Giacenza', 'Stock')), [], 'the measure has a new name')
  assert.deepEqual(list(D.renameItem(m, 'Giacenza', 'Stock'), 'Stock'), [{ attribute: 'Data', take: 'last' }])
})

test('removing an attribute leaves the items that name it: the check refuses the model until they are changed, as for the row rules', () => {
  let m = D.addSemiItem(D.addSemiItem(stock(), 'Giacenza'), 'Giacenza', 'Scenario', 'max')
  m = D.addRowRule(m, 'Scenario')
  assert.equal(D.semiUses(m, 'Scenario'), 1)
  assert.equal(D.semiUses(m, 'Magazzino'), 0)
  const gone = D.removeAttribute(m, 'Scenario')
  assert.deepEqual(list(gone), [{ attribute: 'Data', take: 'last' }, { attribute: 'Scenario', take: 'max' }])
  assert.equal(D.rowRulesOf(gone).length, 1)
  // taking a table out says how many items stay
  const r = D.removeTable(m, 'stock')
  assert.equal(r.semi, 2 - 0)
  assert.deepEqual(D.semiOf(r.model, 'Giacenza').map((i) => i.attribute), ['Data', 'Scenario'])
  assert.equal(D.removeTable(D.setFacts(D.emptyModel(), 1, 'x'), 'x').semi, 0)
})

test('a list survives the save: it is part of the model sent, unchanged', () => {
  const m = D.addSemiItem(D.addSemiItem(stock(), 'Giacenza'), 'Giacenza', 'Scenario', 'max')
  const sent = D.modelForSave(m)
  assert.deepEqual(D.semiOf(sent, 'Giacenza'), list(m))
  assert.equal(D.sameModel(m, D.moveSemiItem(m, 'Giacenza', 1, -1)), false, 'the order is part of what is saved')
})

test('the problems of an item are found by its place in the list', () => {
  const problems = [{ path: 'measures[0].semi_additive[1].take', item: 'x', message: 'bad take' }, { path: 'measures[0].semi_additive', item: 'x', message: 'no aggregate' }]
  assert.deepEqual(D.spotOf(problems[0].path), { kind: 'measures', index: 0, field: 'semi_additive[1].take' })
  assert.equal(D.problemOnField(problems, 'measures', 0, 'semi_additive')?.message, 'bad take')
  assert.equal(D.problemsAt(problems, 'measures', 0).length, 2)
})

const KEYS = ['semiTitle', 'semiHelp', 'semiNone', 'semiAdd', 'semiAttribute', 'semiTake', 'semiMoveEarlier', 'semiMoveLater', 'semiRemove',
  'semiTake_last', 'semiTake_first', 'semiTake_min', 'semiTake_max', 'semiTake_avg', 'semiTake_sum', 'semiShort', 'semiBadgeTitle', 'semiOrderTitle',
  'semiOrderBody', 'semiOrderExample', 'semiOrderSwapped', 'semiGrain', 'helpSemi', 'removeAttributeSemi', 'removeSemiPart']

test('the section has its words in the five languages, with the same placeholders', () => {
  const holes = (s) => [...s.matchAll(/\{(\w+)\}/g)].map((x) => x[1]).sort().join()
  for (const k of KEYS) {
    const en = langs.en.semanticDesigner[k]
    assert.ok(en, `en has ${k}`)
    for (const l of ['it', 'fr', 'de', 'es']) {
      const v = langs[l].semanticDesigner[k]
      assert.ok(v && (v !== en || (l === 'fr' && ['semiTitle', 'semiShort'].includes(k))), `${l} has its own ${k}`) // «semi-additive» is the same word in French
      assert.equal(holes(v), holes(en), `${l}.${k} keeps the placeholders`)
      assert.equal(v.split('|').length, en.split('|').length, `${l}.${k} keeps the plural forms`)
    }
  }
})

test('every take the editor offers has a name, and the designer says why the order matters', () => {
  for (const k of D.SEMI_TAKES) assert.ok(langs.en.semanticDesigner[`semiTake_${k}`], k)
  const inspector = read('../components/semantic/SmInspector.vue')
  for (const k of ['semiOrderBody', 'semiOrderExample', 'semiOrderSwapped', 'semiMoveEarlier', 'semiMoveLater']) assert.ok(inspector.includes(`semanticDesigner.${k}`), k)
  assert.ok(read('../components/semantic/SmCanvas.vue').includes('semanticDesigner.helpSemi'))
  assert.ok(read('../components/semantic/SmModelParts.vue').includes('semanticDesigner.semiShort'))
  // the order buttons are real buttons with a label naming the item, reachable with Tab
  assert.match(inspector, /<button type="button" class="ib"[^>]*:aria-label="\$t\('semanticDesigner.semiMoveEarlier'\)/)
})

test('reordering by keyboard keeps the focus: the rows are keyed by their attribute, the focus follows the item', () => {
  // keyed by place, a move made new elements of both rows and the button pressed vanished under the keyboard
  let m = D.addSemiItem(D.addSemiItem(stock(), 'Giacenza'), 'Giacenza', 'Scenario', 'max')
  const keys = D.semiKeys(list(m))
  const moved = D.semiKeys(list(D.moveSemiItem(m, 'Giacenza', 1, -1)))
  assert.deepEqual(moved, [keys[1], keys[0]], 'the same keys, swapped')
  assert.equal(new Set(D.semiKeys([{ attribute: 'Data', take: 'last' }, { attribute: 'Data', take: 'first' }])).size, 2, 'unique even for a list the check refuses')
  // the item moved keeps the button pressed, or the other one at an end of the list
  assert.deepEqual(D.semiFocusAfter('earlier', 1, 2), { row: 0, buttons: ['earlier', 'later'] })
  assert.deepEqual(D.semiFocusAfter('later', 0, 3), { row: 1, buttons: ['later', 'earlier'] })
  // removed: the row that takes its place, the one before at the end, «Add an attribute» when none is left
  assert.deepEqual(D.semiFocusAfter('remove', 0, 3), { row: 0, buttons: ['remove', 'add'] })
  assert.deepEqual(D.semiFocusAfter('remove', 2, 3), { row: 1, buttons: ['remove', 'add'] })
  assert.deepEqual(D.semiFocusAfter('remove', 0, 1), { row: 0, buttons: ['add'] })
  const inspector = read('../components/semantic/SmInspector.vue')
  assert.match(inspector, /v-for="\(it, j\) in semiItems" :key="semiRowKeys\[j\]"/)
  for (const b of ['earlier', 'later', 'remove', 'add']) assert.ok(inspector.includes(`data-semi="${b}"`), b)
  assert.match(inspector, /@click="moveSemi\(j, -1\)"/)
  assert.match(inspector, /@click="removeSemi\(j\)"/)
})
