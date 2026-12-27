// The report designer's model: the definition (`v: 1`) as the designer edits it, typed
// item by item, and what the editor needs around it — the page's geometry in millimetres,
// the items a new drop makes, the cleaning before a save (lengths to a tenth, no empty
// expressions), and the problems of a refused save mapped to an item and a property.
// The rules are the gateway's (services/report_definition.py) and the engine's
// (backend/app/reports/definition.py); docs/specs/reports.md, «The definition».
import type { ReportDefinition } from '~/composables/useReports'

// ── the definition ───────────────────────────────────────────────────────────
export type BandName = 'page_header' | 'body' | 'page_footer'
export type ItemType = 'text' | 'image' | 'line' | 'rect' | 'table' | 'chart' | 'kpi' | 'comment'
export type Align = 'left' | 'center' | 'right'

export interface DStyle {
  size?: number | null // points
  weight?: 'normal' | 'semibold' | 'bold' | null
  italic?: boolean | null
  color?: string | null
  background?: string | null
  align?: Align | null
  valign?: 'top' | 'middle' | 'bottom' | null
  padding?: number | null
  border?: { width?: number; color?: string } | null
  radius?: number | null
  format?: string | null
  can_grow?: boolean
}

interface DBase {
  id: string
  x: number
  y: number
  w: number
  h: number
  style?: DStyle
  visible?: string | null
}

export interface DText extends DBase { type: 'text'; value: string; dataset?: string | null }
export interface DImage extends DBase { type: 'image'; asset: string; fit?: 'contain' | 'cover' | 'stretch' }
export interface DLine extends DBase { type: 'line' }
export interface DRect extends DBase { type: 'rect' }

export interface DRule { when: string; style: DStyle }
export interface DColumn {
  header?: string
  value: string
  width?: number | null
  align?: Align | null
  format?: string | null
  total?: string | null
  style?: DStyle
  rules?: DRule[]
}
export interface DGroup {
  by: string
  name?: string | null
  label?: string | null
  header?: boolean
  footer?: boolean
  page_break?: 'none' | 'between' | 'after'
  sort?: 'asc' | 'desc'
  keep_together?: boolean
}
export interface DMatrix { columns_by: string; value: string; total?: boolean; format?: string | null; width?: number | null }
export interface DTable extends DBase {
  type: 'table'
  dataset: string
  title?: string | null
  columns: DColumn[]
  groups?: DGroup[]
  detail?: boolean
  sort?: { by: string; dir?: 'asc' | 'desc' }[]
  filter?: string | null
  repeat_header?: boolean
  grand_total?: boolean
  zebra?: boolean
  matrix?: DMatrix | null
  interactive?: { sort?: boolean; toggle?: boolean }
}

export const CHART_KINDS = ['bar', 'column', 'line', 'area', 'pie', 'donut', 'combo', 'waterfall', 'funnel', 'treemap',
  'heatmap', 'scatter', 'gauge', 'bullet'] as const
export type ChartKind = typeof CHART_KINDS[number]
export interface DSeries { value: string; name?: string; as?: 'bar' | 'line' | null; axis?: 'left' | 'right'; format?: string | null }
export interface DChartOptions {
  stacked?: boolean
  labels?: boolean
  legend?: boolean | null
  sort?: 'none' | 'asc' | 'desc'
  /** what `sort` compares, on each category's rows; none: the first series' value */
  sort_by?: string | null
  top?: number | null
  min?: number | null
  max?: number | null
  target?: number | string | null
  bands?: number[]
  format?: string | null
}
// the options the chart panel shows only for some kinds (RdChartProps.vue)
export const SCALED_KINDS: readonly ChartKind[] = ['gauge', 'bullet']
export const STACKABLE_KINDS: readonly ChartKind[] = ['bar', 'column', 'area', 'combo']
// a funnel and a treemap lay out by value whatever the order, a gauge has one value
export const UNORDERED_KINDS: readonly ChartKind[] = ['funnel', 'treemap', 'gauge']

/** A chart that becomes `kind`: the options its panel does not show go. Left in the definition they
 *  would be out of reach and still change the drawing (a gauge's min and max fixing a bar chart's
 *  axis or a heatmap's colours, a column chart's «stacked» stacking a line chart's lines). The
 *  others stay; an undo brings back what went. Returns the names removed. */
export function dropOptionsOfOtherKinds(chart: { kind: ChartKind; options?: DChartOptions }, kind: ChartKind): string[] {
  chart.kind = kind
  const o = chart.options
  if (!o) return []
  const gone: (keyof DChartOptions)[] = []
  if (!SCALED_KINDS.includes(kind)) gone.push('min', 'max', 'target', 'bands')
  if (!STACKABLE_KINDS.includes(kind)) gone.push('stacked')
  if (UNORDERED_KINDS.includes(kind)) gone.push('sort', 'sort_by')
  const removed = gone.filter((k) => k in o)
  for (const k of removed) delete o[k]
  return removed
}
export interface DChart extends DBase {
  type: 'chart'
  dataset: string
  kind: ChartKind
  title?: string | null
  category?: string | null
  series: DSeries[]
  split_by?: string | null
  options?: DChartOptions
}
export interface DKpi extends DBase {
  type: 'kpi'
  dataset: string
  label?: string
  value: string
  compare?: string | null
  format?: string | null
  sparkline?: { category: string; value: string } | null
}

/** A text a model writes on the numbers of other items (docs/specs/ai-comment.md). */
export interface DComment extends DBase {
  type: 'comment'
  title?: string
  instruction?: string
  reads: string[]
}
export type DItem = DText | DImage | DLine | DRect | DTable | DChart | DKpi | DComment

/** What a dataset from a model says of a column (docs/specs/semantic-model-consumers.md, «The dataset from a model»): its
 *  role, how a measure may be rolled up (`reagg`: null is never), an attribute beyond a many-to-many join, and the format the
 *  model declares for it (`format`: what a new tile or column writes it in). */
export interface DModelField { role: 'attribute' | 'measure'; reagg?: 'sum' | 'min' | 'max' | null; many?: boolean; format?: string }
export interface DField { name: string; type: string; model?: DModelField }
export interface DCalculated { name: string; expr: string }
export interface DFilter { column: string; op: string; value?: unknown }
/** A filter of a model's question (docs/specs/semantic-model-consumers.md): an attribute of the model, not a column. */
export interface DModelFilter { attribute: string; op: string; value?: unknown }
export interface DModelSort { by: string; direction?: 'asc' | 'desc' }
export type DSource =
  | { kind: 'sql'; sql: string; connection_id: number | null; engine: string | null }
  | { kind: 'datasource'; datasource_id: number; filters?: DFilter[] }
  | { kind: 'view'; view_id: number; filters?: DFilter[] }
  | { kind: 'sql_script'; script_id: number }
  | { kind: 'semantic_model'; model_id: number; attributes?: string[]; measures?: string[]; filters?: DModelFilter[]; sort?: DModelSort[] }
export interface DDataset { name: string; source: DSource; fields?: DField[]; calculated?: DCalculated[] }

export type ParamType = 'text' | 'number' | 'date' | 'boolean'
export interface DParameter {
  name: string
  label?: string
  type: ParamType
  multi?: boolean
  required?: boolean
  default?: unknown
  choices?: { values: unknown[] } | { dataset: string; value: string; label?: string | null } | null
}

export type PageSizeName = 'A4' | 'A3' | 'A5' | 'Letter' | 'Legal'
export interface DBand { height: number; on_first_page?: boolean; on_last_page?: boolean; items: DItem[] }
export interface DDefinition {
  v: 1
  page: { size: PageSizeName | { w: number; h: number }; orientation: 'portrait' | 'landscape'; margins: [number, number, number, number] }
  locale: string
  timezone: string
  theme: { font: string; size: number; color: string; accent: string }
  parameters: DParameter[]
  datasets: DDataset[]
  sections: { page_header: DBand; body: { items: DItem[] }; page_footer: DBand }
}

export const PAGE_SIZES: Record<PageSizeName, [number, number]> = {
  A4: [210, 297], A3: [297, 420], A5: [148, 210], Letter: [215.9, 279.4], Legal: [215.9, 355.6],
}
export const LOCALES = ['en', 'it', 'de', 'es', 'fr'] as const
export const PARAM_TYPES: ParamType[] = ['text', 'number', 'date', 'boolean']
// the placeholder language's names and the API's `format`: no parameter takes them
export const RESERVED_PARAMS = new Set(['today', 'yesterday', 'start_of_month', 'start_of_week', 'start_of_year', 'now',
  'last_refresh', 'run_id', 'flow', 'date', 'datetime', 'format'])
export const NAME_RE = /^[A-Za-z_][A-Za-z0-9_]{0,63}$/
export const ITEM_ID_RE = /^[A-Za-z0-9_-]{1,64}$/
/** What a page header or footer holds. */
export const BAND_ITEM_TYPES: ItemType[] = ['text', 'image', 'line', 'rect']
export const FILTER_OPS = ['=', '<>', '<', '<=', '>', '>=', 'in', 'contains'] as const
// the names of the placeholder language: {today} in a filter is a date, not a parameter
const PLACEHOLDERS = new Set(['today', 'yesterday', 'start_of_month', 'start_of_week', 'start_of_year', 'now', 'last_refresh'])
export const MAX_IMAGE_BYTES = 512 * 1024

// The printed page's own colours (backend/app/reports/model.py, PALETTE): the sheet is
// paper whatever the interface's theme, so the design view draws with these.
export const PAPER = {
  sheet: '#ffffff', rule: '#d9dde5', band: '#e9eef9', head: '#f1f3f5', total: '#1f2933', muted: '#6b7590',
}

// ── geometry (mm) ────────────────────────────────────────────────────────────
export const PT_MM = 25.4 / 72
/** IBM Plex Sans: its capitals' height, in em. Where the PDF starts a text, and how high a line is. */
export const CAP_HEIGHT = 0.698
export const mm1 = (v: number) => Math.round(v * 10) / 10

export function pageSize(def: DDefinition): { w: number; h: number } {
  const s = def.page.size
  const [w, h] = typeof s === 'string' ? PAGE_SIZES[s] ?? PAGE_SIZES.A4 : [s.w, s.h]
  return def.page.orientation === 'landscape' ? { w: Math.max(w, h), h: Math.min(w, h) } : { w, h }
}

/** The width between the margins: every item's x runs from 0 to it. */
export function contentWidth(def: DDefinition): number {
  const [, right, , left] = def.page.margins
  return mm1(pageSize(def).w - left - right)
}

/** The body's height on one page: what is left between the header and the footer. */
export function bodyPageHeight(def: DDefinition): number {
  const [top, , bottom] = def.page.margins
  return mm1(pageSize(def).h - top - bottom - def.sections.page_header.height - def.sections.page_footer.height)
}

export function itemsOf(def: DDefinition, band: BandName): DItem[] {
  return def.sections[band].items
}

export function allowedIn(band: BandName, type: ItemType): boolean {
  return band === 'body' || BAND_ITEM_TYPES.includes(type)
}

/** An item's box as drawn: a line's from its two ends. */
export function boxOf(it: DItem): { x: number; y: number; w: number; h: number } {
  if (it.type === 'line') {
    return { x: Math.min(it.x, it.x + it.w), y: Math.min(it.y, it.y + it.h), w: Math.abs(it.w), h: Math.abs(it.h) }
  }
  return { x: it.x, y: it.y, w: it.w, h: it.h }
}

/** A table, matrix or list takes its row of the body alone: the items whose vertical
 *  range overlaps it (the gateway's _alone_in_its_row). */
export function rowConflicts(items: DItem[], one?: DItem): { table: DItem; other: DItem }[] {
  const out: { table: DItem; other: DItem }[] = []
  for (const t of items) {
    if (t.type !== 'table') continue
    const top = t.y
    const bottom = t.y + t.h
    for (const other of items) {
      if (other === t) continue
      if (one && other !== one && t !== one) continue
      const b = boxOf(other)
      if (b.y < bottom - 1e-6 && b.y + Math.max(b.h, 0.0001) > top + 1e-6) out.push({ table: t, other })
    }
  }
  return out
}

// ── the parts of a table as the design view draws them ───────────────────────
export type TableRowKind = 'title' | 'head' | 'group-head' | 'detail' | 'group-foot' | 'total'
export interface TableRow { kind: TableRowKind; level: number }

/** The rows a table shows in the design view, in order: its header, every group's header,
 *  the detail, every group's footer from the innermost out, the grand total. As the engine
 *  prints them (model.py): where no column has a total, a table's total rows have nothing to
 *  show and are not there, but for the footer that is all that names its group; a matrix's
 *  are its values, and with no group its one row is already the total. */
export function tableRows(t: DTable): TableRow[] {
  const rows: TableRow[] = [{ kind: 'head', level: 0 }]
  // a matrix's innermost group is its rows (the cells): only the outer ones have a header and a total
  const groups = t.matrix ? (t.groups ?? []).slice(0, -1) : t.groups ?? []
  const totals = hasTotals(t)
  groups.forEach((g, i) => { if (g.header !== false) rows.push({ kind: 'group-head', level: i }) })
  if (t.matrix || t.detail !== false || !groups.length) rows.push({ kind: 'detail', level: groups.length })
  for (let i = groups.length - 1; i >= 0; i--) {
    if (groups[i].footer !== false && (t.matrix || totals || groups[i].header === false)) rows.push({ kind: 'group-foot', level: i })
  }
  if (t.grand_total && (t.matrix ? !!t.groups?.length : totals)) rows.push({ kind: 'total', level: 0 })
  return rows
}

// ── a column's total: none until the person asks for one ─────────────────────
export type TotalKind = 'none' | 'sum' | 'avg' | 'min' | 'max' | 'count' | 'custom'
const TOTAL_FUNCTIONS: [TotalKind, string][] = [['sum', 'SUM'], ['avg', 'AVG'], ['min', 'MIN'], ['max', 'MAX'], ['count', 'COUNT']]

/** Whether a column of the table has a total. */
export function hasTotals(t: DTable): boolean {
  return (t.columns ?? []).some((c) => !!c.total?.trim())
}

/** A column's total as its panel offers it: an aggregate of the column's own value, or any
 *  other expression. */
export function totalKind(c: DColumn): TotalKind {
  const total = c.total?.trim()
  if (!total) return 'none'
  return TOTAL_FUNCTIONS.find(([, fn]) => total === `${fn}(${c.value.trim()})`)?.[0] ?? 'custom'
}

/** The totals a column can have: nothing to add up without a value, and a field of text,
 *  dates or true and false has no sum and no average, nor has a measure of a model that does not add up (its total is the model's,
 *  asked at no grain: written by hand, or by the tile's «Add the total»). What it already has stays on the list. */
export function totalChoices(c: DColumn, fields: DField[] | null | undefined): TotalKind[] {
  const value = c.value.trim()
  const field = fields?.find((f) => fieldRef(f.name) === value)
  const unsummable = !!field && ['text', 'date', 'boolean'].includes(fieldKind(field.type))
  const notAdding = field?.model?.role === 'measure' && !field.model.reagg
  const fits = (kind: TotalKind) => {
    if (kind === 'none' || kind === 'custom') return true
    if (kind === totalKind(c)) return true
    if (notAdding) return false
    return !!value && !(unsummable && (kind === 'sum' || kind === 'avg'))
  }
  return (['none', 'sum', 'avg', 'min', 'max', 'count', 'custom'] as TotalKind[]).filter(fits)
}

/** Asks for a column's total (`custom` keeps the text there is, to edit). The table's first
 *  total, with no row to print it, turns the grand total on: a choice that changes nothing on
 *  the page would look broken. It stays the person's to turn off. */
export function chooseTotal(t: DTable, c: DColumn, kind: TotalKind) {
  const first = !hasTotals(t)
  const fn = TOTAL_FUNCTIONS.find(([k]) => k === kind)?.[1]
  if (fn) c.total = `${fn}(${c.value.trim()})`
  else if (kind === 'none') c.total = null
  if (kind !== 'none' && first && !totalRowsOn(t)) t.grand_total = true
}

/** Whether a row of the table is there to print the columns' totals. */
export function totalRowsOn(t: DTable): boolean {
  return !!t.grand_total || (t.groups ?? []).some((g) => g.footer !== false)
}

/** A row's height as the PDF lays it out, from the theme's size (the template's cells: 1.1 mm
 *  above and below a line of text, which Typst measures from the capitals to the baseline). */
export function rowHeight(def: DDefinition): number {
  return mm1(2.2 + def.theme.size * PT_MM * CAP_HEIGHT)
}

export function tableHeight(def: DDefinition, t: DTable): number {
  return mm1(tableRows(t).length * rowHeight(def))
}

// ── new things ───────────────────────────────────────────────────────────────
export function emptyDefinition(): DDefinition {
  return {
    v: 1,
    page: { size: 'A4', orientation: 'portrait', margins: [15, 12, 15, 12] },
    locale: 'en',
    timezone: 'UTC',
    theme: { font: 'IBM Plex Sans', size: 9, color: '#1f2933', accent: '#3b5bdb' },
    parameters: [],
    datasets: [],
    sections: {
      page_header: { height: 18, on_first_page: true, items: [] },
      body: { items: [] },
      page_footer: { height: 10, on_last_page: true, items: [] },
    },
  }
}

/** A definition from the server made whole: what a part leaves out takes its default. */
export function normalize(raw: ReportDefinition | Record<string, any> | null | undefined): DDefinition {
  const base = emptyDefinition()
  const r = (raw ?? {}) as Record<string, any>
  const s = r.sections ?? {}
  const band = (b: any, key: 'on_first_page' | 'on_last_page', fallback: DBand): DBand => ({
    height: typeof b?.height === 'number' ? b.height : fallback.height,
    [key]: b?.[key] !== false,
    items: Array.isArray(b?.items) ? b.items : [],
  })
  const margins = Array.isArray(r.page?.margins) && r.page.margins.length === 4 ? r.page.margins : base.page.margins
  return {
    v: 1,
    page: {
      size: r.page?.size ?? 'A4',
      orientation: r.page?.orientation === 'landscape' ? 'landscape' : 'portrait',
      margins: margins.map((m: unknown) => (typeof m === 'number' ? m : 0)) as DDefinition['page']['margins'],
    },
    locale: typeof r.locale === 'string' ? r.locale : 'en',
    timezone: typeof r.timezone === 'string' && r.timezone ? r.timezone : 'UTC',
    theme: { ...base.theme, ...(r.theme ?? {}) },
    parameters: Array.isArray(r.parameters) ? r.parameters : [],
    datasets: (Array.isArray(r.datasets) ? r.datasets : []).map((d: any) => ({
      ...d, fields: Array.isArray(d.fields) ? d.fields : [], calculated: Array.isArray(d.calculated) ? d.calculated : [],
    })),
    sections: {
      page_header: band(s.page_header, 'on_first_page', base.sections.page_header),
      body: { items: Array.isArray(s.body?.items) ? s.body.items : [] },
      page_footer: band(s.page_footer, 'on_last_page', base.sections.page_footer),
    },
  }
}

const PREFIX: Record<ItemType, string> = {
  text: 'text', image: 'image', line: 'line', rect: 'rect', table: 'table', chart: 'chart', kpi: 'kpi', comment: 'comment',
}

/** A free id for a new item: its type and the first number not taken. */
export function freeId(def: DDefinition, type: ItemType | 'matrix'): string {
  const taken = new Set<string>()
  for (const b of ['page_header', 'body', 'page_footer'] as BandName[]) for (const it of def.sections[b].items) taken.add(it.id)
  const prefix = type === 'matrix' ? 'matrix' : PREFIX[type]
  for (let i = 1; ; i++) if (!taken.has(`${prefix}${i}`)) return `${prefix}${i}`
}

export type InsertKind = ItemType | 'matrix'

/** What was chosen in the preview's form, as a render takes it: a list where the parameter takes several. */
export function chosenParams(parameters: readonly { name: string; multi?: boolean }[], values: Record<string, string | string[] | undefined>): Record<string, string | string[]> {
  const out: Record<string, string | string[]> = {}
  for (const p of parameters) {
    const v = values[p.name]
    if (v === undefined) continue
    const clean = (Array.isArray(v) ? v : p.multi ? v.split(',') : [v]).map((x) => x.trim()).filter(Boolean)
    if (clean.length) out[p.name] = p.multi ? clean : clean[0]
  }
  return out
}

/** A new item of `kind`, at its default size; a table, matrix and chart on the first
 *  dataset, which the person changes in the properties. */
export function newItem(def: DDefinition, kind: InsertKind, at: { x: number; y: number }, dataset?: string): DItem {
  const id = freeId(def, kind)
  const ds = dataset ?? def.datasets[0]?.name ?? ''
  const width = contentWidth(def)
  const base = { id, x: mm1(at.x), y: mm1(at.y) }
  switch (kind) {
    case 'text':
      return { ...base, type: 'text', w: 60, h: 7, value: '' }
    case 'image':
      return { ...base, type: 'image', w: 30, h: 15, asset: '', fit: 'contain' }
    case 'line':
      return { ...base, type: 'line', w: 60, h: 0, style: { border: { width: 0.3, color: '#1f2933' } } }
    case 'rect':
      return { ...base, type: 'rect', w: 40, h: 20, style: { border: { width: 0.3, color: '#d9dde5' }, radius: 1.5 } }
    case 'table': {
      const t: DTable = { ...base, type: 'table', x: 0, w: width, h: 10, dataset: ds, columns: [], groups: [],
        detail: true, repeat_header: true, zebra: false, grand_total: false }
      t.h = tableHeight(def, t)
      return t
    }
    case 'matrix': {
      const t: DTable = { ...base, type: 'table', x: 0, w: width, h: 10, dataset: ds,
        columns: [{ header: '', value: '' }], groups: [{ by: '', header: false, footer: false }], detail: false, repeat_header: true,
        matrix: { columns_by: '', value: '', total: false } }
      t.h = tableHeight(def, t)
      return t
    }
    case 'chart':
      return { ...base, type: 'chart', w: Math.min(120, width), h: 60, dataset: ds, kind: 'column', category: '',
        series: [{ value: '' }], options: {} }
    case 'kpi':
      return { ...base, type: 'kpi', w: 58, h: 24, dataset: ds, label: '', value: '' }
    case 'comment':
      return { ...base, type: 'comment', w: Math.min(120, width), h: 30, instruction: '', reads: [] }
  }
}

/** An item taken away: no comment reads it any more. */
export function dropRead(def: DDefinition, id: string) {
  for (const it of def.sections.body.items) {
    if (it.type === 'comment' && it.reads?.includes(id)) it.reads = it.reads.filter((name) => name !== id)
  }
}
/** An item renamed: the comments that read it follow. */
export function renameRead(def: DDefinition, from: string, to: string) {
  for (const it of def.sections.body.items) {
    if (it.type === 'comment' && it.reads?.includes(from)) it.reads = it.reads.map((name) => (name === from ? to : name))
  }
}

/** A copy of an item with a new id (duplicate, paste). */
export function copyItem(def: DDefinition, it: DItem, dx = 5, dy = 5): DItem {
  const copy = JSON.parse(JSON.stringify(it)) as DItem
  copy.id = freeId(def, it.type === 'table' && (it as DTable).matrix ? 'matrix' : it.type)
  copy.x = mm1(it.x + dx)
  copy.y = mm1(it.y + dy)
  return copy
}

// ── before a save ────────────────────────────────────────────────────────────
const EXPRESSION_KEYS = new Set(['visible', 'filter', 'total', 'label', 'category', 'split_by', 'sort_by', 'compare', 'format', 'title'])

function prune(v: any, key = ''): any {
  if (Array.isArray(v)) return v.map((x) => prune(x))
  if (v && typeof v === 'object') {
    const out: Record<string, any> = {}
    for (const [k, x] of Object.entries(v)) {
      if (x === undefined || x === null) continue
      // an optional expression or text left empty is none at all (an empty expression is a mistake)
      if (x === '' && (EXPRESSION_KEYS.has(k) || ['color', 'background', 'header', 'dataset'].includes(k))) continue
      const p = prune(x, k)
      if (k === 'style' && p && typeof p === 'object' && !Object.keys(p).length) continue
      out[k] = p
    }
    return out
  }
  if (typeof v === 'number' && ['x', 'y', 'w', 'h', 'width', 'height', 'padding', 'radius'].includes(key)) return mm1(v)
  return v
}

/** The definition as it is saved: lengths in tenths of mm, no empty optional values. The
 *  parameters' and datasets' own shapes are kept (their dialogs build them clean). */
export function forSave(def: DDefinition): DDefinition {
  const copy = JSON.parse(JSON.stringify(def)) as DDefinition
  copy.page.margins = copy.page.margins.map(mm1) as DDefinition['page']['margins']
  copy.sections.page_header.height = mm1(copy.sections.page_header.height)
  copy.sections.page_footer.height = mm1(copy.sections.page_footer.height)
  for (const b of ['page_header', 'body', 'page_footer'] as BandName[]) {
    copy.sections[b].items = copy.sections[b].items.map((it) => {
      const clean = prune(it) as DItem
      if (clean.type === 'chart' && !clean.options) clean.options = {}
      if (clean.type === 'table' && clean.matrix === undefined) delete clean.matrix
      // a matrix's first column is its rows' labels: the engine prints the innermost group
      // there, the gateway wants a value all the same
      if (clean.type === 'table' && clean.matrix && clean.columns[0] && !clean.columns[0].value?.trim()) {
        clean.columns[0].value = clean.groups?.[clean.groups.length - 1]?.by || '""'
      }
      return clean
    })
  }
  return copy
}

// a 1×1 PNG: what an image becomes in a definition sent to be checked
const CHECK_IMAGE = 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII='

/** The definition as the live check reads it: as it would be saved, its images (up to half
 *  a megabyte each, and checked at the save) replaced by a pixel, so a pause in the typing
 *  does not send them every time. */
export function forCheck(def: DDefinition): DDefinition {
  const copy = forSave(def)
  for (const b of ['page_header', 'body', 'page_footer'] as BandName[]) {
    for (const it of copy.sections[b].items) if (it.type === 'image' && it.asset) it.asset = CHECK_IMAGE
  }
  return copy
}

// ── the problems of a refused save ───────────────────────────────────────────
/** A mistake mapped to where the designer shows it: an item (its id) and the property
 *  inside it (`columns[0].value`), a dataset, a parameter, or the report itself. */
export interface DesignProblem {
  message: string
  item: string | null
  dataset: string | null
  parameter: string | null
  /** the property, relative to the item, dataset or parameter: `columns[0].value`, `source.sql` */
  path: string
  /** inside an expression: the first character (0-based) and how many */
  pos: number | null
  length: number
  /** what the property held when the server judged it: once it changes, the problem goes */
  seen?: string
  /** what a tile says it is, when the server gave it one (`not_additive`) */
  code?: string
}

function datasetName(def: DDefinition, key: string): string | null {
  if (/^\d+$/.test(key)) return def.datasets[Number(key)]?.name ?? null
  return key
}
function parameterName(def: DDefinition, key: string): string | null {
  if (/^\d+$/.test(key)) return def.parameters[Number(key)]?.name ?? null
  return key
}

function one(def: DDefinition, raw: any): DesignProblem {
  const message = String(raw?.message ?? '')
  let item: string | null = typeof raw?.item === 'string' ? raw.item : null
  let where = String(raw?.where ?? raw?.field ?? '')
  let dataset: string | null = null
  let parameter: string | null = null
  // the gateway's paths start at the definition's root: sections.<band>.items[i].<rest>
  const inItem = /^sections\.(page_header|body|page_footer)\.items(?:\[(\d+)\])?\.?(.*)$/.exec(where)
  if (inItem) {
    const [, band, index, rest] = inItem
    if (!item && index != null) item = def.sections[band as BandName].items[Number(index)]?.id ?? null
    where = index != null ? rest : ''
  }
  const inDataset = /^datasets\[([^\]]+)\]\.?(.*)$/.exec(where)
  if (inDataset) {
    dataset = datasetName(def, inDataset[1])
    where = inDataset[2]
  }
  const inParameter = /^parameters\[([^\]]+)\]\.?(.*)$/.exec(where)
  if (inParameter) {
    parameter = parameterName(def, inParameter[1])
    where = inParameter[2]
  }
  // the engine names a matrix's one level `columns_by[0]`, the gateway `columns_by`
  where = where.replace(/^matrix\.columns_by\[0\]$/, 'matrix.columns_by')
  return {
    message, item, dataset, parameter, path: where,
    pos: typeof raw?.pos === 'number' ? raw.pos : null,
    length: typeof raw?.length === 'number' ? raw.length : 0,
    ...(typeof raw?.code === 'string' && raw.code ? { code: raw.code } : {}),
  }
}

/** The problems of a 422 or of the live check: the list (`problems` of the check and of a
 *  refused preview, `errors` of a refused save), or the gateway's one problem. */
export function problemsOf(def: DDefinition, detail: unknown): DesignProblem[] {
  if (!detail || typeof detail !== 'object') {
    return typeof detail === 'string' && detail
      ? [{ message: detail, item: null, dataset: null, parameter: null, path: '', pos: null, length: 0 }]
      : []
  }
  const d = detail as Record<string, any>
  // the check's answer with no problems is an empty list; a refusal always has its message
  const list = Array.isArray(d.problems) && (d.problems.length || !('message' in d)) ? d.problems
    : Array.isArray(d.errors) && d.errors.length ? d.errors : [d]
  return list.filter((x: any) => x && typeof x === 'object').map((x: any) => one(def, x))
}

/** A problem the engine wrote as text (a render refused: «the report's definition: item
 *  «k1», value: there is no field [x] (at character 5)»), mapped as problemsOf does; null
 *  when the text names no item. */
export function problemFromText(text: string): DesignProblem | null {
  const m = /item «([^»]+)», ([^:]+): (.*?)(?: \(at character (\d+)\))?$/s.exec(text)
  if (!m) return null
  return { message: m[3], item: m[1], dataset: null, parameter: null, path: m[2].trim(),
           pos: m[4] ? Number(m[4]) - 1 : null, length: 0 }
}

/** The value at a property path of an item, a dataset or a parameter (`columns[0].value`). */
export function valueAt(root: unknown, path: string): unknown {
  let cur: any = root
  for (const part of path.match(/[^.[\]]+/g) ?? []) {
    if (cur == null) return undefined
    cur = cur[/^\d+$/.test(part) ? Number(part) : part]
  }
  return cur
}

/** Where a problem points, in the definition being edited. */
export function problemRoot(def: DDefinition, p: DesignProblem): unknown {
  if (p.item) {
    for (const b of ['page_header', 'body', 'page_footer'] as BandName[]) {
      const hit = def.sections[b].items.find((i) => i.id === p.item)
      if (hit) return hit
    }
    return undefined
  }
  if (p.dataset) return def.datasets.find((d) => d.name === p.dataset)
  if (p.parameter) return def.parameters.find((x) => x.name === p.parameter)
  return def
}

/** The problems with what their property held, to forget them when it changes. */
export function withSeen(def: DDefinition, list: DesignProblem[]): DesignProblem[] {
  return list.map((p) => ({ ...p, seen: JSON.stringify(valueAt(problemRoot(def, p), p.path) ?? null) }))
}

/** The problems still standing: their item is there and their property unchanged (an
 *  undo, a paste, a rename by hand). */
export function stillStanding(def: DDefinition, list: DesignProblem[]): DesignProblem[] {
  return list.filter((p) => {
    const root = problemRoot(def, p)
    if (root === undefined) return false
    return p.seen === undefined || !p.path || JSON.stringify(valueAt(root, p.path) ?? null) === p.seen
  })
}

/** The problems of a refused save that the server's latest check still finds: what was fixed
 *  without touching their property (the table's dataset put back) goes from the count. */
export function stillReported(saved: DesignProblem[], live: DesignProblem[]): DesignProblem[] {
  const key = (p: DesignProblem) => JSON.stringify([p.item, p.dataset, p.parameter, p.path])
  const found = new Set(live.map(key))
  return saved.filter((p) => found.has(key(p)))
}

/** A problem of the live check, shown at its field: only while the field holds what the
 *  server judged (a change hides it at once, before the next answer), and not on an empty
 *  field, which is being written (the save says what is missing). */
export function liveShown(def: DDefinition, p: DesignProblem): boolean {
  const root = problemRoot(def, p)
  if (root === undefined || !p.path) return false
  const now = valueAt(root, p.path)
  if (now == null || (typeof now === 'string' && !now.trim())) return false
  return p.seen === undefined || JSON.stringify(now) === p.seen
}

/** A path written by the editor (`columns.0.value`) as the problems write it (`columns[0].value`). */
export function samePath(a: string, b: string): boolean {
  const norm = (p: string) => p.replace(/\.(\d+)(?=\.|$)/g, '[$1]').replace(/^\./, '')
  return norm(a) === norm(b)
}

// ── fields ───────────────────────────────────────────────────────────────────
export type FieldKind = 'text' | 'number' | 'date' | 'boolean' | 'other'

/** A field's kind from its type (the engine's field_type, in short). */
export function fieldKind(type: string | undefined): FieldKind {
  const d = (type ?? '').toLowerCase()
  if (/^(int|uint|float|double|decimal|number|numeric|real|bigint)/.test(d)) return 'number'
  if (/^(str|text|utf8|varchar|char|categorical|enum)/.test(d)) return 'text'
  if (/^(date|datetime|timestamp)/.test(d)) return 'date'
  if (d.startsWith('bool')) return 'boolean'
  return 'other'
}

/** An expression's field, written as the language writes it: `]` doubled. */
export function fieldRef(name: string): string {
  return `[${name.replaceAll(']', ']]')}]`
}

/** The default expressions for a column made from a dropped field. */
export function columnFor(field: DField): DColumn {
  const kind = fieldKind(field.type)
  // a whole number may be a code or a period (202401): right-aligned, but no format until the
  // person asks for one; an amount gets it. No field gets a total: a price or a discount does
  // not add up, and whether one does is for the person to say (the column's Total)
  const amount = kind === 'number' && !/^(int|uint|bigint|integer)/i.test(field.type)
  return {
    header: field.name,
    value: fieldRef(field.name),
    ...(kind === 'number' ? { align: 'right' as Align } : {}),
    // a column of a model is written as the model says (its measure's format); any other as above
    ...(field.model?.format ? { format: field.model.format } : amount ? { format: '#,##0.00' } : {}),
  }
}

// ── a parameter and the filters that name it ─────────────────────────────────
/** The parameter a filter's value names ({region}); a placeholder ({today}) is a value. */
export function filterParam(value: unknown): string | null {
  const m = typeof value === 'string' ? /^\s*\{([A-Za-z_][A-Za-z0-9_]*)\}\s*$/.exec(value) : null
  return m && !PLACEHOLDERS.has(m[1]) ? m[1] : null
}

/** The field an expression is when it is that and nothing else: `[area]` → area. */
export function plainField(expr: string): string | null {
  const m = /^\s*=?\s*\[((?:[^\]]|\]\])+)\]\s*$/.exec(expr ?? '')
  return m ? m[1].replaceAll(']]', ']') : null
}

/** The operator a filter on a parameter takes: `in` for a list, not `in` for one value. */
export function opForParam(multi: boolean, op: string): string {
  return multi ? 'in' : op === 'in' ? '=' : op
}

function editDistance(a: string, b: string): number {
  let row = Array.from({ length: b.length + 1 }, (_, i) => i)
  for (let i = 1; i <= a.length; i++) {
    const next = [i]
    for (let j = 1; j <= b.length; j++) next[j] = Math.min(row[j] + 1, next[j - 1] + 1, row[j - 1] + (a[i - 1] === b[j - 1] ? 0 : 1))
    row = next
  }
  return row[b.length]
}

/** The name meant, when one is close enough to have been meant. */
export function nearestName(name: string, names: string[]): string | null {
  const wanted = name.toLowerCase()
  let best: string | null = null
  let nearest = Math.max(2, Math.floor(wanted.length / 3)) + 1
  for (const n of names) {
    const d = editDistance(wanted, n.toLowerCase())
    if (d < nearest) { best = n; nearest = d }
  }
  return best
}

/** What is written in a filter's field, when it means a parameter: `{region}`,
 *  `PARAM("region")` as in an expression. `exists` false: no parameter has that name. */
export function paramWritten(text: string, names: string[]): { name: string; exists: boolean; near: string | null } | null {
  const m = /^\s*=?\s*PARAM\s*\(\s*(?:"([^"]*)"|'([^']*)')\s*\)\s*$/i.exec(text ?? '')
  const name = m ? m[1] ?? m[2] : filterParam(text)
  if (name == null) return null
  return names.includes(name) ? { name, exists: true, near: null } : { name, exists: false, near: nearestName(name, names) }
}

const filterable = (def: DDefinition, dataset: string | null | undefined) => {
  const src = def.datasets.find((d) => d.name === dataset)?.source
  return src && (src.kind === 'datasource' || src.kind === 'view') ? src : null
}

/** Whether the dataset has a filter on the parameter. */
export function filteredBy(def: DDefinition, dataset: string | null | undefined, param: string): boolean {
  return !!filterable(def, dataset)?.filters?.some((f) => filterParam(f.value) === param)
}

/** The filter that a parameter's list asks of its own dataset, on (`column` = {param}, one
 *  only) or off. `was`: the dataset and field the list had, whose filter does not stay
 *  behind on another field. */
export function setChoiceFilter(def: DDefinition, c: {
  param: string; multi: boolean; dataset: string | null; column: string | null; on: boolean
  was?: { dataset: string | null; column: string | null } | null
}) {
  const cites = (f: DFilter) => filterParam(f.value) === c.param
  const before = c.was && (c.was.dataset !== c.dataset || c.was.column !== c.column) ? filterable(def, c.was.dataset) : null
  if (before?.filters) before.filters = before.filters.filter((f) => !(cites(f) && f.column === c.was!.column))
  const src = filterable(def, c.dataset)
  if (!src) return
  if (!c.on) {
    if (src.filters?.some(cites)) src.filters = src.filters.filter((f) => !cites(f))
    return
  }
  if (!c.column || src.filters?.some(cites)) return
  src.filters = [...(src.filters ?? []), { column: c.column, op: c.multi ? 'in' : '=', value: `{${c.param}}` }]
}

/** A parameter now of one value or of several: the filters that name it follow. */
export function alignFilterOps(def: DDefinition, param: string, multi: boolean) {
  for (const d of def.datasets) {
    const src = d.source
    if (src.kind !== 'datasource' && src.kind !== 'view' && src.kind !== 'semantic_model') continue
    for (const f of src.filters ?? []) if (filterParam(f.value) === param) f.op = opForParam(multi, f.op)
  }
}

/** The datasets that name a parameter, by how a removal touches them: `filters` lose the
 *  filter, a `sql` must be changed by hand. */
export function usesOfParam(def: DDefinition, param: string): { filters: string[]; sql: string[] } {
  const braces = new RegExp(`(?<!\\{)\\{${param}\\}(?!\\})`)
  const out = { filters: [] as string[], sql: [] as string[] }
  for (const d of def.datasets) {
    if (d.source.kind === 'sql' && braces.test(d.source.sql)) out.sql.push(d.name)
    if (filteredBy(def, d.name, param) || modelFilteredBy(d, param)) out.filters.push(d.name)
  }
  return out
}

/** Takes the filters on a parameter away from every dataset. */
export function dropParamFilters(def: DDefinition, param: string) {
  for (const d of def.datasets) {
    const src = d.source
    if ((src.kind === 'datasource' || src.kind === 'view') && src.filters) src.filters = src.filters.filter((f) => filterParam(f.value) !== param)
    if (src.kind === 'semantic_model' && src.filters) src.filters = src.filters.filter((f) => filterParam(f.value) !== param)
  }
}

// ── a parameter that filters the datasets of a model ─────────────────────────
// (docs/specs/semantic-model-consumers.md, «Filters, parameters and clicks»): there is no hidden global filter, what a
// dataset reads is in its own source, so the same entry of `filters` is written into each dataset of the model that the
// author ticks, and the choice's own list is read without it.

/** Whether the dataset asks a model and has a filter on the parameter. */
export function modelFilteredBy(d: DDataset, param: string): boolean {
  return d.source.kind === 'semantic_model' && !!d.source.filters?.some((f) => filterParam(f.value) === param)
}

/** The attributes a dataset of a model has: the ones its source asks and the ones its fields say are attributes. */
export function modelAttributes(d: DDataset): string[] {
  if (d.source.kind !== 'semantic_model') return []
  const fields = (d.fields ?? []) as (DField & { model?: { role?: string } })[]
  return [...new Set([...(d.source.attributes ?? []), ...fields.filter((f) => f.model?.role === 'attribute').map((f) => f.name)])]
}

/** The datasets of the same model as `dataset` that have the attribute (that dataset first): what a choice may filter. */
export function modelTargets(def: DDefinition, dataset: string | null | undefined, attribute: string): string[] {
  const from = def.datasets.find((d) => d.name === dataset)?.source
  if (!from || from.kind !== 'semantic_model') return []
  return def.datasets.filter((d) => d.source.kind === 'semantic_model' && d.source.model_id === from.model_id && modelAttributes(d).includes(attribute))
    .map((d) => d.name).sort((a, b) => Number(b === dataset) - Number(a === dataset))
}

/** The datasets of the model that the parameter filters now, by that attribute. */
export function modelFilteredNow(def: DDefinition, dataset: string | null | undefined, attribute: string, param: string): string[] {
  return modelTargets(def, dataset, attribute).filter((n) => {
    const src = def.datasets.find((d) => d.name === n)?.source
    return src?.kind === 'semantic_model' && !!src.filters?.some((f) => f.attribute === attribute && filterParam(f.value) === param)
  })
}

/** The same filter on the parameter, `attribute = {param}` (`in` for a list), in each dataset of the model that is ticked, and
 *  off the other datasets of that model (and off the attribute the list had before: `was`). Nothing else of a source moves. */
export function setModelFilters(def: DDefinition, c: {
  param: string; multi: boolean; dataset: string | null; attribute: string | null; ticked: string[]
  was?: { dataset: string | null; attribute: string | null } | null
}) {
  const cites = (f: DModelFilter, attribute: string | null) => filterParam(f.value) === c.param && f.attribute === attribute
  const before = c.was && (c.was.dataset !== c.dataset || c.was.attribute !== c.attribute) ? c.was : null
  if (before?.attribute) {
    for (const name of modelTargets(def, before.dataset, before.attribute)) {
      const src = def.datasets.find((d) => d.name === name)?.source
      if (src?.kind === 'semantic_model' && src.filters) src.filters = src.filters.filter((f) => !cites(f, before.attribute))
    }
  }
  if (!c.attribute) return
  for (const name of modelTargets(def, c.dataset, c.attribute)) {
    const src = def.datasets.find((d) => d.name === name)?.source
    if (!src || src.kind !== 'semantic_model') continue
    const has = (src.filters ?? []).some((f) => cites(f, c.attribute))
    if (!c.ticked.includes(name)) {
      if (has) src.filters = (src.filters ?? []).filter((f) => !cites(f, c.attribute))
    } else if (!has) {
      src.filters = [...(src.filters ?? []), { attribute: c.attribute, op: c.multi ? 'in' : '=', value: `{${c.param}}` }]
    }
  }
}

/** The line that filters a SQL by a parameter, for who writes it in by hand: a list needs
 *  at least one value in SQL; an optional one lets every row through with none. */
export function sqlFilterLine(column: string, param: string, multi: boolean, required: boolean): string {
  const braced = `{${param}}`
  if (multi) return `WHERE ${column} IN ${braced}`
  return required ? `WHERE ${column} = ${braced}` : `WHERE ${braced} IS NULL OR ${column} = ${braced}`
}

/** The type a parameter takes from the field its list reads. */
export function typeOfField(fieldType: string | null | undefined): ParamType {
  if (fieldType === 'integer' || fieldType === 'float') return 'number'
  return fieldType === 'date' || fieldType === 'boolean' ? fieldType : 'text'
}
