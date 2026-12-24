<script setup lang="ts">
// «Running now», on top of the Runs page (composables/useLiveRuns.ts): a card for each execution,
// shaped as the history's rows, so that one that ends slides down and becomes its row. The clock
// is the server's start counted here, a second at a time, while there is something to count.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowUpRight, CalendarClock, LoaderCircle, User } from 'lucide-vue-next'
import RunProgressText from '~/components/ui/RunProgressText.vue'
import { runTime, secondsSince } from '~/composables/liveRuns'
import type { LiveCard } from '~/composables/useLiveRuns'
import { fmtSeconds } from '~/composables/useRunProgress'
import { runOpens } from '~/composables/runGroups'
import { knownError } from '~/composables/knownErrors'
import type { RunInfo } from '~/composables/useRuns'

const props = defineProps<{ cards: LiveCard[]; going: number; stale: boolean }>()
const { t, te } = useI18n()

const now = ref(0)
let clock: ReturnType<typeof setInterval> | undefined
const count = () => { if (!document.hidden) now.value = Date.now() }
onMounted(() => watch(() => props.going > 0 && !props.stale, (on) => {
  clearInterval(clock)
  count()
  if (on) clock = setInterval(count, 1000)
}, { immediate: true }))
onBeforeUnmount(() => clearInterval(clock))

const nameOf = (r: RunInfo) => r.flow_name || r.sql_script_name || r.source_name || r.group_name || r.script_name || r.publish_name
  || (r.kind === 'ingest' ? t('runs.refreshDatasource') : t('runs.runNumber', { id: r.id }))
const elapsed = (c: LiveCard) => fmtSeconds(secondsSince(c.run.started_at, c.ended ? runTime(c.run.finished_at) || c.ended : now.value))
const title = computed(() => (props.going ? t('liveRuns.title') : t('liveRuns.justEnded')))
</script>

<template>
  <section v-if="cards.length" class="live-band" :aria-label="title">
    <h2 class="live-head">{{ title }} <span v-if="going" class="n">{{ going }}</span><span v-if="stale" class="old" role="status">{{ $t('liveRuns.stale') }}</span></h2>
    <ul class="live-list" role="list">
      <li v-for="c in cards" :key="c.run.id" class="live-run" :class="[c.run.status.toLowerCase(), { ended: c.ended, stale }]" :data-key="`run-${c.run.id}`">
        <span class="icon">
          <LoaderCircle v-if="!c.ended" :size="14" :class="{ spin: !stale && c.run.status === 'STARTED' }" aria-hidden="true" />
        </span>
        <span class="stpill">{{ te(`runs.pill_${c.run.status}`) ? $t(`runs.pill_${c.run.status}`) : c.run.status }}</span>
        <span class="who">
          <NuxtLink v-if="runOpens(c.run)" :to="runOpens(c.run)!.to" class="name">{{ nameOf(c.run) }} <ArrowUpRight :size="12" aria-hidden="true" /></NuxtLink>
          <span v-else class="name">{{ nameOf(c.run) }}</span>
        </span>
        <span class="msg">
          <template v-if="c.ended">{{ knownError(c.run.error, t) }}</template>
          <RunProgressText v-else-if="c.run.progress && !stale" :run="c.run" :sr-label="$t('liveRuns.running')" />
          <template v-else>{{ c.run.status === 'PENDING' ? $t('liveRuns.queued') : $t('liveRuns.running') }}</template>
        </span>
        <span class="by" :class="{ sched: c.run.trigger_type === 'schedule' }">
          <component :is="c.run.trigger_type === 'schedule' ? CalendarClock : User" :size="12" aria-hidden="true" />
          {{ c.run.trigger_type === 'schedule' ? $t('runs.triggerSchedule') : (c.run.launched_by_name || '—') }}
        </span>
        <span class="time" aria-hidden="true">{{ elapsed(c) }}</span>
      </li>
    </ul>
  </section>
</template>

<style scoped>
.live-band { margin-top: 14px; }
.live-head { display: flex; align-items: center; gap: 8px; margin: 0 0 6px; font-size: 11px; font-weight: 600; text-transform: uppercase; letter-spacing: 0.05em; color: var(--muted); }
.live-head .n { font-variant-numeric: tabular-nums; }
.live-head .old { text-transform: none; letter-spacing: 0; color: var(--warning); }
.live-list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 6px; }
/* the history's columns (pages/runs.vue), so a card that goes down is already its row */
.live-run {
  --tone: var(--accent);
  position: relative;
  display: grid;
  grid-template-columns: 18px 78px minmax(150px, 1fr) minmax(0, 2fr) 120px 130px;
  align-items: center;
  gap: 10px;
  padding: 9px 12px;
  border: 1px solid color-mix(in srgb, var(--tone) 45%, var(--border-soft));
  border-radius: var(--radius-control);
  background: var(--panel);
  transition: border-color 0.25s ease-out, background-color 0.25s ease-out;
}
/* at work: a bar of the accent on the edge */
.live-run::before { content: ''; position: absolute; left: -1px; top: 7px; bottom: 7px; width: 3px; border-radius: 3px; background: var(--tone); transition: background-color 0.25s ease-out; }
.live-run.pending, .live-run.stale { --tone: var(--muted); }
.live-run.success { --tone: var(--accent-2); }
.live-run.failure { --tone: var(--danger); }
.live-run.ended { background: color-mix(in srgb, var(--tone) 12%, var(--panel)); }
.icon { display: inline-flex; color: var(--tone); }
.spin { animation: live-turn 1.1s linear infinite; }
@keyframes live-turn { to { transform: rotate(360deg); } }
.stpill { font-size: 11px; font-weight: 600; padding: 2px 7px; border-radius: 20px; text-align: center; background: color-mix(in srgb, var(--tone) 15%, transparent); color: color-mix(in srgb, var(--tone) 65%, var(--text)); }
.who { min-width: 0; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; font-weight: 500; }
.name { display: inline-flex; align-items: center; gap: 4px; color: var(--text); text-decoration: none; }
a.name:hover { color: var(--accent); }
a.name svg { color: var(--muted); }
.msg { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 13px; color: var(--muted); font-variant-numeric: tabular-nums; }
.by { display: inline-flex; align-items: center; gap: 5px; font-size: 12.5px; color: var(--muted); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.by.sched { color: var(--accent-2); }
.time { text-align: right; font-size: 13px; font-weight: 600; font-variant-numeric: tabular-nums; white-space: nowrap; }
@media (prefers-reduced-motion: reduce) { .spin { animation: none; } }
@media (max-width: 720px) {
  .live-run { grid-template-columns: 18px auto minmax(0, 1fr); row-gap: 4px; }
  .msg, .by, .time { grid-column: 2 / -1; }
  .time { text-align: left; }
}
</style>
