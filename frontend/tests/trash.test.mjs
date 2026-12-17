// The trash (docs/specs/trash-map.md): the pure rules of what its list shows. Without a browser.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const T = await import('../composables/useTrash.ts')

const item = (o) => ({ id: 1, kind: 'flow', object_id: 1, name: 'x', project_id: 1, deleted_by: 'a@x.test', deleted_at: '2026-12-01T10:00:00Z',
  purge_at: '2026-12-08T10:00:00Z', kept_rows: 1, kept_bytes: 10, ...o })

test('the days left are counted up, and none are left once the time has passed', () => {
  const now = Date.parse('2026-12-01T10:00:00Z')
  assert.equal(T.daysLeft('2026-12-08T10:00:00Z', now), 7)
  assert.equal(T.daysLeft('2026-12-08T09:59:00Z', now), 7) // a minute less than seven days is still «7 days»
  assert.equal(T.daysLeft('2026-12-02T10:00:01Z', now), 2)
  assert.equal(T.daysLeft('2026-12-01T11:00:00Z', now), 1) // an hour left: «1 day», never «0»
  assert.equal(T.daysLeft('2026-12-01T10:00:00Z', now), 0)
  assert.equal(T.daysLeft('2026-11-30T10:00:00Z', now), 0)
  assert.equal(T.daysLeft('not a date', now), 0)
})

test('folders first, then by name as people read it', () => {
  const got = T.trashOrder([item({ id: 1, name: 'zeta' }), item({ id: 2, name: 'Alpha' }), item({ id: 3, kind: 'folder', name: 'Sales' }),
    item({ id: 4, name: 'alpha' }), item({ id: 5, kind: 'folder', name: 'archive' })]).map((i) => i.id)
  assert.deepEqual(got, [5, 3, 2, 4, 1])
})

test('every kind of the trash is one of Explore\'s', () => {
  const explore = ['folder', 'flow', 'group', 'datasource', 'view', 'script', 'sql', 'bayes', 'notebook', 'report', 'dashboard', 'dataapi', 'connection']
  const kinds = ['flow', 'flow_group', 'datasource', 'connection', 'saved_view', 'saved_script', 'sql_script', 'notebook', 'report', 'dashboard',
    'data_api', 'bayes_model', 'folder']
  const got = kinds.map(T.exploreKind)
  assert.deepEqual([...got].sort(), [...explore].sort())
})

test('a size a person reads', () => {
  assert.equal(T.keptSize(0), '0 B')
  assert.equal(T.keptSize(640), '640 B')
  assert.equal(T.keptSize(12_340), '12.3 kB')
  assert.equal(T.keptSize(153_000_000), '153 MB')
  assert.equal(T.keptSize(3_400_000_000), '3.4 GB')
})

test('the refusals a person meets are told in their language, with the name they carry', () => {
  const cases = [
    ['A saved view named «by region» is there now: restore this one under another name', 'nameTaken', 'by region'],
    ['The folder «2026» it was in is in the trash: restore it first', 'folderInTrash', '2026'],
    ['The connection «mail» it needs is in the trash: restore it first', 'needsInTrash', 'mail'],
    ['It cannot be restored: the folder it was in no longer exists', 'folderGone', ''],
    ['It can no longer be restored: its days in the trash have ended', 'expired', ''],
    ['It cannot be restored: its file has already been deleted from the storage', null, ''],
  ]
  for (const [detail, problem, name] of cases) {
    assert.equal(T.restoreProblem(detail), problem, detail)
    assert.equal(T.namedIn(detail), name, detail)
  }
})

test('with the semantic models\' preview off, a deleted model is not offered either', () => {
  const list = [item({ id: 1, kind: 'flow' }), item({ id: 2, kind: 'semantic_model', name: 'm' }), item({ id: 3, kind: 'folder' })]
  assert.deepEqual(T.trashShown(list, false).map((i) => i.id), [1, 3])
  assert.deepEqual(T.trashShown(list, true).map((i) => i.id), [1, 2, 3])
})
