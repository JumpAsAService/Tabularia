// A dialog whose fields follow a choice (Share, Connections, a datasource from a database) changes
// height with them. In the middle of the page it used to jump: now its edges travel from the size it
// had to the one it has, the fields that stay slide along with them (composables/boardSlide.ts) and
// the new ones fade in. All of it is on the page, and can be written in, from the first frame.
//
// It moves for a press that changes the fields there and then. What a key does, what the server
// answers later and what grows while one writes change the size at once. An expander has a travel of
// its own (composables/expandMotion.ts), and so has a dialog that comes or goes: it stands aside.
import { onBeforeUnmount, watch, type Ref } from 'vue'
import { nameOf, slideBoard, spotsOf, type Spots } from '~/composables/boardSlide'
import { motionPress } from '~/composables/lastPress'

export const LONGER_MS = 220
/** What gets smaller is not what one looks at. */
export const SHORTER_MS = 180
/** The new fields come in once what was in their place has gone by. */
const FADE_MS = 150
const FADE_LATER_MS = 40
/** The one of a dialog that arrives (`data-rise` in assets/main.css): seen, and it lands softly. */
const EASE = 'cubic-bezier(0.22, 0.61, 0.36, 1)'
const CHILDREN = ':scope > *'
const MARK = 'body > .slide-mark'
/** How deep the fields are looked for, and how many of them: past this it is a list, not a form. */
const DEEP = 5
const MANY = 60

/** The dialog and its blocks as they are now: how tall, and what each of them holds, and where. */
export interface Shape { left: number; top: number; width: number; height: number; marked: boolean; blocks: Map<HTMLElement, { height: number; spots: Spots }> }

export function shapeOf(card: HTMLElement): Shape {
  const { left, top, width, height } = card.getBoundingClientRect()
  const blocks: Shape['blocks'] = new Map()
  const look = (el: HTMLElement, deep: number) => {
    const n = el.childElementCount
    if (n > MANY) return
    blocks.set(el, { height: el.getBoundingClientRect().height, spots: n ? spotsOf(el, CHILDREN) : new Map() })
    if (deep) for (const child of el.children) if (child instanceof HTMLElement) look(child, deep - 1)
  }
  look(card, DEEP)
  return { left, top, width, height, marked: !!document.querySelector(MARK), blocks }
}

/** Whether the edges have a way to go: as tall as the window before and after, a dialog scrolls inside and stays where it is. */
export const resized = (from: Shape, to: Shape) =>
  Math.abs(from.height - to.height) >= 2 || Math.abs(from.width - to.width) >= 2

/** The blocks to look into, from the dialog down: where one is as tall as it was, what it holds has not moved. */
export function changedBlocks(card: HTMLElement, from: Shape, to: Shape) {
  const out: HTMLElement[] = []
  const look = (el: HTMLElement) => {
    const was = from.blocks.get(el), is = to.blocks.get(el)
    if (!was || !is) return
    out.push(el)
    for (const child of el.children as HTMLCollectionOf<HTMLElement>) {
      const a = from.blocks.get(child), b = to.blocks.get(child)
      if (a && b && Math.abs(a.height - b.height) >= 1) look(child)
    }
  }
  look(card)
  return out
}

const running = new WeakMap<HTMLElement, Animation[]>()
function halt(card: HTMLElement) {
  for (const a of running.get(card) ?? []) a.cancel()
  running.delete(card)
}
/** An expander on its way inside: it moves the edges by itself, frame by frame. */
const expanding = (card: HTMLElement) =>
  card.getAnimations({ subtree: true }).some((a) => (a.effect as KeyframeEffect | null)?.getKeyframes?.().some((k) => 'height' in k))
const passing = (card: HTMLElement) => /\bdlg-(enter|leave)-active\b/.test(card.parentElement?.className ?? '')

function travel(card: HTMLElement, from: Shape) {
  halt(card)
  if (!card.isConnected || passing(card) || expanding(card)) return
  const to = shapeOf(card)
  if (!resized(from, to)) return
  const pace = { duration: to.height > from.height ? LONGER_MS : SHORTER_MS, easing: EASE }
  // a part that can scroll would follow the edge by itself: it keeps its final height all the way,
  // and one with nothing to scroll does not cut what is still coming up from below
  const parts = [...card.children].filter((el) => getComputedStyle(el).overflowY !== 'visible').map((el) => {
    const height = `${el.getBoundingClientRect().height}px`
    const held: PropertyIndexedKeyframes = { height: [height, height], flexShrink: ['0', '0'] }
    if (el.childElementCount && el.scrollHeight <= el.clientHeight + 1) held.overflow = ['visible', 'visible']
    return { el, held }
  })
  // one that ends taller than the window has its scrollbar from the start, and the words do not wrap twice
  const cut = card.scrollHeight > card.clientHeight + 1 ? {} : { overflow: ['hidden', 'hidden'] }
  const edges = [
    card.animate({ height: [`${from.height}px`, `${to.height}px`], width: [`${from.width}px`, `${to.width}px`], ...cut }, pace),
    ...parts.map(({ el, held }) => el.animate(held, pace)),
  ]
  running.set(card, edges)
  // the mark of the choice slides over the dialog, not in it (composables/slideMark.ts); one taken over on its way starts
  // from where it was seen, which is right already
  if (!from.marked) for (const mark of document.querySelectorAll(MARK)) {
    mark.animate({ translate: [`${from.left - to.left}px ${from.top - to.top}px`, '0px 0px'] }, pace)
  }
  for (const block of changedBlocks(card, from, to)) {
    const { spots } = from.blocks.get(block)!
    slideBoard(block, spots, null, CHILDREN, pace)
    for (const el of block.children) {
      if (!(el instanceof HTMLElement) || spots.has(nameOf(el)) || el.getAnimations().some((a) => !edges.includes(a))) continue
      el.animate([{ opacity: 0, transform: 'translateY(-4px)' }, { opacity: 1, transform: 'none' }], { duration: FADE_MS, delay: FADE_LATER_MS, easing: 'ease-out', fill: 'backwards' })
    }
  }
}

export function useDialogSize(card: Ref<HTMLElement | null>, isOpen: () => boolean) {
  let asked = 0
  // The press as a click, before whoever answers it: what it changes is on the page by the next
  // frame, and is measured there, before it is painted.
  function onClick() {
    const el = card.value
    if (!el || asked || !motionPress() || passing(el)) return
    const from = shapeOf(el)
    asked = requestAnimationFrame(() => { asked = 0; if (card.value === el) travel(el, from) })
  }
  const stop = () => { window.removeEventListener('click', onClick, { capture: true }); cancelAnimationFrame(asked); asked = 0 }
  watch(isOpen, (open) => {
    if (typeof window === 'undefined') return
    stop()
    if (open) window.addEventListener('click', onClick, { capture: true })
  }, { immediate: true })
  onBeforeUnmount(() => { if (typeof window !== 'undefined') stop() })
}
