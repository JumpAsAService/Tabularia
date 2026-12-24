// The strip of steps over the table (components/ChainStrip.vue): the one road from a source to the
// flow's end that goes through the step on screen. Pure: nodes and edges in, the steps out.
import { chainNeighbour, type ChainEdge, type ChainNode } from '~/composables/flowChain'

export interface StripStep {
  id: string
  /** what else enters it, and what else reads it: the roads that leave the strip here, the next one first */
  before: string[]
  after: string[]
}

/**
 * The steps before and after `id`, in order. At a fork the road is the one already on the strip
 * (`kept`), so that going along it never changes it; else the left input, and the nearest in height
 * of the steps after, as the keys that walk the flow do (flowChain.ts).
 */
export function chainAlong(nodes: ChainNode[], edges: ChainEdge[], id: string, kept: readonly string[] = []): StripStep[] {
  const byId = new Map(nodes.map((n) => [n.id, n]))
  if (!byId.has(id)) return []
  const data = edges.filter((e) => e.targetHandle !== 'seq-in' && e.sourceHandle !== 'seq-out' && byId.has(e.source) && byId.has(e.target))
  const into = new Map<string, string[]>()
  const out = new Map<string, string[]>()
  const put = (m: Map<string, string[]>, at: string, to: string) => {
    const l = m.get(at)
    if (!l) m.set(at, [to])
    else if (!l.includes(to)) l.push(to)
  }
  for (const e of data) { put(into, e.target, e.source); put(out, e.source, e.target) }
  const inputs = (n: string) => into.get(n) ?? (byId.get(n)?.parentNode ? [byId.get(n)!.parentNode!] : [])
  const outputs = (n: string) => out.get(n) ?? []

  const holds = kept.includes(id) && !outputs(kept.at(-1)!).length
    && kept.every((n, i) => byId.has(n) && (i ? inputs(n).includes(kept[i - 1]!) : !inputs(n).length))
  let line: string[]
  if (holds) line = [...kept]
  else {
    line = [id]
    const was = new Set(kept)
    const go = (way: 'upstream' | 'downstream', from: string) =>
      (way === 'upstream' ? inputs(from) : outputs(from)).find((n) => was.has(n)) ?? chainNeighbour(nodes, data, from, way)
    for (let n = go('upstream', id); n && !line.includes(n); n = go('upstream', n)) line.unshift(n)
    for (let n = go('downstream', id); n && !line.includes(n); n = go('downstream', n)) line.push(n)
  }
  // from the one on the strip on, round: pressed again and again a fork shows all its roads
  const others = (all: string[], on: string | undefined) => {
    const k = all.indexOf(on ?? '')
    return k < 0 ? [] : [...all.slice(k + 1), ...all.slice(0, k)]
  }
  return line.map((n, i) => ({ id: n, before: others(inputs(n), line[i - 1]), after: others(outputs(n), line[i + 1]) }))
}

/** The nearest to `at` first, the step after before the step before: where one goes next. */
export function nearestFirst(ids: readonly string[], at: string): string[] {
  const i = ids.indexOf(at)
  if (i < 0) return [...ids]
  const near: string[] = []
  for (let d = 1; d < ids.length; d++) for (const j of [i + d, i - d]) if (ids[j]) near.push(ids[j]!)
  return near
}

/** Past the border between two steps by this much before the next one is taken: a still finger does not go back and forth. */
const NOTCH = 3
/** The step under `x` of a drag that is on step `on`; `boxes` are the steps' [left, right], in order. */
export function stepUnder(x: number, boxes: readonly (readonly [number, number])[], on = -1): number {
  if (!boxes.length) return -1
  const border = (i: number) => (boxes[i]![1] + boxes[i + 1]![0]) / 2 // between i and i + 1
  let at = 0
  while (at < boxes.length - 1 && x > border(at)) at++
  if (at === on + 1 && on >= 0 && x < border(on) + NOTCH) return on
  if (at === on - 1 && x > border(at) - NOTCH) return on
  return at
}

/** Names shorter than this say nothing: the icons alone are clearer (the step on screen keeps its own). */
export const LEAST_NAME = 38
/** The widest a name may be for all of them to fit in `room`: only the long ones are cut. 0: they do not fit. */
export function nameCap(widths: readonly number[], room: number): number {
  let left = room
  const short = [...widths].sort((a, b) => a - b)
  for (const [i, w] of short.entries()) {
    const each = left / (short.length - i)
    if (w > each) return each >= LEAST_NAME ? Math.floor(each) : 0
    left -= w
  }
  return Infinity
}
