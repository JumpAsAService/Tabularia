<script setup lang="ts">
// The catalog beside the canvas of a semantic model: the datasources this person may read, by folder,
// with a search. A datasource is dragged onto the canvas, or added with its button (or Enter on it),
// for whoever does not drag. «From a database…» makes a datasource of a table of a connection, in the
// model's folder, and adds it. «Refresh» reads the list again: a datasource made elsewhere, or one whose
// columns came later, shows without reloading the page.
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Database, LoaderCircle, Plus, RefreshCw, Search, Table2 } from 'lucide-vue-next'
import { endDatasourceDrag, startDatasourceDrag } from '~/composables/semanticDrag'
import type { SmDatasource } from '~/composables/semanticDesign'

const props = defineProps<{
  datasources: SmDatasource[]
  folderOf: (projectId: number) => string
  /** datasources whose first ingestion is not over */
  loadingIds: number[]
  /** how many times each datasource is a table of the model */
  uses: Record<number, number>
  /** the list is being read again */
  refreshing?: boolean
}>()
const emit = defineEmits<{ (e: 'add', id: number): void, (e: 'database'): void, (e: 'refresh'): void }>()
const { t } = useI18n()

const q = ref('')
const groups = computed(() => {
  const needle = q.value.trim().toLowerCase()
  const by = new Map<string, SmDatasource[]>()
  for (const d of props.datasources) {
    const folder = props.folderOf(d.project_id)
    if (needle && !d.name.toLowerCase().includes(needle) && !folder.toLowerCase().includes(needle)) continue
    by.set(folder, [...(by.get(folder) ?? []), d])
  }
  return [...by.entries()].sort((a, b) => a[0].localeCompare(b[0])).map(([folder, list]) => ({ folder, list: list.sort((a, b) => a.name.localeCompare(b.name)) }))
})
const loading = (d: SmDatasource) => d.columns.length === 0 && props.loadingIds.includes(d.id)
</script>

<template>
  <div class="cat">
    <div class="top">
      <div class="row">
        <label class="search"><Search :size="13" aria-hidden="true" />
          <input v-model="q" type="search" :placeholder="t('semanticDesigner.catalogSearch')" :aria-label="t('semanticDesigner.catalogSearch')">
        </label>
        <button
          type="button" class="refresh" :title="t('semanticDesigner.catalogRefresh')" :aria-label="t('semanticDesigner.catalogRefresh')"
          :aria-busy="refreshing ? 'true' : undefined" :disabled="refreshing" @click="emit('refresh')"
        >
          <RefreshCw :size="13" :class="{ spin: refreshing }" aria-hidden="true" />
        </button>
      </div>
      <button type="button" class="db" @click="emit('database')"><Database :size="13" /> {{ t('semanticDesigner.catalogFromDb') }}</button>
      <p class="muted small">{{ t('semanticDesigner.catalogHint') }}</p>
    </div>
    <div class="list">
      <p v-if="!groups.length" class="muted small pad">{{ t('semanticDesigner.catalogEmpty') }}</p>
      <section v-for="g in groups" :key="g.folder" class="grp" :aria-label="g.folder || t('semanticDesigner.catalogNoFolder')">
        <h3>{{ g.folder || t('semanticDesigner.catalogNoFolder') }}</h3>
        <ul>
          <li
            v-for="d in g.list" :key="d.id" class="ds" draggable="true"
            @dragstart="startDatasourceDrag($event, d.id)" @dragend="endDatasourceDrag"
            @dblclick="emit('add', d.id)"
          >
            <Table2 :size="13" class="ic" aria-hidden="true" />
            <span class="nm" :title="d.name">{{ d.name }}</span>
            <span v-if="loading(d)" class="meta"><LoaderCircle :size="11" class="spin" aria-hidden="true" /> {{ t('semanticDesigner.catalogLoading') }}</span>
            <span v-else class="meta">{{ t('semanticDesigner.catalogColumns', { n: d.columns.length }, d.columns.length) }}</span>
            <span v-if="uses[d.id]" class="used" :title="t('semanticDesigner.catalogUsed', { n: uses[d.id] }, uses[d.id])">{{ uses[d.id] }}</span>
            <button type="button" class="add" :title="t('semanticDesigner.catalogAdd')" :aria-label="`${t('semanticDesigner.catalogAdd')}: ${d.name}`" @click.stop="emit('add', d.id)"><Plus :size="13" /></button>
          </li>
        </ul>
      </section>
    </div>
  </div>
</template>

<style scoped>
.cat { display: flex; flex-direction: column; height: 100%; min-height: 0; min-width: 0; }
.top { display: flex; flex-direction: column; gap: 8px; padding: 10px 10px 8px; border-bottom: 1px solid var(--border-soft); flex: none; }
.row { display: flex; gap: 6px; min-width: 0; }
.row .search { flex: 1; min-width: 0; }
.refresh { flex: none; display: inline-grid; place-items: center; padding: 0 8px; }
.search { display: flex; align-items: center; gap: 6px; padding: 0 8px; border: 1px solid var(--control-border, var(--border)); border-radius: var(--radius-control); background: var(--panel); color: var(--muted); }
.search input { border: 0; background: transparent; box-shadow: none; padding: 6px 0; flex: 1; min-width: 0; font-size: 12.5px; color: var(--text); }
.search input:focus { outline: none; box-shadow: none; }
.search:focus-within { border-color: var(--accent); }
.db { display: inline-flex; align-items: center; justify-content: center; gap: 6px; font-size: 12.5px; }
.small { font-size: 11.5px; margin: 0; line-height: 1.4; }
.pad { padding: 10px; }
.list { flex: 1; min-height: 0; overflow: auto; padding: 4px 6px 12px; }
.grp h3 { margin: 10px 4px 3px; font-size: 11px; font-weight: 600; color: var(--muted); letter-spacing: 0.03em; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.grp ul { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 1px; }
.ds { display: flex; align-items: center; gap: 6px; padding: 5px 6px; border-radius: var(--radius-small); font-size: 12.5px; cursor: grab; min-width: 0; }
.ds:hover { background: var(--row-hover); }
.ds:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
.ds:active { cursor: grabbing; }
.ic { color: var(--muted); flex: none; }
.nm { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.meta { flex: none; font-size: 10.5px; color: var(--muted); display: inline-flex; align-items: center; gap: 3px; }
.used { flex: none; min-width: 16px; text-align: center; font-size: 10.5px; padding: 0 4px; border-radius: 999px; background: var(--tint-accent); border: 1px solid var(--border); }
.add { border: 0; background: transparent; box-shadow: none; padding: 3px; color: var(--muted); display: inline-grid; place-items: center; border-radius: var(--radius-small); flex: none; }
.add:hover { color: var(--text); background: var(--panel-2); box-shadow: none; }
</style>
