// Explore's list (components/ProjectBrowser.vue): the decisions that do not need Vue, kept
// here so they are tested without a browser (tests/explore-list.test.mjs).

/**
 * What the list area shows. The folder tree and the open folder's lists arrive separately:
 * until BOTH are in, an empty list is not news, it is a list still on its way (before, the
 * top level said «No folders yet» for the moment the tree took to arrive).
 */
export type ListState = 'loading' | 'empty' | 'nomatch' | 'rows'

export function listState(o: { treeLoaded: boolean; folderLoading: boolean; total: number; visible: number }): ListState {
  if (!o.treeLoaded || o.folderLoading) return 'loading'
  if (!o.total) return 'empty'
  return o.visible ? 'rows' : 'nomatch'
}

/**
 * A row's commands, in ONE order for every kind (only what applies is shown): first what
 * belongs to the kind, then what every object has, Delete last and apart. The menu («⋯»,
 * right click, Shift+F10) shows them all; the row itself keeps at most its kind's main one.
 */
export type RowAction = 'history' | 'refresh' | 'contract' | 'editConnection' | 'favourite' | 'rename' | 'duplicate' | 'exportJson' | 'move' | 'delete'
export const ROW_ACTION_ORDER: readonly RowAction[] = ['history', 'refresh', 'contract', 'editConnection', 'favourite', 'rename', 'duplicate', 'exportJson', 'move', 'delete']
const GROUP_OF: Record<RowAction, number> = { history: 0, refresh: 0, contract: 0, editConnection: 0, favourite: 0, rename: 1, duplicate: 1, exportJson: 1, move: 1, delete: 2 }

export interface RowFacts {
  kind: string
  /** a flow this person cannot open: no command at all */
  locked?: boolean
  /** a personal folder its person may not move nor delete */
  fixedFolder?: boolean
  /** a datasource imported from a database (its snapshot can be refreshed) */
  dbDatasource?: boolean
  /** a flow that comes from Git: it is renamed, moved and deleted in the repository */
  gitManaged?: boolean
}

function applies(a: RowAction, r: RowFacts): boolean {
  switch (a) {
    case 'history': return r.kind === 'flow'
    case 'refresh': return r.kind === 'datasource' && !!r.dbDatasource
    case 'contract': return r.kind === 'datasource'
    case 'editConnection': return r.kind === 'connection'
    // pinned to the person's home page (the Favourites widget): the objects, not folders nor connections
    // (nor the Bayesian models nor the semantic models: the home page's favourites do not know them yet)
    case 'favourite': return r.kind !== 'folder' && r.kind !== 'connection' && r.kind !== 'bayes' && r.kind !== 'semantic' && r.kind !== 'stream'
    case 'rename': return r.kind !== 'connection' && !r.gitManaged
    // (nor a stream consumer: it is not copied, and keeps to its folder)
    case 'duplicate': return r.kind !== 'folder' && r.kind !== 'stream'
    // the flow, or the semantic model, as a JSON file, to import it elsewhere
    case 'exportJson': return r.kind === 'flow' || r.kind === 'semantic'
    case 'move': return !(r.kind === 'folder' && r.fixedFolder) && !r.gitManaged && r.kind !== 'stream'
    case 'delete': return !(r.kind === 'folder' && r.fixedFolder) && !r.gitManaged
  }
}

/** The commands of a row, in order, each with whether a separator goes above it. */
export function rowActions(r: RowFacts): { id: RowAction; sep: boolean }[] {
  if (r.locked) return []
  const out: { id: RowAction; sep: boolean }[] = []
  for (const a of ROW_ACTION_ORDER) {
    if (!applies(a, r)) continue
    const prev = out[out.length - 1]
    out.push({ id: a, sep: !!prev && GROUP_OF[prev.id] !== GROUP_OF[a] })
  }
  return out
}

/** The one command the row shows by itself, beside «⋯»: its kind's main one, if any. */
export function primaryAction(r: RowFacts): RowAction | null {
  if (r.locked) return null
  if (r.kind === 'flow') return 'history'
  if (r.kind === 'datasource' && r.dbDatasource) return 'refresh'
  return null
}

/**
 * Explore's keys, outside the text fields: `/` the filter, ↑ ↓ the active row, Home and End
 * (or Ctrl/⌘+↑ ↓) the first and the last, Enter opens it, Backspace or Alt+↑ the parent
 * folder, F2 or `r` renames, Shift+F10, the Menu key or `m` its commands, Del (or
 * Ctrl/⌘+Backspace) deletes after the dialog, `h` a flow's run history, `n` the «New» menu;
 * `x` picks the row, Shift+X all from the last one picked to this one, Esc lets them go.
 * Every action has a way with no function key and no Home, End, Del nor Menu key: a Mac has
 * none of them, and a laptop's function keys are often its media keys. No other chord with
 * Ctrl or ⌘ (the browser's own win), none with Alt and a letter (on a Mac it types a
 * character); Enter on a button or a link is the control's own (it opens the same thing).
 */
export type KeyCommand =
  | 'filter' | 'next' | 'prev' | 'first' | 'last' | 'open' | 'up' | 'rename' | 'menu' | 'delete' | 'history' | 'new'
  | 'pick' | 'pickTo' | 'unpick'

export function keyCommand(k: {
  key: string
  altKey?: boolean
  ctrlKey?: boolean
  metaKey?: boolean
  shiftKey?: boolean
  /** the focus is in a text field (input, textarea, select, contenteditable) */
  inField?: boolean
  /** the focus is on a button or a link, which answers Enter by itself */
  onControl?: boolean
}): KeyCommand | null {
  if (k.inField) return null
  if (k.ctrlKey || k.metaKey) {
    if (k.altKey || k.shiftKey) return null
    if (k.key === 'ArrowUp') return 'first'
    if (k.key === 'ArrowDown') return 'last'
    if (k.key === 'Backspace') return 'delete'
    return null
  }
  if (k.key === 'ArrowUp' && k.altKey) return 'up'
  if (k.altKey) return null
  switch (k.key) {
    case '/': return 'filter'
    case 'ArrowDown': return 'next'
    case 'ArrowUp': return 'prev'
    case 'Home': return 'first'
    case 'End': return 'last'
    case 'Enter': return k.onControl ? null : 'open'
    case 'Backspace': return 'up'
    case 'Delete': return 'delete'
    case 'F2': return 'rename'
    case 'F10': return k.shiftKey ? 'menu' : null
    case 'ContextMenu': return 'menu'
    case 'Escape': return 'unpick'
    case 'x': case 'X': return k.shiftKey ? 'pickTo' : 'pick'
  }
  if (k.shiftKey) return null
  switch (k.key) {
    case 'r': return 'rename'
    case 'm': return 'menu'
    case 'h': return 'history'
    case 'n': return 'new'
  }
  return null
}

/** The row index after ↑ or ↓ from `at` (-1 = none yet), held at the ends. */
export function stepRow(at: number, count: number, dir: 1 | -1): number {
  if (!count) return -1
  if (at < 0) return dir > 0 ? 0 : count - 1
  return Math.min(count - 1, Math.max(0, at + dir))
}

/**
 * What uses an object, from the lineage graph around it (GET /lineage, one hop): who reads
 * it or imports from it (its edges out, `read` and `ingest`), and who runs or refreshes it
 * (its edges in, `orchestrate` and `refresh`). What it publishes or writes does not depend
 * on it. Counted by kind; the nodes this person may not open count too (they would break
 * just the same). Only the kinds the graph tracks: flows, datasources, connections, scripts,
 * SQL scripts, notebooks, flow groups, data APIs and semantic models — not reports, dashboards nor views.
 */
export const DEPENDENT_TYPES = ['flow', 'flow_group', 'datasource', 'sql_script', 'script', 'notebook', 'data_api', 'semantic_model'] as const
export type DependentType = typeof DEPENDENT_TYPES[number]

export function dependentsOf(
  graph: { edges: { source: string; target: string; kind: string }[]; nodes: { id: string; type: string }[] },
  center: string,
): Partial<Record<DependentType, number>> {
  const typeOf = new Map(graph.nodes.map((n) => [n.id, n.type]))
  const seen = new Set<string>()
  for (const e of graph.edges) {
    if (e.source === center && (e.kind === 'read' || e.kind === 'ingest')) seen.add(e.target)
    if (e.target === center && (e.kind === 'orchestrate' || e.kind === 'refresh')) seen.add(e.source)
  }
  seen.delete(center)
  const out: Partial<Record<DependentType, number>> = {}
  for (const id of seen) {
    const t = typeOf.get(id) as DependentType | undefined
    if (t && (DEPENDENT_TYPES as readonly string[]).includes(t)) out[t] = (out[t] ?? 0) + 1
  }
  return out
}

/** The lineage graph's name for an Explore kind; null for the kinds it does not track. */
export function lineageType(kind: string): 'flow' | 'datasource' | 'connection' | 'script' | 'sql' | 'notebook' | 'group' | 'dataapi' | 'semantic' | null {
  return (['flow', 'datasource', 'connection', 'script', 'sql', 'notebook', 'group', 'dataapi', 'semantic'] as const).find((k) => k === kind) ?? null
}

// ── The top level's start band: «Recent» and «Failed runs (24h)» ─────────────────────

/** An object of GET /explore/recent. */
export interface RecentItem { kind: string; id: number; name: string; project_id: number; at: string | null }

/** Where an object opens: the same pages as its row (a datasource: the Viewer). */
export function objectTarget(kind: string, id: number): string {
  switch (kind) {
    case 'flow': return `/editor?flow=${id}`
    case 'group': return `/flow-group?id=${id}`
    case 'datasource': return `/viewer?ds=${id}`
    case 'view': return `/viewer?view=${id}`
    case 'script': return `/script?id=${id}`
    case 'sql': return `/sql-script?id=${id}`
    case 'bayes': return `/bayes-model?id=${id}`
    case 'semantic': return `/semantic-models/${id}`
    case 'notebook': return `/notebook?id=${id}`
    case 'report': return `/report?id=${id}`
    case 'dashboard': return `/dashboard?id=${id}`
    case 'dataapi': return `/data-api?id=${id}`
    case 'stream': return `/stream-consumer?id=${id}`
  }
  return '/'
}

interface RunLike {
  status: string
  started_at: string | null
  finished_at: string | null
  flow_id: number | null
  flow_group_id?: number | null
  sql_script_id?: number | null
}

/** The failed runs that ended (or began) within `hours` of `now`, newest first as given. */
export function failedWithin<T extends RunLike>(runs: T[], now: number, hours = 24): T[] {
  const since = now - hours * 3600_000
  const at = (s: string | null) => (s ? Date.parse(/[zZ]|[+-]\d\d:?\d\d$/.test(s) ? s : `${s}Z`) : NaN)
  return runs.filter((r) => r.status === 'FAILURE' && (at(r.finished_at) >= since || at(r.started_at) >= since))
}

/** Where a failed run leads: what ran it, or the Runs page. */
export function runTarget(r: RunLike): string {
  if (r.flow_group_id) return `/flow-group?id=${r.flow_group_id}`
  if (r.sql_script_id) return `/sql-script?id=${r.sql_script_id}`
  if (r.flow_id) return `/editor?flow=${r.flow_id}`
  return '/runs'
}
