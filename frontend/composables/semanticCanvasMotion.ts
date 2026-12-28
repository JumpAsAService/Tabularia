// How the tables of the semantic model's canvas go to their places (components/semantic/SmCanvas.vue):
// which cards have a way to go, whether the view must go with them, which side of the cards each join
// leaves from while they are on their way, and what is seen of the things taken off while they fade.
// The slide itself is useNodeSlide.ts's; here there are only plain values in and out, but for the
// copies at the end.
import { facesRight } from '~/composables/semanticCanvas'
import { tablesOf, type SmModel, type SmPoint } from '~/composables/semanticDesign'

export interface CardBox { x: number, y: number, width: number, height: number }

const near = (a: SmPoint, b: SmPoint) => Math.hypot(a.x - b.x, a.y - b.y) < 1

/** The cards that were there already (`was`: where each is seen) and whose place is another one now.
 * Those on their way to that very place (`going`: «Arrange» starts its slide before it tells the
 * model) are left to the slide they are in. */
export function cardMoves(
  was: ReadonlyMap<string, SmPoint>, to: Record<string, SmPoint>, aliases: string[], going: ReadonlyMap<string, SmPoint> = new Map(),
): { id: string, x: number, y: number }[] {
  const out: { id: string, x: number, y: number }[] = []
  for (const id of aliases) {
    const from = was.get(id)
    const end = to[id]
    const way = going.get(id)
    if (!from || !end || (way ? near(way, end) : near(from, end))) continue
    out.push({ id, x: end.x, y: end.y })
  }
  return out
}

/** How much of a card's top must be seen for the card to count as in view: its head, with its name. */
const HEAD = 40

/** Whether each card is in the pane: its two sides whole, its head at least (a tall one may go on below). */
export function boxesInView(boxes: CardBox[], view: { x: number, y: number, zoom: number }, pane: { width: number, height: number }): boolean {
  return boxes.every((b) => {
    const left = b.x * view.zoom + view.x
    const top = b.y * view.zoom + view.y
    return left >= 0 && top >= 0 && left + b.width * view.zoom <= pane.width && top + HEAD * view.zoom <= pane.height
  })
}

/** The side each join leaves its table from, in the joins' order (`rl…`): what changes when a card on its
 * way passes to the other side of the one it is joined to. */
export function sidesOf(m: SmModel, at: Record<string, SmPoint>): string {
  let out = ''
  for (const t of tablesOf(m)) if (t.join?.from) out += facesRight(m, at, t.alias, t.join.from) ? 'r' : 'l'
  return out
}

// ── what is taken off ────────────────────────────────────────────────────────

const OUT_MS = 150
const EASE_OUT = 'cubic-bezier(0.16, 1, 0.3, 1)' // --ease-out

/** Copies of what is about to be taken off the canvas, made while it is still drawn. `play`, once it is
 * gone, puts them where it was and lets them fade: the thing itself went with the first frame, and a copy
 * takes no click, no focus and has no name. */
export function lastSight(els: Element[], shrink: boolean): { play: () => void } {
  const copies = els.map((el) => {
    const copy = el.cloneNode(true) as HTMLElement | SVGElement
    for (const x of [copy, ...copy.querySelectorAll('[id], [tabindex], [data-id], button')]) for (const a of ['id', 'tabindex', 'data-id', 'role', 'aria-label']) x.removeAttribute(a)
    copy.setAttribute('aria-hidden', 'true')
    copy.setAttribute('inert', '')
    copy.style.pointerEvents = 'none'
    return { copy, home: el.parentElement, scroll: el.querySelector('.smn-body')?.scrollTop ?? 0 }
  })
  return {
    play() {
      for (const { copy, home, scroll } of copies) {
        if (!home?.isConnected) continue
        home.append(copy)
        const body = scroll ? copy.querySelector('.smn-body') : null
        if (body) body.scrollTop = scroll
        // a card's own element is held in its place by a transform: what shrinks is inside it
        if (shrink) copy.firstElementChild?.animate([{}, { transform: 'scale(0.97)' }], { duration: OUT_MS, easing: EASE_OUT, fill: 'forwards' })
        const fade = copy.animate([{ opacity: 1 }, { opacity: 0 }], { duration: OUT_MS, easing: EASE_OUT, fill: 'forwards' })
        fade.onfinish = fade.oncancel = () => copy.remove()
      }
    },
  }
}
