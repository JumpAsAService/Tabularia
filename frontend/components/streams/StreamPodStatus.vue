<script setup lang="ts">
// What a stream consumer's page shows of its work (docs/specs/stream-consumers.md, «Piece 6»):
// what the pod reports (what it is doing, its error, where it stopped, the lag in total and by
// partition, the batches and rows since it started), the consumer's totals and last batch, the
// datasource it feeds, and the offsets by partition. Nothing is asked here: the page reads the
// consumer again and hands it over.
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Archive, CircleAlert, Database, Hourglass, OctagonX } from 'lucide-vue-next'
import { useFormat } from '~/composables/useFormat'
import { partitionRows, rejectedCount, reportOf, showRejected, totalLag, type StreamConsumer } from '~/composables/useStreamConsumers'

const props = defineProps<{ consumer: StreamConsumer }>()
const { t, te } = useI18n()
const fmtx = useFormat()

const report = computed(() => reportOf(props.consumer))
const status = computed(() => props.consumer.status)
const reported = computed(() => !!status.value?.reported_at)
const lagRows = computed(() => partitionRows(report.value.lag))
const lagTotal = computed(() => totalLag(report.value.lag))
const offsets = computed(() => partitionRows(status.value?.offsets))
const last = computed(() => status.value?.last_batch ?? {})
const hasLast = computed(() => !!status.value?.last_batch_at)
const doing = computed(() => (te(`streamConsumer.doing_${report.value.doing}`) ? t(`streamConsumer.doing_${report.value.doing}`) : report.value.doing))
const rejected = computed(() => rejectedCount(props.consumer))
const range = (m: Record<string, number> | undefined) => partitionRows(m).map((x) => `${x.partition}: ${fmtx.count(x.value)}`).join(' · ')
</script>

<template>
  <div class="sps">
    <section class="card" :aria-label="$t('streamConsumer.podTitle')">
      <h2>{{ $t('streamConsumer.podTitle') }}</h2>
      <p v-if="!reported" class="muted small">{{ $t(consumer.state === 'active' ? 'streamConsumer.podWaiting' : 'streamConsumer.podNone') }}</p>
      <template v-else>
        <dl class="kv">
          <div><dt>{{ $t('streamConsumer.podDoing') }}</dt><dd>{{ doing || '—' }}</dd></div>
          <div v-if="report.waiting"><dt>{{ $t('streamConsumer.podWaitingFor') }}</dt><dd>{{ report.waiting }}</dd></div>
          <div><dt>{{ $t('streamConsumer.podReported') }}</dt><dd :title="fmtx.dateTime(status?.reported_at)">{{ fmtx.ago(status?.reported_at) }}</dd></div>
          <div v-if="report.started_at"><dt>{{ $t('streamConsumer.podStarted') }}</dt><dd :title="fmtx.dateTime(report.started_at)">{{ fmtx.ago(report.started_at) }}</dd></div>
          <div v-if="report.pod"><dt>{{ $t('streamConsumer.podName') }}</dt><dd class="mono">{{ report.pod }}</dd></div>
          <div v-if="report.version"><dt>{{ $t('streamConsumer.podVersion') }}</dt><dd class="mono">{{ report.version }}</dd></div>
          <div><dt>{{ $t('streamConsumer.podBatches') }}</dt><dd>{{ fmtx.count(report.batches ?? 0) }}</dd></div>
          <div><dt>{{ $t('streamConsumer.podRows') }}</dt><dd>{{ fmtx.count(report.rows ?? 0) }}</dd></div>
          <div v-if="report.rejected"><dt>{{ $t('streamConsumer.podRejected') }}</dt><dd>{{ fmtx.count(report.rejected) }}</dd></div>
        </dl>
        <p v-if="report.error" class="note bad" role="alert" data-pod="error"><CircleAlert :size="14" /> <span><strong>{{ $t('streamConsumer.podError') }}</strong> {{ report.error }}</span></p>
        <p v-if="report.stopped" class="note bad" role="alert" data-pod="stopped">
          <OctagonX :size="14" />
          <span>
            <strong>{{ $t('streamConsumer.podStopped', { partition: report.stopped.partition, offset: fmtx.count(report.stopped.offset) }) }}</strong>
            {{ report.stopped.reason }}
          </span>
        </p>
      </template>
    </section>

    <section v-if="reported" class="card" :aria-label="$t('streamConsumer.lagTitle')">
      <h2>{{ $t('streamConsumer.lagTitle') }} <span class="big" data-lag="total">{{ fmtx.count(lagTotal) }}</span></h2>
      <p v-if="!lagRows.length" class="muted small">{{ $t('streamConsumer.lagNone') }}</p>
      <table v-else class="tbl">
        <thead><tr><th>{{ $t('streamConsumer.partition') }}</th><th class="num">{{ $t('streamConsumer.lagBehind') }}</th></tr></thead>
        <tbody>
          <tr v-for="r in lagRows" :key="r.partition"><td>{{ r.partition }}</td><td class="num">{{ fmtx.count(r.value) }}</td></tr>
        </tbody>
      </table>
    </section>

    <section class="card" :aria-label="$t('streamConsumer.totalsTitle')">
      <h2>{{ $t('streamConsumer.totalsTitle') }}</h2>
      <dl class="kv">
        <div><dt>{{ $t('streamConsumer.totalBatches') }}</dt><dd>{{ fmtx.count(status?.batches ?? 0) }}</dd></div>
        <div><dt>{{ $t('streamConsumer.totalRows') }}</dt><dd>{{ fmtx.count(status?.rows ?? 0) }}</dd></div>
        <div>
          <dt>{{ $t('streamConsumer.lastBatch') }}</dt>
          <dd v-if="hasLast" :title="fmtx.dateTime(status?.last_batch_at)">
            {{ fmtx.ago(status?.last_batch_at) }}<template v-if="last.rows != null"> · {{ $t('streamConsumer.lastBatchRows', { n: fmtx.count(last.rows) }, last.rows) }}</template><template v-if="last.rejected"> · {{ $t('streamConsumer.lastBatchRejected', { n: fmtx.count(last.rejected) }, last.rejected) }}</template>
          </dd>
          <dd v-else class="muted">{{ $t('streamConsumer.noBatchYet') }}</dd>
        </div>
        <div v-if="hasLast && last.from"><dt>{{ $t('streamConsumer.lastBatchFrom') }}</dt><dd class="mono small">{{ range(last.from) }}</dd></div>
        <div v-if="hasLast && last.to"><dt>{{ $t('streamConsumer.lastBatchTo') }}</dt><dd class="mono small">{{ range(last.to) }}</dd></div>
      </dl>
      <p v-if="consumer.rejects_datasource || showRejected(consumer)" class="ds rej" :class="{ some: showRejected(consumer) }" data-rejected>
        <Archive :size="14" />
        <span :class="{ strong: showRejected(consumer) }">{{ $t('streamConsumer.rejectedCount', { n: fmtx.count(rejected) }, rejected) }}</span>
        <NuxtLink v-if="consumer.rejects_datasource?.name" :to="`/viewer?ds=${consumer.rejects_datasource.id}`" class="link">{{ consumer.rejects_datasource.name }}</NuxtLink>
        <span v-else-if="consumer.rejects_datasource" class="muted">{{ $t('streamConsumer.datasourceUnreadable') }}</span>
        <span v-else class="muted">{{ $t('streamConsumer.rejectsLater') }}</span>
      </p>
      <p v-if="showRejected(consumer)" class="muted small help">{{ $t('streamConsumer.rejectedHelp') }}</p>
      <p v-if="consumer.datasource" class="ds">
        <Database :size="14" />
        <span class="muted">{{ $t('streamConsumer.feeds') }}</span>
        <NuxtLink v-if="consumer.datasource.name" :to="`/viewer?ds=${consumer.datasource.id}`" class="link">{{ consumer.datasource.name }}</NuxtLink>
        <span v-else class="muted">{{ $t('streamConsumer.datasourceUnreadable') }}</span>
      </p>
    </section>

    <section class="card" :aria-label="$t('streamConsumer.offsetsTitle')">
      <h2>{{ $t('streamConsumer.offsetsTitle') }}</h2>
      <p v-if="!offsets.length" class="muted small"><Hourglass :size="12" /> {{ $t('streamConsumer.offsetsNone') }}</p>
      <table v-else class="tbl">
        <thead><tr><th>{{ $t('streamConsumer.partition') }}</th><th class="num">{{ $t('streamConsumer.offsetNext') }}</th></tr></thead>
        <tbody>
          <tr v-for="r in offsets" :key="r.partition"><td>{{ r.partition }}</td><td class="num">{{ fmtx.count(r.value) }}</td></tr>
        </tbody>
      </table>
      <p v-if="offsets.length" class="muted small help">{{ $t('streamConsumer.offsetsHelp') }}</p>
    </section>
  </div>
</template>

<style scoped>
.sps { display: flex; flex-direction: column; gap: 12px; min-width: 0; }
.card { border: 1px solid var(--border-soft); border-radius: var(--radius); padding: 12px 14px; background: var(--panel); display: flex; flex-direction: column; gap: 10px; min-width: 0; }
.card h2 { margin: 0; font-size: 13.5px; display: flex; align-items: baseline; gap: 10px; flex-wrap: wrap; }
.big { font-size: 18px; font-weight: 600; font-variant-numeric: tabular-nums; }
.small { font-size: 12px; }
.help { margin: 0; }
.mono { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; }
.kv { display: grid; grid-template-columns: repeat(auto-fit, minmax(150px, 1fr)); gap: 8px 14px; margin: 0; }
.kv > div { min-width: 0; }
.kv dt { font-size: 12px; color: var(--muted); }
.kv dd { margin: 2px 0 0; font-size: 13px; overflow-wrap: anywhere; font-variant-numeric: tabular-nums; }
.note { margin: 0; padding: 8px 10px; border-radius: var(--radius-control); background: var(--bg-soft); border: 1px solid var(--border); display: flex; gap: 8px; align-items: flex-start; font-size: 13px; }
.note.bad { border-color: color-mix(in srgb, var(--danger) 55%, var(--border)); }
.note svg { flex: none; margin-top: 2px; color: var(--danger); }
.note span { min-width: 0; overflow-wrap: anywhere; }
.tbl { width: 100%; max-width: 360px; border-collapse: collapse; font-size: 12.5px; }
.tbl th { text-align: left; font-weight: 500; color: var(--muted); font-size: 11.5px; padding: 4px 6px; border-bottom: 1px solid var(--border-soft); }
.tbl td { padding: 3px 6px; border-bottom: 1px solid var(--border-soft); }
.tbl .num { text-align: right; font-variant-numeric: tabular-nums; }
.ds { margin: 0; display: flex; align-items: center; gap: 6px; flex-wrap: wrap; font-size: 13px; }
.rej.some { padding: 6px 10px; border: 1px solid color-mix(in srgb, var(--warning) 45%, var(--border)); border-radius: var(--radius-control); background: var(--bg-soft); }
.strong { font-weight: 600; }
.link { color: var(--accent-hi); text-decoration: none; font-weight: 500; }
.link:hover { text-decoration: underline; }
</style>
