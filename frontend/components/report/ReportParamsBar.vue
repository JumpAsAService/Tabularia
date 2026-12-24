<script setup lang="ts">
// The report's parameters as a form, in one band above the pages: a field per parameter
// by its type (text, number, date, yes/no), a list when it has choices (several at once
// when it takes several), the required ones marked, and «View report». The values are
// texts, as a link carries them: `''` (or `[]`) is an empty field, which is no value for
// an optional parameter, whatever its default; a required one asks for a value. The owner
// keeps them in the address (pages/report.vue). A value that is complete says so
// (`commit`): the owner may apply it with no button (composables/reportAutoApply.ts).
import { useI18n } from 'vue-i18n'
import { Eye, LoaderCircle, TriangleAlert } from 'lucide-vue-next'
import type { ReportFormValue as FormValue, ReportParameter } from '~/composables/useReports'
import type { ParamControl } from '~/composables/reportAutoApply'
import Select from '~/components/ui/Select.vue'
import ReportMultiSelect from '~/components/report/ReportMultiSelect.vue'

const props = defineProps<{
  parameters: ReportParameter[]
  modelValue: Record<string, FormValue>
  /** per parameter: why its value does not fit (required, refused by the server) */
  errors?: Record<string, string>
  busy?: boolean
  /** what the button says, where it is not a report that is shown */
  submitLabel?: string
  /** the fields whose values are on their way: a thin line under each */
  running?: string[]
  /** values apply by themselves: the button steps back until something waits for it */
  quiet?: boolean
  /** why values here wait for the button: its room is held from the start, so nothing moves when `slow` says it */
  note?: string
  slow?: boolean
}>()
const emit = defineEmits<{
  (e: 'update:modelValue', v: Record<string, FormValue>): void
  (e: 'submit'): void
  (e: 'commit', name: string, control: ParamControl, value: FormValue): void
  /** a value is being written again: what waited to apply it must not */
  (e: 'hold', name: string): void
}>()

const { t } = useI18n()
// one bar per page: the page focuses a field by its id (rp-field-<name>)
const fieldId = (p: ReportParameter) => `rp-field-${p.name}`
const msgId = (p: ReportParameter) => `rp-field-${p.name}-msg`

function set(name: string, v: FormValue) {
  emit('update:modelValue', { ...props.modelValue, [name]: v })
}
function pick(p: ReportParameter, v: FormValue) {
  set(p.name, v)
  emit('commit', p.name, control(p), v)
}
// a date typed by hand reads as complete at every digit of its day and of its month: it applies at
// Enter (the form's submit) or on leaving the field, and only the calendar's applies at once
let typing = false // keys since the last pointer press: the change is theirs
let unsent = '' // the field typed in and not yet given
let half = false // a piece of the date is missing: not «no date», which the field then reads
function dateKey(e: KeyboardEvent, name: string) {
  if (['Tab', 'Shift', 'Escape', 'Control', 'Meta', 'Alt'].includes(e.key)) return
  if (e.key === 'Enter') { unsent = ''; return }
  typing = true
  unsent = name
  emit('hold', name)
}
function dateChange(e: Event, name: string) {
  if (typing) return
  unsent = ''
  emit('commit', name, 'date', (e.target as HTMLInputElement).value)
}
function dateLeft(e: Event, name: string) {
  typing = false
  if (unsent !== name) return
  unsent = ''
  const input = e.target as HTMLInputElement
  if (!half && !input.validity.badInput) emit('commit', name, 'date', input.value)
}
function typed(p: ReportParameter, input: HTMLInputElement) {
  // read before the value is written back, which empties a date half erased
  if (control(p) === 'date') half = input.validity.badInput
  set(p.name, input.value)
}
const text = (name: string) => {
  const v = props.modelValue[name]
  return Array.isArray(v) ? v.join(', ') : v ?? ''
}
const list = (name: string) => {
  const v = props.modelValue[name]
  return Array.isArray(v) ? v : v ? [v] : []
}

// an optional parameter can be left empty, a default or not: its lists offer «Any»
const canBeEmpty = (p: ReportParameter) => !p.required
const placeholder = (p: ReportParameter) => (p.required ? '' : t('report.anyValue'))

const choiceOptions = (p: ReportParameter) => (p.choices ?? []).map((c) => ({ value: String(c.value), label: c.label ?? String(c.value) }))
const singleOptions = (p: ReportParameter) => [
  ...(canBeEmpty(p) ? [{ value: '', label: t('report.anyValue') }] : []),
  ...choiceOptions(p),
]
const booleanOptions = (p: ReportParameter) => [
  ...(canBeEmpty(p) ? [{ value: '', label: t('report.anyValue') }] : []),
  { value: 'true', label: t('report.yes') },
  { value: 'false', label: t('report.no') },
]
function control(p: ReportParameter): ParamControl {
  if (p.choices && !p.choices_truncated) return p.multi ? 'multi' : 'choice'
  if (p.type === 'boolean' && !p.multi) return 'boolean'
  if (p.type === 'date' && !p.multi) return 'date'
  return p.type === 'number' ? 'number' : 'text'
}
function hint(p: ReportParameter): string {
  if (p.choices_error) return ''
  if (p.choices_truncated) return t('report.choicesTruncated')
  if (p.multi && !p.choices) return t('report.multiHint')
  return ''
}
const anyRequired = (ps: ReportParameter[]) => ps.some((p) => p.required)
</script>

<template>
  <form class="pbar" novalidate @submit.prevent="emit('submit')">
    <div v-for="p in parameters" :key="p.name" class="pf" :class="{ invalid: !!errors?.[p.name] }">
      <Transition name="run"><span v-if="running?.includes(p.name)" class="run" aria-hidden="true"><i /></span></Transition>
      <label class="pl" :for="fieldId(p)">
        <span class="pname" :title="p.label">{{ p.label }}</span>
        <span v-if="p.required" class="req" aria-hidden="true">*</span>
      </label>
      <ReportMultiSelect
        v-if="control(p) === 'multi'"
        :id="fieldId(p)"
        :model-value="list(p.name)"
        :options="choiceOptions(p)"
        :placeholder="placeholder(p)"
        :invalid="!!errors?.[p.name]"
        :describedby="msgId(p)"
        :aria-label="p.label"
        :aria-required="p.required ? 'true' : undefined"
        @update:model-value="(v: string[]) => set(p.name, v)"
        @done="emit('commit', p.name, 'multi', list(p.name))"
      />
      <Select
        v-else-if="control(p) === 'choice' || control(p) === 'boolean'"
        :id="fieldId(p)"
        :class="{ invalid: !!errors?.[p.name] }"
        :model-value="text(p.name)"
        :options="control(p) === 'boolean' ? booleanOptions(p) : singleOptions(p)"
        :placeholder="placeholder(p) || '—'"
        :aria-required="p.required ? 'true' : undefined"
        :aria-invalid="errors?.[p.name] ? 'true' : undefined"
        :aria-describedby="msgId(p)"
        @update:model-value="(v: string) => pick(p, v)"
      />
      <input
        v-else
        :id="fieldId(p)"
        :type="control(p) === 'date' ? 'date' : 'text'"
        :inputmode="control(p) === 'number' ? 'decimal' : undefined"
        :list="p.choices_truncated ? `${fieldId(p)}-list` : undefined"
        :value="text(p.name)"
        :placeholder="placeholder(p)"
        :required="p.required"
        :aria-invalid="errors?.[p.name] ? 'true' : undefined"
        :aria-describedby="msgId(p)"
        autocomplete="off"
        spellcheck="false"
        @input="typed(p, $event.target as HTMLInputElement)"
        @keydown="control(p) === 'date' && dateKey($event, p.name)"
        @pointerdown="typing = false"
        @change="control(p) === 'date' && dateChange($event, p.name)"
        @blur="control(p) === 'date' && dateLeft($event, p.name)"
      />
      <datalist v-if="p.choices_truncated" :id="`${fieldId(p)}-list`">
        <option v-for="c in choiceOptions(p)" :key="c.value" :value="c.value">{{ c.label }}</option>
      </datalist>
      <p :id="msgId(p)" class="pmsg" :class="{ err: !!errors?.[p.name], warn: !errors?.[p.name] && !!p.choices_error }">
        <template v-if="errors?.[p.name]">{{ errors[p.name] }}</template>
        <template v-else-if="p.choices_error">
          <TriangleAlert :size="12" aria-hidden="true" />
          <span class="clamp" :title="$t('report.choicesError', { error: p.choices_error })">{{ $t('report.choicesError', { error: p.choices_error }) }}</span>
        </template>
        <template v-else>{{ hint(p) }}</template>
      </p>
    </div>
    <div class="pact">
      <button type="submit" :class="{ primary: !quiet }" :disabled="busy">
        <LoaderCircle v-if="busy" :size="14" class="spin" /><Eye v-else :size="14" />
        {{ submitLabel ?? $t('report.viewReport') }}
      </button>
      <p v-if="note" class="pmsg legend why" :class="{ unsaid: !slow }">{{ note }}</p>
      <p v-if="anyRequired(parameters)" class="pmsg legend"><span class="req" aria-hidden="true">*</span> {{ $t('report.requiredLegend') }}</p>
    </div>
  </form>
</template>

<style scoped>
.pbar {
  display: flex; flex-wrap: wrap; align-items: flex-start; gap: 4px 14px;
  padding: 10px 14px 4px; border: 1px solid var(--border-soft); border-radius: var(--radius); background: var(--panel);
}
.pf { position: relative; display: flex; flex-direction: column; gap: 4px; flex: 0 1 210px; min-width: 150px; }
.pl { display: flex; align-items: baseline; gap: 3px; font-size: 12px; font-weight: 500; color: var(--muted); min-width: 0; }
.pname { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.req { color: var(--accent-hi); font-weight: 700; }
.pf input { width: 100%; box-sizing: border-box; min-width: 0; }
.pf.invalid input, .pf.invalid :deep(.sel-trigger) { border-color: var(--danger); }
.pmsg {
  margin: 0; min-height: 16px; font-size: 11.5px; line-height: 16px; color: var(--muted);
  display: flex; align-items: center; gap: 4px; overflow-wrap: anywhere;
}
.pmsg.err { color: var(--danger); }
.pmsg.warn { color: var(--warning); }
.pmsg.warn svg { flex-shrink: 0; }
/* the button sits on the fields' line, right after them: the label's height above it */
.pact { display: flex; flex-direction: column; gap: 4px; padding-top: 20px; }
.pact button { white-space: nowrap; flex-shrink: 0; transition: background-color 0.18s ease, border-color 0.18s ease, color 0.18s ease, opacity 0.18s ease; }
.pact .why { max-width: 260px; }
/* not said, but its room is: the grid below stays where it is when it is */
.pact .why.unsaid { visibility: hidden; }
/* under the field that changed, over the line of its message: it takes no room */
.run { position: absolute; left: 0; right: 0; bottom: 16px; height: 2px; border-radius: 1px; overflow: hidden; pointer-events: none; background: color-mix(in srgb, var(--accent) 18%, transparent); }
.run i { position: absolute; inset: 0 auto 0 0; width: 40%; border-radius: inherit; background: var(--accent); animation: run-along 0.9s ease-in-out infinite; }
@keyframes run-along { from { transform: translateX(-100%); } to { transform: translateX(260%); } }
.run-leave-active { transition: opacity 0.25s ease; }
.run-leave-to { opacity: 0; }
@media (prefers-reduced-motion: reduce) { .run i { animation: none; width: 100%; opacity: 0.6; } }
/* a long reason (the server's) in four lines (a switched-off preview's sentence fits); all of it in the tooltip */
.pmsg.warn { align-items: flex-start; }
.pmsg.warn svg { margin-top: 2px; }
.clamp { display: -webkit-box; -webkit-line-clamp: 4; line-clamp: 4; -webkit-box-orient: vertical; overflow: hidden; }
</style>
