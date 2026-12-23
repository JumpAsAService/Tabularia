<script setup lang="ts">
// Administration → Settings: the ClickHouse servers next to the default one (docs/specs/clickhouse-servers.md). Each
// is an engine of its own in the menus; here an administrator adds, tests, changes and removes them. The fields and
// their limits come from the engine; the words are the ones of the default server's settings.
import { computed, nextTick, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ChevronRight, LoaderCircle, Pencil, Plus, Server, Trash2 } from 'lucide-vue-next'
import { errMessage } from '~/composables/useApi'
import { searchHitTarget } from '~/composables/useSearch'
import { useSettingField } from '~/composables/useSettingField'
import {
  CLICKHOUSE_SERVER_NAME, engineUseHit, serverSetting, useClickhouseServers,
  type ClickhouseServer, type ClickhouseServers, type ServerInUse,
} from '~/composables/useClickhouseServers'
import type { PanelSetting, SettingError } from '~/composables/usePanelSettings'
import ClickHouseCheck from '~/components/admin/ClickHouseCheck.vue'
import SettingInput from '~/components/admin/SettingInput.vue'
import Modal from '~/components/ui/Modal.vue'

// defaults: the default server's values in force, by field; a new server's form starts from them
const props = defineProps<{ defaults: Record<string, unknown> }>()
const emit = defineEmits<{ (e: 'changed'): void }>()

const { t, te } = useI18n()
const { confirmAction } = useConfirm()
const toast = useToast()
const api = useClickhouseServers()
const { name: fieldName, help: fieldHelp, formatted, parsed, messageOf, localProblem } = useSettingField()

const state = ref<ClickhouseServers | null>(null)
const error = ref('')
const busy = ref('') // the server being removed

async function load() {
  error.value = ''
  try {
    state.value = await api.list()
  } catch (e) {
    error.value = errMessage(e)
  }
}
onMounted(load)

const servers = computed(() => state.value?.servers ?? [])
const label = (s: ClickhouseServer) => String(s.values.label || s.name)
const address = (s: ClickhouseServer) => `${s.values.host}:${s.values.port ?? ''}`
// `max` is how many there may be next to the default one
const full = computed(() => !!state.value && servers.value.length >= state.value.max)
const noDefault = computed(() => !props.defaults.host)

// ── the form ────────────────────────────────────────────────────────────────

const open = ref(false)
const editing = ref<ClickhouseServer | null>(null) // null: a new server
const name = ref('')
const labelText = ref('')
const typed = ref<Record<string, string>>({})
const refusals = ref<Record<string, SettingError>>({})
const formError = ref('')
const saving = ref(false)

// what each field starts from: the server's own values, or the default server's for a new one
const settings = computed(() => (state.value?.fields ?? []).map((f) => ({
  field: f.field,
  connection: f.connection,
  setting: serverSetting(f, editing.value ? editing.value.values : f.kind === 'secret' ? {} : props.defaults),
})))
type FormField = { field: string, connection: boolean, setting: PanelSetting }
const groups = computed(() => [
  { id: 'connection', fields: settings.value.filter((f) => f.connection) },
  { id: 'limits', fields: settings.value.filter((f) => !f.connection) },
])

const text = (f: FormField) => typed.value[f.field] ?? (f.setting.kind === 'secret' ? '' : formatted(f.setting, f.setting.value))
const isOn = (f: FormField) => (f.field in typed.value ? typed.value[f.field] === 'true' : !!f.setting.value)
const help = (f: FormField) => (te(`clickhouseServers.help.${f.field}`) ? t(`clickhouseServers.help.${f.field}`) : fieldHelp(f.setting))
const placeholder = (f: FormField) => (f.setting.kind !== 'secret' ? '' : t(f.setting.value ? 'panelSettings.secretKeep' : 'panelSettings.secretNotSet'))
function write(f: FormField, s: string) {
  typed.value = { ...typed.value, [f.field]: s }
  const { [f.field]: _gone, ...others } = refusals.value
  refusals.value = others
}
const wrong = (f: FormField) => (f.setting.kind === 'bool' ? '' : localProblem(f.setting, text(f)))
function problem(f: FormField): string {
  const r = refusals.value[f.field]
  // a field nobody touched says nothing until the server refuses it: an empty form is not a list of errors
  if (r) return messageOf(f.setting, r, settings.value.find((x) => x.field === r.other || x.setting.key === r.other)?.setting)
  return f.field in typed.value ? wrong(f) : ''
}

const nameProblem = computed(() => {
  if (editing.value || !name.value) return ''
  if (!CLICKHOUSE_SERVER_NAME.test(name.value)) return t('clickhouseServers.errors.name')
  return servers.value.some((s) => s.name === name.value) ? t('clickhouseServers.errors.taken') : ''
})
const labelProblem = computed(() => {
  if (refusals.value.label) return t(refusals.value.label.code === 'too_long' ? 'panelSettings.errors.too_long' : 'panelSettings.errors.required', { max: state.value?.label_max ?? '' })
  return labelText.value.trim().length > (state.value?.label_max ?? 0) ? t('panelSettings.errors.too_long', { max: state.value?.label_max ?? '' }) : ''
})
const complete = computed(() => !!name.value && !nameProblem.value && !!labelText.value.trim() && !labelProblem.value && !settings.value.some((f) => wrong(f)))

// all the fields, not only the changed ones: a server inherits nothing, one left out would take the engine's default
const values = computed(() => {
  const out: Record<string, unknown> = { label: labelText.value.trim() }
  for (const f of settings.value) {
    if (f.setting.kind === 'bool') { out[f.field] = isOn(f); continue }
    // a password not typed again is not sent (the gateway keeps it); a number shown rounded and not touched goes as it is
    const x = f.setting.kind === 'secret' || f.field in typed.value ? parsed(f.setting, text(f)) : f.setting.value
    if (x !== undefined && x !== null) out[f.field] = x
  }
  return out
})
const pointsElsewhere = computed(() => !!editing.value && ['host', 'port', 'database', 'materialize_database'].some((k) =>
  k in typed.value && values.value[k] !== (editing.value!.values[k] ?? '')))

function edit(s: ClickhouseServer | null) {
  editing.value = s
  name.value = s?.name ?? ''
  labelText.value = s ? String(s.values.label ?? '') : ''
  typed.value = {}
  refusals.value = {}
  formError.value = ''
  open.value = true
}
const check = (v: Record<string, unknown>) => api.check(name.value, v)

async function save() {
  if (!complete.value || saving.value) return
  saving.value = true
  refusals.value = {}
  formError.value = ''
  try {
    state.value = await api.save(name.value, values.value)
    open.value = false
    toast.success(t(editing.value ? 'clickhouseServers.saved' : 'clickhouseServers.added', { label: labelText.value.trim() }))
    emit('changed')
  } catch (e: any) {
    const errors: (SettingError & { field?: string })[] | undefined = e?.data?.detail?.errors
    if (!Array.isArray(errors)) { formError.value = errMessage(e); return }
    const onField: Record<string, SettingError> = {}
    for (const x of errors) {
      if (x.field) onField[x.field] = x
      else formError.value = x.code === 'name' ? t('clickhouseServers.errors.name')
        : t(te(`panelSettings.errors.${x.code}`) ? `panelSettings.errors.${x.code}` : 'panelSettings.errors.invalid', { limit: x.limit ?? '' })
    }
    refusals.value = onField
    nextTick(() => document.querySelector<HTMLElement>('.server-form [aria-invalid="true"]')?.focus())
  } finally {
    saving.value = false
  }
}

// ── removing ────────────────────────────────────────────────────────────────

const inUse = ref<{ server: ClickhouseServer, uses: ClickhouseServer['uses'] } | null>(null)

async function remove(s: ClickhouseServer) {
  if (s.uses.length) { inUse.value = { server: s, uses: s.uses }; return }
  if (!await confirmAction(t('clickhouseServers.confirmRemove', { label: label(s) }), 'remove')) return
  busy.value = s.name
  try {
    await removeNow(s, false)
  } finally {
    busy.value = ''
  }
}

async function removeNow(s: ClickhouseServer, leaveCopies: boolean): Promise<void> {
  try {
    state.value = await api.remove(s.name, leaveCopies)
    toast.success(t('clickhouseServers.removed', { label: label(s) }))
    emit('changed')
  } catch (e: any) {
    const why: ServerInUse | undefined = e?.data?.detail
    if (why?.code === 'in_use') inUse.value = { server: s, uses: why.uses ?? [] }
    else if (why?.code === 'copies_left') {
      const left = t('clickhouseServers.confirmLeave', { label: label(s), prefix: why.prefix ?? '', database: why.database ?? '', error: why.error ?? '' })
      if (await confirmAction(left, 'remove')) return removeNow(s, true)
    } else toast.error(errMessage(e))
  }
}
</script>

<template>
  <details class="servers">
    <summary>
      <ChevronRight :size="14" class="arrow" />
      <Server :size="15" class="group-icon" />
      <span class="title">
        <span class="group-name">{{ $t('clickhouseServers.title') }}</span>
        <span class="lead">{{ $t('clickhouseServers.lead') }}</span>
      </span>
      <span v-if="servers.length" class="muted small">{{ servers.length }}</span>
    </summary>

    <p v-if="error" class="error" role="alert">{{ error }}</p>
    <template v-else-if="state">
      <p class="muted small hint">{{ $t('clickhouseServers.when') }}</p>
      <ul v-if="servers.length" class="list">
        <li v-for="s in servers" :key="s.name">
          <div class="what">
            <strong>{{ label(s) }}</strong> <code>{{ s.engine_id }}</code>
            <span v-if="!s.ready" class="chip waiting" :title="$t('clickhouseServers.notReadyHint')">{{ $t('clickhouseServers.notReady') }}</span>
            <span v-if="!s.allowed" class="chip">{{ $t('adminPanel.notAllowedTag') }}</span>
            <p class="muted small">{{ address(s) }} · {{ $t('clickhouseServers.usedBy', { n: s.uses.length }, s.uses.length) }}</p>
          </div>
          <template v-if="state.editable">
            <button type="button" class="mini" :aria-label="$t('clickhouseServers.edit', { label: label(s) })" :title="$t('clickhouseServers.edit', { label: label(s) })" @click="edit(s)"><Pencil :size="13" /></button>
            <button type="button" class="mini danger" :disabled="busy === s.name" :aria-label="$t('clickhouseServers.remove', { label: label(s) })" :title="$t('clickhouseServers.remove', { label: label(s) })" @click="remove(s)">
              <LoaderCircle v-if="busy === s.name" :size="13" class="spin" /><Trash2 v-else :size="13" />
            </button>
          </template>
        </li>
      </ul>
      <p v-else class="muted small hint">{{ $t('clickhouseServers.none') }}</p>
      <div v-if="state.editable" class="actions">
        <button type="button" :disabled="full || noDefault" @click="edit(null)"><Plus :size="13" /> {{ $t('clickhouseServers.add') }}</button>
        <span v-if="noDefault" class="muted small">{{ $t('clickhouseServers.defaultFirst') }}</span>
        <span v-else-if="full" class="muted small">{{ $t('panelSettings.errors.too_many', { limit: state.max }) }}</span>
      </div>
    </template>
    <p v-else class="muted small hint"><LoaderCircle :size="13" class="spin" /> {{ $t('engineSettings.loading') }}</p>

    <Modal :open="open" :width="720" :title="editing ? $t('clickhouseServers.editTitle', { label: label(editing) }) : $t('clickhouseServers.newTitle')" @close="saving || (open = false)">
      <form class="server-form" novalidate @submit.prevent="save">
        <div class="names">
          <label>
            <span>{{ $t('clickhouseServers.label') }}</span>
            <input v-model="labelText" type="text" autocomplete="off" :aria-invalid="!!labelProblem" :disabled="saving" @input="delete refusals.label" />
            <small v-if="labelProblem" class="error" role="alert">{{ labelProblem }}</small>
            <small v-else class="muted">{{ $t('clickhouseServers.labelHelp') }}</small>
          </label>
          <label>
            <span>{{ $t('clickhouseServers.name') }}</span>
            <input v-model="name" type="text" autocomplete="off" autocapitalize="none" :spellcheck="false" :aria-invalid="!!nameProblem" :disabled="!!editing || saving" />
            <small v-if="nameProblem" class="error" role="alert">{{ nameProblem }}</small>
            <small v-else class="muted">{{ $t('clickhouseServers.nameHelp') }}</small>
          </label>
        </div>
        <p v-if="!editing" class="muted small hint">{{ $t('clickhouseServers.startsFrom') }}</p>

        <section v-for="g in groups" :key="g.id" :aria-labelledby="`server-${g.id}`">
          <h3 :id="`server-${g.id}`">{{ $t(`clickhouseServers.groups.${g.id}`) }}</h3>
          <div v-for="f in g.fields" :key="f.field" class="item">
            <div>
              <label :for="`server-field-${f.field}`" class="name">{{ fieldName(f.setting) }}</label>
              <p class="help">{{ help(f) }}</p>
            </div>
            <div class="value">
              <SettingInput
                :id="`server-field-${f.field}`"
                :setting="f.setting"
                :model-value="text(f)"
                :on="isOn(f)"
                :disabled="saving"
                :changed="false"
                :wrong="!!problem(f)"
                :placeholder="placeholder(f)"
                @update:model-value="write(f, $event)"
              />
              <p v-if="problem(f)" class="error" role="alert">{{ problem(f) }}</p>
            </div>
          </div>
          <ClickHouseCheck v-if="g.id === 'connection'" :values="values" :run="check" :disabled="!complete || saving" />
        </section>
        <p v-if="pointsElsewhere" class="note">{{ $t('clickhouseServers.moved') }}</p>
        <p v-if="formError" class="error" role="alert">{{ formError }}</p>
        <button type="submit" hidden />
      </form>
      <template #footer>
        <button type="button" :disabled="saving" @click="open = false">{{ $t('engineSettings.cancel') }}</button>
        <button type="button" class="primary" :disabled="!complete || saving" @click="save">
          <LoaderCircle v-if="saving" :size="13" class="spin" /> {{ $t('engineSettings.save') }}
        </button>
      </template>
    </Modal>

    <Modal :open="!!inUse" :title="$t('clickhouseServers.inUseTitle', { label: inUse ? label(inUse.server) : '' })" @close="inUse = null">
      <p class="muted small hint">{{ $t('clickhouseServers.inUseLead') }}</p>
      <ul class="uses">
        <li v-for="u in (inUse?.uses ?? []).map(engineUseHit)" :key="`${u.kind}-${u.id}`">
          <span class="muted small">{{ $t(`globalSearch.kind_${u.kind}`) }}</span>
          <NuxtLink :to="searchHitTarget(u)">{{ u.name }}</NuxtLink>
        </li>
      </ul>
    </Modal>
  </details>
</template>

<style scoped>
.servers { background: var(--panel); border: 1px solid var(--border); border-radius: var(--radius); }
.servers > summary { display: flex; align-items: center; gap: 10px; padding: 12px 14px; cursor: pointer; list-style: none; border-radius: var(--radius); }
.servers > summary::-webkit-details-marker { display: none; }
.servers > summary:hover { background: var(--bg-soft); }
.servers > summary:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
.servers[open] > summary { box-shadow: inset 0 -1px 0 var(--border-soft); border-radius: var(--radius) var(--radius) 0 0; }
.arrow { flex: none; color: var(--muted); transition: transform var(--dur-2) ease; }
.servers[open]:not([data-closing]) > summary .arrow { transform: rotate(90deg); }
.group-icon { flex: none; color: var(--muted); }
.title { display: flex; flex-direction: column; min-width: 0; flex: 1; }
.group-name { font-size: 13.5px; font-weight: 600; color: var(--text); }
.lead { font-size: 12px; color: var(--muted); line-height: 1.45; }
.servers > :not(summary) { margin: 12px 14px; }
.small { font-size: 12px; }
.hint { line-height: 1.5; }
.error { margin: 0; font-size: 12px; color: var(--danger); }
.actions { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }

.list { padding: 0; list-style: none; }
.list li { display: flex; align-items: center; gap: 8px; padding: 10px 0; border-top: 1px solid var(--border-soft); }
.list li:first-child { border-top: 0; }
.what { flex: 1; min-width: 0; overflow-wrap: anywhere; }
.what p { margin: 3px 0 0; }
.what code { font-size: 11px; padding: 1px 5px; border-radius: 5px; background: var(--bg-soft); border: 1px solid var(--border-soft); }
.chip { font-size: 10.5px; border-radius: 999px; padding: 1px 8px; border: 1px solid var(--border); background: var(--panel-2); color: var(--muted); white-space: nowrap; }
.chip.waiting { color: var(--accent-hi); border-style: dashed; border-color: color-mix(in srgb, var(--accent) 45%, var(--border)); }

.server-form { display: flex; flex-direction: column; gap: 14px; }
.server-form .hint { margin: 0; }
.names { display: grid; grid-template-columns: 1fr 1fr; gap: 16px; }
.names label { display: flex; flex-direction: column; gap: 5px; font-size: 13px; font-weight: 600; }
.names small { font-weight: 400; line-height: 1.45; }
.server-form h3 { margin: 6px 0 0; font-size: 14px; }
.item { display: grid; grid-template-columns: minmax(0, 1fr) minmax(200px, 260px); gap: 8px 24px; padding: 12px 0; border-top: 1px solid var(--border-soft); }
h3 + .item { border-top: 0; }
.name { font-size: 13px; font-weight: 600; color: var(--text); }
.help { margin: 4px 0 0; font-size: 12px; line-height: 1.5; color: var(--muted); }
.value { display: flex; flex-direction: column; gap: 4px; }
.note { margin: 0; font-size: 12.5px; padding: 8px 10px; border-radius: var(--radius-control); background: var(--bg-soft); border: 1px solid var(--border); }
.uses { margin: 10px 0 0; padding: 0; list-style: none; display: flex; flex-direction: column; gap: 8px; }
.uses li { display: flex; align-items: baseline; gap: 10px; }
.uses li span { flex: 0 0 130px; }

@media (max-width: 720px) {
  .names, .item { grid-template-columns: 1fr; }
  .servers .lead { display: none; }
}
</style>
