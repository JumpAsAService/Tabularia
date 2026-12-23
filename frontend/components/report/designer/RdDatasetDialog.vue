<script setup lang="ts">
// A dataset of the report, added or changed: SQL on the catalog or on a connection (the
// editor of the SQL scripts, with the catalog's completion), a datasource or a saved view
// with filters applied before, or a saved SQL script; its calculated fields; its fields as
// the data has them («Refresh fields», read from the definition being edited), with its
// rows counted (a SELECT * on a big table shows here, before a preview reads it). A
// parameter goes in the SQL as {name}, without quotes: the server writes it as a literal;
// in a filter it is chosen from the report's list, and written `{name}` in the definition.
import { computed, defineAsyncComponent, inject, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Boxes, Database, FileCode, LoaderCircle, Plus, RefreshCw, Table2, TriangleAlert, Trash2, View } from 'lucide-vue-next'
import Modal from '~/components/ui/Modal.vue'
import Select from '~/components/ui/Select.vue'
import RdExprInput from '~/components/report/designer/RdExprInput.vue'
import RdFieldIcon from '~/components/report/designer/RdFieldIcon.vue'
import RdRowCount from '~/components/report/designer/RdRowCount.vue'
import RdSeg from '~/components/report/designer/RdSeg.vue'
import SemanticQuestionPicker from '~/components/semantic/SemanticQuestionPicker.vue'
import SmFields from '~/components/semantic/SmFields.vue'
import { ON_A_BOARD, useDesign, useDesignWords } from '~/composables/reportDesignStore'
import { useReportDesign, type FieldsRead } from '~/composables/useReportDesign'
import { DB_TYPES, useConnections, type ConnectionInfo } from '~/composables/useConnections'
import { useDatasources, type DatasourceInfo } from '~/composables/useDatasources'
import { useSavedViews, type SavedView } from '~/composables/useSavedViews'
import { useSemanticModels, type SemanticModel } from '~/composables/useSemanticModels'
import { useSemanticPreview } from '~/composables/useSemanticPreview'
import { attributeKind, columnTypeIn, emptyQuestion, placeField, placeHierarchy, type PanelQuestion, type SmModel } from '~/composables/semanticDesign'
import { isModelSource, questionOfSource, sourceOfQuestion } from '~/composables/semanticDatasets'
import {
  QUERYABLE_DB_TYPES, catalogDialect, sqlIdent, sqlName, sqlTableRef, useSqlScripts, type SqlCatalogItem, type SqlScript, type SqlTable,
} from '~/composables/useSqlScripts'
import { usePreferredEngine } from '~/composables/useEngine'
import { useFolderPaths } from '~/composables/useFolderPaths'
import { errMessage } from '~/composables/useApi'
import { renameEverywhere } from '~/composables/reportExpressions'
import { countFor, rowCountOf, sourceKey, type CountedRows } from '~/composables/reportRowCount'
import {
  FILTER_OPS, NAME_RE, fieldKind, filterParam, opForParam, paramWritten, samePath, valueAt, type DCalculated, type DDataset, type DField, type DFilter, type DSource,
} from '~/composables/reportDesignModel'

const SqlEditor = defineAsyncComponent(() => import('~/components/sql/SqlEditor.vue'))

const props = defineProps<{
  open: boolean
  name: string | null
  reportId: number | null
  /** how the fields are read, when what is edited is not a report */
  readFields?: (dataset: string, definition: any, opts?: { count?: boolean; slot?: string }) => Promise<FieldsRead>
}>()
const emit = defineEmits<{ (e: 'close'): void; (e: 'applied', name: string): void }>()
const store = useDesign()
const { t } = useI18n()
const { confirmAction } = useConfirm()
const designApi = useReportDesign()
const word = useDesignWords()
const onBoard = inject(ON_A_BOARD, false)
const folderPaths = useFolderPaths()
const { engineCatalog, loadCatalog, defaultEngine } = usePreferredEngine()

type Kind = DSource['kind']
interface Draft {
  name: string
  kind: Kind
  sql: string
  connection_id: number | null
  engine: string | null
  datasource_id: number | null
  view_id: number | null
  script_id: number | null
  /** a dataset from a model: which one, and the question of its wells */
  model_id: number | null
  question: PanelQuestion
  filters: DFilter[]
  calculated: DCalculated[]
  fields: DField[]
}
const draft = ref<Draft | null>(null)
/** the operators changed on their own, said beside the filter */
const opNotes = ref(new Map<DFilter, string>())
let opened = ''
/** An Esc or a click beside the dialog: what was written here is not lost without asking. */
async function closing() {
  if (JSON.stringify(draft.value) === opened || await confirmAction(t('reportDesigner.discardDraft'), 'discard')) emit('close')
}
const original = ref<string | null>(null)
/** the source the draft's fields were read from: another source, and they are read again */
const fieldsFor = ref('')
/** the rows counted with the fields, kept with the source counted (reportRowCount.ts) */
const counted = ref<CountedRows | null>(null)

function fromDataset(d: DDataset | null): Draft {
  const s = d?.source
  return {
    name: d?.name ?? freeName(),
    // who makes a dashboard from a blank page may write no SQL: what the folders hold comes first there
    kind: s?.kind ?? (onBoard ? 'datasource' : 'sql'),
    sql: s?.kind === 'sql' ? s.sql : '',
    connection_id: s?.kind === 'sql' ? s.connection_id : null,
    engine: s?.kind === 'sql' ? s.engine : null,
    datasource_id: s?.kind === 'datasource' ? s.datasource_id : null,
    view_id: s?.kind === 'view' ? s.view_id : null,
    script_id: s?.kind === 'sql_script' ? s.script_id : null,
    model_id: isModelSource(s) ? s.model_id : null,
    question: isModelSource(s) ? questionOfSource(s) : emptyQuestion(),
    filters: (JSON.parse(JSON.stringify((s && 'filters' in s && s.filters) || [])) as DFilter[]).map(meant),
    calculated: JSON.parse(JSON.stringify(d?.calculated ?? [])),
    fields: JSON.parse(JSON.stringify(d?.fields ?? [])),
  }
}
/** A filter saved with a parameter written as an expression, which the server takes for
 *  the text it is: what it meant. */
function meant(f: DFilter): DFilter {
  const written = typeof f.value === 'string' ? paramWritten(f.value, store.doc.value.parameters.map((p) => p.name)) : null
  return written?.exists ? { ...f, value: `{${written.name}}` } : f
}
function freeName(): string {
  const taken = new Set(store.doc.value.datasets.map((d) => d.name))
  if (!taken.has('data')) return 'data'
  for (let i = 2; ; i++) if (!taken.has(`data${i}`)) return `data${i}`
}

watch(() => props.open, (o) => {
  if (!o) return
  const d = props.name ? store.doc.value.datasets.find((x) => x.name === props.name) ?? null : null
  draft.value = fromDataset(d)
  opened = JSON.stringify(draft.value)
  original.value = d?.name ?? null
  fieldsFor.value = d ? JSON.stringify(d.source) : ''
  counted.value = d ? store.rowCounts.value[d.name] ?? null : null
  refreshError.value = ''
  preview.value = null
  previewError.value = ''
  costAsked.value = false
  costConfirmed.value = false
  opNotes.value = new Map()
  loadLists()
}, { immediate: true })

// ── the lists to choose from, read once ──
const connections = ref<ConnectionInfo[]>([])
const catalog = ref<SqlCatalogItem[]>([])
const datasources = ref<DatasourceInfo[]>([])
const views = ref<SavedView[]>([])
const scripts = ref<SqlScript[]>([])
const models = ref<SemanticModel[]>([])
const listsRead = ref(false)
let loaded = false
async function loadLists() {
  if (loaded) return
  loaded = true
  folderPaths.load()
  loadCatalog()
  const sql = useSqlScripts()
  const [c, cat, ds, vw, sc] = await Promise.allSettled([
    useConnections().list(), sql.catalog(), useDatasources().list(), useSavedViews().list(), sql.list(),
  ])
  if (c.status === 'fulfilled') connections.value = c.value.filter((x) => QUERYABLE_DB_TYPES.includes(x.db_type))
  if (cat.status === 'fulfilled') catalog.value = cat.value
  if (ds.status === 'fulfilled') datasources.value = ds.value
  if (vw.status === 'fulfilled') views.value = vw.value
  if (sc.status === 'fulfilled') scripts.value = sc.value
  listsRead.value = cat.status === 'fulfilled' && ds.status === 'fulfilled' && c.status === 'fulfilled'
}

/** nothing of the catalog to read, for a person nobody gave a folder yet: said, not an empty list */
const nothingToRead = computed(() => listsRead.value && !catalog.value.length && !datasources.value.length && !connections.value.length)
// a preview: «Semantic model» is a choice only where the installation has the models on (a dataset that already asks one keeps its kind)
const semanticPreview = useSemanticPreview()
const kinds = computed(() => [
  { value: 'sql', label: t('reportDesigner.dataset.kindSql'), icon: FileCode },
  { value: 'datasource', label: t('reportDesigner.dataset.kindDatasource'), icon: Database },
  { value: 'view', label: t('reportDesigner.dataset.kindView'), icon: View },
  { value: 'sql_script', label: t('reportDesigner.dataset.kindScript'), icon: Table2 },
  ...(semanticPreview.on.value || draft.value?.kind === 'semantic_model'
    ? [{ value: 'semantic_model', label: t('reportDesigner.dataset.kindModel'), icon: Boxes }] : []),
])
const dbLabel = (dbType: string) => DB_TYPES.find((d) => d.value === dbType)?.label ?? dbType
const sourceOptions = computed(() => [
  { value: null, label: t('sqlScript.sourceCatalog'), hint: t('sqlScript.sourceCatalogHint') },
  ...connections.value.map((c) => ({ value: c.id, label: c.name, hint: dbLabel(c.db_type), connType: c.db_type })),
])
const usable = computed(() => engineCatalog.value.filter((e) => e.available && !e.disabled_by_admin))
const engineOptions = computed(() => [
  { value: null, label: t('sqlScript.engineDefault', { engine: usable.value.find((e) => e.id === defaultEngine(usable.value))?.label ?? '' }) },
  ...usable.value.map((e) => ({ value: e.id, label: e.label })),
])
const datasourceOptions = computed(() => datasources.value.map((d) => ({ value: d.id, label: d.name, hint: folderPaths.pathOf(d.project_id) ?? '' })))
const viewOptions = computed(() => views.value.map((v) => ({ value: v.id, label: v.name, hint: v.datasource_name ?? '' })))
// the models this person may read, published at least once: a dataset always asks the published version
const modelOptions = computed(() => models.value.filter((m) => m.published_version != null)
  .map((m) => ({ value: m.id, label: m.name, hint: folderPaths.pathOf(m.project_id) ?? '' })))
const scriptOptions = computed(() => scripts.value.map((s) => ({ value: s.id, label: s.name, hint: folderPaths.pathOf(s.project_id) ?? '' })))

// the models are asked for when the kind «Semantic model» is chosen, and not before: a dialog of datasets of any other kind never reads them
let modelsAsked = false
const modelsLoaded = ref(false)
watch(() => draft.value?.kind, async (k) => {
  if (k !== 'semantic_model' || modelsAsked) return
  modelsAsked = true
  folderPaths.load()
  try { models.value = await useSemanticModels().list() } catch (e) { modelError.value = errMessage(e) } finally { modelsLoaded.value = true }
}, { immediate: true })

// ── a dataset from a model: the published version's names, for the wells ──
const modelApi = useSemanticModels()
const modelLoaded = ref<{ id: number; model: SmModel; engine: string | null } | null>(null)
const modelError = ref('')
const modelLoading = ref(false)
let modelToken = 0
watch(() => (draft.value?.kind === 'semantic_model' ? draft.value.model_id : null), async (id) => {
  const token = ++modelToken
  modelError.value = ''
  if (id == null) { modelLoaded.value = null; return }
  if (modelLoaded.value?.id === id) return
  modelLoaded.value = null
  modelLoading.value = true
  try {
    const listed = models.value.find((m) => m.id === id) ?? (await modelApi.get(id))
    if (listed.published_version == null) throw new Error(t('reportDesigner.dataset.modelNotPublished'))
    const version = await modelApi.version(id, listed.published_version)
    if (token !== modelToken) return
    modelLoaded.value = { id, model: version.model, engine: (version.model as SmModel).engine ?? null }
  } catch (e) {
    if (token === modelToken) modelError.value = errMessage(e)
  } finally {
    if (token === modelToken) modelLoading.value = false
  }
}, { immediate: true })
const columnTypes = computed(() => (modelLoaded.value ? columnTypeIn(modelLoaded.value.model, datasources.value as any) : () => undefined))
const kindOfAttribute = (a: string) => (modelLoaded.value ? attributeKind(modelLoaded.value.model, a, columnTypes.value) : 'unknown')
const placeInQuestion = (area: 'rows' | 'values' | 'columns', name: string) => {
  if (draft.value) draft.value.question = placeField(draft.value.question, area, name)
}
const placeLevels = (name: string) => {
  if (draft.value && modelLoaded.value) draft.value.question = placeHierarchy(draft.value.question, modelLoaded.value.model, name)
}
/** A parameter the question's filters name that the definition does not have (a placeholder is a value, not a parameter). */
const modelFilterProblem = computed(() => {
  const d = draft.value
  if (!d || d.kind !== 'semantic_model') return ''
  for (const f of d.question.filters) {
    for (const text of [f.text, f.to ?? '']) {
      const written = paramWritten(text.trim(), paramNames.value)
      if (written && !written.exists) {
        return written.near ? t('reportDesigner.dataset.noParamNear', { name: written.name, near: written.near }) : t('reportDesigner.dataset.noParam', { name: written.name })
      }
    }
  }
  return ''
})
// a model asked on an engine that is somewhere else costs what it reads: said before the first question is asked
const REMOTE_ENGINES = ['clickhouse', 'bigquery']
// the engine the question goes to: the one the gateway says (the model's own, or the installation's default when the model names none)
const resolvedEngine = ref<{ id: number; engine: string } | null>(null)
const engineName = computed(() => (resolvedEngine.value && resolvedEngine.value.id === draft.value?.model_id ? resolvedEngine.value.engine : modelLoaded.value?.engine ?? ''))
const remoteEngine = computed(() => REMOTE_ENGINES.includes(engineFamily(engineName.value)))
const costAsked = ref(false)
const costConfirmed = ref(false)
const preview = ref<{ rows: Record<string, unknown>[]; notice: string } | null>(null)
const previewError = ref('')

// ── the SQL's completion: the catalog, or the connection's tables ──
const connection = computed(() => connections.value.find((c) => c.id === draft.value?.connection_id) ?? null)
const dbTables = ref<string[]>([])
watch(() => connection.value?.id ?? null, async (id) => {
  dbTables.value = []
  if (id == null) return
  try { dbTables.value = (await useConnections().tables(id)).tables } catch { dbTables.value = [] }
})
const editorTables = computed<SqlTable[]>(() => {
  const d = draft.value
  if (!d) return []
  if (d.connection_id == null) {
    const dialect = catalogDialect(d.engine ?? defaultEngine(usable.value))
    return catalog.value.filter((x) => x.has_data).map((x) => ({
      name: x.name, insert: sqlName(x, catalog.value, dialect), detail: x.path,
      columns: x.columns.map((c) => ({ name: c.name, insert: sqlIdent(c.name, dialect), type: c.type })),
    }))
  }
  const type = connection.value?.db_type
  if (!type) return []
  return dbTables.value.map((table) => ({ name: table.split('.').pop() ?? table, insert: sqlTableRef(table, type), detail: connection.value?.name ?? '', columns: [] }))
})
const editorRef = ref<{ insert: (s: string) => void } | null>(null)
const sqlText = computed({
  get: () => draft.value?.sql ?? '',
  set: (v: string) => { if (draft.value) draft.value.sql = v },
})

// ── filters of a datasource or a view ──
const filterColumns = computed(() => {
  const d = draft.value
  if (!d) return []
  const dsId = d.kind === 'view' ? views.value.find((v) => v.id === d.view_id)?.datasource_id : d.datasource_id
  const ds = datasources.value.find((x) => x.id === dsId)
  return (ds?.columns ?? []).map((c) => ({ value: c.name, label: c.name, hint: c.dtype }))
})
const opOptions = FILTER_OPS.map((o) => ({ value: o, label: o }))
function filterText(f: DFilter): string {
  return Array.isArray(f.value) ? f.value.join(', ') : f.value == null ? '' : String(f.value)
}
const paramNames = computed(() => store.doc.value.parameters.map((p) => p.name))
/** Where a filter's value comes from: a value written here, or a parameter by its true name. */
const valueFromOptions = computed(() => [
  { value: null, label: t('reportDesigner.dataset.valueWritten') },
  ...store.doc.value.parameters.map((p) => ({ value: p.name, label: p.label || p.name, hint: p.name })),
])
/** the parameter of the report a filter reads, if it reads one that exists */
function chosenParam(f: DFilter): string | null {
  const name = filterParam(f.value)
  return name && paramNames.value.includes(name) ? name : null
}
function useParam(f: DFilter, name: string) {
  f.value = `{${name}}`
  const multi = !!store.doc.value.parameters.find((p) => p.name === name)?.multi
  const op = opForParam(multi, f.op)
  if (op !== f.op) {
    f.op = op
    opNotes.value.set(f, t(multi ? 'reportDesigner.dataset.opSetIn' : 'reportDesigner.dataset.opSetEq', { name }))
  } else {
    opNotes.value.delete(f)
  }
}
function chooseValueFrom(f: DFilter, name: string | null) {
  if (name) { useParam(f, name); return }
  opNotes.value.delete(f)
  f.value = f.op === 'in' ? [] : ''
}
function chooseOp(f: DFilter, op: string) {
  f.op = op
  opNotes.value.delete(f)
}
function setFilterValue(f: DFilter, text: string) {
  const v = text.trim()
  const written = paramWritten(v, paramNames.value)
  if (written?.exists) { useParam(f, written.name); return }
  if (written) { f.value = v; return } // kept as it is, and said (filterError)
  const numeric = fieldKind(filterColumns.value.find((c) => c.value === f.column)?.hint) === 'number'
  const one = (s: string) => (numeric && /^-?\d+(\.\d+)?$/.test(s) ? Number(s) : s)
  if (filterParam(v) || /^\{.*\}$/.test(v)) f.value = v
  else if (f.op === 'in') f.value = v.split(',').map((s) => s.trim()).filter(Boolean).map(one)
  else f.value = one(v)
}
/** What is wrong with a filter, in the words of what to do: said at its place, before a save does. */
function filterError(f: DFilter): string {
  if (typeof f.value !== 'string') return ''
  const written = paramWritten(f.value, paramNames.value)
  if (written && !written.exists) {
    return written.near
      ? t('reportDesigner.dataset.noParamNear', { name: written.name, near: written.near })
      : t('reportDesigner.dataset.noParam', { name: written.name })
  }
  const name = chosenParam(f)
  if (!name) return ''
  const multi = !!store.doc.value.parameters.find((p) => p.name === name)?.multi
  if (multi && f.op !== 'in') return t('reportDesigner.dataset.paramNeedsIn', { name })
  return !multi && f.op === 'in' ? t('reportDesigner.dataset.paramNeedsOne', { name }) : ''
}

// ── checks ──
const nameError = computed(() => {
  const d = draft.value
  if (!d) return ''
  if (!NAME_RE.test(d.name)) return t('reportDesigner.dataset.nameRule')
  if (d.name !== original.value && store.doc.value.datasets.some((x) => x.name === d.name)) return t('reportDesigner.dataset.nameTaken', { name: d.name })
  return ''
})
const sourceError = computed(() => {
  const d = draft.value
  if (!d) return ''
  if (d.kind === 'sql' && !d.sql.trim()) return t('reportDesigner.dataset.needSql')
  if (d.kind === 'datasource' && d.datasource_id == null) return t('reportDesigner.dataset.needDatasource')
  if (d.kind === 'view' && d.view_id == null) return t('reportDesigner.dataset.needView')
  if (d.kind === 'sql_script' && d.script_id == null) return t('reportDesigner.dataset.needScript')
  if (d.kind === 'semantic_model') {
    if (d.model_id == null) return t('reportDesigner.dataset.needModel')
    if (modelError.value) return modelError.value
    if (!modelLoaded.value) return t('reportDesigner.dataset.modelLoading')
    if (!d.question.rows.length && !d.question.values.length) return t('reportDesigner.dataset.needQuestion')
    return modelFilterProblem.value
  }
  return (d.kind === 'datasource' || d.kind === 'view') && d.filters.some((f) => f.column && filterError(f)) ? t('reportDesigner.dataset.fixFilter') : ''
})
const serverProblems = computed(() => (original.value ? store.problems.value.filter((p) => p.dataset === original.value) : []))

function built(): DDataset | null {
  const d = draft.value
  if (!d) return null
  let source: DSource
  if (d.kind === 'sql') source = { kind: 'sql', sql: d.sql, connection_id: d.connection_id, engine: d.connection_id == null ? d.engine : null }
  else if (d.kind === 'datasource') source = { kind: 'datasource', datasource_id: d.datasource_id!, filters: d.filters.filter((f) => f.column) }
  else if (d.kind === 'view') source = { kind: 'view', view_id: d.view_id!, filters: d.filters.filter((f) => f.column) }
  else if (d.kind === 'semantic_model') source = sourceOfQuestion(d.model_id!, d.question, modelLoaded.value?.model ?? {}, columnTypes.value)
  else source = { kind: 'sql_script', script_id: d.script_id! }
  return {
    name: d.name, source, fields: d.fields,
    calculated: d.calculated.filter((c) => c.name.trim()).map((c) => ({ name: c.name.trim(), expr: c.expr })),
  }
}

// ── fields, read from the definition as it would be with this dataset ──
const refreshing = ref(false)
const refreshError = ref('')
async function refreshFields() {
  const ds = built()
  if (!ds || props.reportId == null || nameError.value || sourceError.value) return
  const isModel = draft.value?.kind === 'semantic_model'
  costAsked.value = false
  refreshing.value = true
  refreshError.value = ''
  try {
    const def = JSON.parse(JSON.stringify(store.doc.value))
    const at = def.datasets.findIndex((x: DDataset) => x.name === (original.value ?? ds.name))
    if (at >= 0) def.datasets[at] = ds
    else def.datasets.push(ds)
    const read = (opts: { count?: boolean; slot?: string }) => (props.readFields ? props.readFields(ds.name, def, opts) : designApi.fields(props.reportId!, ds.name, def, opts))
    if (isModel && !costConfirmed.value) {
      // which engine the question goes to is the gateway's to say (a model that names none goes to the installation's): asked
      // for the columns only, nothing read, and the cost said before the question is asked on one that charges for what it reads
      const probe = await read({ count: false })
      resolvedEngine.value = { id: draft.value!.model_id!, engine: probe.engine ?? '' }
      if (draft.value) draft.value.fields = probe.fields
      if (remoteEngine.value) { costAsked.value = true; return }
    }
    const got = await read(isModel ? { slot: 'dialog' } : {})
    if (draft.value) draft.value.fields = got.fields
    fieldsFor.value = JSON.stringify(ds.source)
    preview.value = got.preview ? { rows: got.preview, notice: got.notice ?? '' } : null
    previewError.value = got.preview_error ?? ''
    const count = rowCountOf(got)
    counted.value = count ? { ...count, source: sourceKey(ds.source) } : null
  } catch (e) {
    refreshError.value = errMessage(e)
  } finally {
    refreshing.value = false
  }
}

function apply() {
  const ds = built()
  if (!ds || nameError.value || sourceError.value) return
  if (JSON.stringify(ds.source) !== fieldsFor.value) ds.fields = []
  const doc = store.doc.value
  const old = original.value
  const at = old ? doc.datasets.findIndex((x) => x.name === old) : -1
  if (at >= 0) doc.datasets.splice(at, 1, ds)
  else doc.datasets.push(ds)
  if (old && old !== ds.name) {
    // what read the dataset by its old name reads it by the new one, the aggregates that
    // name it (SUM([amount], "old")) included
    for (const b of ['page_header', 'body', 'page_footer'] as const) {
      for (const it of doc.sections[b].items) if ('dataset' in it && it.dataset === old) it.dataset = ds.name
    }
    for (const p of doc.parameters) if (p.choices && 'dataset' in p.choices && p.choices.dataset === old) p.choices.dataset = ds.name
    renameEverywhere(doc, { dataset: [old, ds.name] })
  }
  store.problems.value = store.problems.value.filter((p) => p.dataset !== old)
  // the count goes with the dataset while its source is the one counted
  const { [old ?? ds.name]: _, [ds.name]: __, ...others } = store.rowCounts.value
  store.rowCounts.value = countFor(counted.value, ds.source) ? { ...others, [ds.name]: counted.value! } : others
  emit('applied', ds.name)
  emit('close')
}

function confirmCost() {
  costConfirmed.value = true
  refreshFields()
}
/** the preview, while the draft's question is the one it answered */
const previewShown = computed(() => (preview.value && fieldsFor.value === JSON.stringify(built()?.source) ? preview.value : null))
const previewColumns = computed(() => (draft.value?.fields ?? []).map((f) => f.name))
const cell = (v: unknown) => (v == null ? '' : typeof v === 'number' ? new Intl.NumberFormat(undefined, { maximumFractionDigits: 6 }).format(v) : String(v))

const params = computed(() => store.doc.value.parameters)
const braced = (name: string) => `{${name}}`
const calcProblem = (i: number) => serverProblems.value.find((p) => samePath(p.path, `calculated[${i}]`)) ?? null
/** the live check's verdict on a calculated field, while the draft still holds what it judged */
function calcLive(i: number) {
  const d = draft.value
  if (!d || !original.value) return null
  return store.liveProblems.value.find((p) => p.dataset === original.value && /^calculated\[\d+\]/.test(p.path)
    && samePath(p.path.replace(/\.expr$/, ''), `calculated[${i}]`)
    && p.seen === JSON.stringify(valueAt({ calculated: d.calculated }, p.path) ?? null)) ?? null
}
const fieldsForCalc = computed(() => (draft.value?.fields.length ? draft.value.fields : null))
/** the rows counted, while the draft's source is still the one counted */
const rowCount = computed(() => countFor(counted.value, built()?.source))
</script>

<template>
  <Modal :open="open" :title="name ? $t('reportDesigner.dataset.editTitle', { name }) : $t('reportDesigner.dataset.newTitle')" :width="draft?.kind === 'semantic_model' ? 960 : 780" @close="closing">
    <div v-if="draft" class="rdd">
      <div v-for="(p, i) in serverProblems" :key="i" class="rdd-alert" role="alert">{{ p.path ? `${p.path}: ` : '' }}{{ p.message }}</div>
      <div class="rp-row">
        <label class="rp-f rdd-name">
          <span>{{ $t('reportDesigner.dataset.name') }}</span>
          <input v-model="draft.name" type="text" maxlength="64" spellcheck="false" class="rdd-mono" :aria-invalid="!!nameError" />
        </label>
        <div class="rp-f">
          <span>{{ $t('reportDesigner.dataset.kind') }}</span>
          <RdSeg v-model="draft.kind" :options="kinds" :label="$t('reportDesigner.dataset.kind')" />
        </div>
      </div>
      <p v-if="nameError && draft.name" class="rp-err">{{ nameError }}</p>
      <p v-if="nothingToRead" class="rp-help" role="status">{{ $t('reportDesigner.dataset.nothingToRead') }}</p>

      <!-- SQL -->
      <template v-if="draft.kind === 'sql'">
        <div class="rp-row">
          <label class="rp-f">
            <span>{{ $t('reportDesigner.dataset.runsOn') }}</span>
            <Select :model-value="draft.connection_id" :options="sourceOptions" :aria-label="$t('reportDesigner.dataset.runsOn')" @update:model-value="draft.connection_id = $event" />
          </label>
          <label v-if="draft.connection_id == null" class="rp-f">
            <span>{{ $t('reportDesigner.dataset.engine') }}</span>
            <Select :model-value="draft.engine" :options="engineOptions" :aria-label="$t('reportDesigner.dataset.engine')" @update:model-value="draft.engine = $event" />
          </label>
        </div>
        <div class="rdd-editor" data-own-escape>
          <SqlEditor ref="editorRef" v-model="sqlText" :tables="editorTables" />
        </div>
        <p class="rp-help rdd-agg">
          {{ $t(word('reportDesigner.dataset.aggregateHelp')) }} <code>{{ $t('reportDesigner.dataset.aggregateExample') }}</code> {{ $t('reportDesigner.dataset.aggregateWhy') }}
        </p>
        <div class="rdd-params">
          <p class="rp-help">{{ $t('reportDesigner.dataset.paramsHelp') }}</p>
          <div v-if="params.length" class="rdd-chips">
            <button v-for="p in params" :key="p.name" type="button" class="mini rdd-chip" :title="$t('reportDesigner.dataset.insertParam')" @click="editorRef?.insert(braced(p.name))">
              {{ braced(p.name) }}
            </button>
          </div>
        </div>
      </template>

      <!-- a datasource or a saved view -->
      <template v-else-if="draft.kind === 'datasource' || draft.kind === 'view'">
        <label class="rp-f">
          <span>{{ draft.kind === 'view' ? $t('reportDesigner.dataset.view') : $t('reportDesigner.dataset.datasource') }}</span>
          <Select v-if="draft.kind === 'view'" :model-value="draft.view_id" :options="viewOptions" searchable :placeholder="$t('reportDesigner.dataset.choose')" :aria-label="$t('reportDesigner.dataset.view')" @update:model-value="draft.view_id = $event" />
          <Select v-else :model-value="draft.datasource_id" :options="datasourceOptions" searchable :placeholder="$t('reportDesigner.dataset.choose')" :aria-label="$t('reportDesigner.dataset.datasource')" @update:model-value="draft.datasource_id = $event" />
        </label>
        <div class="rp-list">
          <div class="rp-lhead">
            <span>{{ $t('reportDesigner.dataset.filters') }}</span>
            <button type="button" class="mini" @click="draft.filters.push({ column: '', op: '=', value: '' })"><Plus :size="12" /> {{ $t('reportDesigner.dataset.addFilter') }}</button>
          </div>
          <p class="rp-help">{{ $t(word('reportDesigner.dataset.filtersHelp')) }}</p>
          <template v-for="(f, i) in draft.filters" :key="i">
            <div class="rdd-filter" :class="{ whole: !params.length || !!chosenParam(f) }">
              <Select :model-value="f.column || null" :options="filterColumns" searchable :placeholder="$t('reportDesigner.dataset.column')" :aria-label="$t('reportDesigner.dataset.column')" @update:model-value="f.column = $event" />
              <Select class="rdd-op" :model-value="f.op" :options="opOptions" :aria-label="$t('reportDesigner.dataset.operator')" @update:model-value="chooseOp(f, $event)" />
              <Select v-if="params.length" :model-value="chosenParam(f)" :options="valueFromOptions" :aria-label="$t('reportDesigner.dataset.valueFrom')" @update:model-value="chooseValueFrom(f, $event)" />
              <input v-if="!chosenParam(f)" type="text" class="rdd-mono" :value="filterText(f)" :placeholder="f.op === 'in' ? 'a, b, c' : $t('reportDesigner.dataset.valuePlaceholder')" :aria-label="$t('reportDesigner.dataset.value')" :aria-invalid="!!filterError(f)" @change="setFilterValue(f, ($event.target as HTMLInputElement).value)" />
              <button type="button" class="rp-icon danger" :aria-label="$t('reportDesigner.props.remove')" :title="$t('reportDesigner.props.remove')" @click="draft.filters.splice(i, 1)"><Trash2 :size="13" /></button>
            </div>
            <p v-if="filterError(f)" class="rp-err rdd-fnote" role="alert">{{ filterError(f) }}</p>
            <p v-else-if="opNotes.get(f)" class="rp-help rdd-fnote" role="status">{{ opNotes.get(f) }}</p>
          </template>
        </div>
      </template>

      <!-- a question to a semantic model: its wells, as the model's page has them -->
      <template v-else-if="draft.kind === 'semantic_model'">
        <label class="rp-f">
          <span>{{ $t('reportDesigner.dataset.model') }}</span>
          <Select :model-value="draft.model_id" :options="modelOptions" searchable :placeholder="$t('reportDesigner.dataset.choose')" :aria-label="$t('reportDesigner.dataset.model')"
                  @update:model-value="draft.model_id = $event; draft.question = emptyQuestion()" />
        </label>
        <p v-if="modelOptions.length === 0 && modelsLoaded && !modelError" class="rp-help" role="status">{{ $t('reportDesigner.dataset.noModels') }}</p>
        <p v-if="modelError" class="rp-err" role="alert">{{ modelError }}</p>
        <p v-else-if="modelLoading" class="rp-help" role="status"><LoaderCircle :size="12" class="spin" /> {{ $t('reportDesigner.dataset.modelLoading') }}</p>
        <div v-if="modelLoaded" class="rdd-model">
          <aside class="rdd-mfields" :aria-label="$t('semanticDesigner.fieldsBand')"><SmFields :model="modelLoaded.model" @place="placeInQuestion" @place-hierarchy="placeLevels" /></aside>
          <SemanticQuestionPicker v-model:question="draft.question" :model="modelLoaded.model" :kind-of="kindOfAttribute" :columns="false" />
        </div>
        <p class="rp-help">{{ $t('reportDesigner.dataset.modelHelp') }}</p>
        <p v-if="draft.question.columns.length" class="rp-help">{{ $t('reportDesigner.dataset.modelNoColumns') }}</p>
      </template>

      <!-- a saved SQL script -->
      <template v-else>
        <label class="rp-f">
          <span>{{ $t('reportDesigner.dataset.script') }}</span>
          <Select :model-value="draft.script_id" :options="scriptOptions" searchable :placeholder="$t('reportDesigner.dataset.choose')" :aria-label="$t('reportDesigner.dataset.script')" @update:model-value="draft.script_id = $event" />
        </label>
        <p class="rp-help">{{ $t(word('reportDesigner.dataset.scriptHelp')) }}</p>
      </template>
      <p v-if="sourceError" class="rp-help rdd-need">{{ sourceError }}</p>

      <!-- calculated fields -->
      <div class="rp-list">
        <div class="rp-lhead">
          <span>{{ $t('reportDesigner.dataset.calculated') }}</span>
          <button type="button" class="mini" @click="draft.calculated.push({ name: '', expr: '' })"><Plus :size="12" /> {{ $t('reportDesigner.dataset.addCalculated') }}</button>
        </div>
        <div v-for="(c, i) in draft.calculated" :key="i" class="rdd-calc">
          <input v-model="c.name" type="text" class="rdd-mono rdd-cname" maxlength="256" :placeholder="$t('reportDesigner.dataset.calcName')" :aria-label="$t('reportDesigner.dataset.calcName')" />
          <RdExprInput v-model="c.expr" :fields="fieldsForCalc" :params="store.params.value" :scopes="store.scopesOf(null)" :label="$t('reportDesigner.dataset.calcExpr')" placeholder="[revenue] - [cost]"
                       :problem="calcProblem(i)" :live="calcLive(i)" />
          <button type="button" class="rp-icon danger" :aria-label="$t('reportDesigner.props.remove')" :title="$t('reportDesigner.props.remove')" @click="draft.calculated.splice(i, 1)"><Trash2 :size="13" /></button>
        </div>
      </div>

      <!-- the fields as the data has them -->
      <div class="rp-list">
        <div class="rp-lhead">
          <span>{{ $t('reportDesigner.dataset.fields', { n: draft.fields.length }) }}</span>
          <button type="button" class="mini" :disabled="refreshing || reportId == null || !!nameError || !!sourceError" @click="refreshFields">
            <LoaderCircle v-if="refreshing" :size="12" class="spin" /><RefreshCw v-else :size="12" /> {{ draft.kind === 'semantic_model' ? $t('reportDesigner.dataset.previewModel') : $t('reportDesigner.data.refreshFields') }}
          </button>
        </div>
        <p v-if="costAsked" class="rdd-cost" role="alert" data-model-cost>
          <TriangleAlert :size="13" aria-hidden="true" /> <span>{{ $t('reportDesigner.dataset.modelCost', { engine: engineName }) }}</span>
          <button type="button" class="mini" data-model-cost-go @click="confirmCost">{{ $t('reportDesigner.dataset.modelCostGo') }}</button>
        </p>
        <p v-if="refreshError" class="rp-err" role="alert">{{ refreshError }}</p>
        <RdRowCount v-else :count="rowCount" />
        <p v-if="previewError" class="rp-err" role="alert" data-model-preview-error>{{ previewError }}</p>
        <p v-else-if="previewShown?.notice === 'no_rows_visible'" class="rp-help" role="status">{{ $t('semanticDesigner.noRowsVisible') }}</p>
        <div v-else-if="previewShown && previewShown.rows.length" class="rdd-preview" tabindex="0" :aria-label="$t('reportDesigner.dataset.previewRows', { n: previewShown.rows.length })" data-model-preview>
          <table>
            <thead><tr><th v-for="c in previewColumns" :key="c" scope="col">{{ c }}</th></tr></thead>
            <tbody><tr v-for="(r, i) in previewShown.rows" :key="i"><td v-for="c in previewColumns" :key="c">{{ cell(r[c]) }}</td></tr></tbody>
          </table>
        </div>
        <p v-if="!refreshError && !draft.fields.length" class="rp-help">{{ $t('reportDesigner.dataset.fieldsHelp') }}</p>
        <ul v-else class="rdd-fields">
          <li v-for="f in draft.fields" :key="f.name">
            <RdFieldIcon :type="f.type" :size="12" /> <span class="rdd-mono">{{ f.name }}</span>
            <span v-if="f.model" class="rdd-role" :data-role="f.model.role">{{ $t(`reportDesigner.dataset.mf_${f.model.role}`) }}</span>
          </li>
        </ul>
      </div>
    </div>
    <template #footer>
      <span class="rdd-grow" />
      <button type="button" @click="emit('close')">{{ $t('reportDesigner.cancel') }}</button>
      <button type="button" class="primary" :disabled="!!nameError || !!sourceError" @click="apply">{{ name ? $t('reportDesigner.apply') : $t('reportDesigner.dataset.add') }}</button>
    </template>
  </Modal>
</template>

<style scoped src="~/assets/reportprops.css" />
<style scoped>
.rdd { display: flex; flex-direction: column; gap: 12px; }
.rdd-name { flex: 0 0 180px; }
.rdd-mono { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12.5px; }
.rdd-editor { height: 220px; min-height: 0; }
.rdd-params { display: flex; flex-direction: column; gap: 6px; }
.rdd-chips { display: flex; flex-wrap: wrap; gap: 6px; }
.rdd-chip { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 11.5px; color: var(--warning); }
.rdd-filter { display: grid; grid-template-columns: minmax(0, 1.1fr) 90px minmax(0, 1fr) minmax(0, 1fr) auto; gap: 6px; align-items: center; }
.rdd-filter.whole { grid-template-columns: minmax(0, 1.1fr) 90px minmax(0, 2fr) auto; }
.rdd-fnote { margin-top: -2px; }
.rdd-filter :deep(.sel-trigger) { padding: 5px 8px; }
.rdd-filter input { padding: 5px 8px; }
.rdd-calc { display: grid; grid-template-columns: 150px minmax(0, 1fr) auto; gap: 6px; align-items: start; }
.rdd-cname { padding: 5px 8px; }
.rdd-fields { list-style: none; margin: 0; padding: 0; display: flex; flex-wrap: wrap; gap: 4px 12px; font-size: 12px; max-height: 120px; overflow: auto; }
.rdd-fields li { display: inline-flex; align-items: center; gap: 4px; color: var(--muted); }
.rdd-fields li :deep(svg) { color: var(--accent-hi); }
.rdd-fields .rdd-mono { color: var(--text); font-size: 12px; }
.rdd-need { color: var(--warning); }
.rdd-agg code { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 11px; color: var(--text); overflow-wrap: anywhere; }
.rdd-alert {
  padding: 8px 10px; border-radius: var(--radius-control); font-size: 12px; line-height: 1.4; overflow-wrap: anywhere;
  color: var(--danger); background: color-mix(in srgb, var(--danger) 8%, transparent); border: 1px solid color-mix(in srgb, var(--danger) 40%, transparent);
}
.rdd-grow { flex: 1; }
.rdd-model { display: grid; grid-template-columns: 250px minmax(0, 1fr); gap: 12px; align-items: start; min-height: 0; }
.rdd-mfields { max-height: 420px; overflow: auto; border: 1px solid var(--border-soft); border-radius: var(--radius-control); background: var(--panel); }
.rdd-cost { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; margin: 0; padding: 6px 10px; border: 1px solid color-mix(in srgb, var(--warning) 50%, var(--border)); border-radius: var(--radius-control); color: var(--warning); font-size: 12px; line-height: 1.4; }
.rdd-cost span { flex: 1 1 200px; min-width: 0; }
.rdd-role { font-size: 10px; text-transform: uppercase; letter-spacing: 0.04em; padding: 0 5px; border: 1px solid var(--border); border-radius: var(--radius-control); background: var(--panel-2); color: var(--muted); }
.rdd-preview { max-height: 220px; overflow: auto; border: 1px solid var(--border-soft); border-radius: var(--radius-control); }
.rdd-preview:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
.rdd-preview table { border-collapse: collapse; width: 100%; font-size: 12px; }
.rdd-preview th, .rdd-preview td { padding: 3px 8px; text-align: left; white-space: nowrap; border-bottom: 1px solid var(--border-soft); }
.rdd-preview th { position: sticky; top: 0; background: var(--panel-2); font-weight: 600; color: var(--muted); }
@media (max-width: 860px) { .rdd-model { grid-template-columns: minmax(0, 1fr); } }
</style>
