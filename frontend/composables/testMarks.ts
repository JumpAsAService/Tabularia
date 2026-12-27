// What a round of tests says of the nodes it checked (components/ui/TestMarks.vue draws it,
// useTestMarks.ts keeps it). Rules only, no Vue: the tests load this file as it is.
import type { TestOutcome } from '~/composables/useFlows'

export interface AskedTest { id: number; node: string }
/** A test that has answered. `part`: what it read of the flow, as it was then. */
export interface ToldTest extends AskedTest { outcome: TestOutcome; part: string }

export interface TestMark {
  node: string
  /** `asked`: some of its tests are still to answer */
  state: 'asked' | 'passed' | 'failed'
  /** the tests that failed, in the order they were told */
  failed: ToldTest[]
  /** how many tests of this node are known */
  of: number
}

/** One sign for each node, however many tests check it: failed as soon as one is, once all have answered. */
export function testMarks(told: Iterable<ToldTest>, asked: Iterable<AskedTest>): TestMark[] {
  const by = new Map<string, TestMark>()
  const of = (node: string) => {
    let mark = by.get(node)
    if (!mark) by.set(node, (mark = { node, state: 'passed', failed: [], of: 0 }))
    return mark
  }
  const waiting = new Set<number>()
  for (const x of asked) {
    waiting.add(x.id)
    const mark = of(x.node)
    mark.of++
    mark.state = 'asked'
  }
  for (const x of told) {
    if (waiting.has(x.id)) continue // asked again: what it said before is no longer the answer
    const mark = of(x.node)
    mark.of++
    if (x.outcome.passed) continue
    mark.failed.push(x)
    if (mark.state === 'passed') mark.state = 'failed'
  }
  return [...by.values()].sort((a, b) => (a.node < b.node ? -1 : 1)) // each keeps its place, whoever answers first
}

interface CanvasNode { id: string; type?: string; data?: unknown; parentNode?: string }
interface CanvasEdge { source: string; target: string; sourceHandle?: string | null; targetHandle?: string | null }
export interface CanvasRead { nodes: CanvasNode[]; edges: CanvasEdge[] }

export function readTested(definition: string | null): CanvasRead | null {
  if (!definition) return null
  try {
    const d = JSON.parse(definition)
    return Array.isArray(d?.nodes) && Array.isArray(d?.edges) ? d : null
  } catch { return null }
}

/**
 * What the outcome of a test on `id` depends on, as one string: the node, all that comes before it (a
 * loop with its body) and how they are linked. Not where they stand: a node moved is the same node.
 * Null: the node is not there.
 */
export function testedPart(canvas: CanvasRead | null, id: string): string | null {
  const byId = new Map(canvas?.nodes.map((n) => [n.id, n]))
  if (!canvas || !byId.has(id)) return null
  const seen = new Set<string>()
  const links: string[] = []
  const queue = [id]
  while (queue.length) {
    const cur = queue.shift()!
    if (seen.has(cur) || !byId.has(cur)) continue
    seen.add(cur)
    for (const e of canvas.edges) {
      if (e.target !== cur || e.targetHandle === 'seq-in' || e.sourceHandle === 'seq-out') continue
      links.push(`${e.source} ${e.sourceHandle ?? ''} ${e.targetHandle ?? 'left'} ${cur}`)
      queue.push(e.source)
    }
    const box = byId.get(cur)!.parentNode
    if (box) queue.push(box)
    for (const n of canvas.nodes) if (n.parentNode === cur) queue.push(n.id)
  }
  return JSON.stringify([[...seen].sort().map((n) => { const { type, data, parentNode } = byId.get(n)!; return [n, type, data, parentNode] }), links.sort()])
}
