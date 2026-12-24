// The editor's head start. The flow is asked at the click, while its page is still being put up
// (the middleware of pages/editor.vue), and what the lists said of it a moment ago, its name, its
// engine, whether it is published, is in the bar at once.
import { askFlowAhead } from '~/composables/flowCache'
import { opensAnotherFlow } from '~/composables/editorAddress'
import { lastSeen } from '~/composables/lastSeen'
import { seenKey } from '~/composables/usePagedList'
import type { FlowSummary } from '~/composables/useFlows'

type Address = { path: string; query: Record<string, unknown> }

/** Asks for the flow an address leads to. In the browser only, and not for the one already open. */
export function flowAheadOf(to: Address, from: Address) {
  const id = Number(to.query.flow)
  if (import.meta.server || !Number.isInteger(id) || id <= 0) return
  const here = from.path === '/editor' && !useNuxtApp().isHydrating
  if (here && !opensAnotherFlow(to.query, from.query, useState<number | null>('editor.shownFlow', () => null).value)) return
  const flows = useFlows()
  askFlowAhead(id, () => flows.get(id))
}

/** The line of a list that says what this flow is: the list of the flows, or the folder one comes from. */
export function flowSeenInLists(id: number, back?: unknown): FlowSummary | undefined {
  const folder = String(back ?? '').match(/[?&]folder=(\d+)/)?.[1]
  const inFolder = folder ? lastSeen<{ ok: boolean; value?: FlowSummary[] }[]>(`folder ${folder}`)?.[0]?.value : undefined
  return [...(lastSeen<{ items: FlowSummary[] }>(seenKey('flows'))?.items ?? []), ...(Array.isArray(inFolder) ? inFolder : [])].find((f) => f.id === id)
}

/** Runs `job` once the page has nothing better to do. Gives the way to call it off. */
export function whenIdle(job: () => void): () => void {
  if ('requestIdleCallback' in window) {
    const id = window.requestIdleCallback(job, { timeout: 4000 })
    return () => window.cancelIdleCallback(id)
  }
  const timer = setTimeout(job, 1200)
  return () => clearTimeout(timer)
}
