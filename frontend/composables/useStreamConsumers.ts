// Stream consumers: a Kafka topic read into a datasource by a pod of its own on Kubernetes
// (docs/specs/stream-consumers.md). The rules are the gateway's (gateway-go/internal/streams);
// the helpers below only tell the form and the page what to offer and what to show, so they
// can be tested without a browser. Names carry `stream` or `Stream`: composables are
// auto-imported everywhere.

export type StreamConsumerState = 'draft' | 'active' | 'paused'
export type StreamColumnType = 'text' | 'integer' | 'number' | 'boolean' | 'timestamp' | 'timestamp_ms' | 'date' | 'json'
export const STREAM_COLUMN_TYPES: StreamColumnType[] = ['text', 'integer', 'number', 'boolean', 'timestamp', 'timestamp_ms', 'date', 'json']
export type StreamStart = 'earliest' | 'latest' | 'time'

/** The limits of the settings (streams.CheckSettings). */
export const STREAM_LIMITS = { rowsMin: 1, rowsMax: 1_000_000, rowsDefault: 100_000, secondsMin: 5, secondsMax: 3_600, secondsDefault: 60, mergePartsMin: 2, mergePartsMax: 60, mergePartsDefault: 12, mergeBelowMin: 1, mergeBelowMax: 1024, mergeBelowDefault: 128 }
/** The most columns a consumer has, and the longest name and path of one (streams.CheckColumns). */
export const STREAM_MAX_COLUMNS = 500
export const STREAM_MAX_NAME = 128
export const STREAM_MAX_PATH_KEYS = 10
/** A pod reports every 30 seconds: no report for 4 of them says it is gone. */
export const STREAM_SILENT_MS = 2 * 60_000

export interface StreamColumn { name: string; type: StreamColumnType; path: string }

export interface StreamSettings {
  batch_rows: number
  batch_seconds: number
  start: StreamStart
  /** RFC 3339, for `time` */
  start_at: string | null
  /** the newest small parts are merged when there are this many (2–60) */
  merge_parts: number
  /** a part under this many MB is small (1–1024) */
  merge_below_mb: number
}

export interface StreamNamed { id: number; name: string | null }

/** What the pod last reported (stream_status.report): every field may be missing. */
export interface StreamReport {
  doing?: string
  waiting?: string
  error?: string
  stopped?: { partition: number; offset: number; reason: string } | null
  lag?: Record<string, number> | null
  batches?: number
  rows?: number
  /** the messages set aside since the pod started */
  rejected?: number
  last_batch_at?: string | null
  pod?: string
  version?: string
  started_at?: string | null
}

/** The last batch committed (stream_status.last_batch). */
export interface StreamLastBatch {
  batch?: number
  rows?: number
  /** the messages set aside in that batch */
  rejected?: number
  from?: Record<string, number>
  to?: Record<string, number>
}

export interface StreamStatus {
  batches: number
  rows: number
  /** the messages set aside, in all */
  rejected?: number
  last_batch_at: string | null
  /** the page's only (the lists leave it out) */
  last_batch?: StreamLastBatch
  reported_at: string | null
  report: StreamReport | null
  /** the page's only: partition → the next offset to read */
  offsets?: Record<string, number>
}

export interface StreamConsumer {
  id: number
  name: string
  description: string
  project_id: number
  state: StreamConsumerState
  topic: string
  format: string
  columns: StreamColumn[]
  settings: StreamSettings
  connection: StreamNamed
  datasource: StreamNamed | null
  /** the datasource of the messages set aside; null for a consumer made before, until it is started again */
  rejects_datasource?: StreamNamed | null
  creator: { id: number; email: string; full_name: string } | null
  created_at: string | null
  updated_at: string | null
  /** something was read from the topic: the topic, connection and columns stay as they are */
  has_read: boolean
  status: StreamStatus | null
  can_edit: boolean
  can_run: boolean
  on_kubernetes: boolean
}

/** What the form sends; a PATCH carries only the fields that changed. */
export interface StreamConsumerSave {
  name?: string
  description?: string
  connection_id?: number
  topic?: string
  format?: string
  columns?: StreamColumn[]
  settings?: StreamSettings
  datasource_name?: string
}

export type StreamEventKind = 'start' | 'stop' | 'failure' | 'recovery'
export const STREAM_EVENT_KINDS: StreamEventKind[] = ['failure', 'recovery', 'start', 'stop']

export interface StreamEvent {
  id: number
  kind: StreamEventKind
  /** where a failure or a recovery was seen; '' for a start or a stop */
  source: 'pod' | 'cluster' | 'merge' | ''
  detail: string
  at: string
  actor: string | null
  consumer: { id: number; name: string; project_id: number }
}

/** A message of a sample (kafkaconn.Message). */
export interface StreamSampleMessage {
  partition: number
  offset: number
  timestamp: string
  key: string | null
  value: string
  truncated: boolean
  json: boolean
}

/** A sample of a topic (kafkaconn.Sampled). */
export interface StreamSample {
  partitions: number
  messages: StreamSampleMessage[]
  columns: { name: string; type: string; path: string }[]
  any_json: boolean
}

export const STREAM_SAMPLE_COUNT = 20

// ── columns ──────────────────────────────────────────────────────────────────

const isType = (t: string): t is StreamColumnType => (STREAM_COLUMN_TYPES as string[]).includes(t)

/** The columns a sample proposes, as the form edits them: a type the pod does not know is text, a path equal to the name is kept as typed. */
export function proposedColumns(sample: Pick<StreamSample, 'columns'> | null | undefined): StreamColumn[] {
  return (sample?.columns ?? []).map((c) => ({ name: c.name, type: isType(c.type) ? c.type : 'text', path: c.path ?? '' }))
}

/** A column name not yet taken (case aside, as the gateway checks): `column`, `column_2`, … */
export function freshColumnName(cols: Pick<StreamColumn, 'name'>[], base = 'column'): string {
  const taken = new Set(cols.map((c) => c.name.toLowerCase()))
  if (!taken.has(base)) return base
  for (let i = 2; ; i++) if (!taken.has(`${base}_${i}`)) return `${base}_${i}`
}

/** One more column, at the end, as text. */
export function addStreamColumn(cols: StreamColumn[]): StreamColumn[] {
  return [...cols, { name: freshColumnName(cols), type: 'text', path: '' }]
}

export function removeStreamColumn(cols: StreamColumn[], i: number): StreamColumn[] {
  return cols.filter((_, k) => k !== i)
}

/** A column moved one place up (-1) or down (1); at the edge, as it was. */
export function moveStreamColumn(cols: StreamColumn[], i: number, by: -1 | 1): StreamColumn[] {
  const j = i + by
  if (i < 0 || i >= cols.length || j < 0 || j >= cols.length) return cols
  const out = [...cols]
  ;[out[i], out[j]] = [out[j], out[i]]
  return out
}

/** The columns as they go to the gateway: names and paths trimmed. */
export function tidyStreamColumns(cols: StreamColumn[]): StreamColumn[] {
  return cols.map((c) => ({ name: c.name.trim(), type: c.type, path: c.path.trim() }))
}

/** What is wrong with the columns before the gateway says it (its checks, in its words' meaning): a message key and values, or null. */
export function streamColumnsProblem(cols: StreamColumn[]): { key: string; values?: Record<string, string | number> } | null {
  if (!cols.length) return { key: 'columnsNone' }
  if (cols.length > STREAM_MAX_COLUMNS) return { key: 'columnsTooMany', values: { n: STREAM_MAX_COLUMNS } }
  const seen = new Set<string>()
  for (const raw of cols) {
    const c = { name: raw.name.trim(), type: raw.type, path: raw.path.trim() }
    if (!c.name || c.name.length > STREAM_MAX_NAME) return { key: 'columnNameLength', values: { name: c.name || '…', n: STREAM_MAX_NAME } }
    if (c.name.startsWith('_')) return { key: 'columnNameUnderscore', values: { name: c.name } }
    if (seen.has(c.name.toLowerCase())) return { key: 'columnNameTwice', values: { name: c.name } }
    seen.add(c.name.toLowerCase())
    if (!isType(c.type)) return { key: 'columnType', values: { name: c.name } }
    if (c.path) {
      const keys = c.path.split('.')
      if (keys.length > STREAM_MAX_PATH_KEYS || keys.some((k) => !k)) return { key: 'columnPath', values: { name: c.name, n: STREAM_MAX_PATH_KEYS } }
    }
  }
  return null
}

export function sameStreamColumns(a: StreamColumn[], b: StreamColumn[]): boolean {
  const x = tidyStreamColumns(a)
  const y = tidyStreamColumns(b)
  return x.length === y.length && x.every((c, i) => c.name === y[i].name && c.type === y[i].type && c.path === y[i].path)
}

// ── what is locked ───────────────────────────────────────────────────────────

/** Why the topic, connection, format and columns are shown locked: 'active' (stop it first), 'read' (it has read from its topic), or '' (free). A consumer that is on is told first: that is the answer the gateway gives first. */
export type StreamLock = '' | 'active' | 'read'
export function streamLock(c: Pick<StreamConsumer, 'state' | 'has_read'> | null | undefined): StreamLock {
  if (!c) return ''
  if (c.state === 'active') return 'active'
  return c.has_read ? 'read' : ''
}

// ── settings ─────────────────────────────────────────────────────────────────

export function defaultStreamSettings(): StreamSettings {
  return { batch_rows: STREAM_LIMITS.rowsDefault, batch_seconds: STREAM_LIMITS.secondsDefault, start: 'earliest', start_at: null, merge_parts: STREAM_LIMITS.mergePartsDefault, merge_below_mb: STREAM_LIMITS.mergeBelowDefault }
}

/** The settings as the gateway holds them (a moment only for `time`), to compare and to send. */
const L = STREAM_LIMITS
export function normalSettings(s: StreamSettings): StreamSettings {
  return {
    batch_rows: Number(s.batch_rows), batch_seconds: Number(s.batch_seconds), start: s.start, start_at: s.start === 'time' ? (s.start_at ?? null) : null,
    // the gateway reads 0 or none as the default: so do we, to compare
    merge_parts: Number(s.merge_parts) || L.mergePartsDefault, merge_below_mb: Number(s.merge_below_mb) || L.mergeBelowDefault,
  }
}

export function sameStreamSettings(a: StreamSettings, b: StreamSettings): boolean {
  const x = normalSettings(a)
  const y = normalSettings(b)
  return x.batch_rows === y.batch_rows && x.batch_seconds === y.batch_seconds && x.start === y.start && x.start_at === y.start_at
    && x.merge_parts === y.merge_parts && x.merge_below_mb === y.merge_below_mb
}

/** What is wrong with the settings before the gateway says it, as a message key and values, or null. */
export function streamSettingsProblem(s: StreamSettings): { key: string; values?: Record<string, string | number> } | null {
  const L = STREAM_LIMITS
  if (!Number.isInteger(Number(s.batch_rows)) || s.batch_rows < L.rowsMin || s.batch_rows > L.rowsMax) return { key: 'rowsRange', values: { min: L.rowsMin, max: L.rowsMax } }
  if (!Number.isInteger(Number(s.batch_seconds)) || s.batch_seconds < L.secondsMin || s.batch_seconds > L.secondsMax) return { key: 'secondsRange', values: { min: L.secondsMin, max: L.secondsMax } }
  const mp = s.merge_parts == null ? L.mergePartsDefault : Number(s.merge_parts)
  if (!Number.isInteger(mp) || mp < L.mergePartsMin || mp > L.mergePartsMax) return { key: 'mergePartsRange', values: { min: L.mergePartsMin, max: L.mergePartsMax } }
  const mb = s.merge_below_mb == null ? L.mergeBelowDefault : Number(s.merge_below_mb)
  if (!Number.isInteger(mb) || mb < L.mergeBelowMin || mb > L.mergeBelowMax) return { key: 'mergeBelowRange', values: { min: L.mergeBelowMin, max: L.mergeBelowMax } }
  if (s.start === 'time' && !(s.start_at && !Number.isNaN(Date.parse(s.start_at)))) return { key: 'startAtNeeded' }
  return null
}

/** An RFC 3339 moment for a `datetime-local` field (the zone of the browser), and back. */
export function momentToLocalInput(iso: string | null | undefined): string {
  if (!iso) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`
}
export function localInputToMoment(v: string): string | null {
  if (!v) return null
  const d = new Date(v)
  return Number.isNaN(d.getTime()) ? null : d.toISOString()
}

// ── the form's body ──────────────────────────────────────────────────────────

/** What the form holds. */
export interface StreamDraft {
  name: string
  description: string
  connection_id: number | null
  topic: string
  format: string
  columns: StreamColumn[]
  settings: StreamSettings
  datasource_name: string
}

export function draftOf(c: StreamConsumer): StreamDraft {
  return {
    name: c.name, description: c.description, connection_id: c.connection.id, topic: c.topic, format: c.format,
    columns: c.columns.map((x) => ({ ...x })), settings: { ...defaultStreamSettings(), ...c.settings }, datasource_name: '',
  }
}

export function emptyDraft(): StreamDraft {
  return { name: '', description: '', connection_id: null, topic: '', format: 'json', columns: [], settings: defaultStreamSettings(), datasource_name: '' }
}

/** What is wrong with a draft, as a message key and values (`streamConsumer.problem_<key>`), or null. `lock`: the fields kept as they are are not asked again. */
export function draftProblem(d: StreamDraft, lock: StreamLock = ''): { key: string; values?: Record<string, string | number> } | null {
  if (!d.name.trim()) return { key: 'nameRequired' }
  if (!lock) {
    if (d.connection_id == null) return { key: 'connectionRequired' }
    const topic = d.topic.trim()
    if (!topic) return { key: 'topicRequired' }
    if (topic.length > 249 || !/^[A-Za-z0-9._-]+$/.test(topic)) return { key: 'topicInvalid' }
    const cols = streamColumnsProblem(d.columns)
    if (cols) return { key: cols.key, values: cols.values }
  }
  return streamSettingsProblem(d.settings)
}

/** The body of a creation: everything, with the datasource's name (the consumer's when empty). */
export function createBody(d: StreamDraft): StreamConsumerSave {
  const body: StreamConsumerSave = {
    name: d.name.trim(), description: d.description.trim(), connection_id: d.connection_id!, topic: d.topic.trim(), format: d.format,
    columns: tidyStreamColumns(d.columns), settings: normalSettings(d.settings),
  }
  if (d.datasource_name.trim()) body.datasource_name = d.datasource_name.trim()
  return body
}

/**
 * The body of an edit: only what the person changed. The settings go back only when touched
 * (a page that sends them back unchanged would re-write what the gateway read leniently); the
 * fields a lock keeps are never sent.
 */
export function patchBody(c: StreamConsumer, d: StreamDraft): StreamConsumerSave {
  const body: StreamConsumerSave = {}
  if (d.name.trim() !== c.name) body.name = d.name.trim()
  if (d.description.trim() !== c.description) body.description = d.description.trim()
  if (!streamLock(c)) {
    if (d.connection_id != null && d.connection_id !== c.connection.id) body.connection_id = d.connection_id
    if (d.topic.trim() !== c.topic) body.topic = d.topic.trim()
    if (d.format !== c.format) body.format = d.format
    if (!sameStreamColumns(d.columns, c.columns)) body.columns = tidyStreamColumns(d.columns)
  }
  if (!sameStreamSettings(d.settings, c.settings)) body.settings = normalSettings(d.settings)
  return body
}

/** Whether a draft differs from the consumer it was made from. */
export function draftDirty(c: StreamConsumer | null, d: StreamDraft): boolean {
  return c ? Object.keys(patchBody(c, d)).length > 0 : true
}

/** The Kafka connections among a list. */
export function kafkaConnections<T extends { db_type: string }>(list: T[]): T[] {
  return list.filter((c) => c.db_type === 'kafka')
}

// ── what the page shows of the pod ───────────────────────────────────────────

/** The partitions of a lag (or of the offsets), in order, with their number. */
export function partitionRows(map: Record<string, number> | null | undefined): { partition: number; value: number }[] {
  return Object.entries(map ?? {}).map(([p, v]) => ({ partition: Number(p), value: Number(v) })).sort((a, b) => a.partition - b.partition)
}

/** The messages the consumer is behind by, all partitions together. */
export function totalLag(lag: Record<string, number> | null | undefined): number {
  return Object.values(lag ?? {}).reduce((s, n) => s + (Number.isFinite(Number(n)) ? Number(n) : 0), 0)
}

/** A consumer that is on and whose pod has said nothing for two minutes: since when, or null. A pod that has not yet reported at all is not silent: it is starting. */
export function podSilentSince(c: Pick<StreamConsumer, 'state' | 'status'>, now: number = Date.now()): string | null {
  if (c.state !== 'active') return null
  const at = c.status?.reported_at
  if (!at) return null
  const t = Date.parse(at)
  return Number.isNaN(t) || now - t <= STREAM_SILENT_MS ? null : at
}

/** Whether a consumer that is on has never been heard from yet. */
export function awaitingFirstReport(c: Pick<StreamConsumer, 'state' | 'status'>): boolean {
  return c.state === 'active' && !c.status?.reported_at
}

/** Why a consumer cannot be started, as a message key; '' when it can. */
export function startBlocker(c: Pick<StreamConsumer, 'on_kubernetes' | 'state'>): '' | 'kubernetes' {
  return c.state !== 'active' && !c.on_kubernetes ? 'kubernetes' : ''
}

/** The pod's report, with what is missing filled; `{}` when it never reported. */
export function reportOf(c: Pick<StreamConsumer, 'status'>): Required<Pick<StreamReport, 'doing' | 'waiting' | 'error'>> & StreamReport {
  const r = (c.status?.report ?? {}) as StreamReport
  return { ...r, doing: r.doing ?? '', waiting: r.waiting ?? '', error: r.error ?? '' }
}

/** The messages set aside, in all (the commits' total); 0 when none or never read. */
export const rejectedCount = (c: Pick<StreamConsumer, 'status'>): number => Math.max(0, Number(c.status?.rejected) || 0)
/** Whether the page puts the rejected messages forward: some were set aside. */
export const showRejected = (c: Pick<StreamConsumer, 'status'>): boolean => rejectedCount(c) > 0
/** The name the rejected messages' datasource is made with (the gateway's rule). */
export const rejectsName = (datasourceName: string, consumerName: string): string => `${datasourceName.trim() || consumerName.trim()} – rejected`

/** The tone of a state's tag. */
export function stateTone(state: StreamConsumerState): 'on' | 'off' | 'new' {
  return state === 'active' ? 'on' : state === 'paused' ? 'off' : 'new'
}

/** Whether an event kind is a bad one. */
export const isBadEvent = (k: StreamEventKind) => k === 'failure'

// ── the calls ────────────────────────────────────────────────────────────────

export function useStreamConsumers() {
  const { apiFetch } = useApiClient()
  return {
    list: () => apiFetch<StreamConsumer[]>('/stream-consumers'),
    listByProject: (projectId: number) => apiFetch<StreamConsumer[]>(`/projects/${projectId}/stream-consumers`),
    get: (id: number) => apiFetch<StreamConsumer>(`/stream-consumers/${id}`),
    create: (projectId: number, body: StreamConsumerSave) =>
      apiFetch<StreamConsumer>(`/projects/${projectId}/stream-consumers`, { method: 'POST', body }),
    update: (id: number, body: StreamConsumerSave) => apiFetch<StreamConsumer>(`/stream-consumers/${id}`, { method: 'PATCH', body }),
    remove: (id: number) => apiFetch<void>(`/stream-consumers/${id}`, { method: 'DELETE' }),
    start: (id: number) => apiFetch<StreamConsumer>(`/stream-consumers/${id}/start`, { method: 'POST' }),
    stop: (id: number) => apiFetch<StreamConsumer>(`/stream-consumers/${id}/stop`, { method: 'POST' }),
    topics: (connectionId: number, internal = false) =>
      apiFetch<{ topics: { name: string; partitions: number }[] }>(`/connections/${connectionId}/kafka/topics`, { method: 'POST', body: { internal } }),
    sample: (connectionId: number, topic: string, from: 'oldest' | 'newest', count = STREAM_SAMPLE_COUNT) =>
      apiFetch<StreamSample>(`/connections/${connectionId}/kafka/sample`, { method: 'POST', body: { topic, from, count } }),
    events: (id: number, limit = 20) => apiFetch<StreamEvent[]>(`/stream-consumers/${id}/events?limit=${limit}`),
    allEvents: (p: { kind?: string; q?: string; limit: number; offset: number }) => {
      const s = new URLSearchParams()
      if (p.kind) s.set('kind', p.kind)
      if (p.q) s.set('q', p.q)
      s.set('limit', String(p.limit))
      s.set('offset', String(p.offset))
      return apiFetch<{ items: StreamEvent[]; total: number }>(`/stream-events?${s.toString()}`)
    },
  }
}
