// Administration → Git (docs/specs/flow-git.md): the pure rules of the section, without Vue so the
// tests load them as they are: the form from the saved state, the body that goes to the gateway,
// and what the status says. The gateway's validation is the real one; this only shapes the form.

export interface AdminGitState {
  enabled: boolean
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
  oldest_waiting_at: string | null
  next_try_at: string | null
  allow_http: boolean
}

export interface AdminGitDraft {
  enabled: boolean
  url: string
  branch: string
  username: string
  token: string
  folder: string
}

export interface AdminGitBody {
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
  return b.enabled !== s.enabled || b.url !== s.url || b.branch !== s.branch
    || b.username !== s.username || b.folder !== s.folder || b.token !== undefined
}

/** The first ten characters of a commit's hash. */
export function adminGitShortHash(h: string | null | undefined): string {
  return (h ?? '').slice(0, 10)
}

/** True when the status is worth looking at again soon: commits are waiting. */
export function adminGitPolls(s: AdminGitState | null): boolean {
  return !!s && s.waiting > 0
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
