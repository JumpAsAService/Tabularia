<script setup lang="ts">
import { computed, defineAsyncComponent, inject, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Node } from '@vue-flow/core'
import { FileText, Settings, Link2, Trash2, Download, FileSpreadsheet, Repeat, Database, HardDriveDownload, RefreshCw, PlayCircle, StickyNote, FlaskConical, Filter, FoldHorizontal, Plus, X, Rows3 } from 'lucide-vue-next'
import { byHand } from '~/composables/lastPress'
import type { ColumnInfo } from '~/composables/useApi'
import type { DatasourceInfo } from '~/composables/useDatasources'
import { defaultParams, isCompleteSourceFilter, getDefaultSampleRows, type SourceFilter } from '~/composables/useFlowModel'
import { opMeta } from '~/composables/useOpIcons'
import { statIsOp, statSwitch, statTypeOptions } from '~/composables/statTests'
import { useNodeStats } from '~/composables/useNodeStats'
import { useFormat } from '~/composables/useFormat'
import { useFolderPaths } from '~/composables/useFolderPaths'
import { usePlaceholderPreview, type PreviewRequest, type TemplateTarget } from '~/composables/usePlaceholders'
import ImportMissing from '~/components/nodes/ImportMissing.vue'
import HelpMark from '~/components/ui/HelpMark.vue'
import ChoiceFigure from '~/components/ui/ChoiceFigure.vue'
import TemplatePreview from '~/components/ui/TemplatePreview.vue'
import PlaceholderCheat from '~/components/ui/PlaceholderCheat.vue'

// the settings of the nodes few flows have, each with the code it needs: fetched when one is chosen
const ScriptNodePanel = defineAsyncComponent(() => import('~/components/scripting/ScriptNodePanel.vue'))
const ContainerNodePanel = defineAsyncComponent(() => import('~/components/containers/ContainerNodePanel.vue'))
const ModelNodePanel = defineAsyncComponent(() => import('~/components/models/ModelNodePanel.vue'))
const BayesNodePanel = defineAsyncComponent(() => import('~/components/bayes/BayesNodePanel.vue'))

const props = defineProps<{
  node: Node | null
  operations: string[]
  inputColumns: ColumnInfo[]
  rightColumns: ColumnInfo[]
  columnsLoading?: boolean
  placeholders?: string[]
  fetchDistinct?: (column: string) => Promise<any[]>
  datasources?: DatasourceInfo[]
  projects?: { id: number; name: string }[]
  connections?: { id: number; name: string; db_type: string; database?: string; host?: string; project_id?: number }[]
  flows?: { id: number; name: string; project_id?: number }[]
  currentFlowId?: number | null
  flowName?: string // {flow} in the Output's templates
  // Script and Container nodes: their latest runs and outputs, the trials in progress, unsaved changes
  scriptOutputs?: Record<string, any>
  scriptTrials?: Record<string, any>
  flowDirty?: boolean
  // the selected node has a data edge going out (a Script node must then write its output)
  hasDataOut?: boolean
  // it stands between two steps that can be joined without it
  canJoin?: boolean
  // an observer: the Script and Container panels show their code and settings read-only
  readOnly?: boolean
}>()
const { t } = useI18n()
const fmt = useFormat()
// names repeat across folders: every catalog picker shows where each option lives
const { pathOf } = useFolderPaths()
const nodeStats = useNodeStats(() => props.node?.id ?? '', inject, t)
const emit = defineEmits<{
  (e: 'update', patch: Record<string, any>): void
  (e: 'delete'): void
  (e: 'join'): void // taken out, and its neighbours reconnected
  (e: 'export', format: 'csv' | 'xlsx'): void
  (e: 'preview'): void // preview on command (SQL node)
  (e: 'email-test'): void // dry run: sends the attachment to oneself
  (e: 'script-run', nodeId: string): void // «Run» of a Script or Container node (the flow saved first)
  (e: 'script-check', nodeId: string): void // a Bayesian model node's prior predictive check, a trial of its own
}>()

const isSource = () => props.node?.type === 'source'

// a write mode the person has just chosen: the figure under it shows it at work (ChoiceFigure.vue)
const writePicks = ref(0)

// ── Output templates: placeholders in the names, in the node's time zone ─────
// The fields of each destination that are templates, and what each one is (a file
// name, a folder or key, a text): the email body and a table name are not.
function outputTemplates(d: Record<string, any>): Record<string, [string, TemplateTarget]> | null {
  const dest = d.destType ?? 'datasource'
  if (dest === 'sftp') return { folder: [(d.sftpFolder ?? '').trim(), 'path'], file_name: [(d.sftpFileName ?? '').trim(), 'file'] }
  if (dest === 's3') return { key: [(d.s3Key ?? '').trim(), 'path'] }
  if (dest === 'email') return { subject: [d.emailSubject ?? '', 'text'], attachment_name: [(d.attachmentName ?? '').trim(), 'file'] }
  if (dest === 'datasource' && d.mirrorEnabled) return { key: [(d.mirrorKey ?? '').trim(), 'path'] }
  return null
}
const outputTemplated = computed(() => props.node?.type === 'output' && !!outputTemplates(props.node.data ?? {}))
const outPreview = usePlaceholderPreview((): PreviewRequest | null => {
  if (props.node?.type !== 'output') return null
  const fields = outputTemplates(props.node.data ?? {})
  if (!fields) return null
  return {
    kind: 'output',
    templates: Object.fromEntries(Object.entries(fields).map(([k, [v]]) => [k, v])),
    targets: Object.fromEntries(Object.entries(fields).map(([k, [, target]]) => [k, target])),
    timezone: String(props.node.data?.timezone ?? ''),
    flow: props.flowName ?? '',
  }
})

function changeType(opType: string) {
  // a statistics node that becomes another test keeps what the two share (the columns, alpha)
  if (statIsOp(props.node?.data?.opType) && statIsOp(opType)) {
    emit('update', { opType, params: statSwitch(props.node!.data.opType, opType, props.node!.data.params) })
    return
  }
  // changing operation, it starts again from clean default parameters
  emit('update', { opType, params: defaultParams(opType) })
}

// The type selector: a statistics node offers the other tests, by family; any other node
// the transformations, without the tests (they have their own group in the palette).
const isStatNode = computed(() => props.node?.type === 'operation' && statIsOp(props.node.data?.opType))
const typeOptions = computed(() =>
  isStatNode.value
    ? statTypeOptions(props.operations, t)
    : props.operations.filter((o) => o !== 'foreach' && !statIsOp(o)).map((op) => ({ value: op, label: opMeta(op).label !== op ? t(opMeta(op).label) : op })),
)

function onParams(params: Record<string, any>) {
  emit('update', { params })
}

// toggle of an S3 output's partition column
function togglePartition(name: string) {
  const cur: string[] = [...(props.node?.data?.partitionBy ?? [])]
  const i = cur.indexOf(name)
  if (i >= 0) cur.splice(i, 1)
  else cur.push(name)
  emit('update', { partitionBy: cur })
}

// ORDER BY keys of the datasource output: the parquet comes out sorted and the viewer's
// materialized copy inherits them → pruning downstream. The selection order is the keys'
// order (first clicked = first in the ORDER BY).
function toggleSortKey(name: string) {
  const cur: string[] = [...(props.node?.data?.sortKeys ?? [])]
  const i = cur.indexOf(name)
  if (i >= 0) cur.splice(i, 1)
  else cur.push(name)
  emit('update', { sortKeys: cur })
}

// Key columns of a database output in `delete_insert` mode: the rows of the table whose key is
// among the new rows' keys are deleted, then all the new rows are inserted. The selection order
// is the keys' order. A float, a list, a struct or a map cannot be a key.
function toggleKey(name: string) {
  const cur: string[] = [...(props.node?.data?.keys ?? [])]
  const i = cur.indexOf(name)
  if (i >= 0) cur.splice(i, 1)
  else cur.push(name)
  emit('update', { keys: cur })
}
// Same, for an Output that publishes a datasource (`publishKeys`).
function togglePublishKey(name: string) {
  const cur: string[] = [...(props.node?.data?.publishKeys ?? [])]
  const i = cur.indexOf(name)
  if (i >= 0) cur.splice(i, 1)
  else cur.push(name)
  emit('update', { publishKeys: cur })
}
// Append and delete-and-insert always write into the same datasource: Overwrite is locked on.
const publishLocked = computed(() => ['append', 'delete_insert'].includes(props.node?.data?.publishMode))
function keyUnfit(dtype: string): boolean {
  // anchored: a Datetime(time_zone='America/Montreal') must not match "real"
  return /^(float|double|real|list|array|struct|map|object)/i.test(dtype ?? '') || /\[\]$/.test(dtype ?? '')
}
// The columns offered as key: those coming in, plus the keys already chosen that are no longer
// among them (renamed or gone upstream), so that they can still be unticked.
function keyChoices(selected: string[] | undefined): { name: string; dtype: string; gone: boolean }[] {
  const have = new Set(props.inputColumns.map((c: any) => c.name))
  return [
    ...props.inputColumns.map((c: any) => ({ name: c.name, dtype: c.dtype, gone: false })),
    ...(selected ?? []).filter((k) => !have.has(k)).map((k) => ({ name: k, dtype: '', gone: true })),
  ]
}

// Email recipients: the flow SAVES them as a list, because that is how the server-side
// resolver reads them again for the scheduled runs. In the form they stay one
// comma-separated line, so they are converted only on leaving the field (@change and
// not @input: splitting at every key would delete the comma just typed, which is the
// separator here).
function splitAddresses(raw: string): string[] {
  return raw
    .split(/[,;\s]+/)
    .map((s) => s.trim())
    .filter(Boolean)
}

// the dry run ignores the recipients (the server sets them), but without a connection and
// without a subject there is nothing to send
function emailTestReady(): boolean {
  const d = props.node?.data ?? {}
  return d.connectionId != null && !!(d.emailSubject ?? '').trim()
}

// Refresh node: chooses a database datasource to update before the run
function pickRefreshDatasource(id: number | null) {
  const ds = (props.datasources ?? []).find((d) => d.id === id)
  emit('update', { datasourceId: id, dsName: ds?.name ?? '' })
}
// Run-flow node: chooses another flow to run
function pickRunFlow(id: number | null) {
  const f = (props.flows ?? []).find((x) => x.id === id)
  emit('update', { flowId: id, flowName: f?.name ?? '' })
}

// the source node's UPSTREAM filters (see sourceFilterOperations in useFlowModel):
// conditions in AND applied before everything, in development AND in production. Every
// row has a stable id (the form's key: removing a row must not make the others' values
// "slide").
const sourceFilters = (): SourceFilter[] => (props.node?.data?.filters ?? []) as SourceFilter[]
function addSourceFilter() {
  const id = typeof crypto !== 'undefined' && 'randomUUID' in crypto ? crypto.randomUUID() : `${Date.now()}-${Math.random()}`
  emit('update', { filters: [...sourceFilters(), { id, operator: 'eq' }] })
}
function updateSourceFilter(id: string, params: Record<string, any>) {
  emit('update', {
    filters: sourceFilters().map((f) =>
      f.id === id ? { id, column: params.column, operator: params.operator, value: params.value } : f,
    ),
  })
}
function removeSourceFilter(id: string) {
  const rest = sourceFilters().filter((f) => f.id !== id)
  emit('update', { filters: rest.length ? rest : null })
}

// the source node's development sample (see devSampleOperation in useFlowModel). With the
// automatic sample on (gateway) `sample: null` means «automatic» and turning it off must
// be saved explicitly ({ mode: 'off' }); without it, null is «off» as always and the two
// items coincide.
const autoSampleRows = computed(() => getDefaultSampleRows())
const sampleMode = computed(() => {
  const m = props.node?.data?.sample?.mode
  if (!m) return autoSampleRows.value > 0 ? 'auto' : 'off'
  return m
})
const sampleOptions = computed(() => [
  ...(autoSampleRows.value > 0
    ? [{ value: 'auto', label: t('nodePanel.sampleAuto', { n: fmt.count(autoSampleRows.value) }) }]
    : []),
  { value: 'off', label: t('nodePanel.sampleOff') },
  { value: 'first', label: t('nodePanel.sampleFirst') },
  { value: 'random', label: t('nodePanel.sampleRandom') },
])
function setSampleMode(mode: string) {
  if (mode === 'auto') {
    emit('update', { sample: null })
    return
  }
  if (mode === 'off') {
    emit('update', { sample: autoSampleRows.value > 0 ? { mode: 'off' } : null })
    return
  }
  const cur = props.node?.data?.sample ?? {}
  emit('update', {
    sample: mode === 'first'
      ? { mode: 'first', rows: cur.rows ?? 100000 }
      : { mode: 'random', percent: cur.percent ?? 10 },
  })
}
function setSampleValue(key: 'rows' | 'percent', raw: string) {
  const cur = props.node?.data?.sample
  if (!cur) return
  const v = Number(raw)
  if (!(v > 0)) return
  emit('update', { sample: { ...cur, [key]: key === 'rows' ? Math.floor(v) : Math.min(v, 99) } })
}

// the source node can load a catalog datasource in place of the file
function pickDatasource(id: number | null) {
  const ds = (props.datasources ?? []).find((d) => d.id === id)
  if (!ds) return
  emit('update', {
    datasourceId: ds.id,
    datasetId: null,
    bucket: ds.bucket,
    parquetKey: ds.key,
    filename: ds.name,
    sheet: null,
    rows: ds.rows,
    columns: ds.columns,
  })
}

// Another node pressed: its settings come in from the side it is on, seen from the one before, over a
// moment (nothing goes out: the new ones are there, and take the pointer, from the first frame). Not
// from the keyboard, which walks along the flow a node at a time.
const root = ref<HTMLElement | null>(null)
const placeOf = (n: Node | null) => (n as (Node & { computedPosition?: { x: number } }) | null)?.computedPosition?.x ?? n?.position.x
let from: number | undefined
watch(() => props.node?.id, (id) => {
  const at = placeOf(props.node)
  const way = from === undefined || at === undefined || at >= from ? 1 : -1
  from = at
  if (!id || !byHand()) return
  root.value?.animate([{ opacity: 0.3, transform: `translateX(${way * 10}px)` }, { opacity: 1, transform: 'none' }], { duration: 160, easing: 'cubic-bezier(0.16, 1, 0.3, 1)' })
}, { flush: 'post' })
</script>

<template>
  <div ref="root" class="nodepanel">
    <ImportMissing v-if="node?.data?.importMissing" :missing="node.data.importMissing" />
    <div v-if="!node" class="muted">{{ $t('nodePanel.noNodeSelected') }}</div>

    <template v-else-if="node.type === 'comment'">
      <div class="row">
        <h3><StickyNote :size="15" /> {{ $t('nodePanel.noteTitle') }}</h3>
        <button class="del" :title="$t('nodePanel.deleteNoteTitle')" @click="emit('delete')"><Trash2 :size="14" /></button>
      </div>
      <label>{{ $t('nodePanel.noteTextLabel') }}</label>
      <textarea
        class="commenttext"
        :value="node.data.text || ''"
        rows="6"
        :placeholder="$t('nodePanel.noteTextPlaceholder')"
        @input="emit('update', { text: ($event.target as HTMLTextAreaElement).value })"
      />
      <p class="muted outhint">{{ $t('nodePanel.noteHint') }}</p>
    </template>

    <template v-else-if="isSource()">
      <div class="row">
        <h3><FileText :size="15" /> {{ $t('nodePanel.sourceTitle') }}</h3>
        <button class="del" :title="$t('nodePanel.deleteSourceTitle')" @click="emit('delete')"><Trash2 :size="14" /></button>
      </div>
      <template v-if="node.data.parquetKey">
        <p><strong>{{ node.data.filename }}</strong><span v-if="node.data.sheet" class="muted"> · {{ $t('sheetPicker.sheet', { name: node.data.sheet }) }}</span></p>
        <p class="muted">{{ $t('dataGrid.rows', { n: fmt.count(node.data.rows) }) }} · {{ $t('dataGrid.columns', { n: (node.data.columns || []).length }, (node.data.columns || []).length) }}</p>
        <p class="muted mono">{{ node.data.parquetKey }}</p>
        <div class="exportbar">
          <label>{{ $t('nodePanel.downloadNodeData') }}</label>
          <div class="exportbtns">
            <button @click="emit('export', 'csv')"><Download :size="14" /> CSV</button>
            <button @click="emit('export', 'xlsx')"><FileSpreadsheet :size="14" /> Excel</button>
          </div>
        </div>
      </template>
      <p v-else class="muted">{{ $t('fileDrop.hint') }}</p>

      <!-- UPSTREAM filters: conditions applied right after reading the source, ALWAYS
           (development and production), before the sample -->
      <div v-if="node.data.parquetKey" :key="node.id" v-rows="byHand() ? 0 : null" class="filtersbox">
        <label><Filter :size="12" /> {{ $t('nodePanel.sourceFiltersTitle') }}</label>
        <div v-for="(f, i) in sourceFilters()" :key="f.id" class="filterrow" :class="{ incomplete: !isCompleteSourceFilter(f) }">
          <div class="filterhead">
            <span class="muted">{{ i === 0 ? $t('nodePanel.sourceFilterWhere') : $t('nodePanel.sourceFilterAnd') }}</span>
            <span v-if="!isCompleteSourceFilter(f)" class="muted warn">{{ $t('nodePanel.sourceFilterIncomplete') }}</span>
            <button class="x" :title="$t('nodePanel.sourceFilterRemove')" :aria-label="$t('nodePanel.sourceFilterRemove')" @click="removeSourceFilter(f.id)"><X :size="12" /></button>
          </div>
          <ParamForm
            :node-id="`${node.id}:filter:${f.id}`"
            op-type="filter"
            :params="f"
            :input-columns="(node.data.columns as ColumnInfo[]) ?? []"
            :fetch-distinct="fetchDistinct"
            @update="(p: Record<string, any>) => updateSourceFilter(f.id, p)"
          />
        </div>
        <button class="addfilter" @click="addSourceFilter"><Plus :size="13" /> {{ $t('nodePanel.sourceFilterAdd') }}</button>
        <p class="muted outhint">{{ $t('nodePanel.sourceFiltersHint') }}</p>
      </div>

      <!-- DEVELOPMENT sample: only previews and runs from the editor; in production (scheduler,
           run in production) the source is read whole -->
      <div v-if="node.data.parquetKey" class="samplebox">
        <label><FlaskConical :size="12" /> {{ $t('nodePanel.sampleTitle') }}</label>
        <div class="samplerow">
          <Select
            :model-value="sampleMode"
            :options="sampleOptions"
            @update:model-value="setSampleMode"
          />
          <input
            v-if="node.data.sample?.mode === 'first'"
            type="number"
            min="1"
            step="1000"
            class="samplenum"
            :value="node.data.sample?.rows ?? 100000"
            :placeholder="$t('nodePanel.sampleRowsLabel')"
            @change="setSampleValue('rows', ($event.target as HTMLInputElement).value)"
          />
          <span v-if="node.data.sample?.mode === 'first'" class="muted">{{ $t('nodePanel.sampleRowsLabel') }}</span>
          <input
            v-if="node.data.sample?.mode === 'random'"
            type="number"
            min="0.01"
            max="99"
            step="1"
            class="samplenum"
            :value="node.data.sample?.percent ?? 10"
            @change="setSampleValue('percent', ($event.target as HTMLInputElement).value)"
          />
          <span v-if="node.data.sample?.mode === 'random'" class="muted">%</span>
        </div>
        <p class="muted outhint">{{ $t('nodePanel.sampleHint') }}</p>
        <p v-if="autoSampleRows > 0" class="muted outhint">{{ $t('nodePanel.sampleAutoHint', { n: fmt.count(autoSampleRows) }) }}</p>
      </div>

      <div class="dspick">
        <label><Database :size="12" /> {{ $t('nodePanel.orUseCatalogDatasource') }}</label>
        <Select
          searchable
          :model-value="node.data.datasourceId ?? null"
          :options="(datasources ?? [])
            .filter((d) => d.key)
            .map((d) => ({ value: d.id, label: d.rows != null ? `${d.name} (${$t('nodePanel.rowsCountLabel', { rows: d.rows })})` : d.name, hint: pathOf(d.project_id) }))"
          :placeholder="$t('nodePanel.chooseDatasourcePlaceholder')"
          @update:model-value="pickDatasource"
        />
      </div>
    </template>

    <!-- Output node: where the chain's result ends up -->
    <template v-else-if="node.type === 'output'">
      <div class="row">
        <h3><HardDriveDownload :size="15" /> {{ $t('nodePanel.outputTitle') }}</h3>
        <button class="del" :title="$t('nodePanel.deleteNodeTitle')" @click="emit('delete')"><Trash2 :size="14" /></button>
      </div>

      <label>{{ $t('nodePanel.destinationLabel') }}</label>
      <Select
        :model-value="node.data.destType ?? 'datasource'"
        :options="[
          { value: 'datasource', label: $t('nodePanel.destTypeDatasource') },
          { value: 'database', label: $t('nodePanel.destTypeDatabaseTable') },
          { value: 's3', label: $t('nodePanel.destTypeS3') },
          { value: 'email', label: $t('nodePanel.destTypeEmail') },
          { value: 'sftp', label: $t('sftp.destType') },
        ]"
        @update:model-value="(v: any) => emit('update', { destType: v })"
      />

      <template v-if="(node.data.destType ?? 'datasource') === 'datasource'">
        <label>{{ $t('nodePanel.datasourceNameLabel') }}</label>
        <input
          :value="node.data.name ?? ''"
          type="text"
          :placeholder="$t('nodePanel.datasourceNamePlaceholder')"
          @input="emit('update', { name: ($event.target as HTMLInputElement).value })"
        />
        <label>{{ $t('nodePanel.folderLabel') }}</label>
        <Select
          :model-value="node.data.projectId ?? null"
          :options="(projects ?? []).map((p) => ({ value: p.id, label: p.name }))"
          :placeholder="$t('nodePanel.folderPlaceholder')"
          @update:model-value="(v: any) => emit('update', { projectId: v })"
        />
        <label>{{ $t('nodePanel.descriptionOptionalLabel') }}</label>
        <input
          :value="node.data.description ?? ''"
          type="text"
          :placeholder="$t('nodePanel.descriptionPlaceholder')"
          @input="emit('update', { description: ($event.target as HTMLInputElement).value })"
        />
        <div class="lblrow">
          <label>{{ $t('nodePanel.writeModeLabel') }}</label>
          <HelpMark path="capabilities/write-modes" :label="$t('nodePanel.writeModeHelpLabel')">{{ $t('nodePanel.pubWriteModeHelp') }}</HelpMark>
        </div>
        <Select
          :model-value="node.data.publishMode ?? 'replace'"
          :options="[
            { value: 'replace', label: $t('nodePanel.pubModeReplace') },
            { value: 'append', label: $t('nodePanel.pubModeAppend') },
            { value: 'delete_insert', label: $t('nodePanel.pubModeDeleteInsert') },
          ]"
          @update:model-value="(v: any) => { if (v !== (node!.data.publishMode ?? 'replace')) writePicks++; emit('update', { publishMode: v }) }"
        />
        <ChoiceFigure kind="write" :choice="node.data.publishMode ?? 'replace'" :picks="writePicks" />
        <template v-if="node.data.publishMode === 'delete_insert'">
          <fieldset class="keysfs">
            <legend>{{ $t('nodePanel.keysLabel') }} <span class="muted">{{ $t('nodePanel.keysHint') }}</span></legend>
            <div v-if="keyChoices(node.data.publishKeys).length" class="partchecks">
              <label v-for="c in keyChoices(node.data.publishKeys)" :key="c.name" class="chk" :title="keyUnfit(c.dtype) && !(node.data.publishKeys ?? []).includes(c.name) ? $t('nodePanel.keyUnfit') : undefined">
                <input
                  type="checkbox"
                  :checked="(node.data.publishKeys ?? []).includes(c.name)"
                  :disabled="keyUnfit(c.dtype) && !(node.data.publishKeys ?? []).includes(c.name)"
                  @change="togglePublishKey(c.name)"
                />
                {{ c.name }}
                <span v-if="c.gone" class="muted">{{ $t('nodePanel.keyGone') }}</span>
                <span v-else-if="keyUnfit(c.dtype) && !(node.data.publishKeys ?? []).includes(c.name)" class="muted">{{ $t('nodePanel.keyUnfitShort') }}</span>
              </label>
            </div>
            <p v-else class="muted outhint">{{ $t('nodePanel.keysNoColumns') }}</p>
          </fieldset>
          <p v-if="!(node.data.publishKeys ?? []).length" class="muted warn outhint">{{ $t('nodePanel.keysNeeded') }}</p>
        </template>
        <div v-if="node.data.publishMode === 'append' || node.data.publishMode === 'delete_insert'" class="lblrow">
          <label class="chk">
            <input
              type="checkbox"
              :checked="node.data.publishCompact ?? false"
              @change="emit('update', { publishCompact: ($event.target as HTMLInputElement).checked })"
            />
            {{ $t('nodePanel.pubCompactLabel') }}
          </label>
          <HelpMark path="capabilities/write-modes" :label="$t('nodePanel.pubCompactHelpLabel')">{{ $t('nodePanel.pubCompactHelp') }}</HelpMark>
        </div>
        <label class="chk ovw">
          <input
            type="checkbox" role="switch"
            :checked="publishLocked ? true : (node.data.overwrite ?? false)"
            :disabled="publishLocked"
            @change="emit('update', { overwrite: ($event.target as HTMLInputElement).checked })"
          />
          {{ $t('nodePanel.overwriteIfExists') }}
        </label>
        <p class="muted outhint">
          {{ publishLocked ? $t('nodePanel.pubOverwriteLocked') : $t('nodePanel.overwriteHint') }}
        </p>

        <label>{{ $t('nodePanel.sortKeysLabel') }} <span class="muted">{{ $t('nodePanel.sortKeysHint') }}</span></label>
        <div v-if="inputColumns.length" class="partchecks">
          <label v-for="c in inputColumns" :key="c.name" class="chk">
            <input
              type="checkbox"
              :checked="(node.data.sortKeys ?? []).includes(c.name)"
              @change="toggleSortKey(c.name)"
            />
            {{ c.name }}
          </label>
        </div>
        <p v-else class="muted outhint">{{ $t('nodePanel.sortKeysNoColumns') }}</p>

        <!-- a copy to an external S3 AS WELL AS the datasource: always overwriting, and best effort
             (if it fails the run stays valid) -->
        <label class="chk ovw">
          <input
            type="checkbox" role="switch"
            :checked="node.data.mirrorEnabled ?? false"
            @change="emit('update', { mirrorEnabled: ($event.target as HTMLInputElement).checked })"
          />
          {{ $t('nodePanel.mirrorEnable') }}
        </label>
        <template v-if="node.data.mirrorEnabled">
          <label>{{ $t('nodePanel.s3ConnectionLabel') }}</label>
          <Select
            :model-value="node.data.mirrorConnectionId ?? null"
            :options="(connections ?? []).filter((c) => c.db_type === 's3').map((c) => ({
              value: c.id,
              connType: c.db_type,
              label: c.database ? `${c.name} (bucket ${c.database})` : c.name,
              hint: pathOf(c.project_id),
            }))"
            :placeholder="$t('nodePanel.connectionPlaceholder')"
            @update:model-value="(v: any) => emit('update', { mirrorConnectionId: v })"
          />
          <label>{{ $t('nodePanel.mirrorBucketLabel') }}</label>
          <input
            :value="node.data.mirrorBucket ?? ''"
            type="text"
            :placeholder="$t('nodePanel.mirrorBucketPlaceholder')"
            @input="emit('update', { mirrorBucket: ($event.target as HTMLInputElement).value })"
          />
          <label>{{ $t('nodePanel.mirrorKeyLabel') }}</label>
          <input
            :value="node.data.mirrorKey ?? ''"
            type="text"
            class="out-mirror-key"
            aria-describedby="tp-out-mirror-key"
            :placeholder="$t('nodePanel.mirrorKeyPlaceholder')"
            @input="emit('update', { mirrorKey: ($event.target as HTMLInputElement).value })"
          />
          <TemplatePreview id="tp-out-mirror-key" :preview="outPreview" name="key" />
          <!-- no format choice: always parquet. Name and format would be independent, and a CSV
               called .parquet would break whoever reads it downstream -->
          <p class="muted outhint">{{ $t('nodePanel.mirrorHint') }}</p>
        </template>
      </template>

      <!-- S3 destination: object storage connection + key + format + partitions -->
      <template v-else-if="(node.data.destType ?? 'datasource') === 's3'">
        <label>{{ $t('nodePanel.s3ConnectionLabel') }}</label>
        <Select
          :model-value="node.data.connectionId ?? null"
          :options="(connections ?? []).filter((c) => c.db_type === 's3').map((c) => ({
            value: c.id,
            connType: c.db_type,
            label: c.database ? `${c.name} (bucket ${c.database})` : c.name,
            hint: pathOf(c.project_id),
          }))"
          :placeholder="$t('nodePanel.connectionPlaceholder')"
          @update:model-value="(v: any) => emit('update', { connectionId: v })"
        />
        <label>Bucket <span class="muted">{{ $t('nodePanel.bucketHint') }}</span></label>
        <input
          :value="node.data.s3Bucket ?? ''"
          type="text"
          :placeholder="$t('nodePanel.bucketPlaceholder')"
          @input="emit('update', { s3Bucket: ($event.target as HTMLInputElement).value })"
        />
        <label>{{ $t('nodePanel.keyPathLabel') }}</label>
        <input
          :value="node.data.s3Key ?? ''"
          type="text"
          class="out-s3-key"
          aria-describedby="tp-out-s3-key"
          :placeholder="$t('nodePanel.s3KeyPlaceholder')"
          @input="emit('update', { s3Key: ($event.target as HTMLInputElement).value })"
        />
        <TemplatePreview id="tp-out-s3-key" :preview="outPreview" name="key" />
        <label>{{ $t('nodePanel.formatLabel') }}</label>
        <Select
          :model-value="node.data.s3Format ?? 'parquet'"
          :options="[
            { value: 'parquet', label: 'Parquet' },
            { value: 'csv', label: 'CSV' },
          ]"
          @update:model-value="(v: any) => emit('update', { s3Format: v })"
        />
        <label>{{ $t('nodePanel.partitionByLabel') }}</label>
        <div v-if="inputColumns.length" class="partchecks">
          <label v-for="c in inputColumns" :key="c.name" class="chk">
            <input
              type="checkbox"
              :checked="(node.data.partitionBy ?? []).includes(c.name)"
              @change="togglePartition(c.name)"
            />
            {{ c.name }}
          </label>
        </div>
        <p v-else class="muted outhint">{{ $t('nodePanel.partitionNoColumnsHint') }}</p>
        <p class="muted outhint">
          {{ $t('nodePanel.partitionHintPre') }}
          <code>{{ $t('nodePanel.partitionHintFormat') }}</code>
          {{ $t('nodePanel.partitionHintPost') }}
        </p>
      </template>

      <!-- email destination: the output goes as an attachment. The recipients here are a
           proposal: the gateway compares them with the connection's allowed domains, which are
           the real constraint -->
      <template v-else-if="(node.data.destType ?? 'datasource') === 'email'">
        <label>{{ $t('nodePanel.smtpConnectionLabel') }}</label>
        <Select
          :model-value="node.data.connectionId ?? null"
          :options="(connections ?? []).filter((c) => c.db_type === 'smtp').map((c) => ({
            value: c.id,
            connType: c.db_type,
            label: c.name,
            hint: pathOf(c.project_id),
          }))"
          :placeholder="$t('nodePanel.connectionPlaceholder')"
          @update:model-value="(v: any) => emit('update', { connectionId: v })"
        />
        <label>{{ $t('nodePanel.emailToLabel') }} <span class="muted">{{ $t('nodePanel.emailListHint') }}</span></label>
        <input
          :value="(node.data.emailTo ?? []).join(', ')"
          type="text"
          placeholder="reports@example.com, manager@example.com"
          @change="emit('update', { emailTo: splitAddresses(($event.target as HTMLInputElement).value) })"
        />
        <label>{{ $t('nodePanel.emailCcLabel') }} <span class="muted">{{ $t('nodePanel.emailListHint') }}</span></label>
        <input
          :value="(node.data.emailCc ?? []).join(', ')"
          type="text"
          @change="emit('update', { emailCc: splitAddresses(($event.target as HTMLInputElement).value) })"
        />
        <label>{{ $t('nodePanel.emailSubjectLabel') }}</label>
        <input
          :value="node.data.emailSubject ?? ''"
          type="text"
          class="out-email-subject"
          aria-describedby="tp-out-email-subject"
          :placeholder="$t('nodePanel.emailSubjectPlaceholder')"
          @input="emit('update', { emailSubject: ($event.target as HTMLInputElement).value })"
        />
        <TemplatePreview id="tp-out-email-subject" :preview="outPreview" name="subject" />
        <label>{{ $t('nodePanel.emailBodyLabel') }}</label>
        <textarea
          :value="node.data.emailBody ?? ''"
          rows="4"
          :placeholder="$t('nodePanel.emailBodyPlaceholder')"
          @input="emit('update', { emailBody: ($event.target as HTMLTextAreaElement).value })"
        />
        <label class="chk ovw">
          <input
            type="checkbox" role="switch"
            :checked="node.data.emailHtml ?? false"
            @change="emit('update', { emailHtml: ($event.target as HTMLInputElement).checked })"
          />
          {{ $t('nodePanel.emailHtmlLabel') }}
        </label>
        <label>{{ $t('nodePanel.attachmentNameLabel') }}</label>
        <input
          :value="node.data.attachmentName ?? ''"
          type="text"
          class="out-attachment-name"
          aria-describedby="tp-out-attachment-name"
          :placeholder="$t('nodePanel.attachmentNamePlaceholder')"
          @input="emit('update', { attachmentName: ($event.target as HTMLInputElement).value })"
        />
        <TemplatePreview id="tp-out-attachment-name" :preview="outPreview" name="attachment_name" />
        <label>{{ $t('nodePanel.formatLabel') }}</label>
        <Select
          :model-value="node.data.attachmentFormat ?? 'xlsx'"
          :options="[
            { value: 'xlsx', label: 'Excel (.xlsx)' },
            { value: 'csv', label: 'CSV' },
          ]"
          @update:model-value="(v: any) => emit('update', { attachmentFormat: v })"
        />
        <!-- the user's choice: on by default. Off, a failed send stays among the run's errors and
             the next steps go on -->
        <label class="chk ovw">
          <input
            type="checkbox" role="switch"
            :checked="node.data.stopOnFailure !== false"
            @change="emit('update', { stopOnFailure: ($event.target as HTMLInputElement).checked })"
          />
          {{ $t('nodePanel.emailStopOnFailure') }}
        </label>
        <p class="muted outhint">{{ $t('nodePanel.emailHint') }}</p>

        <button class="dryrun" :disabled="!emailTestReady()" @click="emit('email-test')">
          <FlaskConical :size="13" />
          {{ $t('nodePanel.emailDryRun') }}
        </button>
        <p class="muted outhint">{{ $t('nodePanel.emailDryRunHint') }}</p>
      </template>

      <!-- SFTP destination: a file in a folder of the server. The name is a template: the gateway
           adds {run_id} and {flow} at launch -->
      <template v-else-if="(node.data.destType ?? 'datasource') === 'sftp'">
        <label>{{ $t('sftp.connectionLabel') }}</label>
        <Select
          :model-value="node.data.connectionId ?? null"
          :options="(connections ?? []).filter((c) => c.db_type === 'sftp').map((c) => ({
            value: c.id,
            connType: c.db_type,
            label: c.host ? `${c.name} (${c.host})` : c.name,
            hint: pathOf(c.project_id),
          }))"
          :placeholder="$t('nodePanel.connectionPlaceholder')"
          @update:model-value="(v: any) => emit('update', { connectionId: v })"
        />
        <label>{{ $t('sftp.outFolderLabel') }}</label>
        <input
          :value="node.data.sftpFolder ?? ''"
          type="text"
          spellcheck="false"
          class="out-sftp-folder"
          aria-describedby="tp-out-sftp-folder"
          :placeholder="$t('sftp.folderPlaceholder')"
          @input="emit('update', { sftpFolder: ($event.target as HTMLInputElement).value })"
        />
        <TemplatePreview id="tp-out-sftp-folder" :preview="outPreview" name="folder" />
        <label>{{ $t('sftp.fileNameLabel') }}</label>
        <input
          :value="node.data.sftpFileName ?? ''"
          type="text"
          spellcheck="false"
          class="out-sftp-file-name"
          aria-describedby="tp-out-sftp-file-name"
          placeholder="sales_{date}"
          @input="emit('update', { sftpFileName: ($event.target as HTMLInputElement).value })"
        />
        <TemplatePreview id="tp-out-sftp-file-name" :preview="outPreview" name="file_name" />
        <p class="muted outhint">
          {{ $t('sftp.fileNameHint', { date: '{date}', datetime: '{datetime}', run_id: '{run_id}', flow: '{flow}' }) }}
        </p>
        <label>{{ $t('nodePanel.formatLabel') }}</label>
        <Select
          :model-value="node.data.sftpFormat ?? 'csv'"
          :options="[
            { value: 'csv', label: 'CSV' },
            { value: 'parquet', label: 'Parquet' },
            { value: 'xlsx', label: 'Excel (.xlsx)' },
          ]"
          @update:model-value="(v: any) => emit('update', { sftpFormat: v })"
        />
        <p class="muted outhint">{{ $t('sftp.outHint') }}</p>
      </template>

      <template v-else>
        <label>{{ $t('nodePanel.connectionLabel') }}</label>
        <Select
          :model-value="node.data.connectionId ?? null"
          :options="(connections ?? []).filter((c) => !['s3', 'smtp', 'sharepoint', 'sftp', 'api', 'gsheets', 'kafka'].includes(c.db_type)).map((c) => ({
            value: c.id,
            connType: c.db_type,
            label: c.database ? `${c.name} (${c.db_type} · ${c.database})` : `${c.name} (${c.db_type})`,
            hint: pathOf(c.project_id),
          }))"
          :placeholder="$t('nodePanel.connectionPlaceholder')"
          @update:model-value="(v: any) => emit('update', { connectionId: v })"
        />
        <label>{{ $t('nodePanel.destTableLabel') }}</label>
        <input
          :value="node.data.table ?? ''"
          type="text"
          :placeholder="$t('nodePanel.destTablePlaceholder')"
          @input="emit('update', { table: ($event.target as HTMLInputElement).value })"
        />
        <div class="lblrow">
          <label>{{ $t('nodePanel.writeModeLabel') }}</label>
          <HelpMark path="capabilities/write-modes" :label="$t('nodePanel.writeModeHelpLabel')">{{ $t('nodePanel.writeModeHelp') }}</HelpMark>
        </div>
        <Select
          :model-value="node.data.mode ?? 'append'"
          :options="[
            { value: 'append', label: $t('nodePanel.modeAppend') },
            { value: 'replace', label: $t('nodePanel.modeReplace') },
            { value: 'delete_insert', label: $t('nodePanel.modeDeleteInsert') },
          ]"
          @update:model-value="(v: any) => { if (v !== (node!.data.mode ?? 'append')) writePicks++; emit('update', { mode: v }) }"
        />
        <ChoiceFigure kind="write" :choice="node.data.mode ?? 'append'" :picks="writePicks" />
        <template v-if="node.data.mode === 'delete_insert'">
          <fieldset class="keysfs">
            <legend>{{ $t('nodePanel.keysLabel') }} <span class="muted">{{ $t('nodePanel.keysHint') }}</span></legend>
            <div v-if="keyChoices(node.data.keys).length" class="partchecks">
              <label v-for="c in keyChoices(node.data.keys)" :key="c.name" class="chk" :title="keyUnfit(c.dtype) && !(node.data.keys ?? []).includes(c.name) ? $t('nodePanel.keyUnfit') : undefined">
                <input
                  type="checkbox"
                  :checked="(node.data.keys ?? []).includes(c.name)"
                  :disabled="keyUnfit(c.dtype) && !(node.data.keys ?? []).includes(c.name)"
                  @change="toggleKey(c.name)"
                />
                {{ c.name }}
                <span v-if="c.gone" class="muted">{{ $t('nodePanel.keyGone') }}</span>
                <span v-else-if="keyUnfit(c.dtype) && !(node.data.keys ?? []).includes(c.name)" class="muted">{{ $t('nodePanel.keyUnfitShort') }}</span>
              </label>
            </div>
            <p v-else class="muted outhint">{{ $t('nodePanel.keysNoColumns') }}</p>
          </fieldset>
          <p v-if="!(node.data.keys ?? []).length" class="muted warn outhint">{{ $t('nodePanel.keysNeeded') }}</p>
        </template>
        <label>{{ $t('nodePanel.postSqlLabel') }}</label>
        <textarea
          :value="node.data.postSql ?? ''"
          rows="3"
          :placeholder="$t('nodePanel.postSqlPlaceholder')"
          @input="emit('update', { postSql: ($event.target as HTMLTextAreaElement).value })"
        />
        <p class="muted outhint">
          {{ $t('nodePanel.tableAutoCreateHint') }}
        </p>
      </template>

      <!-- the zone of the dates in the names above ({today}, {now:HH:mm}…): one per
           node, `timezone` in its data, empty = UTC -->
      <template v-if="outputTemplated">
        <label>{{ $t('placeholders.outTimezoneLabel') }} <span class="muted">{{ $t('placeholders.outTimezoneHint') }}</span></label>
        <input
          :value="node.data.timezone ?? ''"
          type="text"
          spellcheck="false"
          class="out-timezone"
          placeholder="Europe/Rome"
          @input="emit('update', { timezone: ($event.target as HTMLInputElement).value })"
        />
        <TemplatePreview :preview="outPreview" global />
        <PlaceholderCheat kind="output" />
      </template>
    </template>

    <!-- control node: Refresh of a datasource before the run -->
    <template v-else-if="node.type === 'refresh'">
      <div class="row">
        <h3><RefreshCw :size="15" /> {{ $t('nodePanel.refreshDatasourceTitle') }}</h3>
        <button class="del" :title="$t('nodePanel.deleteNodeTitle')" @click="emit('delete')"><Trash2 :size="14" /></button>
      </div>
      <p class="muted outhint">
        {{ $t('nodePanel.refreshHint') }}
      </p>
      <p class="retired" role="note"><Rows3 :size="13" /> {{ $t('nodePanel.retiredNode') }}</p>
      <label>{{ $t('nodePanel.datasourceToRefreshLabel') }}</label>
      <Select
        searchable
        :model-value="node.data.datasourceId ?? null"
        :options="(datasources ?? []).filter((d) => d.kind === 'database').map((d) => ({ value: d.id, label: d.name, hint: pathOf(d.project_id) }))"
        :placeholder="$t('nodePanel.chooseDbDatasourcePlaceholder')"
        @update:model-value="pickRefreshDatasource"
      />
    </template>

    <!-- control node: Run another flow -->
    <template v-else-if="node.type === 'runflow'">
      <div class="row">
        <h3><PlayCircle :size="15" /> {{ $t('nodePanel.runFlowTitle') }}</h3>
        <button class="del" :title="$t('nodePanel.deleteNodeTitle')" @click="emit('delete')"><Trash2 :size="14" /></button>
      </div>
      <p class="muted outhint">
        {{ $t('nodePanel.runFlowHint') }}
      </p>
      <p class="retired" role="note"><Rows3 :size="13" /> {{ $t('nodePanel.retiredNode') }}</p>
      <label>{{ $t('nodePanel.flowToRunLabel') }}</label>
      <Select
        :model-value="node.data.flowId ?? null"
        :options="(flows ?? []).filter((f) => f.id !== currentFlowId).map((f) => ({ value: f.id, label: f.name, hint: pathOf(f.project_id) }))"
        :placeholder="$t('nodePanel.chooseFlowPlaceholder')"
        @update:model-value="pickRunFlow"
      />
    </template>

    <!-- Script node: code run as a Kubernetes Job, in a scripting environment -->
    <template v-else-if="node.type === 'script'">
      <ScriptNodePanel
        :node="node"
        :input-columns="inputColumns"
        :has-data-out="!!hasDataOut"
        :outputs="scriptOutputs?.[node.id] ?? null"
        :trial="scriptTrials?.[node.id] ?? null"
        :flow-dirty="!!flowDirty"
        :read-only="!!readOnly"
        @update="emit('update', $event)"
        @delete="emit('delete')"
        @run="emit('script-run', node.id)"
      />
    </template>

    <!-- Container node: an image of a container registry, run as a Kubernetes Job -->
    <template v-else-if="node.type === 'container'">
      <ContainerNodePanel
        :node="node"
        :outputs="scriptOutputs?.[node.id] ?? null"
        :trial="scriptTrials?.[node.id] ?? null"
        :flow-dirty="!!flowDirty"
        :read-only="!!readOnly"
        @update="emit('update', $event)"
        @delete="emit('delete')"
        @run="emit('script-run', node.id)"
      />
    </template>

    <!-- Model node and Predict node: a statistical model fitted, or applied, as a Kubernetes Job -->
    <template v-else-if="node.type === 'model' || node.type === 'model_predict'">
      <ModelNodePanel
        :node="node"
        :input-columns="inputColumns"
        :columns-loading="columnsLoading"
        :fetch-distinct="fetchDistinct"
        :connections="connections"
        :read-only="!!readOnly"
        :outputs="scriptOutputs?.[node.id] ?? null"
        :trial="scriptTrials?.[node.id] ?? null"
        :flow-dirty="!!flowDirty"
        @update="emit('update', $event)"
        @delete="emit('delete')"
        @run="emit('script-run', node.id)"
      />
    </template>

    <!-- Bayesian model node: a saved model, pinned at a version, sampled on the rows that reach it -->
    <template v-else-if="node.type === 'bayes_model'">
      <BayesNodePanel
        :node="node"
        :input-columns="inputColumns"
        :columns-loading="columnsLoading"
        :read-only="!!readOnly"
        :outputs="scriptOutputs?.[node.id] ?? null"
        :trial="scriptTrials?.[node.id] ?? null"
        :flow-dirty="!!flowDirty"
        :connections="connections"
        @update="emit('update', $event)"
        @delete="emit('delete')"
        @run="emit('script-run', node.id)"
        @check="emit('script-check', node.id)"
      />
    </template>

    <!-- container foreach -->
    <template v-else-if="node.type === 'foreach'">
      <div class="row">
        <h3><Repeat :size="15" /> {{ $t('nodePanel.foreachLoopTitle') }}</h3>
        <button class="del" :title="$t('nodePanel.deleteForeachTitle')" @click="emit('delete')"><Trash2 :size="14" /></button>
      </div>

      <div class="joinhelp">
        <strong class="joinhead"><Repeat :size="13" /> {{ $t('nodePanel.howItWorksTitle') }}</strong>
        <ol>
          <li v-html="$t('nodePanel.foreachStepTopLeft')" />
          <li v-html="$t('nodePanel.foreachStepBottomLeft')" />
          <li v-html="$t('nodePanel.foreachStepDragOps')" />
          <li v-html="$t('nodePanel.foreachStepPlaceholders')" />
          <li v-html="$t('nodePanel.foreachStepOutput')" />
        </ol>
        <p v-if="rightColumns.length" class="phlist">
          {{ $t('nodePanel.availablePlaceholders') }}
          <code v-for="c in rightColumns" :key="c.name" v-text="`{{${c.name}}}`" />
        </p>
        <p v-else class="muted phlist">{{ $t('nodePanel.noDriverConnectedHint') }}</p>
      </div>

      <ParamForm
        :node-id="node.id"
        op-type="foreach"
        :params="node.data.params || {}"
        :input-columns="inputColumns"
        :right-columns="rightColumns"
        :columns-loading="columnsLoading"
        @update="onParams"
      />

      <div class="exportbar">
        <label>{{ $t('nodePanel.downloadLoopOutput') }}</label>
        <div class="exportbtns">
          <button @click="emit('export', 'csv')"><Download :size="14" /> CSV</button>
          <button @click="emit('export', 'xlsx')"><FileSpreadsheet :size="14" /> Excel</button>
        </div>
      </div>
    </template>

    <template v-else>
      <div class="row">
        <h3><Settings :size="15" /> {{ $t('nodePanel.operationTitle') }}</h3>
        <button v-if="canJoin" class="del join" :title="$t('flowSplice.remove')" :aria-label="$t('flowSplice.remove')" data-testid="node-join" @click="emit('join')"><FoldHorizontal :size="14" /></button>
        <button class="del" :title="$t('nodePanel.deleteNodeTitle')" @click="emit('delete')"><Trash2 :size="14" /></button>
      </div>

      <label>{{ $t('nodePanel.typeLabel') }}</label>
      <Select
        :model-value="node.data.opType"
        :options="typeOptions"
        @update:model-value="changeType"
      />
      <p v-if="nodeStats?.cacheHint" class="muted outhint cachehint"><RefreshCw :size="12" /> {{ nodeStats.cacheHint }}</p>

      <!-- how to connect it, while it is not: once it is, what counts is the kind of join -->
      <div v-if="node.data.opType === 'join' && !columnsLoading && !(inputColumns.length && rightColumns.length)" class="joinhelp">
        <strong class="joinhead"><Link2 :size="13" /> {{ $t('nodePanel.howToConnectJoinTitle') }}</strong>
        <ol>
          <li v-html="$t('nodePanel.joinStepTopLeft')" />
          <li v-html="$t('nodePanel.joinStepBottomLeft')" />
          <li v-html="$t('nodePanel.joinStepPickType')" />
        </ol>
      </div>

      <div v-if="node.data.opType === 'union'" class="joinhelp">
        <strong class="joinhead"><Link2 :size="13" /> {{ $t('nodePanel.howToConnectUnionTitle') }}</strong>
        <ol>
          <li v-html="$t('nodePanel.unionStepTopLeft')" />
          <li v-html="$t('nodePanel.unionStepBottomLeft')" />
          <li v-html="$t('nodePanel.unionStepChain')" />
        </ol>
      </div>

      <!-- a hypothesis test: its form is drawn from the catalogue of the tests -->
      <StatTestForm
        v-if="isStatNode"
        :node-id="node.id"
        :op-type="node.data.opType"
        :params="node.data.params || {}"
        :input-columns="inputColumns"
        :columns-loading="columnsLoading"
        :fetch-distinct="fetchDistinct"
        @update="onParams"
      />
      <ParamForm
        v-else
        :node-id="node.id"
        :op-type="node.data.opType"
        :params="node.data.params || {}"
        :input-columns="inputColumns"
        :right-columns="rightColumns"
        :columns-loading="columnsLoading"
        :placeholders="placeholders"
        :fetch-distinct="fetchDistinct"
        @update="onParams"
        @preview="emit('preview')"
      />

      <div class="exportbar">
        <label>{{ $t('nodePanel.downloadNodeData') }}</label>
        <div class="exportbtns">
          <button @click="emit('export', 'csv')"><Download :size="14" /> CSV</button>
          <button @click="emit('export', 'xlsx')"><FileSpreadsheet :size="14" /> Excel</button>
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.filtersbox { display: flex; flex-direction: column; gap: 6px; margin: 10px 0; padding: 8px 10px; border: 1px solid var(--border); border-radius: var(--radius-control); }
.filtersbox > label { display: inline-flex; align-items: center; gap: 5px; font-size: 12px; color: var(--muted); }
.filterrow { padding: 6px 8px; border: 1px solid var(--border-soft); border-radius: var(--radius-small); }
.filterrow.incomplete { border-style: dashed; }
.filterhead { display: flex; align-items: center; gap: 6px; font-size: 11px; text-transform: uppercase; letter-spacing: 0.04em; }
.filterhead .warn { margin-left: auto; text-transform: none; letter-spacing: 0; color: color-mix(in srgb, #fbbf24 var(--enc-text-mix), var(--text)); }
.filterhead .x { margin-left: auto; padding: 1px 4px; background: none; border: 0; color: var(--muted); cursor: pointer; }
.filterhead .warn + .x { margin-left: 0; }
.filterhead .x:hover { color: var(--danger, #f87171); }
.addfilter { align-self: flex-start; display: inline-flex; align-items: center; gap: 4px; padding: 3px 8px; font-size: 12px; }
.samplebox { display: flex; flex-direction: column; gap: 4px; margin: 10px 0; padding: 8px 10px; border: 1px dashed var(--border); border-radius: var(--radius-control); }
.samplebox > label { display: inline-flex; align-items: center; gap: 5px; font-size: 12px; color: var(--muted); }
.samplerow { display: flex; align-items: center; gap: 6px; }
.samplerow .samplenum { width: 110px; }
.nodepanel { padding: 12px; overflow-y: auto; height: 100%; display: flex; flex-direction: column; gap: 8px; }
h3 { margin: 0; display: inline-flex; align-items: center; gap: 6px; }
.joinhead { display: inline-flex; align-items: center; gap: 5px; }
label { font-size: 12px; color: var(--muted); }
.row { display: flex; align-items: center; justify-content: space-between; }
.del { padding: 2px 8px; }
.join { margin: 0 6px 0 auto; }
.mono { font-family: ui-monospace, monospace; font-size: 11px; word-break: break-all; }
.exportbar { margin-top: 10px; padding-top: 10px; border-top: 1px solid var(--border-soft); }
.dspick { margin-top: 10px; padding-top: 10px; border-top: 1px solid var(--border-soft); display: flex; flex-direction: column; gap: 5px; }
.dspick > label { display: inline-flex; align-items: center; gap: 5px; }
.outhint { font-size: 12px; margin: 2px 0 0; }
.retired { display: flex; gap: 6px; align-items: flex-start; font-size: 12px; line-height: 1.45; margin: 6px 0 2px; padding: 7px 9px; border-radius: var(--radius-control); border: 1px solid var(--border); background: var(--panel-2); color: var(--text); }
.retired svg { flex-shrink: 0; margin-top: 2px; color: var(--accent); }
.outhint code { font-size: 11px; }
.commenttext { font-family: inherit; }
.partchecks {
  display: flex;
  flex-direction: column;
  gap: 2px;
  max-height: 150px;
  overflow-y: auto;
}
.partchecks .chk { display: flex; align-items: center; gap: 6px; font-size: 13px; }
.partchecks .chk input { width: auto; }
.chk.ovw { display: flex; align-items: center; gap: 6px; font-size: 13px; margin-top: 8px; }
.chk.ovw input { width: auto; }
.phlist { margin: 8px 0 0; font-size: 12px; }
.phlist code {
  background: var(--panel-2);
  border: 1px solid var(--border);
  border-radius: 4px;
  padding: 0 5px;
  margin-right: 4px;
  font-size: 11px;
}
.dryrun {
  align-self: flex-start;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  margin-top: 10px;
  padding: 4px 10px;
  font-size: 12px;
}
.exportbtns { display: flex; gap: 6px; margin-top: 6px; }
.exportbtns button { flex: 1; }
.joinhelp {
  font-size: 12px;
  background: color-mix(in srgb, var(--accent) 8%, transparent);
  border: 1px solid var(--border);
  border-radius: var(--radius-small);
  padding: 8px 10px;
}
.joinhelp ol { margin: 6px 0 0; padding-left: 18px; }
.joinhelp li { margin: 3px 0; color: var(--muted); }
.tag {
  /* --on-accent, not #fff: on Dracula and Monokai the accent is light */
  background: var(--accent); color: var(--on-accent); border-radius: 4px; padding: 0 5px; font-size: 11px;
}
.tag.right { background: var(--accent-2); color: var(--on-accent-2); }
.lblrow { display: flex; align-items: center; gap: 6px; }
.keysfs { border: 0; margin: 0; padding: 0; min-width: 0; }
.keysfs legend { padding: 0; font-size: 12px; margin-bottom: 4px; }
</style>
