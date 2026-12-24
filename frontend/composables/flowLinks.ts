// Drawing a link by hand on the flow's canvas: where a thread pulled from a handle may end, why it
// may not elsewhere, and what the hand is aiming at.
//
// Pure: the nodes as they stand when the thread is taken, the edges, a point. `linkPlan` is asked
// once, as the gesture starts; `linkAim` at every movement, and only looks things up in it.

export interface LinkPoint { x: number; y: number }
export interface LinkHandle extends LinkPoint { id: string | null; type: 'source' | 'target' }
/** A node as drawn: its box and its handles' centres, all in the canvas' own coordinates. */
export interface LinkNode extends LinkPoint { id: string; type?: string; parentNode?: string; width: number; height: number; handles: LinkHandle[] }
export interface LinkEdge { id: string; source: string; target: string; sourceHandle?: string | null; targetHandle?: string | null }
/** The end that stays: the handle the thread was pulled from, or the far end of the edge being `moving`. */
export interface LinkFrom { node: string; handle: string | null; type: 'source' | 'target'; moving?: string }
/** Why a node takes no thread. `note`: a comment, nothing to say about it. */
export type LinkRefusal = 'cycle' | 'noInput' | 'noOutput' | 'noSequence' | 'loopIn' | 'loopOut' | 'already' | 'note'
/** A handle the thread may end at. `replaces`: the edge that gives way to it; `same`: where the moved edge is already. */
export interface LinkSpot extends LinkPoint { node: string; handle: string | null; replaces: string | null; same?: boolean }
export interface LinkPlan { from: LinkFrom; seq: boolean; spots: LinkSpot[]; refused: Map<string, LinkRefusal>; bodies: LinkNode[] }
export type LinkAim =
  | { kind: 'spot'; spot: LinkSpot }
  | { kind: 'refused'; node: string; why: LinkRefusal }
  | { kind: 'home' } // over the node it comes from: nothing is meant yet
  | { kind: 'void' }

/** Where a box opens beside a node without lying over it, all in the pane's own pixels: after it, else before it, else
 *  under or over it. A pane too small for any of these has it at its edge. */
export function placeBeside(node: LinkPoint & { width: number; height: number }, pane: { width: number; height: number }, size: { width: number; height: number }, gap = 16, edge = 8): LinkPoint {
  const keep = (v: number, room: number, own: number) => Math.max(edge, Math.min(v, room - own - edge))
  const y = keep(node.y, pane.height, size.height)
  const after = node.x + node.width + gap
  if (after + size.width + edge <= pane.width) return { x: Math.max(edge, after), y }
  const before = node.x - gap - size.width
  if (before >= edge) return { x: Math.min(before, pane.width - size.width - edge), y }
  const x = keep(after, pane.width, size.width)
  const under = node.y + node.height + gap
  if (under + size.height + edge <= pane.height) return { x, y: Math.max(edge, under) }
  const over = node.y - gap - size.height
  return { x, y: over >= edge ? over : y }
}

export const isSequenceHandle = (id: string | null | undefined) => id === 'seq-in' || id === 'seq-out'
const isSequenceEdge = (e: LinkEdge) => isSequenceHandle(e.targetHandle) || isSequenceHandle(e.sourceHandle)
const inputOf = (e: LinkEdge) => e.targetHandle || 'left'

/**
 * The nodes that, linked to `id`, would close a circle: what comes before it (`before`: it is the
 * source of the new edge) or after it. Data and order of execution count together. A foreach's body
 * reads what enters the box, and the box gives what comes out of its body: so each node has two
 * sides, and a step of the body is not «before» the step beside it just because both are in there.
 */
export function linkCircle(nodes: { id: string; parentNode?: string }[], edges: LinkEdge[], id: string, before: boolean): Set<string> {
  const parent = new Map(nodes.filter((n) => n.parentNode).map((n) => [n.id, n.parentNode!]))
  const body = new Map<string, string[]>()
  for (const [child, box] of parent) body.set(box, [...(body.get(box) ?? []), child])
  const near = new Map<string, string[]>()
  for (const e of edges) {
    const [at, to] = before ? [e.target, e.source] : [e.source, e.target]
    near.set(at, [...(near.get(at) ?? []), to])
  }
  // `far`: the side the walk comes in by (the output going back, the input going on)
  const seen = new Set<string>()
  const found = new Set<string>()
  const queue: [string, boolean][] = [[id, true]]
  while (queue.length) {
    const [n, far] = queue.pop()!
    const key = `${far ? '+' : '-'}${n}`
    if (seen.has(key)) continue
    seen.add(key)
    if (far) {
      queue.push([n, false])
      for (const c of body.get(n) ?? []) queue.push([c, true])
    } else {
      found.add(n)
      for (const to of near.get(n) ?? []) queue.push([to, true])
      if (parent.has(n)) queue.push([parent.get(n)!, false])
    }
  }
  return found
}

export function linkPlan(nodes: LinkNode[], edges: LinkEdge[], from: LinkFrom): LinkPlan {
  const seq = isSequenceHandle(from.handle)
  const forward = from.type === 'source'
  const box = nodes.find((n) => n.id === from.node)?.parentNode
  const circle = linkCircle(nodes, edges, from.node, forward)
  const moving = edges.find((e) => e.id === from.moving)
  const others = edges.filter((e) => e !== moving)
  const spots: LinkSpot[] = []
  const refused = new Map<string, LinkRefusal>()
  for (const n of nodes) {
    if (n.id === from.node) continue
    const ends = n.handles.filter((h) => h.type !== from.type && isSequenceHandle(h.id) === seq)
    if (!ends.length) {
      refused.set(n.id, n.type === 'comment' ? 'note' : seq ? 'noSequence' : forward ? 'noInput' : 'noOutput')
      continue
    }
    if (circle.has(n.id)) { refused.set(n.id, 'cycle'); continue }
    let why: LinkRefusal | undefined
    for (const h of ends) {
      const made: LinkEdge = forward
        ? { id: '', source: from.node, target: n.id, sourceHandle: from.handle, targetHandle: h.id }
        : { id: '', source: n.id, target: from.node, sourceHandle: h.id, targetHandle: from.handle }
      // a loop's edge is crossed by the loop's own link. The one thing that comes in from outside is
      // the second table of a join of its body: the engine reads it as it is
      const [out, into] = forward ? [box, n.parentNode] : [n.parentNode, box]
      if (!seq && out !== into) {
        if (out) { why = 'loopOut'; continue }
        if (inputOf(made) !== 'right') { why = 'loopIn'; continue }
      }
      const twin = (e: LinkEdge) => e.source === made.source && e.target === made.target && inputOf(e) === inputOf(made) && isSequenceEdge(e) === seq
      if (others.some(twin)) { why = 'already'; continue }
      // an input reads one step; the order of execution takes as many before as there are
      const gives = seq ? undefined : others.find((e) => !isSequenceEdge(e) && e.target === made.target && inputOf(e) === inputOf(made))
      spots.push({ node: n.id, handle: h.id, x: h.x, y: h.y, replaces: gives?.id ?? null, ...(moving && twin(moving) ? { same: true } : {}) })
    }
    if (why && !spots.some((s) => s.node === n.id)) refused.set(n.id, why)
  }
  // what lies on something else is met first: a step before the loop it is in
  const bodies = [...nodes].reverse().sort((a, b) => Number(!!b.parentNode) - Number(!!a.parentNode))
  return { from, seq, spots, refused, bodies }
}

/** A node's box is met a little before its border. */
const BODY_SLACK = 6
/** Between two inputs at the same distance the thread keeps the one it has. */
const HOLD = 6

/**
 * What the thread's free end is aimed at: a handle near enough (`radius`), or the body of a node —
 * its first free input, the main one before the second; with none free the one nearer in height,
 * whose edge gives way.
 */
export function linkAim(plan: LinkPlan, at: LinkPoint, radius: number, held: LinkSpot | null = null): LinkAim {
  const nearest = (spots: LinkSpot[]) => {
    let best: LinkSpot | null = null
    let least = radius
    for (const s of spots) {
      const far = Math.hypot(s.x - at.x, s.y - at.y) - (held && s.node === held.node && s.handle === held.handle ? HOLD : 0)
      if (far <= least) { best = s; least = far }
    }
    return best
  }
  const over = plan.bodies.filter((n) => at.x >= n.x - BODY_SLACK && at.x <= n.x + n.width + BODY_SLACK && at.y >= n.y - BODY_SLACK && at.y <= n.y + n.height + BODY_SLACK)
  const start = plan.bodies.find((n) => n.id === plan.from.node)
  // from inside a loop, the rest of its box is empty canvas; and so is a comment, for everybody
  const met = over.filter((n) => n.id !== start?.parentNode && plan.refused.get(n.id) !== 'note')
  if (met[0]?.id === plan.from.node) return { kind: 'home' }
  // the first one met answers, for good or ill: a step of a loop is not the loop
  const own = met[0] ? plan.spots.filter((s) => s.node === met[0]!.id) : []
  if (own.length) {
    const spot = nearest(own) ?? own.find((s) => !s.replaces) ?? own.reduce((a, b) => (Math.abs(b.y - at.y) < Math.abs(a.y - at.y) ? b : a))
    return { kind: 'spot', spot }
  }
  const near = nearest(plan.spots)
  if (near && !met.length) return { kind: 'spot', spot: near }
  if (met.length) return { kind: 'refused', node: met[0]!.id, why: plan.refused.get(met[0]!.id) ?? 'already' }
  return { kind: 'void' }
}

/** The two ends of the edge a thread makes, whichever end it was pulled from. */
export function linkEnds(from: LinkFrom, spot: { node: string; handle: string | null }) {
  const [a, b] = from.type === 'source' ? [from, spot] : [spot, from]
  return { source: a.node, sourceHandle: a.handle, target: b.node, targetHandle: b.handle }
}

/** The edges that give way to a new one: an input reads one step, the order of execution takes any number of them. */
export function linkReplaces(edges: LinkEdge[], made: { source: string; target: string; sourceHandle?: string | null; targetHandle?: string | null }): string[] {
  const seq = isSequenceHandle(made.targetHandle)
  return edges.filter((e) => e.target === made.target && inputOf(e) === (made.targetHandle || 'left') && (!seq || e.source === made.source)).map((e) => e.id)
}

/** How far (in pixels of the screen) a thread goes before letting it go in the void means a new step there. */
export const LINK_STEP_PX = 40
