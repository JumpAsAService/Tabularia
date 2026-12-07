// Administration → Git without a browser: the form, the body sent to the gateway and what the status says.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const m = await import('../composables/adminGitForm.ts')

const state = (o = {}) => ({
  enabled: true, url: 'https://git.example.com/t/f.git', branch: 'main', username: 'git', token_set: true,
  folder: 'tabularia', updated_at: null, last_commit: null, last_commit_at: null, last_error: null,
  last_error_at: null, waiting: 0, oldest_waiting_at: null, next_try_at: null, allow_http: false, ...o,
})

test('the form starts from the saved state, with defaults and an empty token', () => {
  assert.deepEqual(m.adminGitDraftFrom(null), { enabled: false, url: '', branch: 'main', username: 'git', token: '', folder: 'tabularia' })
  const d = m.adminGitDraftFrom(state({ branch: 'dev', username: '' }))
  assert.equal(d.branch, 'dev')
  assert.equal(d.username, 'git')
  assert.equal(d.token, '')
})

test('the body trims, falls back to defaults and sends the token only when typed', () => {
  const d = { enabled: true, url: ' https://x/y.git ', branch: ' ', username: '', token: '', folder: ' f ' }
  assert.deepEqual(m.adminGitBody(d), { enabled: true, url: 'https://x/y.git', branch: 'main', username: 'git', folder: 'f' })
  assert.equal(m.adminGitBody({ ...d, token: ' tk ' }).token, 'tk')
  assert.ok(!('token' in m.adminGitBody(d)))
})

test('dirty only when something differs from the saved state', () => {
  const s = state()
  assert.equal(m.adminGitDirty(m.adminGitDraftFrom(s), s), false)
  assert.equal(m.adminGitDirty({ ...m.adminGitDraftFrom(s), folder: 'other' }, s), true)
  assert.equal(m.adminGitDirty({ ...m.adminGitDraftFrom(s), token: 'new' }, s), true)
  assert.equal(m.adminGitDirty(m.adminGitDraftFrom(null), null), false)
})

test('status: hash, polling, retry and https', () => {
  assert.equal(m.adminGitShortHash('0123456789abcdef'), '0123456789')
  assert.equal(m.adminGitShortHash(null), '')
  assert.equal(m.adminGitPolls(state({ waiting: 2 })), true)
  assert.equal(m.adminGitPolls(state()), false)
  assert.equal(m.adminGitPolls(null), false)
  assert.equal(m.adminGitCanRetry(state()), false)
  assert.equal(m.adminGitCanRetry(state({ waiting: 1 })), true)
  assert.equal(m.adminGitCanRetry(state({ last_error: 'boom' })), true)
  assert.equal(m.adminGitCanRetry(state({ enabled: false, last_error: 'boom' })), false)
  assert.equal(m.adminGitNeedsHttps('http://a/b.git', false), true)
  assert.equal(m.adminGitNeedsHttps('http://a/b.git', true), false)
  assert.equal(m.adminGitNeedsHttps('https://a/b.git', false), false)
})

test('facts: the error and the next try show only when there is something to retry', () => {
  const f = m.adminGitFacts(state({ last_commit: 'abcdef0123456789', last_commit_at: '2026-12-07T10:00:00Z', next_try_at: 'T' }))
  assert.equal(f.hash, 'abcdef0123')
  assert.equal(f.commitAt, '2026-12-07T10:00:00Z')
  assert.equal(f.nextTry, null)
  const g = m.adminGitFacts(state({ waiting: 3, oldest_waiting_at: 'W', last_error: 'x', last_error_at: 'E', next_try_at: 'T' }))
  assert.deepEqual([g.waiting, g.waitingSince, g.error, g.errorAt, g.nextTry], [3, 'W', 'x', 'E', 'T'])
  assert.equal(m.adminGitFacts(null).hash, '')
})
