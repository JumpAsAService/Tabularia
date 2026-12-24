// Saved flows (the editor's DAGs) inside the projects. Through the authenticated gateway.
import { fileNameFromDisposition, pagedQuery, type Page } from '~/composables/useApi'
import { unwrapBlobError } from '~/composables/flowEditorRules'

export interface FlowSummary {
  id: number
  name: string
  description: string
  project_id: number
  owner_id: number | null
  owner_name: string | null // the name of whoever created the flow
  engine: string // DEVELOPMENT engine (editor, manual runs)
  production_engine: string | null // the SCHEDULED runs' engine; null = as engine
  run_schedule: string | null
  notify_emails?: string | null
  notify_connection_id?: number | null // cron; null = not scheduled
  next_run_at: string | null
  created_at: string | null
  updated_at: string | null
  // the last run's state: SUCCESS | FAILURE | STARTED | PENDING | null (never run)
  last_run_status: string | null
  last_run_at: string | null
  // why this person cannot open it (a container registry they have no access to); null: it opens
  locked_reason?: string | null
  // the published version (the one the schedule, the groups and «Run now» run); null: never published
  published_version?: number | null
  published_at?: string | null
  // the draft differs from what runs (always true for a flow never published)
  has_unpublished_changes?: boolean
  // the flow comes from the Git branch the installation follows: read-only here
  git_managed?: boolean
  // the branch it follows, only for a flow from Git
  git_branch?: string | null
}

export interface FlowDetail extends FlowSummary {
  definition: string // the canvas's serialized JSON: { nodes, edges }
}

// ── Tests of a flow: test rows for the sources, and what the checked node's result must be ──
export type TestRuleKind = 'row_count' | 'not_null' | 'unique' | 'accepted_values' | 'range'
export interface TestRule {
  kind: TestRuleKind
  column?: string
  columns?: string[]
  values?: string[]
  min?: number | string | null
  max?: number | string | null
}
export interface TestColumn { name: string; dtype: string }
export interface TestExpected { columns: string[]; rows: any[][] }
export interface TestRuleOutcome { rule: TestRule | { kind: string }; passed: boolean; found?: string }
export interface TestOutcome {
  test_id: number
  name: string
  passed: boolean
  error?: string
  rows: number
  rules: TestRuleOutcome[]
  expected?: TestRuleOutcome
  at: string
}
export interface FlowTestOut {
  id: number
  flow_id: number
  name: string
  node_id: string
  sources: Record<string, { bucket: string; key: string; rows: number; columns: TestColumn[] }>
  expectations: TestRule[]
  expected: TestExpected | null
  last_outcome: TestOutcome | null
  last_run_at: string | null
  updated_at: string | null
}
export interface TestSourceRows { columns: TestColumn[]; rows: any[][] }
export interface FlowTestBody {
  name: string
  node_id: string
  sources: Record<string, TestSourceRows>
  expectations: TestRule[]
  expected?: TestExpected
}
export interface FlowTestPatch {
  name?: string
  node_id?: string
  sources?: Record<string, TestSourceRows>
  expectations?: TestRule[]
  expected?: TestExpected
  clear_expected?: boolean
}
/** The publication's refusal: the tests that failed, and whether this person may publish all the same. */
export interface PublishRefusal { detail: string; tests: TestOutcome[]; can_force: boolean }

export interface FlowStats {
  run_count: number
  success_count: number
  failure_count: number
  last_run_at: string | null
  avg_duration_seconds: number | null
}

export interface FlowVersionInfo {
  version: number
  note: string
  created_at: string | null
  created_by: number | null
  created_by_name: string | null
  is_current: boolean
  // set on the versions that were published
  published_at?: string | null
  published_by_name?: string | null
  publish_message?: string | null
  is_published?: boolean // the version that runs now
  git_commit?: string | null // the commit a version came from (flows followed from Git)
  publish_forced_reason?: string | null // set when it was published although a test failed
}

// ── Flow file: export as JSON, import with the matching of its references ─────────
export type FlowRefKind = 'datasource' | 'flow' | 'connection' | 'folder' | 'environment' | 'registry' | 'saved_script' | 'bayes_model'

export interface FlowImportCandidate {
  id: number
  name: string
  folder: string[]
}

export interface FlowImportReference {
  ref: string // «datasource:12»: what the file calls it
  kind: FlowRefKind
  id?: number
  name?: string
  folder?: string[]
  type?: string
  version?: number
  // what the plan found here: null when nothing matches
  match: FlowImportCandidate | null
  how: 'same' | 'path' | 'name' | 'id' | ''
  note?: string
  candidates: FlowImportCandidate[]
}

export interface FlowImportPlan {
  name: string
  existing_flow_id: number | null
  // that flow comes from Git: it takes no new version from a file
  existing_flow_git_managed?: boolean
  references: FlowImportReference[]
  uploads: string[] // the uploaded files the flow will ask for again
  engines: EngineReplaced[] // a new flow's engines that are not offered here
}

/** An engine a flow's file names that is not offered here, and the one used in its place («» = the production runs on the development engine). */
export interface EngineReplaced { asked: string; used: string; production: boolean }

export interface FlowImportBody {
  file: unknown
  file_name: string
  mode: 'new' | 'version'
  flow_id?: number
  // ref -> chosen id; null = leave to fix; a ref not here takes the plan's match
  matches: Record<string, number | null>
}

/** What a node of an imported flow still lacks (node.data.importMissing). */
export interface ImportMissing {
  kind: string // a FlowRefKind, or «upload»
  name?: string
  folder?: string[]
  note?: string
  filename?: string // kind «upload»
}

const FLOW_FILE_SUFFIX = '.tabularia-flow.json'

export function useFlows() {
  const { apiFetch } = useApiClient()

  return {
    // all the flows in the readable projects (for the pickers; not paginated)
    list: () => apiFetch<FlowSummary[]>('/flows'),

    // global page: server-side search (over the whole dataset) + pagination
    listPaged: (p: { q?: string; limit: number; offset: number }) =>
      apiFetch<Page<FlowSummary>>(`/flows/search?${pagedQuery(p)}`),

    listByProject: (projectId: number) =>
      apiFetch<FlowSummary[]>(`/projects/${projectId}/flows`),

    get: (id: number) => apiFetch<FlowDetail>(`/flows/${id}`),

    create: (
      projectId: number,
      body: { name: string; description?: string; definition: string; engine?: string; production_engine?: string | null },
    ) =>
      apiFetch<FlowDetail>(`/projects/${projectId}/flows`, { method: 'POST', body }),

    update: (
      id: number,
      // production_engine: '' = back to the same as development
      body: Partial<{ name: string; description: string; definition: string; project_id: number; engine: string; production_engine: string }>,
    ) => apiFetch<FlowDetail>(`/flows/${id}`, { method: 'PATCH', body }),

    remove: (id: number) => apiFetch<void>(`/flows/${id}`, { method: 'DELETE' }),

    // a copy in the same folder, named «name (i)»
    duplicate: (id: number) => apiFetch<FlowDetail>(`/flows/${id}/duplicate`, { method: 'POST' }),

    // run statistics (number of runs, successes/failures, last, average time)
    stats: (id: number) => apiFetch<FlowStats>(`/flows/${id}/stats`),

    // the definition's version history + restoring an old version into the draft
    versions: (id: number) => apiFetch<FlowVersionInfo[]>(`/flows/${id}/versions`),
    promote: (id: number, version: number) =>
      apiFetch<FlowDetail>(`/flows/${id}/versions/${version}/promote`, { method: 'POST' }),

    // makes the saved draft the published version (what the schedule and «Run now» run)
    // a failing test answers 409 (see publishRefusal); an administrator passes `forceReason` to publish all the same
    publishFlow: (id: number, message = '', forceReason = '') =>
      apiFetch<FlowDetail>(`/flows/${id}/publish`, {
        method: 'POST',
        body: forceReason.trim()
          ? { message: message.trim(), force_reason: forceReason.trim() }
          : { message: message.trim() },
      }),

    // the tests of a flow
    listTests: (id: number) => apiFetch<FlowTestOut[]>(`/flows/${id}/tests`),
    createTest: (id: number, body: FlowTestBody) =>
      apiFetch<FlowTestOut>(`/flows/${id}/tests`, { method: 'POST', body }),
    updateTest: (testId: number, body: FlowTestPatch) =>
      apiFetch<FlowTestOut>(`/flow-tests/${testId}`, { method: 'PATCH', body }),
    deleteTest: (testId: number) => apiFetch<void>(`/flow-tests/${testId}`, { method: 'DELETE' }),
    // every test of the flow, or one
    runTests: (id: number, testId?: number) =>
      apiFetch<TestOutcome[]>(`/flows/${id}/tests/run`, { method: 'POST', body: testId === undefined ? {} : { test_id: testId } }),

    // the flow as a JSON file (no secret in it): downloaded under the name the server gives
    exportFlowFile: async (id: number, fallbackName = 'flow'): Promise<string> => {
      let disposition: string | null = null
      let blob: Blob
      try {
        blob = await apiFetch<Blob>(`/flows/${id}/export`, {
          responseType: 'blob',
          onResponse: ({ response }: { response: Response }) => { disposition = response.headers.get('content-disposition') },
        })
      } catch (e) {
        throw await unwrapBlobError(e) // the reason arrives as a Blob: read it for `errMessage`
      }
      const filename = fileNameFromDisposition(disposition)
        ?? `${fallbackName.replace(/[\\/:*?"<>|]+/g, '_').trim() || 'flow'}${FLOW_FILE_SUFFIX}`
      const url = URL.createObjectURL(blob)
      const a = document.createElement('a')
      a.href = url
      a.download = filename
      a.click()
      URL.revokeObjectURL(url)
      return filename
    },

    // the matching of a file's references with this installation; writes nothing
    planFlowImport: (projectId: number, file: unknown) =>
      apiFetch<FlowImportPlan>(`/projects/${projectId}/flows/import/plan`, { method: 'POST', body: { file } }),

    // creates the flow (or a new version of one) once the person has confirmed the matching
    importFlow: (projectId: number, body: FlowImportBody) =>
      apiFetch<FlowDetail>(`/projects/${projectId}/flows/import`, { method: 'POST', body }),

    // sets/disables the scheduled run (5-field cron; '' = disable)
    // production_engine: omitted = unchanged; '' = as development
    setSchedule: (
      id: number,
      cron: string,
      production_engine?: string,
      notify?: { emails: string; connectionId: number },
    ) =>
      apiFetch<FlowDetail>(`/flows/${id}/schedule`, {
        method: 'PUT',
        body: {
          cron,
          ...(production_engine === undefined ? {} : { production_engine }),
          // omitted = unchanged; empty string and 0 = notice off
          ...(notify === undefined ? {} : { notify_emails: notify.emails, notify_connection_id: notify.connectionId }),
        },
      }),

    // runs the orchestration at once (refresh → output → runflow) in the background. mode
    // 'production' = with the production engine, as the scheduler would
    // draft: runs the saved DRAFT (the editor's Run) instead of the published version
    // name: what the bar calls it from the click on, without waiting for the runs' list
    runNow: (id: number, mode: 'development' | 'production' = 'development', draft = false, name?: string) =>
      trackRun({ kind: 'flow', id, name, published: !draft }, apiFetch<{ status: string; flow_id: number; run_id: number }>(`/flows/${id}/run-now?mode=${mode}${draft ? '&draft=1' : ''}`, {
        method: 'POST',
      })),
  }
}
