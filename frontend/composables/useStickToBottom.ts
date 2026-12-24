// A conversation that follows its answer while it is written, and lets go as soon as the person
// scrolls up to read: nobody is dragged back down. Shared by the Assistant page and by the side
// assistants of the editors (with components/agent/JumpToBottom.vue, the way back).
import { onBeforeUnmount, ref, watch, type Ref } from 'vue'

/** Within this many pixels of the end the reader is «at the bottom». */
export const STICK_PX = 40
// how long after the last piece of an answer the content may still grow by itself (a table that opens)
const SETTLE_MS = 700

interface Box { scrollTop: number; scrollHeight: number; clientHeight: number }

export const distanceFromBottom = (el: Box) => el.scrollHeight - el.scrollTop - el.clientHeight

/**
 * Whether the view still follows after a scroll that took it from `lastTop` to where it is. Going
 * up lets go at once, even by a few pixels (a slow trackpad would otherwise be pulled back at every
 * word); coming down takes hold again near the end. A content that shrinks moves the view up by
 * itself but leaves it at the very end: that is not the reader.
 */
export function stillStuck(el: Box, lastTop: number, stuck: boolean): boolean {
  const gap = distanceFromBottom(el)
  if (el.scrollTop < lastTop - 0.5) return gap < 2
  if (gap < STICK_PX) return true
  return stuck
}

/** The keys that go back to the end: End, or ⌘↓ where there is no End key. Never while typing: only
 *  in an empty field, where they have nothing else to do. */
export function isEndKey(e: Pick<KeyboardEvent, 'key' | 'metaKey' | 'ctrlKey' | 'altKey' | 'shiftKey' | 'target'>): boolean {
  if (e.ctrlKey || e.altKey || e.shiftKey) return false
  if (!(e.key === 'End' && !e.metaKey) && !(e.key === 'ArrowDown' && e.metaKey)) return false
  const t = e.target as HTMLElement | null
  if (t?.tagName === 'TEXTAREA') return !(t as HTMLTextAreaElement).value
  return !t?.closest?.('input, select, [contenteditable="true"], [role="listbox"], [role="menu"], [role="grid"]')
}

/** A key pressed on the way back itself, which is about to leave: the focus must go somewhere. */
export const onWayBack = (e: Pick<KeyboardEvent, 'target'>) => !!(e.target as Element | null)?.closest?.('.jump')

// a wheel or a finger inside a table or a code block that can itself go up scrolls that, not the conversation
function takenInside(target: EventTarget | null, root: HTMLElement): boolean {
  for (let el = target as HTMLElement | null; el && el !== root; el = el.parentElement) {
    if (el.scrollTop > 0 && el.scrollHeight > el.clientHeight) return true
  }
  return false
}

export function useStickToBottom(scroller: Ref<HTMLElement | null>) {
  /** The reader is elsewhere: show the way back. */
  const away = ref(false)
  /** Something arrived while the reader was elsewhere. */
  const news = ref(false)
  let stuck = true
  let lastTop = 0
  let growingUntil = 0
  let frame = 0
  let touchY = 0
  let detach: (() => void) | null = null

  function look(el: HTMLElement) {
    away.value = !stuck && distanceFromBottom(el) >= STICK_PX
    if (!away.value) news.value = false
  }
  function toEnd() {
    const el = scroller.value
    if (!el) return
    el.scrollTop = el.scrollHeight
    lastTop = el.scrollTop
    look(el)
  }
  function later() {
    cancelAnimationFrame(frame)
    frame = requestAnimationFrame(() => { if (stuck) toEnd() })
  }
  /** A piece of the answer has arrived: follow it, or say there is more. */
  function follow() {
    growingUntil = performance.now() + SETTLE_MS
    if (stuck) later()
    else news.value = true
  }
  /** The reader asked for the end (the button, End, a new question, a conversation opened). */
  function stick() {
    stuck = true
    growingUntil = performance.now() + SETTLE_MS
    away.value = false
    news.value = false
    later()
  }
  /** Where the reader is, to put them back there when the page is opened again. */
  const place = () => ({ top: scroller.value?.scrollTop ?? 0, stuck })
  function restore(p: { top: number; stuck: boolean }) {
    const el = scroller.value
    if (!el) return
    stuck = p.stuck
    el.scrollTop = p.stuck ? el.scrollHeight : p.top
    lastTop = el.scrollTop
    look(el)
  }

  function attach(el: HTMLElement) {
    const onScroll = () => {
      stuck = stillStuck(el, lastTop, stuck)
      lastTop = el.scrollTop
      look(el)
    }
    const letGo = (target: EventTarget | null) => {
      if (el.scrollTop > 0 && !takenInside(target, el)) stuck = false
    }
    // the wheel is heard before the scroll it causes: a frame of the answer in between must not undo it
    // with Ctrl the wheel zooms the page: the conversation is not being scrolled
    const onWheel = (e: WheelEvent) => { if (e.deltaY < 0 && !e.ctrlKey) letGo(e.target) }
    const onTouchStart = (e: TouchEvent) => { touchY = e.touches[0]?.clientY ?? 0 }
    const onTouchMove = (e: TouchEvent) => { if ((e.touches[0]?.clientY ?? 0) > touchY + 4) letGo(e.target) }
    // opening the details of a step: that is what one wants to read, not the end below it
    const onClick = (e: Event) => {
      if (!(e.target as Element | null)?.closest?.('[aria-expanded], summary')) return
      growingUntil = 0
      stuck = false
    }
    const live = () => performance.now() < growingUntil
    el.addEventListener('scroll', onScroll, { passive: true })
    el.addEventListener('wheel', onWheel, { passive: true })
    el.addEventListener('touchstart', onTouchStart, { passive: true })
    el.addEventListener('touchmove', onTouchMove, { passive: true })
    el.addEventListener('click', onClick, true)
    // the box itself changes (the field below grows, a hidden tab is shown) or what it holds does
    // (a table opening after the last word): both before the paint, so nothing is seen to jump
    const sizes = new ResizeObserver((entries) => {
      if (stuck && (live() || entries.some((x) => x.target === el))) toEnd()
      else look(el)
    })
    const watched = () => { sizes.disconnect(); sizes.observe(el); for (const c of el.children) sizes.observe(c) }
    const children = new MutationObserver(watched)
    children.observe(el, { childList: true })
    watched()
    return () => {
      el.removeEventListener('scroll', onScroll)
      el.removeEventListener('wheel', onWheel)
      el.removeEventListener('touchstart', onTouchStart)
      el.removeEventListener('touchmove', onTouchMove)
      el.removeEventListener('click', onClick, true)
      sizes.disconnect()
      children.disconnect()
    }
  }

  watch(scroller, (el) => { detach?.(); detach = el ? attach(el) : null }, { flush: 'post' })
  onBeforeUnmount(() => { detach?.(); detach = null; cancelAnimationFrame(frame) })

  return { away, news, follow, stick, place, restore }
}
