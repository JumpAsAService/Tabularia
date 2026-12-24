// A $fetch wrapper that sends the session's cookie (with the anti-CSRF header) and
// handles the 401 (→ /login). Used by every authenticated call (data + control plane).
import { LOCALE_COOKIE } from '~/plugins/i18n'
import { changesLists, forgetSeen } from '~/composables/lastSeen'
import { sendForm } from '~/composables/sendForm'
import { nameTaken, waitingDeletes } from '~/composables/deleteRules'

export function useApiClient() {
  const base = useRuntimeConfig().public.apiBase as string
  const language = useCookie<string | null>(LOCALE_COOKIE)

  /**
   * The interface's language (the cookie that keeps it): the gateway writes in it the
   * messages for a person, like the reasons of a refused dbt export. Read at every call: a
   * language change holds from the next request.
   */
  function currentLanguage(): string | null {
    if (import.meta.client) {
      const m = document.cookie.match(/(?:^|;\s*)tabularia-locale=([a-z]{2})/)
      if (m) return m[1]
    }
    return language.value ?? null
  }

  /** `sent`: who sends a file is told how much of it has left (composables/sendForm.ts). */
  async function apiFetch<T>(path: string, opts: Record<string, any> = {}): Promise<T> {
    const headers: Record<string, string> = { ...CSRF_HEADERS, ...(opts.headers || {}) }
    const l = currentLanguage()
    if (l && !headers['Accept-Language']) headers['Accept-Language'] = l
    // what waits to be deleted and holds the name about to be taken goes first (pendingDelete.ts)
    const taken = waitingDeletes.send ? nameTaken(opts.method, path, opts.body) : null
    if (taken !== null) await waitingDeletes.send!(taken)
    try {
      if (opts.sent) return await sendForm<T>(`${base}${path}`, { ...opts, headers })
      return await $fetch<T>(`${base}${path}`, { ...opts, headers, credentials: 'include' })
    } catch (e: any) {
      const code = e?.response?.status ?? e?.statusCode
      // a share link's page (/share/…) has no Tabularia session and never goes to the sign-in
      if (code === 401 && !(import.meta.client && window.location.pathname.startsWith('/share/'))) {
        dropSession()
        if (import.meta.client) navigateTo('/login')
      }
      throw e
    } finally {
      // something may have changed, even when the answer is an error: no page opens on what it was
      if (changesLists(opts.method, path)) forgetSeen()
    }
  }

  return { apiFetch }
}
