// Which deletions keep their question. Without it only what nothing else leans on: the answer must
// be certain, so where the app cannot know who uses an object, it asks.
import type { DependentType } from '~/composables/exploreList'

/** What is known of who uses an object: how many of each kind, or why that is not known. */
export type Deps = 'loading' | 'failed' | 'untracked' | 'shared' | Partial<Record<DependentType, number>>
/** Somebody does. */
export const isUsed = (d: Deps | null | undefined) => d === 'shared' || (!!d && typeof d === 'object' && Object.values(d).some((n) => n))
/** Somebody does, or nobody can tell (null: no answer in time). */
export const mayBeUsed = (d: Deps | null) => d === null || d === 'failed' || isUsed(d)

export interface DeleteFacts {
  kind: string
  /** the object as listed: its schedule, its published version, its state */
  raw?: Record<string, any> | null
}

export function alwaysAsks({ kind, raw }: DeleteFacts): boolean {
  // a folder holds things; a connection feeds them; a datasource is read by reports, dashboards
  // and views that the lineage graph does not see
  if (kind === 'folder' || kind === 'connection' || kind === 'datasource') return true
  if (raw?.run_schedule || raw?.refresh_schedule) return true
  // answering other systems, or reading a topic, or used by whoever asks it questions
  if (kind === 'dataapi' || kind === 'stream') return raw?.state !== 'draft'
  if (kind === 'semantic') return raw?.published_version != null
  if (kind === 'bayes') return !!raw?.uses
  return false
}

/** What the share links of a report or a dashboard say: one that opens, or may again, is somebody
 *  outside who leans on it; and only who manages the folder is told of them. */
export function sharedOut(s: { can_manage: boolean; links: { state: string }[] }): 'shared' | 'failed' | 'untracked' {
  if (!s.can_manage) return 'failed'
  return s.links.some((l) => l.state !== 'expired' && l.state !== 'revoked') ? 'shared' : 'untracked'
}

// ── Who has to wait for the deletions, and what calls one off ──

/** What a write takes for itself that an object waiting to be deleted may still hold: a name
 *  (that one's deletion is sent first), or one the server picks or reads (all of them are). */
export function nameTaken(method: string | undefined, path: string, body: unknown): string | true | null {
  const m = (method ?? 'GET').toUpperCase()
  if (m !== 'POST' && m !== 'PUT' && m !== 'PATCH') return null
  if (/\/(duplicate|import|restore)(\?|$)/.test(path)) return true
  const name = typeof FormData !== 'undefined' && body instanceof FormData ? body.get('name') : (body as { name?: unknown } | null)?.name
  return typeof name === 'string' && name.trim() ? name.trim() : null
}

/** Filled by composables/pendingDelete.ts, awaited by the API layer before such a write. */
export const waitingDeletes: { send?: (name: string | true) => Promise<unknown> } = {}

const PAGES: Record<string, [string, string][]> = {
  flow: [['/editor', 'flow']], group: [['/flow-group', 'id']], view: [['/viewer', 'view']], script: [['/script', 'id']],
  sql: [['/sql-script', 'id']], bayes: [['/bayes-model', 'id']], notebook: [['/notebook', 'id']],
  report: [['/report', 'id'], ['/report-design', 'id']], dashboard: [['/dashboard', 'id'], ['/dashboard-design', 'id']],
  dataapi: [['/data-api', 'id']], stream: [['/stream-consumer', 'id']],
}

/** Whether the address is the page of that object: going there calls its deletion off. */
export function opensObject(address: string, kind: string, id: number): boolean {
  const url = new URL(address, 'http://here')
  if (kind === 'semantic') return url.pathname === `/semantic-models/${id}` || url.pathname.startsWith(`/semantic-models/${id}/`)
  return (PAGES[kind] ?? []).some(([path, param]) => url.pathname === path && url.searchParams.get(param) === String(id))
}

/** How long a Delete waits to know who uses the object before it asks, without knowing yet. */
export const ASK_AFTER_MS = 800
