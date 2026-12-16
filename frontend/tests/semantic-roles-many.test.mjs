// A table in several roles and many-to-many joins in the designer's logic (docs/specs/semantic-models.md,
// «Roles and many-to-many: what was decided»). No screen here: the page and the inspector only call these.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const D = await import('../composables/semanticDesign.ts')
const C = await import('../composables/semanticCanvas.ts')
const langs = {
  en: (await import('../i18n/locales/en.gen.ts')).default, it: (await import('../i18n/locales/it.gen.ts')).default,
  fr: (await import('../i18n/locales/fr.gen.ts')).default, de: (await import('../i18n/locales/de.gen.ts')).default,
  es: (await import('../i18n/locales/es.gen.ts')).default,
}
const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8')

const bridged = () => {
  let m = D.setFacts(D.emptyModel(), 41, 'sales')
  m = D.addTable(m, { alias: 'sale_promo', datasource_id: 50, from: 'sales', on: [['id', 'sale_id']] })
  m = D.addTable(m, { alias: 'promo', datasource_id: 51, from: 'sale_promo', on: [['promo_id', 'id']] })
  m = D.addAttribute(m, { table: 'promo', column: 'name', name: 'Promo' })
  m = D.addAttribute(m, { table: 'sales', column: 'region', name: 'Region' })
  return D.setJoin(m, 'sale_promo', { many: true })
}

test('a join says many only when it is, and keeps it through the other edits of the join', () => {
  const m = bridged()
  assert.deepEqual(D.tablesOf(m)[0].join, { from: 'sales', on: [['id', 'sale_id']], many: true })
  assert.deepEqual(D.tablesOf(m)[1].join, { from: 'sale_promo', on: [['promo_id', 'id']] })
  assert.equal('many' in D.tablesOf(m)[1].join, false)
  const moved = D.setJoin(m, 'sale_promo', { on: [['id', 'sale_id'], ['x', 'y']] })
  assert.equal(D.tablesOf(moved)[0].join.many, true)
  const off = D.setJoin(m, 'sale_promo', { many: false })
  assert.equal('many' in D.tablesOf(off)[0].join, false)
  assert.equal(JSON.stringify(off), JSON.stringify(D.setJoin(bridged(), 'sale_promo', { many: false })))
})

test('what is beyond a many join: the bridge, what hangs from it, and their attributes (date levels too)', () => {
  const m = bridged()
  assert.deepEqual(['sales', 'sale_promo', 'promo', 'nowhere'].map((a) => D.beyondMany(m, a)), [false, true, true, false])
  assert.equal(D.attributeBeyondMany(m, 'Promo'), true)
  assert.equal(D.attributeBeyondMany(m, 'Region'), false)
  const dated = D.addAttribute(m, { table: 'promo', column: 'starts', name: 'Starts', dates: true })
  assert.equal(D.attributeBeyondMany(dated, 'Starts.year'), true)
  assert.equal(D.attributeBeyondMany(dated, 'Missing'), false)
})

test('a join cannot be made many from beyond a bridge, nor past four, and may always be turned off', () => {
  let m = bridged()
  assert.equal(D.manyRefusal(m, 'promo'), 'beyond')
  assert.equal(D.manyRefusal(m, 'sale_promo'), null) // already many: it may be turned off
  for (let i = 0; i < 3; i++) m = D.setJoin(D.addTable(m, { alias: `b${i}`, datasource_id: 60 + i, from: 'sales', on: [['id', 'x']] }), `b${i}`, { many: true })
  m = D.addTable(m, { alias: 'extra', datasource_id: 70, from: 'sales', on: [['id', 'x']] })
  assert.equal(D.manyRefusal(m, 'extra'), 'full')
  assert.equal(D.manyRefusal(m, 'b1'), null)
})

test('a many join is an edge that says so', () => {
  const m = bridged()
  const e = C.joinEdges(m, { sales: { x: 0, y: 0 }, sale_promo: { x: 500, y: 0 }, promo: { x: 1000, y: 0 } }, () => ['id'])
  assert.deepEqual(e.map((x) => [x.table, x.many]), [['sale_promo', true], ['promo', false]])
})

test('the first name of an attribute made of a column says the role when the datasource is on the canvas twice', () => {
  let m = D.setFacts(D.emptyModel(), 41, 'sales')
  m = D.addTable(m, { alias: 'calendar', datasource_id: 9, from: 'sales', on: [['order_date', 'day']] })
  const alone = D.addAttribute(m, { table: 'calendar', column: 'month_name' })
  assert.equal(D.attributesOf(alone)[0].name, 'Month name')
  m = D.addTable(m, { alias: 'calendar_2', datasource_id: 9, from: 'sales', on: [['ship_date', 'day']] })
  m = D.addAttribute(m, { table: 'calendar', column: 'month_name' })
  m = D.addAttribute(m, { table: 'calendar_2', column: 'month_name' })
  assert.deepEqual(D.attributesOf(m).map((a) => a.name), ['Month name (calendar)', 'Month name (calendar_2)'])
  // a loose copy of the datasource is a role too
  const loose = D.addLoose(D.addTable(D.setFacts(D.emptyModel(), 1, 'f'), { alias: 'a', datasource_id: 5, from: 'f', on: [] }), { alias: 'a_2', datasource_id: 5 })
  assert.equal(D.attributesOf(D.addAttribute(loose, { table: 'a', column: 'x' }))[0].name, 'X (a)')
  // a name given by the person is kept as it is
  assert.equal(D.attributesOf(D.addAttribute(m, { table: 'calendar', column: 'day', name: 'Order day' })).at(-1).name, 'Order day')
})

test('a table added twice has its own alias, and renaming an alias renames the role in every place', () => {
  const taken = ['sales', 'calendar']
  assert.equal(D.aliasFor('Calendar', taken), 'calendar_2')
  let m = D.setFacts(D.emptyModel(), 41, 'sales')
  m = D.addTable(m, { alias: 'calendar_2', datasource_id: 9, from: 'sales', on: [['ship_date', 'day']] })
  m = D.addAttribute(m, { table: 'calendar_2', column: 'month', name: 'Ship month' })
  m = D.addMeasure(m, 'N', 'COUNT([calendar_2.month])')
  const r = D.renameAlias(m, 'calendar_2', 'ship_calendar')
  assert.equal(D.tablesOf(r)[0].alias, 'ship_calendar')
  assert.equal(D.attributesOf(r)[0].table, 'ship_calendar')
  assert.equal(D.measuresOf(r)[0].expression, 'COUNT([ship_calendar.month])')
})

test('every language has the texts of the many join, and they carry their placeholders', () => {
  const keys = ['joinMany', 'joinManyHelp', 'joinManyBeyond', 'joinManyBelow', 'joinManyFull', 'manyBadge', 'manyHint', 'edgeLabelMany']
  for (const [lang, l] of Object.entries(langs)) {
    for (const k of keys) assert.ok(typeof l.semanticDesigner[k] === 'string' && l.semanticDesigner[k].length > 3, `${lang}.${k}`)
    assert.match(l.semanticDesigner.joinManyHelp, /\{from\}/, lang)
    assert.match(l.semanticDesigner.joinManyBeyond, /\{from\}/, lang)
    assert.match(l.semanticDesigner.joinManyFull, /\{n\}/, lang)
    assert.match(l.semanticDesigner.edgeLabelMany, /\{join\}/, lang)
  }
})

test('the texts of the app say it in generic words, and the screens use the keys', () => {
  const en = langs.en.semanticDesigner
  for (const k of ['joinMany', 'joinManyHelp', 'manyHint']) assert.doesNotMatch(en[k], /sale|promotion|order|customer/i, k)
  assert.match(read('../components/semantic/SmInspector.vue'), /semanticDesigner\.joinMany\b/)
  assert.match(read('../components/semantic/SmFields.vue'), /semanticDesigner\.manyBadge/)
  assert.match(read('../components/semantic/SmCanvas.vue'), /semanticDesigner\.edgeLabelMany/)
})

test('a join that starts from another table, or is reversed, is not many any more', () => {
  const m = bridged()
  assert.equal(D.tablesOf(D.setJoin(m, 'sale_promo', { from: 'sale_promo_x' }))[0].join.many, undefined)
  assert.equal(D.tablesOf(D.setJoin(m, 'sale_promo', { from: 'sales' }))[0].join.many, true) // the same table: nothing moved
  assert.equal(D.tablesOf(D.setJoin(m, 'sale_promo', { from: 'sales', many: true }))[0].join.many, true)
  // promo hangs from the bridge: turned round, the bridge joins from promo, and neither is many
  const r = C.reverseJoin(m, 'promo', () => ['id', 'promo_id', 'name'])
  const bridge = r ? D.tablesOf(r).find((t) => t.alias === 'sale_promo') : null
  assert.ok(r === null || !bridge.join.many)
  let two = D.setFacts(D.emptyModel(), 1, 'f')
  two = D.addTable(two, { alias: 'a', datasource_id: 2, from: 'f', on: [['k', 'k']] })
  two = D.addTable(two, { alias: 'b', datasource_id: 3, from: 'a', on: [['k', 'k']] })
  two = D.setJoin(two, 'b', { many: true })
  const turned = C.reverseJoin(two, 'b', () => ['k'])
  assert.ok(turned)
  assert.equal(D.tablesOf(turned).some((t) => t.join.many), false)
})

test('a join cannot be many when a table that hangs from it already is', () => {
  let m = D.setFacts(D.emptyModel(), 1, 'f')
  m = D.addTable(m, { alias: 'a', datasource_id: 2, from: 'f', on: [['k', 'k']] })
  m = D.addTable(m, { alias: 'b', datasource_id: 3, from: 'a', on: [['k', 'k']] })
  m = D.setJoin(m, 'b', { many: true })
  assert.equal(D.manyRefusal(m, 'a'), 'below')
  assert.equal(D.manyRefusal(m, 'b'), null)
})

test('an attribute beyond the bridge is not offered where the check would refuse it, and says so where it is listed', () => {
  let m = bridged()
  m = D.addMeasure(m, 'Total', 'SUM([sales.amount])')
  assert.deepEqual(D.semiChoices(m, 'Total'), ['Region'])
  const inspector = read('../components/semantic/SmInspector.vue')
  assert.match(inspector, /!attributeBeyondMany\(props\.model, o\.value\)/) // the grain of an aggregate
  assert.match(inspector, /hint: manyHint\(/)
  assert.match(read('../components/semantic/SmFields.vue'), /attributeBeyondMany\(model, a\.name\)/)
  assert.match(read('../components/semantic/SmFields.vue'), /attributeBeyondMany\(model, l\)/)
  assert.match(read('../components/semantic/SemanticQuestionPicker.vue'), /attributeBeyondMany\(props\.model, n\)/)
})

test('the edge of a many join stays thick when it is selected or has the focus', () => {
  const css = read('../components/semantic/SmCanvas.vue')
  assert.match(css, /vue-flow__edge\.many:focus-visible \.vue-flow__edge-path\) \{ stroke-width: 3\.5/)
  assert.ok(css.indexOf('.many:focus-visible .vue-flow__edge-path') > css.indexOf('.vue-flow__edge:focus-visible .vue-flow__edge-path'))
})

test('the name «Column (alias)» of an attribute is renamed like any other', () => {
  let m = D.setFacts(D.emptyModel(), 41, 'sales')
  m = D.addTable(m, { alias: 'calendar', datasource_id: 9, from: 'sales', on: [['d', 'day']] })
  m = D.addTable(m, { alias: 'calendar_2', datasource_id: 9, from: 'sales', on: [['s', 'day']] })
  m = D.addAttribute(m, { table: 'calendar_2', column: 'month' })
  const was = D.attributesOf(m)[0].name
  assert.equal(was, 'Month (calendar_2)')
  m = D.addMeasure(m, 'N', 'COUNT()')
  const r = D.renameItem(m, was, 'Ship month')
  assert.equal(D.attributesOf(r)[0].name, 'Ship month')
})
