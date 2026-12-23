// Which node of the canvas a run stopped at. The engine names the step by its place and its kind,
// «Error in step 3 of the chain ('filter'): …» (backend/app/engine/exceptions.py, OperationError),
// and a place is counted within one chain: the right side of a join and the body of a loop have
// theirs. So a node is told only when ONE node of what led to the run's end answers to both the
// place and the kind; when two do, or the error names no step, there is no node to point at.
import type { Edge, Node } from '@vue-flow/core'
import { buildIncoming, devSampleOperation, sourceFilterOperations } from '~/composables/useFlowModel'
import { upstreamEdgeIds } from '~/composables/flowChain'

const STEP = /Error in step (\d+) of the chain \('([^']+)'\)/

export function failedStep(error: string | null | undefined): { place: number; kind: string } | null {
  const m = STEP.exec(error ?? '')
  return m ? { place: Number(m[1]) - 1, kind: m[2]! } : null
}

const isStep = (n: Node) => n.type === 'operation' || n.type === 'foreach'

/** `ends`: the nodes the run had to reach (its Output, or the last step of a flow without one). */
export function failedNodeId(nodes: Node[], edges: Edge[], ends: string[], error: string | null | undefined): string | null {
  const step = failedStep(error)
  if (!step) return null
  const byId = new Map(nodes.map((n) => [n.id, n]))
  const chain = nodes.map((n) => ({ id: n.id, position: n.position, parentNode: n.parentNode }))
  const links = edges.map((e) => ({ id: e.id, source: e.source, target: e.target, sourceHandle: e.sourceHandle, targetHandle: e.targetHandle }))
  const led = new Set(ends)
  for (const end of ends) {
    const along = upstreamEdgeIds(chain, links, end)
    for (const e of edges) if (along.has(e.id)) { led.add(e.source); led.add(e.target) }
  }
  // the nodes of a loop's body lead to its end through their container
  for (const n of nodes) if (n.parentNode && led.has(n.parentNode)) led.add(n.id)

  const incoming = buildIncoming(edges)
  /** How many operations come before this node in its own chain, the source's filters and sample included. */
  const placeOf = (id: string): number => {
    let before = 0
    const seen = new Set([id])
    let cur = incoming.get(id)?.left
    while (cur && !seen.has(cur)) {
      seen.add(cur)
      const node = byId.get(cur)
      if (!node) break
      if (node.type === 'source') return before + sourceFilterOperations(node.data).length + (devSampleOperation(node.data) ? 1 : 0)
      if (!isStep(node)) break // a Script or a model: what follows reads its result, from the start
      before++
      cur = incoming.get(cur)?.left
    }
    return before
  }
  const found = nodes.filter((n) => led.has(n.id) && isStep(n) && n.data?.opType === step.kind && placeOf(n.id) === step.place)
  return found.length === 1 ? found[0]!.id : null
}
