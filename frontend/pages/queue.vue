<script setup lang="ts">
// Queue: near-real-time state of the Celery workers and the jobs — running and waiting —
// with the possibility to STOP a running job. The number of workers is dynamic (in
// production it may differ): we show those online at that moment. Polling every 2s; no
// websocket.
import { computed, onMounted, onUnmounted, ref, watchEffect } from 'vue'
import { useI18n } from 'vue-i18n'
import { Cpu, Square, RefreshCw, CircleAlert, Loader } from 'lucide-vue-next'
import { useQueue, type QueueOverview } from '~/composables/useQueue'
import { errMessage } from '~/composables/useApi'

const { user } = useAuth()
const router = useRouter()
const toast = useToast()
const queueApi = useQueue()
const { t } = useI18n()
const { confirmAction } = useConfirm()

// UX guard (the gateway enforces the real RBAC: /queue is require_superuser)
watchEffect(() => {
  if (user.value && !user.value.is_superuser && !user.value.is_observer) router.replace('/')
})

// An OBSERVER reads the page; the commands stay the administrator's.
// `is_observer` from /auth/me is EFFECTIVE: it accounts for the groups.
const canSee = computed(() => !!user.value?.is_superuser || !!user.value?.is_observer)
const canWrite = computed(() => !!user.value?.is_superuser)

const POLL_MS = 2000
const data = ref<QueueOverview | null>(null)
const error = ref('')
const loading = ref(true)
const stopping = ref<Record<string, boolean>>({})
let timer: ReturnType<typeof setTimeout> | null = null
let mounted = false

// the next refresh is asked once this one has answered, and not while the tab is
// hidden: with a fixed interval, answers slower than it piled up on the server
async function tick() {
  if (timer) clearTimeout(timer)
  timer = null
  try {
    if (document.visibilityState !== 'hidden') {
      data.value = await queueApi.overview()
      error.value = ''
    }
  } catch (e) {
    error.value = errMessage(e)
  } finally {
    loading.value = false
    if (mounted) timer = setTimeout(tick, POLL_MS)
  }
}

async function stop(taskId: string) {
  if (!(await confirmAction(t('queue.confirmStopJob', { id: taskId.slice(0, 8) }), 'stop'))) return
  stopping.value[taskId] = true
  try {
    await queueApi.stopJob(taskId)
    toast.success(t('queue.jobStopped'))
    await tick()
  } catch (e) {
    toast.error(errMessage(e))
  } finally {
    delete stopping.value[taskId]
  }
}

onMounted(() => {
  mounted = true
  tick()
})
onUnmounted(() => {
  mounted = false
  if (timer) clearTimeout(timer)
})

// technical task names → i18n keys for the readable labels
const LABELS: Record<string, string> = {
  'app.tasks.jobs.transform_data_task': 'taskTransform',
  'app.tasks.jobs.ingest_database_task': 'taskIngest',
  'app.tasks.jobs.convert_to_parquet_task': 'taskConvertParquet',
  'app.tasks.jobs.evict_cache_task': 'taskEvictCache',
  'app.tasks.jobs.storage_stats_task': 'taskStorageStats',
}
function label(name: string | null): string {
  if (!name) return '—'
  const key = LABELS[name]
  return key ? t(`queue.${key}`) : name.split('.').pop() ?? name
}
function fmtRuntime(s: number | null): string {
  if (s == null) return '—'
  if (s < 60) return `${s.toFixed(0)}s`
  return `${Math.floor(s / 60)}m ${Math.round(s % 60)}s`
}

const workers = computed(() => data.value?.workers ?? [])
const running = computed(() => data.value?.running ?? [])
const reserved = computed(() => data.value?.reserved ?? [])
</script>

<template>
  <AppShell>
    <template v-if="canSee">
      <div class="page-head">
        <h1><Cpu :size="18" /> {{ $t('queue.pageTitle') }}</h1>
        <div class="head-actions">
          <span class="live"><span class="dot" /> {{ $t('queue.liveIndicator', { s: POLL_MS / 1000 }) }}</span>
          <button class="mini" :title="$t('queue.refreshNow')" :aria-label="$t('queue.refreshNow')" @click="tick"><RefreshCw :size="14" /></button>
        </div>
      </div>

      <p v-if="error" class="err"><CircleAlert :size="14" /> {{ error }}</p>

      <!-- summary -->
      <div class="stats" data-tour="queue-stats">
        <div class="stat">
          <span v-news="data?.workers.length" class="n">{{ workers.length }}</span><span class="l">{{ $t('queue.workersOnline') }}</span>
        </div>
        <div class="stat">
          <span v-news="data?.running_count" class="n">{{ data?.running_count ?? 0 }}</span><span class="l">{{ $t('queue.runningCount') }}</span>
        </div>
        <div class="stat">
          <span v-news="data?.waiting" class="n">{{ data?.waiting ?? 0 }}</span><span class="l">{{ $t('queue.waitingCount') }}</span>
        </div>
        <div class="stat sub">
          <span v-news="data?.queued" class="n">{{ data?.queued ?? 0 }}</span><span class="l">{{ $t('queue.queuedInBroker') }}</span>
        </div>
      </div>

      <!-- worker -->
      <div class="section-title">{{ $t('queue.workersTitle') }}</div>
      <p v-if="!workers.length && !loading" class="muted">{{ $t('queue.noWorkersOnline') }}</p>
      <div v-else class="workers">
        <div v-for="w in workers" :key="w.name" class="worker">
          <div class="wname"><Cpu :size="13" /> {{ w.name }}</div>
          <div class="wmeta">
            <span :title="$t('queue.workerRunningTitle', { n: w.concurrency ?? '?' })">
              {{ w.running }}<template v-if="w.concurrency"> / {{ w.concurrency }}</template> {{ $t('queue.runningInline') }}
            </span>
            <span v-if="w.reserved" class="muted">· {{ w.reserved }} prefetch</span>
          </div>
          <div class="wbar">
            <span
              v-for="i in (w.concurrency || Math.max(w.running, 1))"
              :key="i"
              class="slot"
              :class="{ busy: i <= w.running }"
            />
          </div>
        </div>
      </div>

      <!-- a job that starts goes from the ones waiting up to the ones running -->
      <div v-rows="{ items: '.job', fresh: true }">
        <!-- running -->
        <div class="section-title">{{ $t('queue.runningSectionTitle') }} <span class="muted">({{ running.length }})</span></div>
        <p v-if="!running.length && !loading" class="muted">{{ $t('queue.noJobsRunning') }}</p>
        <div v-else class="jobs">
          <div v-for="j in running" :key="j.task_id" :data-key="j.task_id" class="job">
            <span class="jspin"><Loader :size="13" /></span>
            <span class="jname">{{ label(j.task_name) }}</span>
            <code class="jid" :title="j.task_id">{{ j.task_id?.slice(0, 8) }}</code>
            <span class="jworker muted">{{ j.worker }}</span>
            <span class="jrt muted">{{ fmtRuntime(j.runtime_s) }}</span>
            <button v-if="canWrite" class="mini danger" :disabled="stopping[j.task_id]" @click="stop(j.task_id)">
              <Square :size="12" /> {{ stopping[j.task_id] ? $t('queue.stoppingLabel') : $t('queue.stopLabel') }}
            </button>
          </div>
        </div>

        <!-- waiting -->
        <div class="section-title">
          {{ $t('queue.waitingSectionTitle') }} <span class="muted">({{ data?.waiting ?? 0 }})</span>
        </div>
        <p v-if="!reserved.length && !(data?.queued)" class="muted">{{ $t('queue.noJobsWaiting') }}</p>
        <template v-else>
          <div v-if="reserved.length" class="jobs">
            <div v-for="j in reserved" :key="j.task_id" :data-key="j.task_id" class="job">
              <span class="jspin waiting">•</span>
              <span class="jname">{{ label(j.task_name) }}</span>
              <code class="jid" :title="j.task_id">{{ j.task_id?.slice(0, 8) }}</code>
              <span class="jworker muted">prefetch · {{ j.worker }}</span>
              <span class="jrt muted">—</span>
              <button v-if="canWrite" class="mini danger" :disabled="stopping[j.task_id]" @click="stop(j.task_id)">
                <Square :size="12" /> {{ stopping[j.task_id] ? $t('queue.removingLabel') : $t('queue.removeLabel') }}
              </button>
            </div>
          </div>
          <p v-if="data?.queued" class="muted queued-note">
            {{ $t('queue.queuedNote', { n: data.queued }) }}
            <template v-if="data.queues?.length">
              ({{ data.queues.map((q) => `${q.name}: ${q.messages}`).join(', ') }})
            </template>
          </p>
        </template>
      </div>
    </template>
  </AppShell>
</template>

<style scoped>
.page-head { display: flex; align-items: center; justify-content: space-between; gap: 16px; }
/* fixed sizes: see the note in runs.vue — <h1> must render like the <h2> */
.head-actions { display: flex; align-items: center; gap: 10px; }
.live { display: inline-flex; align-items: center; gap: 6px; font-size: 12px; color: var(--muted); }
.live .dot { width: 8px; height: 8px; border-radius: 50%; background: #22c55e; animation: pulse 1.6s ease-in-out infinite; }
@keyframes pulse { 0%, 100% { opacity: 1; } 50% { opacity: 0.35; } }
.mini { padding: 6px 8px; }

.stats { display: flex; gap: 12px; flex-wrap: wrap; margin: 14px 0 4px; }
.stat { display: flex; flex-direction: column; gap: 2px; padding: 12px 16px; border: 1px solid var(--border-soft); border-radius: var(--radius); background: var(--panel); min-width: 130px; }
.stat.sub { background: var(--panel-2); }
.stat .n { font-size: 24px; font-weight: 700; font-variant-numeric: tabular-nums; }
.stat .l { font-size: 11.5px; text-transform: uppercase; letter-spacing: 0.04em; color: var(--muted); }

.section-title { font-size: 12px; text-transform: uppercase; letter-spacing: 0.05em; color: var(--muted); margin: 22px 0 8px; }

.workers { display: flex; flex-wrap: wrap; gap: 10px; }
.worker { border: 1px solid var(--border-soft); border-radius: var(--radius); background: var(--panel); padding: 12px 14px; min-width: 220px; }
.wname { display: inline-flex; align-items: center; gap: 7px; font-weight: 600; font-size: 13px; word-break: break-all; }
.wmeta { font-size: 12.5px; margin: 6px 0 8px; }
.wbar { display: flex; gap: 3px; flex-wrap: wrap; }
.slot { width: 14px; height: 8px; border-radius: 2px; background: var(--border); transition: background-color var(--dur-3) ease-out; }
.slot.busy { background: #34d399; }

.jobs { display: flex; flex-direction: column; gap: 4px; }
.job { display: grid; grid-template-columns: 20px minmax(140px, 1.3fr) 70px minmax(120px, 1fr) 70px auto; align-items: center; gap: 10px; padding: 8px 12px; border: 1px solid var(--border-soft); border-radius: var(--radius-control); background: var(--panel); }
.jspin { color: #facc15; display: inline-flex; }
.jspin :deep(svg) { animation: spin 1.4s linear infinite; }
.jspin.waiting { color: var(--muted); font-size: 18px; justify-content: center; animation: none; }
@keyframes spin { to { transform: rotate(360deg); } }
.jname { font-weight: 500; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.jid { font-family: ui-monospace, monospace; font-size: 12px; color: var(--muted); }
.jworker { font-size: 12.5px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.jrt { font-size: 12.5px; text-align: right; font-variant-numeric: tabular-nums; }
.queued-note { font-size: 12.5px; margin-top: 8px; }
</style>
