// The semantic model designer's logic (composables/semanticDesign.ts) and its client: the edits of
// the model's JSON, the question the panel makes, the problems by element and what each failure of
// a route means for the page. No screen here: the page only calls these.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const D = await import('../composables/semanticDesign.ts')
const M = await import('../composables/useSemanticModels.ts')
const C = await import('../composables/semanticCanvas.ts')
const langs = {
  en: (await import('../i18n/locales/en.gen.ts')).default, it: (await import('../i18n/locales/it.gen.ts')).default,
  fr: (await import('../i18n/locales/fr.gen.ts')).default, de: (await import('../i18n/locales/de.gen.ts')).default,
  es: (await import('../i18n/locales/es.gen.ts')).default,
}
const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8')

const star = () => {
  let m = D.setFacts(D.emptyModel(), 41, 'sales')
  m = D.addTable(m, { alias: 'customer', datasource_id: 12, from: 'sales', on: [['customer_id', 'id']] })
  m = D.addTable(m, { alias: 'region', datasource_id: 13, from: 'customer', on: [['region_code', 'code']] })
  m = D.addAttribute(m, { table: 'customer', column: 'name', name: 'Cliente' })
  m = D.addAttribute(m, { table: 'region', column: 'name', name: 'Regione' })
  m = D.addAttribute(m, { table: 'sales', column: 'order_date', name: 'Data ordine', dates: true })
  // the date's own hierarchy (tested on its own): the tests below count the hierarchies they make
  m = { ...m, hierarchies: [] }
  m = D.addMeasure(m, 'Ricavi', 'SUM([sales.amount])')
  m = D.addMeasure(m, 'Margine', '[Ricavi] - SUM([customer.x])')
  return m
}

test('an edit returns a new model and leaves the old one alone', () => {
  const m = D.emptyModel()
  const next = D.addMeasure(m, 'Ricavi', 'SUM([a.b])')
  assert.equal(D.measuresOf(m).length, 0)
  assert.equal(D.measuresOf(next).length, 1)
})

test('tables: a dimension joins from a table of the model, and a branch goes with its root', () => {
  const m = star()
  assert.deepEqual(D.allTables(m).map((t) => t.alias), ['sales', 'customer', 'region'])
  assert.deepEqual(D.branchOf(m, 'customer'), ['customer', 'region'])
  // a table cannot join from itself or from what hangs from it: that would be a cycle
  assert.deepEqual(D.joinableFrom(m, 'customer'), ['sales'])
  const r = D.removeTable(m, 'customer')
  assert.deepEqual(r.tables, ['customer', 'region'])
  assert.deepEqual(r.attributes, ['Cliente', 'Regione'])
  assert.deepEqual(D.attributesOf(r.model).map((a) => a.name), ['Data ordine'])
  // the measures are left for the check to name
  assert.equal(D.measuresOf(r.model).length, 2)
})

test('removing a table says how many row rules filter on its attributes, and keeps them', () => {
  let m = star()
  m = D.addRowRule(m, 'Regione')
  m = D.addRowRule(m, 'Data ordine')
  const r = D.removeTable(m, 'customer')
  assert.equal(r.rules, 1)
  assert.deepEqual(D.rowRulesOf(r.model).map((x) => x.attribute), ['Regione', 'Data ordine'])
  assert.equal(D.removeTable(star(), 'region').rules, 0)
})

test('a selection is kept only while the model has what it names', () => {
  let m = star()
  m = D.addHierarchy(m, 'Geografia', ['Regione'])
  m = D.addRowRule(m, 'Regione')
  for (const sel of [{ kind: 'table', key: 'sales' }, { kind: 'join', key: 'customer' }, { kind: 'attribute', key: 'Cliente' },
    { kind: 'measure', key: 'Ricavi' }, { kind: 'hierarchy', key: 0 }, { kind: 'rule', key: 0 }]) assert.equal(D.selectionIn(m, sel), sel)
  for (const sel of [{ kind: 'table', key: 'ghost' }, { kind: 'join', key: 'sales' }, { kind: 'attribute', key: 'Nope' },
    { kind: 'measure', key: 'Nope' }, { kind: 'hierarchy', key: 1 }, { kind: 'rule', key: 3 }]) assert.equal(D.selectionIn(m, sel), null, JSON.stringify(sel))
  assert.equal(D.selectionIn(m, null), null)
})

test('a rename is told from another edit that changes the selection', () => {
  const m = star()
  const was = { kind: 'attribute', key: 'Cliente' }
  const renamed = D.renameItem(m, 'Cliente', 'Customer')
  assert.deepEqual(D.renameOf(m, renamed, was, { kind: 'attribute', key: 'Customer' }), { kind: 'attribute', from: 'Cliente', to: 'Customer' })
  // a new attribute selected while another one was: both are in the model, nothing was renamed
  const added = D.addAttribute(m, { table: 'customer', column: 'city' })
  assert.equal(D.renameOf(m, added, was, { kind: 'attribute', key: 'City' }), null)
  // a measure made while an attribute was selected
  const measured = D.addMeasure(m, 'Sum of amount', 'SUM([sales.amount])')
  assert.equal(D.renameOf(m, measured, was, { kind: 'measure', key: 'Sum of amount' }), null)
  assert.equal(D.renameOf(m, measured, { kind: 'measure', key: 'Ricavi' }, { kind: 'measure', key: 'Sum of amount' }), null)
  // an alias
  const moved = D.renameAlias(m, 'customer', 'client')
  assert.deepEqual(D.renameOf(m, moved, { kind: 'table', key: 'customer' }, { kind: 'table', key: 'client' }), { kind: 'table', from: 'customer', to: 'client' })
  assert.equal(D.renameOf(m, m, was, undefined), null)
  assert.equal(D.renameOf(m, m, null, was), null)
})

test('removing an attribute takes it out of the hierarchies (a hierarchy with no level goes); its row rule stays, closed', () => {
  let m = star()
  m = D.addHierarchy(m, 'Geografia', ['Regione', 'Cliente'])
  m = D.addHierarchy(m, 'Calendario', ['Data ordine.year', 'Data ordine.month'])
  m = D.addRowRule(m, 'Regione')
  const a = D.removeAttribute(m, 'Regione')
  assert.deepEqual(D.hierarchiesOf(a)[0].levels, ['Cliente'])
  // the rule is not dropped with its attribute: the check refuses it until the person changes it
  assert.deepEqual(D.rowRulesOf(a).map((r) => r.attribute), ['Regione'])
  const b = D.removeAttribute(m, 'Data ordine')
  assert.deepEqual(D.hierarchiesOf(b).map((h) => h.name), ['Geografia'])
  // a date attribute that stops being one loses the levels in use
  const c = D.patchAttribute(m, 'Data ordine', { dates: false })
  assert.deepEqual(D.hierarchiesOf(c).map((h) => h.name), ['Geografia'])
})

test('names are unique across attributes and measures; the alias is made of letters, digits and underscores', () => {
  const m = star()
  assert.equal(D.uniqueName('Ricavi', D.itemNames(m)), 'Ricavi 2')
  assert.equal(D.aliasFor('Vendite 2026 (città)', ['vendite_2026_citta']), 'vendite_2026_citta_2')
  assert.equal(D.aliasFor('2026', []), 't_2026')
  const again = D.addMeasure(m, 'Ricavi', '')
  assert.deepEqual(D.measuresOf(again).map((x) => x.name), ['Ricavi', 'Margine', 'Ricavi 2'])
  assert.equal(D.labelOfColumn('order_date'), 'Order date')
})

test('a rename reaches the formulas, the hierarchies and the rules; one that clashes changes nothing', () => {
  let m = star()
  m = D.addHierarchy(m, 'Calendario', ['Data ordine.year'])
  m = D.addRowRule(m, 'Regione')
  const r = D.renameItem(m, 'Ricavi', 'Fatturato')
  assert.equal(D.measuresOf(r)[1].expression, '[Fatturato] - SUM([customer.x])')
  const d = D.renameItem(m, 'Data ordine', 'Ordine')
  assert.deepEqual(D.hierarchiesOf(d)[0].levels, ['Ordine.year'])
  assert.equal(D.rowRulesOf(D.renameItem(m, 'Regione', 'Area'))[0].attribute, 'Area')
  assert.equal(D.renameItem(m, 'Ricavi', 'Cliente'), m)
  assert.equal(D.renameItem(m, 'Ricavi', '  '), m)
  const a = D.renameAlias(m, 'customer', 'cust')
  assert.equal(D.tablesOf(a)[0].alias, 'cust')
  assert.equal(D.tablesOf(a)[1].join.from, 'cust')
  assert.equal(D.attributesOf(a)[0].table, 'cust')
  assert.equal(D.measuresOf(a)[1].expression, '[Ricavi] - SUM([cust.x])')
  assert.equal(D.renameAlias(m, 'customer', 'region'), m)
  assert.equal(D.renameAlias(m, 'customer', 'no good'), m)
})

test('row rules: add, change the permissions columns, remove', () => {
  let m = D.addRowRule(star(), 'Regione')
  m = D.patchRowRule(m, 0, { datasource_id: 77, who: 'utente', value: 'regione' })
  assert.deepEqual(D.rowRulesOf(m)[0], { attribute: 'Regione', permissions: { datasource_id: 77, who: 'utente', value: 'regione' } })
  const gone = D.removeRowRule(m, 0)
  assert.equal('row_rules' in gone, false)
})

test('the output of a materialized model: the mode keeps what was typed, and a live model leaves out an empty one', () => {
  let m = D.setMode(D.emptyModel(), 'materialized', 4)
  assert.deepEqual(m.materialized, { name: '', project_id: 4 })
  m = D.setMaterialized(m, { name: 'Vendite' })
  assert.equal(D.modelForSave(m).materialized.name, 'Vendite')
  const live = D.setMode(D.setMode(D.emptyModel(), 'materialized', 4), 'live', 4)
  assert.equal('materialized' in D.modelForSave(live), false)
})

test('two models with the same content are the same whatever the order of their keys', () => {
  assert.ok(D.sameModel({ a: 1, b: { c: 2, d: 3 } }, { b: { d: 3, c: 2 }, a: 1 }))
  assert.ok(!D.sameModel({ a: 1 }, { a: 2 }))
  assert.ok(D.sameModel({ a: 1, b: undefined }, { a: 1 }))
})

// ── the question ──
const type = (alias, column) => ({ 'sales.amount': 'Float64', 'sales.year_n': 'Int64', 'customer.name': 'Utf8', 'region.name': 'Utf8' })[`${alias}.${column}`]

test('the panel puts a name once on an area, orders it and drops it', () => {
  let q = D.emptyQuestion()
  q = D.placeField(q, 'rows', 'Regione')
  q = D.placeField(q, 'rows', 'Cliente')
  q = D.placeField(q, 'rows', 'Regione') // already there: it moves to the end
  assert.deepEqual(q.rows, ['Cliente', 'Regione'])
  q = D.moveField(q, 'rows', 'Regione', -1)
  assert.deepEqual(q.rows, ['Regione', 'Cliente'])
  assert.deepEqual(D.moveField(q, 'rows', 'Regione', -1).rows, ['Regione', 'Cliente'])
  q = D.placeField(q, 'values', 'Ricavi')
  q = { ...q, sort: { by: 'Ricavi', direction: 'desc' } }
  q = D.dropField(q, 'values', 'Ricavi')
  assert.equal(q.sort, null)
  assert.ok(D.isAskable(q))
  assert.ok(!D.isAskable(D.emptyQuestion()))
})

test('the question the panel makes is asked on the draft, with filters of the right kind', () => {
  const m = star()
  let q = D.placeField(D.placeField(D.emptyQuestion(), 'rows', 'Regione'), 'rows', 'Data ordine.year')
  q = D.placeField(q, 'values', 'Ricavi')
  q = {
    ...q, sort: { by: 'Ricavi', direction: 'desc' },
    filters: [
      { attribute: 'Data ordine.year', op: 'in', text: '2025, 2026' },
      { attribute: 'Regione', op: 'not_in', text: 'Estero' },
      { attribute: 'Data ordine.year', op: 'between', text: '2020', to: '2022' },
      { attribute: 'Cliente', op: 'is_null', text: '' },
      { attribute: 'Cliente', op: '=', text: '' }, // not whole: left out
    ],
  }
  const ask = D.buildAsk(q, m, type, { version: 'draft' })
  assert.equal(ask.version, 'draft')
  assert.equal(ask.limit, 1000)
  assert.equal('explain' in ask, false)
  assert.deepEqual(ask.measures, ['Ricavi'])
  assert.deepEqual(ask.attributes, ['Regione', 'Data ordine.year'])
  assert.deepEqual(ask.sort, [{ by: 'Ricavi', direction: 'desc' }])
  assert.deepEqual(ask.filters, [
    { attribute: 'Data ordine.year', op: 'in', values: [2025, 2026] },
    { attribute: 'Regione', op: 'not_in', values: ['Estero'] },
    { attribute: 'Data ordine.year', op: 'between', values: [2020, 2022] },
    { attribute: 'Cliente', op: 'is_null' },
  ])
  assert.equal(D.buildAsk(q, m, type, { version: 'draft', explain: true }).explain, true)
})

test('the kind of an attribute decides how a typed value is sent', () => {
  const m = star()
  assert.equal(D.attributeKind(m, 'Regione', type), 'text')
  assert.equal(D.attributeKind(m, 'Data ordine', type), 'date')
  assert.equal(D.attributeKind(m, 'Data ordine.year', type), 'number')
  assert.equal(D.attributeKind(m, 'Data ordine.day', type), 'date')
  assert.equal(D.coerceValue('2025', 'number'), 2025)
  assert.equal(D.coerceValue('abc', 'number'), null)
  assert.equal(D.coerceValue('2025', 'text'), '2025')
  assert.equal(D.coerceValue('12', 'unknown'), 12)
  assert.equal(D.coerceValue('Nord', 'unknown'), 'Nord')
  assert.equal(D.coerceValue('', 'text'), null)
  assert.deepEqual(D.splitValues('a, b,, c '), ['a', 'b', 'c'])
})

test('what the model no longer has leaves the question, and a rename follows it', () => {
  const m = star()
  let q = D.placeField(D.placeField(D.emptyQuestion(), 'rows', 'Regione'), 'rows', 'Data ordine.month')
  q = D.placeField(q, 'values', 'Ricavi')
  q = D.placeField(q, 'values', 'Costi')
  const pruned = D.pruneQuestion(q, m)
  assert.deepEqual(pruned.values, ['Ricavi'])
  assert.deepEqual(pruned.rows, ['Regione', 'Data ordine.month'])
  assert.equal(D.pruneQuestion(pruned, m), pruned)
  const r = D.renameInQuestion({ ...q, sort: { by: 'Ricavi', direction: 'asc' } }, 'Data ordine', 'Ordine')
  assert.deepEqual(r.rows, ['Regione', 'Ordine.month'])
  assert.equal(D.renameInQuestion(r, 'Ricavi', 'Fatturato').sort.by, 'Fatturato')
})

test('the fields a formula may name are the columns as [alias.column] and the other measures', () => {
  const m = star()
  const ds = [{ id: 41, name: 's', project_id: 1, columns: [{ name: 'amount', dtype: 'Float64' }] }, { id: 12, name: 'c', project_id: 1, columns: [{ name: 'id', dtype: 'Int64' }] }]
  assert.deepEqual(D.formulaFields(m, ds, 'Margine').map((f) => f.name), ['sales.amount', 'customer.id', 'Ricavi'])
  assert.deepEqual(D.columnsOfTable(m, ds, 'region'), [])
})

// ── problems by element ──
test('a problem is placed on the element its path names', () => {
  assert.deepEqual(D.spotOf('tables[1].join.from'), { kind: 'tables', index: 1, field: 'join.from' })
  assert.deepEqual(D.spotOf('measures[2].expression'), { kind: 'measures', index: 2, field: 'expression' })
  assert.deepEqual(D.spotOf('row_rules[0].permissions.datasource_id'), { kind: 'row_rules', index: 0, field: 'permissions.datasource_id' })
  assert.deepEqual(D.spotOf('facts.datasource_id'), { kind: 'facts', index: null, field: 'datasource_id' })
  assert.deepEqual(D.spotOf('mode').kind, 'model')
})

test('the problems of an element, of one of its fields, and what is left once it is edited', () => {
  const ps = [
    { path: 'measures[0].expression', message: 'a', pos: 4, length: 3 },
    { path: 'measures[1].expression', message: 'b' },
    { path: 'measures[1].format', message: 'c' },
    { path: 'attributes[0].column', message: 'd' },
  ]
  assert.deepEqual(D.problemsAt(ps, 'measures', 1).map((p) => p.message), ['b', 'c'])
  assert.equal(D.problemOnField(ps, 'measures', 0, 'expression').pos, 4)
  assert.equal(D.problemOnField(ps, 'measures', 1, 'expression').message, 'b')
  assert.equal(D.problemOnField(ps, 'attributes', 1, 'column'), null)
  assert.deepEqual(D.withoutProblems(ps, 'measures', 1).map((p) => p.message), ['a', 'd'])
  assert.equal(D.problemCounts(ps).get('measures:1'), 2)
  const m = star()
  assert.deepEqual(D.spotOfSelection(m, { kind: 'measure', key: 'Margine' }), { kind: 'measures', index: 1 })
  assert.deepEqual(D.spotOfSelection(m, { kind: 'table', key: 'region' }), { kind: 'tables', index: 1 })
  assert.equal(D.spotOfSelection(m, null), null)
})

test('the keys that repeat: the draft checked now, else the published version when it is the one on screen', () => {
  const w = [{ code: 'key_repeats', table: 'customer', message: 'repeats' }]
  const last = { draft: { checked_at: 't', draft_hash: 'h2', checked: 2, tables: [], warnings: w }, published: { checked_at: 't', version: 3, checked: 2, tables: [], warnings: [] } }
  assert.deepEqual(D.keyWarningsOf(last, 'h2', 3, 'modified'), w)
  assert.deepEqual(D.keyWarningsOf(last, 'other', 3, 'modified'), [])
  assert.deepEqual(D.keyWarningsOf({ ...last, draft: null, published: { ...last.published, warnings: w } }, 'x', 3, 'published'), w)
  assert.deepEqual(D.keyWarningsOf({ ...last, draft: null, published: { ...last.published, warnings: w } }, 'x', 4, 'published'), [])
  assert.deepEqual(D.keyWarningsOf(null, 'h', null, 'draft'), [])
  assert.equal(D.keyWarningsByTable(w).get('customer').length, 1)
  assert.equal(D.warningText(w[0]), 'repeats')
})

// ── the failures of a route ──
const said = (e) => e?.data?.detail ?? 'x'
const fail = (status, data) => Object.assign(new Error('f'), { statusCode: status, data })

test('a 422 carries the problems, a 409 with a hash is a draft saved meanwhile, any other 409 is the model that moved', () => {
  const problems = [{ path: 'tables[0]', message: 'm' }]
  assert.deepEqual(D.classifyFailure(fail(422, { detail: 'd', problems }), said), { kind: 'refused', problems, message: 'd' })
  assert.deepEqual(D.classifyFailure(fail(422, { detail: 'only words' }), said), { kind: 'refused', problems: [], message: 'only words' })
  assert.deepEqual(D.classifyFailure(fail(409, { detail: 'stale', draft_hash: 'abc' }), said), { kind: 'stale', hash: 'abc', message: 'stale' })
  assert.equal(D.classifyFailure(fail(409, { detail: 'The model was moved meanwhile: try again' }), said).kind, 'conflict')
  assert.equal(D.classifyFailure({ response: { status: 409 }, data: { detail: 'n' } }, said).kind, 'conflict')
  assert.equal(D.classifyFailure(fail(403, { detail: 'no' }), said).kind, 'forbidden')
  assert.equal(D.classifyFailure(fail(404, { detail: 'no' }), said).kind, 'gone')
  for (const s of [502, 503, 504]) assert.equal(D.classifyFailure(fail(s, {}), said).kind, 'unavailable')
  assert.equal(D.classifyFailure(fail(500, {}), said).kind, 'other')
  assert.equal(D.failureStatus(null), null)
})

test('an answer with no row because of the row rules is not an answer with no group', () => {
  assert.ok(D.noRowsVisible([{ code: 'no_rows_visible', message: 'none' }]))
  assert.ok(!D.noRowsVisible([{ code: 'key_repeats' }]))
  assert.ok(!D.noRowsVisible(undefined))
  assert.deepEqual(D.answerWarnings([{ code: 'no_rows_visible' }, { code: 'key_repeats' }, { code: 'permission_values_ignored', message: 'x' }]).map((w) => w.code), ['permission_values_ignored'])
})

// ── the canvas ──
const COLS = {
  sales: ['id', 'customer_id', 'product_id', 'amount', 'order_date'],
  customer: ['id', 'name', 'region_code'],
  region: ['code', 'name'],
  products: ['id', 'name'],
  price_list: ['product_id', 'price'],
}
const columnsOf = (a) => COLS[a] ?? []
const sizeOf = (a) => C.nodeHeight(columnsOf(a).length)
const rectsOf = (m, at) => D.allTables(m).map((t) => ({ alias: t.alias, x: at[t.alias].x, y: at[t.alias].y, w: C.NODE_W, h: sizeOf(t.alias) }))
const noOverlap = (rects) => {
  for (let i = 0; i < rects.length; i++) for (let j = i + 1; j < rects.length; j++) assert.ok(!C.overlaps(rects[i], rects[j]), `${rects[i].alias} over ${rects[j].alias}`)
}

test('linking two columns joins the dimension from the table the link starts at', () => {
  let m = D.setFacts(D.emptyModel(), 1, 'sales')
  m = D.addTable(m, { alias: 'customer', datasource_id: 2, from: 'sales', on: [] })
  const r = C.connectColumns(m, { table: 'sales', column: 'customer_id' }, { table: 'customer', column: 'id' })
  assert.ok(r.ok)
  assert.equal(r.did, 'join')
  assert.deepEqual(D.tablesOf(r.model)[0].join, { from: 'sales', on: [['customer_id', 'id']] })
  // the old model is left alone
  assert.deepEqual(D.tablesOf(m)[0].join.on, [])
  // from a dimension already linked, to another one
  let n = D.addTable(r.model, { alias: 'region', datasource_id: 3, from: 'sales', on: [] })
  const s = C.connectColumns(n, { table: 'customer', column: 'region_code' }, { table: 'region', column: 'code' })
  assert.ok(s.ok)
  assert.deepEqual(D.tablesOf(s.model)[1].join, { from: 'customer', on: [['region_code', 'code']] })
})

test('a second link from the same table adds a pair to the key, the same link twice does nothing', () => {
  let m = D.setFacts(D.emptyModel(), 1, 'sales')
  m = D.addTable(m, { alias: 'customer', datasource_id: 2, from: 'sales', on: [['customer_id', 'id']] })
  const a = C.connectColumns(m, { table: 'sales', column: 'order_date' }, { table: 'customer', column: 'name' })
  assert.ok(a.ok)
  assert.equal(a.did, 'pair')
  assert.deepEqual(D.tablesOf(a.model)[0].join.on, [['customer_id', 'id'], ['order_date', 'name']])
  const again = C.connectColumns(m, { table: 'sales', column: 'customer_id' }, { table: 'customer', column: 'id' })
  assert.deepEqual([again.ok, again.reason], [false, 'duplicate'])
})

test('a link dragged the wrong way round is turned; the same table and a missing one are refused', () => {
  const m = star()
  const why = (from, to) => { const r = C.connectColumns(m, from, to); return r.ok ? 'ok' : r.reason }
  // from the dimension's key to the facts: turned round, it is the pair the join already has
  assert.equal(why({ table: 'customer', column: 'id' }, { table: 'sales', column: 'customer_id' }), 'duplicate')
  const turned = C.connectColumns(m, { table: 'customer', column: 'name' }, { table: 'sales', column: 'customer_id' })
  assert.equal(turned.ok, true)
  assert.deepEqual(D.tablesOf(turned.model).find((t) => t.alias === 'customer').join.on.at(-1), ['customer_id', 'name'])
  assert.equal(why({ table: 'customer', column: 'id' }, { table: 'customer', column: 'name' }), 'same')
  // region hangs from customer: dragged from region to customer it is region that joins from customer
  assert.equal(why({ table: 'region', column: 'code' }, { table: 'customer', column: 'region_code' }), 'duplicate')
  assert.equal(C.connectRefusal(m, 'region', 'customer'), 'cycle')
  assert.equal(C.connectRefusal(m, 'customer', 'sales'), 'facts')
  assert.equal(why({ table: 'ghost', column: 'a' }, { table: 'customer', column: 'id' }), 'missing')
  assert.equal(why({ table: 'sales', column: 'a' }, { table: 'ghost', column: 'id' }), 'missing')
})

test('a table dragged onto the canvas after the facts is loose: on the canvas, out of the model', () => {
  const ds = (id, name, cols) => ({ id, name, columns: cols.map((name) => ({ name })) })
  const first = C.dropDatasource(D.emptyModel(), ds(41, 'Sales 2026', COLS.sales))
  assert.deepEqual([first.as, first.alias], ['facts', 'sales_2026'])
  assert.deepEqual(first.model.facts, { alias: 'sales_2026', datasource_id: 41 })

  const m = D.setFacts(D.emptyModel(), 41, 'sales')
  const second = C.dropDatasource(m, ds(12, 'customer', COLS.customer))
  assert.deepEqual([second.as, second.alias], ['loose', 'customer'])
  // no join, not a table of the model: only the diagram knows it
  assert.deepEqual(D.tablesOf(second.model), [])
  assert.deepEqual(D.looseOf(second.model), [{ alias: 'customer', datasource_id: 12 }])
  assert.deepEqual(D.canvasTables(second.model).map((t) => t.alias), ['sales', 'customer'])
  assert.equal(D.tableDatasource(second.model, 'customer'), 12)
  // a name already on the canvas (loose ones too) gets another alias
  const twice = C.dropDatasource(second.model, ds(14, 'customer', COLS.customer))
  assert.equal(twice.alias, 'customer_2')
  // the dropped model is a new one
  assert.deepEqual(D.looseOf(m), [])
  // the model the engine reads is the same with or without them
  assert.ok(D.sameModel(D.withoutDiagram(second.model), m))
})

test('a column dragged from the model onto a loose table joins it, and so does the other way round', () => {
  const base = D.addLoose(D.addLoose(star(), { alias: 'products', datasource_id: 14 }), { alias: 'calendar', datasource_id: 15 })
  const joined = { from: 'sales', on: [['product_id', 'id']] }
  // from a table of the model to the loose one: it joins from where the drag started
  const a = C.connectColumns(base, { table: 'sales', column: 'product_id' }, { table: 'products', column: 'id' })
  assert.equal(a.ok, true)
  assert.equal(a.table, 'products')
  assert.deepEqual(D.tablesOf(a.model).find((t) => t.alias === 'products'), { alias: 'products', datasource_id: 14, join: joined })
  assert.deepEqual(D.looseOf(a.model).map((t) => t.alias), ['calendar'])
  // from the loose one to the model: turned round, the loose one is the one that enters
  const b = C.connectColumns(base, { table: 'products', column: 'id' }, { table: 'sales', column: 'product_id' })
  assert.equal(b.ok, true)
  assert.equal(b.table, 'products')
  assert.deepEqual(D.tablesOf(b.model).find((t) => t.alias === 'products').join, joined)
  // from a dimension of the model, not only from the facts
  const c = C.connectColumns(base, { table: 'region', column: 'code' }, { table: 'calendar', column: 'day' })
  assert.deepEqual(D.tablesOf(c.model).find((t) => t.alias === 'calendar').join, { from: 'region', on: [['code', 'day']] })
  // it stays where the person put it
  const placed = D.setPosition(D.setWidth(D.setPosition(base, 'products', { x: 7, y: 8 }), 'products', 333), 'products', { x: 7, y: 8 })
  const d = C.connectColumns(placed, { table: 'sales', column: 'product_id' }, { table: 'products', column: 'id' })
  assert.deepEqual(D.positionsOf(d.model).products, { x: 7, y: 8, w: 333 })
  // the model that results is a whole one: nothing of the diagram but the layout is left of it
  assert.equal(D.looseOf(a.model).some((t) => t.alias === 'products'), false)
})

test('a loose table does not join a model that already has as many tables as the gateway keeps', () => {
  let m = D.setFacts(D.emptyModel(), 1, 'f')
  for (let i = 1; i < D.MAX_TABLES; i++) m = D.addTable(m, { alias: `d${i}`, datasource_id: 100 + i, from: 'f', on: [['k', 'k']] })
  assert.equal(D.allTables(m).length, D.MAX_TABLES)
  const full = D.addLoose(m, { alias: 'extra', datasource_id: 999 })
  assert.equal(C.connectRefusal(full, 'f', 'extra'), 'full')
  assert.deepEqual(C.connectColumns(full, { table: 'f', column: 'k' }, { table: 'extra', column: 'k' }), { ok: false, reason: 'full' })
  // one table fewer, and it joins
  const room = D.addLoose(D.removeTable(m, 'd1').model, { alias: 'extra', datasource_id: 999 })
  assert.equal(C.connectRefusal(room, 'f', 'extra'), null)
})

test('two loose tables are not joined to each other, and a table that is not there is not joined at all', () => {
  const base = D.addLoose(D.addLoose(star(), { alias: 'products', datasource_id: 14 }), { alias: 'calendar', datasource_id: 15 })
  assert.equal(C.connectRefusal(base, 'products', 'calendar'), 'loose')
  assert.deepEqual(C.connectColumns(base, { table: 'products', column: 'id' }, { table: 'calendar', column: 'day' }), { ok: false, reason: 'loose' })
  assert.equal(C.connectRefusal(base, 'products', 'ghost'), 'missing')
  assert.equal(C.connectRefusal(base, 'products', 'products'), 'same')
  // the «Join to…» menu: a column of the model offers the loose tables' columns, a loose one the model's tables
  const cols = (a) => ({ ...COLS, calendar: ['day'], products: ['id'] })[a] ?? []
  const fromModel = C.joinTargets(base, { table: 'sales', column: 'product_id' }, cols).map((x) => `${x.table}.${x.column}`)
  assert.ok(fromModel.includes('products.id') && fromModel.includes('calendar.day'))
  const fromLoose = C.joinTargets(base, { table: 'products', column: 'id' }, cols).map((x) => x.table)
  assert.ok(fromLoose.includes('sales') && fromLoose.includes('customer') && !fromLoose.includes('calendar'))
  assert.equal(C.joinTargets(base, { table: 'products', column: 'id' }, cols)[0].same, true, 'a column named the same comes first')
})

test('a loose table leaves the canvas with its place; a join removed leaves its tables loose', () => {
  let m = D.addLoose(star(), { alias: 'products', datasource_id: 14 })
  m = D.setPosition(m, 'products', { x: 5, y: 6 })
  const gone = D.removeTable(m, 'products')
  assert.deepEqual(D.looseOf(gone.model), [])
  assert.deepEqual(gone.tables, ['products'])
  assert.equal('products' in D.positionsOf(gone.model), false)
  assert.equal('diagram' in gone.model, false, 'nothing left of the diagram')
  // a join removed: the table and what hangs from it stay on the canvas, loose, where they were; their attributes go
  let s = D.setPositions(star(), { sales: { x: 0, y: 0 }, customer: { x: 400, y: 0 }, region: { x: 800, y: 0 } })
  s = D.setWidth(s, 'customer', 300)
  const cut = D.removeTable(s, 'customer', { toLoose: true })
  assert.deepEqual(D.tablesOf(cut.model), [])
  assert.deepEqual(D.looseOf(cut.model), [{ alias: 'customer', datasource_id: 12 }, { alias: 'region', datasource_id: 13 }])
  assert.deepEqual(cut.attributes.sort(), ['Cliente', 'Regione'])
  assert.equal(D.attributesOf(cut.model).some((x) => x.table !== 'sales'), false)
  assert.deepEqual(D.positionsOf(cut.model).customer, { x: 400, y: 0, w: 300 })
  assert.deepEqual(D.positionsOf(cut.model).region, { x: 800, y: 0 })
  // and they can be joined again
  const again = C.connectColumns(cut.model, { table: 'sales', column: 'customer_id' }, { table: 'customer', column: 'id' })
  assert.equal(again.ok, true)
  // removed for good, a table takes its place with it
  const away = D.removeTable(s, 'customer')
  assert.deepEqual(D.looseOf(away.model), [])
  assert.equal('customer' in D.positionsOf(away.model), false)
  // an alias is not used twice on the canvas, loose ones included; a loose one is renamed with its place
  const withLoose = D.setPosition(D.addLoose(star(), { alias: 'products', datasource_id: 14 }), 'products', { x: 1, y: 2 })
  assert.equal(D.renameAlias(withLoose, 'customer', 'products'), withLoose)
  const renamed = D.renameAlias(withLoose, 'products', 'items')
  assert.deepEqual(D.looseOf(renamed), [{ alias: 'items', datasource_id: 14 }])
  assert.deepEqual(D.positionsOf(renamed).items, { x: 1, y: 2 })
  // what is selected on the canvas may be a loose table
  assert.deepEqual(D.selectionIn(withLoose, { kind: 'table', key: 'products' }), { kind: 'table', key: 'products' })
})

test('the width of a card is kept with its place, between the limits; a move and «Arrange» leave it be', () => {
  let m = D.setPosition(star(), 'customer', { x: 10, y: 20 })
  assert.equal(D.setWidth(m, 'region', 300), m, 'no place yet, no width')
  assert.deepEqual(D.positionsOf(D.setWidth(m, 'region', 300, { x: 5, y: 6 })).region, { x: 5, y: 6, w: 300 })
  m = D.setWidth(m, 'customer', 400.4)
  assert.deepEqual(D.positionsOf(m).customer, { x: 10, y: 20, w: 400 })
  assert.equal(D.positionsOf(D.setWidth(m, 'customer', 10)).customer.w, D.MIN_CARD_W)
  assert.equal(D.positionsOf(D.setWidth(m, 'customer', 1e6)).customer.w, D.MAX_CARD_W)
  assert.equal(D.positionsOf(D.setWidth(m, 'customer', NaN)).customer.w, D.MIN_CARD_W)
  assert.deepEqual(D.widthsOf(m), { customer: 400 })
  // moved: the width stays
  assert.deepEqual(D.positionsOf(D.setPosition(m, 'customer', { x: 99, y: 98 })).customer, { x: 99, y: 98, w: 400 })
  // arranged: new places, the same widths, and the loose tables stay loose
  const loose = D.addLoose(m, { alias: 'products', datasource_id: 14 })
  const arranged = D.setPositions(loose, C.autoLayout(loose, sizeOf))
  assert.equal(D.positionsOf(arranged).customer.w, 400)
  assert.deepEqual(D.looseOf(arranged), [{ alias: 'products', datasource_id: 14 }])
  assert.ok(D.positionsOf(arranged).products, 'the loose table has a place too')
  // saved: a width of a table that is not on the canvas goes with the place
  const stale = { ...m, diagram: { positions: { ...D.positionsOf(m), ghost: { x: 1, y: 1, w: 300 } } } }
  assert.deepEqual(Object.keys(D.positionsOf(D.modelForSave(stale))).sort(), ['customer'])
  // a loose table that the model has too is the model's
  const doubled = D.addLoose(star(), { alias: 'customer', datasource_id: 12 })
  assert.deepEqual(D.looseOf(D.modelForSave(doubled)), [])
  assert.equal('diagram' in D.modelForSave(doubled), false)
  // loose tables with places are all the diagram is worth keeping
  assert.deepEqual(D.looseOf(D.modelForSave(loose)), [{ alias: 'products', datasource_id: 14 }])
})

test('the layout leaves room for the widths the cards were given, and puts loose tables beyond the last column', () => {
  let m = star()
  m = D.setWidth(D.setPosition(m, 'sales', { x: 0, y: 0 }), 'sales', 400)
  m = D.addLoose(m, { alias: 'products', datasource_id: 14 })
  m = D.setWidth(D.setPosition(m, 'customer', { x: 900, y: 0 }), 'customer', 500)
  const at = C.autoLayout(m, sizeOf)
  const w = (a) => C.widthOf(m, a)
  const rects = D.canvasTables(m).map((t) => ({ alias: t.alias, x: at[t.alias].x, y: at[t.alias].y, w: w(t.alias), h: sizeOf(t.alias) }))
  noOverlap(rects)
  // customer is on the right of sales, which is 400 wide; region hangs from customer, further right; the loose table beyond all
  assert.ok(at.customer.x >= at.sales.x + 400, 'after the facts')
  assert.ok(at.region.x >= at.customer.x + 500, 'after the card that is 500 wide')
  assert.ok(at.products.x >= at.region.x + C.NODE_W, 'loose tables further out')
  // drawn where the person put them; the card not placed finds a place that touches no other
  const drawn = C.positionsFor(m, sizeOf)
  assert.deepEqual(drawn.customer, { x: 900, y: 0 })
  noOverlap(D.canvasTables(m).map((t) => ({ alias: t.alias, x: drawn[t.alias].x, y: drawn[t.alias].y, w: w(t.alias), h: sizeOf(t.alias) })))
  // the arcs end at the middle of a card as wide as it is
  const e = C.joinEdges(m, { sales: { x: 0, y: 0 }, customer: { x: 100, y: 0 }, region: { x: 900, y: 0 } }, () => ['id'])
  assert.equal(e[0].sourceHandle.startsWith('r'), true)
})

test('a dimension that joins from another table is replaced only when the person says so', () => {
  let m = star()
  m = D.addTable(m, { alias: 'products', datasource_id: 5, from: 'sales', on: [['product_id', 'id']] })
  m = D.addTable(m, { alias: 'price_list', datasource_id: 6, from: 'sales', on: [['product_id', 'product_id']] })
  const from = { table: 'price_list', column: 'product_id' }
  const to = { table: 'products', column: 'id' }
  const ask = C.connectColumns(m, from, to)
  assert.deepEqual([ask.ok, ask.reason, ask.from], [false, 'replace', 'sales'])
  const done = C.connectColumns(m, from, to, { replace: true })
  assert.ok(done.ok)
  assert.equal(done.did, 'replaced')
  assert.deepEqual(D.tablesOf(done.model).find((t) => t.alias === 'products').join, { from: 'price_list', on: [['product_id', 'id']] })
  // a dimension with no key yet has nothing to lose: no question
  const bare = D.addTable(star(), { alias: 'products', datasource_id: 5, from: 'sales', on: [] })
  assert.ok(C.connectColumns(bare, { table: 'customer', column: 'id' }, { table: 'products', column: 'id' }).ok)
})

test('the targets a column may be linked to leave out the facts, itself and the circles, the same names first', () => {
  let m = star()
  m = D.addTable(m, { alias: 'products', datasource_id: 5, from: 'sales', on: [] })
  const aliases = (list) => [...new Set(list.map((t) => t.table))]
  const t = C.joinTargets(m, { table: 'customer', column: 'id' }, columnsOf)
  // region hangs from customer: it is a valid target (it would join from customer); sales is the facts
  assert.deepEqual(aliases(t).sort(), ['products', 'region'])
  assert.ok(t[0].same && t[0].column === 'id')
  const r = C.joinTargets(m, { table: 'region', column: 'code' }, columnsOf)
  assert.deepEqual(aliases(r), ['products'])
})

test('a join is turned round when the dimension can take the other one\'s place', () => {
  // sales -> customer -> region; turning customer -> region round makes region the one that joins from sales
  const m = star()
  const back = C.reverseJoin(m, 'region', (a) => ({ ...COLS, region: ['code', 'id', 'region_code'] })[a])
  assert.ok(back)
  const by = (alias) => D.tablesOf(back).find((t) => t.alias === alias).join
  assert.deepEqual(by('customer'), { from: 'region', on: [['code', 'region_code']] })
  assert.deepEqual(by('region'), { from: 'sales', on: [['customer_id', 'id']] })
  assert.deepEqual(D.branchOf(back, 'region'), ['region', 'customer'])
  // the facts are not a table that can be turned round, and the dimension needs the key's columns
  assert.equal(C.reverseJoin(m, 'customer', columnsOf), null)
  assert.equal(C.reverseJoin(m, 'region', columnsOf), null)
  assert.equal(C.reverseJoin(m, 'sales', columnsOf), null)
})

test('the tables are laid out with the facts in the middle, branches turn about, and nothing overlaps', () => {
  let m = star()
  m = D.addTable(m, { alias: 'products', datasource_id: 5, from: 'sales', on: [['product_id', 'id']] })
  m = D.addTable(m, { alias: 'price_list', datasource_id: 6, from: 'products', on: [['id', 'product_id']] })
  m = D.addTable(m, { alias: 'calendar', datasource_id: 7, from: 'sales', on: [['order_date', 'day']] })
  const at = C.autoLayout(m, sizeOf)
  assert.deepEqual(Object.keys(at).sort(), D.allTables(m).map((t) => t.alias).sort())
  noOverlap(rectsOf(m, at))
  assert.equal(at.sales.x, 0)
  // the first branch goes right, the second left, the third right; deeper ones go further out on their side
  assert.ok(at.customer.x > 0 && at.products.x < 0 && at.calendar.x > 0)
  assert.ok(at.region.x > at.customer.x && at.price_list.x < at.products.x)
  // the same model gives the same places
  assert.deepEqual(C.autoLayout(m, sizeOf), at)
  // many tables in a column stack, still apart
  let wide = D.setFacts(D.emptyModel(), 1, 'sales')
  for (let i = 0; i < 9; i++) wide = D.addTable(wide, { alias: `d${i}`, datasource_id: 10 + i, from: 'sales', on: [] })
  noOverlap(rectsOf(wide, C.autoLayout(wide, () => C.nodeHeight(30))))
})

test('a table with no place goes near the one it joins from, never over another card', () => {
  let m = star()
  m = D.setPosition(m, 'sales', { x: 0, y: 0 })
  m = D.setPosition(m, 'customer', { x: 400, y: 0 })
  m = D.addTable(m, { alias: 'products', datasource_id: 5, from: 'sales', on: [] })
  const at = C.positionsFor(m, sizeOf)
  assert.deepEqual(at.sales, { x: 0, y: 0 })
  assert.deepEqual(at.customer, { x: 400, y: 0 })
  noOverlap(rectsOf(m, at))
  // with no place saved at all, the automatic layout is used as it is
  assert.deepEqual(C.positionsFor(star(), sizeOf), C.autoLayout(star(), sizeOf))
})

test('the places follow a rename and go with a removed branch, and the model never keeps a place for a table that is gone', () => {
  let m = star()
  m = D.setPosition(m, 'sales', { x: 0.4, y: -10.6 })
  m = D.setPosition(m, 'customer', { x: 400, y: 20 })
  m = D.setPosition(m, 'region', { x: 800, y: 40 })
  assert.deepEqual(D.positionsOf(m).sales, { x: 0, y: -11 })
  const renamed = D.renameAlias(m, 'customer', 'client')
  assert.deepEqual(Object.keys(D.positionsOf(renamed)).sort(), ['client', 'region', 'sales'])
  assert.deepEqual(D.positionsOf(renamed).client, { x: 400, y: 20 })
  const cut = D.removeTable(m, 'customer')
  assert.deepEqual(Object.keys(D.positionsOf(cut.model)), ['sales'])
  // the last place gone, the diagram goes too
  assert.equal('diagram' in D.removeTable(D.setPosition(D.removeTable(star(), 'customer').model, 'sales', { x: 0, y: 0 }), 'sales').model, false)
  // a stale place is left out of what is saved; a place is kept inside what the gateway accepts
  const stale = { ...m, diagram: { positions: { ...D.positionsOf(m), ghost: { x: 1, y: 1 } } } }
  assert.deepEqual(Object.keys(D.positionsOf(D.modelForSave(stale))).sort(), ['customer', 'region', 'sales'])
  assert.equal(D.positionsOf(D.setPosition(m, 'sales', { x: 9e9, y: NaN })).sales.x, D.MAX_DIAGRAM_COORD)
  assert.equal(D.positionsOf(D.setPosition(m, 'sales', { x: 9e9, y: NaN })).sales.y, 0)
  assert.equal('diagram' in D.modelForSave({ ...star(), diagram: { positions: {} } }), false)
  // a layout is no question: the model without it is what the answer depends on
  assert.ok(D.sameModel(D.withoutDiagram(m), star()))
  // arranged again, the old places are replaced
  assert.deepEqual(Object.keys(D.positionsOf(D.setPositions(m, { sales: { x: 1, y: 2 } }))), ['sales'])
})

test('a column becomes a measure with the formula the aggregate makes, and an attribute is told from a column', () => {
  const m = C.addColumnMeasure(star(), 'COUNTDISTINCT', 'sales', 'customer_id', 'Customers')
  assert.deepEqual(D.measuresOf(m).at(-1), { name: 'Customers', expression: 'COUNTDISTINCT([sales.customer_id])' })
  assert.deepEqual(C.QUICK_AGGREGATES, ['SUM', 'AVG', 'MIN', 'MAX', 'COUNT', 'COUNTDISTINCT'])
  // COUNT counts the values that are not empty
  assert.equal(C.quickFormula('COUNT', 'sales', 'customer_id'), 'COUNT([sales.customer_id])')
  assert.deepEqual(D.measuresOf(C.addColumnMeasure(star(), 'COUNT', 'sales', 'customer_id', 'Lines')).at(-1), { name: 'Lines', expression: 'COUNT([sales.customer_id])' })
  assert.deepEqual(C.attributesOfColumn(star(), 'customer', 'name'), ['Cliente'])
  assert.deepEqual(C.attributesOfColumn(star(), 'customer', 'id'), [])
})

test('the arcs: one for each pair of keys, on the side of the cards that face each other', () => {
  let m = star()
  m = D.setJoin(m, 'customer', { on: [['customer_id', 'id'], ['order_date', 'name']] })
  const at = { sales: { x: 0, y: 0 }, customer: { x: 400, y: 0 }, region: { x: -400, y: 0 } }
  const e = C.joinEdges(m, at, (a) => ({ ...COLS, customer: ['id', 'name', 'region_code'] })[a])
  assert.deepEqual(e.map((x) => x.id), ['customer:0', 'customer:1', 'region:0'])
  assert.deepEqual([e[0].source, e[0].sourceHandle, e[0].target, e[0].targetHandle], ['sales', 'r:customer_id', 'customer', 'l:id'])
  // region is left of customer, its source: the arc leaves by the left side and arrives by the right one
  assert.deepEqual([e[2].source, e[2].sourceHandle, e[2].targetHandle], ['customer', 'l:region_code', 'r:code'])
  // a column that is not there, or no pair at all, ends at the card's own handle
  const odd = D.setJoin(D.addTable(D.setFacts(D.emptyModel(), 1, 'a'), { alias: 'b', datasource_id: 2, from: 'a', on: [] }), 'b', {})
  const bare = C.joinEdges(odd, { a: { x: 0, y: 0 }, b: { x: 500, y: 0 } }, () => ['x'])
  assert.deepEqual([bare[0].sourceHandle, bare[0].targetHandle], ['r', 'l'])
  const gone = C.joinEdges(D.setJoin(odd, 'b', { on: [['nope', 'x']] }), { a: { x: 0, y: 0 }, b: { x: 500, y: 0 } }, () => ['x'])
  assert.deepEqual([gone[0].sourceHandle, gone[0].targetHandle], ['r', 'l:x'])
  assert.equal(C.edgeTable('customer:1'), 'customer')
  assert.deepEqual(C.parseHandle('r:customer_id'), { side: 'r', column: 'customer_id' })
  assert.deepEqual(C.parseHandle('l:a:b'), { side: 'l', column: 'a:b' })
  assert.deepEqual(C.parseHandle('l'), { side: 'l', column: null })
  assert.equal(C.parseHandle('x'), null)
  assert.equal(C.handleId('r', 'a b'), 'r:a b')
})

test('a handle id is safe in the selector Vue Flow finds it with, and gives back the column as it was', () => {
  for (const col of ['customer_id', 'a b', 'a:b', 'say "hi"', 'C:\\path', '50%', '%22', 'two\nlines', 'tab\there', 'città']) {
    const id = C.handleId('r', col)
    // between double quotes in a CSS selector: no quote, no backslash, no control character
    assert.ok(!/["\\\u0000-\u001f\u007f]/.test(id), `${JSON.stringify(col)} gives ${JSON.stringify(id)}`)
    assert.deepEqual(C.parseHandle(id), { side: 'r', column: col })
  }
  assert.equal(C.handleId('l', 'say "hi"'), 'l:say %22hi%22')
  // two columns never share an id
  assert.notEqual(C.handleId('r', '%22'), C.handleId('r', '"'))
})

// ── the client ──
test('the client asks and checks on the routes of the gateway, with the body as it is', async () => {
  const calls = []
  globalThis.useApiClient = () => ({ apiFetch: async (path, opts) => { calls.push([path, opts]); return {} } })
  const api = M.useSemanticModels()
  const ctl = new AbortController()
  await api.query(7, { measures: ['Ricavi'], attributes: [], version: 'draft' }, ctl.signal)
  await api.check(7, { version: 'draft', keys: true })
  assert.equal(calls[0][0], '/semantic-models/7/query')
  assert.equal(calls[0][1].method, 'POST')
  assert.equal(calls[0][1].body.version, 'draft')
  assert.equal(calls[0][1].signal, ctl.signal)
  assert.equal(calls[1][0], '/semantic-models/7/check')
  assert.deepEqual(calls[1][1].body, { version: 'draft', keys: true })
})

// ── the page ──
test('the designer asks the draft of a model that can be edited unless told otherwise, and the published version else', () => {
  const page = read('../pages/semantic-models/[id].vue')
  assert.match(page, /editable\.value && !\(askPublished\.value && canAskPublished\.value\) \? 'draft' : 'published'/)
  assert.match(page, /base_hash: baseHash\.value/)
  assert.match(page, /api\.check\(id, \{ version: 'draft', keys: true \}\)/)
  assert.match(page, /import \{ useI18n \} from 'vue-i18n'/)
})

test('every language has the words of the designer', () => {
  const keys = Object.keys(langs.en.semanticDesigner)
  assert.ok(keys.length > 100)
  for (const [lang, cat] of Object.entries(langs)) {
    for (const k of keys) {
      assert.equal(typeof cat.semanticDesigner?.[k], 'string', `${lang}: semanticDesigner.${k}`)
      assert.notEqual(cat.semanticDesigner[k].trim(), '', `${lang}: semanticDesigner.${k}`)
    }
  }
  // the keys the components build from a value
  for (const l of D.DATE_LEVELS) assert.ok(langs.en.semanticDesigner[`level_${l}`], l)
  for (const o of ['in', 'not_in', 'between', 'is_null', 'not_null']) assert.ok(langs.en.semanticDesigner[`op_${o}`], o)
  for (const k of ['one', 'list', 'date']) assert.ok(langs.en.semanticDesigner[`valueHint_${k}`], k)
  for (const r of ['missing', 'same', 'facts', 'cycle', 'duplicate', 'loose', 'full']) assert.ok(langs.en.semanticDesigner[`connect_${r}`], r)
  for (const a of C.QUICK_AGGREGATES) assert.ok(langs.en.semanticDesigner[`agg_${a}`], a)
  assert.notEqual(langs.en.semanticDesigner.ask, langs.it.semanticDesigner.ask)
})

test('the page draws the diagram, keeps a moved card out of the question and asks before it removes a table', () => {
  const page = read('../pages/semantic-models/[id].vue')
  assert.match(page, /<SmCanvas /)
  assert.match(page, /@layout="onLayout"/)
  // a layout change is a change to save, but the answer does not lack it
  assert.match(page, /withoutDiagram\(modelForSave\(model\.value\)\)/)
  assert.match(page, /confirmAction\(message, 'remove'\)/)
  assert.match(page, /pollOn = false/)
  const canvas = read('../components/semantic/SmCanvas.vue')
  assert.match(canvas, /emit\('layout'/)
  assert.match(canvas, /confirmAction\(t\('semanticDesigner\.replaceJoin'/)
  // one save at a time; the selection and the question follow a draft read again; a rename is told apart
  assert.match(page, /while \(saving\)/)
  assert.match(page, /selection\.value = selectionIn\(model\.value, selection\.value\)/)
  assert.match(page, /renameOf\(model\.value, next, selection\.value, sel\)/)
  // the columns of a datasource are watched once, however many times it is dropped
  assert.match(page, /if \(watching\.has\(dsId\)\) return/)
  // Enter on a column's button is the button's, not Vue Flow's
  assert.match(read('../components/semantic/SmCanvasNode.vue'), /class="acts nodrag nokey"/)
  // an attribute can be found again from its table, and removed after asking
  const inspector = read('../components/semantic/SmInspector.vue')
  assert.match(inspector, /emit\('select', \{ kind: 'attribute', key: a\.name \}\)/)
  assert.match(inspector, /semanticDesigner\.removeAttributeConfirm'[\s\S]*confirmAction\(ask, 'remove'\)/)
  // no control inside another: the remove and add buttons sit beside the items
  for (const f of ['SmModelParts', 'SmFields']) {
    const src = read(`../components/semantic/${f}.vue`)
    for (const item of src.split('role="button"').slice(1)) assert.ok(!item.split('</div>')[0].includes('<button'), `${f}: a button inside an item`)
  }
})

test('the designer\'s words give no example of a domain, and no join is said to be guessed', () => {
  const words = /\b(sales|orders|events|customers?|products?|warehouse|stock|balance|headcount|price list|vendite|ordini|giacenza|saldo|organico|magazzino|listino|prodotti|Verkäufe|Bestellungen|Bestand|Lager|Preisliste|ventes|commandes|entrepôt|tarif|ventas|pedidos|existencia|almacén)\b/i
  for (const [lang, cat] of Object.entries(langs)) {
    for (const [k, v] of Object.entries(cat.semanticDesigner)) {
      assert.doesNotMatch(v, words, `${lang}: semanticDesigner.${k}`)
      assert.doesNotMatch(v, /\[sales\.|\be\.g\.|\bp\. ej|\bz\. B\.|\bp\. ex|(^|\s)es\. [A-Z]/, `${lang}: semanticDesigner.${k} has an example`)
    }
    assert.equal('joinGuessed' in cat.semanticDesigner, false)
    for (const k of ['looseNote', 'looseWarning', 'looseRemove', 'looseInfo', 'connect_loose', 'agg_COUNT', 'unjoinConfirm', 'unjoinConfirmMore']) assert.ok(cat.semanticDesigner[k], `${lang}: ${k}`)
  }
  // the warning has its two forms, the count in both
  for (const cat of Object.values(langs)) assert.equal(cat.semanticDesigner.looseWarning.split(' | ').length, 2)
})

test('the page and the canvas draw what is loose and widen cards; nothing is guessed', () => {
  const page = read('../pages/semantic-models/[id].vue')
  const canvas = read('../components/semantic/SmCanvas.vue')
  const node = read('../components/semantic/SmCanvasNode.vue')
  assert.doesNotMatch(page + canvas + read('../components/semantic/SmInspector.vue'), /guess/i)
  // an alert next to Verify and Publish when tables are loose; it blocks nothing
  assert.match(page, /looseCount/)
  assert.match(page, /semanticDesigner\.looseWarning/)
  assert.doesNotMatch(page, /:disabled="[^"]*looseCount/)
  // a loose card is dashed, says how to join it, and has its own X
  assert.match(node, /loose: v\.loose/)
  assert.match(node, /semanticDesigner\.looseNote/)
  assert.match(node, /canvas\.removeLoose/)
  // the card is widened by its side edges, between the limits, and what it writes is the width
  assert.match(node, /NodeResizer/)
  assert.match(node, /MIN_CARD_W/)
  assert.match(canvas, /setWidth\(next, alias, width\)/)
  assert.match(canvas, /widthOf\(props\.model, x\.alias\)/)
  // the row of a column: the name gives way (an ellipsis), the type, the mark and the buttons keep their size
  assert.match(node, /\.nm \{[^}]*flex: 1 1 0[^}]*min-width: 0[^}]*text-overflow: ellipsis/)
  assert.match(node, /\.ty \{ flex: none;/)
  assert.doesNotMatch(node, /\.acts \{[^}]*position: absolute/)
  // removing a join leaves the table loose
  assert.match(canvas, /emit\('remove-table', props\.selection\.key, true\)/)
  assert.match(page, /removeTable\(model\.value, alias, \{ toLoose \}\)/)
})

test('a date comes with its hierarchy, year › month › day, and goes with it', () => {
  const m = D.addAttribute(D.setFacts(D.emptyModel(), 1, 'f'), { table: 'f', column: 'order_date', name: 'Day', dates: true })
  assert.deepEqual(D.hierarchiesOf(m), [{ name: 'Day', levels: ['Day.year', 'Day.month', 'Day.day'] }])
  assert.equal(D.hasDateHierarchy(m, 'Day'), true)
  // not twice, whatever it is named
  const renamed = D.patchHierarchy(m, 0, { name: "Calendar" })
  assert.equal(D.withDateHierarchy(renamed, 'Day'), renamed)
  // a date no more: its levels go, and the hierarchy with them
  const off = D.patchAttribute(m, 'Day', { dates: false })
  assert.deepEqual(D.hierarchiesOf(off), [])
  // a date again: the hierarchy comes back; a name taken by another hierarchy gets another
  const on = D.patchAttribute(D.addHierarchy(off, 'Day', ['Day']), 'Day', { dates: true })
  assert.deepEqual(D.hierarchiesOf(on).map((h) => h.levels), [['Day'], ['Day.year', 'Day.month', 'Day.day']])
  assert.notEqual(D.hierarchiesOf(on)[1].name, 'Day')
  // a column that is not a date: nothing
  assert.deepEqual(D.hierarchiesOf(D.addAttribute(D.emptyModel(), { table: 'f', column: 'name' })), [])
  // a model with as many hierarchies as it may: nothing more
  let full = D.setFacts(D.emptyModel(), 1, 'f')
  for (let i = 0; i < D.MAX_HIERARCHIES; i++) full = D.addHierarchy(full, `h${i}`, ['x'])
  assert.equal(D.hierarchiesOf(D.addAttribute(full, { table: 'f', column: 'd', dates: true })).length, D.MAX_HIERARCHIES)
})

test('a hierarchy renamed keeps the drill down it', () => {
  const m = D.addAttribute(D.setFacts(D.emptyModel(), 1, 'f'), { table: 'f', column: 'order_date', name: 'Day', dates: true })
  const q = D.placeHierarchy(D.emptyQuestion(), m, 'Day')
  const next = D.patchHierarchy(m, 0, { name: 'Calendar' })
  const r = D.hierarchyRenameOf(m, next)
  assert.deepEqual(r, { from: 'Day', to: 'Calendar' })
  const q2 = D.pruneQuestion(D.renameHierarchyInQuestion(q, r.from, r.to), next)
  assert.equal(q2.drills[0].hierarchy, 'Calendar')
  assert.equal(D.hierarchyRenameOf(m, m), null)
})

test('a measure that works in the order of the answer follows the sort, by its own formula or through the measures it names', async () => {
  const { followsSort } = await import('~/composables/semanticDesign.ts')
  const model = { measures: [
    { name: 'Sales', expression: 'SUM([sales.amount])' }, { name: 'Running', expression: 'RUNNING([Sales])' },
    { name: 'Change', expression: '[Sales] - previous([Sales])' }, { name: 'Over change', expression: '[Change] / 2' },
    { name: 'Loop a', expression: '[Loop b] + SUM([sales.amount])' }, { name: 'Loop b', expression: '[Loop a]' },
    { name: 'Last year', expression: 'PREVIOUSYEAR([Sales])' }, { name: 'So far', expression: 'YTD([Sales])' },
  ] }
  assert.equal(followsSort(model, 'Sales'), false)
  assert.equal(followsSort(model, 'Running'), true)
  assert.equal(followsSort(model, 'Change'), true)
  assert.equal(followsSort(model, 'Over change'), true)
  assert.equal(followsSort(model, 'Loop a'), false)
  assert.equal(followsSort(model, 'Last year'), false) // a branch, not a window: the answer can be sorted by it
  assert.equal(followsSort(model, 'So far'), false) // a branch with its window inside: its value is finished, it can be sorted by
})

// ── sort_by: an attribute ordered by another of its table ────────────────────
const withMonthName = () => {
  let m = star()
  m = D.addAttribute(m, { table: 'sales', column: 'region', name: 'Nome mese' })
  m = D.addAttribute(m, { table: 'sales', column: 'channel', name: 'Canale' })
  return D.patchAttribute(m, 'Nome mese', { sort_by: 'Data ordine.month' })
}

test('an attribute may be ordered by another of its own table or a date level, and by none of another table', () => {
  const m = withMonthName()
  const choices = D.sortByChoices(m, 'Canale')
  assert.ok(choices.includes('Data ordine') && choices.includes('Data ordine.month') && choices.includes('Nome mese') === false) // a key of its own is no key for another
  assert.ok(!choices.includes('Canale') && !choices.includes('Cliente') && !choices.includes('Regione')) // not itself, not another table's
  // «Nome mese» is ordered by a level of «Data ordine»: «Data ordine» cannot take one (it would make a chain)
  assert.deepEqual(D.sortByChoices(m, 'Data ordine'), [])
  // the key an attribute has stays in the list even when it is no longer a good one
  assert.ok(D.sortByChoices(m, 'Nome mese').includes('Data ordine.month'))
})

test('the key goes from the JSON when it is cleared, and a patch keeps the rest of the attribute', () => {
  const m = withMonthName()
  assert.equal(D.attributesOf(m).find((a) => a.name === 'Nome mese').sort_by, 'Data ordine.month')
  const cleared = D.patchAttribute(m, 'Nome mese', { sort_by: '' })
  assert.equal('sort_by' in D.attributesOf(cleared).find((a) => a.name === 'Nome mese'), false)
  assert.equal(D.attributesOf(cleared).find((a) => a.name === 'Nome mese').column, 'region')
})

test('renaming an attribute renames it in the sort_by of the others, as a key and as a level of a date', () => {
  const m = withMonthName()
  const date = D.renameItem(m, 'Data ordine', 'Ordine')
  assert.equal(D.attributesOf(date).find((a) => a.name === 'Nome mese').sort_by, 'Ordine.month')
  let two = D.patchAttribute(m, 'Canale', { sort_by: 'Data ordine' })
  two = D.renameItem(two, 'Data ordine', 'Ordine')
  assert.equal(D.attributesOf(two).find((a) => a.name === 'Canale').sort_by, 'Ordine')
  // an attribute that only starts with the name is left alone
  const near = D.renameItem(D.patchAttribute(m, 'Canale', { sort_by: 'Nome mese' }), 'Nome', 'X')
  assert.equal(D.attributesOf(near).find((a) => a.name === 'Canale').sort_by, 'Nome mese')
})

test('removing the key leaves the reference: the check refuses the model, the designer does not decide', () => {
  const m = withMonthName()
  const gone = D.removeAttribute(m, 'Data ordine')
  assert.equal(D.attributesOf(gone).find((a) => a.name === 'Nome mese').sort_by, 'Data ordine.month')
  assert.ok(D.sortByChoices(gone, 'Nome mese').includes('Data ordine.month'))
})

test('the sort_by of the attribute is in the five languages', () => {
  for (const [lang, t] of Object.entries(langs)) {
    for (const k of ['attributeSortBy', 'attributeSortByHelp', 'attributeSortByNone']) {
      assert.ok(typeof t.semanticDesigner[k] === 'string' && t.semanticDesigner[k].length > 0, `${lang} ${k}`)
    }
  }
  assert.match(read('../components/semantic/SmInspector.vue'), /data-sort-by/)
})

test('an attribute beyond a many-to-many join is offered no sort_by, and one that has it keeps it to be cleared', () => {
  let m = star()
  m = D.addTable(m, { alias: 'tag', datasource_id: 14, from: 'sales', on: [['id', 'sale']] })
  m = { ...m, tables: D.tablesOf(m).map((t) => (t.alias === 'tag' ? { ...t, join: { ...t.join, many: true } } : t)) }
  m = D.addAttribute(m, { table: 'tag', column: 'label', name: 'Etichetta' })
  m = D.addAttribute(m, { table: 'tag', column: 'pos', name: 'Posizione' })
  assert.deepEqual(D.sortByChoices(m, 'Etichetta'), [])
  const set = D.patchAttribute(m, 'Etichetta', { sort_by: 'Posizione' })
  assert.deepEqual(D.sortByChoices(set, 'Etichetta'), ['Posizione'])
})

test('a loose table is as tall as its note makes it', () => {
  assert.ok(C.nodeHeight(4, true) >= C.nodeHeight(4) + 40)
  const canvas = read('../components/semantic/SmCanvas.vue')
  assert.match(canvas, /nodeHeight\(shownColumns\(alias\)\.length, isLoose\(props\.model, alias\)\)/)
})

test('saving over somebody else\'s draft sends what is on screen even with nothing changed, and a name only when it was typed', () => {
  const page = read('../pages/semantic-models/[id].vue')
  assert.match(page, /if \(!dirty\.value && !over\) return true/)
  // a click hands its event over: called with nothing, «over» stays off
  assert.match(page, /data-save @click="save\(\)"/)
  assert.match(page, /async function overwrite\(\)[\s\S]{0,160}await save\(true\)/)
  assert.match(page, /\.\.\.\(name\.value\.trim\(\) !== readText\.name \? \{ name:/)
  assert.match(page, /\.\.\.\(description\.value !== readText\.description \? \{ description:/)
})

test('a question asked of the published version is made from that version, not from the draft on screen', () => {
  const page = read('../pages/semantic-models/[id].vue')
  assert.match(page, /<SmFields :model="askedModel"/)
  assert.match(page, /<SmQuestion [^>]*:model="askedModel"/)
  assert.match(page, /askAsOffered\(askedSaved\.value, editable\.value\)/)
  assert.match(page, /if \(version\.value === 'draft' && modelDirty\.value\) return/)
  assert.match(page, /const saved = askedSaved\.value/)
  // «Show chain» can always be taken back, also when it is what the question is refused for
  assert.match(read('../components/semantic/SmQuestion.vue'), /canExplain && \(answer \|\| showChain\)/)
})
