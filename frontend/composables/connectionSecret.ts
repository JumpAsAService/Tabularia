// When an edit of a connection needs its password typed again. The stored one never follows
// the connection to another server or user, nor goes out less protected than it was given
// to: whoever may edit a connection does not necessarily know its password. The gateway
// refuses it (connections_secret.go, the same rules); here the form says it before.

export interface HeldConnection {
  db_type: string
  host: string
  port: number | null
  username: string
  extra?: string | null
}

// host, port and user are the address of these kinds; the others have rules of their own
const MOVED_KINDS = ['postgresql', 'mysql', 'mariadb', 'clickhouse', 'trino', 'oracle', 'sqlserver', 'smtp', 's3']
const DATABASES = MOVED_KINDS.slice(0, 7)

export function addressMoved(c: HeldConnection, now: { host: string; port: number | null; username: string }): boolean {
  if (!MOVED_KINDS.includes(c.db_type)) return false
  return now.host.trim().toLowerCase() !== c.host.trim().toLowerCase() ||
    // an emptied port is not sent: the stored one stays
    (now.port !== null && now.port !== (c.port ?? null)) ||
    now.username !== (c.username ?? '')
}

interface Protection { level: 0 | 1 | 2; authority: string; legacy: boolean }

function protectionOf(kind: string, extra: string | null | undefined): Protection {
  let o: Record<string, unknown> = {}
  try {
    const read = JSON.parse(extra || '{}')
    if (read && typeof read === 'object' && !Array.isArray(read)) o = read
  } catch { /* the defaults */ }
  const authority = typeof o.ca_cert === 'string' ? o.ca_cert.trim() : ''
  const by = (tls: boolean, verify: boolean): Protection =>
    ({ level: !tls ? 0 : verify ? 2 : 1, authority: tls && verify ? authority : '', legacy: false })
  if (kind === 'smtp') return { level: o.tls === 'none' ? 0 : 2, authority: '', legacy: false }
  if (kind === 'kafka') return by(o.security !== 'plaintext' && o.security !== 'sasl_plaintext', o.verify_tls !== false)
  if (kind === 'mlflow') return by(true, o.verify_tls !== false)
  if (!DATABASES.includes(kind)) return by(false, false)
  const mode = ['verify', 'trust', 'none'].includes(o.tls as string) ? o.tls : kind === 'sqlserver' ? 'verify' : ''
  return {
    ...by(mode === 'verify' || mode === 'trust', mode === 'verify'),
    ...(kind === 'sqlserver' ? { authority: '' } : {}), // its driver takes the system's only
    legacy: mode === '',
  }
}

export function weakerTls(kind: string, before: string | null | undefined, after: string): boolean {
  const was = protectionOf(kind, before)
  const now = protectionOf(kind, after)
  if (was.legacy) return !now.legacy && (now.level < 2 || now.authority !== '')
  return now.level < was.level || (was.level === 2 && now.authority !== '' && now.authority !== was.authority)
}
