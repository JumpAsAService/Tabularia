// Light/dark theme. The theme is a `data-theme` attribute on <html>; the whole palette
// lives in CSS variables (assets/main.css), so changing theme = flipping the attribute.
// DARK by default at the first visit; the choice is persisted in localStorage and read
// again cold by the anti-flash script in nuxt.config.
import { nextTick, ref } from 'vue'

export type Theme = 'dark' | 'light' | 'dracula' | 'monokai' | 'imperium'
export const THEMES: { value: Theme; label: string }[] = [
  { value: 'dark', label: 'Dark' },
  { value: 'light', label: 'Light' },
  { value: 'dracula', label: 'Dracula' },
  { value: 'monokai', label: 'Monokai' },
  { value: 'imperium', label: 'Imperium' },
]
const VALID = new Set<string>(THEMES.map((t) => t.value))
const STORAGE_KEY = 'tabularia-theme'

// state shared at module level: one theme for the whole app
const theme = ref<Theme>('dark')
let initialized = false

function apply(t: Theme) {
  if (!import.meta.client) return
  document.documentElement.setAttribute('data-theme', t)
  try { localStorage.setItem(STORAGE_KEY, t) } catch { /* storage denied: it holds until the reload */ }
}

// Where the pointer was pressed last, and when; null after a key: only a press opens the circle.
let press: { x: number; y: number; at: number } | null = null
let wipes = 0

/** The new theme opens in a circle from where it was chosen, over a picture of the old one the
    browser takes. Where it cannot (or the choice came from the keyboard, from the page itself, or
    motion is not wanted) the colours change at once, as they always did. */
function wipe(change: () => void) {
  const doc = document as Document & { startViewTransition?: (f: () => Promise<void>) => { ready: Promise<void>; finished: Promise<void> } }
  const from = press && performance.now() - press.at < 1000 ? press : null
  if (!from || !doc.startViewTransition || window.matchMedia('(prefers-reduced-motion: reduce)').matches) return change()
  const root = document.documentElement
  const mine = ++wipes
  root.setAttribute('data-theme-wipe', '')
  const going = doc.startViewTransition(async () => { change(); await nextTick() })
  const far = Math.hypot(Math.max(from.x, innerWidth - from.x), Math.max(from.y, innerHeight - from.y))
  going.ready.then(() => root.animate(
    { clipPath: [`circle(0px at ${from.x}px ${from.y}px)`, `circle(${far}px at ${from.x}px ${from.y}px)`] },
    { duration: 420, easing: 'ease-in-out', pseudoElement: '::view-transition-new(root)' },
  )).catch(() => {}) // skipped by the browser (another one starts, the tab is hidden): the theme is changed all the same
  going.finished.finally(() => { if (mine === wipes) root.removeAttribute('data-theme-wipe') })
}

export function useTheme() {
  if (!initialized && import.meta.client) {
    initialized = true
    const saved = localStorage.getItem(STORAGE_KEY)
    if (saved && VALID.has(saved)) theme.value = saved as Theme
    apply(theme.value)
    window.addEventListener('pointerdown', (e) => { press = { x: e.clientX, y: e.clientY, at: performance.now() } }, true)
    window.addEventListener('keydown', () => { press = null }, true)
  }

  // The theme is applied and saved HERE, the moment it is chosen. Before, a `watch` created
  // by the first component calling useTheme did it: it died with it, and every page has its
  // own bar. After a page change the selector changed the value but not the attribute, and
  // a reload was needed (2026-10-12).
  function setTheme(t: Theme) {
    if (!VALID.has(t) || t === theme.value) return
    wipe(() => {
      theme.value = t
      apply(t)
    })
  }
  function toggle() {
    // quick dark↔light toggle (the extra themes are chosen from the picker)
    setTheme(theme.value === 'light' ? 'dark' : 'light')
  }

  return { theme, setTheme, toggle, themes: THEMES }
}
