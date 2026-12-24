<script setup lang="ts">
import BrandMark from '~/components/ui/BrandMark.vue'
import SessionsDialog from '~/components/ui/SessionsDialog.vue'
import ApiTokensDialog from '~/components/ui/ApiTokensDialog.vue'
import PasswordDialog from '~/components/ui/PasswordDialog.vue'
import GridKeys from '~/components/ui/GridKeys.vue'
import GoLetters from '~/components/ui/GoLetters.vue'
import RunBeacon from '~/components/ui/RunBeacon.vue'
import { useKeyHelp } from '~/composables/useKeyHelp'
import { useAppInfo } from '~/composables/useAppInfo'
import { useScriptingEditor } from '~/composables/useScripting'
import { useRegistriesEditor } from '~/composables/useRegistries'
import { useModelGroups } from '~/composables/useModelGroups'
import { useTour } from '~/composables/useTour'
import { pointBar, slideBar } from '~/composables/slideMark'
import { pageGoing } from '~/composables/pageGoing'
import { usePagesAhead } from '~/composables/pagesAhead'
import { arriveBrand } from '~/composables/brandFlight'
// The app's shell: navbar with brand, sections and user. One for all the pages that have it
// (layouts/shell.vue): it stays while they change under it; the editor stays full screen.
import { computed, onMounted, ref, nextTick, watch, type Component } from 'vue'
import { usePopover } from '~/composables/usePopover'
import { useI18n } from 'vue-i18n'
import { SECTION_ICONS } from '~/composables/sectionIcons'
import { useCommands } from '~/composables/commands'
import { usePalette } from '~/composables/usePalette'
import {
  LogOut,
  Shield,
  ScrollText,
  Settings,
  ChevronDown,
  MonitorSmartphone,
  KeyRound,
  LockKeyhole,
  Terminal,
  ChartNoAxesCombined,
  Code2,
  Compass,
} from 'lucide-vue-next'

// fluid = full-width content (no centred max-width): for pages like the Viewer that use
// the whole width. The lists stay centred (default).
defineProps<{ fluid?: boolean }>()

const { t } = useI18n()
const { user, fetchMe, logout } = useAuth()
const runtimeConfig = useRuntimeConfig()
const sourceUrl = runtimeConfig.public.sourceUrl as string
const { theme, setTheme } = useTheme()
const { finish, sheen, drift, setFinish, setSheen, setDrift } = useFinish()
// name and version from the gateway: it is the release really running, not the bundle's
const { info: appInfo, load: loadAppInfo } = useAppInfo()
const { preferredEngine, setPreferredEngine, engineCatalog, loadCatalog } = usePreferredEngine()
const { locale, setLocale, readLocales, locales } = useLocale()
// the guided tour, over the Sample folder: its entry in the menu is there only when the person has the folder
const tour = useTour()
const route = useRoute()
const readPage = usePagesAhead() // the pointer rests on a link: its page is read before the click

const isSuper = computed(() => !!user.value?.is_superuser)
// engine options for the selector (only the available ones)
const engineOptions = computed(() =>
  engineCatalog.value.filter((e) => e.available).map((e) => ({ value: e.id, label: e.label })),
)
// language options for the selector
const localeOptions = computed(() => locales.map((l) => ({ value: l.code, label: l.label, flag: l.code })))
// theme options: light/dark translated, Dracula/Monokai proper names
const themeOptions = computed(() => [
  { value: 'dark', label: t('settings.dark') },
  { value: 'light', label: t('settings.light') },
  { value: 'dracula', label: 'Dracula' },
  { value: 'monokai', label: 'Monokai' },
  // the colours of Rome: marble and Tyrian purple (a proper name, as the two above)
  { value: 'imperium', label: 'Imperium' },
])

// finish options: the material laid over the theme («plain» is the app as it is)
const finishOptions = computed(() => FINISHES.map((f) => ({
  value: f,
  label: t(`settings.finish${f[0].toUpperCase()}${f.slice(1)}`),
})))

// settings menu (gear at the top right): user name + theme + engine + logout
const menuOpen = ref(false)
// opened from the keyboard (a click with no pointer count): it shows and hides at once
const menuByKey = ref(false)
function toggleMenu(ev?: MouseEvent) {
  if (!menuOpen.value) menuByKey.value = ev?.detail === 0
  menuOpen.value = !menuOpen.value
  if (menuOpen.value) { loadCatalog(); tour.ensureSample(); readLocales() } // the engines' catalog, the sample folder (one light request, once) and the other languages: at the first opening
}
function closeMenu() {
  menuOpen.value = false
}
const settingsPanel = ref<HTMLElement | null>(null)
usePopover(menuOpen, settingsPanel, closeMenu)
// «Your sessions»: where one is connected, and closing the others
const sessionsOpen = ref(false)
// «API tokens»: the credentials of one's own scripts (when the installation allows them)
const tokensOpen = ref(false)
// «Change password»: one's own. Not for an observer only: the guest of a public
// demo is one account many people share (the gateway refuses it too)
const passwordOpen = ref(false)
const canChangePassword = computed(() => !!user.value && !(user.value.is_observer && !user.value.is_superuser))

// what the settings menu offers, in the palette too: here and not everywhere, since signing out from
// a full-screen page (the editor) would lose what is not saved there without asking
useCommands(() => [
  { id: 'sessions', group: 'do', title: t('settings.sessions'), icon: MonitorSmartphone, words: t('palette.wordsSessions'), run: () => { sessionsOpen.value = true } },
  ...(tour.menuVisible.value ? [{ id: 'tour', group: 'do' as const, title: tour.resumable.value ? t('tour.resume') : t('tour.menu'), icon: Compass, words: t('palette.wordsTour'), run: () => tour.start() }] : []),
  ...(canChangePassword.value ? [{ id: 'password', group: 'do' as const, title: t('settings.changePassword'), icon: LockKeyhole, words: t('palette.wordsPassword'), run: () => { passwordOpen.value = true } }] : []),
  ...(user.value?.personal_tokens ? [{ id: 'tokens', group: 'do' as const, title: t('settings.apiTokens'), icon: KeyRound, words: t('palette.wordsTokens'), run: () => { tokensOpen.value = true } }] : []),
  { id: 'sign-out', group: 'do', title: t('settings.signOut'), icon: LogOut, words: t('palette.wordsLeave'), run: () => logout() },
])
watch(usePalette().isOpen, (open) => { if (open) tour.ensureSample() }) // as the settings menu does

// the Scripting tab (pages/scripting.vue): shown when there is something to show in it; the
// Bayesian models (pages/bayes-models.vue) when the group `bayes` is this person's to use
const scriptingEditor = useScriptingEditor()
const registriesEditor = useRegistriesEditor()
const modelGroups = useModelGroups()
onMounted(() => { scriptingEditor.load(); registriesEditor.load(); modelGroups.load() })
const bar = ref<HTMLElement | null>(null)
// the brand comes over from the sign-in card
onMounted(() => arriveBrand(bar.value?.parentElement ?? null))

// The list of keys (the keyboard button beside the gear, and «?»): the keys of everywhere
// and whatever the page on screen declared. This bar's button is where the list opens.
const keyHelp = useKeyHelp()
const appKeysBtn = ref<InstanceType<typeof GridKeys> | null>(null)
keyHelp.host(() => appKeysBtn.value?.toggle())

type NavLink = { to: string; label: string; icon: Component; keys: string }
type NavMenu = { menu: 'analysis' | 'scripting' | 'admin'; label: string; icon: Component; links: NavLink[] }

// The places are one table (composables/appKeys.ts, NAV_SECTIONS), shared with the keys
// that lead to them: «g» then a place's letter goes only where this bar has a link.
/* Analysis: the places where data is read rather than prepared, the Viewer, the Reports
   and the Dashboards tabs. The bar had no room for one more item (measured on Chrome and Firefox: at
   1440px only the English bar fitted, with 44px to spare, and the item takes 83 to 98px
   by language), so the Viewer's place became a menu with both, as Administration.
   Administration: destinations that in the product are ONE place, and in the bar were
   items at the same level as Flows or Datasources. Gathered under one item with its menu,
   like the settings gear: the bar tells a structure that exists already.
   Scripting: the scripts and the Bayesian models, two spaces where a person writes a model of
   their own; each shows by its own right, and when only one does the menu is that plain link. */
const MENUS: Record<NavMenu['menu'], { label: string; icon: Component }> = {
  analysis: { label: 'nav.analysis', icon: ChartNoAxesCombined },
  scripting: { label: 'nav.scripting', icon: Terminal },
  admin: { label: 'nav.administration', icon: Shield },
}

const items = computed<(NavLink | NavMenu)[]>(() => {
  const out: (NavLink | NavMenu)[] = []
  for (const s of keyHelp.sections.value) {
    if (s.bar === false) continue // the home page: the brand leads there, the bar has no room for one more item
    const link: NavLink = { to: s.to, label: t(s.label), icon: SECTION_ICONS[s.id]!, keys: `g ${s.key}` }
    if (!s.menu) { out.push(link); continue }
    const which = s.menu
    let menu = out.find((i): i is NavMenu => 'menu' in i && i.menu === which)
    if (!menu) out.push(menu = { menu: which, label: t(MENUS[which].label), icon: MENUS[which].icon, links: [] })
    menu.links.push(link)
  }
  // a menu with a single place left is that place's plain link: a menu that opens on one item
  // is a click for nothing
  return out.map((i) => ('menu' in i && i.links.length === 1 ? i.links[0] : i))
})
const isMenu = (i: NavLink | NavMenu): i is NavMenu => 'menu' in i
// the letters «g» waits for, shown over the bar after a pause
const letterOf = (l: NavLink) => ({ key: l.keys.slice(-1), label: l.label })
const letters = computed(() => items.value.map((i) => (isMenu(i) ? { places: i.links.map(letterOf) } : letterOf(i))))

// one menu open at a time, its panel on the body
const openMenu = ref<NavMenu['menu'] | null>(null)
const openLinks = computed(() => items.value.find((i): i is NavMenu => isMenu(i) && i.menu === openMenu.value)?.links ?? [])
const menuBtns: Partial<Record<NavMenu['menu'], HTMLElement>> = {}
const menuStyle = ref<Record<string, string>>({})

/**
 * The menu is on the body: its position must be computed from the button, which may
 * have moved because the bar scrolls.
 */
function placeMenu() {
  const r = openMenu.value ? menuBtns[openMenu.value]?.getBoundingClientRect() : undefined
  if (!r) return
  // anchored to the button's left, but never off screen on the right
  const left = Math.min(r.left, window.innerWidth - 226)
  menuStyle.value = { left: `${Math.max(8, left)}px`, top: `${r.bottom + 6}px` }
}

/**
 * The vertical wheel scrolls the bar horizontally: without it, with a mouse the hidden
 * items are reached only by dragging, which nobody discovers.
 */
function navWheel(ev: WheelEvent) {
  const el = ev.currentTarget as HTMLElement
  if (el.scrollWidth <= el.clientWidth || ev.deltaX) return
  el.scrollLeft += ev.deltaY
  ev.preventDefault()
}

const navMenu = ref<HTMLElement | null>(null)
function toggleNavMenu(which: NavMenu['menu']) {
  openMenu.value = openMenu.value === which ? null : which
  if (openMenu.value) nextTick(() => { placeMenu(); menuItem(0) })
}
function closeNavMenu(refocus = false) {
  const which = openMenu.value
  openMenu.value = null
  if (refocus && which) menuBtns[which]?.focus()
}
// a real menu (role=menu): the arrows go through the items, Esc closes and goes back to
// the button
function menuItem(i: number) {
  const links = [...(navMenu.value?.querySelectorAll<HTMLElement>('[role="menuitem"]') ?? [])]
  if (links.length) links[(i + links.length) % links.length].focus()
}
function onMenuKey(e: KeyboardEvent) {
  const links = [...(navMenu.value?.querySelectorAll<HTMLElement>('[role="menuitem"]') ?? [])]
  const here = links.indexOf(document.activeElement as HTMLElement)
  if (e.key === 'ArrowDown') { e.preventDefault(); menuItem(here + 1) }
  else if (e.key === 'ArrowUp') { e.preventDefault(); menuItem(here - 1) }
  else if (e.key === 'Home') { e.preventDefault(); menuItem(0) }
  else if (e.key === 'End') { e.preventDefault(); menuItem(-1) }
  else if (e.key === 'Escape') { e.preventDefault(); closeNavMenu(true) }
  else if (e.key === 'Tab') closeNavMenu()
}
// the place one is in, or the one a click is already leading to: the bar answers at once
const here = computed(() => pageGoing.value ?? route.path)
// the item stays lit while in any of its pages
const inMenu = (m: NavMenu) => m.links.some((l) => here.value === l.to)
const hereItem = computed(() => {
  const i = items.value.findIndex((x) => (isMenu(x) ? inMenu(x) : x.to === here.value))
  return i < 0 ? null : i
})
const itemEl = (i: number | null) => (i === null ? null : bar.value?.querySelectorAll<HTMLElement>('.navlink')[i] ?? null)

// The mark slides from the old place to the new one, and the new one comes into view when the bar
// is crowded and scrolls. `pre`: where it stood is read before the page is redrawn.
watch(hereItem, async (now, was) => {
  const from = itemEl(was)?.getBoundingClientRect()
  await nextTick()
  const item = itemEl(now)
  if (!bar.value || !item) return
  if (from) slideBar(bar.value, from, item)
  const row = bar.value.getBoundingClientRect(), at = item.getBoundingClientRect()
  if (at.left < row.left || at.right > row.right) item.scrollIntoView({ block: 'nearest', inline: 'center' })
}, { flush: 'pre' })

// what is open in the bar belongs to the page it was opened from: the browser's Back closes it
watch(() => route.path, () => {
  closeNavMenu()
  closeMenu()
  sessionsOpen.value = tokensOpen.value = passwordOpen.value = false
})

onMounted(async () => {
  if (!user.value) await fetchMe()
  await loadAppInfo() // only cosmetic here: it never fails
})
</script>

<template>
  <div v-label-fields class="app-shell">
    <header class="topbar" data-tour="topbar">
      <NuxtLink v-intent="() => readPage('/')" to="/" class="brand" :title="$t('nav.home')" aria-keyshortcuts="g h">
        <BrandMark :size="28" /> <span class="brand-name">Tabularia</span>
      </NuxtLink>

      <nav ref="bar" class="mainnav" @wheel="navWheel" @pointerdown.capture="pointBar">
        <template v-for="i in items" :key="isMenu(i) ? i.menu : i.to">
          <div v-if="isMenu(i)" class="menuwrap">
            <button
              :ref="(el) => { if (el) menuBtns[i.menu] = el as HTMLElement }"
              type="button"
              class="navlink"
              :class="{ on: inMenu(i) || openMenu === i.menu }"
              aria-haspopup="menu"
              :aria-expanded="openMenu === i.menu"
              @click="toggleNavMenu(i.menu)"
            >
              <component :is="i.icon" :size="14" /> {{ i.label }}
              <ChevronDown :size="13" class="caret" :class="{ up: openMenu === i.menu }" />
            </button>
          </div>
          <NuxtLink v-else v-intent="() => readPage(i.to)" :to="i.to" class="navlink" :class="{ on: here === i.to }" :aria-keyshortcuts="i.keys">
            <component :is="i.icon" :size="14" /> {{ i.label }}
          </NuxtLink>
        </template>

        <!-- teleported to the body: the navigation SCROLLS, and a container with overflow clips
             the positioned children — the menu ended up cut and seemed to open upwards. The same
             solution as Select.vue, which teleports its panel for the same reason. -->
        <Teleport v-if="openMenu" to="body">
          <div class="menu-backdrop" @click="closeNavMenu()" />
          <div ref="navMenu" class="menu navmenu" role="menu" :style="menuStyle" @keydown="onMenuKey" @pointerdown.capture="pointBar">
            <NuxtLink
              v-for="l in openLinks"
              :key="l.to"
              v-intent="() => readPage(l.to)"
              :to="l.to"
              class="menu-item"
              :class="{ on: here === l.to }"
              role="menuitem"
              :aria-keyshortcuts="l.keys"
              @click="closeNavMenu()"
            >
              <component :is="l.icon" :size="14" /> {{ l.label }}
              <span class="mkeys" aria-hidden="true"><kbd v-for="k in l.keys.split(' ')" :key="k">{{ k }}</kbd></span>
            </NuxtLink>
          </div>
        </Teleport>
      </nav>

      <GoLetters :items="letters" :home="{ key: 'h', label: t('nav.home') }" :row="bar" />

      <span class="spacer" />
      <!-- the runs started from here, and the Assistant, still at work or just done while one is on another page -->
      <RunBeacon assistant />
      <GlobalSearch />
      <MemoryGauge />
      <!-- every key of the app and of this page; «?» opens it too -->
      <GridKeys
        ref="appKeysBtn"
        class="appkeys"
        wide
        fixed
        :groups="keyHelp.groups.value"
        :title="t('appKeys.title')"
        :label="t('appKeys.button')"
      />

      <!-- settings: gear → full user name, theme, logout -->
      <div class="settings" data-tour="settings">
        <button
          class="gear"
          :class="{ on: menuOpen }"
          :title="t('settings.title')"
          :aria-label="t('settings.title')"
          :aria-expanded="menuOpen"
          @click="toggleMenu"
        >
          <Settings :size="16" />
        </button>

        <div v-if="menuOpen" class="menu-backdrop" @click="closeMenu" />
        <Transition name="pop" :css="!menuByKey">
          <div v-if="menuOpen" ref="settingsPanel" class="menu">
            <div v-if="user" class="menu-user">
              <span class="menu-email">{{ user.email }}</span>
              <span v-if="isSuper" class="menu-role">{{ t('settings.admin') }}</span>
            </div>

            <div class="menu-sep" />

            <label class="menu-label">{{ t('settings.theme') }}</label>
            <Select
              :model-value="theme"
              :options="themeOptions"
              class="engpref"
              @update:model-value="setTheme($event as any)"
            />

            <label class="menu-label">{{ t('settings.finish') }}</label>
            <Select
              :model-value="finish"
              :options="finishOptions"
              class="engpref"
              @update:model-value="setFinish($event as any)"
            />
            <div v-if="finish !== 'plain'" class="sheen-row">
              <label class="menu-label sheen-label" for="settings-sheen">
                {{ t('settings.sheen') }}
                <span class="sheen-value" aria-hidden="true">{{ sheen }}%</span>
              </label>
              <input
                id="settings-sheen"
                class="sheen-range"
                type="range"
                min="0"
                max="100"
                step="5"
                :value="sheen"
                :aria-valuetext="`${sheen}%`"
                @input="setSheen(Number(($event.target as HTMLInputElement).value))"
              />
            </div>
            <!-- only where the finish lays a reflection on the page, and not offered with reduced motion -->
            <label v-if="DRIFT_FINISHES.includes(finish)" class="drift-row">
              <input type="checkbox" role="switch" :checked="drift" @change="setDrift(($event.target as HTMLInputElement).checked)" />
              {{ t('settings.drift') }}
            </label>

            <div class="menu-sep" />

            <label class="menu-label">{{ t('settings.language') }}</label>
            <Select
              :model-value="locale"
              :options="localeOptions"
              class="engpref"
              @update:model-value="setLocale($event as any)"
            />

            <div class="menu-sep" />

            <label class="menu-label">{{ t('settings.engine') }}</label>
            <Select
              :model-value="preferredEngine"
              :options="engineOptions"
              class="engpref"
              @update:model-value="setPreferredEngine($event as string)"
            />
            <span class="menu-hint">{{ t('settings.engineHint') }}</span>

            <div class="menu-sep" />

            <button class="menu-item" @click="closeMenu(); sessionsOpen = true">
              <MonitorSmartphone :size="14" /> {{ t('settings.sessions') }}
            </button>
            <button v-if="tour.menuVisible.value" class="menu-item" @click="closeMenu(); tour.start()">
              <Compass :size="14" /> {{ tour.resumable.value ? t('tour.resume') : t('tour.menu') }}
            </button>
            <button v-if="canChangePassword" class="menu-item" @click="closeMenu(); passwordOpen = true">
              <LockKeyhole :size="14" /> {{ t('settings.changePassword') }}
            </button>
            <button v-if="user?.personal_tokens" class="menu-item" @click="closeMenu(); tokensOpen = true">
              <KeyRound :size="14" /> {{ t('settings.apiTokens') }}
            </button>
            <a class="menu-item" :href="sourceUrl" target="_blank" rel="noopener" @click="closeMenu()">
              <Code2 :size="14" /> {{ t('settings.sourceCode') }}
            </a>
            <a class="menu-item" :href="`${runtimeConfig.app.baseURL}third-party-notices.txt`" target="_blank" rel="noopener" @click="closeMenu()">
              <ScrollText :size="14" /> {{ t('settings.licences') }}
            </a>
            <button class="menu-item" @click="closeMenu(); logout()">
              <LogOut :size="14" /> {{ t('settings.signOut') }}
            </button>
            <div v-if="appInfo" class="menu-version">{{ appInfo.name }} {{ appInfo.version }}<template v-if="appInfo.codename"> · {{ appInfo.codename }}</template></div>
          </div>
        </Transition>
      </div>
    </header>

    <main class="content" :class="{ fluid }">
      <slot />
    </main>
    <SessionsDialog :open="sessionsOpen" @close="sessionsOpen = false" />
    <ApiTokensDialog :open="tokensOpen" @close="tokensOpen = false" />
    <PasswordDialog :open="passwordOpen" @close="passwordOpen = false" />
  </div>
</template>

<style scoped>
/* `app-shell`, not a generic name: the ROOT element of a child component carries
   this component's scope attribute too, so a scoped rule here also styles any
   child whose root has the same class. The memory gauge's root had `shell` and
   became a 100vh-tall column — an invisible strip over the page that swallowed
   the clicks (folder «Create» button, 1.2.0 getting-started run). */
.app-shell { min-height: 100vh; display: flex; flex-direction: column; }
.topbar {
  position: sticky;
  top: 0;
  z-index: 100;
  display: flex;
  align-items: center;
  gap: 22px;
  padding: 0 20px;
  height: 52px;
  border-bottom: 1px solid var(--border-soft);
  background: var(--topbar-bg);
  backdrop-filter: blur(8px);
}
.brand {
  font-size: 16.5px;
  font-weight: 700;
  letter-spacing: 0.3px;
  display: inline-flex;
  align-items: center;
  gap: 9px;
  color: var(--text);
  text-decoration: none;
  white-space: nowrap;
  flex: none; /* the navigation gives way, as it can scroll: not the brand */
}
/* The navigation scrolls WHEN NEEDED, not under a width decided by hand. The adaptation
   sat in a media query at 760px, but the room taken depends on the NUMBER of items — as
   admin there are thirteen — not on the window: between 760px and the width that would
   be needed, the items left the bar. It is the case of the browser's zoom, which reduces
   the CSS pixels without being «a small screen». `min-width: 0` is essential: without
   it, a flex child does not shrink under its content and the document ends up
   scrolling. */
.mainnav {
  display: flex;
  align-items: center;
  gap: 2px;
  height: 100%;
  min-width: 0;
  overflow-x: auto;
  overscroll-behavior-x: contain;
  /* A thin scrollbar, as everywhere in the product, and visible ONLY when the items do not
     fit: without it, with a mouse one does not understand the bar can scroll (with the
     finger one does, and that is why it was hidden before).
     Declared cost: on Firefox `scrollbar-width: thin` takes space, so when the bar is
     crowded the links lose a few pixels in height and the active item's underline goes up
     as much. It happens only in the crowded state, and it is the price for not hiding the
     only handhold. */
  scrollbar-width: thin;
  scrollbar-color: var(--border) transparent;
  scrollbar-gutter: auto;
  /* the mark on its way lies under the words (composables/slideMark.ts) */
  position: relative;
  isolation: isolate;
}
.mainnav::-webkit-scrollbar { height: 6px; }
.mainnav::-webkit-scrollbar-track { background: transparent; }
.mainnav::-webkit-scrollbar-thumb { background: var(--border); border-radius: 4px; }
.mainnav::-webkit-scrollbar-thumb:hover { background: var(--control-border); }
.navlink {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  height: 100%;
  padding: 0 13px;
  white-space: nowrap;
  flex: none;
  font-size: 13px;
  font-weight: 500;
  color: var(--muted);
  text-decoration: none;
  border-bottom: 2px solid transparent;
  border-top: 2px solid transparent; /* compensates: the text stays centred */
  transition: color var(--dur-2);
}
.navlink:hover { color: var(--text); }
.navlink.on { color: var(--text); border-bottom-color: var(--accent); }
/* hover: the current section's underline grows from the centre, at half strength, under
   the link the pointer is on (a preview of where a click lands) */
.navlink { position: relative; }
@media (hover: hover) and (pointer: fine) {
  .navlink:not(.on)::after {
    content: "";
    position: absolute;
    left: 13px;
    right: 13px;
    bottom: -2px;
    height: 2px;
    background: var(--accent);
    opacity: 0.5;
    transform: scaleX(0);
    transition: transform var(--dur-hover) var(--ease-out);
    pointer-events: none;
  }
  .navlink:not(.on):hover::after { transform: scaleX(1); }
}
@media (prefers-reduced-motion: reduce) {
  .navlink:not(.on)::after { transform: none; opacity: 0; transition: opacity var(--dur-hover); }
  .navlink:not(.on):hover::after { opacity: 0.5; }
}
.spacer { flex: 1 1 0; min-width: 0; }

/* ── Settings (gear + menu) ──────────────────────────────────────────── */
.settings { position: relative; }
/* the keyboard button stands close to the gear and the gauge: the bar's gap on both of its
   sides would take from the navigation the room of a whole link (it scrolls when crowded) */
.appkeys { margin-inline: -10px; }
.gear { padding: 6px 8px; color: var(--muted); }
.gear:hover, .gear.on { color: var(--text); border-color: var(--accent); }
/* invisible backdrop: click outside → closes (no global listeners) */
.menu-backdrop { position: fixed; inset: 0; z-index: 200; }
.menu {
  position: absolute;
  right: 0;
  top: calc(100% + 8px);
  z-index: 201;
  min-width: 230px;
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  box-shadow: var(--shadow-2);
  padding: 8px;
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.menu-user { display: flex; flex-direction: column; gap: 3px; padding: 4px 6px; }
.menu-email { font-size: 12.5px; font-weight: 600; word-break: break-all; }
.menu-role {
  align-self: flex-start;
  font-size: 10.5px;
  font-weight: 700;
  letter-spacing: 0.03em;
  text-transform: uppercase;
  color: var(--accent-2);
  background: var(--tint-accent);
  border-radius: 5px;
  padding: 1px 6px;
}
.menu-sep { height: 1px; background: var(--border-soft); margin: 2px 0; }
.menu-version { padding: 6px 6px 2px; font-size: 11px; color: var(--muted); font-variant-numeric: tabular-nums; }
.menu-label { display: block; font-size: 11px; color: var(--muted); padding: 0 6px; }
.menu-hint { font-size: 10.5px; color: var(--muted); padding: 0 6px; line-height: 1.35; opacity: 0.85; }
.engpref { width: 100%; }
.sheen-row { display: flex; flex-direction: column; gap: 4px; }
.drift-row { display: flex; align-items: center; gap: 8px; font-size: 12.5px; cursor: pointer; }
@media (prefers-reduced-motion: reduce), (prefers-contrast: more) {
  .drift-row { display: none; }
}
.sheen-label { display: flex; justify-content: space-between; }
.sheen-value { font-variant-numeric: tabular-nums; color: var(--text); }
.sheen-range { width: 100%; accent-color: var(--accent); margin: 0; }
.sheen-range:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
.engpref :deep(.sel-trigger) { width: 100%; }
.theme-switch { display: flex; gap: 6px; }
.theme-switch button {
  flex: 1;
  font-size: 12px;
  padding: 6px 8px;
  gap: 5px;
}
.theme-switch button.active {
  border-color: var(--accent);
  background: var(--tint-accent);
  color: var(--text);
}
.menu-item {
  justify-content: flex-start;
  font-size: 12.5px;
  padding: 7px 8px;
  width: 100%;
}

.content {
  flex: 1;
  display: flex;
  flex-direction: column;
  padding: 22px 24px;
  max-width: 1440px;
  width: 100%;
  margin: 0 auto;
}
.content.fluid { max-width: none; }

/* Narrow screens: the bar has up to eleven items plus the controls, and at a reduced
   width it pushed the page to scroll horizontally. The navigation scrolls inside its own
   bar instead of widening the document; the hamburger menu would be a redesign, not an
   adaptation. */
/* the Analysis and Administration menus reuse the settings panel: the same surface, the
   same radius, the same shadow — only where it hooks changes */
.menuwrap { position: relative; display: inline-flex; height: 100%; flex: none; }
/* a menu's button reads as the links beside it: without this it took the app's button
   (a chip with a fill, borders and a shadow on hover), a box in the middle of the bar */
.menuwrap .navlink {
  background: transparent;
  border-left-color: transparent;
  border-right-color: transparent;
  border-radius: 0;
  box-shadow: none;
  transform: none;
}
.menuwrap .navlink:not(.on) { border-bottom-color: transparent; border-top-color: transparent; }
.menuwrap .caret { opacity: 0.7; transition: transform var(--dur-2) ease; }
.menuwrap .caret.up { transform: rotate(180deg); }
.navmenu {
  position: fixed;
  right: auto;
  top: auto;
  min-width: 210px;
  padding: 4px;
}
.menu-item {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 7px 9px;
  border-radius: var(--radius-small);
  font-size: 13px;
  color: var(--text);
  text-decoration: none;
}
.menu-item:hover { background: var(--panel-2); }
.menu-item.on { background: var(--tint-accent); color: var(--accent-hi); }
/* the keys that lead to the place, at the item's right (as the list of keys writes them) */
.mkeys { margin-left: auto; padding-left: 14px; display: inline-flex; gap: 3px; }
.mkeys kbd {
  min-width: 17px; padding: 0 4px; font: 500 10.5px/16px ui-monospace, SFMono-Regular, Menlo, monospace; text-align: center;
  color: var(--muted); background: var(--panel-2); border: 1px solid var(--border); border-radius: 4px;
}
.menu-item.on .mkeys kbd { color: var(--accent-hi); border-color: color-mix(in srgb, var(--accent) 35%, var(--border)); }

/* The navigation takes precedence: first the spaces shrink, then the brand's name leaves
   only the mark (it stays for the screen readers). The search and the memory indicator
   shrink by themselves. Measured: with nine admin items, at 1440px Connections, Runs and
   Administration ended up out of the visible part. */
/* 9px, not 10: the keyboard button took 20px of the bar, and eleven links give them back a
   pixel a side (measured at 1500px: the Italian bar fits again, as before the button) */
@media (max-width: 1600px) {
  .topbar { gap: 16px; }
  .navlink { padding: 0 9px; }
}
@media (max-width: 1100px) {
  .brand-name {
    position: absolute; width: 1px; height: 1px; margin: -1px; overflow: hidden;
    clip: rect(0 0 0 0); clip-path: inset(50%); white-space: nowrap;
  }
}
@media (max-width: 760px) {
  .topbar { gap: 12px; padding: 0 12px; }
  .mainnav { flex: 1; }
  .spacer { display: none; } /* otherwise it splits the free space in half with the navigation */
  .navlink { padding: 0 9px; }
  .content { padding: 16px 14px; }
}
</style>
