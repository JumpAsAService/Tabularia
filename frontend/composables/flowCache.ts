// What this tab keeps of the flow editor from one visit to the next, so a flow opened again is as
// it was left: the canvas, where one was looking, the node chosen, and the previews already seen.
//
// A flow is a document people save: the copy kept here is only ever a picture. It is drawn at once
// and nothing of it can be changed or saved until the server says it is still the one
// (composables/flowOpening.ts). A preview is kept by what it is of: engine, file and steps. Every
// file has a key of its own, written once (a refreshed datasource, a script run again have a new
// one), so a preview of data that has changed is never found again.
//
// In memory, for one person: a reload, a sign-out or another person in the tab empties it
// (composables/useAuth.ts), and so does a flow that turns out to be closed to them.
import { Recent } from '~/composables/previewGrid'
import type { ColumnInfo, HistogramResult, PreviewResult, ProfileResult, TopValuesResult } from '~/composables/useApi'
import type { DatasourceInfo } from '~/composables/useDatasources'
import type { FlowDetail } from '~/composables/useFlows'
import type { NodeStats } from '~/composables/useNodeStats'
import type { ScriptOutputs } from '~/composables/useScripting'

/** How long a preview, its count and its profile are shown again without asking. */
export const PREVIEW_MEMO_MS = 10 * 60 * 1000
/** Flows whose canvas is kept, the one opened longest ago forgotten first. */
const FLOWS = 12

export interface FlowKept {
  /** as the server gave it last */
  flow: FlowDetail
  view: { x: number; y: number; zoom: number }
  selected: string | null
  outputs: ScriptOutputs
  /** what was known of the nodes: left out when the canvas was left with changes that were not saved */
  columns?: Record<string, ColumnInfo[]>
  stats?: Record<string, NodeStats>
  cached?: string[]
}

function blank() {
  return {
    flows: new Recent<FlowKept>(FLOWS),
    previews: new Recent<{ at: number; res: PreviewResult }>(40),
    counts: new Recent<{ at: number; rows: number; over: boolean }>(120),
    profiles: new Recent<{ at: number; res: ProfileResult }>(60),
    tops: new Recent<{ at: number; res: TopValuesResult | HistogramResult }>(120),
    /** the palette and the catalog as last read: the first picture of a canvas opened again */
    operations: [] as string[],
    datasources: [] as DatasourceInfo[],
  }
}
let memory = blank()

/** Taken once by an editor as it opens: after `forgetEditorMemory` what it still writes is no one's. */
export const editorMemory = () => memory
export function forgetEditorMemory() {
  memory = blank()
  asked.clear()
}

export const previewFresh = <V extends { at: number }>(e: V | undefined, now = Date.now()): V | undefined =>
  e && now - e.at < PREVIEW_MEMO_MS ? e : undefined

// ── the flow asked at the click, before its page is there ──
/** An answer asked longer ago than this is not the flow «as it is now» any more. */
const AHEAD_MS = 4000
const asked = new Map<number, { run: Promise<FlowDetail>; at: number }>()

export function askFlowAhead(id: number, read: () => Promise<FlowDetail>, now = Date.now()) {
  const going = asked.get(id)
  if (going && now - going.at < AHEAD_MS) return
  const run = read()
  run.catch(() => { /* said by the editor, which is given the same answer */ })
  asked.set(id, { run, at: now })
}

/** The flow asked at the click, once; or asked now. */
export function takeFlow(id: number, read: () => Promise<FlowDetail>, now = Date.now()): Promise<FlowDetail> {
  const going = asked.get(id)
  asked.delete(id)
  return going && now - going.at < AHEAD_MS ? going.run : read()
}

// ── what is different between two versions of a canvas ──
interface FlatNode { id: string; type?: string; parentNode?: string; position: { x: number; y: number }; data?: unknown; style?: unknown }
interface FlatEdge { source: string; target: string; sourceHandle?: string | null; targetHandle?: string | null }
interface Flat { nodes?: FlatNode[]; edges?: FlatEdge[] }

export interface FlowChanges {
  /** nodes that are new, set otherwise, somewhere else or linked otherwise */
  touched: string[]
  /** the nodes that moved, with where they were */
  moved: { id: string; from: { x: number; y: number }; to: { x: number; y: number } }[]
}

export function flowChanges(before: string, after: string): FlowChanges {
  const read = (s: string): Flat => { try { return JSON.parse(s || '{}') } catch { return {} } }
  const a = read(before)
  const b = read(after)
  const was = new Map((a.nodes ?? []).map((n) => [n.id, n]))
  const entering = (f: Flat) => {
    const into = new Map<string, string[]>()
    for (const e of f.edges ?? []) into.set(e.target, [...(into.get(e.target) ?? []), `${e.source}|${e.sourceHandle ?? ''}|${e.targetHandle ?? ''}`])
    return (id: string) => (into.get(id) ?? []).sort().join()
  }
  const linkedBefore = entering(a)
  const linkedNow = entering(b)
  const same = (x: FlatNode, y: FlatNode) =>
    x.type === y.type && x.parentNode === y.parentNode && JSON.stringify([x.data, x.style]) === JSON.stringify([y.data, y.style])
  const out: FlowChanges = { touched: [], moved: [] }
  for (const n of b.nodes ?? []) {
    const old = was.get(n.id)
    const moved = !!old && old.parentNode === n.parentNode && (old.position.x !== n.position.x || old.position.y !== n.position.y)
    if (moved) out.moved.push({ id: n.id, from: { ...old.position }, to: { ...n.position } })
    if (!old || moved || !same(old, n) || linkedBefore(n.id) !== linkedNow(n.id)) out.touched.push(n.id)
  }
  return out
}
