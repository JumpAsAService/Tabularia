<script setup lang="ts">
// Reusable scheduling (cron) dialog: datasource refresh and flow runs. It shows the
// cron's live text description (crontab.guru style) through
// cronstrue, in the language of the interface, and its week under it (WeekStrip.vue): where its
// launches fall, beside what is planned already.
import { ref, watch, computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { CalendarClock, X } from 'lucide-vue-next'
import cronstrue from 'cronstrue/i18n'
import { useDialogA11y } from '~/composables/useDialogA11y'
import type { ScheduleLoad } from '~/composables/useApi'
import { cronWeek } from '~/composables/cronWeek'
import { byHand } from '~/composables/lastPress'
import { LOAD_WEEK, lastLoad, readLoad } from '~/composables/scheduleLoad'

const { t, locale } = useI18n()
// cronstrue's locale for each language of the interface (same codes today; the
// map says so, and keeps English for a language cronstrue would not know)
const CRON_LOCALES: Record<string, string> = { en: 'en', it: 'it', fr: 'fr', de: 'de', es: 'es' }

const props = defineProps<{
  open: boolean
  title: string // the object's name (datasource/flow)
  subtitle?: string // what the schedule does
  current: string | null // the current cron (for prefill and to show "Disable")
  counted?: boolean // `current` is in the planned load already: flows and datasources, the kinds the server counts
  busy?: boolean
  // (flows only) engines selectable for the scheduled runs + the current choice; when
  // missing the selector does not show (datasources)
  engines?: { id: string; label: string }[]
  productionEngine?: string | null
  // (flows only) notice when a scheduled run fails: available SMTP connections and the
  // current setting. Missing = the section does not show.
  smtpConnections?: { id: number; name: string }[]
  notifyEmails?: string | null
  notifyConnectionId?: number | null
}>()
const emit = defineEmits<{
  // productionEngine: '' = as development; undefined = unchanged (no selector or disabling)
  (e: 'save', cron: string, productionEngine?: string, notify?: { emails: string; connectionId: number }): void
  (e: 'cancel'): void
}>()
// initial focus on the card, Tab confined, Esc working, focus given back
const card = ref<HTMLElement | null>(null)
useDialogA11y(card, () => props.open, () => emit('cancel'), { resizes: true })

const prodEngine = ref('')
const prodChoice = () => (props.engines?.length ? prodEngine.value : undefined)

const notifyTo = ref('')
const notifyConn = ref<number>(0)
/**
 * Empty addresses = notice off: the empty pair is sent, not `undefined`, otherwise
 * removing the addresses would never turn it off.
 */
const notifyChoice = () =>
  props.smtpConnections?.length
    ? { emails: notifyTo.value.trim(), connectionId: notifyTo.value.trim() ? notifyConn.value : 0 }
    : undefined

const api = useApi()
const cronInput = ref('')
// the deployment's zone the cron times are read in (from the gateway); loaded once at
// the first opening
const tz = ref('UTC')
let tzLoaded = false

// ── The week ──
const load = ref<ScheduleLoad | null>(null)
const loadFailed = ref(false)
/** The expression the server has counted in the load, as it was at the opening: closing, `current` goes first. */
const inLoad = ref<string | null>(null)
async function readWeek() {
  load.value = lastLoad(LOAD_WEEK)
  loadFailed.value = false
  try { load.value = await readLoad(LOAD_WEEK, api) } catch { loadFailed.value = true; load.value = null }
}
/** Its own launches cannot be taken away from the load when their expression has no week. */
const countsItself = computed(() => !!inLoad.value && !cronWeek(inLoad.value))
watch(
  () => props.open,
  async (o) => {
    if (!o) return
    cronInput.value = props.current ?? ''
    prodEngine.value = props.productionEngine ?? ''
    notifyTo.value = props.notifyEmails ?? ''
    notifyConn.value = props.notifyConnectionId ?? props.smtpConnections?.[0]?.id ?? 0
    inLoad.value = props.counted ? props.current : null
    void readWeek()
    if (!tzLoaded) {
      tzLoaded = true
      try { tz.value = (await api.appInfo()).timezone } catch { /* fallback UTC */ }
    }
  },
)

const CRON_PRESETS = computed(() => [
  { label: t('scheduleDialog.presetEvery15Min'), cron: '*/15 * * * *' },
  { label: t('scheduleDialog.presetHourly'), cron: '0 * * * *' },
  { label: t('scheduleDialog.presetNightly'), cron: '0 3 * * *' },
  { label: t('scheduleDialog.presetWeeklyMonday'), cron: '0 6 * * 1' },
])

const cronDescription = computed<{ text: string; ok: boolean }>(() => {
  const expr = cronInput.value.trim()
  if (!expr) return { text: '', ok: true }
  try {
    return { text: cronstrue.toString(expr, { locale: CRON_LOCALES[locale.value] ?? 'en', verbose: false, use24HourTimeFormat: true }), ok: true }
  } catch {
    return { text: t('scheduleDialog.invalidCron'), ok: false }
  }
})

/**
 * An expression whose week is not the whole story (a day of the month, a form only the server reads)
 * has none here. One that is not finished keeps the strip: it is being written.
 */
const hasWeek = computed(() => !cronDescription.value.ok || !cronInput.value.trim() || !!cronWeek(cronInput.value))
</script>

<template>
  <Teleport to="body">
    <Transition name="dlg" appear :duration="{ enter: 210, leave: 120 }">
    <div v-if="open" class="sd-backdrop" @mousedown.self="emit('cancel')">
      <div
        ref="card"
        v-label-fields
        class="sd-card"
        role="dialog"
        aria-modal="true"
        aria-labelledby="sd-title"
        tabindex="-1"
      >
        <div class="sd-head">
          <h3 id="sd-title"><CalendarClock :size="15" /> {{ $t('scheduleDialog.heading') }}</h3>
          <button class="sd-x" @click="emit('cancel')"><X :size="14" /></button>
        </div>
        <p class="muted sd-sub">
          {{ subtitle }} <strong>{{ title }}</strong>. {{ $t('scheduleDialog.timezoneNote') }} <strong>{{ tz }}</strong>.
        </p>

        <label>{{ $t('scheduleDialog.cronLabel') }}</label>
        <input
          v-model="cronInput"
          type="text"
          spellcheck="false"
          :placeholder="$t('scheduleDialog.cronPlaceholder')"
          @keyup.enter="emit('save', cronInput, prodChoice(), notifyChoice())"
        />
        <p class="sd-desc" :class="{ bad: !cronDescription.ok, muted: !cronDescription.text }">
          <template v-if="cronDescription.text">{{ cronDescription.ok ? '↳ ' : '' }}{{ cronDescription.text }}</template>
          <template v-else>{{ $t('weekStrip.hint') }}</template>
        </p>
        <div class="sd-presets">
          <button v-for="p in CRON_PRESETS" :key="p.cron" class="preset" @click="cronInput = p.cron">
            {{ p.label }}
          </button>
        </div>

        <ExpandBody :instant="!byHand()">
          <div v-if="hasWeek" class="sd-week">
            <WeekStrip :load="load" :cron="cronInput" :counted="inLoad" @change="cronInput = $event" />
            <p class="sd-legend">
              <span><i class="mine" /> {{ $t('weekStrip.mine') }}</span>
              <span v-if="loadFailed">{{ $t('weekStrip.noLoad') }}</span>
              <span v-else><i class="others" /> {{ $t(countsItself ? 'weekStrip.othersWithThis' : 'weekStrip.others') }}</span>
              <span v-if="!loadFailed"><i class="over" /> {{ $t('weekStrip.over') }}</span>
            </p>
          </div>
        </ExpandBody>

        <template v-if="engines?.length">
          <label class="sd-engine-label">{{ $t('scheduleDialog.engineLabel') }}</label>
          <select v-model="prodEngine">
            <option value="">{{ $t('scheduleDialog.sameAsDevEngine') }}</option>
            <option v-for="e in engines" :key="e.id" :value="e.id">{{ e.label }}</option>
          </select>
        </template>

        <!-- The notice sits here and not on a page of its own because it is the second half of
             the schedule: one can forget a flow only if something warns when it stops working. -->
        <template v-if="smtpConnections?.length">
          <label class="sd-engine-label">{{ $t('scheduleDialog.notifyLabel') }}</label>
          <input
            v-model="notifyTo"
            type="text"
            :placeholder="$t('scheduleDialog.notifyPlaceholder')"
            :aria-label="$t('scheduleDialog.notifyLabel')"
          >
          <select v-if="notifyTo.trim()" v-model="notifyConn" class="sd-notify-conn">
            <option v-for="c in smtpConnections" :key="c.id" :value="c.id">{{ c.name }}</option>
          </select>
          <p class="sd-desc">{{ $t('scheduleDialog.notifyHint') }}</p>
        </template>

        <div class="sd-actions">
          <button v-if="current" class="danger" :disabled="busy" @click="emit('save', '')">{{ $t('scheduleDialog.disable') }}</button>
          <span class="sd-spacer" />
          <button :disabled="busy" @click="emit('cancel')">{{ $t('scheduleDialog.cancel') }}</button>
          <button class="primary" :disabled="busy || !cronInput.trim() || !cronDescription.ok" @click="emit('save', cronInput, prodChoice(), notifyChoice())">
            {{ $t('scheduleDialog.save') }}
          </button>
        </div>
      </div>
    </div>
    </Transition>
  </Teleport>
</template>

<style scoped>
.sd-backdrop {
  position: fixed; inset: 0; background: var(--scrim); backdrop-filter: blur(2px);
  display: flex; align-items: center; justify-content: center; z-index: 2000;
}
.sd-card {
  width: min(560px, calc(100vw - 32px)); max-height: calc(100vh - 32px); overflow-y: auto;
  background: var(--panel); border: 1px solid var(--border); border-radius: 14px;
  box-shadow: var(--shadow-2); padding: 18px 20px; display: flex; flex-direction: column; gap: 8px;
}
.sd-head { display: flex; align-items: center; justify-content: space-between; }
.sd-head h3 { margin: 0; display: inline-flex; align-items: center; gap: 7px; font-size: 16px; }
.sd-x { padding: 3px 7px; }
.sd-sub { font-size: 12px; margin: 0 0 4px; }
label { font-size: 12px; color: var(--muted); }
input { font-family: ui-monospace, monospace; }
.sd-desc { font-size: 12.5px; margin: 2px 0 0; color: var(--accent-2); font-weight: 500; }
.sd-desc.bad { color: var(--danger); }
.sd-desc.muted { color: var(--muted); font-weight: 400; }
.sd-presets { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 4px; }
.sd-engine-label { margin-top: 8px; }
.preset { font-size: 12px; padding: 4px 9px; }
.sd-week { margin-top: 8px; }
.sd-legend { display: flex; flex-wrap: wrap; gap: 4px 16px; margin: 6px 0 0; font-size: 11.5px; color: var(--muted); }
.sd-legend span { display: inline-flex; align-items: center; gap: 6px; }
.sd-legend i { width: 10px; height: 10px; border-radius: 3px; flex: none; }
.sd-legend .mine { width: 5px; border-radius: 2.5px; background: var(--accent); }
.sd-legend .others { background: var(--muted); opacity: 0.62; }
.sd-legend .over { border: 1.5px solid var(--danger); }
/* on a low window the fields and the buttons come first */
@media (max-height: 640px) { .sd-week { display: none; } }
.sd-actions { display: flex; align-items: center; gap: 8px; margin-top: 12px; }
.sd-spacer { flex: 1; }
</style>
