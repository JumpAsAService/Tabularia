// «g», then a pause: the letters that «g» waits for are shown on the bar (components/ui/GoLetters.vue).
// The rules, without a browser: tests/go-letters.test.mjs runs them. AppKeys.vue tells what was
// pressed. Nothing here delays a key: who types «g f» in one go sees nothing and is there at once.
import { ref } from 'vue'
import { SEQUENCE_MS } from '~/composables/appKeys'

/** The pause after «g» that asks for the letters. */
export const LETTERS_AFTER_MS = 300
/** With the letters in sight «g» waits for longer: time to read them and to choose. */
export const LETTERS_STAY_MS = 6000
/** How long the letter pressed stays lit, while its page is already opening. */
export const LETTER_LIT_MS = 100

export function goLetterWait() {
  const shown = ref(false)
  const lit = ref<string | null>(null)
  let since: number | null = null
  let bars = 0
  let timer: ReturnType<typeof setTimeout> | undefined

  const later = (ms: number, what: () => void) => { clearTimeout(timer); timer = setTimeout(what, ms) }
  /** Whatever it was waiting for, no more. */
  function end() {
    clearTimeout(timer)
    since = lit.value = null
    shown.value = false
  }
  return {
    shown,
    lit,
    /** when «g» was pressed, or null */
    since: () => since,
    /** how long «g» waits for its letter, now */
    patience: () => (shown.value ? LETTERS_STAY_MS : SEQUENCE_MS),
    /** «g»: pressed again with the letters in sight, they stay */
    start(now: number) {
      since = now
      if (shown.value) later(LETTERS_STAY_MS, end)
      // with no bar on the page there is nowhere to show them, and the wait stays the short one
      else later(LETTERS_AFTER_MS, () => { if (bars) { shown.value = true; later(LETTERS_STAY_MS - LETTERS_AFTER_MS, end) } })
    },
    /** The letter came: lit for an instant if it was in sight. */
    choose(letter: string) {
      if (!shown.value) return end()
      since = null
      lit.value = letter
      later(LETTER_LIT_MS, end)
    },
    end,
    /** A bar that can show them, for as long as it is there. */
    bar() { bars++; return () => { bars--; if (!bars) end() } },
  }
}

/** The one of the app: only the browser's keys move it. */
export const goLetters = goLetterWait()

// ── where each letter goes ───────────────────────────────────────────────────

export interface LetterPlace { key: string; label: string }
interface Box { left: number; right: number; top: number; bottom: number }

/** Whether the middle of an item's icon is in the part of the bar one sees (a crowded bar scrolls). */
export const letterInSight = (icon: Box, bar: Box) => {
  const x = (icon.left + icon.right) / 2
  return x > bar.left && x < bar.right
}

/** Lists of `widths` hung at `lefts`, kept in the window and off each other, in their order. */
export function hangLists(lefts: number[], widths: number[], room: number, gap = 8): number[] {
  const at = lefts.map((l) => Math.max(gap, l))
  // from the right: nobody past the window's edge nor over the next one
  for (let i = at.length - 1, edge = room - gap; i >= 0; i--) { at[i] = Math.min(at[i]!, edge - widths[i]!); edge = at[i]! - gap }
  // and none pushed out on the left, when all do not fit
  return at.map((x) => Math.max(gap, x))
}
