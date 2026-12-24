// The palette's door (components/ui/CommandPalette.vue, one for the whole app): whoever wants it open
// asks here, the bar's field, Ctrl/⌘+K, «/», a page that hands its own question over. How it opens
// follows the hand: grown from the field when that is pressed, there at once from a key.
import { ref } from 'vue'

export interface PaletteAsk {
  /** what is already written in it */
  q?: string
  /** the field it grows from (and goes back into): only for a press of the pointer */
  from?: HTMLElement | null
}

const isOpen = ref(false)
/** the bar's field has become the palette: its place in the bar stays empty meanwhile */
const fieldAway = ref(false)
let host: ((ask: PaletteAsk) => void) | null = null

export function usePalette() {
  return {
    isOpen,
    fieldAway,
    /** Opens it, or hands it another question; false where there is none (the public pages). */
    open(ask: PaletteAsk = {}): boolean {
      host?.(ask)
      return !!host
    },
    /** The palette itself, for as long as it is mounted. */
    serve(show: (ask: PaletteAsk) => void) {
      host = show
      return () => { if (host === show) host = null }
    },
  }
}
