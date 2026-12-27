// The report designer's logic that has no screen: the server's check while one edits
// (composables/reportLiveCheck.ts), the problems of a refused save or preview mapped to
// their item and field (reportDesignModel.ts), and the expressions rewritten when a
// dataset or a parameter is renamed (reportExpressions.ts).
// Run: npm test (Node strips the types of the modules it imports).
import { register } from 'node:module'
import { test } from 'node:test'
import assert from 'node:assert/strict'

import { createLiveCheck } from '../composables/reportLiveCheck.ts'
import { chosenParams, emptyDefinition, newItem as newDesignItem, problemsOf, problemFromText, withSeen, liveShown, stillReported } from '../composables/reportDesignModel.ts'
import { FN, checkExpression, completionAt, groupName, renameEverywhere, renameInExpression, stillWriting } from '../composables/reportExpressions.ts'

register('./alias-hooks.mjs', import.meta.url)
const { createDesignStore } = await import('../composables/reportDesignStore.ts')
const {
  alignFilterOps, chooseTotal, columnFor, dropOptionsOfOtherKinds, dropParamFilters, filterParam, filteredBy, nearestName, newItem, opForParam, paramWritten, plainField,
  setChoiceFilter, sqlFilterLine, tableHeight, tableRows, totalChoices, totalKind, typeOfField, usesOfParam,
} = await import('../composables/reportDesignModel.ts')

// ── a clock and a server we drive by hand ───────────────────────────────────
function fakeClock () {
  let now = 0
  const due = []
  return {
    set: (fn, ms) => { const h = { at: now + ms, fn }; due.push(h); return h },
    clear: (h) => { const i = due.indexOf(h); if (i >= 0) due.splice(i, 1) },
    async tick (ms) {
      now += ms
      for (;;) {
        due.sort((a, b) => a.at - b.at)
        const next = due[0]
        if (!next || next.at > now) break
        due.shift()
        next.fn()
        await flush()
      }
      await flush()
    },
  }
}
const flush = () => new Promise((resolve) => setImmediate(resolve))

/** A gateway: each call waits until it is answered by the test. */
function fakeServer () {
  const calls = []
  return {
    calls,
    call: (definition, signal) => new Promise((resolve, reject) => {
      const c = { definition, signal, resolve, reject }
      signal.addEventListener('abort', () => { c.aborted = true; reject(Object.assign(new Error('aborted'), { name: 'AbortError' })) })
      calls.push(c)
    }),
  }
}

function harness ({ delay = 600, timeout = 8000 } = {}) {
  const clock = fakeClock()
  const server = fakeServer()
  const state = { text: 'v1', problems: null, clears: 0 }
  const live = createLiveCheck({
    call: server.call,
    current: () => state.text,
    onProblems: (list, text) => { state.problems = { list, text } },
    onClear: () => { state.clears++ },
    delay,
    timeout,
    timers: clock,
  })
  const edit = (text) => { state.text = text; live.schedule(text, () => ({ body: text })) }
  return { clock, server, state, live, edit }
}

test('live check: after the pause the definition is sent once, and its problems come back', async () => {
  const { clock, server, state, edit } = harness()
  edit('v1')
  await clock.tick(300)
  edit('v2')
  await clock.tick(300)
  assert.equal(server.calls.length, 0, 'still typing: nothing sent')
  await clock.tick(300)
  assert.equal(server.calls.length, 1)
  assert.deepEqual(server.calls[0].definition, { body: 'v2' })
  const p = { item: 't1', field: 'value', pos: 3, length: 2, message: 'a text added to a number' }
  server.calls[0].resolve({ problems: [p] })
  await flush()
  assert.deepEqual(state.problems, { list: [p], text: 'v2' })
})

test('live check: a gateway without the route (404) is not asked again, and nothing is shown', async () => {
  const { clock, server, state, live, edit } = harness()
  edit('v1')
  await clock.tick(600)
  server.calls[0].reject(Object.assign(new Error('Not Found'), { statusCode: 404 }))
  await flush()
  assert.equal(live.available, false)
  assert.equal(state.problems, null)
  assert.equal(state.clears, 1, 'what the server said before no longer holds')
  edit('v2')
  await clock.tick(5000)
  assert.equal(server.calls.length, 1, 'no second call')
})

test('live check: 405 counts as a missing route; a 500 or a network error does not', async () => {
  const a = harness()
  a.edit('v1')
  await a.clock.tick(600)
  a.server.calls[0].reject({ response: { status: 405 } })
  await flush()
  assert.equal(a.live.available, false)

  const b = harness()
  b.edit('v1')
  await b.clock.tick(600)
  b.server.calls[0].reject(Object.assign(new Error('Internal'), { statusCode: 500 }))
  await flush()
  b.edit('v2')
  await b.clock.tick(600)
  b.server.calls[1].reject(new TypeError('Failed to fetch'))
  await flush()
  assert.equal(b.live.available, true)
  assert.equal(b.state.problems, null)
  b.edit('v3')
  await b.clock.tick(600)
  assert.equal(b.server.calls.length, 3, 'asked again at the next pause')
})

test('live check: a slow server is given up after the timeout, silently', async () => {
  const { clock, server, state, live, edit } = harness({ timeout: 8000 })
  edit('v1')
  await clock.tick(600)
  await clock.tick(8000)
  assert.equal(server.calls[0].aborted, true)
  assert.equal(state.problems, null)
  assert.equal(live.available, true)
  // the answer arriving late anyway is ignored
  server.calls[0].resolve({ problems: [{ item: 'x', field: 'value', message: 'late' }] })
  await flush()
  assert.equal(state.problems, null)
})

test('live check: an answer for a text that has changed since is dropped, and the newer pause cancels the call', async () => {
  const { clock, server, state, edit } = harness()
  edit('v1')
  await clock.tick(600)
  edit('v2') // typing goes on while v1 is being checked
  server.calls[0].resolve({ problems: [{ item: 't1', field: 'value', message: 'about v1' }] })
  await flush()
  assert.equal(state.problems, null, 'v1’s problems are not shown on v2')
  await clock.tick(600)
  assert.equal(server.calls.length, 2)
  edit('v3')
  await clock.tick(600)
  assert.equal(server.calls[1].aborted, true, 'the v2 call is cancelled by the v3 one')
  server.calls[2].resolve({ problems: [] })
  await flush()
  assert.deepEqual(state.problems, { list: [], text: 'v3' })
})

test('live check: the same text is not sent twice', async () => {
  const { clock, server, edit } = harness()
  edit('v1')
  await clock.tick(600)
  server.calls[0].resolve({ problems: [] })
  await flush()
  edit('v1')
  await clock.tick(600)
  assert.equal(server.calls.length, 1)
})

// ── problems mapped to their place ──────────────────────────────────────────
function sample () {
  const d = emptyDefinition()
  d.datasets = [{ name: 'orders', source: { kind: 'sql', sql: 'SELECT 1', connection_id: null, engine: null }, fields: [], calculated: [{ name: 'M', expr: '[a] - [b]' }] }]
  d.parameters = [{ name: 'region', type: 'text' }]
  d.sections.body.items = [
    { id: 'title', type: 'text', x: 0, y: 0, w: 60, h: 7, value: '="x" + 1' },
    { id: 'tb', type: 'table', x: 0, y: 10, w: 186, h: 20, dataset: 'orders', columns: [{ header: 'A', value: '[a]' }] },
  ]
  return d
}

test('problems: the live check’s list (`problems`) maps as the save’s `errors` do', () => {
  const d = sample()
  const list = problemsOf(d, { problems: [
    { item: 'title', field: 'value', pos: 1, length: 3, message: 'a text added to a number' },
    { item: null, field: 'sections.body.items[1].columns[0].value', pos: 0, length: 3, message: 'no field' },
    { item: null, field: 'datasets[orders].calculated[0]', pos: 0, length: 3, message: 'calc' },
    { item: null, field: 'parameters[0].default', pos: null, length: 0, message: 'param' },
  ] })
  assert.equal(list.length, 4)
  assert.deepEqual([list[0].item, list[0].path, list[0].pos, list[0].length], ['title', 'value', 1, 3])
  assert.deepEqual([list[1].item, list[1].path], ['tb', 'columns[0].value'])
  assert.deepEqual([list[2].dataset, list[2].path], ['orders', 'calculated[0]'])
  assert.deepEqual([list[3].parameter, list[3].path], ['region', 'default'])
})

test('problems: a refused preview (422 {message, problems}) gives every problem, not only the first', () => {
  const d = sample()
  const list = problemsOf(d, { message: 'The report has 2 problems', problems: [
    { item: 'title', field: 'value', pos: 1, length: 3, message: 'one' },
    { item: 'tb', field: 'columns[0].value', pos: 0, length: 3, message: 'two' },
  ] })
  assert.deepEqual(list.map((p) => p.message), ['one', 'two'])
  assert.equal(list[1].item, 'tb')
  // the gateway's own problem, without a list: the detail itself
  const one = problemsOf(d, { message: 'Too many datasets', where: 'datasets', item: null, errors: [] })
  assert.deepEqual(one.map((p) => [p.message, p.path]), [['Too many datasets', 'datasets']])
})

test('problems: the engine’s text of a refused render is still understood (older gateways)', () => {
  const p = problemFromText("the report's definition: item «k1», value: there is no field [x] (at character 5)")
  assert.deepEqual([p.item, p.path, p.pos, p.message], ['k1', 'value', 4, 'there is no field [x]'])
  assert.equal(problemFromText('The dataset «orders» has 12,000 rows'), null)
})

test('live problems: shown only while their field still holds what was checked, and is not empty', () => {
  const d = sample()
  const [p] = withSeen(d, problemsOf(d, { problems: [{ item: 'title', field: 'value', pos: 1, length: 3, message: 'm' }] }))
  assert.equal(liveShown(d, p), true)
  d.sections.body.items[0].value = '="x" & 1'
  assert.equal(liveShown(d, p), false, 'changed since: hidden at once')
  d.sections.body.items[0].value = '="x" + 1'
  assert.equal(liveShown(d, p), true)
  const [empty] = withSeen(d, problemsOf(d, { problems: [{ item: 'tb', field: 'columns[0].total', message: 'missing' }] }))
  assert.equal(liveShown(d, empty), false, 'an empty field is not judged while one writes')
})

// ── renames followed by the expressions ─────────────────────────────────────
test('rename: a dataset named as an aggregate’s scope follows its new name, nothing else does', () => {
  const r = (e) => renameInExpression(e, { dataset: ['orders', 'sales'] })
  assert.equal(r('SUM([amount], "orders")'), 'SUM([amount], "sales")')
  assert.equal(r('="Total " & FORMAT(sum( [amount] ,  "orders" ), "#,##0")'), '="Total " & FORMAT(sum( [amount] ,  "sales" ), "#,##0")')
  assert.equal(r('COUNT("orders")'), 'COUNT("sales")', 'COUNT takes the dataset alone')
  assert.equal(r('IF([x] = "orders", 1, 0)'), 'IF([x] = "orders", 1, 0)', 'a text compared is not a scope')
  assert.equal(r('CONCAT([a], "orders")'), 'CONCAT([a], "orders")', 'not an aggregate')
  assert.equal(r('SUM([orders])'), 'SUM([orders])', 'a field with the same name')
  assert.equal(r('SUM([a], "other")'), 'SUM([a], "other")')
})

test('rename: the scope of SUMIF, COUNTIF and LOOKUP follows; what only looks like one does not', () => {
  const r = (e) => renameInExpression(e, { dataset: ['orders', 'sales'] })
  assert.equal(r('SUMIF([a] > 0, [b], "orders")'), 'SUMIF([a] > 0, [b], "sales")')
  assert.equal(r('COUNTIF([a] > 0, "orders")'), 'COUNTIF([a] > 0, "sales")')
  assert.equal(r('LOOKUP([a], [b], [c], "orders")'), 'LOOKUP([a], [b], [c], "sales")')
  assert.equal(r('LOOKUP("orders", [b], [c])'), 'LOOKUP("orders", [b], [c])', 'a key is a value')
  assert.equal(r('LOOKUP([a], [b], "orders")'), 'LOOKUP([a], [b], "orders")', 'a result is a value')
  assert.equal(r('SUMIF([a] > 0, "orders")'), 'SUMIF([a] > 0, "orders")', 'the value of SUMIF is no scope')
  assert.equal(r('PERCENT(SUM([a]), "orders")'), 'PERCENT(SUM([a]), "orders")', 'PERCENT names a group')
})

test('functions: the new ones complete with their signature, and take the arguments the engine says', () => {
  for (const [name, sig, min, max] of [['PREVIOUS', 'PREVIOUS(value)', 1, 1], ['LOOKUP', 'LOOKUP(key, key field, result, [dataset])', 3, 4],
    ['SUMIF', 'SUMIF(condition, value, [dataset or group])', 2, 3], ['COUNTIF', 'COUNTIF(condition, [dataset or group])', 1, 2],
    ['PERCENT', 'PERCENT(aggregate, [group])', 1, 2]]) {
    const f = FN.get(name)
    assert.deepEqual([f.sig, f.min, f.max], [sig, min, max], name)
  }
  const ctx = { fields: ['ricavo', 'mese'], params: [] }
  assert.equal(checkExpression('PREVIOUS([ricavo])', ctx), null)
  assert.equal(checkExpression('SUM([ricavo]) / SUM([ricavo], "categoria")', ctx), null)
  assert.equal(checkExpression('PERCENT(SUM([ricavo]), "categoria")', ctx), null)
  assert.equal(checkExpression('SUMIF(YEAR([mese]) = 2025, [ricavo])', ctx), null)
  assert.equal(checkExpression('LOOKUP(DATEADD("y", -1, [mese]), [mese], SUM([ricavo]))', ctx), null)
  assert.equal(checkExpression('PREVIOUS([ricavo], 1)', ctx).code, 'arity')
  assert.equal(checkExpression('LOOKUP([ricavo])', ctx).code, 'arity')
  assert.equal(checkExpression('SUMIF([ricavo])', ctx).code, 'arity')
  assert.equal(checkExpression('SUM([ricavoo])', ctx).code, 'noFieldNear')
})

test('check: fields of rows elsewhere are the server\'s to judge, nested or not; the rest stays ours', () => {
  const ctx = { fields: ['ricavo'], params: [] }
  for (const e of ['SUM([other], "orders")', 'COUNT([other], "orders")', 'SUM(IF([other] > 0, [other]), "orders")',
    'SUMIF(YEAR([other]) = 2025, [other], "orders")', 'COUNTIF([other] > 0, "orders")', 'LOOKUP([ricavo], [sku], [price], "prices")',
    'LOOKUP([ricavo], [sku], [price])', '1 + SUM([other], "orders")']) {
    assert.equal(checkExpression(e, ctx), null, e)
  }
  for (const e of ['SUM([other])', 'SUMIF([other] > 0, [ricavo])', 'COUNTIF([other] > 0)', 'CONCAT([other], "orders")',
    'SUM([other] & "x")', 'IF([other] > 0, "a", "b")']) {
    assert.equal(checkExpression(e, ctx)?.code, 'noField', e)
  }
})

test('completion: inside quotes, a dataset or a group where a call takes one, and nothing elsewhere', () => {
  const at = (e) => completionAt(e, e.length)
  assert.deepEqual(at('SUM([x], "ca'), { kind: 'scope', from: 9, prefix: 'ca', of: 'both' })
  assert.equal(at('COUNT("').kind, 'scope')
  assert.equal(at('SUMIF([a] > 0, [b], "').of, 'both')
  assert.equal(at('COUNTIF([a] > 0, "').of, 'both')
  assert.equal(at('PERCENT(SUM([x]), "').of, 'group')
  assert.equal(at('LOOKUP([a], [b], [c], "').of, 'dataset')
  for (const e of ['SUM("', 'SUMIF([a] > 0, "', 'LOOKUP("', 'LOOKUP([a], [b], "', 'IF([a] = "', 'CONCAT([a], "', 'PERCENT("', 'SUM([x] & "']) {
    assert.equal(at(e).kind, 'none', e)
  }
  assert.equal(at('PARAM("').kind, 'param')
})

test('a group is named by its field, or by the name it is given', () => {
  assert.equal(groupName({ by: '[categoria]' }), 'categoria')
  assert.equal(groupName({ by: ' = [a]]b] ' }), 'a]b')
  assert.equal(groupName({ by: 'YEAR([d])' }), null)
  assert.equal(groupName({ by: 'YEAR([d])', name: ' anno ' }), 'anno')
  assert.equal(groupName({ by: '[a]', name: '  ' }), 'a')
  assert.equal(groupName({ by: '' }), null)
})

test('rename: a parameter follows in PARAM(), however it is written', () => {
  const r = (e) => renameInExpression(e, { param: ['region', 'area'] })
  assert.equal(r('="Sales in " & PARAM("region")'), '="Sales in " & PARAM("area")')
  assert.equal(r('param( "region" ) & PARAM("regions")'), 'param( "area" ) & PARAM("regions")')
  assert.equal(r('IF([r] = "region", 1, 0)'), 'IF([r] = "region", 1, 0)')
  assert.equal(r('PARAM("region'), 'PARAM("region', 'an unclosed text is left alone')
})

test('rename: every expression of the report follows a renamed dataset or parameter', () => {
  const d = sample()
  d.datasets.push({ name: 'kpis', source: { kind: 'sql', sql: 'SELECT 1', connection_id: null, engine: null }, fields: [],
    calculated: [{ name: 'Share', expr: '[v] / SUM([v], "orders")' }] })
  d.parameters.push({ name: 'pick', type: 'text', choices: { dataset: 'orders', value: 'FIRST([code], "orders")', label: '[name]' } })
  d.sections.page_header.items = [{ id: 'h', type: 'text', x: 0, y: 0, w: 60, h: 7, value: '="Total: " & SUM([amount], "orders") & " in " & PARAM("region")' }]
  d.sections.body.items.push({ id: 'k', type: 'kpi', x: 0, y: 40, w: 50, h: 20, dataset: 'kpis', label: 'orders', value: 'COUNT("orders")', compare: null })
  d.sections.body.items[1].columns.push({ header: 'orders', value: '[a]', total: 'SUM([a]) / SUM([a], "orders")' })
  renameEverywhere(d, { dataset: ['orders', 'sales'] })
  renameEverywhere(d, { param: ['region', 'area'] })
  assert.equal(d.sections.page_header.items[0].value, '="Total: " & SUM([amount], "sales") & " in " & PARAM("area")')
  assert.equal(d.datasets[1].calculated[0].expr, '[v] / SUM([v], "sales")')
  assert.equal(d.parameters[1].choices.value, 'FIRST([code], "sales")')
  assert.equal(d.sections.body.items[2].value, 'COUNT("sales")')
  assert.equal(d.sections.body.items[2].label, 'orders', 'a KPI\'s label is text')
  assert.equal(d.sections.body.items[1].columns[1].total, 'SUM([a]) / SUM([a], "sales")')
  assert.equal(d.sections.body.items[1].columns[1].header, 'orders', 'a header is text')
})

test('writing: an expression on its way is not a mistake; a finished one that is wrong is', () => {
  const ctx = { fields: ['ricavo', 'costo'], params: ['since'] }
  const held = (text, caret = text.length) => stillWriting(checkExpression(text, ctx), caret)
  for (const on of ['S', 'SU', 'SUM', 'SUM(', 'SUM([', 'SUM([ric', 'SUM([ricavo]', '[ricavo] +', '[ricavo] > 1 AN', '"Sales', '="Sales" &', '(', 'IF([ricavo] > 1,', 'PARAM("si', '{tod']) {
    assert.ok(checkExpression(on, ctx), `${on} has something to say`)
    assert.equal(held(on), true, on)
  }
  // finished and wrong: said, also while the field has the focus
  for (const wrong of ['SUM([ricavoo])', '[ricavoo]', 'SUMM([ricavo])', 'SUM()', 'PARAM("nope")', '[ricavo] != 1']) {
    assert.ok(checkExpression(wrong, ctx), wrong)
    assert.equal(held(wrong), false, wrong)
  }
  // the name being written is the one under the caret: another one, away from it, is wrong
  assert.equal(held('SU + [ricavo]', 2), true)
  assert.equal(held('SU + [ricavo]', 13), false)
  // inside the brackets of a field being corrected
  assert.equal(held('SUM([ricavoo])', 8), true)
})

test('problems: those of a save go when the server\'s check does not find them any more', () => {
  const p = (item, path) => ({ message: 'x', item, dataset: null, parameter: null, path, pos: null, length: 0 })
  const saved = [p('t', 'columns[0].value'), p('t', 'groups[0].by'), p('k', 'value')]
  assert.deepEqual(stillReported(saved, [p('k', 'value')]).map((x) => x.item), ['k'])
  assert.deepEqual(stillReported(saved, []), [])
})

test('live check: a session that has ended (401) is not asked again at every pause', async () => {
  const { clock, server, live, edit } = harness()
  edit('v1')
  await clock.tick(700)
  server.calls[0].reject({ statusCode: 401 })
  await flush()
  edit('v2')
  await clock.tick(700)
  assert.equal(server.calls.length, 1)
  assert.equal(live.available, false)
})

test('the store: what is put beside a table goes under it, however it gets there', () => {
  const store = createDesignStore()
  const d = store.doc.value
  const table = newItem(d, 'table', { x: 0, y: 0 })
  store.add('body', table)
  const text = newItem(d, 'text', { x: 130, y: 2 })
  store.add('body', text)
  assert.equal(store.settleRow(text), true)
  assert.equal(store.find(text.id).item.y, Math.round((table.h + 2) * 10) / 10)
  // a table dropped beside what is there: under it
  const other = newItem(store.doc.value, 'table', { x: 0, y: store.find(text.id).item.y + 1 })
  store.add('body', other)
  assert.equal(store.settleRow(other), true)
  assert.ok(store.find(other.id).item.y >= store.find(text.id).item.y + 7)
  // a copy too
  store.select(text.id)
  store.copy(text.id)
  store.select(table.id)
  const pasted = store.paste()
  assert.ok(pasted)
  const y = store.find(pasted.item.id).item.y
  assert.equal(store.doc.value.sections.body.items.filter((i) => i.type === 'table' && i.y < y + 7 && i.y + i.h > y).length, 0)
})

test('the store: undo and redo do not change a table\'s height behind the history', async () => {
  const store = createDesignStore()
  const table = newItem(store.doc.value, 'table', { x: 0, y: 0 })
  table.h = 50 // a height saved long ago
  store.reset({ ...store.doc.value, sections: { ...store.doc.value.sections, body: { items: [table] } } })
  store.doc.value.sections.body.items[0].groups.push({ by: '[a]' })
  await flush()
  store.record()
  store.undo()
  await flush()
  assert.equal(store.doc.value.sections.body.items[0].h, 50)
  assert.equal(store.canRedo.value, true)
})

test('the store: a line keeps both its ends on a page made narrower', () => {
  const store = createDesignStore()
  store.doc.value.page.orientation = 'landscape'
  const line = { id: 'l', type: 'line', x: 20, y: 5, w: 250, h: 0 }
  store.add('body', line)
  store.doc.value.page.orientation = 'portrait'
  const hit = store.find('l')
  store.keepInside('body', hit.item)
  assert.deepEqual([hit.item.x, hit.item.w], [20, 166])
  // a line that runs backwards too
  const back = { id: 'b', type: 'line', x: 180, y: 8, w: -200, h: 4 }
  store.add('page_footer', back)
  const b = store.find('b')
  store.keepInside('page_footer', b.item)
  assert.deepEqual([b.item.x, b.item.w, b.item.y, b.item.h], [180, -180, 8, 2])
})

test('the store: the fields read from the data are no step of the undo', async () => {
  const store = createDesignStore()
  store.doc.value.datasets.push({ name: 'd', source: { kind: 'sql', sql: 'SELECT 1', connection_id: null, engine: null }, fields: [] })
  // they arrive: the dataset is one step, with them
  const ds = store.doc.value.datasets[0]
  store.quietly(() => { ds.fields = [{ name: 'a', type: 'string' }] })
  await flush()
  store.doc.value.sections.body.items.push({ id: 'r', type: 'rect', x: 0, y: 0, w: 5, h: 5 })
  store.record()
  store.undo()
  assert.deepEqual(store.doc.value.datasets[0].fields, [{ name: 'a', type: 'string' }], 'the rectangle goes, the fields stay')
  store.undo()
  assert.equal(store.doc.value.datasets.length, 0, 'the next one takes the dataset away')
  store.redo()
  assert.deepEqual(store.doc.value.datasets[0].fields, [{ name: 'a', type: 'string' }], 'and it comes back with its fields')
})

test('the store: an item added and removed at once is two steps: Ctrl+Z brings it back', () => {
  const store = createDesignStore()
  store.doc.value.datasets.push({ name: 'd', source: { kind: 'sql', sql: 'SELECT 1', connection_id: null, engine: null } })
  store.record()
  store.add('body', { id: 'r', type: 'rect', x: 0, y: 0, w: 5, h: 5 })
  store.remove('r')
  store.undo()
  assert.ok(store.find('r'), 'the item, not the dataset before it')
  assert.equal(store.doc.value.datasets.length, 1)
})

// ── no total comes by itself: the person asks for it, the rows drawn are those the PDF prints ──
const amount = { name: 'prezzo', type: 'Float64' }
const kinds = (t) => tableRows(t).map((r) => r.kind)

test('a field dropped on a table has no total, whatever its type', () => {
  for (const type of ['Float64', 'Decimal(18,2)', 'Int64', 'String', 'Date', undefined]) {
    assert.equal(columnFor({ name: 'x', type }).total, undefined, type)
  }
  const c = columnFor(amount)
  assert.deepEqual(c, { header: 'prezzo', value: '[prezzo]', align: 'right', format: '#,##0.00' })
})

test('a new table and a new matrix have no total; a saved one keeps what it has', () => {
  const d = emptyDefinition()
  const table = newItem(d, 'table', { x: 0, y: 0 })
  assert.equal(table.grand_total, false)
  assert.deepEqual(table.columns, [])
  assert.equal(newItem(d, 'matrix', { x: 0, y: 0 }).matrix.total, false)
  const store = createDesignStore()
  const saved = { ...newItem(store.doc.value, 'table', { x: 0, y: 0 }), grand_total: true, columns: [{ value: '[a]', total: 'SUM([a])' }] }
  store.reset({ ...store.doc.value, sections: { ...store.doc.value.sections, body: { items: [saved] } } })
  store.duplicate(saved.id)
  const tables = store.doc.value.sections.body.items
  assert.equal(tables.length, 2)
  assert.deepEqual(tables.map((x) => [x.grand_total, x.columns[0].total]), [[true, 'SUM([a])'], [true, 'SUM([a])']])
})

test('a column\'s total: what it is, what it may be, and asking for it', () => {
  const t = { columns: [{ value: '[prezzo]' }, { value: '[nome]' }, { value: '' }], groups: [], grand_total: false }
  const [price, name, empty] = t.columns
  const fields = [amount, { name: 'nome', type: 'String' }]
  assert.equal(totalKind(price), 'none')
  assert.deepEqual(totalChoices(price, fields), ['none', 'sum', 'avg', 'min', 'max', 'count', 'custom'])
  assert.deepEqual(totalChoices(name, fields), ['none', 'min', 'max', 'count', 'custom'], 'a text has no sum')
  assert.deepEqual(totalChoices(empty, fields), ['none', 'custom'], 'nothing to add up yet')
  assert.deepEqual(totalChoices({ value: '[prezzo] * 2' }, fields), ['none', 'sum', 'avg', 'min', 'max', 'count', 'custom'])
  // the first total of a table with nowhere to print it shows the grand total: the choice is seen
  chooseTotal(t, price, 'sum')
  assert.equal(price.total, 'SUM([prezzo])')
  assert.equal(t.grand_total, true)
  assert.equal(totalKind(price), 'sum')
  // turned off by hand, the next total of the same table does not turn it on again
  t.grand_total = false
  chooseTotal(t, name, 'count')
  assert.equal(name.total, 'COUNT([nome])')
  assert.equal(t.grand_total, false)
  chooseTotal(t, price, 'avg')
  assert.equal(price.total, 'AVG([prezzo])')
  assert.equal(t.grand_total, false)
  chooseTotal(t, price, 'none')
  assert.equal(price.total, null)
  chooseTotal(t, name, 'none')
  // the rows of the groups show it: no grand total asked for
  const grouped = { columns: [{ value: '[prezzo]' }], groups: [{ by: '[a]' }], grand_total: false }
  chooseTotal(grouped, grouped.columns[0], 'max')
  assert.equal(grouped.columns[0].total, 'MAX([prezzo])')
  assert.equal(grouped.grand_total, false)
  // an expression stays as it is, a preset's text is where it starts from
  price.total = 'SUM([prezzo]) / COUNT()'
  assert.equal(totalKind(price), 'custom')
  assert.equal(totalKind({ value: '[costo]', total: 'SUM([prezzo])' }), 'custom', 'the total of another field')
  const open = { value: '[prezzo]', total: 'SUM([prezzo])' }
  chooseTotal({ columns: [open], grand_total: true }, open, 'custom')
  assert.equal(open.total, 'SUM([prezzo])')
})

test('the rows drawn are those the PDF prints: no empty total row', () => {
  const none = [{ value: '[a]' }]
  const some = [{ value: '[a]', total: 'SUM([a])' }]
  const group = { by: '[g]' }
  // no column has a total: neither the group's row nor the grand total print
  assert.deepEqual(kinds({ columns: none, groups: [group], grand_total: true }), ['head', 'group-head', 'detail'])
  assert.deepEqual(kinds({ columns: [{ value: '[a]', total: '  ' }], groups: [group], grand_total: true }), ['head', 'group-head', 'detail'])
  // one has: they do
  assert.deepEqual(kinds({ columns: some, groups: [group], grand_total: true }), ['head', 'group-head', 'detail', 'group-foot', 'total'])
  assert.deepEqual(kinds({ columns: some, groups: [{ ...group, footer: false }] }), ['head', 'group-head', 'detail'])
  // a group with no header row is named by its footer, totals or not
  assert.deepEqual(kinds({ columns: none, groups: [{ ...group, header: false }] }), ['head', 'detail', 'group-foot'])
  // a matrix's rows are its values: its outer groups' rows and its grand total print without the columns' totals
  const matrix = { columns_by: '[y]', value: 'SUM([a])', total: false }
  assert.deepEqual(kinds({ matrix, columns: [{ header: '', value: '' }], groups: [group, { by: '[h]' }], grand_total: true }),
    ['head', 'group-head', 'detail', 'group-foot', 'total'])
  // … with no group it has one row, already the total
  assert.deepEqual(kinds({ matrix, columns: [{ header: '', value: '' }], groups: [], grand_total: true }), ['head', 'detail'])
})

test('the store: a table grows when its first total appears, and shrinks when its last goes', async () => {
  const store = createDesignStore()
  const table = newItem(store.doc.value, 'table', { x: 0, y: 0 })
  store.add('body', table)
  await flush()
  const tb = store.find(table.id).item
  tb.columns.push(columnFor(amount))
  tb.groups.push({ by: '[a]', header: true, footer: true })
  await flush()
  const before = tb.h
  assert.deepEqual(kinds(tb), ['head', 'group-head', 'detail'])
  chooseTotal(tb, tb.columns[0], 'sum')
  await flush()
  assert.deepEqual(kinds(tb), ['head', 'group-head', 'detail', 'group-foot'])
  assert.equal(tb.h, tableHeight(store.doc.value, tb))
  assert.ok(tb.h > before)
  chooseTotal(tb, tb.columns[0], 'none')
  await flush()
  assert.equal(tb.h, before)
})

// ── a parameter and the filters that name it ─────────────────────────────────
function withData (...filters) {
  return {
    ...emptyDefinition(),
    datasets: [
      { name: 'data', source: { kind: 'datasource', datasource_id: 1, filters }, fields: [], calculated: [] },
      { name: 'other', source: { kind: 'view', view_id: 2, filters: [{ column: 'x', op: '=', value: '{regione}' }] }, fields: [], calculated: [] },
      { name: 'q', source: { kind: 'sql', sql: 'SELECT 1 WHERE a = {regione} AND b = {{regione}}', connection_id: null, engine: null }, fields: [], calculated: [] },
      { name: 's', source: { kind: 'sql_script', script_id: 3 }, fields: [], calculated: [] },
    ],
  }
}
const filtersOf = (def, name = 'data') => def.datasets.find((d) => d.name === name).source.filters

test('a filter names a parameter by its braces; a placeholder is a value, and so is a text', () => {
  assert.equal(filterParam('{regione}'), 'regione')
  assert.equal(filterParam(' {regione} '), 'regione')
  for (const v of ['{today}', '{today-30}', 'North', '', 3, null, ['{a}'], 'a{b}']) assert.equal(filterParam(v), null, String(v))
})

test('a plain field is one field and nothing else', () => {
  assert.equal(plainField('[area]'), 'area')
  assert.equal(plainField(' =[my field] '), 'my field')
  assert.equal(plainField('[a]]b]'), 'a]b')
  for (const e of ['', 'UPPER([area])', '[a] & [b]', 'area', '[a]+1']) assert.equal(plainField(e), null, e)
})

test('the list\'s checkbox adds its filter once, and takes it away', () => {
  const def = withData()
  const ask = { param: 'regione', multi: false, dataset: 'data', column: 'area', on: true }
  setChoiceFilter(def, ask)
  assert.deepEqual(filtersOf(def), [{ column: 'area', op: '=', value: '{regione}' }])
  setChoiceFilter(def, ask) // no double
  assert.equal(filtersOf(def).length, 1)
  assert.equal(filteredBy(def, 'data', 'regione'), true)
  setChoiceFilter(def, { ...ask, on: false })
  assert.deepEqual(filtersOf(def), [])
  assert.equal(filteredBy(def, 'data', 'regione'), false)
  // several values: in; another filter and one on another parameter stay
  const two = withData({ column: 'y', op: '>', value: 3 }, { column: 'z', op: '=', value: '{agent}' })
  setChoiceFilter(two, { ...ask, multi: true })
  assert.deepEqual(filtersOf(two).at(-1), { column: 'area', op: 'in', value: '{regione}' })
  setChoiceFilter(two, { ...ask, on: false })
  assert.deepEqual(filtersOf(two).map((f) => f.column), ['y', 'z'])
  // one that the person wrote is not doubled, whatever its field
  const mine = withData({ column: 'zone', op: '<>', value: '{regione}' })
  setChoiceFilter(mine, ask)
  assert.deepEqual(filtersOf(mine).map((f) => f.column), ['zone'])
  // a SQL is not touched, nor a dataset that does not exist
  const before = JSON.stringify(def)
  setChoiceFilter(def, { ...ask, dataset: 'q' })
  setChoiceFilter(def, { ...ask, dataset: 's' })
  setChoiceFilter(def, { ...ask, dataset: 'nope' })
  assert.equal(JSON.stringify(def), before)
})

test('the list moved to another field or dataset takes its filter with it', () => {
  const def = withData({ column: 'area', op: '=', value: '{regione}' })
  setChoiceFilter(def, { param: 'regione', multi: false, dataset: 'data', column: 'zone', on: true, was: { dataset: 'data', column: 'area' } })
  assert.deepEqual(filtersOf(def).map((f) => f.column), ['zone'])
  setChoiceFilter(def, { param: 'regione', multi: false, dataset: 'q', column: 'zone', on: true, was: { dataset: 'data', column: 'zone' } })
  assert.deepEqual(filtersOf(def), [])
})

test('a filter follows its parameter from one value to several and back', () => {
  assert.equal(opForParam(true, '='), 'in')
  assert.equal(opForParam(false, 'in'), '=')
  assert.equal(opForParam(false, '>='), '>=')
  const def = withData({ column: 'a', op: '=', value: '{regione}' }, { column: 'b', op: '=', value: 'North' })
  alignFilterOps(def, 'regione', true)
  assert.deepEqual([filtersOf(def)[0].op, filtersOf(def)[1].op, filtersOf(def, 'other')[0].op], ['in', '=', 'in'])
  alignFilterOps(def, 'regione', false)
  assert.equal(filtersOf(def)[0].op, '=')
})

test('removing a parameter says where it is used and takes its filters with it', () => {
  const def = withData({ column: 'a', op: '=', value: '{regione}' }, { column: 'b', op: '=', value: 'North' })
  assert.deepEqual(usesOfParam(def, 'regione'), { filters: ['data', 'other'], sql: ['q'] })
  assert.deepEqual(usesOfParam(def, 'gion'), { filters: [], sql: [] })
  dropParamFilters(def, 'regione')
  assert.deepEqual(filtersOf(def).map((f) => f.column), ['b'])
  assert.deepEqual(filtersOf(def, 'other'), [])
})

test('what is written in a filter\'s field is understood as a parameter, or corrected', () => {
  const names = ['regione', 'agente']
  for (const t of ['{regione}', 'PARAM("regione")', "PARAM('regione')", ' =param( "regione" ) ']) {
    assert.deepEqual(paramWritten(t, names), { name: 'regione', exists: true, near: null }, t)
  }
  assert.deepEqual(paramWritten('{regiones}', names), { name: 'regiones', exists: false, near: 'regione' })
  assert.deepEqual(paramWritten('PARAM("REGIONE")', names), { name: 'REGIONE', exists: false, near: 'regione' })
  assert.deepEqual(paramWritten('{zzzzzzzzzzzz}', names), { name: 'zzzzzzzzzzzz', exists: false, near: null })
  for (const t of ['North', '{today-30}', '{today}', 'PARAM', '', '12']) assert.equal(paramWritten(t, names), null, t)
  assert.equal(nearestName('x', []), null)
})

test('the line for a SQL: every row with nothing chosen, when that can be', () => {
  assert.equal(sqlFilterLine('area', 'regione', false, false), 'WHERE {regione} IS NULL OR area = {regione}')
  assert.equal(sqlFilterLine('area', 'regione', false, true), 'WHERE area = {regione}')
  assert.equal(sqlFilterLine('"my area"', 'regione', true, false), 'WHERE "my area" IN {regione}')
})

test('a list takes the type of the field it reads', () => {
  assert.deepEqual(['integer', 'float', 'date', 'boolean', 'string', 'datetime', 'other', null].map(typeOfField),
    ['number', 'number', 'date', 'boolean', 'text', 'text', 'text', 'text'])
})

test('what was chosen in the preview goes as a render takes it: a list where a parameter takes several', () => {
  const parameters = [{ name: 'region', multi: true }, { name: 'tags', multi: true }, { name: 'year' }, { name: 'left' }, { name: 'empty' }]
  assert.deepEqual(chosenParams(parameters, { region: 'North, South ,', tags: ['a', ' b '], year: ' 2026 ', empty: '  ' }),
    { region: ['North', 'South'], tags: ['a', 'b'], year: '2026' })
})

test('a new AI comment on paper starts with nothing to read, wide enough, and its author picks what it reads', () => {
  const it = newDesignItem(emptyDefinition(), 'comment', { x: 5, y: 7 })
  assert.equal(it.type, 'comment')
  assert.deepEqual(it.reads, [])
  assert.ok(it.w >= 40, 'the least the engine takes')
})

test('a chart that changes kind loses the options its panel no longer shows', () => {
  // a gauge with its scale, target and bands becomes a heatmap: min and max, hidden for a heatmap, no longer
  // fix its colours; what every kind has (labels, format, legend) stays
  const chart = { kind: 'gauge', options: { min: 0, max: 100, target: 80, bands: [50, 80], labels: true, format: '0%', legend: false } }
  assert.deepEqual(dropOptionsOfOtherKinds(chart, 'heatmap').sort(), ['bands', 'max', 'min', 'target'])
  assert.deepEqual(chart, { kind: 'heatmap', options: { labels: true, format: '0%', legend: false } })
  // gauge ↔ bullet: both show the scale, nothing goes
  const bullet = { kind: 'gauge', options: { min: 0, max: 1, target: 0.8 } }
  assert.deepEqual(dropOptionsOfOtherKinds(bullet, 'bullet'), [])
  assert.deepEqual(bullet.options, { min: 0, max: 1, target: 0.8 })
  // stacked columns become lines (not stackable), sorted bars a funnel (laid out by value)
  const column = { kind: 'column', options: { stacked: true, sort: 'desc', sort_by: 'LAST([date])', top: 5 } }
  assert.deepEqual(dropOptionsOfOtherKinds(column, 'line'), ['stacked'])
  assert.deepEqual(column.options, { sort: 'desc', sort_by: 'LAST([date])', top: 5 })
  assert.deepEqual(dropOptionsOfOtherKinds(column, 'funnel'), ['sort', 'sort_by'])
  assert.deepEqual(column.options, { top: 5 })
  // a chart with no options
  const bare = { kind: 'bar' }
  assert.deepEqual(dropOptionsOfOtherKinds(bare, 'pie'), [])
  assert.equal(bare.kind, 'pie')
})
