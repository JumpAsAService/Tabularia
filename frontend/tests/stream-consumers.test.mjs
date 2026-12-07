// Stream consumers without a browser (docs/specs/stream-consumers.md, «Piece 6»): the columns a
// sample proposes and the form corrects, what is locked and why, the settings sent back only
// when touched, the pod gone quiet, the lag, and where Explore offers «New → Stream consumer».
// The rules themselves are the gateway's (gateway-go/internal/streams), tested there.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { readFileSync } from 'node:fs'

register('./alias-hooks.mjs', import.meta.url)
const m = await import('../composables/useStreamConsumers.ts')
const L = await import('../composables/exploreList.ts')

const consumer = (over = {}) => ({
  id: 7, name: 'orders', description: 'd', project_id: 3, state: 'draft', topic: 'orders', format: 'json',
  columns: [{ name: 'id', type: 'integer', path: 'id' }, { name: 'city', type: 'text', path: 'customer.city' }],
  settings: { batch_rows: 100000, batch_seconds: 60, start: 'earliest', start_at: null, merge_parts: 12, merge_below_mb: 128 },
  connection: { id: 2, name: 'broker' }, datasource: { id: 9, name: 'orders' }, creator: null,
  created_at: null, updated_at: null, has_read: false, status: null, can_edit: true, can_run: true, on_kubernetes: true,
  ...over,
})

test('a sample proposes its columns as they are, an unknown type being text', () => {
  const got = m.proposedColumns({ columns: [{ name: 'id', type: 'integer', path: 'id' }, { name: 'x', type: 'weird', path: 'a.x' }] })
  assert.deepEqual(got, [{ name: 'id', type: 'integer', path: 'id' }, { name: 'x', type: 'text', path: 'a.x' }])
  assert.deepEqual(m.proposedColumns(null), [])
  assert.deepEqual(m.proposedColumns({ columns: [] }), [])
})

test('columns are added with a free name, removed, moved and cleaned', () => {
  let cols = m.addStreamColumn([])
  assert.deepEqual(cols, [{ name: 'column', type: 'text', path: '' }])
  cols = m.addStreamColumn(cols)
  assert.equal(cols[1].name, 'column_2')
  // case aside: the engines do not tell id from ID
  assert.equal(m.freshColumnName([{ name: 'COLUMN' }]), 'column_2')
  cols = [{ name: 'a', type: 'text', path: '' }, { name: 'b', type: 'text', path: '' }, { name: 'c', type: 'text', path: '' }]
  assert.deepEqual(m.moveStreamColumn(cols, 2, -1).map((c) => c.name), ['a', 'c', 'b'])
  assert.deepEqual(m.moveStreamColumn(cols, 0, 1).map((c) => c.name), ['b', 'a', 'c'])
  assert.equal(m.moveStreamColumn(cols, 0, -1), cols, 'at the edge: as it was')
  assert.equal(m.moveStreamColumn(cols, 2, 1), cols)
  assert.deepEqual(m.removeStreamColumn(cols, 1).map((c) => c.name), ['a', 'c'])
  assert.deepEqual(m.tidyStreamColumns([{ name: ' a ', type: 'text', path: ' x.y ' }]), [{ name: 'a', type: 'text', path: 'x.y' }])
})

test('the columns are checked before the gateway is asked, as it checks them', () => {
  const ok = [{ name: 'id', type: 'integer', path: 'a.b' }]
  assert.equal(m.streamColumnsProblem(ok), null)
  assert.equal(m.streamColumnsProblem([]).key, 'columnsNone')
  assert.equal(m.streamColumnsProblem(Array.from({ length: 501 }, (_, i) => ({ name: `c${i}`, type: 'text', path: '' }))).key, 'columnsTooMany')
  assert.equal(m.streamColumnsProblem([{ name: '  ', type: 'text', path: '' }]).key, 'columnNameLength')
  assert.equal(m.streamColumnsProblem([{ name: 'x'.repeat(129), type: 'text', path: '' }]).key, 'columnNameLength')
  assert.equal(m.streamColumnsProblem([{ name: '_id', type: 'text', path: '' }]).key, 'columnNameUnderscore')
  assert.equal(m.streamColumnsProblem([{ name: 'id', type: 'text', path: '' }, { name: 'ID', type: 'text', path: '' }]).key, 'columnNameTwice')
  assert.equal(m.streamColumnsProblem([{ name: 'id', type: 'blob', path: '' }]).key, 'columnType')
  assert.equal(m.streamColumnsProblem([{ name: 'id', type: 'text', path: 'a..b' }]).key, 'columnPath')
  assert.equal(m.streamColumnsProblem([{ name: 'id', type: 'text', path: Array(11).fill('k').join('.') }]).key, 'columnPath')
  assert.equal(m.streamColumnsProblem([{ name: 'id', type: 'text', path: Array(10).fill('k').join('.') }]), null)
  for (const t of m.STREAM_COLUMN_TYPES) assert.equal(m.streamColumnsProblem([{ name: 'a', type: t, path: '' }]), null, t)
})

test('what is locked, and why: a consumer that is on says to stop it, one that has read says it has', () => {
  assert.equal(m.streamLock(consumer()), '')
  assert.equal(m.streamLock(consumer({ state: 'paused' })), '')
  assert.equal(m.streamLock(consumer({ state: 'active' })), 'active')
  assert.equal(m.streamLock(consumer({ has_read: true, state: 'paused' })), 'read')
  assert.equal(m.streamLock(consumer({ has_read: true, state: 'active' })), 'active', 'on first: stopping it is the next step')
  assert.equal(m.streamLock(null), '')
})

test('an edit sends only what changed, the settings only when touched', () => {
  const c = consumer()
  const d = m.draftOf(c)
  assert.deepEqual(m.patchBody(c, d), {}, 'nothing touched, nothing sent')
  assert.equal(m.draftDirty(c, d), false)
  d.name = ' orders v2 '
  assert.deepEqual(m.patchBody(c, d), { name: 'orders v2' })
  const d2 = m.draftOf(c)
  d2.settings.batch_seconds = 30
  assert.deepEqual(m.patchBody(c, d2), { settings: { batch_rows: 100000, batch_seconds: 30, start: 'earliest', start_at: null, merge_parts: 12, merge_below_mb: 128 } })
  // a number typed as text, a moment left over from «time»: the same settings
  const d3 = m.draftOf(c)
  d3.settings = { batch_rows: '100000', batch_seconds: '60', start: 'earliest', start_at: '2026-01-01T00:00:00Z' }
  assert.deepEqual(m.patchBody(c, d3), {})
  const d4 = m.draftOf(c)
  d4.topic = 'orders2'
  d4.columns = [...d4.columns, { name: 'z', type: 'text', path: '' }]
  d4.connection_id = 5
  assert.deepEqual(Object.keys(m.patchBody(c, d4)).sort(), ['columns', 'connection_id', 'topic'])
})

test('a locked consumer never sends the fields that are locked', () => {
  for (const c of [consumer({ has_read: true }), consumer({ state: 'active' })]) {
    const d = m.draftOf(c)
    d.topic = 'other'
    d.connection_id = 99
    d.format = 'avro'
    d.columns = []
    d.name = 'renamed'
    assert.deepEqual(m.patchBody(c, d), { name: 'renamed' })
    // and they are not asked again
    d.settings.batch_rows = 5
    assert.equal(m.draftProblem(d, m.streamLock(c)), null)
  }
})

test('the settings are held to the gateway\'s bounds', () => {
  const s = m.defaultStreamSettings()
  assert.deepEqual(s, { batch_rows: 100000, batch_seconds: 60, start: 'earliest', start_at: null, merge_parts: 12, merge_below_mb: 128 })
  assert.equal(m.streamSettingsProblem(s), null)
  assert.equal(m.streamSettingsProblem({ ...s, batch_rows: 0 }).key, 'rowsRange')
  assert.equal(m.streamSettingsProblem({ ...s, batch_rows: 1_000_001 }).key, 'rowsRange')
  assert.equal(m.streamSettingsProblem({ ...s, batch_rows: 1_000_000 }), null)
  assert.equal(m.streamSettingsProblem({ ...s, batch_rows: 1.5 }).key, 'rowsRange')
  assert.equal(m.streamSettingsProblem({ ...s, batch_seconds: 4 }).key, 'secondsRange')
  assert.equal(m.streamSettingsProblem({ ...s, batch_seconds: 3601 }).key, 'secondsRange')
  assert.equal(m.streamSettingsProblem({ ...s, batch_seconds: 3600 }), null)
  assert.equal(m.streamSettingsProblem({ ...s, start: 'time' }).key, 'startAtNeeded')
  assert.equal(m.streamSettingsProblem({ ...s, start: 'time', start_at: 'yesterday' }).key, 'startAtNeeded')
  assert.equal(m.streamSettingsProblem({ ...s, start: 'time', start_at: '2026-05-01T10:00:00Z' }), null)
})

test('a new consumer\'s draft is checked in order, and its body carries the datasource\'s name only when given', () => {
  const d = m.emptyDraft()
  assert.equal(m.draftProblem(d).key, 'nameRequired')
  d.name = 'orders'
  assert.equal(m.draftProblem(d).key, 'connectionRequired')
  d.connection_id = 2
  assert.equal(m.draftProblem(d).key, 'topicRequired')
  d.topic = 'bad topic!'
  assert.equal(m.draftProblem(d).key, 'topicInvalid')
  d.topic = 'orders.v1_a-b'
  assert.equal(m.draftProblem(d).key, 'columnsNone')
  d.columns = [{ name: ' id ', type: 'integer', path: '' }]
  assert.equal(m.draftProblem(d), null)
  assert.deepEqual(m.createBody(d), {
    name: 'orders', description: '', connection_id: 2, topic: 'orders.v1_a-b', format: 'json',
    columns: [{ name: 'id', type: 'integer', path: '' }], settings: { batch_rows: 100000, batch_seconds: 60, start: 'earliest', start_at: null, merge_parts: 12, merge_below_mb: 128 },
  })
  d.datasource_name = ' feed '
  assert.equal(m.createBody(d).datasource_name, 'feed')
  assert.equal(m.draftDirty(null, d), true)
})

test('only the Kafka connections are offered', () => {
  const list = [{ id: 1, db_type: 'postgres' }, { id: 2, db_type: 'kafka' }, { id: 3, db_type: 'kafka' }]
  assert.deepEqual(m.kafkaConnections(list).map((c) => c.id), [2, 3])
})

test('a moment goes to a datetime-local field and back', () => {
  const iso = '2026-05-01T10:30:00.000Z'
  const local = m.momentToLocalInput(iso)
  assert.match(local, /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}$/)
  assert.equal(m.localInputToMoment(local), iso)
  assert.equal(m.momentToLocalInput(null), '')
  assert.equal(m.localInputToMoment(''), null)
})

test('the lag is the sum of the partitions\' and is listed in their order', () => {
  assert.equal(m.totalLag({ 0: 5, 1: 12, 10: 3 }), 20)
  assert.equal(m.totalLag({}), 0)
  assert.equal(m.totalLag(null), 0)
  assert.equal(m.totalLag({ 0: 'x', 1: 4 }), 4, 'what is not a number counts nothing')
  assert.deepEqual(m.partitionRows({ 10: 1, 2: 7, 0: 4 }).map((r) => r.partition), [0, 2, 10])
  assert.deepEqual(m.partitionRows(undefined), [])
})

test('a pod is silent when the consumer is on and its last report is over two minutes old', () => {
  const now = Date.parse('2026-12-07T12:00:00Z')
  const at = (s) => new Date(now - s * 1000).toISOString()
  const on = (s) => consumer({ state: 'active', status: { reported_at: s == null ? null : at(s) } })
  assert.equal(m.podSilentSince(on(30), now), null)
  assert.equal(m.podSilentSince(on(120), now), null, 'two minutes exactly: not yet')
  assert.equal(m.podSilentSince(on(121), now), at(121))
  assert.equal(m.podSilentSince(consumer({ state: 'paused', status: { reported_at: at(9999) } }), now), null, 'a consumer that is off is not waited for')
  assert.equal(m.podSilentSince(consumer({ state: 'draft', status: null }), now), null)
  // never heard from: starting, not gone
  assert.equal(m.podSilentSince(on(null), now), null)
  assert.equal(m.awaitingFirstReport(on(null)), true)
  assert.equal(m.awaitingFirstReport(on(10)), false)
  assert.equal(m.awaitingFirstReport(consumer({ state: 'paused' })), false)
  assert.equal(m.podSilentSince(consumer({ state: 'active', status: { reported_at: 'not a date' } }), now), null)
})

test('the page says why a consumer cannot be started', () => {
  assert.equal(m.startBlocker(consumer({ on_kubernetes: false })), 'kubernetes')
  assert.equal(m.startBlocker(consumer({ on_kubernetes: true })), '')
  // already on: nothing to start
  assert.equal(m.startBlocker(consumer({ on_kubernetes: false, state: 'active' })), '')
})

test('the pod\'s report is read with what is missing filled', () => {
  assert.deepEqual(m.reportOf({ status: null }), { doing: '', waiting: '', error: '' })
  assert.deepEqual(m.reportOf({ status: { report: {} } }), { doing: '', waiting: '', error: '' })
  const r = m.reportOf({ status: { report: { doing: 'reading', lag: { 0: 3 }, stopped: { partition: 1, offset: 9, reason: 'x' } } } })
  assert.equal(r.doing, 'reading')
  assert.equal(r.stopped.offset, 9)
})

test('Explore: a stream consumer is renamed and deleted like the rest, but neither copied nor moved nor pinned', () => {
  const ids = (r) => L.rowActions(r).map((a) => a.id)
  assert.deepEqual(ids({ kind: 'stream' }), ['rename', 'delete'])
  assert.equal(L.rowActions({ kind: 'stream' }).at(-1).sep, true)
  assert.deepEqual(ids({ kind: 'dataapi' }), ['favourite', 'rename', 'duplicate', 'move', 'delete'])
  assert.equal(L.objectTarget('stream', 4), '/stream-consumer?id=4')
})

test('Explore: «New» has its entry, its icon and its row; the page and the Runs view are there', () => {
  const browser = readFileSync(new URL('../components/ProjectBrowser.vue', import.meta.url), 'utf8')
  assert.match(browser, /@click="createStreamConsumer"/)
  assert.match(browser, /navigateTo\(`\/stream-consumer\?project=\$\{target\.value\}`\)/)
  assert.match(browser, /stream: RadioReceiver/)
  assert.match(browser, /to: `\/stream-consumer\?id=\$\{x\.id\}`/)
  const runs = readFileSync(new URL('../pages/runs.vue', import.meta.url), 'utf8')
  assert.match(runs, /<StreamEventsView v-if="view === 'streams'"/)
  const lineage = readFileSync(new URL('../pages/lineage.vue', import.meta.url), 'utf8')
  assert.match(lineage, /stream_consumer: \{ label: t\('lineage\.nodeStreamConsumer'\), icon: RadioReceiver/)
  assert.match(lineage, /navigateTo\(`\/stream-consumer\?id=\$\{id\}`\)/)
})

test('the merge settings: defaults, bounds, and 0 read as the default', () => {
  const s = m.defaultStreamSettings()
  assert.equal(s.merge_parts, 12)
  assert.equal(s.merge_below_mb, 128)
  for (const v of [2, 12, 60]) assert.equal(m.streamSettingsProblem({ ...s, merge_parts: v }), null, String(v))
  for (const v of [1, 61, 2.5]) assert.equal(m.streamSettingsProblem({ ...s, merge_parts: v }).key, 'mergePartsRange', String(v))
  for (const v of [1, 128, 1024]) assert.equal(m.streamSettingsProblem({ ...s, merge_below_mb: v }), null, String(v))
  for (const v of [0.5, 1025]) assert.equal(m.streamSettingsProblem({ ...s, merge_below_mb: v }).key, 'mergeBelowRange', String(v))
  // a consumer from before the settings: the form starts from the defaults and sends nothing
  const c = consumer({ settings: { batch_rows: 100000, batch_seconds: 60, start: 'earliest', start_at: null } })
  assert.deepEqual(m.patchBody(c, m.draftOf(c)), {})
  const d = m.draftOf(c)
  d.settings.merge_parts = 4
  assert.deepEqual(m.patchBody(c, d).settings.merge_parts, 4)
  const same = m.draftOf(consumer())
  same.settings.merge_parts = 0
  assert.deepEqual(m.patchBody(consumer(), same), {}, '0 is the default')
})

test('the rejected messages are shown only when some were set aside', () => {
  assert.equal(m.rejectedCount({ status: null }), 0)
  assert.equal(m.rejectedCount({ status: { rejected: 0 } }), 0)
  assert.equal(m.showRejected({ status: {} }), false)
  assert.equal(m.showRejected({ status: { rejected: 3 } }), true)
  assert.equal(m.rejectedCount({ status: { rejected: -2 } }), 0)
  assert.equal(m.rejectsName(' feed ', 'orders'), 'feed – rejected')
  assert.equal(m.rejectsName('', 'orders'), 'orders – rejected')
})
