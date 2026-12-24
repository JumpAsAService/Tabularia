// Flow groups: a grid of steps kept in a folder like a flow. Each step is a row of
// cells run at the same time (a flow to run, a database datasource to refresh, a
// SQL script's datasource to write, a datasource kept in parts to compact, an incremental one to read whole again…); the
// rows run in order, and the first failed step stops the group.
//
// The gateway checks every cell when the grid is saved and again when it runs;
// `cells` in the detail is the label of each cell as the reader may see it.
import type { PreviewRequest } from '~/composables/usePlaceholders'

export type FlowGroupCellKind = 'flow' | 'refresh' | 'script' | 'container' | 'pushmail' | 'sql' | 'compact' | 'sync' | 'semantic_model'

/** Of the cells that name a datasource's refresh, its sync (a whole read of an incremental one) and
 *  its compaction, two cannot share a step: the cells of a step run together, a compaction would
 *  read what a refresh is replacing, and a sync reads everything a refresh would add to. The kinds
 *  that must not sit beside `kind` for the same datasource (empty for every other kind). */
export function rivalKinds(kind: FlowGroupCellKind): FlowGroupCellKind[] {
  return kind === 'refresh' ? ['sync', 'compact'] : kind === 'sync' ? ['refresh', 'compact'] : kind === 'compact' ? ['refresh', 'sync'] : []
}

/** The message (flowGroups.*) for two such cells found in one step, whichever of the two is
 *  the one being placed. */
export function rivalMessageKey(a: FlowGroupCellKind, b: FlowGroupCellKind): string {
  const pair = [a, b].sort().join('+')
  return pair === 'compact+sync' ? 'flowGroups.syncAndCompact' : pair === 'refresh+sync' ? 'flowGroups.refreshAndSync' : 'flowGroups.refreshAndCompact'
}

/** Which datasources a Sync cell is offered for: the ones read from a database by append or by delete and insert. */
export function syncable(d: { kind?: string | null; refresh_mode?: string | null }): boolean {
  return d.kind === 'database' && (d.refresh_mode === 'append' || d.refresh_mode === 'delete_insert')
}

/** Which datasources a Compact cell is offered for: the ones a refresh or a flow writes, the
 *  only ones that can be kept in parts. An uploaded file never is. */
export function compactable(kind: string | null | undefined): boolean {
  return kind === 'database' || kind === 'flow'
}

/** A Pushmail cell: one email through an SMTP connection, one .xlsx per datasource,
 *  one PDF or Excel file per report (docs/specs/reports.md, «Sending»). */
export interface PushmailAttachment { datasourceId: number | null; fileName: string; maxRows: number }
/** A report's values as texts, as a link carries them: empty = the report's default when
 *  the email leaves; a date may be a placeholder ({start_of_month}). */
export type PushmailReportParams = Record<string, string | string[]>
export interface PushmailReport {
  reportId: number | null
  format: 'pdf' | 'xlsx'
  params: PushmailReportParams
  /** a template with the Outputs' placeholders, the extension added */
  fileName: string
  /** its summary (texts, KPIs, totals, charts) in the body, under the message: one per cell */
  inBody: boolean
}
export const PUSHMAIL_MAX_REPORTS = 5
/** A dashboard of the cell: a PDF or an image, rendered when the email leaves (docs/specs/dashboards.md,
 *  «Going out»). Its values as a report's. */
export interface PushmailDashboard {
  dashboardId: number | null
  format: 'pdf' | 'png'
  params: PushmailReportParams
  fileName: string
}
export interface PushmailConfig {
  label: string
  connectionId: number | null
  to: string[]
  cc: string[]
  subject: string
  body: string
  bodyIsHtml: boolean
  timezone: string
  attachments: PushmailAttachment[]
  /** absent in a cell saved before reports could be sent */
  reports?: PushmailReport[]
  /** absent in a cell saved before dashboards could be sent */
  dashboards?: PushmailDashboard[]
}

/** What a Pushmail cell previews (POST /placeholders/preview): its subject and its files'
 *  names, as the email will write them. `pushmail` has the gateway write them in the
 *  language of whoever runs the group, as the email does: `{today:MMMM yyyy}` reads
 *  «ottobre 2026» there, not the interface's «October 2026». */
export function pushmailPreviewRequest(config: PushmailConfig, groupName: string): PreviewRequest {
  const templates: Record<string, string> = { subject: config.subject ?? '' }
  const targets: Record<string, 'text' | 'file'> = { subject: 'text' }
  config.attachments.forEach((a, i) => { templates[`file_${i}`] = (a.fileName ?? '').trim(); targets[`file_${i}`] = 'file' })
  ;(config.reports ?? []).forEach((r, i) => { templates[`report_${i}`] = (r.fileName ?? '').trim(); targets[`report_${i}`] = 'file' })
  ;(config.dashboards ?? []).forEach((d, i) => { templates[`dashboard_${i}`] = (d.fileName ?? '').trim(); targets[`dashboard_${i}`] = 'file' })
  return { kind: 'output', templates, targets, timezone: config.timezone ?? '', flow: groupName, pushmail: true }
}

export interface FlowGroupCell {
  kind: FlowGroupCellKind
  id: number
  /** a container cell's settings, as a Container node's data */
  container?: Record<string, any>
  /** a pushmail cell's settings (components/containers/PushmailCellPanel.vue) */
  pushmail?: PushmailConfig
}

export interface FlowGroupDefinition {
  steps: (FlowGroupCell | null)[][]
}

export interface FlowGroupCellLabel {
  name: string | null
  project_id: number | null
  /** deleted since it was added */
  missing: boolean
  /** in a folder the reader cannot read: the name is not sent */
  hidden: boolean
}

export interface FlowGroup {
  id: number
  name: string
  description: string
  project_id: number
  owner_id: number | null
  definition: FlowGroupDefinition
  run_schedule: string | null
  run_scheduled_by: number | null
  next_run_at: string | null
  created_at: string | null
  updated_at: string | null
}

export interface FlowGroupDetail extends FlowGroup {
  cells: (FlowGroupCellLabel | null)[][]
  can_edit: boolean
  can_run: boolean
}

export type FlowGroupCellState = 'waiting' | 'running' | 'succeeded' | 'failed' | 'skipped'

export interface FlowGroupRunCell {
  kind: FlowGroupCellKind
  id: number
  state: FlowGroupCellState
  /** the flow's orchestration or the import that ran (or that the cell waited for) */
  run_id: number | null
  error: string | null
  /** the object was already running: the cell waited for that run */
  waited: boolean
}

export interface FlowGroupRun {
  id: number
  status: string
  trigger_type: string
  launched_by: number | null
  error: string | null
  started_at: string | null
  finished_at: string | null
  cells: (FlowGroupRunCell | null)[][]
}

export const MAX_GROUP_STEPS = 50
export const MAX_GROUP_COLUMNS = 20

export function useFlowGroups() {
  const { apiFetch } = useApiClient()

  return {
    list: () => apiFetch<FlowGroup[]>('/flow-groups'),

    listByProject: (projectId: number) => apiFetch<FlowGroup[]>(`/projects/${projectId}/flow-groups`),

    get: (id: number) => apiFetch<FlowGroupDetail>(`/flow-groups/${id}`),

    create: (projectId: number, body: { name: string; description?: string; definition: FlowGroupDefinition }) =>
      apiFetch<FlowGroupDetail>(`/projects/${projectId}/flow-groups`, { method: 'POST', body }),

    update: (id: number, body: { name?: string; description?: string; definition?: FlowGroupDefinition; project_id?: number }) =>
      apiFetch<FlowGroupDetail>(`/flow-groups/${id}`, { method: 'PATCH', body }),

    remove: (id: number) => apiFetch<void>(`/flow-groups/${id}`, { method: 'DELETE' }),

    duplicate: (id: number) => apiFetch<FlowGroupDetail>(`/flow-groups/${id}/duplicate`, { method: 'POST' }),

    runNow: (id: number) =>
      trackRun({ kind: 'group', id }, apiFetch<{ status: string; flow_group_id: number; run_id: number }>(`/flow-groups/${id}/run-now`, { method: 'POST' })),

    /** empty cron = not scheduled */
    setSchedule: (id: number, cron: string) =>
      apiFetch<FlowGroupDetail>(`/flow-groups/${id}/schedule`, { method: 'PUT', body: { cron } }),

    runs: (id: number) => readRuns({ kind: 'group', id }, apiFetch<FlowGroupRun[]>(`/flow-groups/${id}/runs`)),
  }
}
