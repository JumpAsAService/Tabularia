// A step taken over a link of the flow, before it is let go: the link opens around it and what follows
// makes room, and closes again when the hand goes on. The same for a step already on the canvas and
// for one that comes from the palette. The rules are in flowSplice.ts and flowChain.ts; the two
// threads are drawn by components/edges/SpliceThread.vue.
//
// The links are looked at ONCE, as the step is taken: what is under the hand is asked of points kept
// in memory, and of the links where they were. Those that open move with the nodes that make room, and
// asked again as they are they would slip from under the step that opened them.
import { onBeforeUnmount, shallowRef, type Ref } from 'vue'
import type { VueFlowStore } from '@vue-flow/core'
import type { StepPlan } from '~/composables/flowChain'
import { spliceEdges, spliceLine, spliceUnder, type SpliceBox, type SpliceLine } from '~/composables/flowSplice'
import type { LinkPoint } from '~/composables/flowLinks'

/** What the palette is dragging, which a drag does not say before it is let go (OpSidebar.vue). */
export const spliceKind = shallowRef<string | null>(null)

/** A hand crossing the canvas opens nothing on its way: it has to be over the link this long. */
const REST_MS = 90
/** How long the two threads take to open, and to close. */
export const SPLICE_MS = 130

export interface SpliceOpen { edge: string; at: LinkPoint; /** where the step's two ends are, on the canvas */ into: LinkPoint; out: LinkPoint; /** the place it will take, when it is not on the canvas yet */ slot?: SpliceBox }

export function useFlowSplice(flow: VueFlowStore, root: Ref<HTMLElement | null>, act: {
  /** What putting the step there comes to: `id` where it is, or a new one let go at `at` (canvas). */
  plan: (edge: string, id: string | null, at: LinkPoint) => StepPlan | null
  /** What follows makes room for it; null: it goes back. */
  aside: (plan: StepPlan | null) => void
}) {
  const open = shallowRef<SpliceOpen | null>(null)
  let id: string | null = null
  let lines: SpliceLine[] = []
  let under: string | null = null // the link the step is over, open or about to be
  let away: Set<string> | null = null // the links it lay on when it was taken: it has to leave them first
  let taken = 0
  let box: SpliceBox | null = null
  let rest: ReturnType<typeof setTimeout> | undefined
  let marked: HTMLElement[] = []

  const edgeEl = (e: string) => root.value?.querySelector<HTMLElement>(`.vue-flow__edge[data-id="${CSS.escape(e)}"]`)
  const nodeEl = (n: string) => root.value?.querySelector<HTMLElement>(`.vue-flow__node[data-id="${CSS.escape(n)}"]`)
  function mark(el: HTMLElement | null | undefined, as: string) { if (el) { el.dataset.splice = as; marked.push(el) } }
  function unmark() { for (const el of marked) delete el.dataset.splice; marked = [] }

  /** A step is in the hand: `node`, that lies on `at`, or one of the palette. */
  function take(node: string | null, at: SpliceBox | null = null) {
    drop()
    const nodes = flow.getNodes.value.map((n) => ({ id: n.id, type: n.type, position: n.position, parentNode: n.parentNode }))
    const edges = flow.getEdges.value
    const may = node ? spliceEdges(nodes, edges, node) : edges.filter((e) => e.targetHandle !== 'seq-in').map((e) => e.id)
    if (!may.length) return
    id = node
    away = node ? new Set() : null
    const turn = ++taken
    // a slide that ended as the step was taken is drawn by the next frame
    requestAnimationFrame(() => {
      if (turn !== taken) return
      lines = may.map((e) => ({ id: e, points: spliceLine(edgeEl(e)?.querySelector('.vue-flow__edge-path')?.getAttribute('d') ?? '') }))
      if (away && at) for (const l of lines) if (spliceUnder([l], at)) away.add(l.id)
    })
  }

  /** The step in the hand is here now (null: over something that is not a link). */
  function over(now: SpliceBox | null) {
    box = now
    if (!lines.length) return
    if (away) for (const e of away) if (!now || !spliceUnder(lines.filter((l) => l.id === e), now, e)) away.delete(e)
    const met = now && spliceUnder(away?.size ? lines.filter((l) => !away!.has(l.id)) : lines, now, under)
    if (met?.id !== (under ?? undefined)) {
      clearTimeout(rest)
      if (open.value) close()
      under = met?.id ?? null
      if (met) rest = setTimeout(() => show(met.id, met.at), REST_MS)
    }
    if (open.value) follow()
  }
  function show(edge: string, at: LinkPoint) {
    if (under !== edge || !box) return
    const plan = act.plan(edge, id, middle(box))
    if (!plan) return
    place = id ? null : { plan, from: middle(box) }
    mark(edgeEl(edge), 'open')
    if (id) mark(nodeEl(id), 'in')
    open.value = { edge, at, into: at, out: at }
    follow()
    act.aside(plan)
  }
  const middle = (b: SpliceBox) => ({ x: b.x + b.width / 2, y: b.y + b.height / 2 })
  // the plan is made once for each link. With room, the place it gives is the hand's own and goes with it
  let place: { plan: StepPlan; from: LinkPoint } | null = null
  /** The two ends the threads go to: the step's own handles, or the sides of the place kept for it. */
  function follow() {
    const o = open.value
    if (!o || !box) return
    const n = id ? flow.findNode(id) : undefined
    if (n) {
      const end = (type: 'source' | 'target', h: string) => {
        const b = n.handleBounds?.[type]?.find((x) => x.id === h)
        return b ? { x: box!.x + b.x + b.width / 2, y: box!.y + b.y + b.height / 2 } : box!
      }
      open.value = { ...o, into: end('target', 'left'), out: end('source', 'out') }
      return
    }
    if (!place) return
    const outer = place.plan.parentNode ? flow.findNode(place.plan.parentNode)?.computedPosition : undefined
    const at = { x: place.plan.position.x + (outer?.x ?? 0), y: place.plan.position.y + (outer?.y ?? 0) }
    const hand = middle(box)
    const loose = Math.abs(at.x - place.from.x) < 1 && Math.abs(at.y - place.from.y) < 1
    const slot = { ...(loose ? hand : at), width: 170, height: 64 }
    open.value = { ...o, slot, into: { x: slot.x, y: slot.y + slot.height / 2 }, out: { x: slot.x + slot.width, y: slot.y + slot.height / 2 } }
  }
  function close() {
    unmark()
    open.value = null
    act.aside(null)
  }
  /** Let go: the link it is over, if any, whether it has had the time to open or not. What made room stays there for who puts the step in. */
  function drop(): string | null {
    const met = under
    clearTimeout(rest)
    unmark()
    taken++
    open.value = null
    under = id = away = box = place = null
    lines = []
    return met
  }
  function cancel() {
    const was = open.value
    drop()
    if (was) act.aside(null)
  }

  onBeforeUnmount(drop)
  return { open, take, over, drop, cancel, taken: () => lines.length > 0 }
}
