// A step put into a link of the flow by taking it there, and a step taken out with its neighbours
// joined again: which links may take it, which one is under it, what the removal comes to.
//
// Pure. The links are looked at once, as the step is taken in hand (`spliceEdges`, `spliceLine`); while
// it is dragged only their points are read. What putting it in comes to is the chain's own rule
// (`planStep` in flowChain.ts), the same as for a step that comes from the palette.
import { FLOW_STEP_X, type ChainEdge, type ChainNode } from '~/composables/flowChain'
import { isSequenceHandle, linkCircle, type LinkEdge, type LinkPoint } from '~/composables/flowLinks'

export interface SpliceBox extends LinkPoint { width: number; height: number }
export interface SpliceLine { id: string; points: LinkPoint[] }

/** What reads one table and gives another. A loop is a box to put steps in, not a step to put in a link. */
const STEPS = new Set(['operation', 'script', 'container', 'model', 'model_predict', 'bayes_model'])
const isSequence = (e: ChainEdge) => isSequenceHandle(e.targetHandle) || isSequenceHandle(e.sourceHandle)
const inputOf = (e: ChainEdge) => e.targetHandle || 'left'

/** The links a step already on the canvas may go into: none when it is linked itself. Never across a loop's border. */
export function spliceEdges(nodes: ChainNode[], edges: ChainEdge[], id: string): string[] {
  const me = nodes.find((n) => n.id === id)
  const data = edges.filter((e) => !isSequence(e))
  if (!me || !STEPS.has(me.type ?? '') || data.some((e) => e.source === id || e.target === id)) return []
  const space = new Map(nodes.map((n) => [n.id, n.parentNode]))
  const ordered = edges.length > data.length && edges.some((e) => e.source === id || e.target === id)
  return data
    .filter((e) => space.has(e.source) && space.get(e.source) === me.parentNode)
    // the order of execution alone can still make it turn in a circle
    .filter((e) => !ordered || !(linkCircle(nodes, edges as LinkEdge[], e.source, true).has(id) || linkCircle(nodes, edges as LinkEdge[], e.target, false).has(id)))
    .map((e) => e.id)
}

/** The points of a link as it is drawn (its `d`, one cubic curve), about `gap` apart. */
export function spliceLine(d: string, gap = 12): LinkPoint[] {
  const n = (d.match(/-?\d*\.?\d+(?:e-?\d+)?/gi) ?? []).map(Number)
  if (n.length < 8) return []
  const [x0, y0, x1, y1, x2, y2, x3, y3] = n as [number, number, number, number, number, number, number, number]
  const long = Math.hypot(x1 - x0, y1 - y0) + Math.hypot(x2 - x1, y2 - y1) + Math.hypot(x3 - x2, y3 - y2)
  const steps = Math.max(4, Math.min(120, Math.ceil(long / gap)))
  return Array.from({ length: steps + 1 }, (_, i) => {
    const t = i / steps
    const u = 1 - t
    const [a, b, c, e] = [u * u * u, 3 * u * u * t, 3 * u * t * t, t * t * t]
    return { x: a * x0 + b * x1 + c * x2 + e * x3, y: a * y0 + b * y1 + c * y2 + e * y3 }
  })
}

/** How far inside its border a link must pass for a step to be on it, and how far outside it may be before the step has left it. */
const INSIDE = 10
const OUTSIDE = 12

/** The link under the box: of several, the one nearest to its middle; the one it is on already (`held`) is let go late. */
export function spliceUnder(lines: SpliceLine[], box: SpliceBox, held: string | null = null): { id: string; at: LinkPoint } | null {
  const middle = { x: box.x + box.width / 2, y: box.y + box.height / 2 }
  let best: { id: string; at: LinkPoint } | null = null
  let least = Infinity
  for (const line of lines) {
    const by = line.id === held ? -OUTSIDE : Math.min(INSIDE, box.width / 4, box.height / 4)
    for (const p of line.points) {
      const [dx, dy] = [Math.abs(p.x - middle.x), Math.abs(p.y - middle.y)]
      if (dx > box.width / 2 - by || dy > box.height / 2 - by) continue
      const far = Math.hypot(dx / box.width, dy / box.height) - (line.id === held ? 0.15 : 0)
      if (far < least) { least = far; best = { id: line.id, at: p } }
    }
  }
  return best
}

export interface SpliceOut {
  from: string
  to: string[]
  addEdges: ChainEdge[]
  /** what follows closes the gap, when there is nothing in the way */
  moves: { id: string; x: number; y: number }[]
}

/**
 * The two sides of a step that can be joined without it: the table it reads on its main input, and the
 * steps that read it on theirs. Null when there is no such pair: a step at one end of the flow, a loop,
 * and a step that gives a join or a union its second table (which of the two was meant is not known).
 */
export function spliceSides(node: { id: string; type?: string } | undefined, edges: ChainEdge[]): { into: ChainEdge; outs: ChainEdge[] } | null {
  if (!node || !STEPS.has(node.type ?? '')) return null
  const data = edges.filter((e) => !isSequence(e))
  const into = data.find((e) => e.target === node.id && inputOf(e) === 'left')
  const outs = data.filter((e) => e.source === node.id)
  return into && outs.length && outs.every((e) => inputOf(e) === 'left') ? { into, outs } : null
}

const WIDE = 170
const TALL = 70
const AIR = 40

/** The plan of taking `id` out: its neighbours joined, the rest one step back where the step was. */
export function spliceOut(nodes: ChainNode[], edges: ChainEdge[], id: string): SpliceOut | null {
  const me = nodes.find((n) => n.id === id)
  const sides = spliceSides(me, edges)
  if (!me || !sides) return null
  const { into, outs } = sides
  const plan: SpliceOut = {
    from: into.source, to: outs.map((e) => e.target), moves: [],
    addEdges: outs.map((e) => ({ id: `e-${into.source}-left-${e.target}`, source: into.source, target: e.target, sourceHandle: into.sourceHandle, targetHandle: e.targetHandle })),
  }
  const data = edges.filter((e) => !isSequence(e))
  const at = new Map(nodes.map((n) => [n.id, n]))
  const after = new Set<string>()
  for (const queue = [...plan.to]; queue.length;) {
    const n = queue.pop()!
    if (after.has(n)) continue
    after.add(n)
    for (const e of data) if (e.source === n) queue.push(e.target)
  }
  const near = plan.to.map((t) => at.get(t)!)
  if (near.some((n) => !n || n.parentNode !== me.parentNode)) return plan
  // the first of them comes to stand where the step was; one that stood further than a step keeps its distance
  const back = Math.min(Math.max(FLOW_STEP_X, (me.width ?? WIDE) + 60), ...near.map((n) => n.position.x - me.position.x))
  if (back < AIR) return plan
  const moved = nodes.filter((n) => after.has(n.id) && n.parentNode === me.parentNode)
  const still = nodes.filter((n) => n.id !== id && n.parentNode === me.parentNode && !after.has(n.id) && n.type !== 'comment')
  const box = (n: ChainNode, by = 0) => ({ l: n.position.x - by, r: n.position.x - by + (n.width || WIDE), t: n.position.y, b: n.position.y + (n.height || TALL) })
  const blocked = moved.some((m) => {
    const b = box(m, back)
    // it would come to stand on another node, or before one it reads
    if (still.some((s) => { const o = box(s); return b.l < o.r && b.r > o.l && b.t < o.b && b.b > o.t })) return true
    return [...data.filter((e) => e.target === m.id && e.source !== id), ...plan.addEdges.filter((e) => e.target === m.id)]
      .some((e) => { const s = at.get(e.source); return !!s && !after.has(s.id) && s.parentNode === m.parentNode && b.l < box(s).r + AIR })
  })
  if (!blocked) plan.moves = moved.map((m) => ({ id: m.id, x: m.position.x - back, y: m.position.y }))
  return plan
}
