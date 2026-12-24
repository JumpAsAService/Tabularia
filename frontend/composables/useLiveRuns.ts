// The Runs page alive (pages/runs.vue): the runs going on are cards on top, and each goes down to
// its place in the history when it ends. At every beat two light searches (running and queued)
// and, for what is running, its own run: the search does not reconcile, a run that died would
// otherwise stay «running» for ever. The history's first page is read when something changed, and
// every beat of the slow pace.
//
// Nothing moves under the pointer, under the focus or with a detail open (`held`): colours change
// where they are, and what arrived is counted, to be let in by a press.
import { computed, nextTick, ref, shallowRef, watch, type Ref } from 'vue'
import { slideBoard, spotsOf } from '~/composables/boardSlide'
import { inTurn, LIVE_IDLE_MS, liveOf, LOOKS, runEnded, SETTLE_MS, useLiveBeat, withoutCards } from '~/composables/liveRuns'
import { useRuns, type RunInfo } from '~/composables/useRuns'
import type { Page } from '~/composables/useApi'

export interface LiveCard {
  run: RunInfo
  /** when it was seen to end; 0 while it goes on */
  ended: number
}

const ITEMS = '[data-key]'
const ENTER_MS = 220
const LEAVE_MS = 160
const EASE = 'cubic-bezier(0.16, 1, 0.3, 1)' // --ease-out

export function useLiveRuns(page: {
  /** holds the cards and the history, one above the other: what slides is measured in it */
  board: Ref<HTMLElement | null>
  items: Ref<RunInfo[]>
  total: Ref<number>
  /** the filters in force: an answer for others is dropped */
  query: () => { status?: string; q?: string; offset: number; limit: number }
  on: () => boolean
  held: () => boolean
  /** a card ended (said to a screen reader: the card only changes colour) */
  ended: (run: RunInfo) => void
}) {
  const runsApi = useRuns()
  const cards = shallowRef<LiveCard[]>([])
  const stale = ref(false)
  let waiting: RunInfo[] = [] // running ones not yet let in
  let history: Page<RunInfo> | null = null // read, not yet shown
  const counted = ref(0) // what the pill says
  let readAt = 0
  let turn = 0
  let first = true
  let settleTimer: ReturnType<typeof setTimeout> | undefined
  let settling = false

  const ids = computed(() => new Set(cards.value.map((c) => c.run.id)))
  const shownItems = computed(() => withoutCards(page.items.value, ids.value))
  const going = computed(() => cards.value.filter((c) => !c.ended).length)
  const key = () => JSON.stringify(page.query())

  const patch = (run: RunInfo) => {
    cards.value = cards.value.map((c) => {
      if (c.run.id !== run.id || c.ended) return c
      // the run alone does not carry the names: those of the search stay
      const merged = { ...c.run, ...Object.fromEntries(Object.entries(run).filter(([, v]) => v != null)), progress: run.progress ?? null } as RunInfo
      if (!runEnded(merged.status)) return { run: merged, ended: 0 }
      page.ended(merged)
      return { run: merged, ended: Date.now() }
    })
  }

  async function read(): Promise<number> {
    if (!page.on()) return 0
    let live: RunInfo[]
    try {
      const [started, pending] = await Promise.all([
        runsApi.search({ status: 'STARTED', limit: 20 }),
        runsApi.search({ status: 'PENDING', limit: 20 }),
      ])
      live = liveOf(started.items, pending.items)
      stale.value = false
    } catch (e) {
      stale.value = true // what the cards say may no longer be so
      throw e
    }
    const known = new Map(live.map((r) => [r.id, r]))
    // what the search says of the ones shown (queued → running)
    for (const c of cards.value) {
      const now = known.get(c.run.id)
      if (now && !c.ended && now.status !== c.run.status) patch({ ...now, progress: c.run.progress })
    }
    // the ones no longer in it, and in turn a few of the ones that are: by themselves, reconciled
    const running = cards.value.filter((c) => !c.ended)
    const left = running.filter((c) => !known.has(c.run.id))
    const look = inTurn(running.filter((c) => known.has(c.run.id)), turn)
    turn += LOOKS
    await Promise.all([...left, ...look].map((c) => runsApi.get(c.run.id).then(patch, () => {
      // gone (deleted, or no longer this person's): its card goes with it
      if (!known.has(c.run.id)) cards.value = cards.value.filter((x) => x.run.id !== c.run.id)
    })))
    const fresh = live.filter((r) => !ids.value.has(r.id))
    const changed = left.length > 0 || fresh.length !== waiting.length || fresh.some((r, i) => r.id !== waiting[i]?.id)
      || cards.value.some((c) => c.ended)
    waiting = fresh
    const { offset } = page.query()
    if (offset === 0 && !first && (changed || Date.now() - readAt >= LIVE_IDLE_MS - 500)) {
      const asked = key()
      const { status, q, limit } = page.query()
      const answer = await runsApi.search({ status: status || undefined, q, limit, offset })
      if (asked === key()) { history = answer; readAt = Date.now() }
    }
    await settle()
    first = false
    return live.length
  }

  /** How many would come in: new cards, and new rows of the history. */
  function count(): number {
    const have = new Set([...page.items.value.map((r) => r.id), ...ids.value, ...waiting.map((r) => r.id)])
    const rows = history ? withoutCards(history.items, new Set([...ids.value, ...waiting.map((r) => r.id)])).filter((r) => !have.has(r.id)) : []
    return waiting.length + rows.filter((r) => r.parent_run_id == null).length
  }

  /** Lets in what arrived and sends down what ended; `asked`: by a press on the pill. */
  async function settle(asked = false) {
    clearTimeout(settleTimer)
    if (settling) return
    if (!asked && !first && page.held()) {
      counted.value = count()
      return
    }
    const now = Date.now()
    const done = cards.value.filter((c) => c.ended && (asked || now - c.ended >= SETTLE_MS))
    const early = cards.value.find((c) => c.ended && !done.includes(c))
    if (early) settleTimer = setTimeout(() => settle(), early.ended + SETTLE_MS - now)
    const arriving = waiting.filter((r) => !ids.value.has(r.id))
    const fresh = history
    counted.value = 0
    if (!arriving.length && !done.length && !fresh) return
    settling = true
    const board = page.board.value
    const calm = window.matchMedia('(prefers-reduced-motion: reduce)').matches
    const moves = !!board && !first && !calm
    // one that goes nowhere (the filter leaves it out) closes where it is
    const landing = new Set((fresh?.items ?? page.items.value).map((r) => r.id))
    const closing = done.filter((c) => !landing.has(c.run.id))
    if (moves && closing.length) {
      await Promise.all(closing.map((c) => board!.querySelector(`[data-key="run-${c.run.id}"]`)?.animate(
        [{ opacity: 1 }, { opacity: 0, transform: 'scale(0.98)' }], { duration: LEAVE_MS, easing: 'ease-out', fill: 'forwards' },
      ).finished.catch(() => {}))) // cancelled by another motion: gone all the same
    }
    const before = moves ? spotsOf(board!, ITEMS) : null
    cards.value = [...arriving.map((run) => ({ run, ended: 0 })), ...cards.value.filter((c) => !done.includes(c))]
    waiting = []
    if (fresh) {
      history = null
      page.items.value = fresh.items
      page.total.value = fresh.total
    }
    await nextTick()
    if (board && before) {
      // a card that lands is its row, solid: the list's own fade of a new row is called off
      for (const el of board.querySelectorAll<HTMLElement>(ITEMS)) if (before.has(el.dataset.key!)) el.getAnimations().forEach((x) => x.cancel())
      slideBoard(board, before, null, ITEMS)
      for (const el of board.querySelectorAll<HTMLElement>(ITEMS)) {
        if (before.has(el.dataset.key!)) continue
        const card = el.classList.contains('live-run')
        el.animate([{ opacity: 0, transform: card ? 'translateY(-14px)' : 'none' }, { opacity: 1, transform: 'none' }], { duration: ENTER_MS, easing: EASE })
      }
    } else if (board && calm && !first) {
      for (const run of arriving) board.querySelector(`[data-key="run-${run.id}"]`)?.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 150 })
    }
    settling = false
  }

  const { beat } = useLiveBeat(read)
  // other filters: what was read for the ones before is not shown
  watch(key, () => { history = null; counted.value = 0; readAt = Date.now() })
  watch(page.on, (on) => { if (on) void beat() })

  return { cards, going, shownItems, stale, counted, settle }
}
