<script setup lang="ts">
// Dialog creating/editing a database connection, with an in-place test. The password is
// never shown: when editing, empty field = do not change it.
import { computed, ref, watch, nextTick } from 'vue'
import { useI18n } from 'vue-i18n'
import { Plug, X, XCircle, LoaderCircle, KeyRound, ShieldCheck, ShieldAlert, TriangleAlert, Info, FileUp, Share2 } from 'lucide-vue-next'
import CopyMark from '~/components/ui/CopyMark.vue'
import { errMessage } from '~/composables/useApi'
import { useDialogA11y } from '~/composables/useDialogA11y'
import { addressMoved, weakerTls } from '~/composables/connectionSecret'
import {
  useConnections,
  DB_TYPES,
  type ConnectionDraft,
  type DriverInfo,
  type ConnectionInfo,
  type HostKeyResult,
  type GsheetsTestResult,
  type MlflowTestResult,
  type KafkaTestResult,
} from '~/composables/useConnections'

const props = defineProps<{
  open: boolean
  projectId: number
  existing?: ConnectionInfo | null // set = edit
  error?: string
  busy?: boolean
}>()
const emit = defineEmits<{
  (e: 'confirm', draft: ConnectionDraft): void
  (e: 'cancel'): void
}>()

const connApi = useConnections()
const { t } = useI18n()

// initial focus on the card, Tab confined, Esc working, focus given back
const card = ref<HTMLElement | null>(null)
useDialogA11y(card, () => props.open, () => emit('cancel'), { resizes: true })

const name = ref('')
const description = ref('')
const dbType = ref('postgresql')
const host = ref('')
const port = ref<string>('')
const username = ref('')
const password = ref('')
const database = ref('')
const dbSchema = ref('')

// SMTP: sender, encryption and allowed domains have no column of their own and travel in
// the `extra` field (JSON). Here they stay four normal fields.
const fromAddress = ref('')
const fromName = ref('')
const tls = ref('starttls')
const allowedDomains = ref('')

// Databases: the encryption (`extra.tls`) and, to verify a server whose certificate a
// company's own authority signed, that authority's certificate (`extra.ca_cert`: PEM,
// public; Microsoft's SQL Server driver reads the system's store only, so not there).
// A connection saved before the choice has no `tls`: it keeps what its driver did
// («legacy», offered only to it, sent as no `tls` at all) until someone picks another.
// A new one starts verified.
type DbTls = 'legacy' | 'verify' | 'trust' | 'none'
const DB_KINDS = ['postgresql', 'mysql', 'mariadb', 'clickhouse', 'trino', 'oracle', 'sqlserver']
const dbTls = ref<DbTls>('verify')
const caCert = ref('')
const wasLegacy = ref(false)

const isEdit = computed(() => !!props.existing)
const isDb = computed(() => DB_KINDS.includes(dbType.value))
// what a connection without the choice keeps doing, as its driver did
const LEGACY_LABELS: Record<string, string> = {
  postgresql: 'connectionDialog.dbTlsLegacyPrefer',
  mysql: 'connectionDialog.dbTlsLegacyPrefer',
  mariadb: 'connectionDialog.dbTlsLegacyPrefer',
  clickhouse: 'connectionDialog.dbTlsLegacyClickhouse',
  trino: 'connectionDialog.dbTlsLegacyTrino',
  oracle: 'connectionDialog.dbTlsLegacyPlain',
}
const tlsOptions = computed(() => [
  ...(wasLegacy.value && LEGACY_LABELS[dbType.value] ? [{ value: 'legacy', label: t(LEGACY_LABELS[dbType.value]) }] : []),
  { value: 'verify', label: t('connectionDialog.dbTlsVerify') },
  { value: 'trust', label: t('connectionDialog.dbTlsTrust') },
  { value: 'none', label: t('connectionDialog.dbTlsNone') },
])
const takesCa = computed(() => dbTls.value === 'verify' && dbType.value !== 'sqlserver')
// object storage: the same columns, different labels (host=endpoint, etc.)
const isS3 = computed(() => dbType.value === 's3')
const isSmtp = computed(() => dbType.value === 'smtp')
// SharePoint: the same columns, other labels (host=site, username=client id,
// password=secret, database=tenant); the document library lives in `extra`
const isSp = computed(() => dbType.value === 'sharepoint')
const library = ref('')

// SFTP: password OR private key (`extra.auth`), and the server's host key, accepted
// in two steps and never with a credential sent first: a test SHOWS a key that is
// not accepted (the engine closes without authenticating); the user compares it
// and presses «Accept this key», a second test naming the key, which only then
// sends the credentials. In the form of a new or changed connection the accepted
// key is kept and stored on save; on a saved connection it is stored at once.
const isSftp = computed(() => dbType.value === 'sftp')
const sftpAuth = ref<'password' | 'key'>('password')
const privateKey = ref('')
const passphrase = ref('')
// the key accepted in the form's test (credentials checked against it), stored on save
const seenKey = ref<{ type: string; fingerprint: string } | null>(null)
// a key the server offers that is not accepted: shown, waiting for «Accept this key»
const pendingKey = ref<{ type: string; fingerprint: string; changed: boolean; previous: string; saved: boolean } | null>(null)
// the key accepted by a test of the saved connection, while the dialog is open
const acceptedKey = ref<{ type: string; fingerprint: string } | null>(null)
const currentKey = computed(() =>
  acceptedKey.value ??
  (props.existing?.host_key_fingerprint
    ? { type: props.existing.host_key_type ?? '', fingerprint: props.existing.host_key_fingerprint }
    : null),
)

// HTTP API: host = the base URL; the secret of the chosen authentication goes in the
// password field (API key, token, password or client secret); the user in `username`
// (basic user, OAuth2 client id); the rest in `extra`. Default headers are edited as
// text, one «Name: value» per line. The secret and the headers are sent only to the
// base URL's host (the engine enforces it), so a new host needs the secret again.
type ApiAuth = 'none' | 'api_key' | 'bearer' | 'basic' | 'oauth2'
const API_AUTHS: ApiAuth[] = ['none', 'api_key', 'bearer', 'basic', 'oauth2']
const isApi = computed(() => dbType.value === 'api')
const apiAuth = ref<ApiAuth>('api_key')
const keyName = ref('')
const keyIn = ref<'header' | 'query'>('header')
const tokenUrl = ref('')
const scope = ref('')
const clientAuth = ref<'body' | 'basic'>('body')
const apiHeaders = ref('')
const testPath = ref('')
const apiUsesUser = computed(() => apiAuth.value === 'basic' || apiAuth.value === 'oauth2')

// MLflow: a tracking server outside Tabularia. host = the tracking URI; the basic user in
// `username`; the basic password or the bearer token in the password field (encrypted at
// rest, never shown again); the rest in `extra`. The secret goes only to the server's
// address, so a new address, user or kind of authentication needs it typed again.
type MlAuth = 'none' | 'basic' | 'bearer'
const ML_AUTHS: MlAuth[] = ['none', 'basic', 'bearer']
const isMl = computed(() => dbType.value === 'mlflow')
const mlAuth = ref<MlAuth>('none')
const mlVerify = ref(true)
const mlCa = ref('')
const mlUi = ref('')

// Kafka (docs/specs/stream-connection.md): the bootstrap servers in host; how they are reached
// (`extra.security`); SASL's mechanism, user and password; TLS verified against the system's
// authorities or the connection's own. The password does not follow the connection to other
// servers, another user or another mechanism (the gateway refuses it too).
type KfSecurity = 'plaintext' | 'tls' | 'sasl_plaintext' | 'sasl_tls'
const KF_SECURITIES: KfSecurity[] = ['tls', 'sasl_tls', 'sasl_plaintext', 'plaintext']
const KF_MECHANISMS = ['PLAIN', 'SCRAM-SHA-256', 'SCRAM-SHA-512']
const isKafka = computed(() => dbType.value === 'kafka')
const kfSecurity = ref<KfSecurity>('tls')
const kfMechanism = ref('PLAIN')
const kfVerify = ref(true)
const kfCa = ref('')
const kfSasl = computed(() => kfSecurity.value === 'sasl_plaintext' || kfSecurity.value === 'sasl_tls')
const kfTls = computed(() => kfSecurity.value === 'tls' || kfSecurity.value === 'sasl_tls')

// Google Sheets: a service account's JSON key, pasted or read from its file, travels as
// the password (encrypted at rest, never shown again). The gateway reads the account's
// email and project from it; here the same two are read only to show, before saving,
// whom to share the spreadsheets with.
const isGs = computed(() => dbType.value === 'gsheets')
const gsKey = ref('')
const gsFile = ref<HTMLInputElement | null>(null)
const gsAccount = computed<{ email: string; project: string } | null>(() => {
  const text = gsKey.value.trim()
  if (!text) return null
  try {
    const k = JSON.parse(text)
    if (k && k.type === 'service_account' && typeof k.client_email === 'string') {
      return { email: k.client_email, project: typeof k.project_id === 'string' ? k.project_id : '' }
    }
  } catch { /* not JSON yet: the gateway's message says what it is */ }
  return null
})
// a key typed that is not a service account's: said at once, not only by the gateway
const gsKeyWrong = computed(() => !!gsKey.value.trim() && !gsAccount.value)
async function pickKeyFile(ev: Event) {
  const input = ev.target as HTMLInputElement
  const file = input.files?.[0]
  if (file) gsKey.value = (await file.text()).trim()
  input.value = '' // the same file chosen again is read again
}

function headersToText(h: unknown): string {
  if (!h || typeof h !== 'object' || Array.isArray(h)) return ''
  return Object.entries(h as Record<string, string>).map(([k, v]) => `${k}: ${v}`).join('\n')
}
function textToHeaders(text: string): Record<string, string> {
  const out: Record<string, string> = {}
  for (const line of text.split('\n')) {
    const i = line.indexOf(':')
    if (i > 0) out[line.slice(0, i).trim()] = line.slice(i + 1).trim()
  }
  return out
}
function originOf(url: string): string {
  try { const u = new URL(url.trim()); return `${u.protocol}//${u.host}` } catch { return url.trim() }
}

watch(
  () => props.open,
  (open) => {
    if (!open) return
    testResult.value = null
    showExample.value = false
    const c = props.existing
    name.value = c?.name ?? ''
    description.value = c?.description ?? ''
    dbType.value = c?.db_type ?? 'postgresql'
    host.value = c?.host ?? ''
    port.value = c?.port != null ? String(c.port) : ''
    username.value = c?.username ?? ''
    password.value = '' // never prefilled
    database.value = c?.database ?? ''
    dbSchema.value = c?.db_schema ?? ''
    // `extra` is opaque JSON: if a connection saved by hand had broken it, the form must open
    // anyway — it starts again from the defaults
    let opts: Record<string, any> = {}
    try {
      const parsed = JSON.parse(c?.extra || '{}')
      if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) opts = parsed
    } catch { /* unreadable JSON: empty fields */ }
    library.value = opts.library ?? ''
    fromAddress.value = opts.from_address ?? ''
    fromName.value = opts.from_name ?? ''
    tls.value = opts.tls ?? 'starttls'
    const savedTls = ['verify', 'trust', 'none'].includes(opts.tls) ? (opts.tls as DbTls) : null
    wasLegacy.value = !!c && DB_KINDS.includes(c.db_type) && c.db_type !== 'sqlserver' && !savedTls
    dbTls.value = savedTls ?? (wasLegacy.value ? 'legacy' : 'verify')
    caCert.value = typeof opts.ca_cert === 'string' ? opts.ca_cert : ''
    allowedDomains.value = Array.isArray(opts.allowed_domains)
      ? opts.allowed_domains.join(', ')
      : (opts.allowed_domains ?? '')
    sftpAuth.value = opts.auth === 'key' ? 'key' : 'password'
    apiAuth.value = c?.db_type === 'api' && API_AUTHS.includes(opts.auth) ? opts.auth : 'api_key'
    keyName.value = opts.key_name ?? ''
    keyIn.value = opts.key_in === 'query' ? 'query' : 'header'
    tokenUrl.value = opts.token_url ?? ''
    scope.value = opts.scope ?? ''
    clientAuth.value = opts.client_auth === 'basic' ? 'basic' : 'body'
    apiHeaders.value = headersToText(opts.headers)
    testPath.value = opts.test_path ?? ''
    mlAuth.value = c?.db_type === 'mlflow' && ML_AUTHS.includes(opts.auth) ? opts.auth : 'none'
    mlVerify.value = opts.verify_tls !== false
    mlCa.value = typeof opts.ca_cert === 'string' ? opts.ca_cert : ''
    mlUi.value = typeof opts.ui_url === 'string' ? opts.ui_url : ''
    kfSecurity.value = c?.db_type === 'kafka' && KF_SECURITIES.includes(opts.security) ? opts.security : 'tls'
    kfMechanism.value = KF_MECHANISMS.includes(opts.mechanism) ? opts.mechanism : 'PLAIN'
    kfVerify.value = opts.verify_tls !== false
    kfCa.value = c?.db_type === 'kafka' && typeof opts.ca_cert === 'string' ? opts.ca_cert : ''
    gsKey.value = '' // never shown, like the password
    privateKey.value = '' // never shown, like the password
    passphrase.value = ''
    seenKey.value = null
    acceptedKey.value = null
    pendingKey.value = null
  },
)

// Optional drivers this installation lacks (SQL Server's is Microsoft's, not in the
// published images): the type stays selectable — a connection can be prepared before
// the driver is added — but the list and the form say it, with the guide. Asked once
// per page; an engine that does not answer marks nothing.
const drivers = ref<Record<string, DriverInfo>>({})
let driversAsked = false
watch(
  () => props.open,
  (open) => {
    if (!open || driversAsked) return
    driversAsked = true
    connApi.drivers().then((d) => { drivers.value = d ?? {} }).catch(() => { driversAsked = false })
  },
  { immediate: true },
)
const missingDriver = computed(() => (drivers.value[dbType.value]?.installed === false ? drivers.value[dbType.value] : null))
const typeOptions = computed(() =>
  DB_TYPES.map((o) => ({
    ...o,
    connType: o.value,
    ...(drivers.value[o.value]?.installed === false ? { hint: t('connectionDialog.driverNotInstalledHint') } : {}),
  })),
)

// a key seen for one address says nothing about another
watch([host, port, username], () => { seenKey.value = null; pendingKey.value = null })

// the kind's default port, as a hint (empty = that one)
const DEFAULT_PORTS: Record<string, string> = {
  postgresql: '5432', mysql: '3306', mariadb: '3306', clickhouse: '8123', trino: '8080', oracle: '1521', sqlserver: '1433', smtp: '587',
  sftp: '22',
}
// encrypted, ClickHouse and Trino speak HTTPS and Oracle TCPS on a port of their own
const TLS_PORTS: Record<string, string> = { clickhouse: '8443', trino: '8443', oracle: '2484' }
const portPlaceholder = computed(() =>
  (isDb.value && (dbTls.value === 'verify' || dbTls.value === 'trust') && TLS_PORTS[dbType.value]) || (DEFAULT_PORTS[dbType.value] ?? ''),
)

// «(i)» beside the type: the fields of that type filled with an example, under the same
// labels as the form, and a tip. It follows the authentication chosen for SFTP and HTTP
// APIs. The values are made up: nothing is copied into the form.
const showExample = ref(false)
const infoBtn = ref<HTMLButtonElement | null>(null)
// the close button goes away with the box: the focus back on the (i), inside the dialog
function closeExample() {
  showExample.value = false
  nextTick(() => infoBtn.value?.focus())
}
const SECRET = '••••••••'
const exampleRows = computed<[string, string][]>(() => {
  const L = (k: string) => t(k)
  const db = (host: string, port: string, user: string, database: string, schema: string, dbLabel = 'connectionDialog.databaseLabel'): [string, string][] => [
    [L('connectionDialog.hostLabel'), host],
    [L('connectionDialog.portLabel'), port],
    [L('connectionDialog.usernameLabel'), user],
    [L('connectionDialog.passwordLabel'), SECRET],
    [L(dbLabel), database],
    ...(schema ? [[L('connectionDialog.schemaLabel'), schema] as [string, string]] : []),
  ]
  const verified: [string, string] = [L('connectionDialog.dbTlsLabel'), L('connectionDialog.dbTlsVerify')]
  switch (dbType.value) {
    case 'postgresql': return [...db('db.example.com', '5432', 'tabularia_reader', 'sales', 'public'), verified]
    case 'mysql': return [...db('mysql.example.com', '3306', 'reporting', 'shop', ''), verified]
    case 'mariadb': return [...db('mariadb.example.com', '3306', 'reporting', 'shop', ''), verified]
    case 'clickhouse': return [...db('clickhouse.example.com', '8443', 'reader', 'analytics', ''), verified]
    case 'trino': return [...db('trino.example.com', '8443', 'analyst', 'hive', 'sales', 'connectionDialog.catalogLabel'), verified]
    case 'oracle': return [...db('oracle.example.com', '2484', 'REPORTING', 'ORCLPDB1', 'HR', 'connectionDialog.serviceNameLabel'), verified]
    case 'sqlserver': return [...db('sql.example.com', '1433', 'reporting', 'Sales', 'dbo'), verified]
    case 's3': return [
      [L('connectionDialog.endpointLabel'), 'https://s3.eu-west-1.amazonaws.com'],
      [L('connectionDialog.accessKeyLabel'), 'AKIAIOSFODNN7EXAMPLE'],
      [L('connectionDialog.secretKeyLabel'), SECRET],
      [L('connectionDialog.bucketLabel'), 'company-data'],
      [L('connectionDialog.regionLabel'), 'eu-west-1'],
    ]
    case 'smtp': return [
      [L('connectionDialog.smtpHostLabel'), 'smtp.office365.com'],
      [L('connectionDialog.portLabel'), '587'],
      [L('connectionDialog.usernameLabel'), 'reports@example.com'],
      [L('connectionDialog.passwordLabel'), SECRET],
      [L('connectionDialog.fromAddressLabel'), 'reports@example.com'],
      [L('connectionDialog.fromNameLabel'), 'Tabularia'],
      [L('connectionDialog.tlsLabel'), 'STARTTLS (587)'],
      [L('connectionDialog.allowedDomainsLabel'), 'example.com'],
    ]
    case 'sharepoint': return [
      [L('sharepoint.siteLabel'), 'https://contoso.sharepoint.com/sites/Finance'],
      [L('sharepoint.clientIdLabel'), '11111111-2222-3333-4444-555555555555'],
      [L('sharepoint.secretLabel'), SECRET],
      [L('sharepoint.tenantLabel'), '66666666-7777-8888-9999-000000000000'],
      [L('sharepoint.libraryLabel'), 'Documents'],
    ]
    case 'sftp': return [
      [L('sftp.hostLabel'), 'sftp.example.com'],
      [L('connectionDialog.portLabel'), '22'],
      [L('connectionDialog.usernameLabel'), 'exports'],
      [L('sftp.authLabel'), sftpAuth.value === 'key' ? L('sftp.authKey') : L('sftp.authPassword')],
      sftpAuth.value === 'key'
        ? [L('sftp.privateKeyLabel'), '-----BEGIN OPENSSH PRIVATE KEY----- …']
        : [L('connectionDialog.passwordLabel'), SECRET],
    ]
    case 'gsheets': return [
      [L('gsheets.keyLabel'), '{ "type": "service_account", "project_id": "acme-data", "private_key": "-----BEGIN PRIVATE KEY----- …", "client_email": "tabularia-reader@acme-data.iam.gserviceaccount.com", … }'],
      [L('gsheets.accountLabel'), 'tabularia-reader@acme-data.iam.gserviceaccount.com'],
    ]
    case 'kafka': {
      const rows: [string, string][] = [
        [L('kafkaConn.serversLabel'), 'broker-1.example.com:9092,broker-2.example.com:9092'],
        [L('kafkaConn.securityLabel'), L(`kafkaConn.security_${kfSecurity.value}`)],
      ]
      if (kfSasl.value) rows.push([L('kafkaConn.mechanismLabel'), kfMechanism.value], [L('connectionDialog.usernameLabel'), 'tabularia'], [L('connectionDialog.passwordLabel'), SECRET])
      return rows
    }
    case 'mlflow': {
      const rows: [string, string][] = [
        [L('mlflowConn.uriLabel'), 'https://mlflow.example.com'],
        [L('mlflowConn.authLabel'), L(`mlflowConn.auth_${mlAuth.value}`)],
      ]
      if (mlAuth.value === 'basic') rows.push([L('connectionDialog.usernameLabel'), 'tabularia'])
      if (mlAuth.value !== 'none') rows.push([L(`mlflowConn.secret_${mlAuth.value}`), SECRET])
      rows.push([L('mlflowConn.verifyLabel'), L('mlflowConn.verifyOn')], [L('mlflowConn.uiUrlLabel'), 'https://mlflow.example.com'])
      return rows
    }
    case 'api': {
      const rows: [string, string][] = [[L('apiSource.baseUrlLabel'), 'https://api.example.com/v1']]
      const auth = apiAuth.value
      rows.push([L('apiSource.authLabel'), L({ none: 'apiSource.authNone', api_key: 'apiSource.authApiKey', bearer: 'apiSource.authBearer', basic: 'apiSource.authBasic', oauth2: 'apiSource.authOauth2' }[auth])])
      if (auth === 'api_key') rows.push([L('apiSource.keyNameLabel'), 'X-API-Key'], [L('apiSource.keyInLabel'), L('apiSource.keyInHeader')])
      if (auth === 'basic') rows.push([L('connectionDialog.usernameLabel'), 'reports'])
      if (auth === 'oauth2') rows.push(
        [L('apiSource.clientIdLabel'), 'tabularia'],
        [L('apiSource.tokenUrlLabel'), 'https://login.example.com/oauth2/token'],
        [L('apiSource.scopeLabel'), 'read'],
      )
      if (auth !== 'none') rows.push([L(`apiSource.secret_${auth}`), SECRET])
      rows.push([L('apiSource.defaultHeadersLabel'), 'Accept: application/json'], [L('apiSource.testPathLabel'), '/status'])
      return rows
    }
    default: return []
  }
})
const typeLabel = computed(() => DB_TYPES.find((o) => o.value === dbType.value)?.label ?? dbType.value)
const exampleTip = computed(() => t(`connectionExamples.tips.${dbType.value}`))

function draft(): ConnectionDraft {
  return {
    name: name.value.trim(),
    description: description.value,
    db_type: dbType.value,
    host: host.value.trim(),
    port: port.value.trim() && !isApi.value && !isMl.value && !isKafka.value ? Number(port.value) : null,
    username: (isApi.value && !apiUsesUser.value) || (isMl.value && mlAuth.value !== 'basic') || (isKafka.value && !kfSasl.value) ? '' : username.value,
    // SFTP with the key method, or an API without authentication: the password field
    // is hidden, nothing to send
    password: isGs.value ? gsKey.value.trim() : (isSftp.value && sftpAuth.value === 'key') || (isApi.value && apiAuth.value === 'none') || (isMl.value && mlAuth.value === 'none') || (isKafka.value && !kfSasl.value) ? '' : password.value,
    database: database.value.trim(),
    db_schema: dbSchema.value.trim(),
    ...(isSftp.value && sftpAuth.value === 'key' && privateKey.value.trim() ? { private_key: privateKey.value } : {}),
    ...(isSftp.value && sftpAuth.value === 'key' && passphrase.value ? { private_key_passphrase: passphrase.value } : {}),
    ...(isSftp.value && seenKey.value ? { accept_host_key: seenKey.value.fingerprint, accept_host_key_type: seenKey.value.type } : {}),
    // always sent: for the other kinds it stays an empty object, and omitting it when
    // editing would mean «do not touch it», which here is never the intention
    extra: JSON.stringify(
      isKafka.value
        ? {
            security: kfSecurity.value,
            ...(kfSasl.value ? { mechanism: kfMechanism.value } : {}),
            ...(kfTls.value ? { verify_tls: kfVerify.value } : {}),
            ...(kfTls.value && kfVerify.value && kfCa.value.trim() ? { ca_cert: kfCa.value.trim() } : {}),
          }
        : isMl.value
        ? {
            auth: mlAuth.value,
            verify_tls: mlVerify.value,
            ...(mlVerify.value && mlCa.value.trim() ? { ca_cert: mlCa.value.trim() } : {}),
            ...(mlUi.value.trim() ? { ui_url: mlUi.value.trim() } : {}),
          }
        : isApi.value
        ? {
            auth: apiAuth.value,
            ...(apiAuth.value === 'api_key' ? { key_name: keyName.value.trim(), key_in: keyIn.value } : {}),
            ...(apiAuth.value === 'oauth2'
              ? { token_url: tokenUrl.value.trim(), scope: scope.value.trim(), client_auth: clientAuth.value }
              : {}),
            headers: textToHeaders(apiHeaders.value),
            test_path: testPath.value.trim(),
          }
        : isSftp.value
        ? { auth: sftpAuth.value }
        : isSmtp.value
        ? {
            from_address: fromAddress.value.trim(),
            from_name: fromName.value.trim(),
            tls: tls.value,
            allowed_domains: allowedDomains.value
              .split(/[,;\s]+/)
              .map((d) => d.trim())
              .filter(Boolean),
          }
        : isSp.value
          ? { library: library.value.trim() }
          : isDb.value
            ? {
                ...(dbTls.value !== 'legacy' ? { tls: dbTls.value } : {}),
                ...(takesCa.value && caCert.value.trim() ? { ca_cert: caCert.value.trim() } : {}),
              }
            : {},
    ),
  }
}

// databases, SMTP and S3: another address, and for every kind a weaker encryption: the
// stored password does not go there (the gateway refuses it too)
const tlsWeaker = computed(() => {
  const c = props.existing
  return !!c && isEdit.value && c.has_password && dbType.value === c.db_type && weakerTls(c.db_type, c.extra, draft().extra ?? '{}')
})
const movedAway = computed(() => {
  const c = props.existing
  return !!c && isEdit.value && c.has_password && dbType.value === c.db_type &&
    addressMoved(c, { host: host.value, port: port.value.trim() ? Number(port.value) : null, username: username.value })
})
const passwordAgain = computed(() => !password.value && (movedAway.value || tlsWeaker.value))

// SFTP: a new host, port or user needs the secret typed again — a stored password
// must not follow the connection to another server or account (the gateway refuses it too)
const sftpMoved = computed(() => {
  const c = props.existing
  if (!isEdit.value || !isSftp.value || !c) return false
  return host.value.trim() !== c.host || (port.value.trim() ? Number(port.value) : null) !== (c.port ?? null) || username.value !== c.username
})
const needsSecretAgain = computed(() => sftpMoved.value && !(sftpAuth.value === 'key' ? privateKey.value.trim() : password.value))

// API: the stored secret does not follow the connection to another host (nor the
// OAuth2 client secret to another token URL): the gateway refuses it too
const apiMoved = computed(() => {
  const c = props.existing
  if (!isEdit.value || !isApi.value || !c || !c.has_password) return false
  let before: Record<string, any> = {}
  try { before = JSON.parse(c.extra || '{}') } catch { /* defaults */ }
  return originOf(host.value) !== originOf(c.host) ||
    (apiAuth.value === 'oauth2' && !!tokenUrl.value.trim() && tokenUrl.value.trim() !== (before.token_url ?? '').trim())
})
const apiNeedsSecretAgain = computed(() => apiMoved.value && !password.value)

// MLflow: the stored secret does not follow the connection to another server, user or
// kind of authentication (the gateway refuses it too)
const mlMoved = computed(() => {
  const c = props.existing
  if (!isEdit.value || !isMl.value || !c) return false
  let before: Record<string, any> = {}
  try { before = JSON.parse(c.extra || '{}') } catch { /* defaults */ }
  const beforeAuth = ML_AUTHS.includes(before.auth) ? before.auth : 'none'
  return originOf(host.value) !== originOf(c.host) || mlAuth.value !== beforeAuth ||
    (mlAuth.value === 'basic' && username.value.trim() !== c.username.trim())
})
// Kafka: the stored password does not follow the connection to other servers, another user or
// another mechanism
const kfServers = (text: string) => text.split(',').map((x) => x.trim()).filter(Boolean).join(',')
const kfMoved = computed(() => {
  const c = props.existing
  if (!isEdit.value || !isKafka.value || !c) return false
  let before: Record<string, any> = {}
  try { before = JSON.parse(c.extra || '{}') } catch { /* defaults */ }
  return kfServers(host.value) !== kfServers(c.host) || username.value.trim() !== (c.username ?? '').trim() ||
    kfMechanism.value !== (KF_MECHANISMS.includes(before.mechanism) ? before.mechanism : 'PLAIN')
})
const kfNeedsSecret = computed(() =>
  isKafka.value && kfSasl.value && !password.value && !(isEdit.value && props.existing?.has_password && !kfMoved.value))

const mlNeedsSecret = computed(() =>
  isMl.value && mlAuth.value !== 'none' && !password.value && !(isEdit.value && props.existing?.has_password && !mlMoved.value))

// for S3 the endpoint may be empty (= AWS): the name is enough. For SMTP the sender is
// needed too: without it, the connection saves and then every send fails.
const incomplete = computed(
  () =>
    !name.value.trim() ||
    (!isS3.value && !isGs.value && !host.value.trim()) ||
    // Google Sheets: a new connection needs its key, and a key typed must be one
    (isGs.value && !isEdit.value && !gsKey.value.trim()) ||
    (isGs.value && gsKeyWrong.value) ||
    (isSmtp.value && !fromAddress.value.trim()) ||
    (isSp.value && (!username.value.trim() || !database.value.trim())) ||
    // a new SharePoint without a secret would save and fail at every import
    (isSp.value && !isEdit.value && !password.value) ||
    // SFTP: a user, and the secret of the chosen method (stored, or typed now)
    (isSftp.value && !username.value.trim()) ||
    (isSftp.value && sftpAuth.value === 'password' && !password.value && !(isEdit.value && props.existing?.has_password)) ||
    (isSftp.value && sftpAuth.value === 'key' && !privateKey.value.trim() && !(isEdit.value && props.existing?.has_private_key)) ||
    needsSecretAgain.value ||
    passwordAgain.value ||
    // API: what the chosen authentication needs, and its secret (stored, or typed now)
    (isApi.value && apiAuth.value === 'api_key' && !keyName.value.trim()) ||
    (isApi.value && apiUsesUser.value && !username.value.trim()) ||
    (isApi.value && apiAuth.value === 'oauth2' && !tokenUrl.value.trim()) ||
    (isApi.value && apiAuth.value !== 'none' && !password.value && !(isEdit.value && props.existing?.has_password)) ||
    apiNeedsSecretAgain.value ||
    // MLflow: basic needs its user; the secret is stored, or typed now
    (isMl.value && mlAuth.value === 'basic' && !username.value.trim()) ||
    mlNeedsSecret.value ||
    // Kafka: SASL needs its user, and its password (stored, or typed now)
    (isKafka.value && kfSasl.value && !username.value.trim()) ||
    kfNeedsSecret.value,
)

// changing kind, the fields the other kind does not show must not travel in the draft
// (port and schema of a Postgres inside a SharePoint, the tenant as a Postgres's
// database). Only when the USER changes the type: as a watcher it
// also fired when the dialog opened another connection, and blanked its database
// and schema, which Save then stored.
function changeType(fresh: string) {
  const old = dbType.value
  dbType.value = fresh
  // «as before» is what THIS connection's driver did: another type has no «before»
  if (fresh !== old && dbTls.value === 'legacy' && !LEGACY_LABELS[fresh]) dbTls.value = 'verify'
  if (fresh !== old && (['sharepoint', 'sftp', 'api', 'gsheets', 'mlflow', 'kafka'].includes(fresh) || ['sharepoint', 'sftp', 'api', 'gsheets', 'mlflow', 'kafka'].includes(old))) {
    if (old === 'gsheets') host.value = '' // the account's email, not an address
    port.value = ''
    dbSchema.value = ''
    database.value = ''
    library.value = ''
  }
}

// ── Test connection ──────────────────────────────────────────────────────────
const testing = ref(false)
const testResult = ref<{ ok: boolean; message: string } | null>(null)

// SFTP: has the form changed anything a saved test would not see?
function sftpChanged(): boolean {
  const c = props.existing
  if (!c) return true
  let auth = 'password'
  try { auth = JSON.parse(c.extra || '{}').auth === 'key' ? 'key' : 'password' } catch { /* default */ }
  return (
    host.value.trim() !== c.host ||
    (port.value.trim() ? Number(port.value) : null) !== (c.port ?? null) ||
    username.value !== c.username ||
    sftpAuth.value !== auth ||
    !!password.value || !!privateKey.value.trim() || !!passphrase.value
  )
}

function showKey(res: HostKeyResult, saved: boolean) {
  const k = res.host_key!
  pendingKey.value = { ...k, changed: !!res.changed, previous: res.previous ?? '', saved }
  testResult.value = null
}

async function testSftp() {
  pendingKey.value = null
  if (isEdit.value && !sftpChanged()) {
    // the saved connection as it is: its accepted key lets the credentials go;
    // any other key is only shown
    const res = await connApi.test(props.existing!.id)
    if (res.needs_acceptance) return showKey(res, true)
    testResult.value = { ok: true, message: t('sftp.hostKeyVerified', { type: res.host_key!.type, fingerprint: res.host_key!.fingerprint }) }
    return
  }
  // not saved yet, or changed: the secret typed in the form, and the key accepted
  // already when the address did not change
  const c = props.existing
  const known = c && !sftpMoved.value && c.host_key_fingerprint
    ? { expected_fingerprint: c.host_key_fingerprint, expected_type: c.host_key_type }
    : seenKey.value ? { expected_fingerprint: seenKey.value.fingerprint, expected_type: seenKey.value.type } : undefined
  const res = await connApi.testDraft(props.projectId, draft(), known)
  if (res.needs_acceptance) return showKey(res, false)
  testResult.value = { ok: true, message: t('connectionDialog.testOk') }
}

// «Accept this key»: a second test naming the key; the credentials leave only if
// the server still offers exactly that key
async function acceptKey() {
  const k = pendingKey.value
  if (!k) return
  testing.value = true
  testResult.value = null
  try {
    const key = { expected_fingerprint: k.fingerprint, expected_type: k.type }
    if (k.saved) {
      await connApi.test(props.existing!.id, key)
      acceptedKey.value = { type: k.type, fingerprint: k.fingerprint }
      testResult.value = {
        ok: true,
        message: k.changed
          ? t('sftp.hostKeyChangedAccepted', { previous: k.previous, type: k.type, fingerprint: k.fingerprint })
          : t('sftp.hostKeyNowAccepted', { type: k.type, fingerprint: k.fingerprint }),
      }
    } else {
      await connApi.testDraft(props.projectId, draft(), key)
      seenKey.value = { type: k.type, fingerprint: k.fingerprint }
      testResult.value = { ok: true, message: t('sftp.hostKeyAcceptedOnSave', { type: k.type, fingerprint: k.fingerprint }) }
    }
    pendingKey.value = null
  } catch (e) {
    testResult.value = { ok: false, message: errMessage(e) }
  } finally {
    testing.value = false
  }
}

async function test() {
  testing.value = true
  testResult.value = null
  try {
    if (isSftp.value) {
      await testSftp()
      return
    }
    if (isGs.value) {
      // a key typed now is tested before saving; none typed: the stored one
      const res = (isEdit.value && !gsKey.value.trim()
        ? await connApi.test(props.existing!.id)
        : await connApi.testDraft(props.projectId, draft())) as unknown as GsheetsTestResult
      testResult.value = { ok: true, message: gsTestMessage(res) }
      return
    }
    if (isKafka.value) {
      // nothing changed that the stored password would not follow: the saved connection, with
      // the options of the form; otherwise the draft, with what is typed
      const res = (isEdit.value && !password.value && !kfMoved.value
        ? await connApi.test(props.existing!.id, undefined, draft().extra)
        : await connApi.testDraft(props.projectId, draft())) as unknown as KafkaTestResult
      testResult.value = { ok: res.ok, message: kfMessage(res) }
      return
    }
    if (isMl.value) {
      // nothing changed that the stored secret would not follow: the saved connection, with
      // the options of the form; otherwise the draft, with what is typed
      const res = (isEdit.value && !password.value && !mlMoved.value
        ? await connApi.test(props.existing!.id, undefined, draft().extra)
        : await connApi.testDraft(props.projectId, draft())) as unknown as MlflowTestResult
      testResult.value = { ok: res.ok, message: mlMessage(res) }
      return
    }
    if (isEdit.value && !password.value) {
      // password unchanged: the saved connection is tested, with the encryption chosen in
      // the form (a choice changed and not saved yet is what the test is for)
      await connApi.test(props.existing!.id, undefined, isDb.value ? draft().extra : undefined)
    } else {
      await connApi.testDraft(props.projectId, draft())
    }
    testResult.value = { ok: true, message: t('connectionDialog.testOk') }
  } catch (e) {
    testResult.value = { ok: false, message: errMessage(e) }
  } finally {
    testing.value = false
  }
}

// a Kafka test's answer in the person's language, with the broker's own words when it failed
function kfMessage(res: KafkaTestResult): string {
  if (!res.ok) return [t(`kafkaConn.err.${res.code ?? 'unreachable'}`), res.detail ?? ''].filter(Boolean).join('\n')
  return t('kafkaConn.testOk', { brokers: res.brokers ?? 0, topics: res.topics ?? 0 })
}

// the test's lines in the person's language: what failed, or what works and what is missing
function mlMessage(res: MlflowTestResult): string {
  const failed = res.checks.find((c) => !c.ok && c.id === 'experiments')
  if (!res.ok || failed) {
    const c = failed ?? res.checks[0]
    const key = `mlflowConn.err.${c?.code ?? 'unreachable'}`
    return t(key, { status: c?.status ?? '', origin: c?.detail ?? '' })
  }
  const lines = [res.version ? t('mlflowConn.testOkVersion', { version: res.version }) : t('mlflowConn.testOk')]
  lines.push(t(res.registry ? 'mlflowConn.registryOk' : 'mlflowConn.registryNo'))
  lines.push(t(res.artifacts ? 'mlflowConn.artifactsOk' : 'mlflowConn.artifactsNo'))
  return lines.join('\n')
}

function gsTestMessage(res: GsheetsTestResult): string {
  const email = res.client_email
  if (!res.drive) return t('gsheets.testOkNoDrive', { email, project: res.project_id })
  if (!res.spreadsheets) return t('gsheets.testOkNone', { email })
  return t(res.more ? 'gsheets.testOkMore' : 'gsheets.testOk', { email, n: res.spreadsheets })
}

function confirm() {
  if (incomplete.value) return
  emit('confirm', draft())
}
</script>

<template>
  <Teleport to="body">
    <Transition name="dlg" appear :duration="{ enter: 210, leave: 120 }">
    <div v-if="open" class="cd-backdrop" @mousedown.self="emit('cancel')">
      <div
        ref="card"
        v-label-fields
        class="cd-card"
        role="dialog"
        aria-modal="true"
        aria-labelledby="cd-title"
        tabindex="-1"
      >
        <div class="cd-head">
          <h3 id="cd-title"><Plug :size="15" /> {{ isEdit ? $t('connectionDialog.titleEdit') : $t('connectionDialog.titleNew') }}</h3>
          <button class="cd-x" :aria-label="$t('connectionDialog.cancelButton')" @click="emit('cancel')"><X :size="14" /></button>
        </div>

        <div class="cd-grid">
          <div class="cd-field cd-wide">
            <label>{{ $t('connectionDialog.nameLabel') }}</label>
            <input v-model="name" type="text" :placeholder="$t('connectionDialog.namePlaceholder')" />
          </div>
          <div class="cd-field cd-type" :class="{ 'cd-wide': isS3 || isSp || isApi || isGs || isMl || isKafka }">
            <label>{{ $t('connectionDialog.typeLabel') }}</label>
            <Select :model-value="dbType" :options="typeOptions" @update:model-value="changeType" />
            <button
              ref="infoBtn"
              type="button"
              class="cd-info"
              :class="{ on: showExample }"
              :aria-expanded="showExample"
              aria-controls="cd-example"
              :title="$t('connectionExamples.button')"
              :aria-label="$t('connectionExamples.button')"
              @click="showExample = !showExample"
            >
              <Info :size="14" />
            </button>
          </div>
          <ExpandBody><section v-if="showExample" id="cd-example" class="cd-example cd-wide" :aria-label="$t('connectionExamples.title', { type: typeLabel })">
            <p class="cd-example-title">
              <span>{{ $t('connectionExamples.title', { type: typeLabel }) }}</span>
              <button type="button" class="cd-x" :aria-label="$t('connectionExamples.close')" @click="closeExample"><X :size="12" /></button>
            </p>
            <dl>
              <template v-for="[k, v] in exampleRows" :key="k">
                <dt>{{ k }}</dt>
                <dd><code>{{ v }}</code></dd>
              </template>
            </dl>
            <p class="cd-example-tip">{{ exampleTip }}</p>
            <p class="cd-example-note">{{ $t('connectionExamples.madeUp') }}</p>
          </section></ExpandBody>
          <div v-if="!isS3 && !isSp && !isApi && !isGs && !isMl && !isKafka" class="cd-field">
            <label>{{ $t('connectionDialog.portLabel') }} <span class="cd-hint">{{ $t('connectionDialog.portHintDefault') }}</span></label>
            <input v-model="port" type="text" inputmode="numeric" :placeholder="portPlaceholder" />
          </div>
          <div v-if="missingDriver" class="cd-field cd-wide cd-pending" role="status">
            <p class="cd-pending-title"><TriangleAlert :size="14" /> {{ $t('connectionDialog.driverNotInstalledTitle') }}</p>
            <p>{{ $t('connectionDialog.driverNotInstalledBody') }}</p>
            <p v-if="missingDriver.docs">
              <a :href="missingDriver.docs" target="_blank" rel="noopener noreferrer">{{ $t('connectionDialog.driverNotInstalledLink') }}</a>
            </p>
          </div>
          <div v-if="!isGs" class="cd-field cd-wide">
            <label>{{ isSp ? $t('sharepoint.siteLabel') : isS3 ? $t('connectionDialog.endpointLabel') : isSmtp ? $t('connectionDialog.smtpHostLabel') : isSftp ? $t('sftp.hostLabel') : isMl ? $t('mlflowConn.uriLabel') : isKafka ? $t('kafkaConn.serversLabel') : isApi ? $t('apiSource.baseUrlLabel') : $t('connectionDialog.hostLabel') }} <span v-if="isS3" class="cd-hint">{{ $t('connectionDialog.hostHintAws') }}</span></label>
            <input
              v-model="host"
              type="text"
              :placeholder="isSp ? 'https://contoso.sharepoint.com/sites/Finance' : isS3 ? 'https://minio.example.com:9000' : isSmtp ? 'smtp.example.com' : isSftp ? 'sftp.example.com' : isApi ? 'https://api.example.com/v1' : isMl ? 'https://mlflow.example.com' : isKafka ? 'broker-1.example.com:9092,broker-2.example.com:9092' : 'db.internal.example.com'"
            />
          </div>
          <div v-if="isKafka" class="cd-field">
            <label>{{ $t('kafkaConn.securityLabel') }}</label>
            <Select v-model="kfSecurity" :options="KF_SECURITIES.map((v) => ({ value: v, label: $t(`kafkaConn.security_${v}`) }))" />
          </div>
          <div v-if="isKafka && kfSasl" class="cd-field">
            <label>{{ $t('kafkaConn.mechanismLabel') }}</label>
            <Select v-model="kfMechanism" :options="KF_MECHANISMS.map((v) => ({ value: v, label: v }))" />
          </div>
          <div v-if="isMl" class="cd-field">
            <label>{{ $t('mlflowConn.authLabel') }}</label>
            <Select
              v-model="mlAuth"
              :options="[
                { value: 'none', label: $t('mlflowConn.auth_none') },
                { value: 'basic', label: $t('mlflowConn.auth_basic') },
                { value: 'bearer', label: $t('mlflowConn.auth_bearer') },
              ]"
            />
          </div>
          <div v-if="isApi" class="cd-field">
            <label>{{ $t('apiSource.authLabel') }}</label>
            <Select
              v-model="apiAuth"
              :options="[
                { value: 'none', label: $t('apiSource.authNone') },
                { value: 'api_key', label: $t('apiSource.authApiKey') },
                { value: 'bearer', label: $t('apiSource.authBearer') },
                { value: 'basic', label: $t('apiSource.authBasic') },
                { value: 'oauth2', label: $t('apiSource.authOauth2') },
              ]"
            />
          </div>
          <div v-if="isMl ? mlAuth === 'basic' : isKafka ? kfSasl : (!isApi || apiUsesUser) && !isGs" class="cd-field">
            <label>{{ isSp ? $t('sharepoint.clientIdLabel') : isS3 ? $t('connectionDialog.accessKeyLabel') : isApi && apiAuth === 'oauth2' ? $t('apiSource.clientIdLabel') : $t('connectionDialog.usernameLabel') }}</label>
            <input v-model="username" type="text" autocomplete="off" />
          </div>
          <div v-if="isSftp" class="cd-field">
            <label>{{ $t('sftp.authLabel') }}</label>
            <Select
              v-model="sftpAuth"
              :options="[
                { value: 'password', label: $t('sftp.authPassword') },
                { value: 'key', label: $t('sftp.authKey') },
              ]"
            />
          </div>
          <div v-if="(!isSftp || sftpAuth === 'password') && !(isApi && apiAuth === 'none') && !(isMl && mlAuth === 'none') && !(isKafka && !kfSasl) && !isGs" class="cd-field">
            <label>
              {{ isSp ? $t('sharepoint.secretLabel') : isS3 ? $t('connectionDialog.secretKeyLabel') : isMl ? $t(`mlflowConn.secret_${mlAuth}`) : isApi ? $t(`apiSource.secret_${apiAuth}`) : $t('connectionDialog.passwordLabel') }}
              <span v-if="isEdit" class="cd-hint">{{ $t('connectionDialog.passwordHintUnchanged') }}</span>
            </label>
            <input v-model="password" type="password" autocomplete="new-password" :aria-describedby="passwordAgain ? 'cd-password-again' : undefined" />
          </div>
          <p v-if="passwordAgain" id="cd-password-again" class="cd-hostkey none cd-wide" role="status">
            <ShieldAlert :size="13" />
            <span>{{ movedAway ? $t('connectionDialog.passwordAgainMoved') : $t('connectionDialog.passwordAgainWeaker') }}</span>
          </p>
          <!-- SMTP has neither database nor schema: in their place the options that do not exist for
               the other kinds -->
          <template v-if="isSmtp">
            <div class="cd-field">
              <label>{{ $t('connectionDialog.fromAddressLabel') }}</label>
              <input v-model="fromAddress" type="text" placeholder="reports@example.com" />
            </div>
            <div class="cd-field">
              <label>{{ $t('connectionDialog.fromNameLabel') }} <span class="cd-hint">{{ $t('connectionDialog.optionalHint') }}</span></label>
              <input v-model="fromName" type="text" :placeholder="$t('connectionDialog.fromNamePlaceholder')" />
            </div>
            <div class="cd-field">
              <label>{{ $t('connectionDialog.tlsLabel') }}</label>
              <Select
                v-model="tls"
                :options="[
                  { value: 'starttls', label: 'STARTTLS (587)' },
                  { value: 'ssl', label: 'SSL/TLS (465)' },
                  { value: 'none', label: $t('connectionDialog.tlsNone') },
                ]"
              />
            </div>
            <div class="cd-field">
              <label>{{ $t('connectionDialog.allowedDomainsLabel') }} <span class="cd-hint">{{ $t('connectionDialog.allowedDomainsHint') }}</span></label>
              <input v-model="allowedDomains" type="text" placeholder="example.com, customers.example.com" />
            </div>
          </template>
          <template v-else-if="isGs">
            <div class="cd-field cd-wide">
              <label for="cd-gs-key">
                {{ $t('gsheets.keyLabel') }}
                <span class="cd-hint">{{ isEdit ? $t('gsheets.keyKept') : $t('gsheets.keyHint') }}</span>
              </label>
              <textarea
                id="cd-gs-key"
                v-model="gsKey"
                rows="5"
                spellcheck="false"
                autocomplete="off"
                class="cd-key cd-gs-key"
                placeholder='{ "type": "service_account", … }'
              />
              <span class="cd-gs-actions">
                <button type="button" class="cd-gs-file" @click="gsFile?.click()"><FileUp :size="13" /> {{ $t('gsheets.chooseFile') }}</button>
                <input ref="gsFile" type="file" accept=".json,application/json" class="sr-only" tabindex="-1" :aria-label="$t('gsheets.chooseFile')" @change="pickKeyFile" />
              </span>
            </div>
            <p v-if="gsKeyWrong" class="cd-hostkey none cd-wide cd-gs-wrong" role="status">
              <ShieldAlert :size="13" />
              <span>{{ $t('gsheets.keyNotServiceAccount') }}</span>
            </p>
            <div v-else-if="gsAccount || (isEdit && existing?.host)" class="cd-field cd-wide cd-gs-account" role="status">
              <p class="cd-hostkey ok">
                <Share2 :size="13" />
                <span>{{ $t('gsheets.shareWith') }} <code>{{ gsAccount?.email ?? existing?.host }}</code></span>
              </p>
              <p v-if="gsAccount?.project ?? existing?.database" class="cd-hostkey none">
                {{ $t('gsheets.projectLabel') }} <code>{{ gsAccount?.project ?? existing?.database }}</code>
              </p>
            </div>
          </template>
          <template v-else-if="isKafka">
            <template v-if="kfTls">
              <label class="cd-field cd-wide cd-check">
                <span><input v-model="kfVerify" type="checkbox" role="switch" /> {{ $t('kafkaConn.verifyLabel') }}</span>
              </label>
              <p v-if="!kfVerify" class="cd-hostkey none cd-wide">
                <ShieldAlert :size="13" />
                <span>{{ $t('kafkaConn.verifyOffWarning') }}</span>
              </p>
              <div v-if="kfVerify" class="cd-field cd-wide">
                <label for="cd-kf-ca">{{ $t('connectionDialog.dbCaLabel') }} <span class="cd-hint">{{ $t('connectionDialog.dbCaHint') }}</span></label>
                <textarea id="cd-kf-ca" v-model="kfCa" rows="3" spellcheck="false" autocomplete="off" class="cd-key" placeholder="-----BEGIN CERTIFICATE-----" />
              </div>
            </template>
            <p v-if="kfSecurity === 'sasl_plaintext'" class="cd-hostkey none cd-wide">
              <ShieldAlert :size="13" />
              <span>{{ $t('kafkaConn.clearPasswordWarning') }}</span>
            </p>
            <p v-if="isEdit && kfMoved && kfSasl" class="cd-hostkey none cd-wide">{{ $t('kafkaConn.retypeSecret') }}</p>
          </template>
          <template v-else-if="isMl">
            <label class="cd-field cd-wide cd-check">
              <span><input v-model="mlVerify" type="checkbox" role="switch" /> {{ $t('mlflowConn.verifyLabel') }}</span>
            </label>
            <p v-if="!mlVerify" class="cd-hostkey none cd-wide">
              <ShieldAlert :size="13" />
              <span>{{ $t('mlflowConn.verifyOffWarning') }}</span>
            </p>
            <div v-if="mlVerify" class="cd-field cd-wide">
              <label for="cd-ml-ca">{{ $t('connectionDialog.dbCaLabel') }} <span class="cd-hint">{{ $t('connectionDialog.dbCaHint') }}</span></label>
              <textarea id="cd-ml-ca" v-model="mlCa" rows="3" spellcheck="false" autocomplete="off" class="cd-key" placeholder="-----BEGIN CERTIFICATE-----" />
            </div>
            <div class="cd-field cd-wide">
              <label for="cd-ml-ui">{{ $t('mlflowConn.uiUrlLabel') }} <span class="cd-hint">{{ $t('mlflowConn.uiUrlHint') }}</span></label>
              <input id="cd-ml-ui" v-model="mlUi" type="text" spellcheck="false" placeholder="https://mlflow.example.com" />
            </div>
            <p v-if="isEdit && mlMoved && mlAuth !== 'none'" class="cd-hostkey none cd-wide">{{ $t('mlflowConn.retypeSecret') }}</p>
          </template>
          <template v-else-if="isApi">
            <template v-if="apiAuth === 'api_key'">
              <div class="cd-field">
                <label>{{ $t('apiSource.keyNameLabel') }}</label>
                <input v-model="keyName" type="text" spellcheck="false" autocomplete="off" :placeholder="keyIn === 'query' ? 'apikey' : 'X-API-Key'" />
              </div>
              <div class="cd-field">
                <label>{{ $t('apiSource.keyInLabel') }}</label>
                <Select
                  v-model="keyIn"
                  :options="[
                    { value: 'header', label: $t('apiSource.keyInHeader') },
                    { value: 'query', label: $t('apiSource.keyInQuery') },
                  ]"
                />
              </div>
            </template>
            <template v-if="apiAuth === 'oauth2'">
              <div class="cd-field cd-wide">
                <label>{{ $t('apiSource.tokenUrlLabel') }}</label>
                <input v-model="tokenUrl" type="text" spellcheck="false" placeholder="https://login.example.com/oauth2/token" />
              </div>
              <div class="cd-field">
                <label>{{ $t('apiSource.scopeLabel') }} <span class="cd-hint">{{ $t('connectionDialog.optionalHint') }}</span></label>
                <input v-model="scope" type="text" spellcheck="false" />
              </div>
              <div class="cd-field">
                <label>{{ $t('apiSource.clientAuthLabel') }}</label>
                <Select
                  v-model="clientAuth"
                  :options="[
                    { value: 'body', label: $t('apiSource.clientAuthBody') },
                    { value: 'basic', label: $t('apiSource.clientAuthBasic') },
                  ]"
                />
              </div>
            </template>
            <div class="cd-field cd-wide">
              <label>{{ $t('apiSource.defaultHeadersLabel') }} <span class="cd-hint">{{ $t('apiSource.defaultHeadersHint') }}</span></label>
              <textarea v-model="apiHeaders" rows="2" spellcheck="false" class="cd-key" placeholder="Accept: application/json" />
            </div>
            <div class="cd-field cd-wide">
              <label>{{ $t('apiSource.testPathLabel') }} <span class="cd-hint">{{ $t('apiSource.testPathHint') }}</span></label>
              <input v-model="testPath" type="text" spellcheck="false" placeholder="/status" />
            </div>
            <p v-if="apiNeedsSecretAgain" class="cd-hostkey none cd-wide">{{ $t('apiSource.retypeSecret') }}</p>
          </template>
          <template v-else-if="isSftp">
            <template v-if="sftpAuth === 'key'">
              <div class="cd-field cd-wide">
                <label>
                  {{ $t('sftp.privateKeyLabel') }}
                  <span class="cd-hint">{{ isEdit && existing?.has_private_key ? $t('sftp.privateKeyKept') : $t('sftp.privateKeyHint') }}</span>
                </label>
                <textarea
                  v-model="privateKey"
                  rows="4"
                  spellcheck="false"
                  autocomplete="off"
                  class="cd-key"
                  placeholder="-----BEGIN OPENSSH PRIVATE KEY-----"
                />
              </div>
              <div class="cd-field cd-wide">
                <label>{{ $t('sftp.passphraseLabel') }} <span class="cd-hint">{{ $t('sftp.passphraseHint') }}</span></label>
                <input v-model="passphrase" type="password" autocomplete="new-password" />
              </div>
            </template>
            <div class="cd-field cd-wide">
              <label>{{ $t('sftp.hostKeyLabel') }}</label>
              <p v-if="currentKey" class="cd-hostkey ok">
                <ShieldCheck :size="13" />
                <span>{{ $t('sftp.hostKeyAccepted') }} <code>{{ currentKey.type }} {{ currentKey.fingerprint }}</code></span>
              </p>
              <p v-else class="cd-hostkey none">
                <ShieldAlert :size="13" />
                <span>{{ $t('sftp.hostKeyNone') }}</span>
              </p>
              <p v-if="needsSecretAgain" class="cd-hostkey none">{{ $t('sftp.retypeSecret') }}</p>
            </div>
            <div v-if="pendingKey" class="cd-field cd-wide cd-pending" :class="{ changed: pendingKey.changed }" role="alert">
              <p v-if="pendingKey.changed" class="cd-pending-title">
                <ShieldAlert :size="14" /> {{ $t('sftp.hostKeyChangedWarning', { previous: pendingKey.previous }) }}
              </p>
              <p>{{ $t('sftp.hostKeyOffered') }} <code>{{ pendingKey.type }} {{ pendingKey.fingerprint }}</code></p>
              <p class="muted">{{ $t('sftp.hostKeyCompare') }}</p>
              <button type="button" class="cd-accept" :disabled="testing" @click="acceptKey">
                <KeyRound :size="13" /> {{ $t('sftp.acceptKey') }}
              </button>
            </div>
          </template>
          <template v-else-if="isSp">
            <div class="cd-field">
              <label>{{ $t('sharepoint.tenantLabel') }}</label>
              <input v-model="database" type="text" autocomplete="off" placeholder="00000000-0000-0000-0000-000000000000" />
            </div>
            <div class="cd-field">
              <label>{{ $t('sharepoint.libraryLabel') }} <span class="cd-hint">{{ $t('connectionDialog.optionalHint') }}</span></label>
              <input v-model="library" type="text" :placeholder="$t('sharepoint.libraryPlaceholder')" />
            </div>
          </template>
          <template v-else>
            <div class="cd-field">
              <label>
                {{ isS3 ? $t('connectionDialog.bucketLabel') : dbType === 'trino' ? $t('connectionDialog.catalogLabel') : dbType === 'oracle' ? $t('connectionDialog.serviceNameLabel') : $t('connectionDialog.databaseLabel') }}
                <span v-if="isS3" class="cd-hint">{{ $t('connectionDialog.optionalHint') }}</span>
              </label>
              <input v-model="database" type="text" :placeholder="isS3 ? $t('connectionDialog.bucketPlaceholder') : dbType === 'oracle' ? 'ORCLPDB1' : ''" />
            </div>
            <div class="cd-field">
              <label>{{ isS3 ? $t('connectionDialog.regionLabel') : $t('connectionDialog.schemaLabel') }} <span class="cd-hint">{{ $t('connectionDialog.optionalHint') }}</span></label>
              <input
                v-model="dbSchema"
                type="text"
                :placeholder="isS3 ? 'eu-south-1' : dbType === 'postgresql' ? 'public' : dbType === 'oracle' ? 'HR' : dbType === 'sqlserver' ? 'dbo' : ''"
              />
            </div>
            <template v-if="isDb">
              <div class="cd-field cd-wide">
                <label>{{ $t('connectionDialog.dbTlsLabel') }}</label>
                <Select v-model="dbTls" :options="tlsOptions" />
              </div>
              <p v-if="dbTls === 'none'" class="cd-hostkey none cd-wide">
                <ShieldAlert :size="13" />
                <span>{{ $t('connectionDialog.dbTlsNoneWarning') }}</span>
              </p>
              <div v-if="takesCa" class="cd-field cd-wide">
                <label>{{ $t('connectionDialog.dbCaLabel') }} <span class="cd-hint">{{ $t('connectionDialog.dbCaHint') }}</span></label>
                <textarea
                  v-model="caCert"
                  rows="3"
                  spellcheck="false"
                  autocomplete="off"
                  class="cd-key"
                  placeholder="-----BEGIN CERTIFICATE-----"
                />
              </div>
            </template>
          </template>
          <div class="cd-field cd-wide">
            <label>{{ $t('connectionDialog.descriptionLabel') }} <span class="cd-hint">{{ $t('connectionDialog.optionalHint') }}</span></label>
            <input v-model="description" type="text" :placeholder="$t('connectionDialog.descriptionPlaceholder')" />
          </div>
        </div>

        <p class="muted cd-note">
          <template v-if="isS3">
            {{ $t('connectionDialog.noteS3') }}
          </template>
          <template v-else-if="isSmtp">
            {{ $t('connectionDialog.noteSmtp') }}
          </template>
          <template v-else-if="isSp">
            {{ $t('sharepoint.note') }}
          </template>
          <template v-else-if="isSftp">
            {{ $t('sftp.note') }}
          </template>
          <template v-else-if="isMl">
            {{ $t('mlflowConn.note') }}
          </template>
          <template v-else-if="isKafka">
            {{ $t('kafkaConn.note') }}
          </template>
          <template v-else-if="isApi">
            {{ $t('apiSource.note') }}
          </template>
          <template v-else-if="isGs">
            {{ $t('gsheets.note') }}
          </template>
          <template v-else>
            {{ $t('connectionDialog.noteDb') }}
          </template>
        </p>

        <p v-if="testResult" class="cd-test" :class="testResult.ok ? 'ok' : 'ko'">
          <KeyRound v-if="testResult.ok && isSftp" :size="14" />
          <CopyMark v-else-if="testResult.ok" done :size="14" />
          <XCircle v-else :size="14" />
          <span>{{ testResult.message }}</span>
        </p>
        <p v-if="error" class="cd-err">{{ error }}</p>

        <div class="cd-actions">
          <button :disabled="testing || incomplete" @click="test">
            <LoaderCircle v-if="testing" :size="14" class="spin" />
            <Plug v-else :size="14" />
            {{ $t('connectionDialog.testButton') }}
          </button>
          <span class="cd-spacer" />
          <button @click="emit('cancel')">{{ $t('connectionDialog.cancelButton') }}</button>
          <button class="primary" :disabled="incomplete || busy" @click="confirm">
            {{ isEdit ? $t('connectionDialog.saveButton') : $t('connectionDialog.createButton') }}
          </button>
        </div>
      </div>
    </div>
    </Transition>
  </Teleport>
</template>

<style scoped>
.cd-backdrop {
  position: fixed;
  inset: 0;
  background: var(--scrim);
  backdrop-filter: blur(2px);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 2000;
}
.cd-card {
  /* fixed width = it overflowed under a 520px viewport; the max-height is needed because
     this dialog has ten fields and on a short screen it went out vertically */
  width: min(520px, calc(100vw - 32px));
  max-height: calc(100vh - 32px);
  overflow-y: auto;
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: 14px;
  box-shadow: var(--shadow-2);
  padding: 18px 20px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.cd-head { display: flex; align-items: center; justify-content: space-between; }
.cd-head h3 { margin: 0; display: inline-flex; align-items: center; gap: 7px; font-size: 16px; }
.cd-x { padding: 3px 7px; }
.cd-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 8px 10px; }
.cd-field { display: flex; flex-direction: column; gap: 3px; }
.cd-wide { grid-column: 1 / -1; }
.cd-field label { font-size: 12px; color: var(--muted); }
.cd-hint { opacity: 0.7; font-weight: 400; }
.cd-note { font-size: 11.5px; margin: 0; }
.cd-test { display: flex; align-items: flex-start; gap: 6px; font-size: 12px; margin: 0; overflow-wrap: anywhere; }
@media (prefers-reduced-motion: no-preference) { .cd-test { animation: cd-test-in var(--dur-2) ease; } }
@keyframes cd-test-in { from { opacity: 0; } }
.cd-test svg { flex: none; margin-top: 1px; }
.cd-test span { white-space: pre-line; }
.cd-check > span { display: inline-flex; align-items: center; gap: 8px; font-size: 12.5px; color: var(--text); }
.cd-gs-actions { display: flex; justify-content: flex-end; margin-top: 3px; }
.cd-gs-file { display: inline-flex; align-items: center; gap: 6px; font-size: 12px; padding: 3px 10px; }
.cd-gs-account { gap: 2px; }
.cd-key { resize: vertical; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 11.5px; }
.cd-hostkey { display: flex; align-items: flex-start; gap: 6px; font-size: 12px; margin: 0; overflow-wrap: anywhere; }
.cd-hostkey svg { flex: none; margin-top: 1px; }
.cd-hostkey.ok { color: var(--accent-2); }
.cd-hostkey.none { color: var(--muted); }
.cd-hostkey code { font-size: 11.5px; }
.cd-pending { border: 1px solid var(--border); border-radius: var(--radius-control); padding: 8px 10px; font-size: 12px; gap: 6px; }
.cd-pending.changed { border-color: var(--danger); }
.cd-pending p { margin: 0; overflow-wrap: anywhere; }
.cd-pending code { font-size: 11.5px; }
.cd-pending-title { display: flex; align-items: flex-start; gap: 6px; color: var(--danger); font-weight: 600; }
.cd-pending-title svg { flex: none; margin-top: 1px; }
.cd-accept { align-self: flex-start; display: inline-flex; align-items: center; gap: 6px; }
.cd-test.ok { color: var(--accent-2); }
.cd-test.ko { color: var(--danger); }
.cd-err { color: var(--danger); font-size: 12px; margin: 0; }
.cd-actions { display: flex; align-items: center; gap: 8px; margin-top: 6px; }
.cd-type { position: relative; }
/* the (i) sits at the end of the type's label row, outside the label: the label stays
   the Select's own name (v-label-fields) */
.cd-info {
  position: absolute; top: -3px; right: 0; display: inline-flex; align-items: center; justify-content: center;
  width: 22px; height: 22px; padding: 0; border: 0; border-radius: 999px; background: none; color: var(--muted);
}
.cd-info:hover, .cd-info.on { color: var(--accent); background: var(--tint-accent); box-shadow: none; }
.cd-example {
  border: 1px solid color-mix(in srgb, var(--accent) 35%, var(--border)); border-radius: var(--radius);
  background: color-mix(in srgb, var(--accent) 5%, var(--panel)); padding: 10px 12px; font-size: 12px;
  display: flex; flex-direction: column; gap: 8px;
}
.cd-example p { margin: 0; }
.cd-example-title { display: flex; align-items: center; justify-content: space-between; font-weight: 600; color: var(--text); }
.cd-example dl { margin: 0; display: grid; grid-template-columns: max-content minmax(0, 1fr); gap: 4px 12px; }
.cd-example dt { color: var(--muted); }
.cd-example dd { margin: 0; min-width: 0; overflow-wrap: anywhere; }
.cd-example code { font-size: 11.5px; }
.cd-example-tip { line-height: 1.5; }
.cd-example-note { color: var(--muted); font-size: 11px; }
.cd-spacer { flex: 1; }
</style>
