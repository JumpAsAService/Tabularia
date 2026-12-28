// Going down a hierarchy in the answer of a semantic model and coming back (composables/semanticDrill.ts): which step was
// taken, what a press on an answer already left behind asks, and where the new rows come from.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const D = await import('../composables/semanticDesign.ts')
const S = await import('../composables/semanticDrill.ts')
const read = (p) => readFileSync(new URL(`../${p}`, import.meta.url), 'utf8')

const model = {
  facts: { alias: 'f', datasource_id: 1 }, tables: [],
  attributes: ['Area', 'Town', 'Street', 'Kind', 'Item'].map((name) => ({ name, table: 'f', column: name.toLowerCase() })),
  hierarchies: [{ name: 'Places', levels: ['Area', 'Town', 'Street'] }, { name: 'Things', levels: ['Kind', 'Item'] }],
  measures: [{ name: 'Count', expression: 'COUNT([f.id])' }],
}
const places = D.placeHierarchy({ ...D.emptyQuestion(), values: ['Count'] }, model, 'Places')
const town = D.drillDown(places, model, 'Area', 'North')
const street = D.drillDown(town, model, 'Town', null)

test('a step down says the value opened, a step back the one that was open on the level one comes back to', () => {
  assert.deepEqual(S.drillStep(places, town), { hierarchy: 'Places', way: 1, value: 'North', level: 'Town' })
  assert.deepEqual(S.drillStep(town, street), { hierarchy: 'Places', way: 1, value: null, level: 'Street' })
  assert.deepEqual(S.drillStep(street, town), { hierarchy: 'Places', way: -1, value: null, level: 'Town' })
  assert.deepEqual(S.drillStep(street, places), { hierarchy: 'Places', way: -1, value: 'North', level: 'Area' }, 'two steps at once')
})

test('a hierarchy put in or taken off, a field, a filter are no step', () => {
  assert.equal(S.drillStep(null, places).way, 0)
  assert.equal(S.drillStep(D.emptyQuestion(), places).way, 0)
  assert.equal(S.drillStep(town, D.dropField(town, 'rows', 'Town')).way, 0)
  assert.equal(S.drillStep(town, D.placeField(town, 'columns', 'Kind')).way, 0)
  assert.equal(S.drillStep(town, D.renameHierarchyInQuestion(town, 'Places', 'Map')).way, 0)
  assert.equal(S.drillStep(town, null).way, 0)
})

test('with two hierarchies in the rows the step is of the one that moved', () => {
  const two = D.placeHierarchy(places, model, 'Things')
  assert.deepEqual(S.drillStep(two, D.drillDown(two, model, 'Kind', 'x')), { hierarchy: 'Things', way: 1, value: 'x', level: 'Item' })
  const deep = D.drillDown(D.drillDown(two, model, 'Area', 'North'), model, 'Kind', 'x')
  assert.deepEqual(S.drillStep(deep, D.drillTo(deep, model, 'Places', 0)), { hierarchy: 'Places', way: -1, value: 'North', level: 'Area' })
})

test('a value pressed on an answer already left behind is opened from the level that answer shows', () => {
  assert.deepEqual(S.drillFrom(places, model, places, 'Area', 'North'), town)
  // «North» is still being asked for, and «South» is pressed
  const south = S.drillFrom(town, model, places, 'Area', 'South')
  assert.deepEqual(south, D.drillDown(places, model, 'Area', 'South'))
  assert.equal(S.drillStep(town, south).way, 1, 'asked at once too')
  // the same value again, a level that cannot be opened, a hierarchy gone or on another way: nothing changes
  assert.equal(S.drillFrom(town, model, places, 'Area', 'North'), town)
  assert.equal(S.drillFrom(street, model, street, 'Street', 'x'), street)
  const without = D.dropField(town, 'rows', 'Town')
  assert.equal(S.drillFrom(without, model, places, 'Area', 'North'), without)
  assert.equal(S.drillFrom(south, model, town, 'Town', 'x'), south)
})

test('going down every row leaves from the value pressed, one after another but never late', () => {
  const ys = Array.from({ length: 14 }, (_, i) => 28 + i * 26)
  const out = S.rowsFrom(ys, 132, 1)
  assert.deepEqual(out.map((r, i) => r.y + ys[i]), ys.map(() => 132))
  assert.deepEqual(out.slice(0, 3).map((r) => r.delay), [0, 12, 24])
  assert.equal(Math.max(...out.map((r) => r.delay)), 90)
  assert.ok(out.every((r, i) => !i || r.delay >= out[i - 1].delay))
})

test('the rows that move are the ones in sight, however tall the screen, and no more', () => {
  assert.deepEqual(S.rowsInSight(28, 28, 400, 26), { from: 0, to: 15 })
  assert.deepEqual(S.rowsInSight(28, 28, 900, 26), { from: 0, to: 34 })
  assert.deepEqual(S.rowsInSight(28 - 260, 28, 400, 26), { from: 10, to: 25 }, 'scrolled ten rows down')
  assert.deepEqual(S.rowsInSight(28, 28, 100000, 26), { from: 0, to: 60 })
  assert.deepEqual(S.rowsInSight(28, 28, 20, 0), { from: 0, to: 0 }, 'nothing is seen')
})

test('coming back the rows open a little on both sides of the one that was left, together', () => {
  assert.deepEqual(S.rowsFrom([28, 54, 80, 106, 200], 80, -1), [
    { y: 28, delay: 0 }, { y: 26, delay: 0 }, { y: 0, delay: 0 }, { y: -26, delay: 0 }, { y: -28, delay: 0 }])
})

test('the table is of the question answered, and a step is asked without the pause, unless there are changes to save', () => {
  const panel = read('components/semantic/SmQuestion.vue')
  assert.match(panel, /needsTable = computed\(\(\) => !!props\.answeredFor\?\.drills\.length/)
  assert.doesNotMatch(panel, /canDrillDown\(props\.question/)
  const page = read('pages/semantic-models/[id].vue')
  const watcher = page.slice(page.indexOf('watch(question, '), page.indexOf('{ deep: true }'))
  assert.ok(watcher.indexOf('modelDirty.value) return') < watcher.indexOf('drillStep(was, now).way'))
  assert.equal(page.match(/answer\.value = /g).length, page.match(/answer\.value = [^\n]+\n\s+answeredFor\.value = /g).length, 'the two are always written together')
})

test('a step stopped is asked again by the same press, the second press of a double click opens nothing, a failed one is come back from', () => {
  const panel = read('components/semantic/SmQuestion.vue')
  assert.match(panel, /else if \(props\.stopped && !props\.behind\) emit\('again'\)/)
  // not `askNow`, which saves first: a press on a value saves nothing
  assert.match(read('pages/semantic-models/[id].vue'), /@again="ask\(\)"/)
  assert.match(panel, /answeredBefore = props\.answeredFor \?\? \(props\.error \? props\.question : null\)/)
  const table = read('components/semantic/SmAnswerTable.vue')
  assert.match(table, /function press\([^)]*\) \{\s+(\/\/[^\n]*\s+)?if \(e\.detail > 1\) return/)
  assert.match(table, /onMounted\(\(\) => \{ if \(props\.move\?\.way\) void arrive\(\) \}\)/)
})

test('the designers\' dialog of the reports and dashboards stays still', () => {
  assert.doesNotMatch(read('components/report/designer/RdDatasetDialog.vue'), /lively/)
})
