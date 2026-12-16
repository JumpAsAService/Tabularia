<script setup lang="ts">
// The fields of a published model, in the data panel of the dashboard designer: dragged onto the canvas (or added with their button or
// Enter) they make a tile and the dataset of its question together, or add themselves to the tile they are dropped on
// (docs/specs/semantic-model-consumers.md, «The designer»). The list is the model's own (SmFields), of the version the datasets read.
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ChevronRight, LoaderCircle } from 'lucide-vue-next'
import Select from '~/components/ui/Select.vue'
import SmFields from '~/components/semantic/SmFields.vue'
import { useSemanticModels, type SemanticModel } from '~/composables/useSemanticModels'
import { errMessage } from '~/composables/useApi'
import { hierarchyLevels, type SmModel } from '~/composables/semanticDesign'
import type { ModelItem } from '~/composables/semanticDatasets'
import { draggedFromModel, draggedSemantic } from '~/composables/semanticDrag'
import { useFolderPaths } from '~/composables/useFolderPaths'

const emit = defineEmits<{ (e: 'use', model: { id: number, model: SmModel }, item: ModelItem): void }>()
const { t } = useI18n()
const api = useSemanticModels()
const folders = useFolderPaths()

const models = ref<SemanticModel[]>([])
const chosen = ref<number | null>(null)
const loaded = ref<{ id: number, model: SmModel } | null>(null)
const loading = ref(false)
const error = ref('')
const options = computed(() => models.value.filter((m) => m.published_version != null)
  .map((m) => ({ value: m.id, label: m.name, hint: folders.pathOf(m.project_id) ?? '' })))
// nothing is asked until the section is opened: a designer of dashboards that use no model never reads the list of models
const open = ref(false)
const asked = ref(false)
const loadingList = ref(false)
async function load() {
  if (asked.value) return
  asked.value = true
  loadingList.value = true
  folders.load()
  try { models.value = await api.list() } catch (e) { error.value = errMessage(e) } finally { loadingList.value = false }
}
watch(open, (o) => { if (o) load() })

let token = 0
watch(chosen, async (id) => {
  const mine = ++token
  loaded.value = null
  error.value = ''
  if (id == null) return
  loading.value = true
  try {
    const listed = models.value.find((m) => m.id === id)
    if (!listed || listed.published_version == null) throw new Error(t('reportDesigner.dataset.modelNotPublished'))
    const version = await api.version(id, listed.published_version)
    if (mine === token) loaded.value = { id, model: version.model }
  } catch (e) {
    if (mine === token) error.value = errMessage(e)
  } finally {
    if (mine === token) loading.value = false
  }
})

const place = (area: 'rows' | 'values' | 'columns', name: string) => {
  if (loaded.value) emit('use', loaded.value, { kind: area === 'values' ? 'measure' : 'attribute', name })
}
const placeHierarchy = (name: string) => {
  if (loaded.value) emit('use', loaded.value, { kind: 'hierarchy', name, firstLevel: hierarchyLevels(loaded.value.model, name)[0] })
}
// what is dragged says which model it comes from: the canvas takes the item from it
function onStart() { if (loaded.value) draggedFromModel.value = loaded.value }
function onEnd() { draggedFromModel.value = null; draggedSemantic.value = null }
</script>

<template>
  <section class="dmf" :aria-label="$t('dashboardDesigner.model.fieldsTitle')" data-model-fields>
    <button type="button" class="dmf-toggle" :aria-expanded="open" data-model-fields-toggle @click="open = !open">
      <ChevronRight :size="13" aria-hidden="true" /> {{ $t('dashboardDesigner.model.fieldsTitle') }}
    </button>
    <template v-if="open">
      <p class="dmf-help">{{ $t('dashboardDesigner.model.fieldsHelp') }}</p>
      <!-- a list that cannot be read is said here, quietly, to who opened the section: never in red to who does not use it -->
      <p v-if="error && !models.length" class="dmf-help" role="status" data-model-fields-note>{{ error }}</p>
      <p v-else-if="asked && !loadingList && !options.length" class="dmf-help" role="status">{{ $t('reportDesigner.dataset.noModels') }}</p>
      <Select v-if="options.length" v-model="chosen" :options="options" searchable :placeholder="$t('dashboardDesigner.model.chooseModel')" :aria-label="$t('dashboardDesigner.model.chooseModel')" />
      <p v-if="loading" class="dmf-help" role="status"><LoaderCircle :size="12" class="spin" /> {{ $t('reportDesigner.dataset.modelLoading') }}</p>
      <div v-if="loaded" class="dmf-list" @dragstart="onStart" @dragend="onEnd">
        <SmFields :model="loaded.model" @place="place" @place-hierarchy="placeHierarchy" />
      </div>
    </template>
  </section>
</template>

<style scoped>
.dmf { display: flex; flex-direction: column; gap: 8px; border-top: 1px solid var(--border-soft); padding-top: 10px; }
.dmf-h { margin: 0; font-size: 12px; font-weight: 600; color: var(--muted); }
.dmf-toggle { display: flex; align-items: center; gap: 6px; border: 0; background: transparent; box-shadow: none; padding: 2px 0; font-size: 12px; font-weight: 600; color: var(--muted); }
.dmf-toggle:hover { color: var(--text); box-shadow: none; }
.dmf-toggle svg { transition: transform var(--dur-2) ease; }
.dmf-toggle[aria-expanded='true'] svg { transform: rotate(90deg); }
.dmf-help { margin: 0; font-size: 12px; color: var(--muted); line-height: 1.45; display: flex; align-items: center; gap: 6px; }
.dmf-list { margin: 0 -10px; max-height: 360px; overflow: auto; }
</style>
