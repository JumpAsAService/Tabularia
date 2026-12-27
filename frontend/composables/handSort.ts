// A list put in order by hand (the columns of «Reorder columns», the keys of a sort:
// components/ui/ParamForm.vue). The real row follows the pointer on its own axis, the others make
// room before it is let go, and it settles where the gap is. The data change once, when it lands:
// until then there are only translations, from places read once, when the row is taken.
// Pointer events and not the browser's drag and drop: the same hand in every browser, and by touch
// (from what is marked `data-grip`, which needs `touch-action: none`). The keyboard has its own way.
//
// What it writes on the page, for the look: `data-held` on the row in the hand, `data-settling`
// while it lands, `data-sorting` on the list ("free" when all of it is in sight: nothing to clip).
import { nextTick } from 'vue'

export interface HandBox { top: number; height: number }

/** How far the pointer goes before a press is a drag. */
export const HAND_PX = 4
/** The others making room; the row going home on Esc. */
const ROOM_MS = 200
export const SETTLE_MS = 300
/** The look of a row in the hand, put down. */
const LOOK_MS = 150
/** The most a landing row goes past its place. */
export const BOUNCE_PX = 3
/** How much nearer the next place must be, so that a trembling hand does not flutter the rows. */
const SLACK_PX = 3
const STRETCH_PX = 8
/** the same where the list would cut the row: the room it keeps round its rows */
const TIGHT_PX = 4
const EDGE_PX = 32
const EDGE_SPEED = 620
const FLING = 320
/** Softer than --ease-out, which is four fifths of the way at the second frame: over a row's
    height that is a jump, and here the way it goes is what one reads. */
const EASE = 'cubic-bezier(0.2, 0, 0, 1)'

const bottomOf = (b: HandBox) => b.top + b.height

/** How far from its own place the row `from` rests, once it is the `to`-th. */
export const handRest = (boxes: HandBox[], from: number, to: number) =>
  to > from ? bottomOf(boxes[to]!) - bottomOf(boxes[from]!) : boxes[to]!.top - boxes[from]!.top

/** How far the row `i` steps aside while the row `from` is held over the `to`-th place. */
export function handShift(boxes: HandBox[], from: number, to: number, i: number): number {
  if (i > from && i <= to) return boxes[from]!.top - boxes[from + 1]!.top
  if (i < from && i >= to) return bottomOf(boxes[from]!) - bottomOf(boxes[from - 1]!)
  return 0
}

/** The place nearest to a row held `dy` from its own; `now` is the one it has already. */
export function handPlace(boxes: HandBox[], from: number, dy: number, now: number): number {
  const far = (to: number) => Math.abs(dy - handRest(boxes, from, to))
  let to = now
  while (to + 1 < boxes.length && far(to + 1) + SLACK_PX < far(to)) to++
  while (to > 0 && far(to - 1) + SLACK_PX < far(to)) to--
  return to
}

/** The number the row `i` has while the row `from` is held over the `to`-th place. */
export function handIndex(i: number, held: { from: number; to: number } | null): number {
  if (!held) return i
  if (i === held.from) return held.to
  return i - (i > held.from ? 1 : 0) + (i - (i > held.from ? 1 : 0) >= held.to ? 1 : 0)
}

/** Past the ends the row resists: a third of the hand at first, and never far. */
export function handStretch(dy: number, min: number, max: number, most = STRETCH_PX): number {
  const give = (over: number) => most * (1 - Math.exp(-over / (3 * most)))
  return dy < min ? min - give(min - dy) : dy > max ? max + give(dy - max) : dy
}

/** How fast the list scrolls by itself with the pointer at `y`, in px a second: faster nearer the edge. */
export function handPull(y: number, top: number, bottom: number): number {
  const edge = Math.min(EDGE_PX, (bottom - top) / 4)
  const speed = (into: number) => EDGE_SPEED * Math.min(1.5, into / edge)
  return y < top + edge ? -speed(top + edge - y) : y > bottom - edge ? speed(y - bottom + edge) : 0
}

/** The landing, a frame every 60th of a second: a damped spring that takes over the speed of the
    hand (px a second), so that a row thrown a little arrives as if thrown. */
export function handSettle(dy: number, speed = 0): number[] {
  const damp = 14
  const wave = 16.4 // with `damp`, a damping ratio of 0.65: the switch's own (--ease-spring)
  const run = (v: number) => {
    const out: number[] = []
    const frames = Math.round(SETTLE_MS / (1000 / 60))
    for (let f = 0; f < frames; f++) {
      const t = f / 60
      out.push(Math.exp(-damp * t) * (dy * Math.cos(wave * t) + ((v + damp * dy) / wave) * Math.sin(wave * t)))
    }
    return [...out, 0]
  }
  let v = Math.max(-FLING, Math.min(FLING, speed))
  let path = run(v)
  const past = () => Math.max(...path.map((y) => (dy > 0 ? -y : dy < 0 ? y : Math.abs(y))))
  while (past() > BOUNCE_PX && Math.abs(v) > 1) path = run((v *= 0.8))
  return path
}

const calm = () => window.matchMedia('(prefers-reduced-motion: reduce)').matches
// `translate`, not `transform`: what is held is a little larger too, and `scale` multiplies a transform
const at = (dy: number) => `0px ${dy}px`
/** How far it is seen from its place, whoever moves it (`v-rows` moves with a transform). */
const dyOf = (el: Element) => {
  const { transform, translate } = getComputedStyle(el)
  return (transform === 'none' ? 0 : new DOMMatrixReadOnly(transform).m42) + (translate === 'none' ? 0 : parseFloat(translate.split(' ')[1] ?? '0'))
}

/** What can scroll the row, from the nearest: the list itself, the panel round it. */
function scrollersOf(list: HTMLElement) {
  const out: { el: HTMLElement; from: number; end: number }[] = []
  for (let el: HTMLElement | null = list; el && el !== document.body; el = el.parentElement) {
    if (el.scrollHeight > el.clientHeight + 1 && /auto|scroll/.test(getComputedStyle(el).overflowY)) {
      out.push({ el, from: el.scrollTop, end: el.scrollHeight - el.clientHeight })
    }
  }
  return out
}

interface Hand {
  id: number
  row: HTMLElement
  list: HTMLElement
  all: HTMLElement[]
  from: number
  to: number
  /** the focus was in the row before it was pressed */
  focused: boolean
  /** where it was pressed, and where the pointer is */
  pressed: number
  y: number
  lifted: boolean
  /** from here on, known once lifted; `base` is how far it was when taken (caught while it settled) */
  base: number
  boxes: HandBox[]
  scrollers: ReturnType<typeof scrollersOf>
  stretch: number
  calm: boolean
  trail: { y: number; t: number }[]
}

export interface HandSortOptions {
  /** the rows, children of one element */
  rows: string
  /** the place the row is held over; null when it is in no hand any more */
  over?: (held: { from: number; to: number } | null) => void
  /** put down in another place: the order changes here, once */
  drop: (from: number, to: number) => void
}

export function createHandSort({ rows, over, drop }: HandSortOptions) {
  let hand: Hand | null = null
  let frame = 0
  const going = new WeakMap<HTMLElement, Animation[]>()

  function play(el: HTMLElement, frames: Keyframe[], options: KeyframeAnimationOptions, done?: () => void) {
    const a = el.animate(frames, options)
    if (done) a.onfinish = done
    going.set(el, [...(going.get(el) ?? []).filter((x) => x.playState === 'running'), a])
  }
  /** Whatever moves it now, ours or `v-rows`': it is taken over from where it is. */
  function still(el: HTMLElement) {
    for (const a of going.get(el) ?? []) a.cancel()
    for (const a of el.getAnimations()) if (!('transitionProperty' in a)) a.cancel()
    going.delete(el)
  }
  /** Goes to `to` from where it is seen (`from`), and stays. */
  function glide(el: HTMLElement, to: number, quiet: boolean, from = dyOf(el), done?: () => void) {
    still(el)
    el.style.translate = to ? at(to) : ''
    if (quiet || Math.abs(from - to) < 0.5) return done?.()
    play(el, [{ translate: at(from) }, { translate: at(to) }], { duration: ROOM_MS, easing: EASE }, done)
  }

  const rowsOf = (list: HTMLElement) => [...list.querySelectorAll<HTMLElement>(`:scope > ${rows}`)]

  /** On `pointerdown` of a row, or of its grip. */
  function take(e: PointerEvent) {
    if (hand || e.button !== 0 || e.ctrlKey) return
    const target = e.target as HTMLElement
    const row = target.closest<HTMLElement>(rows)
    const list = row?.parentElement
    if (!row || !list || (e.pointerType === 'touch' && !target.closest('[data-grip]'))) return
    const all = rowsOf(list)
    const from = all.indexOf(row)
    if (all.length < 2) return
    hand = { id: e.pointerId, row, list, all, from, to: from, focused: row.contains(document.activeElement), pressed: e.clientY, y: e.clientY, lifted: false, base: 0, boxes: [], scrollers: [], stretch: STRETCH_PX, calm: calm(), trail: [] }
    listen(true)
    // caught while it was still landing: it stops under the hand
    if (Math.abs(dyOf(row)) > 0.5) lift(hand)
  }

  function lift(h: Hand) {
    // a key may have changed the order between the press and here
    h.all = rowsOf(h.list)
    h.from = h.to = h.all.indexOf(h.row)
    if (h.from < 0) return end()
    const seen = h.all.map(dyOf)
    for (const el of h.all) still(el)
    h.boxes = h.all.map((el) => { const r = el.getBoundingClientRect(); return { top: r.top, height: r.height } })
    h.base = seen[h.from]!
    h.scrollers = scrollersOf(h.list)
    if (h.scrollers[0]?.el === h.list) h.stretch = TIGHT_PX
    h.lifted = true
    // the ones still sliding from the change before go on
    h.all.forEach((el, i) => { if (i !== h.from && seen[i]) glide(el, 0, h.calm, seen[i]) })
    // nothing lands any more: the row put down just before was stopped too, and would stay over the others
    for (const el of h.all) delete el.dataset.settling
    h.row.dataset.held = ''
    h.list.dataset.sorting = h.scrollers[0]?.el === h.list ? '' : 'free'
    document.documentElement.dataset.handsort = ''
    window.getSelection()?.removeAllRanges()
    try { h.row.setPointerCapture(h.id) } catch { /* the pointer is gone: its release says so */ }
    over?.({ from: h.from, to: h.to })
    place(h)
    let then = performance.now()
    let owed = 0
    let was = scrolled(h)
    // once a frame: at an edge the list goes on by itself, and a wheel moves it too
    const tick = (now: number) => {
      if (hand !== h) return
      const { top, bottom } = viewOf(h)
      const pull = handPull(h.y, top, bottom)
      // only the way the hand went: a row taken near an edge does not run off
      if (pull && (pull > 0 ? h.y > h.pressed : h.y < h.pressed)) {
        owed += (pull * Math.min(50, now - then)) / 1000
        const px = Math.trunc(owed)
        owed -= px
        if (px) scrollBy(h, px)
      } else owed = 0
      then = now
      if (scrolled(h) !== was) { was = scrolled(h); place(h) }
      frame = requestAnimationFrame(tick)
    }
    frame = requestAnimationFrame(tick)
  }

  const scrolled = (h: Hand) => h.scrollers.reduce((sum, s) => sum + s.el.scrollTop - s.from, 0)
  function scrollBy(h: Hand, px: number) {
    for (const s of h.scrollers) {
      const before = s.el.scrollTop
      s.el.scrollTop = Math.max(0, Math.min(s.end, before + px))
      if (s.el.scrollTop !== before) return
    }
  }
  /** The part of the list one can see. */
  function viewOf(h: Hand) {
    let top = 0
    let bottom = window.innerHeight
    for (const { el } of h.scrollers) {
      const y = el.getBoundingClientRect().top + el.clientTop
      top = Math.max(top, y + TIGHT_PX)
      bottom = Math.min(bottom, y + el.clientHeight - TIGHT_PX)
    }
    return { top, bottom }
  }

  function place(h: Hand) {
    const moved = scrolled(h)
    const view = viewOf(h)
    const own = h.boxes[h.from]!
    // never out of the list, nor out of sight (but where it was taken, it may stay)
    const min = Math.min(h.base, Math.max(h.boxes[0]!.top, view.top + moved) - own.top)
    const max = Math.max(h.base, Math.min(bottomOf(h.boxes.at(-1)!), view.bottom + moved) - bottomOf(own))
    const dy = handStretch(h.base + h.y - h.pressed + moved, min, max, h.stretch)
    h.row.style.translate = at(dy)
    const to = handPlace(h.boxes, h.from, dy, h.to)
    if (to === h.to) return
    const was = h.to
    h.to = to
    for (let i = Math.min(was, to, h.from); i <= Math.max(was, to, h.from); i++) {
      if (i === h.from) continue
      const now = handShift(h.boxes, h.from, to, i)
      if (now !== handShift(h.boxes, h.from, was, i)) glide(h.all[i]!, now, h.calm)
    }
    over?.({ from: h.from, to })
  }

  function onMove(e: PointerEvent) {
    const h = hand
    if (!h || e.pointerId !== h.id) return
    // let go where no one told us (another window over this one)
    if (!(e.buttons & 1)) return cancel()
    h.y = e.clientY
    h.trail.push({ y: h.y + (h.lifted ? scrolled(h) : 0), t: e.timeStamp })
    if (h.trail.length > 8) h.trail.shift()
    if (h.lifted) return place(h)
    if (Math.abs(h.y - h.pressed) >= HAND_PX) lift(h)
  }

  /** The speed of the hand as it lets go: none if it had stopped. */
  function speedOf(h: Hand, now: number) {
    const last = h.trail.filter((p) => now - p.t < 60)
    const span = last.length > 1 ? last.at(-1)!.t - last[0]!.t : 0
    return span > 4 ? ((last.at(-1)!.y - last[0]!.y) / span) * 1000 : 0
  }

  function onUp(e: PointerEvent) {
    const h = hand
    if (!h || e.pointerId !== h.id) return
    if (!h.lifted) return end()
    const speed = speedOf(h, e.timeStamp)
    // from their middle: the one in the hand is a little larger
    const middles = () => h.all.map((el) => { const r = el.getBoundingClientRect(); return r.top + r.height / 2 })
    const before = middles()
    const now = getComputedStyle(h.row)
    const look = { boxShadow: now.boxShadow, scale: now.scale, borderColor: now.borderColor, backgroundColor: now.backgroundColor }
    const focus = h.focused && h.row.contains(document.activeElement) ? (document.activeElement as HTMLElement) : null
    bare(h)
    h.row.dataset.settling = ''
    end()
    if (h.to !== h.from) drop(h.from, h.to)
    // the new order is on the page before anything is painted: every row starts where it was seen
    void nextTick(() => {
      const after = middles()
      // an element that changes place in the page loses the focus
      if (focus?.isConnected && document.activeElement !== focus) focus.focus({ preventScroll: true })
      h.all.forEach((el, i) => { if (el !== h.row && el.isConnected) glide(el, 0, h.calm, before[i]! - after[i]!) })
      const landed = () => settled(h)
      if (h.calm || !h.row.isConnected) return landed()
      play(h.row, [look, {}], { duration: LOOK_MS, easing: 'ease-out' })
      play(h.row, handSettle(before[h.from]! - after[h.from]!, speed).map((dy) => ({ translate: at(dy) })), { duration: SETTLE_MS }, landed)
    })
  }
  function settled(h: Hand) {
    delete h.row.dataset.settling
    if (hand?.list !== h.list) delete h.list.dataset.sorting
  }

  /** No translation and no mark of ours is left. */
  function bare(h: Hand) {
    for (const el of h.all) { still(el); el.style.translate = '' }
    delete h.row.dataset.held
  }

  /** Esc, or the pointer lost: everything goes back where it was. */
  function cancel() {
    const h = hand
    if (!h?.lifted) return end()
    delete h.row.dataset.held
    h.row.dataset.settling = ''
    end()
    h.all.forEach((el, i) => { if (i !== h.from) glide(el, 0, h.calm) })
    glide(h.row, 0, h.calm, undefined, () => settled(h))
    for (const s of h.scrollers) if (s.el.scrollTop !== s.from) s.el.scrollTo({ top: s.from, behavior: h.calm ? 'auto' : 'smooth' })
  }

  /** The rows are about to be others (Undo, another node), or to go: nothing is held, at once. */
  function stop() {
    const h = hand
    end()
    if (!h?.lifted) return
    bare(h)
    delete h.list.dataset.sorting
  }

  function end() {
    const h = hand
    hand = null
    cancelAnimationFrame(frame)
    listen(false)
    delete document.documentElement.dataset.handsort
    if (h?.lifted) {
      try { h.row.releasePointerCapture(h.id) } catch { /* released by the browser already */ }
      // the press gave the row the focus: it was to carry it, and Esc is the editor's again (it stops the preview)
      if (!h.focused && document.activeElement === h.row) h.row.blur()
      over?.(null)
    }
  }

  /** The keyboard has nothing to do on a row in the hand (Shift+arrow would change the order under
      it); what goes with Ctrl or Cmd is not for the list, and Undo lets the row go by itself. */
  function onKey(e: KeyboardEvent) {
    if (!hand?.lifted || e.ctrlKey || e.metaKey || e.altKey) return
    e.preventDefault()
    e.stopPropagation()
    if (e.key === 'Escape') cancel()
  }
  const onLost = () => cancel()

  let listening = false
  function listen(on: boolean) {
    if (on === listening) return
    listening = on
    const to = on ? 'addEventListener' : 'removeEventListener'
    window[to]('pointermove', onMove as EventListener)
    window[to]('pointerup', onUp as EventListener)
    window[to]('pointercancel', onLost)
    window[to]('blur', onLost)
    window[to]('keydown', onKey as EventListener, true)
  }

  return { take, stop }
}
