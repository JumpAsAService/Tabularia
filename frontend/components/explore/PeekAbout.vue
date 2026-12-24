<script setup lang="ts">
// Any other object in the quick look: what the list knows of it, and who uses it (the lineage
// graph, one hop: only the kinds the graph tracks).
import { computed } from 'vue'
import { useFormat } from '~/composables/useFormat'
import { dependentsOf, lineageType } from '~/composables/exploreList'
import { usePeekLoad, type PeekItem } from '~/composables/useListPeek'

const props = defineProps<{ item: PeekItem; cache: Map<string, unknown> }>()
const fmt = useFormat()
const api = useApi()
const tracked = computed(() => lineageType(props.item.kind))

const used = usePeekLoad(() => `used ${props.item.key}`, props.cache, async () => {
  const type = tracked.value
  if (!type) return []
  const graph = await api.lineage({ type, id: props.item.id, direction: 'both', depth: 1 })
  return Object.entries(dependentsOf(graph, graph.center ?? `${type}:${props.item.id}`))
})
const users = used.data
const version = computed(() => props.item.raw?.current_version ?? props.item.raw?.published_version ?? null)
const saved = computed(() => props.item.raw?.updated_at ?? null)
</script>

<template>
  <dl v-if="version != null || saved" class="peek-facts">
    <template v-if="version != null"><dt>{{ $t('peek.version') }}</dt><dd>v{{ version }}</dd></template>
    <template v-if="saved"><dt>{{ $t('peek.saved') }}</dt><dd>{{ fmt.dateTime(saved) }}</dd></template>
  </dl>
  <section v-if="tracked" class="peek-sec">
    <h3>{{ $t('peek.usedBy') }}</h3>
    <p v-if="used.error.value" class="err">{{ used.error.value }}</p>
    <ul v-else-if="users?.length" class="peek-users" :class="{ 'peek-in': used.late.value }">
      <li v-for="[type, n] in users" :key="type">{{ $t(`peek.users_${type}`, { n }, n as number) }}</li>
    </ul>
    <p v-else-if="users" class="muted peek-fact" :class="{ 'peek-in': used.late.value }">{{ $t('peek.usedByNone') }}</p>
  </section>
</template>

<style scoped>
.peek-facts { margin: 0; display: grid; grid-template-columns: auto 1fr; gap: 4px 14px; font-size: 13px; }
.peek-facts dt { color: var(--muted); }
.peek-facts dd { margin: 0; font-variant-numeric: tabular-nums; }
.peek-users { list-style: none; margin: 0; padding: 0; font-size: 13px; display: flex; flex-direction: column; gap: 3px; }
</style>
