// The palette's commands of everywhere (components/ui/CommandPalette.vue): the places of the app, a
// new flow, how it looks, its language and the preferred engine. What belongs to a page or to the
// top bar is declared there (composables/commands.ts).
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Cpu, Languages, Layers, Palette, Plus } from 'lucide-vue-next'
import type { Command } from '~/composables/commands'
import { useGoToSections } from '~/composables/useKeyHelp'
import { SECTION_ICONS } from '~/composables/sectionIcons'

const capital = (s: string) => s[0]!.toUpperCase() + s.slice(1)

export function useAppCommands() {
  const { t } = useI18n()
  const { user } = useAuth()
  const sections = useGoToSections()
  const { theme, setTheme } = useTheme()
  const { finish, setFinish } = useFinish()
  const { locale, setLocale, locales, readLocales } = useLocale()
  const { preferredEngine, setPreferredEngine, engineCatalog, loadCatalog, defaultEngine } = usePreferredEngine()
  const scripting = useScriptingEditor()
  const registries = useRegistriesEditor()
  const models = useModelGroups()

  /** Asked once, when the palette first opens: what the bar knows already where there is one, and what
   *  the settings menu reads when it opens. */
  function load() {
    scripting.load()
    registries.load()
    models.load()
    loadCatalog()
    readLocales()
  }

  const commands = computed<Command[]>(() => {
    const places: Command[] = sections.value.map((s) => ({
      id: s.id, group: 'go', title: t(s.label), icon: SECTION_ICONS[s.id]!, to: s.to, keys: ['g', s.key], idle: true,
    }))
    // an observer only looks
    const watchesOnly = !!user.value?.is_observer && !user.value.is_superuser
    const create: Command[] = watchesOnly ? [] : [
      { id: 'new-flow', group: 'do', title: t('palette.newFlow'), icon: Plus, words: t('palette.wordsNew'), to: `/editor?engine=${defaultEngine()}`, idle: true },
    ]
    const themeName: Record<string, string> = { dark: t('settings.dark'), light: t('settings.light') }
    const themes: Command[] = THEMES.map((x) => ({
      id: `theme-${x.value}`, group: 'look', title: t('palette.theme', { name: themeName[x.value] ?? x.label }), icon: Palette,
      words: `theme ${t('palette.wordsTheme')} ${x.label}`, on: theme.value === x.value,
      // the circle opens over a picture that still has the palette, and what it shows no longer has it
      closes: true, run: (close) => setTheme(x.value, close),
    }))
    const finishes: Command[] = FINISHES.map((f) => ({
      id: `finish-${f}`, group: 'look', title: t('palette.finish', { name: t(`settings.finish${capital(f)}`) }), icon: Layers,
      words: `finish ${t('palette.wordsFinish')}`, on: finish.value === f, run: () => setFinish(f),
    }))
    const languages: Command[] = locales.map((l) => ({
      id: `language-${l.code}`, group: 'look', title: t('palette.language', { name: l.label }), icon: Languages,
      words: `language ${t('palette.wordsLanguage')}`, on: locale.value === l.code, run: () => setLocale(l.code),
    }))
    const engines: Command[] = engineCatalog.value.filter((e) => e.available).map((e) => ({
      id: `engine-${e.id}`, group: 'look', title: t('palette.engine', { name: e.label }), icon: Cpu,
      words: `engine ${t('palette.wordsEngine')}`, on: preferredEngine.value === e.id, run: () => setPreferredEngine(e.id),
    }))
    return [...places, ...create, ...themes, ...finishes, ...languages, ...engines]
  })
  return { commands, load }
}
