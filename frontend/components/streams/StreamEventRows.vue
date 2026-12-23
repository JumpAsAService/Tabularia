<script setup lang="ts">
// A list of a stream consumer's starts, stops, failures and recoveries (docs/specs/stream-consumers.md,
// «The Runs page»): the kind with its icon, the consumer (a link to its page, unless it is the
// page's own), where a failure or a recovery was seen, the reason, who started or stopped it, and
// when. Used by the Runs page and by a consumer's own page.
import { CircleCheck, OctagonAlert, Play, Square } from 'lucide-vue-next'
import { useFormat } from '~/composables/useFormat'
import type { RowsWay } from '~/composables/rowsSlide'
import type { StreamEvent } from '~/composables/useStreamConsumers'

withDefaults(defineProps<{ events: StreamEvent[]; showConsumer?: boolean; way?: RowsWay }>(), { showConsumer: true, way: 0 })
const fmtx = useFormat()
const ICON = { failure: OctagonAlert, recovery: CircleCheck, start: Play, stop: Square } as const
</script>

<template>
  <ul v-rows="way" class="ser paged" :class="{ own: !showConsumer }">
    <li v-for="e in events" :key="e.id" class="ev" :data-kind="e.kind">
      <span class="kind" :class="e.kind">
        <component :is="ICON[e.kind]" :size="12" aria-hidden="true" /> {{ $t(`streamConsumer.event_${e.kind}`) }}
      </span>
      <NuxtLink v-if="showConsumer" :to="`/stream-consumer?id=${e.consumer.id}`" class="who">{{ e.consumer.name }}</NuxtLink>
      <span class="src muted">{{ e.source ? $t(`streamConsumer.source_${e.source}`) : '' }}</span>
      <span class="why" :class="{ muted: !e.detail }" :title="e.detail">{{ e.detail || '—' }}</span>
      <span class="by muted">{{ e.actor ?? '' }}</span>
      <time class="when muted" :datetime="e.at" :title="fmtx.dateTime(e.at)">{{ fmtx.dateTime(e.at) }}</time>
    </li>
  </ul>
</template>

<style scoped>
.ser { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 6px; }
.ev { display: grid; grid-template-columns: 104px minmax(120px, 1fr) 70px minmax(0, 2fr) 120px 150px; align-items: center; gap: 10px; padding: 8px 12px; border: 1px solid var(--border-soft); border-radius: var(--radius-control); background: var(--panel); font-size: 13px; }
.own .ev { grid-template-columns: auto minmax(0, 1fr); grid-template-areas: 'kind when' 'why why' 'src by'; row-gap: 4px; }
.own .kind { grid-area: kind; }
.own .when { grid-area: when; }
.own .why { grid-area: why; white-space: normal; overflow-wrap: anywhere; }
.own .src { grid-area: src; }
.own .by { grid-area: by; text-align: right; }
.kind { display: inline-flex; align-items: center; gap: 5px; font-size: 11px; font-weight: 600; padding: 2px 8px; border-radius: 20px; width: fit-content; background: rgba(148, 163, 184, 0.15); color: var(--muted); white-space: nowrap; }
.kind.failure { background: color-mix(in srgb, var(--danger) 15%, transparent); color: color-mix(in srgb, var(--danger) 70%, var(--text)); }
.kind.recovery { background: color-mix(in srgb, var(--accent-2) 15%, transparent); color: color-mix(in srgb, var(--accent-2) 70%, var(--text)); }
.who { font-weight: 500; color: var(--text); text-decoration: none; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.who:hover { text-decoration: underline; color: var(--accent-hi); }
.src, .by { font-size: 12.5px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.why { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; min-width: 0; }
.when { text-align: right; font-size: 12.5px; white-space: nowrap; }
@media (max-width: 720px) {
  .ev { grid-template-columns: auto minmax(0, 1fr); row-gap: 4px; }
  .ev > :not(.kind) { grid-column: 1 / -1; }
  .ev .kind + * { grid-column: 2; }
  .when { text-align: left; }
  .own .ev > * { grid-column: auto; }
}
</style>
