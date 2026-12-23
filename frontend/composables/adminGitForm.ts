// Administration → Git (docs/specs/flow-git.md): the pure rules of the section, without Vue so the
// tests load them as they are: the form from the saved state, the body that goes to the gateway,
// and what the status says. The gateway's validation is the real one; this only shapes the form.

export type AdminGitMode = 'write' | 'follow'

export interface AdminGitState {
  enabled: boolean
  // 'write': the published flows go to the branch; 'follow': the branch's files are published here
  mode?: AdminGitMode
  webhook_secret_set?: boolean
  follow_commit?: string | null
  follow_read_at?: string | null
  follow_checked_at?: string | null
  files_applied?: number
  files_waiting?: number
  url: string
  branch: string
  username: string
  token_set: boolean
  folder: string
  updated_at: string | null
  last_commit: string | null
  last_commit_at: string | null
  last_error: string | null
  last_error_at: string | null
  waiting: number
  // the semantic models that have a file in the repository (the published ones), and the commits of a model's file waiting
  models_published?: number
  models_waiting?: number
  oldest_waiting_at: string | null
  next_try_at: string | null
  allow_http: boolean
  // the first entry of the write queue (the one that blocks the others when it keeps failing)
  first_waiting?: AdminGitWaiting | null
}

export interface AdminGitWaiting {
  id: number
  kind: string
  path: string
  message: string
  last_error: string | null
  attempts: number
}

export interface AdminGitDraft {
  mode: AdminGitMode
  enabled: boolean
  url: string
  branch: string
  username: string
  token: string
  folder: string
}

export interface AdminGitBody {
  mode: AdminGitMode
  enabled: boolean
  url: string
  branch: string
  username: string
  folder: string
  token?: string
}

export interface AdminGitCheck {
  ok: boolean
  detail: string
  head?: string
  empty?: boolean
}

export const ADMIN_GIT_DEFAULTS = { branch: 'main', username: 'git', folder: 'tabularia' } as const

/** The form filled from the saved state; the token field always starts empty. */
export function adminGitDraftFrom(s: AdminGitState | null): AdminGitDraft {
  return {
    mode: s?.mode === 'follow' ? 'follow' : 'write',
    enabled: !!s?.enabled,
    url: s?.url ?? '',
    branch: s?.branch || ADMIN_GIT_DEFAULTS.branch,
    username: s?.username || ADMIN_GIT_DEFAULTS.username,
    token: '',
    folder: s?.folder || ADMIN_GIT_DEFAULTS.folder,
  }
}

/** The body of PUT and of the check: text trimmed, empty fields back to the defaults, and the
 *  token only when something was typed (an empty one keeps the saved token). */
export function adminGitBody(d: AdminGitDraft): AdminGitBody {
  const body: AdminGitBody = {
    mode: d.mode === 'follow' ? 'follow' : 'write',
    enabled: d.enabled,
    url: d.url.trim(),
    branch: d.branch.trim() || ADMIN_GIT_DEFAULTS.branch,
    username: d.username.trim() || ADMIN_GIT_DEFAULTS.username,
    folder: d.folder.trim() || ADMIN_GIT_DEFAULTS.folder,
  }
  const token = d.token.trim()
  if (token) body.token = token
  return body
}

/** True when the form differs from what is saved. */
export function adminGitDirty(d: AdminGitDraft, s: AdminGitState | null): boolean {
  if (!s) return false
  const b = adminGitBody(d)
  return b.mode !== (s.mode === 'follow' ? 'follow' : 'write') || b.enabled !== s.enabled || b.url !== s.url || b.branch !== s.branch
    || b.username !== s.username || b.folder !== s.folder || b.token !== undefined
}

/** The first ten characters of a commit's hash. */
export function adminGitShortHash(h: string | null | undefined): string {
  return (h ?? '').slice(0, 10)
}

/** True when the status is worth looking at again at every visible tick: while following (the counters,
 *  the commit and the last check change by themselves), and in «Write» while commits wait. */
export function adminGitPolls(s: AdminGitState | null): boolean {
  if (adminGitFollowing(s)) return true
  return !!s && s.enabled && s.waiting > 0
}

/** The write queue's first entry when it has already failed: the one holding the others back. */
export function adminGitStuck(s: AdminGitState | null): AdminGitWaiting | null {
  if (!s || !s.enabled || s.mode === 'follow') return null
  const w = s.first_waiting
  return w && w.attempts > 0 ? w : null
}

export type AdminGitSaveEffect = 'enterFollow' | 'leaveFollow' | 'stopWrite' | 'startWrite' | 'moveWrite'

/**
 * What saving the form changes in how flows are written or read, to say before it happens: the
 * keys of the consequences (adminGit.confirm.*). «startWrite» and «moveWrite» are the saves after
 * which the server writes every published flow by itself (the branch's folder is made equal to
 * them, so files that do not come from Tabularia go): Git passes to writing from off, or the
 * address, branch or folder change while writing. The server's rule: writeAll = willWrite &&
 * (!wasWrite || moved) && !wasFollow.
 */
export function adminGitSaveEffects(d: AdminGitDraft, s: AdminGitState | null): AdminGitSaveEffect[] {
  if (!s) return []
  const wasFollow = adminGitFollowing(s)
  const wasWrite = s.enabled && !wasFollow
  const willFollow = d.enabled && d.mode === 'follow'
  const willWrite = d.enabled && d.mode !== 'follow'
  const out: AdminGitSaveEffect[] = []
  if (willFollow && !wasFollow) out.push('enterFollow')
  if (wasFollow && !willFollow) out.push('leaveFollow')
  if (wasWrite && !willWrite) out.push('stopWrite')
  if (willWrite && !wasFollow) {
    const b = adminGitBody({ ...d, url: d.url ?? '', branch: d.branch ?? '', folder: d.folder ?? '', username: d.username ?? '', token: '' })
    const moved = b.url !== (s.url ?? '') || b.branch !== (s.branch || ADMIN_GIT_DEFAULTS.branch)
      || b.folder !== (s.folder || ADMIN_GIT_DEFAULTS.folder)
    if (!wasWrite) out.push('startWrite')
    else if (moved) out.push('moveWrite')
  }
  return out
}

/** The «Check» button works with an address and a token (typed or saved); in «Follow» a public repository needs no token. */
export function adminGitCanCheck(d: AdminGitDraft, s: AdminGitState | null): boolean {
  if (!(d.url ?? '').trim()) return false
  return d.mode === 'follow' || !!s?.token_set || !!(d.token ?? '').trim()
}

/** The key of the words for a stuck entry's kind (write / remove / all); null for a kind it does not know. */
export function adminGitStuckKindKey(kind: string): string | null {
  return kind === 'write' || kind === 'remove' || kind === 'all' ? `adminGit.stuckKind.${kind}` : null
}

/** The key of the question before skipping a stuck entry: each kind loses something different. */
export function adminGitSkipKey(kind: string): string {
  return kind === 'remove' ? 'adminGit.confirmSkipRemove' : kind === 'all' ? 'adminGit.confirmSkipAll' : 'adminGit.confirmSkip'
}

/** True when the installation follows a branch (the saved mode, not the draft's). */
export function adminGitFollowing(s: AdminGitState | null): boolean {
  return !!s && s.enabled && s.mode === 'follow'
}

/** «Try again» shows when there is an error or there are commits waiting. */
export function adminGitCanRetry(s: AdminGitState | null): boolean {
  return !!s && s.enabled && (!!s.last_error || s.waiting > 0)
}

/** A repository address that cannot work: http where only https is allowed. */
export function adminGitNeedsHttps(url: string, allowHttp: boolean): boolean {
  return !allowHttp && /^http:\/\//i.test(url.trim())
}

/** What the status shows, as plain facts for the template to word and format. */
export function adminGitFacts(s: AdminGitState | null) {
  return {
    hash: adminGitShortHash(s?.last_commit),
    commitAt: s?.last_commit && s.last_commit_at ? s.last_commit_at : null,
    waiting: s?.waiting ?? 0,
    waitingSince: s && s.waiting > 0 ? s.oldest_waiting_at : null,
    error: s?.last_error || null,
    errorAt: s?.last_error ? s.last_error_at : null,
    nextTry: s?.last_error || (s && s.waiting > 0) ? s.next_try_at : null,
  }
}

// ── «Follow» mode (docs/specs/flow-git-follow.md) ───────────────────────────────

export type AdminGitFileStatus = 'applied' | 'waiting' | 'error'

export interface AdminGitFile {
  path: string
  commit?: string | null // the commit the file was last applied from
  flow_id: number | null
  flow_name: string | null
  state: AdminGitFileStatus
  error: string | null
  applied_at: string | null
  updated_at: string | null
  engines: { asked: string; used: string; production: boolean }[] // not here when it was applied, and what was used
}

export interface AdminGitCandidate { id: number; name: string; folder: string[] }

export interface AdminGitMissing {
  kind: string
  name: string
  folder: string[]
  type?: string
  note?: string
  files: string[]
  candidates: AdminGitCandidate[]
}

export interface AdminGitMapEntry {
  kind: string
  name: string
  folder: string[]
  target_id: number
  target_name: string | null // null: the object was deleted
  target_folder: string[] | string | null
}

export interface AdminGitFollow {
  files: AdminGitFile[]
  missing: AdminGitMissing[]
  map: AdminGitMapEntry[]
}

export interface AdminGitMapBody { kind: string; name: string; folder: string[]; target_id: number | null }

/** The webhook's address as the Git server must call it: apiBase may be relative ('/api'). */
export function adminGitWebhookUrl(apiBase: string, origin: string): string {
  return new URL(`${apiBase.replace(/\/+$/, '')}/git/webhook`, origin).href
}

/** A folder path for display: «a / b», or «—» when the object sits at the top. */
export function adminGitFolderLabel(folder: string[] | string | null | undefined): string {
  const parts = Array.isArray(folder) ? folder : folder ? [folder] : []
  return parts.length ? parts.join(' / ') : '—'
}

/** What a file's state shows: a word (never colour alone) and the tone for the template. */
export function adminGitFileTone(state: string): { key: 'applied' | 'waiting' | 'error'; tone: 'ok' | 'wait' | 'bad' } {
  if (state === 'applied') return { key: 'applied', tone: 'ok' }
  if (state === 'error') return { key: 'error', tone: 'bad' }
  return { key: 'waiting', tone: 'wait' }
}

/** The body of PUT /admin/git/map for a choice made in a reference's picker (null removes the entry). */
export function adminGitMapBody(ref: { kind: string; name: string; folder: string[] }, targetId: number | null): AdminGitMapBody {
  return { kind: ref.kind, name: ref.name, folder: [...ref.folder], target_id: targetId }
}

/** A stable key for a reference (a list's key, the picker's id). */
export function adminGitRefKey(ref: { kind: string; name: string; folder: string[] }): string {
  return JSON.stringify([ref.kind, ref.folder, ref.name])
}

/** What the state shows in «Follow» mode, as plain facts. */
export function adminGitFollowFacts(s: AdminGitState | null) {
  return {
    hash: adminGitShortHash(s?.follow_commit),
    readAt: s?.follow_commit ? s.follow_read_at ?? null : null,
    checkedAt: s?.follow_checked_at ?? null,
    applied: s?.files_applied ?? 0,
    waiting: s?.files_waiting ?? 0,
    error: s?.last_error || null,
    errorAt: s?.last_error ? s.last_error_at : null,
  }
}
