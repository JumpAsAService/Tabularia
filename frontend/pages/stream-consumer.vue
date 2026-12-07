<script setup lang="ts">
// A stream consumer: a Kafka topic read into a datasource by a pod of its own on Kubernetes
// (docs/specs/stream-consumers.md, «Piece 6»). The state with Start and Stop (whoever may run
// it), Edit (whoever may edit it) and Delete (into the trash); what the pod reports; the
// totals, the datasource it feeds and the offsets; the latest starts, stops, failures and
// recoveries. A consumer that is on and whose pod has said nothing for two minutes says so.
// Read again every 10 seconds while the page is in view.
//
// /stream-consumer?id=N opens a consumer; /stream-consumer?project=P starts a new one in folder P.
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { onBeforeRouteLeave } from 'vue-router'
import { CircleAlert, LoaderCircle, Pencil, Play, RadioReceiver, Square, Trash2 } from 'lucide-vue-next'
import { errMessage } from '~/composables/useApi'
import { useFolderPaths } from '~/composables/useFolderPaths'
import { useFormat } from '~/composables/useFormat'
import { useTrashDays } from '~/composables/useTrash'
import {
  awaitingFirstReport, podSilentSince, startBlocker, useStreamConsumers, type StreamEvent, type StreamConsumer,
} from '~/composables/useStreamConsumers'
import StreamConsumerForm from '~/components/streams/StreamConsumerForm.vue'
import StreamEventRows from '~/components/streams/StreamEventRows.vue'
import StreamPodStatus from '~/components/streams/StreamPodStatus.vue'
import SkeletonRows from '~/components/ui/SkeletonRows.vue'

const { t } = useI18n()
const { confirmAction } = useConfirm()
const fmtx = useFormat()
const toast = useToast()
const route = useRoute()
const api = useStreamConsumers()
const folderPaths = useFolderPaths()
const trashDays = useTrashDays()

const consumerId = ref<number | null>(Number(route.query.id) || null)
const projectId = ref<number | null>(Number(route.query.project) || null)
const detail = ref<StreamConsumer | null>(null)
const events = ref<StreamEvent[]>([])
const loading = ref(true)
const loadError = ref('')
const editing = ref(false)
const formDirty = ref(false)
const switching = ref(false)
const deleting = ref(false)

const creating = computed(() => consumerId.value == null)
const folderPath = computed(() => folderPaths.pathOf(detail.value?.project_id ?? projectId.value) ?? '')
const blocker = computed(() => (detail.value ? startBlocker(detail.value) : ''))
// «now» moves with the reads, so a pod gone quiet is noticed without a new answer
const now = ref(Date.now())
const silentSince = computed(() => (detail.value ? podSilentSince(detail.value, now.value) : null))
const waitingFirst = computed(() => !!detail.value && awaitingFirstReport(detail.value))

// ── load, and read again ─────────────────────────────────────────────────────
async function loadEvents() {
  if (consumerId.value == null) return
  try { events.value = await api.events(consumerId.value, 10) } catch { /* the list is a help: the page stands without it */ }
}

async function load(quiet = false) {
  if (consumerId.value == null) {
    detail.value = null
    loading.value = false
    return
  }
  if (!quiet) loading.value = true
  try {
    const got = await api.get(consumerId.value)
    now.value = Date.now()
    // a form is open on what was read before: it is not pulled from under the person
    if (!editing.value || !detail.value) detail.value = got
    loadError.value = ''
    await loadEvents()
  } catch (e) {
    if (!quiet || !detail.value) loadError.value = errMessage(e)
  } finally {
    loading.value = false
  }
}

let timer: ReturnType<typeof setTimeout> | null = null
let alive = true
function schedule() {
  if (timer) clearTimeout(timer)
  if (!alive) return
  timer = setTimeout(async () => {
    if (document.visibilityState === 'visible' && !editing.value && !switching.value) await load(true)
    schedule()
  }, 10_000)
}
function onVisible() {
  if (document.visibilityState === 'visible' && !editing.value) load(true)
}

// ── actions ──────────────────────────────────────────────────────────────────
async function setRunning(on: boolean) {
  if (!detail.value || switching.value) return
  switching.value = true
  try {
    detail.value = on ? await api.start(detail.value.id) : await api.stop(detail.value.id)
    toast.success(t(on ? 'streamConsumer.started' : 'streamConsumer.stopped', { name: detail.value.name }))
    await loadEvents()
  } catch (e) {
    toast.error(errMessage(e))
    await load(true)
  } finally {
    switching.value = false
  }
}

async function remove() {
  const c = detail.value
  if (!c || deleting.value) return
  const ask = t('streamConsumer.deleteConfirm', { name: c.name })
  const note = trashDays.value > 0 ? ` ${t('trash.deleteNote', { n: trashDays.value }, trashDays.value)}` : ''
  if (!(await confirmAction(ask + note, 'delete'))) return
  deleting.value = true
  try {
    await api.remove(c.id)
    toast.success(t('streamConsumer.deleted', { name: c.name }))
    formDirty.value = false
    navigateTo(`/explore?folder=${c.project_id}`)
  } catch (e) {
    toast.error(errMessage(e))
  } finally {
    deleting.value = false
  }
}

function saved(c: StreamConsumer) {
  editing.value = false
  formDirty.value = false
  detail.value = c
  if (consumerId.value == null) {
    consumerId.value = c.id
    navigateTo(`/stream-consumer?id=${c.id}`, { replace: true })
    loadEvents()
    schedule()
  } else {
    load(true)
  }
}

function cancelForm() {
  if (creating.value) navigateTo(projectId.value != null ? `/explore?folder=${projectId.value}` : '/explore')
  else editing.value = false
}

// ── leaving with an unsaved form ─────────────────────────────────────────────
const guard = () => (editing.value || creating.value) && formDirty.value
function onBeforeUnload(e: BeforeUnloadEvent) {
  if (guard()) e.preventDefault()
}
onBeforeRouteLeave(async () => !guard() || await confirmAction(t('streamConsumer.leaveConfirm'), 'leave'))

onMounted(() => {
  window.addEventListener('beforeunload', onBeforeUnload)
  document.addEventListener('visibilitychange', onVisible)
  folderPaths.load()
  load().then(schedule)
})
onUnmounted(() => {
  alive = false
  if (timer) clearTimeout(timer)
  window.removeEventListener('beforeunload', onBeforeUnload)
  document.removeEventListener('visibilitychange', onVisible)
})
watch(() => route.query.id, (id) => {
  const next = Number(id) || null
  if (next === consumerId.value) return // a consumer just made took its address
  consumerId.value = next
  detail.value = null
  events.value = []
  editing.value = false
  load()
})
</script>

<template>
  <AppShell>
    <div class="sc">
      <div class="page-head">
        <h1>
          <RadioReceiver :size="18" aria-hidden="true" />
          <span class="title">{{ detail?.name ?? $t('streamConsumer.newTitle') }}</span>
        </h1>
        <span v-if="folderPath" class="where muted">{{ $t('streamConsumer.inFolder', { path: folderPath }) }}</span>
        <div v-if="detail && !editing" class="head-actions">
          <span class="tag" :class="['st', detail.state]" data-state>{{ $t(`streamConsumer.state_${detail.state}`) }}</span>
          <template v-if="detail.can_run">
            <button v-if="detail.state !== 'active'" type="button" :disabled="switching || !!blocker" :title="blocker ? $t('streamConsumer.cannotStartKubernetes') : undefined" @click="setRunning(true)">
              <LoaderCircle v-if="switching" :size="14" class="spin" /><Play v-else :size="14" /> {{ $t('streamConsumer.start') }}
            </button>
            <button v-else type="button" :disabled="switching" @click="setRunning(false)">
              <LoaderCircle v-if="switching" :size="14" class="spin" /><Square v-else :size="14" /> {{ $t('streamConsumer.stop') }}
            </button>
          </template>
          <button v-if="detail.can_edit" type="button" @click="editing = true"><Pencil :size="14" /> {{ $t('streamConsumer.edit') }}</button>
          <button v-if="detail.can_edit" type="button" class="danger" :disabled="deleting" @click="remove"><Trash2 :size="14" /> {{ $t('streamConsumer.delete') }}</button>
        </div>
      </div>

      <p v-if="loadError" class="err" role="alert">{{ loadError }}</p>
      <SkeletonRows v-else-if="loading" :rows="5" />

      <StreamConsumerForm v-else-if="creating" :consumer="null" :project-id="projectId" @saved="saved" @cancel="cancelForm" @dirty="formDirty = $event" />

      <template v-else-if="detail">
        <StreamConsumerForm v-if="editing" :consumer="detail" :project-id="detail.project_id" @saved="saved" @cancel="cancelForm" @dirty="formDirty = $event" />

        <div v-else class="work">
          <section class="main">
            <p v-if="silentSince" class="note warn" role="status" data-silent>
              <CircleAlert :size="14" /> {{ $t('streamConsumer.silent', { when: fmtx.dateTime(silentSince), ago: fmtx.ago(silentSince) }) }}
            </p>
            <p v-else-if="waitingFirst" class="note small" role="status">{{ $t('streamConsumer.podWaiting') }}</p>
            <p v-if="blocker && detail.state !== 'active'" class="note small" role="status" data-kubernetes>
              <CircleAlert :size="14" /> {{ $t('streamConsumer.noKubernetes') }}
            </p>
            <p v-if="!detail.can_edit && !detail.can_run" class="note small" role="note">{{ $t('streamConsumer.readOnly') }}</p>
            <p v-if="detail.description" class="desc">{{ detail.description }}</p>

            <StreamPodStatus :consumer="detail" />
          </section>

          <aside class="side">
            <section class="card" :aria-label="$t('streamConsumer.definition')">
              <h2>{{ $t('streamConsumer.definition') }}</h2>
              <dl class="kv">
                <div><dt>{{ $t('streamConsumer.connectionLabel') }}</dt><dd>{{ detail.connection.name ?? $t('streamConsumer.connectionUnreadable') }}</dd></div>
                <div><dt>{{ $t('streamConsumer.topicLabel') }}</dt><dd class="mono">{{ detail.topic }}</dd></div>
                <div><dt>{{ $t('streamConsumer.formatLabel') }}</dt><dd>{{ detail.format.toUpperCase() }}</dd></div>
                <div><dt>{{ $t('streamConsumer.batchTitle') }}</dt>
                  <dd>{{ $t('streamConsumer.batchSummary', { rows: fmtx.count(detail.settings.batch_rows), seconds: detail.settings.batch_seconds }) }}</dd></div>
                <div><dt>{{ $t('streamConsumer.startLabel') }}</dt>
                  <dd>{{ detail.settings.start === 'time' && detail.settings.start_at ? $t('streamConsumer.startFrom', { when: fmtx.dateTime(detail.settings.start_at) }) : $t(detail.settings.start === 'latest' ? 'streamConsumer.startLatest' : 'streamConsumer.startEarliest') }}</dd></div>
                <div v-if="detail.creator"><dt>{{ $t('streamConsumer.creator') }}</dt><dd>{{ detail.creator.full_name || detail.creator.email }}</dd></div>
              </dl>
              <table class="tbl">
                <thead><tr><th>{{ $t('streamConsumer.colName') }}</th><th>{{ $t('streamConsumer.colType') }}</th><th>{{ $t('streamConsumer.colPath') }}</th></tr></thead>
                <tbody>
                  <tr v-for="c in detail.columns" :key="c.name">
                    <td class="mono">{{ c.name }}</td><td class="muted">{{ c.type }}</td><td class="mono muted">{{ c.path || c.name }}</td>
                  </tr>
                </tbody>
              </table>
            </section>

            <section class="card" :aria-label="$t('streamConsumer.eventsTitle')">
              <h2>{{ $t('streamConsumer.eventsTitle') }}</h2>
              <p v-if="!events.length" class="muted small">{{ $t('streamConsumer.eventsNoneOwn') }}</p>
              <StreamEventRows v-else :events="events" :show-consumer="false" />
              <NuxtLink class="link small" :to="`/runs?view=streams`">{{ $t('streamConsumer.eventsAllLink') }}</NuxtLink>
            </section>
          </aside>
        </div>
      </template>
    </div>
  </AppShell>
</template>

<style scoped>
.sc { display: flex; flex-direction: column; gap: 12px; min-height: 0; }
.page-head { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; }
.page-head h1 { flex: 0 1 380px; min-width: 0; display: flex; align-items: center; gap: 8px; }
.title { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; min-width: 0; }
.where { font-size: 12.5px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; min-width: 0; flex: 1; }
.head-actions { display: flex; align-items: center; gap: 8px; margin-left: auto; flex-shrink: 0; }
.head-actions button { display: inline-flex; align-items: center; gap: 6px; white-space: nowrap; flex-shrink: 0; }
.tag {
  font-size: 10px; text-transform: uppercase; letter-spacing: 0.04em; padding: 1px 7px; white-space: nowrap;
  border-radius: var(--radius-control); background: var(--panel-2); border: 1px solid var(--border); color: var(--muted);
}
.tag.st.active { color: var(--accent-2); border-color: color-mix(in srgb, var(--accent-2) 45%, var(--border)); }
.tag.st.paused { color: var(--warning); border-color: color-mix(in srgb, var(--warning) 45%, var(--border)); }
.err { color: var(--danger); }
.work { display: grid; grid-template-columns: minmax(0, 1fr) 380px; gap: 16px; align-items: start; }
.main, .side { display: flex; flex-direction: column; gap: 12px; min-width: 0; }
.card { border: 1px solid var(--border-soft); border-radius: var(--radius); padding: 12px 14px; background: var(--panel); display: flex; flex-direction: column; gap: 10px; min-width: 0; }
.card h2 { margin: 0; font-size: 13.5px; }
.note { margin: 0; padding: 8px 10px; border-radius: var(--radius-control); background: var(--bg-soft); border: 1px solid var(--border); display: flex; gap: 8px; align-items: flex-start; }
.note.warn { border-color: color-mix(in srgb, var(--warning) 55%, var(--border)); }
.note svg { flex: none; margin-top: 2px; }
.desc { margin: 0; color: var(--muted); font-size: 13px; overflow-wrap: anywhere; }
.small { font-size: 12px; }
.mono { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; }
.kv { display: grid; grid-template-columns: 1fr; gap: 8px; margin: 0; }
.kv > div { min-width: 0; }
.kv dt { font-size: 12px; color: var(--muted); }
.kv dd { margin: 2px 0 0; font-size: 13px; overflow-wrap: anywhere; }
.tbl { width: 100%; border-collapse: collapse; font-size: 12.5px; }
.tbl th { text-align: left; font-weight: 500; color: var(--muted); font-size: 11.5px; padding: 4px 6px; border-bottom: 1px solid var(--border-soft); }
.tbl td { padding: 3px 6px; border-bottom: 1px solid var(--border-soft); overflow-wrap: anywhere; }
.link { color: var(--accent-hi); text-decoration: none; font-weight: 500; align-self: flex-start; }
.link:hover { text-decoration: underline; }
@media (max-width: 900px) {
  .work { grid-template-columns: minmax(0, 1fr); }
  .head-actions { flex: 1 1 100%; margin-left: 0; overflow-x: auto; }
}
</style>
