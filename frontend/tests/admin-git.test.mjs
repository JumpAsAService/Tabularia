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
  assert.deepEqual(m.adminGitDraftFrom(null), { mode: 'write', enabled: false, url: '', branch: 'main', username: 'git', token: '', folder: 'tabularia' })
  const d = m.adminGitDraftFrom(state({ branch: 'dev', username: '' }))
  assert.equal(d.branch, 'dev')
  assert.equal(d.username, 'git')
  assert.equal(d.token, '')
})

test('the body trims, falls back to defaults and sends the token only when typed', () => {
  const d = { mode: 'write', enabled: true, url: ' https://x/y.git ', branch: ' ', username: '', token: '', folder: ' f ' }
  assert.deepEqual(m.adminGitBody(d), { mode: 'write', enabled: true, url: 'https://x/y.git', branch: 'main', username: 'git', folder: 'f' })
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

test('the mode: write by default, follow when saved, and it makes the form dirty', () => {
  assert.equal(m.adminGitDraftFrom(null).mode, 'write')
  const s = state({ mode: 'follow' })
  const d = m.adminGitDraftFrom(s)
  assert.equal(d.mode, 'follow')
  assert.equal(m.adminGitBody(d).mode, 'follow')
  assert.equal(m.adminGitDirty(d, s), false)
  assert.equal(m.adminGitDirty({ ...d, mode: 'write' }, s), true)
  assert.equal(m.adminGitDirty(m.adminGitDraftFrom(state()), state()), false)
  assert.equal(m.adminGitBody({ ...d, mode: 'bogus' }).mode, 'write')
})

test('following: only when on and in follow mode; it polls while files wait or a round failed', () => {
  assert.equal(m.adminGitFollowing(state({ mode: 'follow' })), true)
  assert.equal(m.adminGitFollowing(state({ mode: 'follow', enabled: false })), false)
  assert.equal(m.adminGitFollowing(state({ mode: 'write' })), false)
  assert.equal(m.adminGitFollowing(null), false)
  assert.equal(m.adminGitPolls(state({ mode: 'follow', files_waiting: 1 })), true)
  assert.equal(m.adminGitPolls(state({ mode: 'follow', waiting: 5 })), true) // following: every visible tick
  assert.equal(m.adminGitPolls(state({ mode: 'follow', last_error: 'x' })), true)
})

test('follow facts: the commit, when it was read, the counts and the error', () => {
  const f = m.adminGitFollowFacts(state({
    mode: 'follow', follow_commit: 'abcdef0123456789', follow_read_at: 'R', follow_checked_at: 'C',
    files_applied: 4, files_waiting: 2, last_error: 'boom', last_error_at: 'E',
  }))
  assert.deepEqual([f.hash, f.readAt, f.checkedAt, f.applied, f.waiting, f.error, f.errorAt], ['abcdef0123', 'R', 'C', 4, 2, 'boom', 'E'])
  const g = m.adminGitFollowFacts(state({ mode: 'follow', follow_read_at: 'R' }))
  assert.equal(g.hash, '')
  assert.equal(g.readAt, null)
  assert.equal(m.adminGitFollowFacts(null).applied, 0)
})

test('the webhook address is absolute whatever the API base looks like', () => {
  assert.equal(m.adminGitWebhookUrl('/api', 'https://t.example.com'), 'https://t.example.com/api/git/webhook')
  assert.equal(m.adminGitWebhookUrl('/api/', 'https://t.example.com'), 'https://t.example.com/api/git/webhook')
  assert.equal(m.adminGitWebhookUrl('https://gw.example.com/v1', 'https://t.example.com'), 'https://gw.example.com/v1/git/webhook')
})

test('files and references: tone, folder label, map body and key', () => {
  assert.deepEqual(m.adminGitFileTone('applied'), { key: 'applied', tone: 'ok' })
  assert.deepEqual(m.adminGitFileTone('error'), { key: 'error', tone: 'bad' })
  assert.deepEqual(m.adminGitFileTone('waiting'), { key: 'waiting', tone: 'wait' })
  assert.deepEqual(m.adminGitFileTone('anything else'), { key: 'waiting', tone: 'wait' })
  assert.equal(m.adminGitFolderLabel(['a', 'b']), 'a / b')
  assert.equal(m.adminGitFolderLabel([]), '—')
  assert.equal(m.adminGitFolderLabel(null), '—')
  const ref = { kind: 'connection', name: 'dw', folder: ['x'] }
  assert.deepEqual(m.adminGitMapBody(ref, 7), { kind: 'connection', name: 'dw', folder: ['x'], target_id: 7 })
  assert.equal(m.adminGitMapBody(ref, null).target_id, null)
  assert.notEqual(m.adminGitRefKey(ref), m.adminGitRefKey({ ...ref, folder: [] }))
})

test('a save that makes the server write every flow is announced: startWrite and moveWrite', () => {
  const d = (o = {}) => ({ mode: 'write', enabled: true, url: 'https://git.example.com/t/f.git', branch: 'main', username: 'git', token: '', folder: 'tabularia', ...o })
  // from off, or from a state with no address: the folder is rewritten
  assert.deepEqual(m.adminGitSaveEffects(d(), state({ enabled: false })), ['startWrite'])
  assert.deepEqual(m.adminGitSaveEffects(d(), state({ enabled: false, url: '' })), ['startWrite'])
  // nothing moved while writing: nothing to say
  assert.deepEqual(m.adminGitSaveEffects(d(), state({ mode: 'write' })), [])
  assert.deepEqual(m.adminGitSaveEffects(d({ username: 'other', token: 'x' }), state()), [])
  // url, branch or folder changed while writing (spaces and empty fields as the body sends them)
  assert.deepEqual(m.adminGitSaveEffects(d({ url: 'https://git.example.com/t/g.git' }), state()), ['moveWrite'])
  assert.deepEqual(m.adminGitSaveEffects(d({ branch: 'dev' }), state()), ['moveWrite'])
  assert.deepEqual(m.adminGitSaveEffects(d({ folder: 'other' }), state()), ['moveWrite'])
  assert.deepEqual(m.adminGitSaveEffects(d({ branch: ' ', url: ' https://git.example.com/t/f.git ' }), state()), [])
  // from follow the server does not write by itself: only the end of following is said
  assert.deepEqual(m.adminGitSaveEffects(d(), state({ mode: 'follow' })), ['leaveFollow'])
  // switching off or following: no write effect
  assert.deepEqual(m.adminGitSaveEffects(d({ enabled: false, branch: 'dev' }), state()), ['stopWrite'])
  assert.deepEqual(m.adminGitSaveEffects(d({ mode: 'follow', branch: 'dev' }), state()), ['enterFollow', 'stopWrite'])
  assert.deepEqual(m.adminGitSaveEffects(d(), null), [])
})

test('Check works without a token when following; writing needs one saved or typed', () => {
  const d = (o = {}) => ({ mode: 'write', enabled: true, url: 'https://x/y.git', branch: 'main', username: 'git', token: '', folder: 'f', ...o })
  assert.equal(m.adminGitCanCheck(d(), state({ token_set: false })), false)
  assert.equal(m.adminGitCanCheck(d(), state({ token_set: true })), true)
  assert.equal(m.adminGitCanCheck(d({ token: 't' }), state({ token_set: false })), true)
  assert.equal(m.adminGitCanCheck(d({ mode: 'follow' }), state({ token_set: false })), true)
  assert.equal(m.adminGitCanCheck(d({ mode: 'follow', url: ' ' }), state()), false)
})

test('a stuck entry is worded by its kind, and each kind has its own question', () => {
  assert.equal(m.adminGitStuckKindKey('write'), 'adminGit.stuckKind.write')
  assert.equal(m.adminGitStuckKindKey('remove'), 'adminGit.stuckKind.remove')
  assert.equal(m.adminGitStuckKindKey('all'), 'adminGit.stuckKind.all')
  assert.equal(m.adminGitStuckKindKey('weird'), null)
  assert.equal(m.adminGitSkipKey('write'), 'adminGit.confirmSkip')
  assert.equal(m.adminGitSkipKey('remove'), 'adminGit.confirmSkipRemove')
  assert.equal(m.adminGitSkipKey('all'), 'adminGit.confirmSkipAll')
})

// docs/specs/semantic-model-git.md, step 2: the panel says that the repository holds the semantic models too, and counts them
import { readFileSync } from 'node:fs'
const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8')

test('the panel counts the model files and the state carries them', () => {
  const section = read('../components/admin/GitSection.vue')
  assert.match(section, /data-testid="git-model-files"/)
  assert.match(section, /\$t\('adminGit\.modelFilesValue', \{ n: fmt\.count\(state\.models_published \?\? 0\) \}\)/)
  assert.match(section, /state\.models_waiting/)
  assert.match(read('../composables/adminGitForm.ts'), /models_published\?: number/)
})

for (const lang of ['it', 'en', 'fr', 'de', 'es']) {
  test(`the ${lang} texts of the writing mode name the semantic models`, () => {
    const src = read(`../i18n/locales/${lang}.gen.ts`)
    const block = src.slice(src.indexOf('  "adminGit": {'), src.indexOf('\n  },\n', src.indexOf('  "adminGit": {')))
    const word = { en: 'semantic model', it: 'modell[io] semantic', fr: 'modèles? sémantique', de: 'semantische[nm]? Modell', es: 'modelos? semántico' }[lang]
    const re = new RegExp(word, 'i')
    for (const k of ['help', 'lead', 'writeAll', 'contents', 'writeNote', 'confirmWriteAll', 'writeAllQueued', 'modeWrite', 'startWrite', 'moveWrite', 'confirmSkip', 'confirmSkipRemove', 'confirmSkipAll', 'modelFiles']) {
      const line = (block.match(new RegExp(`\\n\\s+"${k}": "([^\\n]*)"`)) ?? [])[1] ?? ''
      assert.match(line, re, `${lang}: ${k}`)
    }
    for (const k of ['modelFilesValue', 'modelFilesWaiting']) assert.match(block, new RegExp(`"${k}": "[^"]*\\{n\\}`), `${lang}: ${k}`)
  })
}
