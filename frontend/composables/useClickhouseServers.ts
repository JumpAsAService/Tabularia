// The ClickHouse servers next to the default one (docs/specs/clickhouse-servers.md): each is an engine of its own,
// `clickhouse:<name>`, that an administrator defines in Administration → Settings.
import type { ClickhouseCheck, PanelSetting, SettingKind } from '~/composables/usePanelSettings'
import type { SearchHit } from '~/composables/useSearch'

export interface ClickhouseServerField {
  field: string // "host", "port", …: the names of the default server's settings
  unit: string
  kind: SettingKind
  min: number
  max: number
  choices: string[]
  optional: boolean
  format: string
  connection: boolean // read when a process starts: a change waits for a restart
  default: unknown
}

export interface EngineUse {
  kind: 'flow' | 'semantic_model' | 'report' | 'dashboard' | 'data_api' | 'sql_script' | 'saved_view'
  id: number
  name: string
  project_id: number
}

export interface ClickhouseServer {
  name: string
  engine_id: string
  values: Record<string, unknown> // a password: true when one is kept
  allowed: boolean
  ready: boolean // the engine has it: until its processes restart, a new one is offered to nobody
  uses: EngineUse[]
  updated_at: string
  updated_by: string | null
}

export interface ClickhouseServers {
  servers: ClickhouseServer[]
  fields: ClickhouseServerField[]
  max: number
  label_max: number
  editable: boolean
  panel_enabled: boolean
}

/** Why a server was not removed. */
export interface ServerInUse {
  code: 'in_use' | 'copies_left'
  uses?: EngineUse[]
  error?: string
  database?: string
  prefix?: string
}

/** The name of a server, chosen once: it ends in the engine's id and in the names of its tables. */
export const CLICKHOUSE_SERVER_NAME = /^[a-z][a-z0-9-]{1,23}$/

/** An engine's kind: an additional ClickHouse server is a ClickHouse, everything else is itself. */
export function engineFamily(id: string): string {
  const [family, name, ...rest] = id.split(':')
  return family === 'clickhouse' && !rest.length && CLICKHOUSE_SERVER_NAME.test(name ?? '') ? family : id
}

/** A server's field as the settings' fields are drawn: the words are the default server's. */
export function serverSetting(f: ClickhouseServerField, values: Record<string, unknown>): PanelSetting {
  const text = f.kind === 'str' || f.kind === 'secret'
  const saved = values[f.field] ?? f.default
  return {
    source: 'engine', key: `clickhouse_external.${f.field}`, group: f.connection ? 'clickhouse_connection' : 'clickhouse',
    kind: f.kind, unit: f.unit, min: text ? null : f.min, max: text ? null : f.max, maxLength: text ? f.max : null,
    choices: f.choices, optional: f.optional, format: f.format, rollout: [], envVar: '', envValue: f.default,
    value: saved, applied: saved, updatedAt: null, updatedBy: null, off: false,
  }
}

const SEARCH_KIND: Record<EngineUse['kind'], SearchHit['kind']> = {
  flow: 'flow', semantic_model: 'semantic_model', report: 'report', dashboard: 'dashboard', data_api: 'dataapi',
  sql_script: 'sql', saved_view: 'view',
}
/** What uses a server, as a search result: the same word and the same way to open it. */
export const engineUseHit = (u: EngineUse): SearchHit =>
  ({ kind: SEARCH_KIND[u.kind], id: u.id, name: u.name, project_id: u.project_id, project_name: null, detail: '' })

export function useClickhouseServers() {
  const { apiFetch } = useApiClient()
  const one = (name: string) => `/admin/clickhouse-servers/${encodeURIComponent(name)}`
  return {
    list: () => apiFetch<ClickhouseServers>('/admin/clickhouse-servers'),
    save: (name: string, values: Record<string, unknown>) =>
      apiFetch<ClickhouseServers>(one(name), { method: 'PUT', body: { values } }),
    check: (name: string, values: Record<string, unknown>) =>
      apiFetch<ClickhouseCheck>(`${one(name)}/check`, { method: 'POST', body: { values } }),
    // leaveCopies: without reaching the server, whose tables of copies stay there
    remove: (name: string, leaveCopies = false) =>
      apiFetch<ClickhouseServers>(`${one(name)}${leaveCopies ? '?leave_copies=true' : ''}`, { method: 'DELETE' }),
  }
}
