// The report designer's calls (docs/specs/reports.md, «Gateway API»): saving a definition
// as a new version, the preview and the check of a definition not saved yet, a dataset's
// fields, a copy, a version restored. They need EDIT on the report's folder. The reading calls and how a
// render is followed are the viewer's (useReports.ts): the preview is followed with its
// `followRender` and read with its `screenOf`.
import {
  useReports,
  type ReportDefinition, type ReportDetail, type ReportParameter, type ReportParams, type ReportScreen, type ReportState,
} from '~/composables/useReports'
import type { DDefinition, DField } from '~/composables/reportDesignModel'
import type { TileComment } from '~/composables/dashboardComments'

/** A dataset's fields route answers. For a dataset from a model each field says what the model makes of it (`model`), and the rows are
 *  those of its question with the parameters' defaults: the first of them (`preview`), what the model said of the reader's rows
 *  (`notice`) and, when the question could not be asked, why (`preview_error`; the fields are there all the same). */
export interface FieldsRead {
  dataset: string
  fields: DField[]
  rows?: number
  over?: boolean
  max_rows?: number
  preview?: Record<string, unknown>[]
  notice?: string
  preview_error?: string
  /** the engine a dataset from a model is asked on: the model's own, or the installation's default */
  engine?: string
}

export interface PreviewOutcome extends ReportScreen {
  warnings: string[]
  pages_count: number | null
}

export function useReportDesign() {
  const { apiFetch } = useApiClient()
  const reports = useReports()

  /** A new version of the definition (and the name, when it changed). A 422 carries the
   *  problems: `{message, where, item, problems: [{item, field, pos, length, message}]}`;
   *  with `base_version`, a 409 says another version became the current one since. */
  const save = (id: number, body: { name?: string; content: DDefinition; base_version?: number }) =>
    apiFetch<ReportDetail>(`/reports/${id}`, { method: 'PATCH', body: { ...body, content: body.content as unknown as ReportDefinition } })

  /** The pages of a definition not saved yet, on screen (svg): started, followed, read. */
  async function preview(id: number, definition: DDefinition, params: ReportParams, state: ReportState | null,
    signal?: AbortSignal): Promise<PreviewOutcome> {
    const started = await apiFetch<{ task_id: string; filename: string }>('/reports/preview', {
      method: 'POST', body: { report_id: id, definition, format: 'svg', params, state }, signal,
    })
    const outcome = await reports.followRender(started.task_id, { signal })
    const screen = await reports.screenOf(outcome)
    return { ...screen, warnings: outcome.warnings, pages_count: outcome.pages }
  }

  /** The server's check of a definition not saved yet (the gateway's rules and the
   *  engine's, with the datasets' fields): `{problems: [{item, field, pos, length, message}]}`,
   *  as a refused save lists them. Asked by the live check (reportLiveCheck.ts). */
  const check = (id: number, definition: unknown, signal?: AbortSignal) =>
    apiFetch<{ problems: unknown[] }>('/reports/check', { method: 'POST', body: { report_id: id, definition }, signal })

  /** The parameters of the definition being edited as a form shows them (its preview's):
   *  defaults resolved, the choices read from its datasets, with the values chosen so far. */
  const parametersOf = (id: number, definition: DDefinition, params: ReportParams, signal?: AbortSignal) =>
    apiFetch<ReportParameter[]>(`/reports/${id}/parameters`, { method: 'POST', body: { definition, params }, signal })

  /** A dataset's columns as the data has them, read from the definition being edited, and
   *  its rows with the parameters' defaults, counted up to the engine's cap (`rows`,
   *  `over`, `max_rows`: absent when they could not be counted; reportRowCount.ts). */
  const fields = (id: number, dataset: string, definition: DDefinition, opts: { count?: boolean; slot?: string } = {}) =>
    apiFetch<FieldsRead>(`/reports/${id}/fields`, {
      method: 'POST', body: { dataset, definition, ...(opts.count === false ? { count: false } : {}), ...(opts.slot ? { slot: opts.slot } : {}) },
    })

  /** **Try it**: an AI comment of a definition being edited; a 422 lists its problems. */
  const tryComment = (id: number, definition: DDefinition, item: string, params: ReportParams, signal?: AbortSignal) =>
    apiFetch<TileComment>('/reports/preview/comment', { method: 'POST', body: { report_id: id, definition, item, params }, signal })

  return {
    get: reports.get,
    parameters: reports.parameters,
    parametersOf,
    save,
    preview,
    tryComment,
    check,
    fields,
    duplicate: (id: number) => apiFetch<ReportDetail>(`/reports/${id}/duplicate`, { method: 'POST' }),
    restore: (id: number, version: number) =>
      apiFetch<ReportDetail>(`/reports/${id}/versions/${version}/restore`, { method: 'POST' }),
  }
}
