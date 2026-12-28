// When the password of a connection being edited has to be typed again (composables/connectionSecret.ts).
// The gateway decides (gateway-go/internal/api/connections_secret.go): the cases of the encryption are
// read from its own test, so the form never says «saved» of what the gateway refuses.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const { addressMoved, weakerTls } = await import('../composables/connectionSecret.ts')
const read = (path) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8')

test('a weaker encryption is the same for the form and for the gateway', () => {
  const cases = [...read('../gateway-go/internal/api/connections_secret_test.go')
    .matchAll(/\{"(\w+)", `([^`]*)`, `([^`]*)`, (true|false)\}/g)]
  assert.ok(cases.length > 25, `${cases.length} cases read`)
  for (const [, kind, before, after, weaker] of cases) {
    assert.equal(weakerTls(kind, before, after), weaker === 'true', `${kind} ${before} → ${after}`)
  }
})

test('another host, port or user moves the connection; the rest does not', () => {
  const c = { db_type: 'postgresql', host: 'db.example.com', port: 5432, username: 'reader', extra: '{}' }
  const same = { host: 'db.example.com', port: 5432, username: 'reader' }
  assert.equal(addressMoved(c, same), false)
  assert.equal(addressMoved(c, { ...same, host: ' DB.example.com ' }), false)
  assert.equal(addressMoved(c, { ...same, port: null }), false) // not sent: the stored one stays
  for (const change of [{ host: 'other' }, { port: 5433 }, { username: 'admin' }]) assert.equal(addressMoved(c, { ...same, ...change }), true)
  assert.equal(addressMoved({ ...c, port: null }, same), true)
  // kinds with a rule of their own, or whose secret does not go to the host
  for (const db_type of ['sftp', 'api', 'mlflow', 'kafka', 'gsheets', 'sharepoint']) assert.equal(addressMoved({ ...c, db_type }, { ...same, host: 'x' }), false)
})

test('the kinds are the gateway’s, and the form stops until the password is typed', () => {
  const go = read('../gateway-go/internal/api/connections_secret.go')
  const kinds = [...go.match(/movedKinds = map\[string\]bool\{([^}]*)\}/)[1].matchAll(/"(\w+)"/g)].map((m) => m[1])
  const c = { host: 'a', port: 1, username: 'u' }
  assert.equal(kinds.length, 9)
  for (const db_type of kinds) assert.equal(addressMoved({ ...c, db_type }, { ...c, host: 'b' }), true, db_type)
  const dialog = read('components/ui/ConnectionDialog.vue')
  assert.match(dialog.match(/const incomplete = computed\(([\s\S]*?)\n\)/)[1], /passwordAgain\.value/)
})
