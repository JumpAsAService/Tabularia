// Administration → Git: the repository the published flows are committed to. The token is
// written and never read back (docs/specs/flow-git.md).
import type { AdminGitBody, AdminGitCheck, AdminGitState } from '~/composables/adminGitForm'

export function useAdminGit() {
  const { apiFetch } = useApiClient()
  return {
    get: () => apiFetch<AdminGitState>('/admin/git'),
    save: (body: AdminGitBody) => apiFetch<AdminGitState>('/admin/git', { method: 'PUT', body }),
    check: (body: AdminGitBody) => apiFetch<AdminGitCheck>('/admin/git/check', { method: 'POST', body }),
    writeAll: () => apiFetch<AdminGitState>('/admin/git/write-all', { method: 'POST' }),
    retry: () => apiFetch<AdminGitState>('/admin/git/retry', { method: 'POST' }),
  }
}
