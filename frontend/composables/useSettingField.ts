// How a setting is written, read and shown in a field: units, numbers in the reader's language, the checks the page
// can make by itself and the sentence for each refusal. One place for the page of the settings and for the form of a
// ClickHouse server (components/admin/SettingsSection.vue, ClickHouseServers.vue).
import { useI18n } from 'vue-i18n'
import { GIB, TEXT_FORMATS, settingI18nKey } from '~/composables/useEngineSettings'
import type { PanelSetting, SettingError } from '~/composables/usePanelSettings'

const MIB = 1024 ** 2

export const isNumericSetting = (v: PanelSetting) => v.kind === 'int' || v.kind === 'float'

// the unit a number is typed in: bytes in GiB or MiB after their range, kilobytes in GiB
export function settingInputScale(v: PanelSetting): { factor: number, unit: string } {
  if (v.unit === 'bytes') return (v.max ?? 0) >= 8 * GIB ? { factor: GIB, unit: 'gib' } : { factor: MIB, unit: 'mib' }
  if (v.unit === 'kilobytes') return { factor: MIB, unit: 'gib' }
  return { factor: 1, unit: v.unit }
}

export const settingI18nBase = (v: PanelSetting) =>
  v.source === 'engine' ? `engineSettings.items.${settingI18nKey(v.key)}` : `panelSettings.items.${settingI18nKey(v.key)}`

export function useSettingField() {
  const { t, te, locale } = useI18n()

  const name = (v: PanelSetting) => t(`${settingI18nBase(v)}.label`)
  const help = (v: PanelSetting) => t(`${settingI18nBase(v)}.help`)

  const unit = (v: PanelSetting) => {
    const u = settingInputScale(v).unit
    return u && te(`panelSettings.units.${u}`) ? t(`panelSettings.units.${u}`) : ''
  }

  function duration(seconds: number): string {
    const parts: [number, Intl.NumberFormatOptions['unit']][] = []
    let rest = Math.round(seconds)
    for (const [s, u] of [[86400, 'day'], [3600, 'hour'], [60, 'minute'], [1, 'second']] as const) {
      const n = Math.floor(rest / s)
      if (n) parts.push([n, u])
      rest -= n * s
    }
    return parts
      .slice(0, 2)
      .map(([n, u]) => new Intl.NumberFormat(locale.value, { style: 'unit', unit: u, unitDisplay: 'short' }).format(n))
      .join(' ')
  }

  const localNumber = (x: number, digits = 3) => new Intl.NumberFormat(locale.value, { maximumFractionDigits: digits }).format(x)

  function show(v: PanelSetting, x: unknown): string {
    if (v.kind === 'secret') return x ? t('panelSettings.secretSet') : t('panelSettings.secretNotSet')
    if (x === null || x === undefined) return t('panelSettings.automatic')
    if (v.kind === 'bool') return x ? t('panelSettings.on') : t('panelSettings.off')
    if (typeof x === 'string') return x === '' ? t('panelSettings.empty') : x
    // a port is a code, not a quantity: no thousands separator
    if (typeof x !== 'number' || v.unit === 'port') return String(x)
    const { factor } = settingInputScale(v)
    const u = unit(v)
    const n = `${localNumber(x / factor, factor === 1 ? 3 : 4)}${u ? ` ${u}` : ''}`
    if (v.unit === 'seconds' && x >= 60) return `${n} (${duration(x)})`
    if (v.unit === 'minutes' && x >= 60) return `${n} (${duration(x * 60)})`
    return n
  }

  function separators() {
    const parts = new Intl.NumberFormat(locale.value).formatToParts(12345.6)
    return {
      group: parts.find((x) => x.type === 'group')?.value ?? ',',
      decimal: parts.find((x) => x.type === 'decimal')?.value ?? '.',
    }
  }

  // a value as its field shows it (four decimals in GiB or MiB: 4096 bytes is not «0»)
  function formatted(v: PanelSetting, x: unknown): string {
    if (x === null || x === undefined) return ''
    if (typeof x === 'number' && v.unit !== 'port') {
      const { factor } = settingInputScale(v)
      return new Intl.NumberFormat(locale.value, { maximumFractionDigits: factor === 1 ? 3 : 4 }).format(x / factor)
    }
    return String(x)
  }

  // the value typed, in the setting's unit, or undefined if it is not one: who types
  // «250.000» in Italian means two hundred and fifty thousand, not 250
  function parsed(v: PanelSetting, s0: string): unknown {
    if (v.kind === 'bool') return s0 === 'true'
    // a password as typed (spaces too); an empty field is no new password
    if (v.kind === 'secret') return s0 === '' ? undefined : s0
    if (!isNumericSetting(v)) return s0.trim()
    const { group, decimal } = separators()
    let s = s0.trim().replace(/[\s\u00a0\u202f']/g, '')
    if (!s) return undefined
    // the thousands separators a reader may type: the language's, and the dot where the
    // decimal mark is a comma (French groups with a narrow space, but «10.000» is ten
    // thousand there too, never ten). Only in groups of three digits
    const e = (x: string) => x.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
    for (const g of new Set([group, decimal === ',' ? '.' : ','])) {
      if (!g.trim() || g === decimal || !s.includes(g)) continue
      if (!new RegExp(`^-?\\d{1,3}(${e(g)}\\d{3})+(${e(decimal)}\\d+)?$`).test(s)) return undefined
      s = s.split(g).join('')
    }
    s = s.replace(decimal, '.')
    if (!/^-?\d+(\.\d+)?$/.test(s)) return undefined
    const x = Number(s)
    if (!Number.isFinite(x)) return undefined
    const { factor } = settingInputScale(v)
    // a whole number typed in a larger unit (1,5 GiB): to the nearest byte
    return v.kind === 'int' && factor !== 1 ? Math.round(x * factor) : x * factor
  }

  /** The sentence of a refusal; `other` is the setting it compares with, when the page knows it. */
  function messageOf(v: PanelSetting, e: SettingError, other?: PanelSetting): string {
    const k = `panelSettings.errors.${e.code}`
    // the pool's limit is connections, whichever setting is blamed
    const limit = e.limit === undefined ? '' : e.code === 'concurrent_pool' ? localNumber(e.limit) : show(other ?? v, e.limit)
    if (!te(k)) return e.message || t('panelSettings.errors.invalid', { limit })
    const sentence = t(k, { limit, other: other ? name(other) : (e.other ?? ''), max: v.maxLength ?? '' })
    // the setting's own validator says why (a Kubernetes quantity, a time zone): in English, but precise
    return (e.code === 'invalid' || e.code === 'too_small') && e.message ? `${sentence}: ${e.message}` : sentence
  }

  // what the page itself can tell is wrong with what is typed; '' when nothing is
  function localProblem(v: PanelSetting, typed: string): string {
    const x = parsed(v, typed)
    if (isNumericSetting(v)) {
      if (x === undefined) return messageOf(v, { key: v.key, code: v.kind === 'int' ? 'integer' : 'number' })
      if (v.kind === 'int' && !Number.isInteger(x)) return messageOf(v, { key: v.key, code: 'integer' })
      if (v.min !== null && (x as number) < v.min) return messageOf(v, { key: v.key, code: 'min', limit: v.min })
      if (v.max !== null && (x as number) > v.max) return messageOf(v, { key: v.key, code: 'max', limit: v.max })
    } else if (v.kind === 'secret') {
      if (x !== undefined && v.maxLength !== null && (x as string).length > v.maxLength) {
        return messageOf(v, { key: v.key, code: 'too_long' })
      }
    } else if (v.kind !== 'bool') {
      const s = x as string
      if (v.maxLength !== null && s.length > v.maxLength) return messageOf(v, { key: v.key, code: 'too_long' })
      // the gateway's texts may be empty; the engine's say whether they may
      if (!s && (v.kind !== 'str' || (v.source === 'engine' && !v.optional))) {
        return messageOf(v, { key: v.key, code: v.kind === 'str' ? 'required' : 'invalid' })
      }
      const shape = TEXT_FORMATS[v.format]
      if (s && shape && !shape.test(s)) return messageOf(v, { key: v.key, code: `format_${v.format}` })
    }
    return ''
  }

  return { name, help, unit, show, formatted, parsed, messageOf, localProblem }
}
