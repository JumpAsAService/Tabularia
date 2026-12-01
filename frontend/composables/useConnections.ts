// Connections to external databases. Every operation requires the CONNECT capability on
// the connection's folder; the password never leaves the API.
import type { ApiCallDraft, SharePointFormat } from '~/composables/useDatasources'
import type { FileTemplatesDraft, FilesCheck } from '~/composables/usePlaceholders'
import { pagedQuery, type Page } from '~/composables/useApi'

export interface ConnectionInfo {
  id: number
  name: string
  description: string
  project_id: number
  owner_id: number | null
  db_type: string
  host: string
  port: number | null
  username: string
  database: string
  db_schema: string
  has_password: boolean
  // the kind's options, JSON (SMTP only: from_address, from_name, tls, allowed_domains). It
  // holds no secrets, that is why it goes back to the client.
  extra: string
  // SFTP: a private key is stored (never the key itself), and the server's host
  // key accepted by a test (empty = never accepted: every use is refused)
  has_private_key?: boolean
  host_key_type?: string
  host_key_fingerprint?: string
  updated_at: string | null
}

// what a test of an SFTP connection says about the server's host key. With
// `needs_acceptance` the server offers a key that is not accepted (never, or a
// different one): NOTHING was sent to it, and the user accepts the key — after
// comparing it — with a second test naming it (`expected_fingerprint`)
export interface HostKeyResult {
  ok: boolean
  needs_acceptance?: boolean
  host_key?: { type: string; fingerprint: string }
  changed?: boolean
  previous?: string
  accepted?: boolean
}

// what «Try the call» answers: the request as sent (secrets masked as ***), the
// status, an excerpt of the raw answer and the first rows of the table it makes
export interface ApiTryResult {
  ok: boolean
  calls: number
  request: { method: string; url: string; headers: Record<string, string>; body: string }
  status?: number
  content_type?: string
  bytes?: number
  excerpt?: string
  final_url?: string
  error?: string
  records?: number
  columns?: string[]
  rows?: Record<string, unknown>[]
  next?: string | null
}

// what the test of a Google Sheets connection answers: the account, and how many
// spreadsheets are shared with it (null without the Drive API, which only lists them)
export interface GsheetsTestResult {
  ok: boolean
  client_email: string
  project_id: string
  drive: boolean
  spreadsheets: number | null
  more: boolean
}

// what the test of an MLflow connection answers (always 200): one check per call, each with
// a code the dialog words in the person's language. `ok` = the credentials work; `registry`
// and `artifacts` say whether models can be registered and files uploaded through the server.
export interface MlflowCheck {
  id: 'version' | 'experiments' | 'registry' | 'artifacts'
  ok: boolean
  code: string
  status?: number
  detail?: string
}
// what a Kafka connection's test found (docs/specs/stream-connection.md)
export interface KafkaTestResult {
  ok: boolean
  brokers?: number
  cluster_id?: string
  topics?: number
  // unreachable | refused | timeout | tls | auth | topic
  code?: string
  detail?: string
}

export interface MlflowTestResult {
  ok: boolean
  version: string
  registry: boolean
  artifacts: boolean
  checks: MlflowCheck[]
}

// a spreadsheet shared with the service account (Drive), a spreadsheet's tabs, the
// first rows of a tab as the import reads them
export interface GsheetsSpreadsheet { id: string; name: string; modified_at: string; owner: string }
export interface GsheetsTabInfo { sheet_id: number; title: string; index: number; hidden: boolean; grid: boolean; rows: number; columns: number }
export interface GsheetsBook { id: string; title: string; tabs: GsheetsTabInfo[]; selected_sheet_id: number | null }
export interface GsheetsPreview {
  columns: { name: string; dtype: string }[]
  rows: unknown[][]
  range: string
  formula_errors: number
}
export interface GsheetsTabRef { spreadsheet_id: string; sheet_id: number | null; sheet: string; range: string }

export interface KeyAcceptance {
  expected_fingerprint: string
  expected_type?: string
}

export interface ConnectionDraft {
  name: string
  description?: string
  db_type: string
  host: string
  port?: number | null
  username?: string
  password?: string
  database?: string
  db_schema?: string
  extra?: string
  // SFTP with the key method: sent only when typed (empty = keep the stored one)
  private_key?: string
  private_key_passphrase?: string
  // SFTP: the host key the user accepted in the form's test, to accept after saving.
  // Never sent with the connection: create/update accept it with a test of their own.
  accept_host_key?: string
  accept_host_key_type?: string
}

// optional database drivers and whether this installation has them (GET
// /connections/drivers): SQL Server's is Microsoft's and not in the published images
export type DriverInfo = { installed: boolean; docs: string }

export const DB_TYPES = [
  { value: 'postgresql', label: 'PostgreSQL' },
  { value: 'mysql', label: 'MySQL' },
  { value: 'mariadb', label: 'MariaDB' },
  { value: 'clickhouse', label: 'ClickHouse' },
  { value: 'trino', label: 'Trino' },
  // database = service name (FREEPDB1, ORCLPDB1); schema = owner, empty = the user
  { value: 'oracle', label: 'Oracle' },
  // extra.tls: verify (verified certificate) | trust (self-signed) | none
  { value: 'sqlserver', label: 'Microsoft SQL Server' },
  // object storage: host=endpoint, username=access key, database=bucket, schema=region
  { value: 's3', label: 'S3 / object storage' },
  // mail: the three settings without a natural column (sender, TLS, allowed domains) live
  // in `extra`
  { value: 'smtp', label: 'SMTP / email' },
  // Excel files on SharePoint through Microsoft Graph: host=the site's URL, username=the
  // Entra ID app's client id, password=secret, database=tenant id, extra.library=document
  // library
  { value: 'sharepoint', label: 'SharePoint' },
  // files on an SSH server: host, port 22, user, password OR private key
  // (extra.auth); the server's host key is accepted by the first test
  { value: 'sftp', label: 'SFTP (files)' },
  // an HTTP API: host = base URL, password = the secret of the auth, extra = {auth,
  // key_name, key_in, token_url, scope, client_auth, headers, test_path}
  { value: 'api', label: 'HTTP API (REST/JSON)' },
  // a Google Cloud service account, read only: password = its JSON key; host = its
  // email and database = its project, both read from the key by the gateway
  { value: 'gsheets', label: 'Google Sheets' },
  // an MLflow tracking server outside Tabularia: host = tracking URI, username = the basic
  // user, password = the basic password or the bearer token, extra = {auth, verify_tls,
  // ca_cert, ui_url}
  { value: 'mlflow', label: 'MLflow' },
  // the brokers of a Kafka cluster, read by the consumers of a stream: host = the bootstrap
  // servers («host:port,host:port»), username and password = SASL's, extra = {security,
  // mechanism, verify_tls, ca_cert}. Never a database
  { value: 'kafka', label: 'Kafka' },
]

export function useConnections() {
  const { apiFetch } = useApiClient()

  const accept = (id: number, key: KeyAcceptance) =>
    apiFetch<HostKeyResult>(`/connections/${id}/test`, { method: 'POST', body: key })

  return {
    // all those the user can use (for the DB sources' picker)
    list: () => apiFetch<ConnectionInfo[]>('/connections'),

    // global page: server-side search (over the whole dataset) + pagination
    listPaged: (p: { q?: string; limit: number; offset: number }) =>
      apiFetch<Page<ConnectionInfo>>(`/connections/search?${pagedQuery(p)}`),

    listByProject: (projectId: number) =>
      apiFetch<ConnectionInfo[]>(`/projects/${projectId}/connections`),

    // SFTP: the key shown by the form's test is accepted right after saving, by a
    // test of the saved connection that keeps it only if the server still offers it
    create: async (projectId: number, body: ConnectionDraft) => {
      const { accept_host_key, accept_host_key_type, ...rest } = body
      const saved = await apiFetch<ConnectionInfo>(`/projects/${projectId}/connections`, { method: 'POST', body: rest })
      if (accept_host_key) await accept(saved.id, { expected_fingerprint: accept_host_key, expected_type: accept_host_key_type })
      return saved
    },

    update: async (id: number, body: Partial<ConnectionDraft> & { project_id?: number }) => {
      const { accept_host_key, accept_host_key_type, ...rest } = body
      const saved = await apiFetch<ConnectionInfo>(`/connections/${id}`, { method: 'PATCH', body: rest })
      if (accept_host_key) await accept(id, { expected_fingerprint: accept_host_key, expected_type: accept_host_key_type })
      return saved
    },

    remove: (id: number) => apiFetch<void>(`/connections/${id}`, { method: 'DELETE' }),

    // the password comes along, still encrypted, for whoever has CONNECT
    duplicate: (id: number) => apiFetch<ConnectionInfo>(`/connections/${id}/duplicate`, { method: 'POST' }),

    // test of a connection saved ALREADY. SFTP: without `key` it shows a key that
    // is not accepted (needs_acceptance); with `key` it accepts exactly that one
    // {sqlserver: {installed, docs}}; {} when the engine does not say
    drivers: () => apiFetch<Record<string, DriverInfo>>('/connections/drivers'),

    // a database: `extra` = the encryption of the form being edited, tried with the stored password
    test: (id: number, key?: KeyAcceptance, extra?: string) =>
      key
        ? accept(id, key)
        : apiFetch<HostKeyResult>(`/connections/${id}/test`, { method: 'POST', ...(extra !== undefined ? { body: { extra } } : {}) }),

    // test of the form BEFORE saving, with only the secret written in the form; stores nothing
    testDraft: (projectId: number, body: ConnectionDraft, key?: KeyAcceptance) => {
      const { accept_host_key: _a, accept_host_key_type: _b, ...rest } = body
      return apiFetch<HostKeyResult>(`/projects/${projectId}/connections/test`, { method: 'POST', body: { ...rest, ...(key ?? {}) } })
    },

    // «Try the call»: the first page of the first call, before saving
    tryApi: (id: number, call: ApiCallDraft) =>
      apiFetch<ApiTryResult>(`/connections/${id}/api/try`, { method: 'POST', body: call }),

    // the files a folder + glob takes on an SFTP connection; with placeholders or
    // variables every expansion, and the values without a file
    sftpFiles: (id: number, body: { folder: string; pattern: string } & Partial<FileTemplatesDraft>) =>
      apiFetch<FilesCheck>(`/connections/${id}/sftp/files`, { method: 'POST', body }),

    // the Excel files a path/glob takes on a SharePoint connection
    sharepointFiles: (id: number, body: { path: string; format?: SharePointFormat } & Partial<FileTemplatesDraft>) =>
      apiFetch<FilesCheck>(`/connections/${id}/sharepoint/files`, { method: 'POST', body }),

    // the objects a folder + glob takes in a bucket of an S3 connection (empty bucket =
    // the connection's default)
    s3Files: (id: number, body: { bucket: string; folder: string; pattern: string } & Partial<FileTemplatesDraft>) =>
      apiFetch<FilesCheck>(`/connections/${id}/s3/files`, { method: 'POST', body }),
    // Google Sheets: the spreadsheets shared with the account (needs the Drive API), the
    // tabs of one given by link or id, the first rows of a tab with their types
    gsheetsSpreadsheets: (id: number) =>
      apiFetch<{ spreadsheets: GsheetsSpreadsheet[]; more: boolean }>(`/connections/${id}/gsheets/spreadsheets`, { method: 'POST' }),
    gsheetsTabs: (id: number, spreadsheet: string) =>
      apiFetch<GsheetsBook>(`/connections/${id}/gsheets/tabs`, { method: 'POST', body: { spreadsheet } }),
    gsheetsPreview: (id: number, tab: GsheetsTabRef) =>
      apiFetch<GsheetsPreview>(`/connections/${id}/gsheets/preview`, { method: 'POST', body: tab }),
    tables: (id: number) => apiFetch<{ tables: string[] }>(`/connections/${id}/tables`),
    // a table's columns and types (the SQL script editor)
    columns: (id: number, table: string) =>
      apiFetch<{ columns: { name: string; dtype: string }[] }>(`/connections/${id}/columns`, { query: { table } }),
  }
}
