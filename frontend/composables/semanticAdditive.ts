// What a tile asks of a dataset from a semantic model that the model cannot give by adding up its rows (docs/specs/
// semantic-model-consumers.md, «Additive measures» and «The designer»): the mirror of the engine's check
// (backend/app/reports/definition.py, `_Checks.additive`), so that the designer offers the way out, «Ask the model at this
// grain» and «Add the total», before the refusal and only where it is one. Pure functions, tested without a browser against the
// engine on the same cases (backend/tests/fixtures/model_additive_oracle.json).
import { AGGREGATES, groupName, highlightTokens, type Token } from '~/composables/reportExpressions'
import { fieldRef, type DCalculated, type DDataset, type DDefinition } from '~/composables/reportDesignModel'
import {
  dropIfUnused, ensureDataset, fieldsOfQuestion, sourceOf, type ModelSource, type Reagg,
} from '~/composables/semanticDatasets'

type Tile = Record<string, any>
const clone = <T>(v: T): T => JSON.parse(JSON.stringify(v))

// ── the calls of an expression ───────────────────────────────────────────────

export const fieldName = (t: Token): string => t.text.slice(1, t.text.endsWith(']') ? -1 : undefined).replaceAll(']]', ']')
const strValue = (t: Token): string => t.text.slice(1, -1).replaceAll('""', '"')
const words = (toks: Token[]) => toks.filter((t) => t.kind !== 'space')

export interface Arg { tokens: Token[]; calls: Call[] }
/** A function called in an expression: its name, where it is in the text and its arguments, each with the calls inside it. */
export interface Call { name: string; start: number; end: number; args: Arg[] }

/** The calls of a list of tokens, outermost first (each holds those inside its arguments). */
export function callsIn(toks: Token[]): Call[] {
  const out: Call[] = []
  for (let i = 0; i < toks.length; i++) {
    const t = toks[i]
    if (t.kind !== 'fn') continue
    let j = i + 1
    while (toks[j]?.kind === 'space') j++
    if (toks[j]?.kind !== 'punct' || toks[j].text !== '(') continue
    let depth = 0
    let k = j
    for (; k < toks.length; k++) {
      if (toks[k].kind === 'punct' && toks[k].text === '(') depth++
      else if (toks[k].kind === 'punct' && toks[k].text === ')' && --depth === 0) break
    }
    if (k >= toks.length) continue // not closed: it is being written
    const inner = toks.slice(j + 1, k)
    const args: Token[][] = []
    let cur: Token[] = []
    let d = 0
    for (const x of inner) {
      if (x.kind === 'punct' && x.text === '(') d++
      if (x.kind === 'punct' && x.text === ')') d--
      if (x.kind === 'punct' && x.text === ',' && d === 0) { args.push(cur); cur = []; continue }
      cur.push(x)
    }
    if (words(inner).length) args.push(cur)
    out.push({ name: t.text.toUpperCase(), start: t.pos, end: toks[k].end, args: args.map((a) => ({ tokens: a, calls: callsIn(a) })) })
    i = k
  }
  return out
}

const fieldsIn = (toks: Token[]): string[] => toks.filter((t) => t.kind === 'field').map(fieldName)
/** The columns an expression reads, in the order it names them. */
export const fieldsRead = (expr: string): string[] => fieldsIn(highlightTokens(expr))
const callTokens = (c: Call): Token[] => c.args.flatMap((a) => a.tokens)

/** The column an expression is, when it is nothing else (`[Regione]`). */
export function plainField(expr: string | null | undefined): string | null {
  const toks = words(highlightTokens(expr ?? ''))
  return toks.length === 1 && toks[0].kind === 'field' && toks[0].text.endsWith(']') ? fieldName(toks[0]) : null
}

const VALUE_ARGS: Record<string, number> = { SUMIF: 2, COUNTIF: 1 }
/** What an aggregate names as its last argument, a dataset or a group, if it names one (the engine's `scope_name`). */
export function scopeOf(c: Call, datasets: string[], groups: (string | null)[]): string | null {
  const last = c.args.at(-1)
  const w = last ? words(last.tokens) : []
  if (w.length !== 1 || w[0].kind !== 'str') return null
  const value = strValue(w[0])
  if (c.args.length === (VALUE_ARGS[c.name] ?? 1) + 1) return value
  if (c.name === 'COUNT' && c.args.length === 1 && (datasets.includes(value) || groups.includes(value))) return value
  return null
}

export interface AggregateRead { call: Call; mode: 'here' | 'running' | 'up' | 'lookup'; ref: Call | string | null }
/** The aggregates an expression writes, each with where its rows are (the engine's `_aggregates`). */
export function* aggregateReadsOf(calls: Call[], mode: AggregateRead['mode'] = 'here', ref: Call | string | null = null): Generator<AggregateRead> {
  for (const c of calls) {
    if (AGGREGATES.has(c.name)) yield { call: c, mode, ref }
    else if (c.name === 'RUNNING') for (const a of c.args) yield* aggregateReadsOf(a.calls, 'running', null)
    else if (c.name === 'PERCENT') {
      const g = c.args[1] ? words(c.args[1].tokens) : []
      const group = g.length === 1 && g[0].kind === 'str' ? strValue(g[0]) : null
      if (c.args[0]) { yield* aggregateReadsOf(c.args[0].calls, mode, ref); yield* aggregateReadsOf(c.args[0].calls, 'up', group) }
    } else if (c.name === 'LOOKUP') {
      if (c.args[0]) yield* aggregateReadsOf(c.args[0].calls, mode, ref)
      if (c.args[2]) yield* aggregateReadsOf(c.args[2].calls, 'lookup', c)
    } else for (const a of c.args) yield* aggregateReadsOf(a.calls, mode, ref)
  }
}

/** The LOOKUPs of an expression, wherever they are written. */
export function lookupsIn(calls: Call[]): Call[] {
  return calls.flatMap((c) => [...(c.name === 'LOOKUP' ? [c] : []), ...lookupsIn(c.args.flatMap((a) => a.calls))])
}

/** The columns read outside any aggregate (and outside PERCENT, RUNNING and LOOKUP): where the rows of a group are reduced to
 *  one, a bare column is its first row's. With the token that names each. */
export function bareFields(toks: Token[]): Token[] {
  const spans: [number, number][] = []
  const walk = (calls: Call[]) => {
    for (const c of calls) {
      if (AGGREGATES.has(c.name) || ['PERCENT', 'RUNNING', 'LOOKUP'].includes(c.name)) spans.push([c.start, c.end])
      else for (const a of c.args) walk(a.calls)
    }
  }
  walk(callsIn(toks))
  return toks.filter((t) => t.kind === 'field' && !spans.some(([a, b]) => t.pos >= a && t.end <= b))
}

// ── what a dataset from a model is made of ───────────────────────────────────

interface Col { role: 'attribute' | 'measure'; reagg: Reagg | null; many: boolean }
export interface ModelInfo { cols: Map<string, Col>; attrs: string[]; alias: Map<string, string>; many: string[] }

/** The arithmetic of an expression of columns: a constant, a linear combination of `sum` columns (with literal coefficients and
 *  no constant term), or neither (null). The engine's `_linear`. */
function arithmetic(toks: Token[], cols: Map<string, Col>): { kind: 'const' | 'lin'; value?: number } | null {
  let i = 0
  const peek = () => toks[i]
  type R = { kind: 'const' | 'lin'; value?: number } | null
  const factor = (): R => {
    const t = peek()
    if (!t) return null
    if (t.kind === 'op' && t.text === '-') { i++; const f = factor(); return f && { kind: f.kind, value: f.value == null ? undefined : -f.value } }
    if (t.kind === 'num') { i++; return { kind: 'const', value: Number(t.text) } }
    if (t.kind === 'field') { i++; const c = cols.get(fieldName(t)); return c && c.role === 'measure' && c.reagg === 'sum' ? { kind: 'lin' } : null }
    if (t.kind === 'punct' && t.text === '(') {
      i++
      const e = expr()
      if (peek()?.kind === 'punct' && peek().text === ')') { i++; return e }
      return null
    }
    return null
  }
  const term = (): R => {
    let a = factor()
    while (a && peek()?.kind === 'op' && (peek().text === '*' || peek().text === '/')) {
      const op = peek().text
      i++
      const b = factor()
      if (!b) return null
      if (op === '*') a = a.kind === 'const' && b.kind === 'const' ? { kind: 'const', value: (a.value ?? 0) * (b.value ?? 0) } : a.kind === 'const' || b.kind === 'const' ? { kind: 'lin' } : null
      else if (b.kind === 'const' && b.value !== 0) a = a.kind === 'const' ? { kind: 'const', value: (a.value ?? 0) / (b.value ?? 1) } : { kind: 'lin' }
      else a = null
    }
    return a
  }
  const expr = (): R => {
    let a = term()
    while (a && peek()?.kind === 'op' && (peek().text === '+' || peek().text === '-')) {
      i++
      const b = term()
      if (!b) return null
      a = a.kind === 'lin' && b.kind === 'lin' ? { kind: 'lin' } : a.kind === 'const' && b.kind === 'const' ? { kind: 'const' } : null
    }
    return a
  }
  const r = expr()
  return i === toks.length ? r : null
}

/** The columns of a dataset from a model as the engine's check sees them (`model_columns`, `model_attributes`, `model_aliases`):
 *  what the gateway wrote of each field, and its calculated fields, a measure when they read one. */
export function modelInfo(ds: DDataset): ModelInfo | null {
  const source = sourceOf(ds)
  if (!source) return null
  const cols = new Map<string, Col>()
  for (const f of ds.fields ?? []) {
    if (f.model && (f.model.role === 'attribute' || f.model.role === 'measure')) {
      cols.set(f.name, { role: f.model.role, reagg: f.model.role === 'measure' ? f.model.reagg ?? null : null, many: !!f.model.many })
    }
  }
  const alias = new Map<string, string>()
  for (const c of ds.calculated ?? []) {
    const toks = words(highlightTokens(c.expr))
    const reads = fieldsIn(toks).filter((n) => cols.has(n))
    if (!reads.some((n) => cols.get(n)!.role === 'measure')) { cols.set(c.name, { role: 'attribute', reagg: null, many: false }); continue }
    const one = toks.length === 1 && toks[0].kind === 'field' ? cols.get(fieldName(toks[0])) : undefined
    if (one) cols.set(c.name, { role: 'measure', reagg: one.reagg, many: false })
    else if (!toks.some((t) => t.kind === 'fn') && new Set(reads).size === 1 && arithmetic(toks, cols)?.kind === 'lin') cols.set(c.name, { role: 'measure', reagg: 'sum', many: false })
    else cols.set(c.name, { role: 'measure', reagg: null, many: false })
  }
  const attrs = [...(source.attributes ?? [])]
  for (const [n, c] of cols) if (c.role === 'attribute' && !attrs.includes(n) && (ds.fields ?? []).some((f) => f.name === n)) attrs.push(n)
  for (const c of ds.calculated ?? []) {
    const f = plainField(c.expr)
    if (f) { const base = alias.get(f) ?? f; if (attrs.includes(base)) alias.set(c.name, base) }
  }
  return { cols, attrs, alias, many: attrs.filter((a) => cols.get(a)?.many) }
}

// ── the check, where each element of a tile reads ────────────────────────────

export interface Refusal {
  /** the dataset whose column is added up */
  dataset: string
  measure: string
  /** `grain`: a measure that does not add up read across rows of a finer grain; `many`: an attribute beyond a many-to-many join left out of the grouping */
  kind: 'grain' | 'many'
  /** the property of the tile that reads it (`value`, `columns[1].total`, `series[0].value`...) */
  at: string
  /** the plain keys of the groups it is read in ('' for a key that is an expression) */
  point: string[]
}

interface Where {
  /** where the aggregates are worked out, each as the keys (expressions) of the groups whose rows they read */
  points: string[][]
  scopes?: { name: string | null; by: string }[]
  running?: string[][]
  up?: string[][]
  bare?: boolean
}

class Judge {
  out: Refusal[] = []
  private info = new Map<string, ModelInfo | null>()
  private doc: Pick<DDefinition, 'datasets'>
  readonly dataset: string
  constructor(doc: Pick<DDefinition, 'datasets'>, dataset: string) {
    this.doc = doc
    this.dataset = dataset
  }
  private of(name: string): ModelInfo | null {
    if (!this.info.has(name)) { const d = this.doc.datasets.find((x) => x.name === name); this.info.set(name, d ? modelInfo(d) : null) }
    return this.info.get(name)!
  }
  private keys(info: ModelInfo, point: string[]): Set<string> {
    const k = new Set<string>()
    for (const e of point) { const n = plainField(e); if (n) k.add(info.alias.get(n) ?? n) }
    return k
  }
  private judge(at: string, target: string, read: string[], points: string[][], bareRead = false) {
    const info = this.of(target)
    if (!info) return
    for (const pt of points) {
      const keys = this.keys(info, pt)
      for (const m of read) {
        const c = info.cols.get(m)
        if (!c || c.role !== 'measure') continue
        const point = pt.map((e) => plainField(e) ?? '')
        if (c.reagg == null && info.attrs.length && !info.attrs.every((a) => keys.has(a))) this.push({ dataset: target, measure: m, kind: 'grain', at, point })
        // a column read bare is only judged for the grain: a plain read of one that adds up is the cell's, always allowed
        if (!bareRead) for (const a of info.many) if (!keys.has(a)) this.push({ dataset: target, measure: m, kind: 'many', at, point })
      }
    }
  }
  private push(r: Refusal) {
    if (!this.out.some((x) => x.dataset === r.dataset && x.measure === r.measure && x.kind === r.kind && x.at === r.at && x.point.join('\u0000') === r.point.join('\u0000'))) this.out.push(r)
  }
  /** An expression of the tile, with where its aggregates are worked out. */
  expr(text: unknown, at: string, w: Where = { points: [[]] }) {
    if (typeof text !== 'string' || !text.trim()) return
    const toks = highlightTokens(text)
    const calls = callsIn(toks)
    const names = (w.scopes ?? []).map((s) => s.name)
    const datasets = this.doc.datasets.map((d) => d.name)
    for (const { call, mode, ref } of aggregateReadsOf(calls)) {
      let target = this.dataset
      let where = w.points
      if (mode === 'running') where = w.running ?? w.points
      else if (mode === 'up') {
        if (ref == null) where = w.up ?? w.points
        else if (typeof ref === 'string' && names.includes(ref)) where = [(w.scopes ?? []).slice(0, names.indexOf(ref) + 1).map((s) => s.by)]
        else continue
      } else if (mode === 'lookup') {
        const lookup = ref as Call
        const dsArg = lookup.args[3] ? words(lookup.args[3].tokens) : []
        if (dsArg.length === 1 && dsArg[0].kind === 'str') target = strValue(dsArg[0])
        where = [[lookup.args[1] ? lookup.args[1].tokens.map((t) => t.text).join('').trim() : '']]
      }
      if (mode === 'here' || mode === 'running') {
        const named = scopeOf(call, datasets, names)
        if (named != null) {
          if (datasets.includes(named)) { target = named; where = [[]] }
          else if (names.includes(named)) where = [(w.scopes ?? []).slice(0, names.indexOf(named) + 1).map((s) => s.by)]
        }
      }
      this.judge(at, target, [...new Set(fieldsIn(callTokens(call)))].sort(), where)
    }
    if (w.bare) for (const t of bareFields(toks)) this.judge(at, this.dataset, [fieldName(t)], w.points, true)
    // what a LOOKUP gives of a key that more than one row has is its first row's
    for (const lk of lookupsIn(calls)) {
      if (lk.args.length < 3) continue
      const dsArg = lk.args[3] ? words(lk.args[3].tokens) : []
      const target = dsArg.length === 1 && dsArg[0].kind === 'str' ? strValue(dsArg[0]) : this.dataset
      const key = lk.args[1].tokens.map((t) => t.text).join('').trim()
      for (const t of bareFields(lk.args[2].tokens)) this.judge(at, target, [fieldName(t)], [[key]], true)
    }
  }
}

/** The dataset a tile reads: its own, or the only one there is. */
const datasetOf = (doc: Pick<DDefinition, 'datasets'>, tile: Tile): string | null => tile.dataset ?? (doc.datasets.length === 1 ? doc.datasets[0].name : null)

/** Whether an expression holds an aggregate (the engine's `is_aggregate`). */
function isAggregate(expr: string): boolean {
  const walk = (calls: Call[]): boolean => calls.some((c) => AGGREGATES.has(c.name) || c.name === 'PERCENT' || c.name === 'RUNNING' || c.args.some((a) => walk(a.calls)))
  return walk(callsIn(highlightTokens(expr)))
}

/** Whether a chart's series reduces the rows of a group to one: not an xy chart, which reads x and y on each row, nor a scatter or
 *  a density chart whose series is not an aggregate (a mark for each row). */
function reduces(tile: Tile, value: unknown): boolean {
  if (tile.kind === 'xy') return false
  if (['scatter', 'density'].includes(tile.kind) && typeof value === 'string') return isAggregate(value)
  return true
}

/** Everything the engine's check judges in a tile over a dataset from a model, element by element, as it does (`_Checks.item`:
 *  a table's rows, its group labels and totals at each level, a chart's categories and the total beyond them, a KPI's value). */
export function tileRefusals(doc: Pick<DDefinition, 'datasets'>, tile: Tile): Refusal[] {
  // a definition with no dataset from a model has nothing to judge: nothing is read of its tiles
  if (!doc.datasets.some((d) => d.source?.kind === 'semantic_model')) return []
  const name = datasetOf(doc, tile)
  if (!name || !doc.datasets.some((d) => d.name === name)) return []
  const j = new Judge(doc, name)
  j.expr(tile.visible, 'visible', { points: [[]], bare: true })
  if (tile.type === 'text') {
    if (typeof tile.value === 'string' && tile.value.trim().startsWith('=')) j.expr(tile.value.trim().slice(1), 'value', { points: [[]], bare: true })
  } else if (tile.type === 'kpi') {
    j.expr(tile.value, 'value', { points: [[]], bare: true })
    j.expr(tile.compare, 'compare', { points: [[]], bare: true })
    if (tile.sparkline) j.expr(tile.sparkline.value, 'sparkline.value', { points: [[tile.sparkline.category]], bare: true })
  } else if (tile.type === 'chart') {
    j.expr(tile.filter, 'filter')
    const drawn = [tile.category, tile.split_by].filter((k) => typeof k === 'string' && k.trim())
    const places: string[][] = tile.kind === 'xy' ? [[]] : [drawn]
    if (['pie', 'donut', 'waterfall'].includes(tile.kind) || tile.options?.top) places.push([])
    ;(tile.series ?? []).forEach((s: any, i: number) => j.expr(s.value, `series[${i}].value`, { points: places, up: [[]], bare: reduces(tile, s.value) }))
    j.expr(tile.options?.sort_by, 'options.sort_by', { points: [tile.category?.trim() ? [tile.category] : []], bare: true })
    if (typeof tile.options?.target === 'string') j.expr(tile.options.target, 'options.target', { points: [[]], bare: true })
    if (tile.kind === 'xy') {
      ;(tile.series ?? []).forEach((s: any, i: number) => j.expr(s.label, `series[${i}].label`))
      j.expr(tile.options?.y_categories, 'options.y_categories')
      const t = tile.options?.target_x
      for (const [i, x] of (Array.isArray(t) ? t : t == null ? [] : [t]).entries()) j.expr(x, `options.target_x[${i}]`, { points: [[]], bare: true })
    }
  } else if (tile.type === 'table') {
    const groups: any[] = tile.groups ?? []
    const names = groups.map((g) => groupName(g))
    const bys: string[] = groups.map((g) => g.by)
    const scopes = groups.map((g, i) => ({ name: names[i], by: g.by }))
    const footers = groups.flatMap((g, i) => (g.footer ? [i] : []))
    const every = [bys]
    const grand = !!tile.grand_total
    const ends = [...footers.map((i) => bys.slice(0, i + 1)), ...(grand ? [[]] : [])]
    const above = [...footers.map((i) => bys.slice(0, i)), ...(grand ? [[]] : [])]
    j.expr(tile.filter, 'filter')
    groups.forEach((g, i) => j.expr(g.label, `groups[${i}].label`, { points: [bys.slice(0, i + 1)], scopes, running: [bys.slice(0, i)], up: [bys.slice(0, i)], bare: true }))
    ;(tile.columns ?? []).forEach((c: any, i: number) => {
      j.expr(c.value, `columns[${i}].value`, { points: every, scopes })
      j.expr(c.total, `columns[${i}].total`, { points: ends, scopes, running: above, up: above, bare: true })
      ;(c.rules ?? []).forEach((r: any, k: number) => j.expr(r.when, `columns[${i}].rules[${k}].when`, { points: every, scopes }))
    })
    if (tile.matrix) {
      const levels: string[] = ([] as unknown[]).concat(tile.matrix.columns_by ?? []).filter((x): x is string => typeof x === 'string' && !!x.trim())
      const inner = names.length - 1
      const lv = names.length ? [...footers.filter((i) => i < inner), inner] : []
      const rows = [...lv.map((i) => bys.slice(0, i + 1)), ...(grand || !lv.length ? [[]] : [])]
      const seen = [...rows.map((pt) => [...pt, ...levels]), ...(tile.matrix.total !== false ? rows : [])]
      j.expr(tile.matrix.value, 'matrix.value', { points: seen, scopes, bare: true })
    }
  }
  return j.out
}

// ── the way out ──────────────────────────────────────────────────────────────

/** Why a tile cannot be given the dataset that would let it add up, in a word the designer says. */
export type Why = 'keys' | 'reads' | 'filter' | 'footer' | 'many'

export interface TileNeeds {
  /** the dataset the tile reads */
  dataset: string
  /** everything the engine's check refuses in the tile */
  refusals: Refusal[]
  /** measures that do not add up, read across rows of a finer grain than the tile groups by: the model asked at the tile's grain */
  grain: string[]
  /** measures that do not add up, wanted as one number for the whole (a KPI, a grand total): the model asked of no attribute */
  total: string[]
  /** why a way out is not offered, with the names it is about */
  why: { grain?: { code: Why; names: string[] }; total?: { code: Why; names: string[] } }
}

const STRINGS_NOT_READ = new Set(['id', 'type', 'kind', 'dataset', 'title'])
/** Every column the tile names anywhere in what it says (its values, filter, sort, rules, options, labels, sparkline). */
export function tileReads(tile: unknown): string[] {
  const out: string[] = []
  const walk = (v: unknown, key = '') => {
    if (typeof v === 'string') { if (!STRINGS_NOT_READ.has(key) && v.includes('[')) out.push(...fieldsRead(v)) }
    else if (Array.isArray(v)) v.forEach((x) => walk(x, key))
    else if (v && typeof v === 'object') for (const [k, x] of Object.entries(v)) if (k !== 'grid') walk(x, k)
  }
  walk(tile)
  return [...new Set(out)]
}

/** The plain fields a tile groups by (a chart's category and split, a table's groups, a matrix's columns); null when one is an
 *  expression, which names no attribute. */
export function tileKeys(tile: Tile): string[] | null {
  const raw: unknown[] = tile.type === 'chart' ? [tile.category, tile.split_by]
    : tile.type === 'table' ? [...(tile.groups ?? []).map((g: any) => g.by), ...([] as unknown[]).concat(tile.matrix?.columns_by ?? [])] : []
  const keys: string[] = []
  for (const r of raw) {
    if (typeof r !== 'string' || !r.trim()) continue
    const p = plainField(r)
    if (p == null) return null
    keys.push(p)
  }
  return keys
}

const totalLike = (tile: Tile, r: Refusal) => r.kind === 'grain' && r.point.length === 0
  && (tile.type === 'kpi' ? r.at === 'value' || r.at === 'compare' : tile.type === 'table' && !tile.matrix && /^columns\[\d+\]\.total$/.test(r.at))

/** What the engine's check will refuse in a tile over a dataset from a model, and which way out the designer can offer for it
 *  (null when it refuses nothing). */
export function tileNeeds(doc: Pick<DDefinition, 'datasets'>, tile: Tile): TileNeeds | null {
  const name = datasetOf(doc, tile)
  const refusals = tileRefusals(doc, tile)
  if (!name || !refusals.length) return null
  const mine = refusals.filter((r) => r.dataset === name)
  const needs: TileNeeds = { dataset: name, refusals, grain: [], total: [], why: {} }
  const measures = [...new Set(mine.map((r) => r.measure))]
  const total: string[] = []
  const grain: string[] = []
  const footer: string[] = []
  const atFooter = (r: Refusal) => tile.type === 'table' && !tile.matrix && /^columns\[\d+\]\.total$/.test(r.at) && r.point.length > 0
  for (const m of measures) {
    const rs = mine.filter((r) => r.measure === m)
    if (rs.some((r) => r.kind === 'many')) continue
    if (rs.every((r) => totalLike(tile, r))) total.push(m)
    // the footer of a group is the group's: neither the dataset at the grain nor the total of the whole is its number
    else if (rs.some(atFooter)) footer.push(m)
    else grain.push(m)
  }
  if (footer.length) needs.why.total = { code: 'footer', names: footer }
  const manyNames = [...new Set(mine.filter((r) => r.kind === 'many').map((r) => r.measure))]
  if (manyNames.length) { needs.why.grain = { code: 'many', names: manyNames } }
  if (total.length) {
    const footed = tile.type === 'table' && (tile.groups ?? []).some((g: any) => g.footer)
    if (footed) needs.why.total = { code: 'footer', names: [...(needs.why.total?.names ?? []), ...total] }
    else if (typeof tile.filter === 'string' && tile.filter.trim()) needs.why.total = { code: 'filter', names: total }
    else needs.total = total
  }
  if (grain.length) {
    const blocked = grainBlocked(doc, tile)
    if (blocked) needs.why.grain = blocked
    else needs.grain = grain
  }
  return needs
}

/** The columns a set of names needs of a dataset: the measures among them, those its calculated fields read (carried with them),
 *  and the attributes they read. */
function closure(ds: DDataset, info: ModelInfo, names: Iterable<string>): { measures: string[]; attributes: string[]; calculated: DCalculated[] } {
  const calc = new Map((ds.calculated ?? []).map((c) => [c.name, c]))
  const carried: DCalculated[] = []
  const seen = new Set<string>()
  const measures: string[] = []
  const attributes: string[] = []
  const take = (n: string) => {
    if (seen.has(n)) return
    seen.add(n)
    const c = calc.get(n)
    if (c) { carried.push(c); for (const d of fieldsRead(c.expr)) take(d) }
    else if (info.cols.get(n)?.role === 'measure') measures.push(n)
    else if (info.cols.get(n)?.role === 'attribute') attributes.push(n)
  }
  for (const n of names) take(n)
  return { measures, attributes, calculated: carried }
}

/** What the dataset at the tile's grain has to hold: the attributes it groups by, the measures it reads and the calculated
 *  fields it uses; or why that cannot be made (`names`: the columns it is about). */
function question(ds: DDataset, tile: Tile, keys: string[] | null): { attributes: string[]; measures: string[]; calculated: DCalculated[] } | { why: Why; names: string[] } {
  const info = modelInfo(ds)
  if (!info || keys == null) return { why: 'keys', names: [] }
  const attributes: string[] = []
  for (const k of keys) {
    const base = info.alias.get(k) ?? k
    if (!info.attrs.includes(base)) return { why: 'keys', names: [k] }
    if (!attributes.includes(base)) attributes.push(base)
  }
  const c = closure(ds, info, [...tileReads(tile), ...keys])
  // what the tile reads of the rows beside what it groups by (a filter, a sort, a rule) would make the grain finer
  const outside = c.attributes.filter((n) => !attributes.includes(n) && !keys.includes(n))
  if (outside.length) return { why: 'reads', names: outside }
  return { attributes, measures: c.measures, calculated: c.calculated }
}

const grainBlocked = (doc: Pick<DDefinition, 'datasets'>, tile: Tile): { code: Why; names: string[] } | null => {
  const ds = doc.datasets.find((d) => d.name === datasetOf(doc, tile))
  if (!ds) return { code: 'keys', names: [] }
  const q = question(ds, tile, tileKeys(tile))
  return 'why' in q ? { code: q.why, names: q.names } : null
}

export type Problem = { problem: 'datasets' | Why | 'measures' | 'nothing'; names?: string[] }
type Made = { dataset: string; created: boolean; changed?: number }

/** «Ask the model at this grain»: the dataset with the attributes the tile groups by and the measures and calculated fields it
 *  reads, made or found again, and the tile pointed at it; the filters of the dataset it came from stay. The dataset the tile
 *  left, when nothing reads it any more, goes. A problem says why not. */
export function askAtThisGrain(doc: DDefinition, tile: Tile): Made | Problem {
  const from = doc.datasets.find((d) => d.name === datasetOf(doc, tile))
  const source = sourceOf(from)
  if (!from || !source) return { problem: 'nothing' }
  const q = question(from, tile, tileKeys(tile))
  if ('why' in q) return { problem: q.why, names: q.names }
  if (!q.measures.length) return { problem: 'measures' }
  const wanted: ModelSource = { ...clone(source), attributes: q.attributes, measures: q.measures }
  delete wanted.sort
  const got = ensureDataset(doc, wanted, fieldsOfQuestion(from, wanted), q.calculated)
  if (!got) return { problem: 'datasets' }
  tile.dataset = got.dataset
  dropIfUnused(doc, from.name)
  return got
}

/** The expression with each aggregate that is only a measure of `names` read from the dataset of totals, `MAX([m], "totals")`
 *  (one row there, so any aggregate is that row), and with a bare measure of `names` the same when `bare`. */
export function withTotals(expr: string, names: Set<string>, dataset: string, bare = false): string {
  const toks = highlightTokens(expr)
  const scoped = (n: string) => `MAX(${fieldRef(n)}, "${dataset.replaceAll('"', '""')}")`
  const datasets = [dataset]
  const edits: { start: number; end: number; text: string }[] = []
  const walk = (calls: Call[]) => {
    for (const c of calls) {
      if (AGGREGATES.has(c.name)) {
        const first = c.args[0] ? words(c.args[0].tokens) : []
        const only = first.length === 1 && first[0].kind === 'field' ? fieldName(first[0]) : null
        if (only && names.has(only) && scopeOf(c, datasets, []) == null && c.args.length === (VALUE_ARGS[c.name] ?? 1)) edits.push({ start: c.start, end: c.end, text: scoped(only) })
      } else if (!['PERCENT', 'RUNNING', 'LOOKUP'].includes(c.name)) for (const a of c.args) walk(a.calls)
    }
  }
  walk(callsIn(toks))
  if (bare) {
    for (const t of bareFields(toks)) {
      const n = fieldName(t)
      if (names.has(n) && !edits.some((e) => t.pos >= e.start && t.end <= e.end)) edits.push({ start: t.pos, end: t.end, text: scoped(n) })
    }
  }
  let out = expr
  for (const e of edits.sort((a, b) => b.start - a.start)) out = out.slice(0, e.start) + e.text + out.slice(e.end)
  return out
}

/** «Add the total»: the dataset of the model asked of no attribute, with the measures the tile wants as one number, made or found
 *  again; the tile reads them from it (a KPI's value and comparison, the totals of a table's columns). The tile keeps its own
 *  dataset. `changed` counts what was rewritten; a problem says why nothing was. */
export function addTotals(doc: DDefinition, tile: Tile): Made | Problem {
  const needs = tileNeeds(doc, tile)
  const from = doc.datasets.find((d) => d.name === datasetOf(doc, tile))
  const source = sourceOf(from)
  if (!needs || !from || !source) return { problem: 'nothing' }
  if (!needs.total.length) return { problem: needs.why.total?.code ?? 'nothing', names: needs.why.total?.names }
  const info = modelInfo(from)!
  const c = closure(from, info, needs.total)
  if (c.attributes.length) return { problem: 'reads', names: c.attributes }
  const wanted: ModelSource = { ...clone(source), attributes: [], measures: c.measures }
  delete wanted.sort
  const got = ensureDataset(doc, wanted, fieldsOfQuestion(from, wanted), c.calculated)
  if (!got) return { problem: 'datasets' }
  const names = new Set(needs.total)
  let changed = 0
  const rewrite = (o: Record<string, any>, key: string) => {
    const before = o[key]
    if (typeof before !== 'string') return
    const after = withTotals(before, names, got.dataset, true)
    if (after !== before) { o[key] = after; changed++ }
  }
  if (tile.type === 'kpi') { rewrite(tile, 'value'); rewrite(tile, 'compare') }
  else if (tile.type === 'table' && !tile.matrix) for (const c of tile.columns ?? []) rewrite(c, 'total')
  return { ...got, changed }
}


/** The datasets of a model with no attribute that the totals of a table's columns read while the table has the footer of a group:
 *  a total is worked out at the end of each group with a footer, and `MAX([m], "totals")` is the whole's in every one of them
 *  (the engine allows it: the dataset is one row). Said in the tile's section, so that a footer turned on later does not go unseen. */
export function totalsInFooters(doc: Pick<DDefinition, 'datasets'>, tile: Tile): string[] {
  if (tile.type !== 'table' || tile.matrix || !(tile.groups ?? []).some((g: any) => g.footer)) return []
  if (!doc.datasets.some((d) => d.source?.kind === 'semantic_model')) return []
  const named = new Set<string>()
  const datasets = doc.datasets.map((d) => d.name)
  for (const c of tile.columns ?? []) {
    if (typeof c.total !== 'string') continue
    for (const { call } of aggregateReadsOf(callsIn(highlightTokens(c.total)))) {
      const scope = scopeOf(call, datasets, [])
      const ds = scope == null ? undefined : doc.datasets.find((d) => d.name === scope)
      if (ds && sourceOf(ds) && !(sourceOf(ds)!.attributes ?? []).length) named.add(ds.name)
    }
  }
  return [...named]
}
