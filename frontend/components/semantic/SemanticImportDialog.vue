<script setup lang="ts">
// The window that follows the choice of a semantic model's JSON file: what the file refers to (datasources, the
// folder a materialized model writes to) and what in this installation it will be bound to. Nothing is written
// before «Import», and what is written is a draft: never published by an import. A datasource cannot be left out
// (the model would not stand); the materialized folder may be, and the draft is then live.
// docs/specs/semantic-model-git.md, step 1.
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { AlertTriangle, Database, Folder, LoaderCircle, Cuboid, ShieldAlert } from 'lucide-vue-next'
import Modal from '~/components/ui/Modal.vue'
import Select from '~/components/ui/Select.vue'
import { errMessage } from '~/composables/useApi'
import {
  canImport, clashOf, engineWarning, importBody, initialChoice, isPermissions, leftLive, matchesOf, IMPORT_NONE, importOptionsOf, importPathOf, replaceLoss,
  unmatched, withColumnsOf, withMissingColumns, type Choice, type ImportMode,
} from '~/composables/semanticImport'
import { useSemanticModels, type SemanticImportPlan } from '~/composables/useSemanticModels'

const props = defineProps<{ plan: SemanticImportPlan; file: unknown; fileName: string; projectId: number }>()
const emit = defineEmits<{ (e: 'close'): void; (e: 'imported', id: number): void }>()
const { t } = useI18n()
/** What holds a reference, in the page's language (a place this page does not know, in the words of the server). */
const PLACES = ['facts', 'table', 'loose', 'row_rule', 'materialized']
const placesOf = (r: SemanticImportReference) => r.where.map((words, i) => {
  const p = r.places?.[i]
  return p && PLACES.includes(p.place) ? t(`semanticImport.place_${p.place}`, { name: p.name ?? '' }) : words
})
const api = useSemanticModels()
const toast = useToast()

// the plan is asked again after each choice, so that the columns a datasource lacks follow the datasource chosen
const plan = ref<SemanticImportPlan>(props.plan)
const choice = reactive<Choice>(initialChoice(props.plan))
const mode = ref<ImportMode>('new')

const words = computed(() => ({
  found: (name: string) => t('semanticImport.found', { name }),
  choose: t('semanticImport.choose'),
  leaveLive: t('semanticImport.leaveLive'),
}))
const optionsFor = (r: SemanticImportPlan['references'][number]) => importOptionsOf(r, words.value)
const KIND_ICON = { datasource: Database, folder: Folder } as const

// the draft being replaced is the one model that may keep its table
const replacing = () => (mode.value === 'replace_draft' ? plan.value.existing?.id : undefined)
let asking = 0
async function chosen(ref: string, v: unknown) {
  choice[ref] = typeof v === 'number' ? v : IMPORT_NONE
  const mine = ++asking
  try {
    const again = await api.planImport(props.projectId, props.file, matchesOf(plan.value, choice), replacing())
    if (mine === asking) plan.value = withColumnsOf(plan.value, again)
  } catch {
    /* the warnings stay as they were: the import checks everything again */
  }
}

const missingChoices = computed(() => unmatched(plan.value, choice))
const lacking = computed(() => withMissingColumns(plan.value, choice))
const live = computed(() => leftLive(plan.value, choice))
const engine = computed(() => engineWarning(plan.value))
const clash = computed(() => clashOf(plan.value, choice))
watch(mode, () => { void chosenAgain() })
async function chosenAgain() {
  const mine = ++asking
  try {
    const again = await api.planImport(props.projectId, props.file, matchesOf(plan.value, choice), replacing())
    if (mine === asking) plan.value = withColumnsOf(plan.value, again)
  } catch { /* as above */ }
}
const loss = computed(() => replaceLoss(plan.value))
const ready = computed(() => canImport(plan.value, choice, mode.value))

const busy = ref(false)
const error = ref('')

async function doImport() {
  if (busy.value || !ready.value) return
  busy.value = true
  error.value = ''
  try {
    const model = await api.importModel(props.projectId, importBody(plan.value, choice, mode.value, props.file, props.fileName))
    toast.success(t(mode.value === 'replace_draft' ? 'semanticImport.doneReplaced' : 'semanticImport.done', { name: model.name }))
    emit('imported', model.id)
  } catch (e) {
    error.value = errMessage(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <Modal :open="true" :title="$t('semanticImport.title')" :width="760" @close="!busy && emit('close')">
    <div class="si-body">
      <p class="si-name"><Cuboid :size="15" /> <strong>{{ plan.name }}</strong> <span class="muted">{{ fileName }}</span></p>
      <p v-if="plan.description" class="muted si-desc">{{ plan.description }}</p>

      <fieldset v-if="plan.existing" class="si-group" data-existing>
        <legend>{{ $t('semanticImport.nameTaken') }}</legend>
        <label class="si-choice">
          <input v-model="mode" type="radio" value="new" name="si-mode" />
          <span>{{ $t('semanticImport.asNew') }}</span>
        </label>
        <label class="si-choice">
          <input v-model="mode" type="radio" value="replace_draft" name="si-mode" />
          <span>{{ $t('semanticImport.asReplace', { name: plan.name }) }}</span>
        </label>
        <small v-if="mode === 'replace_draft'" class="si-loss" :class="{ danger: loss !== 'same' }" role="status" data-loss>
          <ShieldAlert :size="12" /> {{ $t(`semanticImport.loss_${loss}`, { name: plan.name }) }}
        </small>
      </fieldset>

      <section v-if="plan.references.length">
        <h3 class="si-h">{{ $t('semanticImport.referencesTitle') }}</h3>
        <p class="muted si-hint">{{ $t('semanticImport.referencesHint') }}</p>
        <table class="si-table">
          <thead>
            <tr>
              <th>{{ $t('semanticImport.colKind') }}</th>
              <th>{{ $t('semanticImport.colInFile') }}</th>
              <th>{{ $t('semanticImport.colHere') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="r in plan.references" :key="r.ref" :class="{ missing: r.role !== 'materialized' && choice[r.ref] === IMPORT_NONE }" :data-ref="r.ref">
              <td class="si-kind"><component :is="KIND_ICON[r.kind] ?? Folder" :size="14" /> {{ $t(`semanticImport.kind_${r.kind}`) }}</td>
              <td class="si-file">
                <strong>{{ r.name ?? r.ref }}</strong>
                <small v-if="importPathOf(r.folder)" class="muted">{{ importPathOf(r.folder) }}</small>
                <small v-if="r.where.length" class="muted">{{ $t('semanticImport.usedIn', { where: placesOf(r).join(', ') }) }}</small>
                <small v-if="isPermissions(r)" class="si-perm" data-permissions><ShieldAlert :size="11" /> {{ $t('semanticImport.permissionsNote') }}</small>
              </td>
              <td class="si-pick">
                <Select :model-value="choice[r.ref]" :options="optionsFor(r)" :disabled="busy" :aria-label="$t('semanticImport.pickFor', { name: r.name ?? r.ref })"
                        @update:model-value="(v: unknown) => chosen(r.ref, v)" />
                <small v-if="r.role !== 'materialized' && choice[r.ref] === IMPORT_NONE" class="si-warn">
                  <AlertTriangle :size="11" /> {{ isPermissions(r) ? $t('semanticImport.mustChoosePermissions') : $t('semanticImport.mustChoose') }}
                </small>
                <small v-else-if="r.role === 'materialized' && choice[r.ref] === IMPORT_NONE" class="si-warn" data-live>
                  <AlertTriangle :size="11" /> {{ $t('semanticImport.willBeLive') }}
                </small>
                <small v-else-if="r.kind === 'datasource' && typeof choice[r.ref] === 'number' && r.columns_known && r.missing.length" class="si-warn" data-missing>
                  <AlertTriangle :size="11" /> {{ $t('semanticImport.missingColumns', { columns: r.missing.join(', ') }) }}
                </small>
              </td>
            </tr>
          </tbody>
        </table>
      </section>

      <p v-if="live" class="si-note" role="status">{{ $t('semanticImport.liveNote') }}</p>
      <p v-if="clash" class="si-note" role="status" data-clash>
        <AlertTriangle :size="12" />
        {{ clash.model ? $t(`semanticImport.clash_${clash.reason}`, { name: clash.name, model: clash.model }) : $t('semanticImport.clash_unseen', { name: clash.name }) }}
      </p>
      <p v-if="lacking.length" class="si-note" role="status">{{ $t('semanticImport.verifyNote') }}</p>
      <p v-if="engine" class="si-note" role="status" data-engine>
        <AlertTriangle :size="12" /> {{ $t('semanticImport.engineWarn', { engine: engine.name }) }}
        <template v-if="engine.usable.length"> {{ $t('semanticImport.engineUsable', { engines: engine.usable.join(', ') }) }}</template>
      </p>
      <p class="muted si-draft">{{ $t('semanticImport.draftNote') }}</p>

      <p v-if="error" class="si-error" role="alert">{{ error }}</p>
    </div>
    <template #footer>
      <small v-if="missingChoices.length" class="muted si-left">{{ $t('semanticImport.stillToChoose', { n: missingChoices.length }, missingChoices.length) }}</small>
      <span class="si-spacer" />
      <button :disabled="busy" @click="emit('close')">{{ $t('semanticImport.cancel') }}</button>
      <button class="primary" :disabled="busy || !ready" :aria-busy="busy" data-import @click="doImport">
        <LoaderCircle v-if="busy" :size="14" class="spin" /> {{ $t('semanticImport.import') }}
      </button>
    </template>
  </Modal>
</template>

<style scoped>
.si-spacer { flex: 1; }
.si-body { display: flex; flex-direction: column; gap: 12px; }
.si-name { display: flex; align-items: center; gap: 8px; margin: 0; flex-wrap: wrap; }
.si-desc { margin: -6px 0 0; font-size: 12px; }
.si-group { border: 1px solid var(--border); border-radius: var(--radius); padding: 8px 12px 10px; margin: 0; display: flex; flex-direction: column; gap: 6px; }
.si-group legend { font-size: 12px; color: var(--muted); padding: 0 4px; }
.si-choice { display: flex; gap: 8px; align-items: center; cursor: pointer; }
.si-loss { display: flex; align-items: center; gap: 4px; font-size: 12px; color: var(--muted); }
.si-loss.danger { color: var(--warning); }
.si-h { margin: 0; font-size: 13px; }
.si-hint { margin: 2px 0 6px; font-size: 12px; }
.si-table { width: 100%; border-collapse: collapse; font-size: 13px; }
.si-table th { text-align: left; font-size: 11px; font-weight: 600; color: var(--muted); padding: 4px 8px; border-bottom: 1px solid var(--border); }
.si-table td { padding: 6px 8px; vertical-align: top; border-bottom: 1px solid var(--border); }
.si-table tr.missing td { background: color-mix(in srgb, var(--warning) 10%, transparent); }
.si-kind { white-space: nowrap; display: table-cell; }
.si-kind :deep(svg) { vertical-align: -2px; margin-right: 4px; }
.si-file { display: flex; flex-direction: column; gap: 1px; min-width: 0; }
.si-file small { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.si-perm { display: flex; align-items: center; gap: 4px; color: var(--warning); white-space: normal !important; }
.si-pick { min-width: 240px; }
.si-pick small { display: flex; align-items: center; gap: 4px; margin-top: 3px; font-size: 11px; }
.si-warn { color: var(--warning); }
.si-note { margin: 0; font-size: 12px; display: flex; align-items: center; gap: 6px; color: var(--warning); }
.si-draft { margin: 0; font-size: 12px; }
.si-left { align-self: center; }
.si-error { margin: 0; color: var(--danger); font-size: 13px; }
</style>
