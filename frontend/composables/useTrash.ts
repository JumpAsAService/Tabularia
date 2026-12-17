// The trash (docs/specs/trash-map.md): what was deleted and an administrator can still
// restore. Explore shows a folder's deleted objects under its list, faded; Administration →
// Trash shows them all. Nobody else sees any of it: a deleted object is in no list.
// (`useApiClient` is Nuxt's auto-import: the pure helpers below load in the tests without it.)
import { ref } from 'vue'

/** The kinds the trash keeps, as the gateway names them. */
export type TrashKind =
  | 'flow' | 'flow_group' | 'datasource' | 'connection' | 'saved_view' | 'saved_script' | 'sql_script' | 'notebook'
  | 'report' | 'dashboard' | 'data_api' | 'bayes_model' | 'semantic_model' | 'folder' | 'stream_consumer'

export interface TrashItem {
  id: number
  kind: TrashKind
  object_id: number
  name: string
  /** the folder it was in (a folder's parent); null at the top */
  project_id: number | null
  /** who deleted it: their e-mail then */
  deleted_by: string
  deleted_at: string
  /** when it is gone for good */
  purge_at: string
  kept_rows: number
  kept_bytes: number
}

export interface TrashRestored {
  kind: TrashKind
  object_id: number
  name: string
  project_id: number | null
  /** what it reads that is itself in the trash */
  missing: { kind: TrashKind; object_id: number; name: string }[]
}

const trashDays = ref(0)
let daysAsked = false

/**
 * For how many days a deletion can be taken back: what every confirmation of a deletion says.
 * Read once a session (0 until it is known, and where the trash is off: the confirmations then
 * say what they always did).
 */
export function useTrashDays() {
  if (!daysAsked) {
    daysAsked = true
    useTrash().days().then((d) => { trashDays.value = d.days }, () => { daysAsked = false })
  }
  return trashDays
}

export function useTrash() {
  const { apiFetch } = useApiClient()
  return {
    /** the trash of a folder (`null`: what was deleted at the top), or all of it */
    list: (folder?: number | null) =>
      apiFetch<{ days: number; items: TrashItem[] }>(folder === undefined ? '/trash' : folder === null ? '/trash?top=true' : `/trash?project_id=${folder}`),
    restore: (id: number, name?: string) =>
      apiFetch<TrashRestored>(`/trash/${id}/restore`, { method: 'POST', body: name ? { name } : {} }),
    purge: (id: number) => apiFetch<void>(`/trash/${id}`, { method: 'DELETE' }),
    /** for how many days a deleted object can be restored; 0: the trash is off */
    days: () => apiFetch<{ days: number }>('/trash/days'),
  }
}

// ── pure helpers (tests/trash.test.mjs) ──────────────────────────────────────

/** The kind as Explore's rows name it: its icon and its label are Explore's. */
const EXPLORE_KIND: Record<TrashKind, string> = {
  flow: 'flow', flow_group: 'group', datasource: 'datasource', connection: 'connection', saved_view: 'view',
  saved_script: 'script', sql_script: 'sql', notebook: 'notebook', report: 'report', dashboard: 'dashboard',
  data_api: 'dataapi', bayes_model: 'bayes', semantic_model: 'semantic', folder: 'folder', stream_consumer: 'stream',
}
export const exploreKind = (k: TrashKind): string => EXPLORE_KIND[k] ?? 'flow'

/**
 * The whole days an item has left, counted up: an item with an hour left has «1 day», one whose
 * time has passed (the scheduler takes it within a minute) has 0.
 */
export function daysLeft(purgeAt: string, now: number = Date.now()): number {
  const ms = new Date(purgeAt).getTime() - now
  if (!Number.isFinite(ms) || ms <= 0) return 0
  return Math.ceil(ms / 86_400_000)
}

/** A size for a person: «640 B», «12 kB», «3.4 MB». */
export function keptSize(bytes: number): string {
  if (!(bytes >= 0)) return ''
  if (bytes < 1000) return `${bytes} B`
  const units = ['kB', 'MB', 'GB', 'TB']
  let v = bytes / 1000
  let u = 0
  while (v >= 1000 && u < units.length - 1) { v /= 1000; u++ }
  return `${v >= 100 ? Math.round(v) : Math.round(v * 10) / 10} ${units[u]}`
}

/** The items in the order they are shown: folders first, then by name, as Explore's list. */
export function trashOrder(items: TrashItem[]): TrashItem[] {
  return [...items].sort((a, b) => {
    const fa = a.kind === 'folder' ? 0 : 1
    const fb = b.kind === 'folder' ? 0 : 1
    return fa - fb || a.name.localeCompare(b.name, undefined, { sensitivity: 'base' }) || a.id - b.id
  })
}

/** What the list shows: with the semantic models' preview switched off they are not offered, deleted or not (Explore hides the
 *  live ones), so a deleted one is not either. */
export function trashShown(items: TrashItem[], previewOn: boolean): TrashItem[] {
  return previewOn ? items : items.filter((i) => i.kind !== 'semantic_model')
}

/** The sentence key of a refusal the gateway words in English, for the ones a person meets often. */
export function restoreProblem(detail: string): 'nameTaken' | 'folderInTrash' | 'needsInTrash' | 'folderGone' | 'expired' | null {
  if (/is there now: restore this one under another name/.test(detail)) return 'nameTaken'
  if (/^The folder «.*» it was in is in the trash/.test(detail)) return 'folderInTrash'
  if (/is in the trash: restore it first/.test(detail)) return 'needsInTrash'
  if (/the folder it was in no longer exists/.test(detail)) return 'folderGone'
  if (/its days in the trash have ended/.test(detail)) return 'expired'
  return null
}

/** The name between «…» in a refusal: the folder or the object to restore first. */
export function namedIn(detail: string): string {
  return /«(.*)»/.exec(detail)?.[1] ?? ''
}
