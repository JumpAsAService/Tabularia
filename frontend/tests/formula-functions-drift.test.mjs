// The list of functions of the formula language in the editor (composables/reportExpressions.ts)
// against the engine's lists, read as text: reports (backend/app/reports/expressions.py) and
// semantic models (backend/app/semantic/sqltext.py). A function added to one side only fails here.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { existsSync, readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

register('./alias-hooks.mjs', import.meta.url)
const { FUNCTIONS, functionsFor, checkExpression, contextCalls } = await import('~/composables/reportExpressions.ts')
const { default: en } = await import('../i18n/locales/en.gen.ts')
const { default: it } = await import('../i18n/locales/it.gen.ts')
const { default: de } = await import('../i18n/locales/de.gen.ts')
const { default: es } = await import('../i18n/locales/es.gen.ts')
const { default: fr } = await import('../i18n/locales/fr.gen.ts')

const exprPy = fileURLToPath(new URL('../../backend/app/reports/expressions.py', import.meta.url))
const sqlPy = fileURLToPath(new URL('../../backend/app/semantic/sqltext.py', import.meta.url))
const have = existsSync(exprPy) && existsSync(sqlPy)
const skip = have ? false : 'the backend sources are not in this checkout'

/** The text of a Python statement that starts at `head` and closes its bracket. */
function block(src, head) {
  const at = src.indexOf(head)
  assert.ok(at >= 0, `${head} not found`)
  const open = src.slice(at).search(/[{(]/) + at
  let depth = 0
  for (let i = open; i < src.length; i++) {
    if ('{(['.includes(src[i])) depth++
    else if ('})]'.includes(src[i]) && --depth === 0) return src.slice(open + 1, i)
  }
  throw new Error(`${head} not closed`)
}
const strings = (text) => [...text.matchAll(/"([A-Z]+)"/g)].map((m) => m[1])
const set = (names) => [...new Set(names)].sort()
const read = (f) => readFileSync(f, 'utf8')
const mode = (m) => set(functionsFor(m).map((f) => f.name))

function arity(src) {
  const body = block(src, 'ARITY: dict')
  const aggs = strings(block(src, 'AGGREGATES = frozenset'))
  const out = new Map(aggs.map((a) => [a, [1, 2]]))
  for (const m of body.matchAll(/"([A-Z]+)": \((\d+), (\d+|None)\)/g)) out.set(m[1], [Number(m[2]), m[3] === 'None' ? null : Number(m[3])])
  return out
}

test('the reports\' functions are the engine\'s ARITY, with the same arities', { skip }, () => {
  const py = arity(read(exprPy))
  assert.deepEqual(mode('report'), set([...py.keys()]))
  for (const f of functionsFor('report')) {
    assert.deepEqual([f.min, f.max], py.get(f.name), `${f.name}: arity`)
  }
})

test('the models\' functions are the model\'s scalar, aggregate and context functions', { skip }, () => {
  const src = read(sqlPy)
  const names = [...strings(block(src, 'SCALAR_FUNCTIONS = frozenset')), ...strings(block(src, 'AGGREGATE_FUNCTIONS = frozenset')),
    ...strings(block(src, 'CONTEXT_FUNCTIONS: dict'))]
  assert.deepEqual(mode('model'), set(names))
})

test('what a model refuses is what the list marks as only of reports, and the model-only names are the reports\' MODEL_ONLY', { skip }, () => {
  const refused = set(strings(block(read(sqlPy), 'REFUSED = {')).filter((n, i, all) => all.indexOf(n) === i))
  // the sentences of REFUSED are lower case: only the names (keys, upper case) are read
  const only = (s) => set(FUNCTIONS.filter((f) => f.scope === s).map((f) => f.name))
  assert.deepEqual(only('report'), refused)
  assert.deepEqual(only('model'), set(strings(block(read(exprPy), 'MODEL_ONLY = frozenset'))))
})

test('the context functions of a model have the arity of CONTEXT_FUNCTIONS (the reports\' PERCENT has its own)', { skip }, () => {
  const body = block(read(sqlPy), 'CONTEXT_FUNCTIONS: dict')
  for (const m of body.matchAll(/"([A-Z]+)": \((\d+), (\d+|None)\)/g)) {
    const f = FUNCTIONS.find((x) => x.name === m[1])
    assert.ok(f, m[1])
    // a function of both places has its own arguments in a model (`model.max`): that is what CONTEXT_FUNCTIONS says
    const max = f.scope === 'both' ? (f.model ? f.model.max : f.max) : f.max
    assert.deepEqual([f.min, max], [Number(m[2]), m[3] === 'None' ? null : Number(m[3])], m[1])
  }
})

test('every function has its words in the five languages, and the three of both places a note for models', () => {
  const key = (tree, path) => path.split('.').reduce((n, p) => (n && typeof n === 'object' ? n[p] : undefined), tree)
  for (const [lang, tree] of Object.entries({ en, it, de, es, fr })) {
    for (const f of FUNCTIONS) assert.ok(key(tree, `reportDesigner.fn.${f.name}`), `${lang}: reportDesigner.fn.${f.name}`)
    for (const f of ['PERCENT', 'RUNNING', 'PREVIOUS']) assert.ok(key(tree, `reportDesigner.fnModel.${f}`), `${lang}: fnModel.${f}`)
    for (const k of ['modelOnly', 'reportOnly']) assert.ok(key(tree, `reportDesigner.expr.${k}`), `${lang}: ${k}`)
    for (const k of ['looksOutside', 'looksOutsideShort', 'looksOutsideHelp', 'looksOutsideOrder', 'looksOutsideAdds', 'looksOutsideDate', 'looksOutsideYtd', 'followsSort', 'followsSortHelp']) assert.ok(key(tree, `semanticDesigner.${k}`), `${lang}: ${k}`)
  }
})

test('the editor refuses a function of the other place, and the report and the model each take their own', () => {
  const ctx = (m) => ({ fields: null, params: [], mode: m })
  assert.equal(checkExpression('TOTAL(SUM([a]))', ctx('report'))?.code, 'modelOnly')
  assert.equal(checkExpression('UNFILTERED(SUM([a]))', ctx('report'))?.code, 'modelOnly')
  assert.equal(checkExpression('PREVIOUSYEAR(SUM([a]))', ctx('report'))?.code, 'modelOnly')
  assert.equal(checkExpression('PREVIOUSYEAR([Sales])', ctx('model')), null)
  assert.equal(checkExpression('PREVIOUSYEAR([Sales], "Order date")', ctx('model')), null)
  assert.equal(checkExpression('PREVIOUSYEAR([Sales], "Order date", "Region")', ctx('model'))?.code, 'arity')
  assert.equal(checkExpression('YTD(SUM([a]))', ctx('report'))?.code, 'modelOnly')
  assert.equal(checkExpression('YTD([Sales])', ctx('model')), null)
  assert.equal(checkExpression('PREVIOUSYEAR(YTD([Sales]))', ctx('model')), null) // the one nesting: the year to date of a year ago
  assert.equal(checkExpression('YTD([Sales], "Order date")', ctx('model')), null)
  assert.equal(checkExpression('YTD([Sales], "Order date", "Region")', ctx('model'))?.code, 'arity')
  assert.equal(checkExpression('TOTAL([Sales])', ctx('model')), null)
  assert.equal(checkExpression('PERCENT([Sales], "Region")', ctx('model')), null)
  assert.equal(checkExpression('PERCENT(SUM([a]))', ctx('report')), null)
  assert.equal(checkExpression('PARAM("x")', ctx('model'))?.code, 'reportOnly')
  assert.equal(checkExpression('FIRST(SUM([a]))', ctx('model'))?.code, 'reportOnly')
  assert.equal(checkExpression('RUNNING([Sales])', ctx('model')), null)
  assert.equal(checkExpression('RUNNING([Sales], "Year", "Region")', ctx('model')), null)
  assert.equal(checkExpression('PREVIOUS([Sales], "Year")', ctx('model')), null)
  assert.equal(checkExpression('PERCENT([Sales], "Year", "Region")', ctx('model')), null)
  // the reports' own arities stay: no names after the measure
  assert.equal(checkExpression('RUNNING(SUM([a]), "x")', ctx('report'))?.code, 'arity')
  assert.equal(checkExpression('RUNNING(SUM([a]))', ctx('report')), null)
  assert.equal(checkExpression('SUM([a])', ctx('model')), null)
  assert.ok(!functionsFor('report').some((f) => f.name === 'TOTAL' || f.name === 'UNFILTERED' || f.name === 'PREVIOUSYEAR' || f.name === 'YTD'))
  assert.ok(functionsFor('model').some((f) => f.name === 'TOTAL'))
})

test('a measure that looks outside its cell is told by the calls it has', () => {
  assert.deepEqual(contextCalls('[Sales] / TOTAL([Sales]) + percent([Sales]) + TOTAL([Cost])'), ['TOTAL', 'PERCENT'])
  assert.deepEqual(contextCalls('SUM([t.a])'), [])
  assert.deepEqual(contextCalls('UNFILTERED([Sales], "Year")'), ['UNFILTERED'])
  assert.deepEqual(contextCalls('[Sales] - PREVIOUS([Sales]) + running([Sales])'), ['PREVIOUS', 'RUNNING'])
  assert.deepEqual(contextCalls('[Sales] / PREVIOUSYEAR([Sales]) - 1'), ['PREVIOUSYEAR'])
  assert.deepEqual(contextCalls('ytd([Sales]) / [Sales]'), ['YTD'])
  assert.deepEqual(contextCalls('PREVIOUSYEAR(YTD([Sales]))'), ['PREVIOUSYEAR', 'YTD'])
})
