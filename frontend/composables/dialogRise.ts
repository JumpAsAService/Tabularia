// A dialog comes from where it was asked for: from a quarter of the way to the button that was
// pressed, a little smaller, and it goes back that way when it is closed. It is only the direction
// of it that is seen: the dialog is there, readable and with its focus, from the first frame.
// The motion itself is the one of every dialog (`dlg` in assets/main.css); here is where it starts.
// Opened from the keyboard, or with reduced motion, it appears in its place; closed from it, it fades.
import { watch, type Ref } from 'vue'
import { byHand, motionPress } from '~/composables/lastPress'

const PART = 0.25
/** On a wide screen a quarter is a long way. */
const FARTHEST = 150

/** From the middle of the window, where dialogs are, towards the press. */
export function riseFrom(press: { x: number; y: number }, window: { innerWidth: number; innerHeight: number }) {
  const x = (press.x - window.innerWidth / 2) * PART, y = (press.y - window.innerHeight / 2) * PART
  const k = Math.min(1, FARTHEST / (Math.hypot(x, y) || 1))
  return { x: Math.round(x * k), y: Math.round(y * k) }
}

export function useDialogRise(card: Ref<HTMLElement | null>, isOpen: () => boolean) {
  // as soon as the card is on the page, and at once: a menu that closes with the same press has given
  // the focus back by now, the page has been measured for it, and the card would travel to its start
  watch(card, (el) => {
    const press = el && isOpen() ? motionPress() : null
    const veil = el?.parentElement
    if (!el || !press || !veil?.classList.contains('dlg-enter-active')) return // a side panel, the palette
    const { x, y } = riseFrom(press, window)
    el.style.transition = 'none'
    veil.dataset.rise = ''
    veil.style.setProperty('--rise-x', `${x}px`)
    veil.style.setProperty('--rise-y', `${y}px`)
    void el.offsetWidth
    el.style.transition = ''
  }, { flush: 'sync' })
  // before it is taken away: what a key closes does not travel
  watch(isOpen, (open) => {
    if (!open && !byHand()) delete card.value?.parentElement?.dataset.rise
  })
}
