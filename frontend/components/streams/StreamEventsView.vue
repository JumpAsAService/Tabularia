<script setup lang="ts">
// The Runs page's second view: the starts, stops, failures and recoveries of the stream consumers
// this person reads (docs/specs/stream-consumers.md, «The Runs page»), not their batches. The
// failures by default; a search over the reason and the consumer's name, done by the gateway
// over the whole list; paginated.
import { ref, watch } from 'vue'
import { RefreshCw, Search } from 'lucide-vue-next'
import { usePagedList } from '~/composables/usePagedList'
import { STREAM_EVENT_KINDS, useStreamConsumers, type StreamEvent, type StreamEventKind } from '~/composables/useStreamConsumers'
import StreamEventRows from '~/components/streams/StreamEventRows.vue'
import Pager from '~/components/ui/Pager.vue'
import SkeletonRows from '~/components/ui/SkeletonRows.vue'

const emit = defineEmits<{ (e: 'total', n: number): void }>()
const api = useStreamConsumers()
const kind = ref<StreamEventKind | ''>('failure') // the failures by default

const { q, items, total, offset, pageSize, loading, busy, way, error, load, next, prev, ahead } = usePagedList<StreamEvent>(
  (p) => api.allEvents({ ...p, kind: kind.value || undefined }),
  { seen: () => ['stream-events', kind.value].filter(Boolean).join(' ') },
)
watch(kind, () => {
  offset.value = 0
  load()
})
watch(total, (n) => emit('total', n), { immediate: true })
</script>

<template>
  <div class="sev" data-tour="stream-events">
    <div class="bar">
      <div v-roving.main.slide class="segmented" role="radiogroup" :aria-label="$t('streamConsumer.eventsKind')">
        <button v-for="k in STREAM_EVENT_KINDS" :key="k" type="button" role="radio" :class="{ on: kind === k }" :aria-checked="kind === k" @click="kind = k">
          {{ $t(`streamConsumer.eventPlural_${k}`) }}
        </button>
        <button type="button" role="radio" :class="{ on: kind === '' }" :aria-checked="kind === ''" @click="kind = ''">{{ $t('streamConsumer.eventsAll') }}</button>
      </div>
      <span class="searchbox">
        <Search :size="14" />
        <input v-model="q" type="text" :placeholder="$t('streamConsumer.eventsSearch')" :aria-label="$t('streamConsumer.eventsSearch')" />
      </span>
      <button type="button" class="mini" :title="$t('streamConsumer.eventsRefresh')" :aria-label="$t('streamConsumer.eventsRefresh')" @click="load()"><RefreshCw :size="14" /></button>
    </div>

    <p v-if="error" class="err">{{ error }}</p>
    <SkeletonRows v-else-if="loading" :rows="5" />
    <p v-else-if="!items.length" class="muted">
      {{ q ? $t('streamConsumer.eventsNoneSearch') : kind === 'failure' ? $t('streamConsumer.eventsNoneFailures') : $t('streamConsumer.eventsNone') }}
    </p>
    <StreamEventRows v-else :events="items" :way="way" :aria-busy="busy" />

    <Pager :offset="offset" :page-size="pageSize" :total="total" :loading="busy" @prev="prev" @next="next" @ahead="ahead" />
  </div>
</template>

<style scoped>
.sev { display: flex; flex-direction: column; gap: 12px; margin-top: 14px; }
.bar { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.searchbox { display: inline-flex; align-items: center; gap: 6px; border: 1px solid var(--border); border-radius: 7px; padding: 5px 9px; background: var(--panel-2); }
.searchbox input { border: none; background: transparent; outline: none; color: var(--text); width: 220px; }
.segmented { display: inline-flex; border: 1px solid var(--border); border-radius: 7px; overflow: hidden; }
.segmented button { padding: 5px 11px; background: var(--panel-2); color: var(--muted); border: none; border-right: 1px solid var(--border); border-radius: 0; font-size: 13px; box-shadow: none; white-space: nowrap; flex-shrink: 0; }
.segmented button:last-child { border-right: none; }
.segmented button:focus-visible { outline-offset: -2px; }
.segmented button.on { background-image: linear-gradient(var(--tint-accent), var(--tint-accent)); color: var(--accent-hi); box-shadow: inset 0 0 0 1px var(--accent); }
.err { color: var(--danger); }
.mini { padding: 6px 8px; }
@media (max-width: 720px) { .searchbox input { width: 140px; } }
</style>
