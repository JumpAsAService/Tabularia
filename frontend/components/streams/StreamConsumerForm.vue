<script setup lang="ts">
// The form of a stream consumer: one form makes it and edits it (docs/specs/stream-consumers.md,
// «Piece 6»). Name and description; the Kafka connection; the topic, from the connection's list
// or typed; the format (JSON; Avro shown, off); «Read a sample», which shows messages of the
// topic and proposes the columns they answer, corrected here in a table; «Batch and start»;
// the datasource's name, when made. The topic, the connection, the format and the columns are
// shown locked, with the reason, once the consumer has read or while it is on (the gateway
// refuses them then). An edit sends only what the person changed.
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowDown, ArrowUp, ChevronDown, ChevronRight, CircleAlert, FlaskConical, LoaderCircle, Lock, Plus, RefreshCw, Save, Trash2, X } from 'lucide-vue-next'
import { errMessage } from '~/composables/useApi'
import { useConnections, type ConnectionInfo } from '~/composables/useConnections'
import { useFolderPaths } from '~/composables/useFolderPaths'
import { useFormat } from '~/composables/useFormat'
import {
  STREAM_COLUMN_TYPES, STREAM_LIMITS, STREAM_SAMPLE_COUNT, addStreamColumn, createBody, draftDirty, draftOf, draftProblem, emptyDraft,
  kafkaConnections, localInputToMoment, rejectsName, momentToLocalInput, moveStreamColumn, patchBody, proposedColumns, removeStreamColumn, streamLock,
  useStreamConsumers, type StreamConsumer, type StreamDraft, type StreamSample, type StreamStart,
} from '~/composables/useStreamConsumers'
import Select from '~/components/ui/Select.vue'

const props = defineProps<{
  /** the consumer to edit; null makes a new one in `projectId` */
  consumer: StreamConsumer | null
  projectId: number | null
}>()
const emit = defineEmits<{
  (e: 'saved', c: StreamConsumer): void
  (e: 'cancel'): void
  (e: 'dirty', v: boolean): void
}>()

const { t } = useI18n()
const fmtx = useFormat()
const toast = useToast()
const api = useStreamConsumers()
const connApi = useConnections()
const folderPaths = useFolderPaths()

const draft = ref<StreamDraft>(props.consumer ? draftOf(props.consumer) : emptyDraft())
const lock = computed(() => streamLock(props.consumer))
const saving = ref(false)
const showBatch = ref(false)

// ── the connections: the Kafka ones this person may connect with ─────────────
const connections = ref<ConnectionInfo[]>([])
const connectionsFailed = ref('')
async function loadConnections() {
  try {
    connections.value = kafkaConnections(await connApi.list())
    // a new consumer with only one Kafka connection to choose from has chosen it
    if (!props.consumer && draft.value.connection_id == null && connections.value.length === 1) draft.value.connection_id = connections.value[0].id
  } catch (e) {
    connectionsFailed.value = errMessage(e)
  }
}
const connectionOptions = computed(() => {
  const opts = connections.value.map((c) => ({ value: c.id, label: c.name, hint: folderPaths.pathOf(c.project_id) ?? c.host, connType: 'kafka' }))
  // the connection the consumer reads through, when this person may not list it (or it is not Kafka any more): shown, as it is
  const c = props.consumer
  if (c && !opts.some((o) => o.value === c.connection.id)) opts.unshift({ value: c.connection.id, label: c.connection.name ?? t('streamConsumer.connectionUnreadable'), hint: '', connType: 'kafka' })
  return opts
})

// ── the topics ───────────────────────────────────────────────────────────────
const topics = ref<{ name: string; partitions: number }[]>([])
const topicsBusy = ref(false)
const topicsFailed = ref('')
let topicsFor = 0
async function loadTopics() {
  const id = draft.value.connection_id
  if (id == null || lock.value) return
  topicsBusy.value = true
  topicsFailed.value = ''
  const mine = ++topicsFor
  try {
    const got = await api.topics(id)
    if (mine === topicsFor) topics.value = got.topics
  } catch (e) {
    if (mine === topicsFor) {
      topics.value = []
      topicsFailed.value = errMessage(e)
    }
  } finally {
    if (mine === topicsFor) topicsBusy.value = false
  }
}
watch(() => draft.value.connection_id, () => {
  topics.value = []
  sample.value = null
  sampleFailed.value = ''
  loadTopics()
})
const partitionsOfTopic = computed(() => topics.value.find((x) => x.name === draft.value.topic.trim())?.partitions ?? null)

// ── the sample ───────────────────────────────────────────────────────────────
const sampleFrom = ref<'oldest' | 'newest'>('newest')
const sample = ref<StreamSample | null>(null)
const sampleBusy = ref(false)
const sampleFailed = ref('')
const proposal = computed(() => proposedColumns(sample.value))
const canSample = computed(() => draft.value.connection_id != null && !!draft.value.topic.trim() && !sampleBusy.value && !lock.value)
async function readSample() {
  if (!canSample.value) return
  sampleBusy.value = true
  sampleFailed.value = ''
  try {
    const got = await api.sample(draft.value.connection_id!, draft.value.topic.trim(), sampleFrom.value, STREAM_SAMPLE_COUNT)
    sample.value = got
    // the first proposal fills an empty table; later ones wait for the person's word
    if (!draft.value.columns.length && got.columns.length) draft.value.columns = proposedColumns(got)
  } catch (e) {
    sample.value = null
    sampleFailed.value = errMessage(e)
  } finally {
    sampleBusy.value = false
  }
}
function useProposal() {
  draft.value.columns = proposal.value.map((c) => ({ ...c }))
}
const proposalDiffers = computed(() => !!proposal.value.length && JSON.stringify(proposal.value) !== JSON.stringify(draft.value.columns))
function shorten(s: string, n = 160): string {
  return s.length > n ? `${s.slice(0, n)}…` : s
}

// ── the columns ──────────────────────────────────────────────────────────────
const typeOptions = STREAM_COLUMN_TYPES.map((v) => ({ value: v, label: v }))
function addColumn() { draft.value.columns = addStreamColumn(draft.value.columns) }
function removeColumn(i: number) { draft.value.columns = removeStreamColumn(draft.value.columns, i) }
function moveColumn(i: number, by: -1 | 1) { draft.value.columns = moveStreamColumn(draft.value.columns, i, by) }

// ── the settings ─────────────────────────────────────────────────────────────
const startOptions = computed<{ value: StreamStart; label: string }[]>(() => [
  { value: 'earliest', label: t('streamConsumer.startEarliest') },
  { value: 'latest', label: t('streamConsumer.startLatest') },
  { value: 'time', label: t('streamConsumer.startTime') },
])
const startAtLocal = computed({
  get: () => momentToLocalInput(draft.value.settings.start_at),
  set: (v: string) => { draft.value.settings.start_at = localInputToMoment(v) },
})
function setStart(v: StreamStart) {
  draft.value.settings.start = v
  if (v === 'time' && !draft.value.settings.start_at) draft.value.settings.start_at = localInputToMoment(momentToLocalInput(new Date().toISOString()))
}

// ── saving ───────────────────────────────────────────────────────────────────
const problem = computed(() => {
  const p = draftProblem(draft.value, lock.value)
  return p ? t(`streamConsumer.problem_${p.key}`, p.values ?? {}) : ''
})
const dirty = computed(() => draftDirty(props.consumer, draft.value))
watch(dirty, (v) => emit('dirty', v && !saving.value), { immediate: true })

async function save() {
  if (saving.value) return
  if (problem.value) {
    toast.error(problem.value)
    return
  }
  saving.value = true
  try {
    let out: StreamConsumer
    if (props.consumer) {
      const body = patchBody(props.consumer, draft.value)
      out = Object.keys(body).length ? await api.update(props.consumer.id, body) : props.consumer
      toast.success(t('streamConsumer.saved', { name: out.name }))
    } else if (props.projectId != null) {
      out = await api.create(props.projectId, createBody(draft.value))
      toast.success(t('streamConsumer.created', { name: out.name }))
    } else {
      return
    }
    emit('dirty', false)
    emit('saved', out)
  } catch (e) {
    toast.error(errMessage(e))
  } finally {
    saving.value = false
  }
}

onMounted(() => {
  folderPaths.load()
  loadConnections().then(loadTopics)
})
</script>

<template>
  <form class="scf" novalidate @submit.prevent="save">
    <div class="card">
      <h2>{{ $t('streamConsumer.formAbout') }}</h2>
      <label class="field">
        <span>{{ $t('streamConsumer.nameLabel') }}</span>
        <input v-model="draft.name" type="text" maxlength="200" :placeholder="$t('streamConsumer.namePlaceholder')" />
      </label>
      <label class="field">
        <span>{{ $t('streamConsumer.descriptionLabel') }}</span>
        <textarea v-model="draft.description" rows="2" maxlength="2000" :placeholder="$t('streamConsumer.descriptionPlaceholder')" />
      </label>
      <label v-if="!consumer" class="field">
        <span>{{ $t('streamConsumer.datasourceNameLabel') }}</span>
        <input v-model="draft.datasource_name" type="text" maxlength="200" :placeholder="draft.name || $t('streamConsumer.namePlaceholder')" />
        <span class="muted small">{{ $t('streamConsumer.datasourceNameHelp') }}</span>
        <span class="muted small" data-rejects>{{ $t('streamConsumer.rejectsHelp', { name: rejectsName(draft.datasource_name, draft.name || $t('streamConsumer.namePlaceholder')) }) }}</span>
      </label>
    </div>

    <div class="card">
      <h2>{{ $t('streamConsumer.formSource') }}</h2>
      <p v-if="lock" class="note small" role="note" data-lock>
        <Lock :size="14" /> {{ $t(lock === 'active' ? 'streamConsumer.lockedActive' : 'streamConsumer.lockedRead') }}
      </p>

      <div class="field">
        <span id="scf-conn">{{ $t('streamConsumer.connectionLabel') }}</span>
        <Select v-model="draft.connection_id" :options="connectionOptions" :disabled="!!lock" :placeholder="$t('streamConsumer.connectionPlaceholder')"
                aria-labelledby="scf-conn" :aria-label="$t('streamConsumer.connectionLabel')" />
        <span v-if="connectionsFailed" class="err small" role="alert">{{ connectionsFailed }}</span>
        <span v-else-if="!connectionOptions.length" class="muted small">{{ $t('streamConsumer.noKafkaConnection') }}</span>
      </div>

      <div class="field">
        <label for="scf-topic">{{ $t('streamConsumer.topicLabel') }}</label>
        <div class="line">
          <input id="scf-topic" v-model="draft.topic" type="text" class="mono" maxlength="249" list="scf-topics" autocomplete="off" spellcheck="false"
                 :readonly="!!lock" :placeholder="$t('streamConsumer.topicPlaceholder')" />
          <button v-if="!lock" type="button" class="mini" :disabled="draft.connection_id == null || topicsBusy" :title="$t('streamConsumer.topicsRefresh')"
                  :aria-label="$t('streamConsumer.topicsRefresh')" @click="loadTopics">
            <LoaderCircle v-if="topicsBusy" :size="13" class="spin" /><RefreshCw v-else :size="13" />
          </button>
        </div>
        <datalist id="scf-topics"><option v-for="x in topics" :key="x.name" :value="x.name" /></datalist>
        <span v-if="topicsFailed" class="muted small">{{ $t('streamConsumer.topicsFailed', { reason: topicsFailed }) }}</span>
        <span v-else-if="partitionsOfTopic != null" class="muted small">{{ $t('streamConsumer.topicPartitions', { n: partitionsOfTopic }, partitionsOfTopic) }}</span>
        <span v-else-if="topics.length" class="muted small">{{ $t('streamConsumer.topicsFound', { n: topics.length }, topics.length) }}</span>
      </div>

      <div class="field">
        <span id="scf-format">{{ $t('streamConsumer.formatLabel') }}</span>
        <div class="seg" role="radiogroup" aria-labelledby="scf-format">
          <button type="button" role="radio" :aria-checked="draft.format === 'json'" :class="{ on: draft.format === 'json' }" :disabled="!!lock">JSON</button>
          <button type="button" role="radio" aria-checked="false" disabled :title="$t('streamConsumer.avroSoon')">
            Avro <span class="muted small">{{ $t('streamConsumer.avroSoon') }}</span>
          </button>
        </div>
      </div>
    </div>

    <div class="card">
      <h2>{{ $t('streamConsumer.columnsTitle') }} <span class="muted small">{{ draft.columns.length }}</span></h2>
      <p class="muted small help">{{ $t('streamConsumer.columnsHelp') }}</p>

      <div v-if="!lock" class="sample-bar">
        <div class="seg" role="radiogroup" :aria-label="$t('streamConsumer.sampleFrom')">
          <button type="button" role="radio" :aria-checked="sampleFrom === 'newest'" :class="{ on: sampleFrom === 'newest' }" @click="sampleFrom = 'newest'">{{ $t('streamConsumer.sampleNewest') }}</button>
          <button type="button" role="radio" :aria-checked="sampleFrom === 'oldest'" :class="{ on: sampleFrom === 'oldest' }" @click="sampleFrom = 'oldest'">{{ $t('streamConsumer.sampleOldest') }}</button>
        </div>
        <button type="button" :disabled="!canSample" @click="readSample">
          <LoaderCircle v-if="sampleBusy" :size="14" class="spin" /><FlaskConical v-else :size="14" /> {{ $t('streamConsumer.readSample') }}
        </button>
        <span class="muted small">{{ $t('streamConsumer.sampleCount', { n: STREAM_SAMPLE_COUNT }, STREAM_SAMPLE_COUNT) }}</span>
      </div>
      <p v-if="sampleFailed" class="err small" role="alert"><CircleAlert :size="13" /> {{ sampleFailed }}</p>

      <template v-if="sample && !lock">
        <p v-if="!sample.messages.length" class="note small" role="status">{{ $t('streamConsumer.sampleEmpty') }}</p>
        <template v-else>
          <p v-if="!sample.any_json" class="note warn small" role="status"><CircleAlert :size="14" /> {{ $t('streamConsumer.sampleNoJson') }}</p>
          <p v-else-if="proposalDiffers" class="note small" role="status">
            {{ $t('streamConsumer.proposalLead', { n: proposal.length }, proposal.length) }}
            <button type="button" class="mini" @click="useProposal">{{ $t('streamConsumer.proposalUse') }}</button>
          </p>
          <div class="msgs" role="region" :aria-label="$t('streamConsumer.sampleMessages', { n: sample.messages.length }, sample.messages.length)" tabindex="0">
            <table>
              <thead>
                <tr><th>{{ $t('streamConsumer.msgPartition') }}</th><th>{{ $t('streamConsumer.msgOffset') }}</th><th>{{ $t('streamConsumer.msgTime') }}</th><th>{{ $t('streamConsumer.msgKey') }}</th><th>{{ $t('streamConsumer.msgValue') }}</th></tr>
              </thead>
              <tbody>
                <tr v-for="m in sample.messages" :key="`${m.partition}:${m.offset}`" :class="{ notjson: !m.json }">
                  <td class="num">{{ m.partition }}</td>
                  <td class="num">{{ m.offset }}</td>
                  <td class="nowrap">{{ fmtx.dateTime(m.timestamp) }}</td>
                  <td class="mono">{{ m.key ?? '' }}</td>
                  <td class="mono val" :title="m.truncated ? $t('streamConsumer.msgTruncated') : undefined">{{ shorten(m.value) }}<span v-if="!m.json" class="muted"> · {{ $t('streamConsumer.msgNotJson') }}</span></td>
                </tr>
              </tbody>
            </table>
          </div>
        </template>
      </template>

      <table v-if="draft.columns.length" class="cols">
        <thead>
          <tr>
            <th>{{ $t('streamConsumer.colName') }}</th><th>{{ $t('streamConsumer.colType') }}</th><th>{{ $t('streamConsumer.colPath') }}</th><th class="sr-only">{{ $t('streamConsumer.colActions') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="(c, i) in draft.columns" :key="i">
            <td><input v-model="c.name" type="text" class="mono" maxlength="128" :readonly="!!lock" :aria-label="$t('streamConsumer.colNameOf', { n: i + 1 })" /></td>
            <td><Select v-model="c.type" :options="typeOptions" :disabled="!!lock" :aria-label="$t('streamConsumer.colTypeOf', { name: c.name || i + 1 })" /></td>
            <td><input v-model="c.path" type="text" class="mono" :readonly="!!lock" :placeholder="c.name" :aria-label="$t('streamConsumer.colPathOf', { name: c.name || i + 1 })" /></td>
            <td class="acts">
              <template v-if="!lock">
                <button type="button" class="mini" :disabled="i === 0" :aria-label="$t('streamConsumer.colUp', { name: c.name || i + 1 })" :title="$t('streamConsumer.colUp', { name: c.name || i + 1 })" @click="moveColumn(i, -1)"><ArrowUp :size="12" /></button>
                <button type="button" class="mini" :disabled="i === draft.columns.length - 1" :aria-label="$t('streamConsumer.colDown', { name: c.name || i + 1 })" :title="$t('streamConsumer.colDown', { name: c.name || i + 1 })" @click="moveColumn(i, 1)"><ArrowDown :size="12" /></button>
                <button type="button" class="mini danger" :aria-label="$t('streamConsumer.colRemove', { name: c.name || i + 1 })" :title="$t('streamConsumer.colRemove', { name: c.name || i + 1 })" @click="removeColumn(i)"><Trash2 :size="12" /></button>
              </template>
            </td>
          </tr>
        </tbody>
      </table>
      <p v-else class="muted small">{{ $t('streamConsumer.noColumns') }}</p>
      <button v-if="!lock" type="button" class="add" @click="addColumn"><Plus :size="14" /> {{ $t('streamConsumer.colAdd') }}</button>
    </div>

    <div class="card">
      <h2>
        <button type="button" class="fold" :aria-expanded="showBatch" aria-controls="scf-batch" @click="showBatch = !showBatch">
          <ChevronDown v-if="showBatch" :size="14" /><ChevronRight v-else :size="14" /> {{ $t('streamConsumer.batchTitle') }}
        </button>
      </h2>
      <p v-if="!showBatch" class="muted small help">{{ $t('streamConsumer.batchSummary', { rows: fmtx.count(draft.settings.batch_rows), seconds: draft.settings.batch_seconds }) }}</p>
      <div v-show="showBatch" id="scf-batch" class="batch">
        <div class="row2">
          <label class="field">
            <span>{{ $t('streamConsumer.batchRows') }}</span>
            <input v-model.number="draft.settings.batch_rows" type="number" :min="STREAM_LIMITS.rowsMin" :max="STREAM_LIMITS.rowsMax" step="1" />
            <span class="muted small">{{ $t('streamConsumer.batchRowsHelp', { min: fmtx.count(STREAM_LIMITS.rowsMin), max: fmtx.count(STREAM_LIMITS.rowsMax) }) }}</span>
          </label>
          <label class="field">
            <span>{{ $t('streamConsumer.batchSeconds') }}</span>
            <input v-model.number="draft.settings.batch_seconds" type="number" :min="STREAM_LIMITS.secondsMin" :max="STREAM_LIMITS.secondsMax" step="1" />
            <span class="muted small">{{ $t('streamConsumer.batchSecondsHelp', { min: STREAM_LIMITS.secondsMin, max: fmtx.count(STREAM_LIMITS.secondsMax) }) }}</span>
          </label>
        </div>
        <div class="row2">
          <label class="field">
            <span>{{ $t('streamConsumer.mergeParts') }}</span>
            <input v-model.number="draft.settings.merge_parts" type="number" :min="STREAM_LIMITS.mergePartsMin" :max="STREAM_LIMITS.mergePartsMax" step="1" />
            <span class="muted small">{{ $t('streamConsumer.mergePartsHelp', { min: STREAM_LIMITS.mergePartsMin, max: STREAM_LIMITS.mergePartsMax }) }}</span>
          </label>
          <label class="field">
            <span>{{ $t('streamConsumer.mergeBelow') }}</span>
            <input v-model.number="draft.settings.merge_below_mb" type="number" :min="STREAM_LIMITS.mergeBelowMin" :max="STREAM_LIMITS.mergeBelowMax" step="1" />
            <span class="muted small">{{ $t('streamConsumer.mergeBelowHelp', { min: STREAM_LIMITS.mergeBelowMin, max: fmtx.count(STREAM_LIMITS.mergeBelowMax) }) }}</span>
          </label>
        </div>
        <p class="muted small help">{{ $t('streamConsumer.mergeExplain') }}</p>
        <div class="field">
          <span id="scf-start">{{ $t('streamConsumer.startLabel') }}</span>
          <div class="seg" role="radiogroup" aria-labelledby="scf-start">
            <button v-for="o in startOptions" :key="o.value" type="button" role="radio" :aria-checked="draft.settings.start === o.value"
                    :class="{ on: draft.settings.start === o.value }" @click="setStart(o.value)">{{ o.label }}</button>
          </div>
          <input v-if="draft.settings.start === 'time'" v-model="startAtLocal" type="datetime-local" class="when" :aria-label="$t('streamConsumer.startTime')" />
          <span class="muted small">{{ $t('streamConsumer.startHelp') }}</span>
        </div>
      </div>
    </div>

    <p v-if="problem" class="note warn small" role="status"><CircleAlert :size="14" /> {{ problem }}</p>
    <div class="acts-bar">
      <button type="submit" class="primary" :disabled="saving || (!!consumer && !dirty)">
        <LoaderCircle v-if="saving" :size="14" class="spin" /><Save v-else :size="14" />
        {{ consumer ? $t('streamConsumer.save') : $t('streamConsumer.create') }}
      </button>
      <button type="button" :disabled="saving" @click="emit('cancel')"><X :size="14" /> {{ $t('streamConsumer.cancel') }}</button>
    </div>
  </form>
</template>

<style scoped>
.scf { display: flex; flex-direction: column; gap: 12px; min-width: 0; }
.card { border: 1px solid var(--border-soft); border-radius: var(--radius); padding: 12px 14px; background: var(--panel); display: flex; flex-direction: column; gap: 10px; min-width: 0; }
.card h2 { margin: 0; font-size: 13.5px; display: flex; align-items: center; gap: 7px; flex-wrap: wrap; }
.note { margin: 0; padding: 8px 10px; border-radius: var(--radius-control); background: var(--bg-soft); border: 1px solid var(--border); display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.note.warn { border-color: color-mix(in srgb, var(--warning) 45%, var(--border)); }
.note svg { flex: none; }
.field { display: flex; flex-direction: column; gap: 5px; font-size: 12px; color: var(--muted); min-width: 0; border: 0; padding: 0; margin: 0; }
.field input, .field textarea { font: inherit; color: var(--text); }
.field input[readonly] { background: var(--panel-2); }
.field textarea { resize: vertical; }
.small { font-size: 12px; }
.help { margin: 0; line-height: 1.45; }
.err { color: var(--danger); margin: 0; display: flex; gap: 6px; align-items: center; }
.mono { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; }
.line { display: flex; gap: 6px; align-items: center; }
.line input { flex: 1; min-width: 0; }
.seg { display: inline-flex; align-self: flex-start; border: 1px solid var(--border); border-radius: 7px; overflow: hidden; max-width: 100%; }
.seg button { padding: 5px 11px; background: var(--panel-2); color: var(--muted); border: none; border-right: 1px solid var(--border); border-radius: 0; font-size: 13px; box-shadow: none; white-space: nowrap; flex-shrink: 0; }
.seg button:last-child { border-right: none; }
.seg button:focus-visible { outline-offset: -2px; }
.seg button.on { background-image: linear-gradient(var(--tint-accent), var(--tint-accent)); color: var(--accent-hi); box-shadow: inset 0 0 0 1px var(--accent); }
.seg button:disabled { cursor: not-allowed; opacity: 0.65; }
.sample-bar { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.sample-bar button { display: inline-flex; align-items: center; gap: 6px; white-space: nowrap; flex-shrink: 0; }
.msgs { overflow: auto; max-height: 260px; border: 1px solid var(--border-soft); border-radius: var(--radius-control); }
.msgs table { width: 100%; border-collapse: collapse; font-size: 12px; }
.msgs th { position: sticky; top: 0; background: var(--panel-2); text-align: left; font-weight: 500; color: var(--muted); padding: 4px 8px; border-bottom: 1px solid var(--border-soft); white-space: nowrap; }
.msgs td { padding: 3px 8px; border-bottom: 1px solid var(--border-soft); vertical-align: top; }
.msgs td.val { overflow-wrap: anywhere; min-width: 220px; }
.msgs tr.notjson td { opacity: 0.75; }
.num { font-variant-numeric: tabular-nums; text-align: right; }
.nowrap { white-space: nowrap; }
.cols { width: 100%; border-collapse: collapse; font-size: 12.5px; }
.cols th { text-align: left; font-weight: 500; color: var(--muted); font-size: 11.5px; padding: 4px 6px; border-bottom: 1px solid var(--border-soft); }
.cols td { padding: 3px 6px; border-bottom: 1px solid var(--border-soft); vertical-align: middle; }
.cols td input { width: 100%; min-width: 80px; }
.cols td:nth-child(2) { min-width: 130px; }
.cols .acts { white-space: nowrap; text-align: right; }
.cols .acts button { margin-left: 3px; }
.add { display: inline-flex; align-items: center; gap: 6px; align-self: flex-start; white-space: nowrap; flex-shrink: 0; }
.mini { display: inline-flex; align-items: center; gap: 4px; white-space: nowrap; flex-shrink: 0; }
.fold { display: inline-flex; align-items: center; gap: 6px; border: 0; background: none; box-shadow: none; padding: 0; font: inherit; font-weight: 600; color: var(--text); min-height: 0; }
.batch { display: flex; flex-direction: column; gap: 10px; }
.row2 { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
.when { align-self: flex-start; }
.acts-bar { display: flex; gap: 8px; align-items: center; }
.acts-bar button { display: inline-flex; align-items: center; gap: 6px; white-space: nowrap; flex-shrink: 0; }
@media (max-width: 720px) {
  .row2 { grid-template-columns: 1fr; }
}
</style>
