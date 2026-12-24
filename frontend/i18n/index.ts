// Register of the languages. Each one's catalog (i18n/catalogs) is code of its own, loaded when the
// language is the one in use: the five together are most of what the first page would download.
// Every language has the same keys (tests/i18n.test.mjs), so none falls back on another.
//
// A catalog puts together the files of i18n/locales: the BASE one (nav/settings/login, written by
// hand) and the *.gen.ts one (namespaces per component/page; edited by hand, no generator exists).
// The namespaces are disjoint → shallow merge.
export type LocaleCode = 'en' | 'it' | 'fr' | 'de' | 'es'
type Catalog = typeof import('./catalogs/en')['default']

const LOADERS: Record<LocaleCode, () => Promise<{ default: unknown }>> = {
  en: () => import('./catalogs/en'),
  it: () => import('./catalogs/it'),
  fr: () => import('./catalogs/fr'),
  de: () => import('./catalogs/de'),
  es: () => import('./catalogs/es'),
}
export const loadCatalog = async (code: LocaleCode) => (await LOADERS[code]()).default as Catalog

// labels shown in the picker (in their own language)
export const LOCALES: { code: LocaleCode; label: string }[] = [
  { code: 'en', label: 'English' },
  { code: 'it', label: 'Italiano' },
  { code: 'fr', label: 'Français' },
  { code: 'de', label: 'Deutsch' },
  { code: 'es', label: 'Español' },
]

export const DEFAULT_LOCALE: LocaleCode = 'en'

export function isLocale(v: unknown): v is LocaleCode {
  return LOCALES.some((l) => l.code === v)
}
