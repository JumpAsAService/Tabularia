// The mark of the chosen item in a row of tabs or in a choice among a few slides from the old
// item to the new one (`v-roving.slide`, plugins/roving.ts), so the eye sees where the choice went.
//
// The page's own CSS stays the truth: the new item is chosen from the first frame, with its words
// and colours. For the length of the slide a copy of its look (background, border, shadow: read
// from the page, so every theme and finish has its own) travels from the old place to the new one,
// while the item itself waits in the look of one that is not chosen. Then the copy goes.
//
// Only a press of the pointer slides. From the keyboard, or when the page changes the choice by
// itself, the mark is there at once; the same under reduced motion.

/** --dur-2 (assets/main.css) */
export const SLIDE_MS = 150
/** --ease-out (assets/main.css) */
const EASE = 'cubic-bezier(0.16, 1, 0.3, 1)'
/** A press counts for the change that follows it within this long (a section that loads its code). */
const PRESS_MS = 1000

export interface Box { left: number; top: number; width: number; height: number }

/** Where the copy starts, as a transform of its place at the end (origin: top left). */
export function slideFrom(from: Box, to: Box) {
  return `translate(${from.left - to.left}px, ${from.top - to.top}px) scale(${from.width / to.width}, ${from.height / to.height})`
}
/** The pointer chose: `detail` counts the clicks of a press, and is 0 for Enter, Space and .click(). */
export function pressed(detail: number, now: number) { return detail > 0 ? now : -Infinity }
export function slides(pressedAt: number, now: number, reduced: boolean) {
  return !reduced && now - pressedAt <= PRESS_MS
}
/** A computed colour that lets what is under it show: the copy lies over the words. */
export function seeThrough(color: string) {
  if (color === 'transparent') return true
  const alpha = color.match(/^rgba\(.*,\s*([\d.]+)\)$/)?.[1] ?? color.match(/\/\s*([\d.]+)\)$/)?.[1]
  return alpha !== undefined && Number(alpha) < 1
}

/** The highest layer the row is in: a dialog's row slides over the dialog, a page's under the top bar. */
function levelOf(row: HTMLElement) {
  let level = 0
  for (let el: HTMLElement | null = row; el; el = el.parentElement) level = Math.max(level, Number(getComputedStyle(el).zIndex) || 0)
  return level
}

const LOOK = [
  'backgroundColor', 'backgroundImage', 'boxShadow',
  'borderTopColor', 'borderRightColor', 'borderBottomColor', 'borderLeftColor',
] as const
type Look = Record<(typeof LOOK)[number], string>

/** The look an item ends in: read with its transitions off, or it would be the one it is leaving. */
function lookOf(el: HTMLElement): Look {
  const was = el.style.transition
  el.style.transition = 'none'
  const css = getComputedStyle(el)
  const look = Object.fromEntries(LOOK.map((k) => [k, css[k]])) as Look
  el.style.transition = was
  return look
}

/**
 * Slides the mark from `old` (an item, or the copy of a slide still going) to `item`.
 * `under`: the copy lies under the row's words (a row that is a stacking context, whose items have
 * no background of their own); else over them, without the background that would hide them.
 */
export function slideMark(row: HTMLElement, old: HTMLElement, item: HTMLElement, from: Box, under: boolean) {
  const to = item.getBoundingClientRect()
  if (!to.width || !to.height || !from.width || !from.height) return null
  const look = lookOf(item)
  const rest = lookOf(old)
  const css = getComputedStyle(item)
  const copy = document.createElement('span')
  copy.setAttribute('aria-hidden', 'true')
  copy.className = 'slide-mark'
  Object.assign(copy.style, look, {
    width: `${to.width}px`, height: `${to.height}px`, borderRadius: css.borderRadius,
    borderStyle: 'solid', borderWidth: css.borderWidth,
  })
  if (under) {
    Object.assign(copy.style, { position: 'absolute', zIndex: '-1', left: `${item.offsetLeft}px`, top: `${item.offsetTop}px` })
    row.append(copy)
  } else {
    if (!seeThrough(look.backgroundColor)) copy.style.backgroundColor = 'transparent'
    Object.assign(copy.style, { left: `${to.left}px`, top: `${to.top}px` })
    copy.style.zIndex = String(levelOf(row) + 1)
    document.body.append(copy)
  }
  const held = item.animate([{ ...rest }, { ...rest }], { duration: SLIDE_MS })
  const run = copy.animate([{ transform: slideFrom(from, to) }, { transform: 'none' }], { duration: SLIDE_MS, easing: EASE })
  const stop = () => { held.cancel(); run.cancel(); copy.remove() }
  run.onfinish = stop
  return { copy, stop }
}

// ── The top bar ──
// Every page mounts its own bar (AppShell), so the item the mark leaves is gone when the one it
// goes to is there: what is kept in between is where it stood, for the page the press leads to.
/** A press waits this long for its page (its code may have to arrive first). */
const PAGE_MS = 5000
let left: { to: string; from: Box; at: number } | null = null
let pointed = false
/** The pointer went down on the bar. `detail` does not tell here: Firefox counts Enter on a link as one click. */
export function pointBar() { pointed = true }

/** A click on the bar, before the page changes. A click that opens a new tab leads nowhere here. */
export function leaveBar(e: MouseEvent) {
  left = null
  const byPointer = pointed
  pointed = false
  const link = (e.target as HTMLElement).closest<HTMLAnchorElement>('a.navlink')
  const on = (e.currentTarget as HTMLElement).querySelector<HTMLElement>('.navlink.on')
  if (!link || !on || link === on || !byPointer || e.button !== 0 || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return
  left = { to: link.pathname, from: on.getBoundingClientRect(), at: performance.now() }
}
/** The new page's bar is there: the mark comes over from where it stood in the one before. */
export function arriveBar(bar: HTMLElement, path: string) {
  const was = left
  left = null
  if (!was || was.to !== path || performance.now() - was.at > PAGE_MS) return
  if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) return
  const item = bar.querySelector<HTMLElement>('a.navlink.on')
  const rest = bar.querySelector<HTMLElement>('a.navlink:not(.on)') // the look of one not chosen
  if (item && rest) slideMark(bar, rest, item, was.from, true)
}
