// The tests of a flow: the form's rule drafts (text fields) turned into the rules the gateway
// takes, and a rule said in words. No Vue, no Nuxt: the tests load this file as it is.
import type { PublishRefusal, TestRule, TestRuleKind } from '~/composables/useFlows'

/** The most rows of a source a test keeps (the engine's limit). */
export const MAX_TEST_ROWS = 200

export interface RuleDraft {
  kind: TestRuleKind
  column: string
  columns: string // comma separated
  values: string // one per line
  min: string
  max: string
}

export function emptyDraft(kind: TestRuleKind): RuleDraft {
  return { kind, column: '', columns: '', values: '', min: '', max: '' }
}

const text = (v: unknown) => (v === null || v === undefined ? '' : String(v))

export function ruleToDraft(r: TestRule): RuleDraft {
  return {
    kind: r.kind,
    column: text(r.column),
    columns: (r.columns ?? []).join(', '),
    values: (r.values ?? []).join('\n'),
    min: text(r.min),
    max: text(r.max),
  }
}

/** A bound is a number when it reads as one, otherwise a date or other text as typed. */
function bound(s: string): number | string | undefined {
  const v = s.trim()
  if (!v) return undefined
  return Number.isFinite(Number(v)) ? Number(v) : v
}

export type RuleProblem = 'ruleNeedsColumn' | 'ruleNeedsColumns' | 'ruleNeedsValues' | 'ruleNeedsBound' | 'ruleRowsNotNumber'

/** The rule a draft says, or the key (under flowTests.) of what is missing from it. */
export function draftToRule(d: RuleDraft): TestRule | RuleProblem {
  const min = bound(d.min)
  const max = bound(d.max)
  switch (d.kind) {
    case 'row_count': {
      if (min === undefined && max === undefined) return 'ruleNeedsBound'
      for (const b of [min, max]) if (b !== undefined && (typeof b !== 'number' || b < 0 || !Number.isInteger(b))) return 'ruleRowsNotNumber'
      return { kind: 'row_count', ...(min !== undefined ? { min } : {}), ...(max !== undefined ? { max } : {}) }
    }
    case 'not_null':
      return d.column.trim() ? { kind: 'not_null', column: d.column.trim() } : 'ruleNeedsColumn'
    case 'unique': {
      const columns = d.columns.split(',').map((c) => c.trim()).filter(Boolean)
      return columns.length ? { kind: 'unique', columns } : 'ruleNeedsColumns'
    }
    case 'accepted_values': {
      const values = d.values.split('\n').map((v) => v.trim()).filter(Boolean)
      if (!d.column.trim()) return 'ruleNeedsColumn'
      return values.length ? { kind: 'accepted_values', column: d.column.trim(), values } : 'ruleNeedsValues'
    }
    case 'range':
      if (!d.column.trim()) return 'ruleNeedsColumn'
      if (min === undefined && max === undefined) return 'ruleNeedsBound'
      return { kind: 'range', column: d.column.trim(), ...(min !== undefined ? { min } : {}), ...(max !== undefined ? { max } : {}) }
  }
}

type T = (key: string, named?: Record<string, unknown>) => string

/** A rule in words («Column "id" is never empty»), in the interface's language. */
export function ruleSummary(r: { kind: string; column?: string; columns?: string[]; values?: string[]; min?: unknown; max?: unknown }, t: T): string {
  const has = (v: unknown) => v !== undefined && v !== null && v !== ''
  switch (r.kind) {
    case 'row_count':
      if (has(r.min) && has(r.max)) return r.min === r.max ? t('flowTests.sumRowsEqual', { n: r.min }) : t('flowTests.sumRowsBetween', { min: r.min, max: r.max })
      return has(r.min) ? t('flowTests.sumRowsMin', { n: r.min }) : t('flowTests.sumRowsMax', { n: r.max })
    case 'not_null': return t('flowTests.sumNotNull', { column: r.column ?? '' })
    case 'unique': return t('flowTests.sumUnique', { columns: (r.columns ?? []).join(', ') })
    case 'accepted_values': return t('flowTests.sumAccepted', { column: r.column ?? '', values: (r.values ?? []).join(', ') })
    case 'range':
      if (has(r.min) && has(r.max)) return t('flowTests.sumRangeBetween', { column: r.column ?? '', min: r.min, max: r.max })
      return has(r.min) ? t('flowTests.sumRangeMin', { column: r.column ?? '', n: r.min }) : t('flowTests.sumRangeMax', { column: r.column ?? '', n: r.max })
    default: return r.kind
  }
}

/** The rows of a preview as the arrays a test stores, in the order of its columns. */
export function rowsAsArrays(columns: { name: string }[], rows: Record<string, unknown>[], limit: number): any[][] {
  return rows.slice(0, limit).map((r) => columns.map((c) => (r[c.name] === undefined ? null : r[c.name])))
}

/**
 * The operations of a chain with the source files of the flow swapped for the test's rows: the
 * chain's own input is given apart, the joins' and unions' right sides and a loop's driver
 * (`{source: {bucket, key}}`) are rewritten wherever they stand.
 */
export function swapSources<T>(ops: T, byKey: Record<string, { bucket: string; key: string }>): T {
  const walk = (v: any): any => {
    if (Array.isArray(v)) return v.map(walk)
    if (v && typeof v === 'object') {
      const out: Record<string, any> = {}
      for (const [k, x] of Object.entries(v)) {
        if (k === 'source' && x && typeof x === 'object' && typeof (x as any).key === 'string' && byKey[(x as any).key]) {
          out[k] = { ...(x as object), ...byKey[(x as any).key] }
        } else out[k] = walk(x)
      }
      return out
    }
    return v
  }
  return walk(ops)
}

/** The 409 of a publication stopped by the tests, read from the error `apiFetch` throws; null for any other error. */
export function publishRefusal(e: any): PublishRefusal | null {
  const code = e?.response?.status ?? e?.statusCode ?? e?.status
  const data = e?.data ?? e?.response?._data
  if (code !== 409 || !data || !Array.isArray(data.tests)) return null
  return { detail: String(data.detail ?? ''), tests: data.tests as TestOutcome[], can_force: !!data.can_force }
}

