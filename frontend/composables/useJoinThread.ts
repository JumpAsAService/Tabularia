// A join drawn by hand on the semantic model's canvas, whole: a thread pulled from a column, the tables
// that cannot take it back and the columns of the same name lit, the row under the pointer that holds it,
// and what letting it go there does. As the flow editor's thread (useFlowLink.ts), but here every column
// has a handle on each side and a join turns by itself, so what is aimed at is a row of a card: a dot of
// nine pixels is three of them when the whole model is in view.
//
// Vue Flow says when it starts and ends and where the pointer is. What is lit is said on the elements in
// `data-thread`: Vue writes their classes again when it likes, and never touches an attribute it does not know.
// Not in `data-link`, the flow editor's: one of its rules (LinkThread.vue) ends in `> :not(circle)`, and with it
// what is under each element that is marked has its style worked out again, here a card with all its rows.
import { onBeforeUnmount, shallowRef, watch, type Ref } from 'vue'
import type { VueFlowStore } from '@vue-flow/core'
import { handleId, parseHandle, type ConnectEnd, type ConnectRefusal } from '~/composables/semanticCanvas'
import { canvasTables, type SmModel, type SmPoint } from '~/composables/semanticDesign'
import { dropSays, refusalSays, threadPlan, type ThreadSays } from '~/composables/semanticThread'
import { reducedMotion } from '~/composables/useNodeSlide'

/** `hand`: it follows the pointer; `back`: it goes back where it came from. */
export type ThreadPhase = '' | 'hand' | 'back'
/** What the pointer is on: a card, a row of it. `takes`: letting go there joins the two. */
export interface ThreadAim { table: string | null; column: string | null; takes: boolean; says: ThreadSays | null }
type Side = 'l' | 'r'
export type ThreadEnd = SmPoint & { side: Side; row: string }

const NOWHERE: ThreadAim = { table: null, column: null, takes: false, says: null }
/** A press that moves less than this, in pixels of the screen, is a click on the handle. */
const PULL_PX = 4
/** The dots of the other rows go faint little by little, but for a diagram of so many: a change of colour each,
 * at every frame, costs the thread its first ones. */
const SOFT_DOTS = 120
/** What of a card can be under the pointer: a row, a line of its head, else the card. */
const PARTS = '.col[data-column], .smn-head, .smn-ds, .smn-loose, .vue-flow__node'

export function useJoinThread(flow: VueFlowStore, root: Ref<HTMLElement | null>, act: {
  model: () => SmModel
  /** The thread is taken: what was going on on the canvas is over. */
  begin: () => void
  link: (from: ConnectEnd, to: ConnectEnd) => void
}) {
  const phase = shallowRef<ThreadPhase>('')
  const from = shallowRef<ConnectEnd & { side: Side } | null>(null)
  const start = shallowRef<SmPoint>({ x: 0, y: 0 }) // the end that stays
  const loose = shallowRef<SmPoint>({ x: 0, y: 0 }) // the pointer, on the canvas
  const aim = shallowRef<ThreadAim>(NOWHERE)
  const spot = shallowRef<ThreadEnd | null>(null) // the dot of the row that holds it

  let plan = new Map<string, ConnectRefusal | null>()
  let marked: HTMLElement[] = []
  let part: HTMLElement | null = null // of a card, under the pointer
  let box: DOMRect | null = null
  let last: SmPoint | null = null // the pointer, from the canvas' corner
  let hand: SmPoint | null = null // the same as the browser says it: on a handle, Vue Flow says the handle's place
  let went = 0 // how far it got, in pixels of the screen
  let pressed = false // between Vue Flow's start and its end, whatever became of the thread
  let keys: AbortController | null = null

  const nodeEl = (table: string) => root.value?.querySelector<HTMLElement>(`.vue-flow__node[data-id="${CSS.escape(table)}"]`)
  function mark(el: HTMLElement, as: string) {
    el.dataset.thread = as
    marked.push(el)
  }
  /** Once, as it leaves: who cannot take it, and the columns of its name in the others. */
  function light({ table, column }: ConnectEnd) {
    for (const el of root.value?.querySelectorAll<HTMLElement>('.vue-flow__node[data-id]') ?? []) {
      const id = el.dataset.id!
      if (id === table) continue
      const takes = plan.get(id) === null
      mark(el, takes ? 'ok' : 'no')
      if (takes) for (const row of el.querySelectorAll<HTMLElement>('.col[data-column]')) if (row.dataset.column === column) mark(row, 'hint')
    }
    // an attribute, not a class: a class that changes here has the style of all that is on the canvas worked out again
    const dots = root.value?.querySelectorAll('.col .vue-flow__handle').length ?? 0
    if (root.value) root.value.dataset.linking = dots > SOFT_DOTS ? '' : 'soft'
  }
  /** The cursor over a card, and a row's buttons that step back, are said on that part alone: a cursor goes down
   * to all that is inside, and on every card it is the style of the whole canvas. */
  function point(under: Element | null, no: boolean) {
    const now = under?.closest<HTMLElement>(PARTS) ?? null
    if (now === part) return
    delete part?.dataset.under
    part = now
    if (now) now.dataset.under = no ? 'no' : ''
  }
  function unlight() {
    point(null, false)
    for (const el of marked) delete el.dataset.thread
    marked = []
    delete root.value?.dataset.linking
  }

  /** Where a handle is on the canvas, as Vue Flow last read it. */
  function handleAt(table: string, column: string, side: Side): SmPoint | null {
    const n = flow.findNode(table)
    const h = n?.handleBounds.source?.find((x) => x.id === handleId(side, column))
    return n && h ? { x: n.computedPosition.x + h.x + h.width / 2, y: n.computedPosition.y + h.y + h.height / 2 } : null
  }
  const middle = (table: string) => { const n = flow.findNode(table); return n ? n.computedPosition.x + n.dimensions.width / 2 : 0 }

  /** The row that holds the thread, and the join it takes the place of. */
  function hold(as: 'aim' | null) {
    const { table, column, says } = aim.value
    if (!table || column === null) return
    const row = [...(nodeEl(table)?.querySelectorAll<HTMLElement>('.col[data-column]') ?? [])].find((r) => r.dataset.column === column)
    if (row && as) mark(row, as)
    else if (row && column === from.value?.column) row.dataset.thread = 'hint'
    else if (row) delete row.dataset.thread
    if (!says?.gives) return
    for (const e of flow.getEdges.value) {
      if (e.target !== says.gives) continue
      const el = root.value?.querySelector<HTMLElement>(`.vue-flow__edge[data-id="${CSS.escape(e.id)}"]`)
      if (el && as) mark(el, 'out')
      else if (el) delete el.dataset.thread
    }
  }

  function follow() {
    const f = from.value
    if (phase.value !== 'hand' || !f || !last || !box || Number.isNaN(last.x)) return
    const { x, y, zoom } = flow.viewport.value
    loose.value = { x: (last.x - x) / zoom, y: (last.y - y) / zoom }
    const near = went < PULL_PX
    went = Math.max(went, Math.hypot(loose.value.x - start.value.x, loose.value.y - start.value.y) * zoom)
    if (went < PULL_PX) return
    if (near) light(f)
    const under = document.elementFromPoint(box.left + last.x, box.top + last.y)
    const on = under && root.value?.contains(under) ? under : null
    const table = on?.closest<HTMLElement>('.vue-flow__node')?.dataset.id ?? null
    const column = on?.closest<HTMLElement>('.col[data-column]')?.dataset.column ?? null
    point(on, table !== null && !!plan.get(table))
    if (table === aim.value.table && column === aim.value.column) return
    if (aim.value.takes) hold(null)
    aim.value = aimAt(f, table, column)
    if (aim.value.takes) hold('aim')
    place()
  }
  function aimAt(f: ConnectEnd, table: string | null, column: string | null): ThreadAim {
    if (table === null) return NOWHERE
    if (table === f.table) return { table, column, takes: false, says: column === f.column ? null : refusalSays('same', f.table, table) }
    const why = plan.get(table)
    if (why) return { table, column, takes: false, says: refusalSays(why, f.table, table) }
    if (column === null) return { table, column, takes: false, says: { key: 'semanticDesigner.connectColumns', params: {}, no: false } }
    const says = dropSays(act.model(), f, { table, column })
    return { table, column, takes: !says?.no, says }
  }
  /** The held end is at the row's dot, on the side the thread comes from. */
  function place() {
    const { table, column, takes } = aim.value
    const f = from.value
    if (!takes || !f || table === null || column === null) { spot.value = null; return }
    const side: Side = middle(table) >= middle(f.table) ? 'l' : 'r'
    const at = handleAt(table, column, side)
    spot.value = at && { ...at, side, row: `${table}\n${column}` }
  }

  function done() {
    keys?.abort()
    keys = null
    unlight()
    phase.value = ''
    from.value = null
    aim.value = NOWHERE
    spot.value = null
  }
  /** It goes back where it came from (SmJoinThread.vue draws it, and says when it is there). */
  function back() {
    if (phase.value !== 'hand') return
    if (went < PULL_PX || reducedMotion() || document.hidden) return done()
    keys?.abort()
    unlight()
    phase.value = 'back'
  }

  flow.onConnectStart(({ nodeId, handleId: handle }) => {
    pressed = true
    const h = parseHandle(handle)
    if (!nodeId || !h || h.column === null) return
    done()
    act.begin()
    const at = handleAt(nodeId, h.column, h.side)
    if (!at) return
    box = root.value?.querySelector('.vue-flow')?.getBoundingClientRect() ?? null
    plan = threadPlan(act.model(), nodeId)
    last = hand = null
    went = 0
    from.value = { table: nodeId, column: h.column, side: h.side }
    start.value = loose.value = at
    phase.value = 'hand'
    // Esc gives it up, with the button still down: letting go then does nothing
    keys = new AbortController()
    window.addEventListener('keydown', (e) => {
      if (e.key !== 'Escape') return
      e.preventDefault()
      e.stopPropagation()
      back()
    }, { capture: true, signal: keys.signal })
    const at0 = box
    window.addEventListener('pointermove', (e) => { hand = at0 && { x: e.clientX - at0.left, y: e.clientY - at0.top } }, { capture: true, passive: true, signal: keys.signal })
    // a touch the browser takes for a scroll: only Vue Flow knows where it is
    window.addEventListener('pointercancel', () => { hand = null }, { capture: true, signal: keys.signal })
  })
  // the view goes on by itself with the pointer still at the border: it is on something else then
  watch([flow.connectionPosition, flow.viewport], ([pos]) => { if (phase.value === 'hand') { last = hand ?? pos; follow() } })
  flow.onConnectEnd(() => {
    pressed = false
    // the click the browser makes of a drag would leave what is chosen: a drag is no click, given up or not
    if (went > 6 || phase.value !== 'hand') {
      const spare = (e: MouseEvent) => { e.stopPropagation(); e.preventDefault() }
      window.addEventListener('click', spare, { capture: true, once: true })
      setTimeout(() => window.removeEventListener('click', spare, { capture: true }))
    }
    const { table, column, takes } = aim.value
    const f = from.value
    if (phase.value !== 'hand' || !f || !takes || table === null || column === null) return back()
    done()
    act.link({ table: f.table, column: f.column }, { table, column })
  })

  /** A card has scrolled: the thread's ends go with their rows, and another row may be under the pointer. */
  function rowsMoved() {
    const f = from.value
    if (phase.value !== 'hand' || !f) return
    start.value = handleAt(f.table, f.column, f.side) ?? start.value
    follow()
    place()
  }

  // The model has changed under it (a question answered, a datasource that comes): who can take it, and what it
  // is on, are worked out again. Its own table gone, it is over.
  watch(act.model, (m) => {
    const f = from.value
    if (phase.value !== 'hand' || !f) return
    if (!canvasTables(m).some((x) => x.alias === f.table)) return done()
    plan = threadPlan(m, f.table)
    if (went < PULL_PX) return
    unlight()
    light(f)
    aim.value = NOWHERE
    follow()
    place()
  }, { flush: 'post' })

  onBeforeUnmount(done)
  return { phase, from, start, loose, aim, spot, done, rowsMoved, pressed: () => pressed }
}
export type JoinThread = ReturnType<typeof useJoinThread>
