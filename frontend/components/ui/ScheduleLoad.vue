<script setup lang="ts">
// The schedules' FORECAST load: projects the active crons (flows + datasource refreshes)
// over the next N days and shows where they overlap. Day×hour drawing of the load + list
// of the critical slots (collisions in the same minute beyond the workers' capacity →
// queued jobs). Complementary to the PAST runs' calendar plot: here one looks at the
// FUTURE, to choose free slots.
//
// The drawing is there from the first frame and never leaves: another period, or a schedule just
// saved (`reload`), changes the hours of the one that is there.
import { ref, computed, watch, onMounted, nextTick } from 'vue'
import { CalendarClock, TriangleAlert, ChevronRight } from 'lucide-vue-next'
import { useApi, errMessage, type ScheduleLoad } from '~/composables/useApi'
import { useI18n } from 'vue-i18n'
import { lastLoad, readLoad } from '~/composables/scheduleLoad'
import WeekStrip from '~/components/ui/WeekStrip.vue'

const api = useApi()
const { t } = useI18n()

const WD = computed(() => [
  t('scheduleLoad.weekdayMon'),
  t('scheduleLoad.weekdayTue'),
  t('scheduleLoad.weekdayWed'),
  t('scheduleLoad.weekdayThu'),
  t('scheduleLoad.weekdayFri'),
  t('scheduleLoad.weekdaySat'),
  t('scheduleLoad.weekdaySun'),
])
const HORIZONS = computed(() => [7, 14, 30].map((days) => ({ days, label: t('scheduleLoad.horizonDays', { n: days }) })))

const days = ref(7)
const data = ref<ScheduleLoad | null>(lastLoad(days.value))
const error = ref('')
const open = ref(true)
/** Opened or closed from the keyboard: at once. */
const byKey = ref(false)
const strip = ref<InstanceType<typeof WeekStrip> | null>(null)

let asked = 0
async function load() {
  const mine = ++asked
  data.value = lastLoad(days.value) ?? data.value
  try {
    const read = await readLoad(days.value, api)
    if (mine !== asked) return false // another period was chosen meanwhile
    data.value = read
    error.value = ''
    return true
  } catch (e) {
    if (mine === asked) error.value = errMessage(e)
    return false
  }
}
watch(days, load)
onMounted(load)

/** A schedule has changed: read again behind the drawing, which then tells the hours that changed. */
async function reload() {
  const was = data.value
  if (!(await load())) return
  await nextTick()
  strip.value?.tellChanges(was)
}
defineExpose({ reload })

const toggle = (e: MouseEvent) => { byKey.value = e.detail === 0; open.value = !open.value }

function fmtBand(col: { weekday: number; hour: number; minute: number }) {
  return `${WD.value[col.weekday]} ${String(col.hour).padStart(2, '0')}:${String(col.minute).padStart(2, '0')}`
}
</script>

<template>
  <section class="sl">
    <header class="sl-head" @click="toggle">
      <h3>
        <button type="button" class="sl-toggle" :aria-expanded="open">
          <ChevronRight :size="15" class="sl-caret" :class="{ rot: open }" /><CalendarClock :size="15" /> {{ $t('scheduleLoad.title') }}
        </button>
      </h3>
      <span v-if="data" class="sl-sub muted">
        {{ $t('scheduleLoad.summaryLine', { schedules: data.total_schedules, firings: data.total_firings, days: data.days, timezone: data.timezone }) }}
      </span>
      <span v-else-if="!error" class="sl-sub muted">{{ $t('scheduleLoad.computingLoad') }}</span>
      <span v-if="data?.collisions.length" class="sl-badge crit">
        <TriangleAlert :size="12" /> {{ $t('scheduleLoad.criticalSlotsBadge', { n: data.collisions.length }) }}
      </span>
      <span class="sl-spacer" />
      <select v-model.number="days" class="sl-range" :aria-label="$t('scheduleLoad.title')" @click.stop>
        <option v-for="h in HORIZONS" :key="h.days" :value="h.days">{{ h.label }}</option>
      </select>
    </header>

    <ExpandBody :instant="byKey">
      <div v-if="open" class="sl-body">
        <p v-if="error" class="sl-msg err" role="alert">{{ data ? $t('weekStrip.stale', { error }) : error }}</p>
        <p v-if="data && !data.total_schedules" class="sl-msg muted">
          {{ $t('scheduleLoad.noActiveSchedules') }}
        </p>
        <template v-else-if="data || !error">
          <WeekStrip ref="strip" class="sl-chart" :load="data" />

          <!-- critical slots: collisions beyond the workers' capacity -->
          <div class="sl-crit">
            <template v-if="data?.collisions.length">
              <div class="sl-crit-h">
                <TriangleAlert :size="13" /> {{ $t('scheduleLoad.criticalSlotsTitle') }}
                <span class="muted">{{ $t('scheduleLoad.criticalSlotsHint', { capacity: data.worker_capacity }) }}</span>
              </div>
              <div v-for="(col, i) in data.collisions" :key="i" class="sl-band">
                <span class="sl-band-when">{{ fmtBand(col) }}</span>
                <span class="sl-band-n">{{ $t('scheduleLoad.collisionCounts', { count: col.count, queued: col.queued }) }}</span>
                <span class="sl-band-who muted">{{ col.schedules.join(', ') }}</span>
              </div>
            </template>
            <p v-else class="sl-ok muted">
              {{ data ? $t('scheduleLoad.noCollisions', { capacity: data.worker_capacity }) : '&nbsp;' }}
            </p>
          </div>
        </template>
      </div>
    </ExpandBody>
  </section>
</template>

<style scoped>
.sl {
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  overflow: hidden;
}
.sl-head {
  display: flex; align-items: center; gap: 10px;
  padding: 11px 14px; cursor: pointer; user-select: none;
}
.sl-head:hover { background: var(--panel-2); }
.sl-caret { color: var(--muted); flex-shrink: 0; transition: transform var(--dur-2); }
.sl-caret.rot { transform: rotate(90deg); }
.sl-head h3 { margin: 0; font-size: 14px; white-space: nowrap; }
.sl-toggle { display: inline-flex; align-items: center; gap: 7px; padding: 0; border: 0; background: none; box-shadow: none; color: inherit; font: inherit; }
.sl-toggle:active { transform: none; }
.sl-sub { font-size: 12px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.sl-badge.crit {
  display: inline-flex; align-items: center; gap: 4px;
  font-size: 11px; font-weight: 600; padding: 2px 8px; border-radius: 999px;
  color: var(--danger); background: rgba(255, 107, 107, 0.12); border: 1px solid rgba(255, 107, 107, 0.35);
  white-space: nowrap;
}
.sl-spacer { flex: 1; }
.sl-range { width: auto; padding: 4px 8px; font-size: 12px; }

.sl-body { padding: 12px 14px 14px; border-top: 1px solid var(--border-soft); }
.sl-msg { padding: 20px 0; text-align: center; font-size: 13px; }
.sl-msg.err { color: var(--danger); }

.sl-crit { margin-top: 8px; display: flex; flex-direction: column; gap: 5px; }
.sl-crit-h { display: flex; align-items: center; gap: 6px; font-size: 12.5px; font-weight: 600; color: var(--danger); flex-wrap: wrap; }
.sl-crit-h .muted { font-weight: 400; font-size: 11.5px; }
.sl-band {
  display: grid; grid-template-columns: 90px 170px 1fr; gap: 10px; align-items: baseline;
  padding: 5px 8px; border-radius: 7px; background: var(--panel-2); font-size: 12px;
}
.sl-band-when { font-weight: 600; }
.sl-band-n { color: var(--danger); }
.sl-band-who { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.sl-ok { font-size: 12.5px; padding: 4px 0; }
</style>
