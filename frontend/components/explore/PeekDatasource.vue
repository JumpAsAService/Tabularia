<script setup lang="ts">
// A datasource in the quick look: its columns, then its first rows. The rows cost a query on the
// engine: asked only once the row is rested on, and a newer one cancels it (usePreviewSlots).
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { errMessage, type PreviewResult } from '~/composables/useApi'
import { isSuperseded, usePreviewSlots } from '~/composables/usePreviewSlots'
import { PEEK_ROWS_MS } from '~/composables/peek'
import type { DatasourceInfo } from '~/composables/useDatasources'
import ContractBadge from '~/components/ui/ContractBadge.vue'
import DataGrid from '~/components/ui/DataGrid.vue'

const props = defineProps<{ ds: DatasourceInfo; cache: Map<string, unknown> }>()
const ROWS = 20
const slots = usePreviewSlots('peek')
const { preferredEngine, defaultEngine } = usePreferredEngine()
const result = ref<PreviewResult | null>(null)
const loading = ref(false)
const error = ref('')
let timer: ReturnType<typeof setTimeout> | undefined

watch(() => `rows ${props.ds.id} ${props.ds.updated_at} ${props.ds.refreshed_at}`, (key) => {
  clearTimeout(timer)
  slots.cancel('rows')
  error.value = ''
  result.value = (props.cache.get(key) as PreviewResult | undefined) ?? null
  const ds = props.ds
  loading.value = !result.value && !!ds.key
  if (!loading.value) return
  timer = setTimeout(async () => {
    try {
      const res = await slots.preview({ bucket: ds.bucket, input_key: ds.key, operations: [], engine: defaultEngine([]) || preferredEngine.value, limit: ROWS, no_cache: true, sort_keys: ds.sort_keys }, 'rows')
      props.cache.set(key, res)
      if (props.ds.id === ds.id) { result.value = res; loading.value = false }
    } catch (e) {
      if (!isSuperseded(e) && props.ds.id === ds.id) { error.value = errMessage(e); loading.value = false }
    }
  }, PEEK_ROWS_MS)
}, { immediate: true })
onBeforeUnmount(() => { clearTimeout(timer); slots.cancelAll() })

const columns = computed(() => props.ds.columns.map((c) => ({ ...c, about: props.ds.column_descriptions?.[c.name] ?? c.description ?? '' })))
</script>

<template>
  <div v-if="ds.contract" class="peek-line"><ContractBadge :contract="ds.contract" :size="15" label /></div>
  <section v-if="columns.length" class="peek-sec">
    <h3>{{ $t('projectBrowser.dsSchema') }}</h3>
    <ul class="peek-cols">
      <li v-for="c in columns" :key="c.name" :title="c.about || undefined"><code>{{ c.name }}</code><span>{{ c.dtype }}</span></li>
    </ul>
  </section>
  <section class="peek-sec">
    <h3>{{ $t('projectBrowser.dsFirstRows', { n: ROWS }) }}</h3>
    <div class="peek-rows">
      <DataGrid :result="result" :loading="loading" :error="error" sortable="whole" :note="!ds.key ? $t('projectBrowser.importingLabel') : undefined" />
    </div>
  </section>
</template>

<style scoped>
.peek-line { display: flex; }
.peek-cols { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(auto-fill, minmax(200px, 1fr)); column-gap: 16px; max-height: 180px; overflow-y: auto; }
.peek-cols li { display: flex; justify-content: space-between; gap: 8px; padding: 3px 0; border-bottom: 1px solid var(--border-soft); }
.peek-cols code { font-size: 12px; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.peek-cols span { color: var(--muted); font-size: 11.5px; white-space: nowrap; }
.peek-rows { border: 1px solid var(--border-soft); border-radius: var(--radius-control); overflow: hidden; }
.peek-rows :deep(.datagrid) { max-height: 360px; }
</style>
