// The additional ClickHouse servers without a browser: an id's kind, the menus that offer them, the form that starts
// from the default server.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const { CLICKHOUSE_SERVER_NAME, engineFamily, engineUseHit, serverSetting } = await import('../composables/useClickhouseServers.ts')
const { engineChoices } = await import('../composables/semanticDesign.ts')
const { searchHitTarget } = await import('../composables/useSearch.ts')

test('an additional server is a ClickHouse, everything else is itself', () => {
  for (const id of ['clickhouse:nightly', 'clickhouse:a1', 'clickhouse:night-2']) assert.equal(engineFamily(id), 'clickhouse')
  for (const id of ['', 'duckdb', 'clickhouse', 'clickhouse:', 'clickhouse:a', 'clickhouse:Night', 'clickhouse:a_b', 'clickhouse:ab:cd', 'duckdb:nightly']) {
    assert.equal(engineFamily(id), id)
  }
})

test('the name is checked as the gateway and the engine check it', () => {
  const go = readFileSync(new URL('../../gateway-go/internal/enginepolicy/family.go', import.meta.url), 'utf8')
  const py = readFileSync(new URL('../../backend/app/core/engine_names.py', import.meta.url), 'utf8')
  const shape = CLICKHOUSE_SERVER_NAME.source.replace(/^\^|\$$/g, '')
  assert.ok(go.includes(shape), 'the gateway has another shape')
  assert.ok(py.includes(shape), 'the engine has another shape')
})

const words = { byDefault: 'default', unavailable: (l) => `${l} (off)` }

test('a model can be asked on a server that is there and allowed', () => {
  const catalog = [
    { id: 'polars', label: 'Polars', available: true },
    { id: 'clickhouse', label: 'ClickHouse', available: true },
    { id: 'clickhouse:nightly', label: 'Nightly loads', available: true },
    { id: 'clickhouse:old', label: 'Old', available: false, disabled_by_admin: true },
  ]
  assert.deepEqual(engineChoices(catalog, null, words).map((c) => c.value), [null, 'clickhouse', 'clickhouse:nightly'])
})

test('a field starts from the values given, else from the engine’s own default', () => {
  const port = { field: 'port', unit: 'port', kind: 'int', min: 1, max: 65535, choices: [], optional: false, format: '', connection: true, default: 8123 }
  assert.equal(serverSetting(port, { port: 8443 }).value, 8443)
  assert.equal(serverSetting(port, {}).value, 8123)
  assert.equal(serverSetting(port, {}).key, 'clickhouse_external.port') // the words are the default server's
  const password = { ...port, field: 'password', unit: '', kind: 'secret', min: 0, max: 4096, default: false }
  assert.equal(serverSetting(password, { password: true }).value, true)
  assert.equal(serverSetting(password, {}).maxLength, 4096)
})

test('what uses a server is opened as a search result is', () => {
  const to = (kind) => searchHitTarget(engineUseHit({ kind, id: 7, name: 'x', project_id: 1 }))
  assert.equal(to('flow'), '/editor?flow=7')
  assert.equal(to('data_api'), '/data-api?id=7')
  assert.equal(to('sql_script'), '/sql-script?id=7')
  assert.equal(to('saved_view'), '/viewer?view=7')
})
