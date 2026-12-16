<script setup lang="ts">
// The fields of a published model, in the data panel of the dashboard designer: dragged onto the canvas (or added with their button or
// Enter) they make a tile and the dataset of its question together, or add themselves to the tile they are dropped on
// (docs/specs/semantic-model-consumers.md, «The designer»). The list is the model's own (SmFields), of the version the datasets read.
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { LoaderCircle } from 'lucide-vue-next'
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
let asked = false
async function load() {
  if (asked) return
  asked = true
  folders.load()
  try { models.value = await api.list() } catch (e) { error.value = errMessage(e) }
}
load()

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
    <h3 class="dmf-h">{{ $t('dashboardDesigner.model.fieldsTitle') }}</h3>
    <p class="dmf-help">{{ $t('dashboardDesigner.model.fieldsHelp') }}</p>
    <Select v-model="chosen" :options="options" searchable :placeholder="$t('dashboardDesigner.model.chooseModel')" :aria-label="$t('dashboardDesigner.model.chooseModel')" />
    <p v-if="!options.length && !error" class="dmf-help">{{ $t('reportDesigner.dataset.noModels') }}</p>
    <p v-if="error" class="dmf-err" role="alert">{{ error }}</p>
    <p v-else-if="loading" class="dmf-help" role="status"><LoaderCircle :size="12" class="spin" /> {{ $t('reportDesigner.dataset.modelLoading') }}</p>
    <div v-if="loaded" class="dmf-list" @dragstart="onStart" @dragend="onEnd">
      <SmFields :model="loaded.model" @place="place" @place-hierarchy="placeHierarchy" />
    </div>
  </section>
</template>

<style scoped>
.dmf { display: flex; flex-direction: column; gap: 8px; border-top: 1px solid var(--border-soft); padding-top: 10px; }
.dmf-h { margin: 0; font-size: 12px; font-weight: 600; color: var(--muted); }
.dmf-help { margin: 0; font-size: 12px; color: var(--muted); line-height: 1.45; display: flex; align-items: center; gap: 6px; }
.dmf-err { margin: 0; font-size: 12px; color: var(--danger-text); overflow-wrap: anywhere; }
.dmf-list { margin: 0 -10px; max-height: 360px; overflow: auto; }
</style>
