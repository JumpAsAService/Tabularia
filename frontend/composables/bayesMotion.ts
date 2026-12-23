// What moves on the canvas of a Bayesian model and in the program beside it, worked out on plain data
// (components/bayes/BayesCanvas.vue, BayesCodePanel.vue).
import type { BayesFlowNode, BayesPoint } from '~/composables/bayesCanvasModel'

export interface BayesSlide { id: string, from: BayesPoint, to: BayesPoint }

/**
 * Where each node that changes place starts from, seen from the box it is in NOW: a node's position is
 * relative to its box, so one that goes into another box, or whose box grows to the left, would start
 * from the wrong place. `was`: where they are drawn, in canvas coordinates. `born`: a copy starts from
 * the node it is a copy of. What does not move on the canvas is left out.
 */
export function bayesSlideFrom (was: ReadonlyMap<string, BayesPoint>, next: readonly BayesFlowNode[], born: { id: string, from: string } | null = null): BayesSlide[] {
  const start = (id: string) => was.get(born?.id === id ? born.from : id)
  const out: BayesSlide[] = []
  for (const n of next) {
    const at = start(n.id)
    const box = n.parentNode ? start(n.parentNode) : { x: 0, y: 0 }
    if (!at || !box) continue
    const from = { x: at.x - box.x, y: at.y - box.y }
    if (Math.abs(from.x - n.position.x) >= 1 || Math.abs(from.y - n.position.y) >= 1) out.push({ id: n.id, from, to: { ...n.position } })
  }
  return out
}

/** The nodes and the boxes that are not what they were, the new ones included. */
export function bayesChanged (was: { nodes: { id: string }[], plates: { id: string }[] }, is: { nodes: { id: string }[], plates: { id: string }[] }): string[] {
  const before = new Map([...was.plates, ...was.nodes].map(n => [n.id, JSON.stringify(n)]))
  return [...is.plates, ...is.nodes].filter(n => before.get(n.id) !== JSON.stringify(n)).map(n => n.id)
}

/** A longer program is not compared: the time goes with the square of its lines. */
const MOST_LINES = 1200

/** The lines of a program (from 1) that the one before did not have, in the order they stand. */
export function linesAdded (was: string, is: string): number[] {
  const a = was.split('\n')
  const b = is.split('\n')
  if (a.length > MOST_LINES || b.length > MOST_LINES) return []
  // the longest run of lines the two have in common, in order: what is left of the new one is new
  const w = b.length + 1
  const common = new Uint16Array((a.length + 1) * w)
  for (let i = a.length - 1; i >= 0; i--) {
    for (let j = b.length - 1; j >= 0; j--) {
      common[i * w + j] = a[i] === b[j] ? common[(i + 1) * w + j + 1]! + 1 : Math.max(common[(i + 1) * w + j]!, common[i * w + j + 1]!)
    }
  }
  const out: number[] = []
  let i = 0
  for (let j = 0; j < b.length;) {
    if (i < a.length && a[i] === b[j]) { i++; j++ } else if (i < a.length && common[(i + 1) * w + j]! >= common[i * w + j + 1]!) i++
    else { if (b[j]!.trim()) out.push(j + 1); j++ }
  }
  return out
}
