<script setup lang="ts">
// Dialog creating a datasource from a database: connection + table or free SQL ("view").
// At confirmation the first ingest starts (parquet snapshot); the next refresh is done
// from the datasources' list.
// The dialog follows the chosen connection: a database (table or SQL), SharePoint
// (path + sheet), SFTP or S3 (folder + glob + reading options), an HTTP API (the
// call). The file sources share the «dynamic» part: placeholders in the names,
// variables, refresh mode — with a live preview of what the names give now.
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Database, X, Table2, Code2, LoaderCircle, FileSpreadsheet, FolderSearch, FileText, Eye, Link2, List } from 'lucide-vue-next'
import { errMessage } from '~/composables/useApi'
import { useConnections, type ConnectionInfo, type GsheetsBook, type GsheetsPreview, type GsheetsSpreadsheet } from '~/composables/useConnections'
import { cleanApiCall, emptyApiCall, type SharePointFormat, type ApiCallDraft, type ApiDatasourceDraft, type DbDatasourceDraft, type GsheetsDatasourceDraft, type S3DatasourceDraft, type SharePointDatasourceDraft, type SftpDatasourceDraft } from '~/composables/useDatasources'
import { cleanFileTemplates, emptyFileTemplates, usePlaceholderPreview, type FileTemplatesDraft, type FilesCheck, type PreviewRequest } from '~/composables/usePlaceholders'
import ApiCallForm from '~/components/ui/ApiCallForm.vue'
import DynamicSourceFields from '~/components/ui/DynamicSourceFields.vue'
import TemplatePreview from '~/components/ui/TemplatePreview.vue'
import MissingValues from '~/components/ui/MissingValues.vue'
import { useDialogA11y } from '~/composables/useDialogA11y'
import { useFolderPaths } from '~/composables/useFolderPaths'

const props = defineProps<{
  open: boolean
  connections: ConnectionInfo[] // the ones the user can use (CONNECT)
  error?: string
  busy?: boolean
}>()
const emit = defineEmits<{
  (e: 'confirm', draft: DbDatasourceDraft): void
  (e: 'confirm-sharepoint', draft: SharePointDatasourceDraft): void
  (e: 'confirm-sftp', draft: SftpDatasourceDraft): void
  (e: 'confirm-s3', draft: S3DatasourceDraft): void
  (e: 'confirm-api', draft: ApiDatasourceDraft): void
  (e: 'confirm-gsheets', draft: GsheetsDatasourceDraft): void
  (e: 'cancel'): void
}>()

const connApi = useConnections()
const { pathOf } = useFolderPaths() // connection names repeat across folders

// initial focus on the card, Tab confined, Esc working, focus given back
const card = ref<HTMLElement | null>(null)
useDialogA11y(card, () => props.open, () => emit('cancel'), { resizes: true })

const name = ref('')
const description = ref('')
const connectionId = ref<number | null>(null)
const sourceType = ref<'table' | 'sql'>('table')
const tableName = ref('')
const sql = ref('')
// ORDER BY keys, comma-separated text: before the ingest we do not know the columns
// (only the tables' names), so the user types them — it is THEIR table. Empty = no
// order. A wrong name gives the DB's clear error.
const sortKeysText = ref('')

// SharePoint connection: no table nor SQL — a PATH (globs too), the format (Excel, CSV or
// both by extension) and the SHEET of the workbooks. Several matching files become one
// table, and every row says which file it comes from. The file must be machine readable:
// header in the first row, one name per column. There are no options to get around it,
// on purpose.
const { t } = useI18n()
const selected = computed(() => props.connections.find((c) => c.id === connectionId.value) ?? null)
const isSp = computed(() => selected.value?.db_type === 'sharepoint')
const spPath = ref('')
const spSheet = ref('')
const spFormat = ref<SharePointFormat>('auto')
const spFiles = ref<FilesCheck['files'] | null>(null)
const spTotal = ref(0)
const spCheck = ref<FilesCheck | null>(null)
const spChecking = ref(false)
const spError = ref('')
let spSeq = 0 // only the LAST check writes: two Enters in a row do not overlap
async function checkFiles() {
  if (connectionId.value == null || !spPath.value.trim() || spChecking.value) return
  const seq = ++spSeq
  const path = spPath.value.trim()
  spChecking.value = true
  spError.value = ''
  spFiles.value = null
  try {
    const res = await connApi.sharepointFiles(connectionId.value, { path, format: spFormat.value, ...cleanFileTemplates(dyn.value) })
    if (seq !== spSeq || path !== spPath.value.trim()) return
    spFiles.value = res.files
    spTotal.value = res.total
    spCheck.value = res
  } catch (e) {
    if (seq === spSeq) spError.value = errMessage(e)
  } finally {
    if (seq === spSeq) spChecking.value = false
  }
}
// another format takes other files: checked again
watch([spPath, spFormat], () => { spFiles.value = null; spError.value = '' })

// the sheets of the first workbook a check found: a list to choose from (the name
// typed before stays among them); none while the files are not checked
function sheetOptions(check: FilesCheck | null, current: string, firstLabel?: string) {
  const book = check?.sheets
  if (!book?.sheets.length) return null
  const names = current && !book.sheets.includes(current) ? [current, ...book.sheets] : book.sheets
  return [
    // empty = the workbook's first sheet, hidden or not: which one it is, said
    ...(firstLabel ? [{ value: '', label: `${firstLabel} — ${book.sheets[0]}` }] : []),
    ...names.map((n) => ({ value: n, label: n, hint: book.hidden.includes(n) ? t('sheetPicker.hidden') : undefined })),
  ]
}
const spSheets = computed(() => (spFiles.value ? sheetOptions(spCheck.value, spSheet.value) : null))
// SharePoint needs a sheet: the first visible one, until another is chosen
watch(spCheck, (c) => {
  const book = c?.sheets
  if (book && !spSheet.value.trim()) spSheet.value = book.sheets.find((s) => !book.hidden.includes(s)) ?? book.sheets[0] ?? ''
})

// SFTP connection: a FOLDER and a glob of file names; every matching file is read
// at each refresh and stacked (`_file` says which). Files stay on the server.
// The same machine-readable contract as SharePoint, plus the reading options of
// the file sources (format, CSV separator, header, encoding; Excel sheet).
const isSftp = computed(() => selected.value?.db_type === 'sftp')
// S3 connection («S3 folder»): the same form as SFTP plus the bucket (empty = the
// connection's default, its `database`)
const isS3 = computed(() => selected.value?.db_type === 's3')
const isFolderSource = computed(() => isSftp.value || isS3.value)
const s3Bucket = ref('')
// HTTP API connection: the call is made at each refresh (ApiCallForm)
const isApi = computed(() => selected.value?.db_type === 'api')
const apiCall = ref<ApiCallDraft>(emptyApiCall())
// Google Sheets connection: a spreadsheet (chosen among those shared with the account,
// or pasted as a link), one of its tabs and an optional A1 range; the first rows can be
// previewed with the types the import will give them
const isGs = computed(() => selected.value?.db_type === 'gsheets')
const gsList = ref<GsheetsSpreadsheet[] | null>(null) // null = not loaded, or no Drive API
const gsListMore = ref(false)
const gsListError = ref('')
const gsListLoading = ref(false)
const gsPaste = ref(false) // the link field instead of the list
const gsChosen = ref('') // the id picked from the list
const gsLink = ref('')
const gsBook = ref<GsheetsBook | null>(null)
const gsSheetId = ref<number | null>(null)
const gsRange = ref('')
const gsLoading = ref(false)
const gsError = ref('')
const gsPreview = ref<GsheetsPreview | null>(null)
const gsPreviewing = ref(false)
const gsPreviewError = ref('')
let gsSeq = 0 // the last opening of a spreadsheet, or preview, writes
let gsListSeq = 0 // the last list asked for writes
const GS_RANGE = /^([A-Za-z]{1,3}\d{0,7}:[A-Za-z]{1,3}\d{0,7})?$/
const gsRangeOk = computed(() => GS_RANGE.test(gsRange.value.trim()))
const gsTabOptions = computed(() => (gsBook.value?.tabs ?? []).filter((tab) => tab.grid).map((tab) => ({
  value: tab.sheet_id,
  label: tab.title,
  hint: tab.hidden ? t('sheetPicker.hidden') : t('gsheets.tabSize', { rows: tab.rows, columns: tab.columns }),
})))
const gsSheetTitle = computed(() => gsBook.value?.tabs.find((tab) => tab.sheet_id === gsSheetId.value)?.title ?? '')
function gsReset() {
  gsSeq++
  gsListSeq++
  gsList.value = null
  gsListMore.value = false
  gsListError.value = ''
  gsListLoading.value = false
  gsPaste.value = false
  gsChosen.value = ''
  gsLink.value = ''
  gsBook.value = null
  gsSheetId.value = null
  gsRange.value = ''
  gsLoading.value = false
  gsError.value = ''
  gsPreview.value = null
  gsPreviewError.value = ''
}
async function gsLoadList(id: number) {
  const seq = ++gsListSeq
  gsListLoading.value = true
  try {
    const res = await connApi.gsheetsSpreadsheets(id)
    if (seq !== gsListSeq) return
    gsList.value = res.spreadsheets
    gsListMore.value = res.more
    if (!res.spreadsheets.length) gsPaste.value = true
  } catch (e) {
    // no Drive API (or no rights on it): the link still works
    if (seq === gsListSeq) { gsListError.value = errMessage(e); gsPaste.value = true }
  } finally {
    if (seq === gsListSeq) gsListLoading.value = false
  }
}
// the spreadsheet's tabs: from the list's choice, or from the link pasted
async function gsOpen(spreadsheet: string) {
  if (connectionId.value == null || !spreadsheet.trim()) return
  const seq = ++gsSeq
  gsLoading.value = true
  gsError.value = ''
  gsBook.value = null
  gsPreview.value = null
  try {
    const book = await connApi.gsheetsTabs(connectionId.value, spreadsheet.trim())
    if (seq !== gsSeq) return
    gsBook.value = book
    const grids = book.tabs.filter((tab) => tab.grid)
    gsSheetId.value = book.selected_sheet_id ?? (grids.find((tab) => !tab.hidden) ?? grids[0])?.sheet_id ?? null
  } catch (e) {
    if (seq === gsSeq) gsError.value = errMessage(e)
  } finally {
    if (seq === gsSeq) gsLoading.value = false
  }
}
watch(gsChosen, (id) => { if (id) gsOpen(id) })
watch(gsLink, () => { if (gsPaste.value) { gsBook.value = null; gsError.value = '' } })
watch([gsSheetId, gsRange], () => { gsPreview.value = null; gsPreviewError.value = '' })
async function gsShowPreview() {
  if (connectionId.value == null || !gsBook.value || gsSheetId.value == null || !gsRangeOk.value) return
  const seq = gsSeq
  gsPreviewing.value = true
  gsPreviewError.value = ''
  try {
    const res = await connApi.gsheetsPreview(connectionId.value, {
      spreadsheet_id: gsBook.value.id, sheet_id: gsSheetId.value, sheet: gsSheetTitle.value, range: gsRange.value.trim(),
    })
    if (seq === gsSeq) gsPreview.value = res
  } catch (e) {
    if (seq === gsSeq) gsPreviewError.value = errMessage(e)
  } finally {
    gsPreviewing.value = false
  }
}
const fmtModified = (iso: string) => (iso ? new Date(iso).toLocaleDateString() : '')
const gsCell = (v: unknown) => (v === null || v === undefined ? '' : String(v))

// not a database: no table, no SQL, no sort keys
const isFileSource = computed(() => isSp.value || isFolderSource.value || isApi.value || isGs.value)
// the moving part of the SharePoint, SFTP and S3 sources (DynamicSourceFields)
const dyn = ref<FileTemplatesDraft>(emptyFileTemplates())
const appendWithoutKeys = computed(() => dyn.value.mode === 'append' && !dyn.value.keys.length)
// what the path, or the folder and the glob, give now
const preview = usePlaceholderPreview((): PreviewRequest | null => {
  const common = {
    kind: 'input' as const,
    timezone: dyn.value.timezone,
    variables: dyn.value.variables,
    last_refresh_initial: dyn.value.last_refresh_initial,
  }
  if (isSp.value) return { ...common, templates: { path: spPath.value.trim() } }
  if (isFolderSource.value) return { ...common, templates: { folder: ftFolder.value.trim(), pattern: ftPattern.value.trim() } }
  return null
})
const ftFolder = ref('')
const ftPattern = ref('')
const ftFormat = ref<'auto' | 'csv' | 'parquet' | 'excel' | 'ndjson'>('auto')
const ftSeparator = ref(',')
const ftHeader = ref(true)
const ftEncoding = ref<'utf8' | 'utf8-lossy' | 'windows-1252'>('utf8')
const ftSheet = ref('')
const ftFiles = ref<FilesCheck['files'] | null>(null)
const ftTotal = ref(0)
const ftCheck = ref<FilesCheck | null>(null)
const ftChecking = ref(false)
const ftError = ref('')
let ftSeq = 0
async function checkFolderFiles() {
  if (connectionId.value == null || !ftPattern.value.trim() || ftChecking.value) return
  const seq = ++ftSeq
  const folder = ftFolder.value.trim()
  const pattern = ftPattern.value.trim()
  ftChecking.value = true
  ftError.value = ''
  ftFiles.value = null
  try {
    const templates = cleanFileTemplates(dyn.value)
    const res = isS3.value
      ? await connApi.s3Files(connectionId.value, { bucket: s3Bucket.value.trim(), folder, pattern, ...templates })
      : await connApi.sftpFiles(connectionId.value, { folder, pattern, ...templates })
    if (seq !== ftSeq || folder !== ftFolder.value.trim() || pattern !== ftPattern.value.trim()) return
    ftFiles.value = res.files
    ftTotal.value = res.total
    ftCheck.value = res
  } catch (e) {
    if (seq === ftSeq) ftError.value = errMessage(e)
  } finally {
    if (seq === ftSeq) ftChecking.value = false
  }
}
watch([ftFolder, ftPattern, s3Bucket], () => { ftFiles.value = null; ftError.value = '' })
// other variables or another zone: another list of files
watch(dyn, () => { ftFiles.value = null; ftError.value = ''; spFiles.value = null; spError.value = '' }, { deep: true })
const ftSheets = computed(() => (ftFiles.value ? sheetOptions(ftCheck.value, ftSheet.value, t('sheetPicker.firstSheet')) : null))

// the reading options, one block for SharePoint and the folder sources: the format
// (SharePoint: Excel, CSV, or both), the CSV options, the sheet of the workbooks. The
// CSV options (ftSeparator, ftEncoding, ftHeader) serve the one source shown
const fileFormat = computed<string>({
  get: () => (isSp.value ? spFormat.value : ftFormat.value),
  set: (v) => { if (isSp.value) spFormat.value = v as SharePointFormat; else ftFormat.value = v as typeof ftFormat.value },
})
const formatOptions = computed(() => isSp.value
  ? [
      { value: 'auto', label: t('sharepoint.formatAuto') },
      { value: 'excel', label: 'Excel' },
      { value: 'csv', label: 'CSV' },
    ]
  : [
      { value: 'auto', label: t('sftp.formatAuto') },
      { value: 'csv', label: 'CSV' },
      { value: 'parquet', label: 'Parquet' },
      { value: 'excel', label: 'Excel' },
      { value: 'ndjson', label: 'NDJSON' },
    ])
const showsCsvOptions = computed(() => fileFormat.value === 'auto' || fileFormat.value === 'csv')
const showsSheet = computed(() => fileFormat.value === 'auto' || fileFormat.value === 'excel')
const sheetModel = computed<string>({
  get: () => (isSp.value ? spSheet.value : ftSheet.value),
  set: (v) => { if (isSp.value) spSheet.value = v; else ftSheet.value = v },
})
const sheetList = computed(() => (isSp.value ? spSheets.value : ftSheets.value))
const sheetFile = computed(() => (isSp.value ? spCheck.value : ftCheck.value)?.sheets?.file)

// the chosen connection's tables (best effort: if it fails one types by hand)
const tables = ref<string[]>([])
const tablesLoading = ref(false)
const tablesError = ref('')

watch(
  () => props.open,
  (open) => {
    if (!open) return
    name.value = ''
    description.value = ''
    connectionId.value = props.connections.length === 1 ? props.connections[0].id : null
    sourceType.value = 'table'
    tableName.value = ''
    sql.value = ''
    sortKeysText.value = ''
    spPath.value = ''
    spSheet.value = ''
    spFormat.value = 'auto'
    spFiles.value = null
    spError.value = ''
    spChecking.value = false
    spSeq++
    ftFolder.value = ''
    ftPattern.value = ''
    s3Bucket.value = ''
    dyn.value = emptyFileTemplates()
    ftFormat.value = 'auto'
    ftSeparator.value = ','
    ftHeader.value = true
    ftEncoding.value = 'utf8'
    ftSheet.value = ''
    ftFiles.value = null
    ftError.value = ''
    ftChecking.value = false
    ftSeq++
    apiCall.value = emptyApiCall()
    gsReset()
    if (connectionId.value != null && isGs.value) gsLoadList(connectionId.value)
    tables.value = []
    tablesError.value = ''
    if (connectionId.value != null && !isFileSource.value) loadTables(connectionId.value)
  },
)

watch(connectionId, (id) => {
  tables.value = []
  tablesError.value = ''
  tableName.value = ''
  spFiles.value = null
  spError.value = ''
  ftFiles.value = null
  ftError.value = ''
  gsReset()
  if (props.open && id != null && isGs.value) gsLoadList(id)
  if (props.open && id != null && !isFileSource.value) loadTables(id)
})

async function loadTables(id: number) {
  tablesLoading.value = true
  try {
    tables.value = (await connApi.tables(id)).tables
  } catch (e) {
    tablesError.value = errMessage(e)
  } finally {
    tablesLoading.value = false
  }
}

const incomplete = () =>
  !name.value.trim() ||
  connectionId.value === null ||
  (isSp.value
    ? !spPath.value.trim() || (showsCsvOptions.value && ftSeparator.value.length !== 1) || appendWithoutKeys.value
    : isFolderSource.value
      ? !ftPattern.value.trim() || ftSeparator.value.length !== 1 || appendWithoutKeys.value
        || (isS3.value && !s3Bucket.value.trim() && !(selected.value?.database ?? '').trim())
      : isGs.value
        ? !gsBook.value || gsSheetId.value == null || !gsRangeOk.value
      : isApi.value
        ? apiCall.value.mode === 'append' && !apiCall.value.keys.length
        : sourceType.value === 'table' ? !tableName.value.trim() : !sql.value.trim())

function confirm() {
  if (incomplete()) return
  if (isSp.value) {
    emit('confirm-sharepoint', {
      name: name.value.trim(),
      description: description.value,
      connection_id: connectionId.value!,
      path: spPath.value.trim(),
      format: spFormat.value,
      sheet: spSheet.value.trim(),
      csv: { separator: ftSeparator.value, has_header: ftHeader.value, encoding: ftEncoding.value },
      ...cleanFileTemplates(dyn.value),
    })
    return
  }
  if (isGs.value) {
    emit('confirm-gsheets', {
      name: name.value.trim(),
      description: description.value,
      connection_id: connectionId.value!,
      spreadsheet_id: gsBook.value!.id,
      spreadsheet_name: gsBook.value!.title,
      sheet_id: gsSheetId.value,
      sheet: gsSheetTitle.value,
      range: gsRange.value.trim().toUpperCase(),
    })
    return
  }
  if (isApi.value) {
    emit('confirm-api', {
      ...cleanApiCall(apiCall.value),
      name: name.value.trim(),
      description: description.value,
      connection_id: connectionId.value!,
    })
    return
  }
  if (isFolderSource.value) {
    const files = {
      name: name.value.trim(),
      description: description.value,
      connection_id: connectionId.value!,
      folder: ftFolder.value.trim(),
      pattern: ftPattern.value.trim(),
      format: ftFormat.value,
      sheet: ftSheet.value.trim(),
      csv: { separator: ftSeparator.value, has_header: ftHeader.value, encoding: ftEncoding.value },
      ...cleanFileTemplates(dyn.value),
    }
    if (isS3.value) emit('confirm-s3', { ...files, bucket: s3Bucket.value.trim() })
    else emit('confirm-sftp', files)
    return
  }
  emit('confirm', {
    name: name.value.trim(),
    description: description.value,
    connection_id: connectionId.value!,
    source_type: sourceType.value,
    source_ref: sourceType.value === 'table' ? tableName.value.trim() : sql.value,
    sort_keys: sortKeysText.value.split(/[,;\s]+/).map((k) => k.trim()).filter(Boolean),
  })
}
</script>

<template>
  <Teleport to="body">
    <Transition name="dlg" appear :duration="{ enter: 210, leave: 120 }">
    <div v-if="open" class="dd-backdrop" @mousedown.self="emit('cancel')">
      <div
        ref="card"
        v-label-fields
        class="dd-card"
        :class="{ wide: isFileSource }"
        role="dialog"
        aria-modal="true"
        aria-labelledby="dd-title"
        tabindex="-1"
      >
        <div class="dd-head">
          <h3 id="dd-title"><Database :size="15" /> {{ $t('dbDatasourceDialog.title') }}</h3>
          <button class="dd-x" @click="emit('cancel')"><X :size="14" /></button>
        </div>

        <label>{{ $t('dbDatasourceDialog.nameLabel') }}</label>
        <input v-model="name" type="text" :placeholder="$t('dbDatasourceDialog.namePlaceholder')" />

        <label>{{ $t('dbDatasourceDialog.connectionLabel') }}</label>
        <Select
          v-model="connectionId"
          :options="connections.map((c) => ({ value: c.id, label: `${c.name} (${c.db_type})`, hint: pathOf(c.project_id), connType: c.db_type }))"
          :placeholder="$t('dbDatasourceDialog.connectionPlaceholder')"
        />
        <p v-if="!connections.length" class="muted dd-hint">
          {{ $t('dbDatasourceDialog.noConnectionHint') }}
        </p>

        <template v-if="isSp">
          <label>{{ $t('sharepoint.pathLabel') }} <span class="dd-soft">{{ $t('sharepoint.pathHint') }}</span></label>
          <div class="dd-row">
            <input v-model="spPath" type="text" spellcheck="false" class="dd-sp-path" aria-describedby="tp-sp-path" placeholder="Budget/2026/*.xlsx" @keydown.enter.prevent="checkFiles" />
            <button type="button" :disabled="spChecking || !spPath.trim()" @click="checkFiles">
              <LoaderCircle v-if="spChecking" :size="13" class="spin" /><FolderSearch v-else :size="13" /> {{ $t('sharepoint.checkFiles') }}
            </button>
          </div>
          <TemplatePreview id="tp-sp-path" :preview="preview" name="path" />
          <p v-if="spError" class="dd-err">{{ spError }}</p>
          <div v-else-if="spFiles" class="dd-files" role="status">
            <p v-if="!spTotal" class="muted">{{ $t('sharepoint.noFiles') }}</p>
            <template v-else>
              <p class="muted">{{ $t('sharepoint.filesFound', { n: spTotal }) }}</p>
              <ul>
                <li v-for="f in spFiles.slice(0, 8)" :key="f.path"><FileSpreadsheet :size="12" /> {{ f.path }}</li>
              </ul>
              <p v-if="spTotal > 8" class="muted">{{ $t('sharepoint.andMore', { n: spTotal - 8 }) }}</p>
            </template>
            <MissingValues v-if="spCheck?.missing?.length" :missing="spCheck.missing" :count="spCheck.missing_total" :expansions="spCheck.expansions" />
          </div>
        </template>

        <template v-if="isFolderSource">
          <template v-if="isS3">
            <label>{{ $t('s3Source.bucketLabel') }} <span class="dd-soft">{{ $t('s3Source.bucketHint') }}</span></label>
            <input
              v-model="s3Bucket"
              type="text"
              spellcheck="false"
              class="dd-mono dd-s3-bucket"
              :placeholder="selected?.database || $t('s3Source.bucketNone')"
            />
          </template>
          <label>{{ isS3 ? $t('s3Source.folderLabel') : $t('sftp.folderLabel') }}</label>
          <input
            v-model="ftFolder"
            type="text"
            spellcheck="false"
            class="dd-mono dd-folder"
            aria-describedby="tp-folder"
            :placeholder="isS3 ? $t('s3Source.folderPlaceholder') : $t('sftp.folderPlaceholder')"
          />
          <TemplatePreview id="tp-folder" :preview="preview" name="folder" />
          <label>{{ $t('sftp.patternLabel') }} <span class="dd-soft">{{ $t('sftp.patternHint') }}</span></label>
          <div class="dd-row">
            <input v-model="ftPattern" type="text" spellcheck="false" class="dd-pattern" aria-describedby="tp-pattern" placeholder="sales_*.csv" @keydown.enter.prevent="checkFolderFiles" />
            <button type="button" class="dd-check-files" :disabled="ftChecking || !ftPattern.trim()" @click="checkFolderFiles">
              <LoaderCircle v-if="ftChecking" :size="13" class="spin" /><FolderSearch v-else :size="13" /> {{ $t('sftp.checkFiles') }}
            </button>
          </div>
          <TemplatePreview id="tp-pattern" :preview="preview" name="pattern" />
          <p v-if="ftError" class="dd-err">{{ ftError }}</p>
          <div v-else-if="ftFiles" class="dd-files" role="status">
            <p v-if="!ftTotal" class="muted">{{ $t('sftp.noFiles') }}</p>
            <template v-else>
              <p class="muted">{{ $t('sftp.filesFound', { n: ftTotal }) }}</p>
              <ul>
                <li v-for="f in ftFiles.slice(0, 8)" :key="f.path"><FileText :size="12" /> {{ f.path }}</li>
              </ul>
              <p v-if="ftTotal > 8" class="muted">{{ $t('sftp.andMore', { n: ftTotal - 8 }) }}</p>
            </template>
            <MissingValues v-if="ftCheck?.missing?.length" :missing="ftCheck.missing" :count="ftCheck.missing_total" :expansions="ftCheck.expansions" />
          </div>
        </template>

        <!-- how the files are read: SharePoint and the folder sources alike -->
        <template v-if="isSp || isFolderSource">
          <label>{{ $t('sftp.formatLabel') }}</label>
          <Select v-model="fileFormat" :options="formatOptions" />
          <div v-if="showsCsvOptions" class="dd-csv">
            <div>
              <label>{{ $t('sftp.separatorLabel') }}</label>
              <input v-model="ftSeparator" type="text" maxlength="1" class="dd-mono dd-sep" />
            </div>
            <div>
              <label>{{ $t('sftp.encodingLabel') }}</label>
              <Select
                v-model="ftEncoding"
                :options="[
                  { value: 'utf8', label: 'UTF-8' },
                  { value: 'utf8-lossy', label: $t('sftp.encodingLossy') },
                  { value: 'windows-1252', label: 'Windows-1252 (Latin-1)' },
                ]"
              />
            </div>
            <label class="dd-check"><input v-model="ftHeader" type="checkbox" role="switch" /> {{ $t('sftp.headerLabel') }}</label>
          </div>
          <template v-if="showsSheet">
            <label>{{ $t('sftp.sheetLabel') }} <span v-if="sheetList" class="dd-soft">{{ $t('sheetPicker.fromFile', { file: sheetFile }) }}</span></label>
            <Select v-if="sheetList" v-model="sheetModel" :options="sheetList" />
            <input v-else v-model="sheetModel" type="text" :placeholder="isSp ? $t('sharepoint.sheetPlaceholder') : $t('sftp.sheetPlaceholder')" />
          </template>
          <p class="muted dd-hint">{{ isSp ? $t('sharepoint.machineReadable') : isS3 ? $t('s3Source.machineReadable') : $t('sftp.machineReadable') }}</p>
          <DynamicSourceFields v-model="dyn" :preview="preview" :keys-placeholder="isSp ? '_param_day, _file' : undefined" />
        </template>

        <template v-if="isGs">
          <label>{{ $t('gsheets.spreadsheetLabel') }}
            <span v-if="!gsPaste && gsList" class="dd-soft">{{ $t('gsheets.sharedWith', { email: selected?.host ?? '' }) }}</span>
          </label>
          <p v-if="gsListLoading" class="muted dd-hint"><LoaderCircle :size="12" class="spin" /> {{ $t('gsheets.loadingList') }}</p>
          <template v-else-if="!gsPaste && gsList?.length">
            <Select
              v-model="gsChosen"
              class="dd-gs-list"
              searchable
              :options="gsList.map((f) => ({ value: f.id, label: f.name, hint: [f.owner, fmtModified(f.modified_at)].filter(Boolean).join(' · ') }))"
              :placeholder="$t('gsheets.chooseSpreadsheet')"
            />
            <p v-if="gsListMore" class="muted dd-hint">{{ $t('gsheets.listMore', { n: gsList.length }) }}</p>
            <button type="button" class="dd-link" @click="gsPaste = true; gsChosen = ''; gsBook = null"><Link2 :size="12" /> {{ $t('gsheets.pasteInstead') }}</button>
          </template>
          <template v-else>
            <div class="dd-row">
              <input
                v-model="gsLink"
                type="text"
                spellcheck="false"
                class="dd-gs-link"
                :aria-label="$t('gsheets.linkLabel')"
                placeholder="https://docs.google.com/spreadsheets/d/…"
                @keydown.enter.prevent="gsOpen(gsLink)"
              />
              <button type="button" class="dd-gs-open" :disabled="gsLoading || !gsLink.trim()" @click="gsOpen(gsLink)">
                <LoaderCircle v-if="gsLoading" :size="13" class="spin" /><FileSpreadsheet v-else :size="13" /> {{ $t('gsheets.openTabs') }}
              </button>
            </div>
            <p v-if="gsListError" class="muted dd-hint dd-gs-nolist">{{ $t('gsheets.noList', { error: gsListError }) }}</p>
            <p v-else-if="gsList && !gsList.length" class="muted dd-hint">{{ $t('gsheets.noneShared', { email: selected?.host ?? '' }) }}</p>
            <button v-if="gsList?.length" type="button" class="dd-link" @click="gsPaste = false; gsLink = ''; gsBook = null"><List :size="12" /> {{ $t('gsheets.backToList') }}</button>
          </template>
          <p v-if="gsLoading && !gsPaste" class="muted dd-hint"><LoaderCircle :size="12" class="spin" /> {{ $t('gsheets.loadingTabs') }}</p>
          <p v-if="gsError" class="dd-err dd-gs-error" role="alert">{{ gsError }}</p>
          <template v-if="gsBook">
            <!-- a link says nothing of what it opened: the title, said; the list shows it already -->
            <p v-if="gsPaste" class="muted dd-hint dd-gs-title"><FileSpreadsheet :size="12" /> {{ gsBook.title }}</p>
            <div class="dd-gs-tab">
              <div>
                <label>{{ $t('gsheets.tabLabel') }}</label>
                <Select v-model="gsSheetId" :options="gsTabOptions" />
              </div>
              <div>
                <label>{{ $t('gsheets.rangeLabel') }} <span class="dd-soft">{{ $t('dbDatasourceDialog.optionalHint') }}</span></label>
                <input v-model="gsRange" type="text" spellcheck="false" class="dd-mono dd-gs-range" :aria-invalid="!gsRangeOk" placeholder="A1:F500" />
              </div>
            </div>
            <p v-if="!gsRangeOk" class="dd-err">{{ $t('gsheets.rangeInvalid') }}</p>
            <div class="dd-row dd-gs-preview-row">
              <button type="button" class="dd-gs-preview" :disabled="gsPreviewing || gsSheetId == null || !gsRangeOk" @click="gsShowPreview">
                <LoaderCircle v-if="gsPreviewing" :size="13" class="spin" /><Eye v-else :size="13" /> {{ $t('gsheets.preview') }}
              </button>
            </div>
            <p v-if="gsPreviewError" class="dd-err dd-gs-error" role="alert">{{ gsPreviewError }}</p>
            <div v-else-if="gsPreview" class="dd-gs-table" role="region" :aria-label="$t('gsheets.previewTitle')" tabindex="0">
              <table>
                <thead>
                  <tr><th v-for="c in gsPreview.columns" :key="c.name">{{ c.name }}<span class="dd-gs-type">{{ c.dtype }}</span></th></tr>
                </thead>
                <tbody>
                  <tr v-for="(r, i) in gsPreview.rows.slice(0, 8)" :key="i"><td v-for="(v, j) in r" :key="j" :class="{ nul: v === null }">{{ v === null ? 'null' : gsCell(v) }}</td></tr>
                </tbody>
              </table>
              <p v-if="!gsPreview.rows.length" class="muted">{{ $t('gsheets.previewEmpty') }}</p>
            </div>
          </template>
          <p class="muted dd-hint">{{ $t('gsheets.machineReadable') }}</p>
        </template>

        <ApiCallForm v-if="isApi" v-model="apiCall" :connection-id="connectionId" />

        <div v-if="!isFileSource" class="dd-mode">
          <button :class="{ on: sourceType === 'table' }" @click="sourceType = 'table'">
            <Table2 :size="13" /> {{ $t('dbDatasourceDialog.modeTable') }}
          </button>
          <button :class="{ on: sourceType === 'sql' }" @click="sourceType = 'sql'">
            <Code2 :size="13" /> {{ $t('dbDatasourceDialog.modeSql') }}
          </button>
        </div>

        <template v-if="!isFileSource && sourceType === 'table'">
          <label>{{ $t('dbDatasourceDialog.tableLabel') }}</label>
          <Select
            v-if="tables.length"
            v-model="tableName"
            :options="tables.map((t) => ({ value: t, label: t }))"
            :placeholder="$t('dbDatasourceDialog.tablePlaceholder')"
          />
          <input
            v-else
            v-model="tableName"
            type="text"
            :placeholder="$t('dbDatasourceDialog.schemaTablePlaceholder')"
          />
          <p v-if="tablesLoading" class="muted dd-hint">
            <LoaderCircle :size="12" class="spin" /> {{ $t('dbDatasourceDialog.loadingTables') }}
          </p>
          <p v-else-if="tablesError" class="muted dd-hint">
            {{ $t('dbDatasourceDialog.tablesListError', { error: tablesError }) }}
          </p>
        </template>

        <template v-else-if="!isFileSource">
          <label>{{ $t('dbDatasourceDialog.sqlLabel') }} <span class="dd-soft">{{ $t('dbDatasourceDialog.sqlHint') }}</span></label>
          <textarea
            v-model="sql"
            rows="6"
            spellcheck="false"
            placeholder="SELECT customer_id, SUM(amount) AS total&#10;FROM orders&#10;GROUP BY customer_id"
          />
        </template>

        <template v-if="!isFileSource">
          <label>{{ $t('dbDatasourceDialog.sortKeysLabel') }} <span class="dd-soft">{{ $t('dbDatasourceDialog.sortKeysHint') }}</span></label>
          <input v-model="sortKeysText" type="text" placeholder="id, order_date" />
        </template>

        <label>{{ $t('dbDatasourceDialog.descriptionLabel') }} <span class="dd-soft">{{ $t('dbDatasourceDialog.optionalHint') }}</span></label>
        <input v-model="description" type="text" :placeholder="$t('dbDatasourceDialog.descriptionPlaceholder')" />

        <p v-if="error" class="dd-err">{{ error }}</p>

        <div class="dd-actions">
          <button @click="emit('cancel')">{{ $t('dbDatasourceDialog.cancel') }}</button>
          <button class="primary" :disabled="incomplete() || busy" @click="confirm">
            <LoaderCircle v-if="busy" :size="14" class="spin" />
            <Database v-else :size="14" />
            {{ $t('dbDatasourceDialog.confirm') }}
          </button>
        </div>
      </div>
    </div>
    </Transition>
  </Teleport>
</template>

<style scoped>
.dd-row { display: flex; gap: 8px; }
.dd-mono { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12.5px; }
.dd-csv { display: grid; grid-template-columns: auto 1fr; gap: 6px 10px; align-items: end; }
.dd-csv > div { display: flex; flex-direction: column; gap: 3px; }
.dd-sep { width: 4.5em; text-align: center; }
.dd-check { grid-column: 1 / -1; display: inline-flex; align-items: center; gap: 6px; }
.dd-row input { flex: 1; min-width: 0; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12.5px; }
.dd-row button { display: inline-flex; align-items: center; gap: 6px; white-space: nowrap; }
.dd-files { margin: 6px 0 2px; padding: 8px 10px; border: 1px solid var(--border-soft); border-radius: var(--radius-control); background: var(--bg-soft); font-size: 12px; }
.dd-files { display: flex; flex-direction: column; gap: 6px; }
.dd-files p { margin: 0; }
.dd-files ul { list-style: none; margin: 6px 0 0; padding: 0; display: grid; gap: 3px; }
.dd-files li { display: flex; align-items: center; gap: 6px; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.dd-files li svg { flex: none; color: var(--accent-2); }
.dd-link { align-self: flex-start; display: inline-flex; align-items: center; gap: 5px; font-size: 12px; padding: 2px 8px; border: 0; background: none; color: var(--accent); box-shadow: none; }
.dd-link:hover { text-decoration: underline; text-underline-offset: 3px; }
.dd-gs-title { color: var(--text); }
.dd-gs-tab { display: grid; grid-template-columns: minmax(0, 1fr) 11em; gap: 6px 10px; }
.dd-gs-tab > div { display: flex; flex-direction: column; gap: 3px; }
.dd-gs-table { max-height: 220px; overflow: auto; border: 1px solid var(--border-soft); border-radius: var(--radius-control); background: var(--bg-soft); font-size: 12px; }
.dd-gs-table table { border-collapse: collapse; width: max-content; min-width: 100%; }
.dd-gs-table th, .dd-gs-table td { padding: 4px 10px; border-bottom: 1px solid var(--border-soft); text-align: left; white-space: nowrap; font-variant-numeric: tabular-nums; }
.dd-gs-table th { position: sticky; top: 0; background: var(--panel-2); font-weight: 600; }
.dd-gs-type { display: block; font-weight: 400; font-size: 11px; color: var(--muted); font-family: ui-monospace, SFMono-Regular, Menlo, monospace; }
.dd-gs-table td.nul { color: var(--muted); font-style: italic; }
.dd-gs-table p { margin: 6px 10px; }
.dd-backdrop {
  position: fixed;
  inset: 0;
  background: var(--scrim);
  backdrop-filter: blur(2px);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 2000;
}
.dd-card {
  width: min(460px, calc(100vw - 32px));
  max-height: calc(100vh - 32px);
  overflow-y: auto;
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: 14px;
  box-shadow: var(--shadow-2);
  padding: 18px 20px;
  display: flex;
  flex-direction: column;
  gap: 7px;
}
.dd-card.wide { width: min(680px, calc(100vw - 32px)); }
.dd-head { display: flex; align-items: center; justify-content: space-between; }
.dd-head h3 { margin: 0; display: inline-flex; align-items: center; gap: 7px; font-size: 16px; }
.dd-x { padding: 3px 7px; }
label { font-size: 12px; color: var(--muted); }
.dd-soft { opacity: 0.7; }
.dd-hint { display: flex; align-items: center; gap: 5px; font-size: 12px; margin: 0; }
.dd-mode { display: flex; gap: 6px; margin: 6px 0 2px; }
.dd-mode button {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 12px;
  padding: 4px 12px;
}
.dd-mode button.on { border-color: var(--accent); color: var(--accent); }
textarea {
  resize: vertical;
  font-family: var(--mono, ui-monospace, monospace);
  font-size: 12.5px;
}
.dd-err { color: var(--danger); font-size: 12px; margin: 4px 0 0; }
.dd-actions { display: flex; justify-content: flex-end; gap: 8px; margin-top: 8px; }
</style>
