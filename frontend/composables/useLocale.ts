// The interface's language, per user. Like theme/engine: a persisted choice (here in a
// COOKIE, so SSR knows it) shared across the whole app.
import { useI18n } from 'vue-i18n'
import { LOCALES, isLocale, loadCatalog, type LocaleCode } from '~/i18n'
import { LOCALE_COOKIE } from '~/plugins/i18n'
import { syncLocale, useAuth } from '~/composables/useAuth'
import { forgetSeen } from '~/composables/lastSeen'

// the last language asked for: a slower one asked before must not take its place
let asked = 0

export function useLocale() {
  const { locale, setLocaleMessage, availableLocales } = useI18n({ useScope: 'global' })
  const cookie = useCookie<LocaleCode>(LOCALE_COOKIE, {
    maxAge: 60 * 60 * 24 * 365,
    sameSite: 'lax',
  })

  const { user } = useAuth()

  async function setLocale(code: LocaleCode) {
    if (!isLocale(code)) return
    const mine = ++asked
    if (!availableLocales.includes(code)) {
      const catalog = await loadCatalog(code)
      if (mine !== asked) return
      setLocaleMessage(code, catalog as any)
    }
    locale.value = code
    forgetSeen() // some answers are worded by the gateway, in the language they were asked in
    cookie.value = code // <html lang> follows `locale` from plugins/i18n.ts
    // the emails the product sends this user follow the language chosen here
    syncLocale(user.value, code)
  }

  /** The picker is about to open: the other languages arrive before the choice. */
  function readLocales() {
    for (const { code } of LOCALES) if (!availableLocales.includes(code)) loadCatalog(code).catch(() => { /* asked again at the choice */ })
  }

  return { locale, setLocale, readLocales, locales: LOCALES }
}
