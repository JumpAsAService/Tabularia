// How the palette arrives and goes (components/ui/CommandPalette.vue). Pressed in the bar, the field
// itself becomes the palette: the card starts lying on it, lens on lens and cut to its shape, and
// opens to its place; closed by hand it goes back into the bar. From a key there is no motion at all.
export interface PaletteBox { left: number; top: number; width: number; height: number }

export const PALETTE_GROW_MS = 280
export const PALETTE_HOME_MS = 200
const GROW = 'cubic-bezier(0.22, 1, 0.36, 1)'
/** Past its edges, so the card's own shadow is not cut once it is open. */
const OUT = 48

/**
 * The card lying on the field: moved and scaled so that its lens is the field's, and cut to the
 * field's shape. A transform (from the card's top left corner) and a cut only: the words inside are
 * never stretched.
 */
export function onTheField(field: PaletteBox, fieldLens: PaletteBox, card: PaletteBox, cardLens: PaletteBox, radius: number) {
  const k = fieldLens.width / cardLens.width
  const x = fieldLens.left - card.left - k * (cardLens.left - card.left)
  const y = fieldLens.top - card.top - k * (cardLens.top - card.top)
  // the field's sides, in the card's own measure
  const left = (field.left - card.left - x) / k
  const top = (field.top - card.top - y) / k
  const right = card.width - (left + field.width / k)
  const bottom = card.height - (top + field.height / k)
  const px = (n: number) => `${Math.round(n * 100) / 100}px`
  return {
    transform: `translate(${px(x)}, ${px(y)}) scale(${Math.round(k * 10000) / 10000})`,
    clipPath: `inset(${px(top)} ${px(right)} ${px(bottom)} ${px(left)} round ${px(radius / k)})`,
  }
}
const open = (radius: number) => ({ transform: 'translate(0px, 0px) scale(1)', clipPath: `inset(-${OUT}px -${OUT}px -${OUT}px -${OUT}px round ${radius + OUT}px)` })

const lensOf = (el: HTMLElement) => (el.querySelector('svg') ?? el).getBoundingClientRect()
const radiusOf = (el: HTMLElement) => parseFloat(getComputedStyle(el).borderTopLeftRadius) || 0
/** Where a card caught on its way is, as it is seen. */
export function whereItIs(card: HTMLElement): Keyframe {
  const css = getComputedStyle(card)
  return { transform: css.transform, clipPath: css.clipPath }
}

/** Opens the card out of the field, or from where a closing one was caught. */
export function growFrom(card: HTMLElement, field: HTMLElement, caught: Keyframe | null): Animation {
  const start = caught ?? onTheField(field.getBoundingClientRect(), lensOf(field), card.getBoundingClientRect(), lensOf(card), radiusOf(field))
  for (const a of field.getAnimations()) if (a.id === LANDING) a.cancel()
  return card.animate([start, open(radiusOf(card))], { duration: PALETTE_GROW_MS, easing: GROW })
}

const LANDING = 'palette-landing'
/**
 * Closes it back into the field, from wherever it is. Once the two lie on each other the card's words
 * give way to the field's own, which is in its place again: no swap is seen.
 */
export function goHome(card: HTMLElement, field: HTMLElement, going: Animation | null): Animation {
  const { transform, clipPath } = going?.playState === 'running' ? whereItIs(card) : open(radiusOf(card))
  going?.cancel()
  const seat = onTheField(field.getBoundingClientRect(), lensOf(field), card.getBoundingClientRect(), lensOf(card), radiusOf(field))
  const timing = { duration: PALETTE_HOME_MS, easing: 'linear', id: LANDING }
  field.animate([{ opacity: 0 }, { opacity: 0, offset: 0.55 }, { opacity: 1, offset: 0.9 }, { opacity: 1 }], timing)
  // the card with its shadow, as one thing: through the card alone its own shadow would show
  card.parentElement!.animate([{ opacity: 1 }, { opacity: 1, offset: 0.6 }, { opacity: 0 }], { ...timing, fill: 'forwards' })
  return card.animate([{ transform, clipPath }, seat], { duration: PALETTE_HOME_MS, easing: GROW, fill: 'forwards' })
}
