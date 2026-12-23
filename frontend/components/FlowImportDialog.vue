<script setup lang="ts">
// The window that follows the choice of a flow's JSON file: what the file refers to (datasources,
// connections, other flows, …) and what in this installation it will be bound to. Nothing is
// written before «Import»; a reference left «to fix» becomes a warning on its node in the editor.
import { computed, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { AlertTriangle, Database, Workflow, Plug, Folder, Terminal, Container, FileCode2, Sigma, Upload, LoaderCircle } from 'lucide-vue-next'
import Modal from '~/components/ui/Modal.vue'
import Select from '~/components/ui/Select.vue'
import EngineReplacedNote from '~/components/EngineReplacedNote.vue'
import { errMessage } from '~/composables/useApi'
import { useFlows, type FlowImportCandidate, type FlowImportPlan, type FlowRefKind } from '~/composables/useFlows'

const props = defineProps<{ plan: FlowImportPlan; file: unknown; fileName: string; projectId: number }>()
const emit = defineEmits<{ (e: 'close'): void; (e: 'imported', id: number): void }>()
const { t } = useI18n()
const flowsApi = useFlows()
const toast = useToast()

const FIX = 'fix'
const KIND_ICON: Record<FlowRefKind, any> = {
  datasource: Database, flow: Workflow, connection: Plug, folder: Folder,
  environment: Terminal, registry: Container, saved_script: FileCode2, bayes_model: Sigma,
}
const kindLabel = (k: string) => t(`flowImport.kind_${k}`)
const path = (folder?: string[]) => (folder ?? []).join(' › ')
const where = (c: { name: string; folder: string[] }) => (c.folder?.length ? `${c.name} (${path(c.folder)})` : c.name)

// a new flow, or (when the name is taken) a new version of the existing one
const mode = ref<'new' | 'version'>('new') // a flow from Git takes no version from a file: only «new» is offered then
// ref -> the chosen id, or «to fix»
const choice = reactive<Record<string, number | string>>({})
for (const r of props.plan.references) choice[r.ref] = r.match ? r.match.id : FIX

function optionsOf(r: FlowImportPlan['references'][number]) {
  const out: { value: number | string; label: string; hint?: string }[] = []
  if (r.match) out.push({ value: r.match.id, label: t('flowImport.found', { name: where(r.match) }) })
  for (const c of r.candidates as FlowImportCandidate[]) {
    if (r.match && c.id === r.match.id) continue
    out.push({ value: c.id, label: c.name, hint: path(c.folder) || undefined })
  }
  out.push({ value: FIX, label: t('flowImport.leaveToFix') })
  return out
}
const isMissing = (ref: string) => choice[ref] === FIX

const busy = ref(false)
const error = ref('')
const nameShown = computed(() => props.plan.name)

async function doImport() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  const matches: Record<string, number | null> = {}
  for (const r of props.plan.references) matches[r.ref] = typeof choice[r.ref] === 'number' ? (choice[r.ref] as number) : null
  try {
    const flow = await flowsApi.importFlow(props.projectId, {
      file: props.file,
      file_name: props.fileName,
      mode: props.plan.existing_flow_git_managed ? 'new' : mode.value,
      ...(mode.value === 'version' && !props.plan.existing_flow_git_managed && props.plan.existing_flow_id != null ? { flow_id: props.plan.existing_flow_id } : {}),
      matches,
    })
    toast.success(t(mode.value === 'version' ? 'flowImport.doneVersion' : 'flowImport.done', { name: flow.name }))
    emit('imported', flow.id)
  } catch (e) {
    error.value = errMessage(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <Modal :open="true" :title="$t('flowImport.title')" :width="720" @close="!busy && emit('close')">
    <div class="fi-body">
      <p class="fi-name"><Workflow :size="15" /> <strong>{{ nameShown }}</strong> <span class="muted">{{ fileName }}</span></p>

      <fieldset v-if="plan.existing_flow_id != null" class="fi-group">
        <legend>{{ $t('flowImport.nameTaken') }}</legend>
        <label class="fi-choice">
          <input v-model="mode" type="radio" value="new" name="fi-mode" />
          <span>{{ $t('flowImport.asNew') }}</span>
        </label>
        <label class="fi-choice" :class="{ off: plan.existing_flow_git_managed }">
          <input v-model="mode" type="radio" value="version" name="fi-mode" :disabled="plan.existing_flow_git_managed" :aria-describedby="plan.existing_flow_git_managed ? 'fi-git-why' : undefined" />
          <span>{{ $t('flowImport.asVersion', { name: nameShown }) }}</span>
        </label>
        <small v-if="plan.existing_flow_git_managed" id="fi-git-why" class="muted" data-testid="fi-git-why">{{ $t('flowImport.versionFromGit') }}</small>
      </fieldset>
      <!-- a new version keeps the engines of the flow that is here -->
      <EngineReplacedNote v-if="mode === 'new'" :engines="plan.engines" />

      <section v-if="plan.references.length">
        <h3 class="fi-h">{{ $t('flowImport.referencesTitle') }}</h3>
        <p class="muted fi-hint">{{ $t('flowImport.referencesHint') }}</p>
        <table class="fi-table">
          <thead>
            <tr>
              <th>{{ $t('flowImport.colKind') }}</th>
              <th>{{ $t('flowImport.colInFile') }}</th>
              <th>{{ $t('flowImport.colHere') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="r in plan.references" :key="r.ref" :class="{ missing: isMissing(r.ref) }">
              <td class="fi-kind"><component :is="KIND_ICON[r.kind] ?? Folder" :size="14" /> {{ kindLabel(r.kind) }}</td>
              <td class="fi-file">
                <strong>{{ r.name ?? r.ref }}</strong>
                <small v-if="path(r.folder)" class="muted">{{ path(r.folder) }}</small>
              </td>
              <td class="fi-pick">
                <Select v-model="choice[r.ref]" :options="optionsOf(r)" :disabled="busy" :aria-label="$t('flowImport.pickFor', { name: r.name ?? r.ref })" />
                <small v-if="isMissing(r.ref)" class="fi-warn"><AlertTriangle :size="11" /> {{ r.note || $t('flowImport.willBeToFix') }}</small>
                <small v-else-if="r.note" class="muted">{{ r.note }}</small>
              </td>
            </tr>
          </tbody>
        </table>
      </section>
      <p v-else class="muted">{{ $t('flowImport.noReferences') }}</p>

      <section v-if="plan.uploads.length">
        <h3 class="fi-h"><Upload :size="14" /> {{ $t('flowImport.uploadsTitle') }}</h3>
        <p class="muted fi-hint">{{ $t('flowImport.uploadsHint') }}</p>
        <ul class="fi-uploads">
          <li v-for="u in plan.uploads" :key="u"><code>{{ u }}</code></li>
        </ul>
      </section>

      <p v-if="error" class="fi-error" role="alert">{{ error }}</p>
    </div>
    <template #footer>
      <span class="fi-spacer" />
      <button :disabled="busy" @click="emit('close')">{{ $t('flowImport.cancel') }}</button>
      <button class="primary" :disabled="busy" :aria-busy="busy" @click="doImport">
        <LoaderCircle v-if="busy" :size="14" class="spin" /> {{ $t('flowImport.import') }}
      </button>
    </template>
  </Modal>
</template>

<style scoped>
.fi-spacer { flex: 1; }
.fi-body { display: flex; flex-direction: column; gap: 12px; }
.fi-name { display: flex; align-items: center; gap: 8px; margin: 0; flex-wrap: wrap; }
.fi-group { border: 1px solid var(--border); border-radius: var(--radius); padding: 8px 12px 10px; margin: 0; display: flex; flex-direction: column; gap: 6px; }
.fi-group legend { font-size: 12px; color: var(--muted); padding: 0 4px; }
.fi-choice { display: flex; gap: 8px; align-items: center; cursor: pointer; }
.fi-choice.off { cursor: not-allowed; opacity: 0.6; }
.fi-h { margin: 0; font-size: 13px; display: flex; align-items: center; gap: 6px; }
.fi-hint { margin: 2px 0 6px; font-size: 12px; }
.fi-table { width: 100%; border-collapse: collapse; font-size: 13px; }
.fi-table th { text-align: left; font-size: 11px; font-weight: 600; color: var(--muted); padding: 4px 8px; border-bottom: 1px solid var(--border); }
.fi-table td { padding: 6px 8px; vertical-align: top; border-bottom: 1px solid var(--border); }
.fi-table tr.missing td { background: color-mix(in srgb, var(--warning) 10%, transparent); }
.fi-kind { white-space: nowrap; display: table-cell; }
.fi-kind :deep(svg) { vertical-align: -2px; margin-right: 4px; }
.fi-file { display: flex; flex-direction: column; gap: 1px; min-width: 0; }
.fi-file small { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.fi-pick { min-width: 220px; }
.fi-pick small { display: flex; align-items: center; gap: 4px; margin-top: 3px; font-size: 11px; }
.fi-warn { color: var(--warning); }
.fi-uploads { margin: 0; padding-left: 18px; }
.fi-error { margin: 0; color: var(--danger); font-size: 13px; }
</style>
