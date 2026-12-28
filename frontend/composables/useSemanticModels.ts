// Semantic models: what the data means (the facts, the tables that describe them, how they
// join, the measures and the hierarchies), kept in a folder with a draft and published
// versions (docs/specs/semantic-models.md). The rules are the gateway's
// (api/semantic_models.go): a model is seen by whoever has VIEW on its folder, and for anyone
// else it does not exist (404, one body for absent and not seen). The expressions are read by
// the engine, not by the gateway: a saved draft has the right shape, not necessarily right formulas.

/** Where a model is in its life: never published, published and not edited since, or edited
 * since it was published. */
export type SemanticState = 'draft' | 'published' | 'modified'

/** A warning of an answer or of a check: `code` (`key_repeats`, `no_rows_visible`, …) and the
 * words, in English as the engine says them; the keys that repeat name their `table` (an alias). */
export interface SemanticWarning {
  code?: string
  message?: string
  table?: string
  repeated_keys?: number
  [k: string]: unknown
}

/** What the last scan of the keys found, of the published version and of the draft apart. */
export interface SemanticLastCheck {
  published: { checked_at: string, version: number, checked: number, tables: SemanticWarning[], warnings: SemanticWarning[] } | null
  draft: { checked_at: string, draft_hash: string, checked: number, tables: SemanticWarning[], warnings: SemanticWarning[] } | null
}

/** A model of GET /semantic-models and GET /projects/{id}/semantic-models: never its draft. */
export interface SemanticModel {
  id: number
  name: string
  description: string
  project_id: number
  owner_id: number | null
  state: SemanticState
  /** the version consumers use; null while the model has never been published */
  published_version: number | null
  /** the mode of the published version; null while the model has never been published */
  mode: 'live' | 'materialized' | null
  /** the email of whoever published it: its questions read with their authority; null when nobody, or that person is gone */
  published_by: string | null
  /** the datasource the last run of a materialized model wrote (a later piece) */
  materialized_datasource_id: number | null
  run_schedule: string | null
  run_scheduled_by: number | null
  next_run_at: string | null
  last_check: SemanticLastCheck | null
  created_at: string
  updated_at: string
  /** EDIT on its folder */
  editable: boolean
}

/** The model in full, with its draft. `draft_hash` goes back with a save of the draft (`base_hash`). */
export interface SemanticModelDetail extends SemanticModel {
  /** RUN on its folder: who may write the table of a materialized model */
  runnable: boolean
  /** the model's JSON (docs/specs/semantic-models.md, «The model») */
  model: Record<string, any>
  draft_hash: string
}

/** A write of a materialized model's table: a run, with what the key scan found. */
export interface SemanticRun {
  run_id: number
  status: 'PENDING' | 'STARTED' | 'SUCCESS' | 'FAILURE' | string
  trigger_type: string
  started_at: string | null
  finished_at: string | null
  error: string | null
  launched_by: string | null
  rows: number | null
  datasource_id: number | null
  /** a flow group's run, when one of its cells wrote it */
  parent_run_id: number | null
  /** the published version it wrote */
  version: number | null
  warnings: SemanticWarning[]
  /** the aggregate files a successful run wrote, with their rows; `auto`: chosen by the run, the name is the grain */
  aggregates?: { name: string, rows: number | null, auto?: boolean }[]
}

/** A published version in the list of versions: no model. */
export interface SemanticVersionListed {
  version: number
  /** a code the interface translates: published */
  note: string
  created_at: string
  /** an email; null when that person is gone */
  created_by: string | null
  /** the one consumers use now */
  published: boolean
}

export interface SemanticVersion extends SemanticVersionListed {
  model: Record<string, any>
}

export interface SemanticModelCreate {
  name: string
  description?: string
  /** the first draft; without it the draft is empty, with no table */
  model?: Record<string, any>
}

/** A draft is saved with the hash of the one it was opened from: another save meanwhile is a 409
 * with `draft_hash`. A rename, a description or a move needs none. */
export interface SemanticModelUpdate {
  name?: string
  description?: string
  project_id?: number
  model?: Record<string, any>
  base_hash?: string
}

/** One thing wrong with one element of a model: where it is (`tables[1].join.from`), the
 * element in words and what is wrong, in English as the gateway says it. The engine's problems
 * with a formula also say which characters (`pos`, `length`). */
export interface SemanticProblem {
  path: string
  item?: string
  message: string
  pos?: number
  length?: number
}

/** The 422 of a save, a create or a publish whose model has problems: one entry per element. */
export interface SemanticRefused {
  detail: string
  problems: SemanticProblem[]
}

/** The 409 of a save over a draft someone else saved meanwhile. */
export interface SemanticStale {
  detail: string
  draft_hash: string
}

/** A filter of a question: the values are already of the attribute's kind (numbers as numbers). */
export interface SemanticFilter {
  attribute: string
  op: '=' | '!=' | '<' | '<=' | '>' | '>=' | 'in' | 'not_in' | 'between' | 'is_null' | 'not_null'
  value?: unknown
  values?: unknown[]
}

/** The body of POST /semantic-models/{id}/query (spec «Asking a question»). */
export interface SemanticAsk {
  measures: string[]
  attributes: string[]
  /** attributes whose values become columns (a pivot: at most 500 combinations, needs a measure) */
  columns?: string[]
  filters?: SemanticFilter[]
  sort?: { by: string, direction: 'asc' | 'desc' }[]
  limit?: number
  /** `published` (the default) or `draft` (EDIT only) */
  version?: 'published' | 'draft'
  /** the chain the engine ran (EDIT, and every table readable by the asker) */
  explain?: boolean
  /** ask as a person or a group, to try the row rules (EDIT): exactly one of the two */
  as?: { user_id: number } | { group_id: number }
}

/** Whose row rules an answer applied: only when the question asked as someone and the model has row rules. */
export interface SemanticAnsweredAs {
  kind: 'user' | 'group'
  user_id?: number
  group_id?: number
  /** the person's e-mail, or the group's name */
  label: string
}

/** A column that holds a measure for one combination of the question's `columns`: the header's two lines. */
export interface SemanticPivotColumn { attributes: string[], values: string[], measure: string }
export interface SemanticAnswerColumn { name: string, kind: string, format: string | null, pivot?: SemanticPivotColumn }

export interface SemanticAnswer {
  columns: SemanticAnswerColumn[]
  rows: Record<string, any>[]
  /** more groups existed than the limit */
  truncated: boolean
  warnings: SemanticWarning[]
  datasources: { id: number, name: string }[]
  /** the version asked; null for the draft */
  version: number | null
  engine: string
  chain?: unknown
  /** the tables of a materialized model that could answer, with the one that did: `aggregate` null is the materialized table,
   * `weight` the rows about to be read, when they were weighed */
  path?: { aggregate: string | null, rows: number | null, on_server: boolean, weight: number | null, chosen: boolean }[]
  as?: SemanticAnsweredAs
}

/** Who a question may be asked as (GET /semantic-models/{id}/ask-as). */
export interface SemanticAskAsFound {
  people: { id: number, email: string, full_name: string }[]
  groups: { id: number, name: string }[]
}

/** Who can write the datasource of a row rule's permissions (GET /semantic-models/{id}/rule-writers). The names
 * come only to whoever manages that datasource's folder (`listed`); to anyone else only `open_wider`. */
export interface SemanticRuleWriters {
  datasource_id: number
  listed: boolean
  folder: { id: number, name: string } | null
  people: { id: number, email: string, full_name: string }[]
  groups: { id: number, name: string }[]
  /** how many more than those named hold the right to write */
  more: number
  /** someone who can write the permissions has no EDIT on the model */
  open_wider: boolean
  without_edit: { id: number, email: string, full_name: string }[]
  without_edit_count: number
}

/** The body of POST /semantic-models/{id}/check. */
export interface SemanticCheckAsk {
  version?: 'draft' | number
  /** also scan the dimensions for keys that repeat (reads the tables) */
  keys?: boolean
}

export interface SemanticChecked {
  problems: SemanticProblem[]
  keys: unknown[] | null
  warnings: SemanticWarning[]
  last_check: SemanticLastCheck | null
}

// ── A model as a JSON file: export, and import with the matching of its references ─────────
// (docs/specs/semantic-model-git.md, step 1)

export type SemanticRefKind = 'datasource' | 'folder'

export interface SemanticImportCandidate {
  id: number
  name: string
  folder: string[]
}

export interface SemanticImportReference {
  ref: string // «datasource:12»: what the file calls it
  kind: SemanticRefKind
  id?: number
  name?: string
  folder?: string[]
  /** `row_rule_permissions`: decides who sees which rows, never guessed, never left out; `materialized`: may be left live */
  role?: 'row_rule_permissions' | 'materialized'
  /** what holds it in the model, in words (a table in two roles has two) */
  where: string[]
  /** the same, to be said in the page's language */
  places?: { place: string, name?: string }[]
  /** the columns the model reads from it, and the ones the matched datasource lacks (when its columns are known) */
  uses: string[]
  missing: string[]
  columns_known: boolean
  /** what the plan found here: null when nothing matches */
  match: SemanticImportCandidate | null
  how: 'same' | 'path' | 'name' | 'chosen' | ''
  candidates: SemanticImportCandidate[]
}

export interface SemanticImportPlan {
  name: string
  description: string
  /** the model of that name in the folder: what replacing its draft would lose */
  existing: { id: number, published: boolean, draft_hash: string, draft_changed: boolean } | null
  references: SemanticImportReference[]
  /** the engine the file names, and whether it can be used here; null when it names none */
  engine: { name: string, available: boolean, usable: string[] } | null
  /** the table the draft would write, in the folder it is matched to, is one another model writes: `datasource` (that model
   *  wrote it) or `origin` (the file comes from this installation and its model still exists); `model` is empty for a model
   *  the person cannot see */
  materialized_clash: { name: string, reason: 'datasource' | 'origin', model: string } | null
}

export interface SemanticImportBody {
  file: unknown
  file_name: string
  mode: 'new' | 'replace_draft'
  model_id?: number
  base_hash?: string
  /** ref -> chosen id; null = none (only the materialized folder may be left out); a ref not here takes the plan's match */
  matches: Record<string, number | null>
}

const SEMANTIC_FILE_SUFFIX = '.tabularia-semantic-model.json'

/** A model of the list as a row of Explore: the detail's own fields without the draft. */
export function semanticListed(d: SemanticModelDetail): SemanticModel {
  const { model: _model, draft_hash: _hash, ...listed } = d
  return listed
}

/** The label key of a state: the catalogs hold `semanticModels.state_<state>`. */
export function semanticStateKey(state: string | null | undefined): string {
  return state === 'published' || state === 'modified' ? `semanticModels.state_${state}` : 'semanticModels.state_draft'
}

/** The problems of a refused save, when that is what an error is (a 422 of this route). */
export function semanticProblems(e: any): SemanticProblem[] {
  const problems = e?.data?.problems
  return Array.isArray(problems) ? problems : []
}

/** The words of a run's line: `t` as vue-i18n's (a key, its values, the plural's count). */
export type SemanticRunWords = (key: string, values: Record<string, unknown>, plural?: number) => string

/** One line of a run of the model: how it ended (its rows, when the reader may see them: `rows` is null
 *  otherwise, and a run without its count is not a run of «no rows»), who or what started it (a group's
 *  cell before a schedule: a group run by its schedule is the group's), and the version it wrote. */
export function semanticRunLine(w: SemanticRun, t: SemanticRunWords, fmt: { count: (n: number) => string, dateTime: (s: string) => string }): string {
  const when = fmt.dateTime(w.finished_at ?? w.started_at ?? '')
  const by = w.parent_run_id != null ? t('semanticDesigner.runByGroup', {})
    : w.trigger_type === 'schedule' ? t('semanticDesigner.runBySchedule', {})
      : w.launched_by ? t('semanticDesigner.runByPerson', { who: w.launched_by }) : ''
  const what = w.status === 'SUCCESS'
    ? (w.rows == null ? t('semanticDesigner.runOkUncounted', { when }) : t('semanticDesigner.runOk', { when, rows: fmt.count(w.rows) }, w.rows))
    : w.status === 'FAILURE' ? t('semanticDesigner.runKo', { when }) : t('semanticDesigner.runRunning', {})
  const v = w.version != null ? ` · v${w.version}` : ''
  return `${by ? `${what} · ${by}` : what}${v}`
}

/** The model as this person sees it: an editor the detail with its draft; whoever only reads, the
 * PUBLISHED version in place of the draft (a model never published has none: its draft stays unseen
 * by them, the page shows an empty state). When the published version cannot be read the error goes
 * up: the draft is never the fallback of a reader. */
export async function readableDetail(
  api: { get: (id: number) => Promise<SemanticModelDetail>, version: (id: number, version: number) => Promise<SemanticVersion> }, id: number,
): Promise<SemanticModelDetail> {
  const d = await api.get(id)
  if (d.editable || d.published_version == null) return d
  const pub = await api.version(id, d.published_version)
  return { ...d, model: pub.model }
}

/** The models a flow group's cell may name: published at least once, and published as materialized (it writes a table). */
export function semanticMaterializedModels(models: SemanticModel[]): SemanticModel[] {
  return models.filter((m) => m.published_version != null && m.mode === 'materialized')
}

export function useSemanticModels() {
  const { apiFetch } = useApiClient()
  return {
    list: () => apiFetch<SemanticModel[]>('/semantic-models'),
    listByProject: (projectId: number) => apiFetch<SemanticModel[]>(`/projects/${projectId}/semantic-models`),
    get: (id: number) => apiFetch<SemanticModelDetail>(`/semantic-models/${id}`),
    create: (projectId: number, body: SemanticModelCreate) =>
      apiFetch<SemanticModelDetail>(`/projects/${projectId}/semantic-models`, { method: 'POST', body }),
    update: (id: number, body: SemanticModelUpdate) =>
      apiFetch<SemanticModelDetail>(`/semantic-models/${id}`, { method: 'PATCH', body }),
    duplicate: (id: number) => apiFetch<SemanticModelDetail>(`/semantic-models/${id}/duplicate`, { method: 'POST' }),
    /** the model as a JSON file (no secret and no data in it), downloaded under the name the server gives: the draft,
     * or the published version `version` */
    exportFile: async (id: number, fallbackName = 'model', version?: number): Promise<string> => {
      // loaded here: this file is imported by tests that load nothing of the app's runtime
      const { fileNameFromDisposition } = await import('~/composables/useApi')
      const { unwrapBlobError } = await import('~/composables/flowEditorRules')
      let disposition: string | null = null
      let blob: Blob
      try {
        blob = await apiFetch<Blob>(`/semantic-models/${id}/export`, {
          responseType: 'blob',
          ...(version != null ? { query: { version } } : {}),
          onResponse: ({ response }: { response: Response }) => { disposition = response.headers.get('content-disposition') },
        })
      } catch (e) {
        throw await unwrapBlobError(e) // the reason arrives as a Blob: read it for `errMessage`
      }
      const filename = fileNameFromDisposition(disposition)
        ?? `${fallbackName.replace(/[\\/:*?"<>|]+/g, '_').trim() || 'model'}${SEMANTIC_FILE_SUFFIX}`
      const url = URL.createObjectURL(blob)
      const a = document.createElement('a')
      a.href = url
      a.download = filename
      a.click()
      URL.revokeObjectURL(url)
      return filename
    },
    /** the matching of a file's references with this installation (the choices so far applied); writes nothing */
    planImport: (projectId: number, file: unknown, matches?: Record<string, number | null>, modelId?: number) =>
      apiFetch<SemanticImportPlan>(`/projects/${projectId}/semantic-models/import/plan`, {
        method: 'POST', body: { file, ...(matches ? { matches } : {}), ...(modelId != null ? { model_id: modelId } : {}) },
      }),
    /** writes the model as a draft (new, or in place of a draft) once the person has confirmed the matching */
    importModel: (projectId: number, body: SemanticImportBody) =>
      apiFetch<SemanticModelDetail>(`/projects/${projectId}/semantic-models/import`, { method: 'POST', body }),
    remove: (id: number) => apiFetch<void>(`/semantic-models/${id}`, { method: 'DELETE' }),
    /** freezes the draft as the next version and makes it the one consumers use (EDIT); with the hash of the draft
     * the person looked at, a draft saved by someone else since is a 409 and nothing is published */
    publish: (id: number, baseHash?: string) =>
      apiFetch<SemanticModelDetail>(`/semantic-models/${id}/publish`, { method: 'POST', ...(baseHash ? { body: { base_hash: baseHash } } : {}) }),
    /** who can write the datasource a row rule reads its permissions from (EDIT) */
    ruleWriters: (id: number, datasourceId: number) =>
      apiFetch<SemanticRuleWriters>(`/semantic-models/${id}/rule-writers`, { query: { datasource_id: datasourceId } }),
    /** the people and groups a question can be asked as, found by name (EDIT) */
    askAsCandidates: (id: number, q: string, signal?: AbortSignal) =>
      apiFetch<SemanticAskAsFound>(`/semantic-models/${id}/ask-as`, { query: { q }, signal }),
    versions: (id: number) => apiFetch<SemanticVersionListed[]>(`/semantic-models/${id}/versions`),
    version: (id: number, version: number) => apiFetch<SemanticVersion>(`/semantic-models/${id}/versions/${version}`),
    /** asks the model in its own terms; `version: 'draft'` needs EDIT */
    query: (id: number, body: SemanticAsk, signal?: AbortSignal) =>
      apiFetch<SemanticAnswer>(`/semantic-models/${id}/query`, { method: 'POST', body, signal }),
    /** stops the caller's own question that is still running, on the engine too */
    cancelQuery: (id: number, version: 'draft' | 'published') =>
      apiFetch<{ cancelled: boolean }>(`/semantic-models/${id}/query/cancel`, { method: 'POST', body: { version } }),
    /** checks the model's formulas and the datasources it names, and with `keys` scans the dimensions (EDIT) */
    check: (id: number, body: SemanticCheckAsk, signal?: AbortSignal) =>
      apiFetch<SemanticChecked>(`/semantic-models/${id}/check`, { method: 'POST', body, signal }),
    /** writes the published version's wide table now (RUN); the run is followed with `runs` */
    run: (id: number) => trackRun({ kind: 'model', id }, apiFetch<SemanticRun>(`/semantic-models/${id}/run`, { method: 'POST' })),
    runs: (id: number, limit = 10) => readRuns({ kind: 'model', id }, apiFetch<SemanticRun[]>(`/semantic-models/${id}/runs`, { query: { limit } })),
    setSchedule: (id: number, cron: string) =>
      apiFetch<SemanticModelDetail>(`/semantic-models/${id}/schedule`, { method: 'PUT', body: { cron } }),
    /** puts that version's model into the draft; what is published stays as it was */
    restore: (id: number, version: number) =>
      apiFetch<SemanticModelDetail>(`/semantic-models/${id}/versions/${version}/restore`, { method: 'POST' }),
  }
}
