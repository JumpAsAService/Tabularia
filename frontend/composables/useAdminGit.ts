// Administration → Git: the repository the published flows are committed to. The token is
// written and never read back (docs/specs/flow-git.md).
import type { AdminGitBody, AdminGitCheck, AdminGitFollow, AdminGitMapBody, AdminGitState } from '~/composables/adminGitForm'

export function useAdminGit() {
  const { apiFetch } = useApiClient()
  return {
    get: () => apiFetch<AdminGitState>('/admin/git'),
    save: (body: AdminGitBody) => apiFetch<AdminGitState>('/admin/git', { method: 'PUT', body }),
    check: (body: AdminGitBody) => apiFetch<AdminGitCheck>('/admin/git/check', { method: 'POST', body }),
    writeAll: () => apiFetch<AdminGitState>('/admin/git/write-all', { method: 'POST' }),
    retry: () => apiFetch<AdminGitState>('/admin/git/retry', { method: 'POST' }),
    // drops the write queue's first entry (the one that keeps failing); answers like `get`
    skip: () => apiFetch<AdminGitState>('/admin/git/skip', { method: 'POST' }),
    // «Follow» mode: a round now, a new webhook secret (shown once), the files and the references
    sync: () => apiFetch<AdminGitState>('/admin/git/sync', { method: 'POST' }),
    webhookSecret: () => apiFetch<{ secret: string }>('/admin/git/webhook-secret', { method: 'POST' }),
    follow: () => apiFetch<AdminGitFollow>('/admin/git/follow'),
    map: (body: AdminGitMapBody) => apiFetch<void>('/admin/git/map', { method: 'PUT', body }),
  }
}
