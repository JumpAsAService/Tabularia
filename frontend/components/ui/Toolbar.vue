<script setup lang="ts">
import BrandMark from '~/components/ui/BrandMark.vue'
import CopyMark from '~/components/ui/CopyMark.vue'
import HelpMark from '~/components/ui/HelpMark.vue'
import FlowCheck from '~/components/ui/FlowCheck.vue'
import FlowOptions from '~/components/ui/FlowOptions.vue'
import RunBeacon from '~/components/ui/RunBeacon.vue'
import type { FlowCheck as Check } from '~/composables/flowOpening'
import { computed, ref } from 'vue'
import { DATA_FILE_ACCEPT } from '~/composables/fileDrop'
import { useI18n } from 'vue-i18n'
import { keyNames, platformIsMac } from '~/composables/appKeys'
import {
  Upload,
  Plus,
  Play,
  Save,
  Send,
  CheckCircle2,
  XCircle,
  LoaderCircle,
  ArrowLeft,
  LogOut,
  Cpu,
} from 'lucide-vue-next'

const { t } = useI18n()

const props = defineProps<{
  status: string
  statusKind?: 'info' | 'ok' | 'error' | 'busy'
  busy?: boolean
  canRun?: boolean
  // saving the flow
  flowName?: string
  projects?: { id: number; name: string }[]
  projectId?: number | null
  // the flow's DEVELOPMENT engine (the one the editor works with)
  engine?: string
  // PRODUCTION engine (scheduled runs); null/equal = no difference to show
  productionEngine?: string | null
  // the flow's «save memory» option, and whether it may be switched now
  saveMemory?: boolean
  optionsLocked?: boolean
  // observer: tries the transformations, does not save, run or upload. The server enforces
  // the same things anyway; here the buttons that would lead to a 403 are removed
  readOnly?: boolean
  // changes not saved yet (the editor decides)
  dirty?: boolean
  /** published a moment ago, from here: its mark is a tick instead of the dot */
  justPublished?: boolean
  /** the flow was saved a moment ago: «Save» wears a tick */
  justSaved?: boolean
  // the published version (what the schedule runs); null = never published. has-unpublished:
  // the draft differs from it (always so for a flow never published)
  publishedVersion?: number | null
  hasUnpublished?: boolean
  // «Publish» is for whoever may edit; it waits for a flow that was never saved to be saved
  canPublish?: boolean
  // the flow comes from Git: nothing to save or publish here (it is changed in the repository)
  gitManaged?: boolean
  // a save is under way: Save and Publish wait for it (a second click would save twice)
  saving?: boolean
  // the draft IS the published version: there is nothing to publish
  nothingToPublish?: boolean
  publishing?: boolean
  // a saved flow on its way, of which not even the name is known: nothing is said of it yet
  unknown?: boolean
  // the canvas is the copy kept from before, and nothing can be saved over it until its version is confirmed
  check?: Check
}>()

// the keys of this keyboard: ⌘S on a Mac, Ctrl+S elsewhere
const keys = keyNames(platformIsMac())
const saveTitle = computed(() => (props.check ? t('flowOpening.checkingWhy') : `${t('toolbar.saveFlowTitle')} (${keys.chord(keys.mod, 'S')})`))
// why Publish is off (null: it is on); read by assistive technology too, not only in the tooltip
const publishWhy = computed(() => (!props.canPublish ? t('flowPublish.saveFirst') : props.nothingToPublish ? t('flowPublish.nothingToPublish') : null))

const ENGINE_LABELS: Record<string, string> = { polars: 'Polars', duckdb: 'DuckDB', chdb: 'chDB', clickhouse: 'ClickHouse' }
const { engineCatalog } = usePreferredEngine()
// an additional ClickHouse server has the label its administrator gave it
const labelOf = (id?: string | null) => (id ? ENGINE_LABELS[id] ?? engineCatalog.value.find((e) => e.id === id)?.label ?? id : 'Polars')
// readable label of the current engine
const engineLabel = computed(() => labelOf(props.engine))
const badgeClass = computed(() => {
  const family = engineFamily(props.engine ?? '')
  return family in ENGINE_LABELS ? family : 'polars'
})
const hasProdDiff = computed(() => !!props.productionEngine && props.productionEngine !== (props.engine || 'polars'))
const flowEngines = computed(() => [props.engine || 'polars', ...(hasProdDiff.value ? [props.productionEngine!] : [])]
  .map((id) => ({ id, label: labelOf(id) })))
const engineTitle = computed(() =>
  hasProdDiff.value
    ? t('toolbar.engineTitleProd', { engine: engineLabel.value, prod: labelOf(props.productionEngine) })
    : t('toolbar.engineTitle', { engine: engineLabel.value }),
)
// the compact state beside the name: published (v12) / changes not published / never published
const publishState = computed<'published' | 'changes' | 'never'>(() =>
  props.publishedVersion == null ? 'never' : props.hasUnpublished ? 'changes' : 'published')
const publishLabel = computed(() =>
  publishState.value === 'published' ? t('flowPublish.statePublished', { n: props.publishedVersion })
    : publishState.value === 'changes' ? t('flowPublish.stateChanges') : t('flowPublish.stateNever'))
const emit = defineEmits<{
  (e: 'upload', files: File[]): void
  (e: 'add-op'): void
  (e: 'add-source'): void
  (e: 'run'): void
  (e: 'save'): void
  (e: 'publish'): void
  (e: 'update:saveMemory', on: boolean): void
  (e: 'update:flowName', name: string): void
  (e: 'logout'): void
  (e: 'check-again'): void
  (e: 'update:projectId', id: number | null): void
}>()

// «Upload file» is a real button (the same hover, press and focus as its neighbours, and
// reachable by keyboard) that opens a hidden file input
const fileInput = ref<HTMLInputElement | null>(null)
function onFile(ev: Event) {
  const input = ev.target as HTMLInputElement
  const files = Array.from(input.files ?? [])
  if (files.length) emit('upload', files)
  input.value = '' // allows reloading the same file
}

// state icon: spinner while working, green check on success, red X on error
const statusIcon = computed(() => {
  switch (props.statusKind) {
    case 'ok': return CheckCircle2
    case 'error': return XCircle
    case 'busy': return LoaderCircle
    default: return null
  }
})
</script>

<template>
  <div class="toolbar-inner">
    <strong class="brand"><BrandMark :size="20" /> Tabularia</strong>

    <!-- the flow's run engine -->
    <span v-if="unknown" class="sk enginebadge-sk" aria-hidden="true" />
    <span
      v-else
      class="enginebadge"
      :class="badgeClass"
      :title="engineTitle"
    >
      <Cpu :size="12" /> {{ engineLabel }}<span v-if="hasProdDiff" class="prod">→ {{ labelOf(productionEngine) }}</span>
    </span>
    <FlowOptions
      v-if="!unknown"
      :save-memory="!!saveMemory"
      :engines="flowEngines"
      :read-only="optionsLocked"
      @update:save-memory="emit('update:saveMemory', $event)"
    />

    <!-- flow name + destination + save -->
    <span v-if="unknown" class="sk flowname-sk" aria-hidden="true" />
    <input
      v-else
      class="flowname"
      type="text"
      :value="flowName"
      :placeholder="$t('toolbar.flowNamePlaceholder')"
      :aria-label="$t('toolbar.flowNamePlaceholder')"
      :readonly="gitManaged"
      :title="flowName || undefined"
      @beforeinput="check && $event.preventDefault()"
      @input="emit('update:flowName', ($event.target as HTMLInputElement).value)"
    />
    <span v-if="dirty && !gitManaged" class="unsaved" :title="$t('toolbar.unsavedTitle')"><span class="dot" aria-hidden="true" />{{ $t('toolbar.unsaved') }}</span>
    <!-- a copy whose version is being checked says so in the place of its state, which is the copy's too: the bar keeps its width -->
    <FlowCheck :state="check ?? null" @again="emit('check-again')">
      <span v-if="!gitManaged && !unknown" class="pubstate" :class="publishState" data-testid="publish-state">
        <CopyMark v-if="justPublished && publishState === 'published'" done :size="12" />
        <span v-else class="dot" aria-hidden="true" />{{ publishLabel }}
        <HelpMark path="capabilities/flows#draft-and-published-version" :label="$t('flowPublish.helpLabel')">{{ $t('flowPublish.help') }}</HelpMark>
      </span>
    </FlowCheck>
    <Select
      v-if="projects?.length && projectId === null"
      class="projsel"
      :model-value="projectId"
      :options="projects.map((p) => ({ value: p.id, label: p.name }))"
      :placeholder="$t('toolbar.folderPlaceholder')"
      :aria-label="$t('toolbar.folderPlaceholder')"
      @update:model-value="emit('update:projectId', $event)"
    />
    <button v-if="!readOnly && !gitManaged" :disabled="busy || saving" :title="saveTitle" :aria-keyshortcuts="keys.mac ? 'Meta+S' : 'Control+S'" @click="emit('save')"><CopyMark v-if="justSaved" done :size="15" /><LoaderCircle v-else-if="check === 'running'" :size="15" class="spin" /><Save v-else :size="15" /> {{ $t('toolbar.save') }}</button>
    <button v-if="!readOnly && !gitManaged" data-testid="publish-button" :disabled="busy || saving || publishing || !!publishWhy" :title="publishWhy ?? $t('flowPublish.buttonTitle')" :aria-describedby="publishWhy ? 'publish-why' : undefined" @click="emit('publish')"><Send :size="15" /> {{ $t('flowPublish.button') }}</button>
    <span v-if="!readOnly && !gitManaged && publishWhy" id="publish-why" class="sr-only">{{ publishWhy }}</span>

    <span class="sep" />

    <template v-if="!readOnly && !gitManaged">
      <button type="button" @click="fileInput?.click()"><Upload :size="15" /> {{ $t('toolbar.uploadFile') }}</button>
      <input
        ref="fileInput"
        class="fileinput"
        type="file"
        tabindex="-1"
        aria-hidden="true"
        multiple
        :accept="DATA_FILE_ACCEPT"
        @change="onFile"
      />
    </template>

    <button v-if="!readOnly && !gitManaged" @click="emit('add-source')"><Plus :size="15" /> {{ $t('toolbar.source') }}</button>
    <button v-if="!gitManaged" @click="emit('add-op')"><Plus :size="15" /> {{ $t('toolbar.operation') }}</button>
    <button v-if="!readOnly" class="primary" :disabled="!canRun || busy" @click="emit('run')"><Play :size="15" /> {{ $t('toolbar.run') }}</button>

    <span class="status muted" :class="statusKind" :title="status || undefined">
      <component
        :is="statusIcon"
        v-if="statusIcon"
        :size="15"
        :class="{ spin: statusKind === 'busy' }"
      />
      <span class="said">{{ status }}</span>
    </span>

    <!-- navigation: INSIDE the bar, so it never covers the run's state -->
    <span class="sep" />
    <RunBeacon />
    <MemoryGauge compact />
    <span class="sep" />
    <NuxtLink :to="projectId ? `/explore?folder=${projectId}` : '/explore'" class="navbtn"><ArrowLeft :size="13" /> {{ $t('nav.explore') }}</NuxtLink>
    <button class="navbtn" :title="$t('toolbar.logoutTitle')" :aria-label="$t('toolbar.logoutTitle')" @click="emit('logout')"><LogOut :size="13" /></button>
  </div>
</template>

<style scoped>
/* unsaved changes: a dot and a word, next to the flow's name */
.unsaved { display: inline-flex; align-items: center; gap: 5px; font-size: 11.5px; color: var(--warning); white-space: nowrap; }
.pubstate { display: inline-flex; align-items: center; gap: 5px; font-size: 11.5px; color: var(--muted); white-space: nowrap; }
.pubstate .dot { width: 7px; height: 7px; border-radius: 50%; background: currentColor; }
.pubstate.published { color: var(--accent-2); }
.pubstate.changes { color: var(--warning); }
.unsaved .dot { width: 7px; height: 7px; border-radius: 50%; background: currentColor; }
.toolbar-inner {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px 10px;
  padding: 8px 12px;
}
.brand { display: inline-flex; align-items: center; gap: 6px; }
/* run engine badge */
.enginebadge {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 3px 8px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 600;
  letter-spacing: 0.02em;
  border: 1px solid transparent;
  white-space: nowrap;
  cursor: default;
}
.enginebadge.polars { color: color-mix(in srgb, #6ee7b7 var(--enc-text-mix), var(--text)); background: rgba(110, 231, 183, 0.12); border-color: rgba(110, 231, 183, 0.35); }
.enginebadge.duckdb { color: color-mix(in srgb, #fbbf24 var(--enc-text-mix), var(--text)); background: rgba(251, 191, 36, 0.12); border-color: rgba(251, 191, 36, 0.35); }
.enginebadge.chdb { color: color-mix(in srgb, #fb923c var(--enc-text-mix), var(--text)); background: rgba(251, 146, 60, 0.12); border-color: rgba(251, 146, 60, 0.35); }
.enginebadge.clickhouse { color: color-mix(in srgb, #60a5fa var(--enc-text-mix), var(--text)); background: rgba(96, 165, 250, 0.12); border-color: rgba(96, 165, 250, 0.35); }
.enginebadge .prod { margin-left: 5px; opacity: 0.8; font-weight: 500; }
/* in a narrow window the name gives way first, then the bar takes a second row: the buttons stay
   whole, each on one line */
.flowname, .flowname-sk { flex: 100 1 90px; width: 90px; max-width: 170px; }
.flowname-sk { height: 32px; border-radius: var(--radius-control); }
.enginebadge-sk { width: 78px; height: 23px; border-radius: 999px; }
.toolbar-inner > button, .navbtn, .brand { flex: none; white-space: nowrap; }
.projsel { width: 140px; }
.sep { width: 1px; align-self: stretch; background: var(--border); }
/* only the room the bar has left: a long message is cut short, it never squeezes the buttons */
.status {
  flex: 1 1 0;
  justify-content: flex-end;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  white-space: nowrap;
}
.status .said { overflow: hidden; text-overflow: ellipsis; }
.status svg { flex: none; }
.status.ok { color: var(--accent-2); }
.status.error { color: var(--danger); }
.navbtn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 12px;
  padding: 5px 10px;
  background: var(--panel-2);
  border: 1px solid var(--border);
  border-radius: var(--radius-small);
  color: var(--text);
  text-decoration: none;
  white-space: nowrap;
  cursor: pointer;
}
.navbtn {
  transition: border-color var(--dur-2), box-shadow var(--dur-2), transform var(--dur-1) ease-out;
}
.navbtn:hover { border-color: var(--accent); box-shadow: var(--shadow-1); }
.navbtn:active { transform: scale(0.97); }
.fileinput { display: none; }
</style>
