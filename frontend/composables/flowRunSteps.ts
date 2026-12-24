// Where a run of the flow is, told on the canvas: which node each of its runs is, and which part of
// the canvas belongs to a step. Pure: runs, nodes and edges in, what is known out. What is not known
// stays unsaid: a step no node answers to, or that two nodes answer to, is no step here.
//
// A run of the server's (an orchestration) leaves one run for each step, in its order, one at a time.
// A script, a container and a model write the id of their node in it; an Output and a refresh do not:
// they are told by what they write or read, when one node alone does.
import type { RunInfo } from '~/composables/useRuns'

export type RunStepState = 'queued' | 'work' | 'done' | 'failed'
export interface RunStep {
  state: RunStepState
  /** the run that says so */
  run: number
  /** on the page's clock (performance.now): the run's own seconds, counted by the server */
  since: number
  /** read so far while it works, written once it is done; null: nobody counts them */
  rows: number | null
  error?: string
  /** the node it stopped at, when the engine names one before this */
  at?: string
}
export type RunSteps = ReadonlyMap<string, RunStep>

export interface RunStepNode { id: string; type?: string; parentNode?: string; data?: any }
export interface RunStepEdge { id: string; source: string; target: string; sourceHandle?: string | null; targetHandle?: string | null }

/** The steps that hand on a table of their own: what follows starts from there. */
const PRODUCERS = new Set(['script', 'container', 'model', 'model_predict', 'bayes_model'])

function read(json: string | null | undefined): any {
  try { return json ? JSON.parse(json) : null } catch { return null }
}
const text = (v: unknown) => String(v ?? '').trim()
/** The one of these that `same`, when it is one; a list of one is it already. */
function only(list: RunStepNode[], same: (d: any) => boolean): string | null {
  const found = list.length > 1 ? list.filter((n) => same(n.data ?? {})) : list
  return found.length === 1 ? found[0]!.id : null
}

const ofAnother = (run: RunInfo, flow: number | null) => run.flow_id != null && run.flow_id !== flow

/** The node of the canvas a run is the step of. `flow`: the flow on the canvas. */
export function nodeOfRun(run: RunInfo, nodes: RunStepNode[], flow: number | null): string | null {
  const one = (found: RunStepNode[]) => (found.length === 1 ? found[0]!.id : null)
  // a step of the flow another one runs: here it is «Run flow», whatever its own node is called
  if (ofAnother(run, flow)) return one(nodes.filter((n) => n.type === 'runflow' && Number(n.data?.flowId) === run.flow_id))
  const told = read(run.script)?.node_id
  if (told != null) return nodes.find((n) => n.id === String(told))?.id ?? null
  if (run.kind === 'ingest') return one(nodes.filter((n) => n.type === 'refresh' && run.datasource_id != null && Number(n.data?.datasourceId) === run.datasource_id))
  if (run.kind !== 'flow') return null
  const outputs = (type: string) => nodes.filter((n) => n.type === 'output' && (n.data?.destType ?? 'datasource') === type)
  const to = read(run.destination)
  if (to?.type === 'database') return only(outputs('database'), (d) => text(d.table) === text(to.table) && (to.connection_id == null || d.connectionId === to.connection_id))
  if (to?.type === 's3') return only(outputs('s3'), (d) => text(d.s3Key) === text(to.key) && (!text(d.s3Bucket) || text(d.s3Bucket) === text(to.bucket)))
  if (to?.type === 'sftp') return only(outputs('sftp'), (d) => text(d.sftpFileName) === text(to.file_name) && text(d.sftpFolder) === text(to.folder))
  if (run.email) { const mail = read(run.email); return only(outputs('email'), (d) => text(d.emailSubject) === text(mail?.subject)) }
  return run.publish_name ? only(outputs('datasource'), (d) => text(d.name) === text(run.publish_name)) : null
}

const ended = (status: string) => status === 'SUCCESS' || status === 'FAILURE'

/** What one run says of its step; `was`: what was known of it, whose clock goes on. */
export function stepOf(run: Pick<RunInfo, 'id' | 'status' | 'rows_written' | 'error' | 'progress'>, now: number, was?: RunStep): RunStep {
  const same = was?.run === run.id ? was : undefined
  const told = run.progress ? now - run.progress.seconds * 1000 : now
  // the server counts whole seconds: the clock already going is not moved back and forth by them
  const since = same && Math.abs(same.since - told) < 1500 ? same.since : same && !run.progress ? same.since : told
  if (run.status === 'SUCCESS') return { state: 'done', run: run.id, since, rows: run.rows_written ?? null }
  if (run.status === 'FAILURE') return { state: 'failed', run: run.id, since, rows: null, error: run.error ?? '' }
  // what waits in the queue has another clock than what works
  if (run.status === 'PENDING') return { state: 'queued', run: run.id, since, rows: null }
  return { state: 'work', run: run.id, since: same?.state === 'queued' && !run.progress ? now : since, rows: run.progress?.rows ?? same?.rows ?? null }
}

/**
 * What the runs under an orchestration say of the canvas, over what was known already (a page of the
 * history may no longer hold the first steps). `lost`: something is at work and no node answers to it.
 */
export function stepsOf(runs: RunInfo[], nodes: RunStepNode[], flow: number | null, now: number, was: RunSteps = new Map()): { steps: Map<string, RunStep>; lost: boolean } {
  const steps = new Map(was)
  const inOrder = [...runs].sort((a, b) => a.id - b.id)
  const at = inOrder.map((r) => nodeOfRun(r, nodes, flow))
  let lost = false
  const others = new Map<string, RunStep[]>()
  inOrder.forEach((run, i) => {
    const id = at[i]
    if (!id) { if (!ended(run.status)) lost = true; return }
    const step = stepOf(run, now, steps.get(id))
    // «Run flow» is as many runs as the other flow has steps: it is over once another node comes after
    if (ofAnother(run, flow)) {
      const all = [...(others.get(id) ?? []), step]
      others.set(id, all)
      const over = at.slice(i + 1).some((next) => next && next !== id)
      const broken = all.find((s) => s.state === 'failed')
      steps.set(id, { state: broken ? 'failed' : over ? 'done' : 'work', run: run.id, since: was.get(id)?.since ?? Math.min(...all.map((s) => s.since)), rows: null, error: broken?.error })
      return
    }
    const held = steps.get(id)
    if (!held || held.run === run.id) steps.set(id, step) // one run each: a second one is somebody else's
  })
  return { steps, lost }
}

/** What a step reads, up to the steps that hand it a table of their own: the nodes, and the edges that bring it in.
    `whole`: everything that had to be over for it to start, those steps and the sequence before it included. */
export function stepPart(nodes: RunStepNode[], edges: RunStepEdge[], id: string, whole = false): { nodes: Set<string>; edges: Set<string> } {
  const byId = new Map(nodes.map((n) => [n.id, n]))
  const into = new Map<string, RunStepEdge[]>()
  for (const e of edges) if (whole || e.targetHandle !== 'seq-in') into.set(e.target, [...(into.get(e.target) ?? []), e])
  const inside = new Map<string, string[]>()
  for (const n of nodes) if (n.parentNode) inside.set(n.parentNode, [...(inside.get(n.parentNode) ?? []), n.id])
  const part = { nodes: new Set<string>(), edges: new Set<string>() }
  const queue = [id]
  while (queue.length) {
    const cur = queue.shift()!
    const node = byId.get(cur)
    if (!node || part.nodes.has(cur)) continue
    if (!whole && cur !== id && PRODUCERS.has(node.type ?? '')) continue // a step of its own, that has its own light
    part.nodes.add(cur)
    for (const e of into.get(cur) ?? []) { part.edges.add(e.id); queue.push(e.source) }
    if (node.parentNode) queue.push(node.parentNode)
    queue.push(...(inside.get(cur) ?? [])) // a loop's body works with its loop
  }
  return part
}
