// The quick look of a list (components/explore/PeekPanel.vue): which row is looked at, the keys
// that open, walk and close it, and the reads of what is shown, made only once a row is rested on.
import { nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch, type Component } from 'vue'
import { PEEK_REST_MS, isPeekKey, isPeekStepKey, peekStep } from '~/composables/peek'
import { errMessage } from '~/composables/useApi'

export interface PeekItem {
  key: string
  kind: string
  id: number
  name: string
  meta: string
  icon: Component
  description?: string
  href?: string
  locked?: string | null
  raw: any
}

export interface ListPeekOptions {
  items: () => PeekItem[]
  /** false while the list is being read: the panel stays until the answer is in */
  ready: () => boolean
  /** the key of the row the focus is on (the row itself or its name), else null */
  rowAt: (el: HTMLElement) => string | null
  /** puts the focus back on a row */
  focus: (key: string) => void
  /** for a list with no arrows of its own: ↑ ↓ and Enter are taken while the panel is open */
  walk?: { open: (item: PeekItem) => void }
}

export function useListPeek(options: ListPeekOptions) {
  const key = ref<string | null>(null)
  const item = shallowRef<PeekItem | null>(null)
  // opened or closed from the keyboard: no motion
  const byKey = ref(false)

  function close(keyboard = false) {
    if (key.value == null) return
    byKey.value = keyboard
    const inside = typeof document !== 'undefined' && !!document.activeElement?.closest?.('.peek')
    const was = key.value
    key.value = null
    item.value = null
    if (inside) options.focus(was)
  }
  function show(next: string, keyboard = false) {
    const found = options.items().find((i) => i.key === next)
    if (!found || found.locked) return
    byKey.value = keyboard
    key.value = next
    item.value = found
  }
  const toggle = (next: string, keyboard = false) => (key.value === next ? close(keyboard) : show(next, keyboard))
  /** The person moved to another row: the panel, when open, goes with them. */
  function follow(next: string) {
    if (key.value != null && key.value !== next) show(next, byKey.value)
  }
  watch(() => [options.items(), options.ready()] as const, ([list, ready]) => {
    if (key.value == null) return
    const found = list.find((i) => i.key === key.value)
    if (found && !found.locked) item.value = found
    else if (ready) close(true)
  }, { flush: 'post' })

  const inPanel = () => [...document.querySelectorAll<HTMLElement>('.peek [tabindex="0"], .peek a[href], .peek button:not(:disabled)')]
  /** From a row into its panel (opened if need be), on «Open». */
  function enter(row: string) {
    if (key.value !== row) show(row, true)
    if (key.value === row) nextTick(() => document.querySelector<HTMLElement>('.peek .peek-actions button')?.focus())
  }

  // a button clicks on the space bar's way up: that click is part of the key already answered
  let swallowed = false
  /** True when the key was the panel's. */
  function handleKey(e: KeyboardEvent): boolean {
    if (e.defaultPrevented) return false
    const el = e.target as HTMLElement | null
    if (!el?.closest) return false
    const take = () => { e.preventDefault(); return true }
    if (isPeekStepKey(e)) {
      const row = options.rowAt(el)
      if (row != null) {
        swallowed = true
        enter(row)
        return take()
      }
      if (key.value != null && el.closest('.peek')) {
        swallowed = true
        options.focus(key.value)
        return take()
      }
      return false
    }
    if (isPeekKey(e)) {
      const row = options.rowAt(el)
      if (row != null) {
        swallowed = true
        if (!e.repeat) toggle(row, true)
        return take()
      }
      if (key.value != null && (el === document.body || el.classList.contains('peek'))) {
        swallowed = true
        close(true)
        return take()
      }
      return false
    }
    if (key.value == null) return false
    if (e.key === 'Escape') {
      if (el.closest('input, textarea, select, [contenteditable="true"]')) return false
      close(true)
      return take()
    }
    // inside the panel the other keys are its own (its table scrolls on them). Tab past its
    // last control, or before its first, goes back to the row: the panel is at the body's end
    if (el.closest('.peek')) {
      if (e.key === 'Tab' && !el.closest('[aria-modal="true"]')) {
        const all = inPanel()
        if (el === (e.shiftKey ? all[0] : all[all.length - 1])) { options.focus(key.value); return take() }
      }
      return true
    }
    if (!options.walk || e.ctrlKey || e.metaKey || e.altKey || e.shiftKey) return false
    const row = options.rowAt(el)
    if (row == null && el !== document.body) return false
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      const next = peekStep(options.items().map((i) => i.key), key.value, e.key === 'ArrowDown' ? 1 : -1)
      if (next == null) return false
      byKey.value = true
      show(next, true)
      options.focus(next)
      return take()
    }
    if (e.key === 'Enter' && item.value) {
      options.walk.open(item.value)
      return take()
    }
    return false
  }
  function keyUp(e: KeyboardEvent) {
    if (e.key === ' ' && swallowed) { e.preventDefault(); swallowed = false }
  }
  function walkKeys(e: KeyboardEvent) {
    if (document.querySelector('[aria-modal="true"], [role="menu"], .menu-pop, .sel-panel, .gk-pop')) return
    handleKey(e)
  }
  onMounted(() => {
    document.addEventListener('keyup', keyUp, true)
    if (options.walk) document.addEventListener('keydown', walkKeys)
  })
  onBeforeUnmount(() => {
    document.removeEventListener('keyup', keyUp, true)
    document.removeEventListener('keydown', walkKeys)
  })

  return { key, item, byKey, show, toggle, follow, close, handleKey }
}

/**
 * What a row's panel shows beyond what the list knows: asked after a rest, a late answer dropped,
 * kept while the panel is open. `late` says it arrived after the row did (and may fade in).
 */
export function usePeekLoad<T>(key: () => string, cache: Map<string, unknown>, ask: () => Promise<T>, rest = PEEK_REST_MS) {
  const data = shallowRef<T | null>(null)
  const error = ref('')
  const late = ref(false)
  let timer: ReturnType<typeof setTimeout> | undefined
  watch(key, (now) => {
    clearTimeout(timer)
    error.value = ''
    late.value = false
    data.value = (cache.get(now) as T | undefined) ?? null
    if (data.value != null) return
    timer = setTimeout(async () => {
      try {
        const answer = await ask()
        cache.set(now, answer)
        if (key() !== now) return
        late.value = true
        data.value = answer
      } catch (e) {
        if (key() === now) error.value = errMessage(e)
      }
    }, rest)
  }, { immediate: true })
  onBeforeUnmount(() => clearTimeout(timer))
  return { data, error, late }
}
