<script setup lang="ts">
// A flow in the quick look: its drawing, its last runs as bars, its schedule.
import { computed, shallowRef, watch } from 'vue'
import { flyingRuns } from '~/composables/runsInFlight'
import { useI18n } from 'vue-i18n'
import { useFormat } from '~/composables/useFormat'
import { flowSketch, runBars } from '~/composables/peek'
import { usePeekLoad } from '~/composables/useListPeek'
import type { FlowSummary } from '~/composables/useFlows'

const props = defineProps<{ flow: FlowSummary; cache: Map<string, unknown>; byKey: boolean }>()
const { t } = useI18n()
const fmt = useFormat()
const flows = useFlows()
const runsApi = useRuns()

const drawn = usePeekLoad(() => `flow ${props.flow.id} ${props.flow.updated_at}`, props.cache,
  async () => flowSketch((await flows.get(props.flow.id)).definition))
// a run of this flow started from this tab, as the bar follows it: at its start and at its end the
// runs are read again
const flying = computed(() => flyingRuns.filter((r) => r.kind === 'flow' && r.objectId === props.flow.id).at(-1))
const ran = usePeekLoad(() => `runs ${props.flow.id} ${props.flow.last_run_at} ${props.flow.last_run_status} ${flying.value ? `${flying.value.runId} ${flying.value.state}` : ''}`, props.cache,
  async () => runBars(await runsApi.listByFlow(props.flow.id)))
// what was read before stays while it is read again, for the same flow only
const held = shallowRef<{ flow: number; bars: ReturnType<typeof runBars> } | null>(null)
watch(ran.data, (bars) => { if (bars) held.value = { flow: props.flow.id, bars } }, { immediate: true })

const sketch = drawn.data
// a bar «in progress» from the click, before the server's list has the run
const bars = computed(() => {
  const read = ran.data.value ?? (held.value?.flow === props.flow.id ? held.value.bars : null)
  const going = flying.value?.state === 'live' ? flying.value : null
  if (!going || read?.some((b) => b.tone === 'wip')) return read
  return [...(read ?? []), { id: -1, tone: 'wip' as const, height: 0.25, seconds: null, at: new Date(going.asked).toISOString() }]
})
const last = computed(() => bars.value?.[bars.value.length - 1])
const word = (tone: string) => t(tone === 'ok' ? 'peek.ok' : tone === 'bad' ? 'peek.bad' : 'peek.wip')
const barTitle = (b: { tone: string; at: string | null; seconds: number | null }) =>
  [word(b.tone), b.at ? fmt.dateTime(b.at) : '', b.seconds != null ? `${b.seconds.toFixed(1)}s` : ''].filter(Boolean).join(' · ')
</script>

<template>
  <section class="peek-sec">
    <h3>{{ sketch ? $t('peek.steps', { n: sketch.steps }, sketch.steps) : $t('peek.drawing') }}</h3>
    <div class="peek-canvas">
      <p v-if="drawn.error.value" class="err">{{ drawn.error.value }}</p>
      <svg v-else-if="sketch?.steps" :key="flow.id" :viewBox="`-12 -12 ${sketch.width + 24} ${sketch.height + 24}`" :style="{ maxWidth: `${(sketch.width + 24) * 0.6}px` }"
           role="img" :aria-label="$t('peek.steps', { n: sketch.steps }, sketch.steps)" :class="{ arrive: drawn.late.value && !byKey }">
        <path v-for="e in sketch.edges" :key="e.id" :d="e.d" class="edge" />
        <rect v-for="n in sketch.nodes" :key="n.id" :x="n.x" :y="n.y" :width="n.w" :height="n.h" rx="12" class="node" :class="n.kind" :style="{ animationDelay: `${n.delay}ms` }">
          <title>{{ n.label }}</title>
        </rect>
      </svg>
      <p v-else-if="sketch" class="muted">{{ $t('peek.noSteps') }}</p>
    </div>
  </section>

  <section class="peek-sec">
    <h3>{{ $t('peek.lastRuns') }}</h3>
    <p v-if="ran.error.value" class="err">{{ ran.error.value }}</p>
    <template v-else-if="bars?.length">
      <ol class="peek-bars" :class="{ 'peek-in': ran.late.value }">
        <li v-for="b in bars" :key="b.id" :class="b.tone" :style="{ height: `${Math.round(b.height * 100)}%` }" :title="barTitle(b)"><span class="sr-only">{{ barTitle(b) }}</span></li>
      </ol>
      <p v-if="last" class="peek-fact"><span class="tone" :class="last.tone">{{ word(last.tone) }}</span><span v-if="last.at" class="muted">{{ fmt.dateTime(last.at) }}</span></p>
    </template>
    <p v-else-if="bars" class="muted peek-fact">{{ $t('flows.neverRun') }}</p>
  </section>

  <section class="peek-sec">
    <h3>{{ $t('peek.schedule') }}</h3>
    <p v-if="flow.run_schedule" class="peek-fact">
      <code>{{ flow.run_schedule }}</code>
      <span v-if="flow.next_run_at" class="muted">{{ $t('flows.nextRunBadge', { when: fmt.dateTime(flow.next_run_at) }) }}</span>
    </p>
    <p v-else class="muted peek-fact">{{ $t('peek.notScheduled') }}</p>
    <p v-if="flow.published_version === null" class="muted peek-fact">{{ $t('flowPublish.neverTitle') }}</p>
  </section>
</template>

<style scoped>
.peek-canvas { height: 190px; display: grid; place-items: center; overflow: hidden; border: 1px solid var(--border-soft); border-radius: var(--radius-control); background: var(--panel-2); }
.peek-canvas p { margin: 0; font-size: 12.5px; }
.peek-canvas svg { width: 100%; height: 100%; padding: 8px; box-sizing: border-box; }
.edge { fill: none; stroke: var(--muted); stroke-width: 1.5px; vector-effect: non-scaling-stroke; }
.node { fill: var(--panel); stroke: var(--muted); stroke-width: 1.5px; vector-effect: non-scaling-stroke; }
.node.source { fill: var(--tint-accent); stroke: var(--accent); }
.node.output { stroke: var(--accent-2); stroke-width: 2.5px; }
.node.box { fill: none; stroke-dasharray: 4 3; }
.arrive .node { animation: peek-node 160ms var(--ease-out) backwards; }
.arrive .edge { animation: peek-fade 200ms var(--ease-out) 120ms backwards; }
@keyframes peek-node { from { opacity: 0; transform: translateX(-24px); } }
@keyframes peek-fade { from { opacity: 0; } }
.peek-bars { list-style: none; margin: 0; padding: 0; height: 44px; display: flex; align-items: flex-end; gap: 3px; }
.peek-bars li { flex: 0 1 16px; min-width: 4px; border-radius: 2px 2px 0 0; background: var(--accent); }
.peek-bars li.ok { background: var(--accent-2); }
.peek-bars li.bad { background: var(--danger); }
.tone { font-weight: 550; }
.tone.ok { color: var(--accent-2); }
.tone.bad { color: var(--danger); }
.tone.wip { color: var(--accent); }
@media (prefers-reduced-motion: reduce) { .arrive .node, .arrive .edge { animation: peek-fade 120ms backwards; animation-delay: 0ms !important; } }
</style>
