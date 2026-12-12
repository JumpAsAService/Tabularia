// Semantic models: what the data means (the facts, the tables that describe them, how they
// join, the measures and the hierarchies), kept in a folder with a draft and published
// versions (docs/specs/semantic-models.md). The rules are the gateway's
// (api/semantic_models.go): a model is seen by whoever has VIEW on its folder, and for anyone
// else it does not exist (404, one body for absent and not seen). The expressions are read by
// the engine, not by the gateway: a saved draft has the right shape, not necessarily right formulas.

/** Where a model is in its life: never published, published and not edited since, or edited
 * since it was published. */
export type SemanticState = 'draft' | 'published' | 'modified'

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
  /** the email of whoever published it: its questions read with their authority; null when nobody, or that person is gone */
  published_by: string | null
  /** the datasource the last run of a materialized model wrote (a later piece) */
  materialized_datasource_id: number | null
  run_schedule: string | null
  run_scheduled_by: number | null
  next_run_at: string | null
  last_check: unknown
  created_at: string
  updated_at: string
  /** EDIT on its folder */
  editable: boolean
}

/** The model in full, with its draft. `draft_hash` goes back with a save of the draft (`base_hash`). */
export interface SemanticModelDetail extends SemanticModel {
  /** the model's JSON (docs/specs/semantic-models.md, «The model») */
  model: Record<string, any>
  draft_hash: string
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
 * element in words and what is wrong, in English as the gateway says it. */
export interface SemanticProblem {
  path: string
  item?: string
  message: string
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
    remove: (id: number) => apiFetch<void>(`/semantic-models/${id}`, { method: 'DELETE' }),
    /** freezes the draft as the next version and makes it the one consumers use (EDIT) */
    publish: (id: number) => apiFetch<SemanticModelDetail>(`/semantic-models/${id}/publish`, { method: 'POST' }),
    versions: (id: number) => apiFetch<SemanticVersionListed[]>(`/semantic-models/${id}/versions`),
    version: (id: number, version: number) => apiFetch<SemanticVersion>(`/semantic-models/${id}/versions/${version}`),
    /** puts that version's model into the draft; what is published stays as it was */
    restore: (id: number, version: number) =>
      apiFetch<SemanticModelDetail>(`/semantic-models/${id}/versions/${version}/restore`, { method: 'POST' }),
  }
}
