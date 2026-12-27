<script setup lang="ts">
// Why the object open in the lineage's panel is stale: the flow, or the flows, to run again, and
// what changed under them. The button shows on the map the way the old data came down.
import { computed } from 'vue'
import { Crosshair, Database, ExternalLink, Route, Workflow } from 'lucide-vue-next'
import type { LineageNode } from '~/composables/useApi'
import type { LineageCause } from '~/composables/lineageFocus'
import { useFormat } from '~/composables/useFormat'

const props = defineProps<{
  node: LineageNode
  cause: LineageCause | null
  tooBig: boolean
  /** what the map draws */
  drawn: ReadonlySet<string>
  pressed: boolean
}>()
const emit = defineEmits<{ show: []; open: [node: LineageNode]; center: [node: LineageNode] }>()
const fmtx = useFormat()
/** More than these are counted: the panel stays beside the map, not over it. */
const MOST = 3
const flows = computed(() => props.cause?.flows.slice(0, MOST) ?? [])
const rest = computed(() => (props.cause?.flows.length ?? 0) - flows.value.length)
</script>

<template>
  <p v-if="tooBig" class="lc-note">{{ $t('lineageWhy.tooBig') }}</p>
  <div v-else-if="cause" class="lc">
    <span class="lc-h">{{ $t('lineageWhy.first', cause.flows.length) }}</span>
    <ol class="lc-list">
      <li v-for="c in flows" :key="c.flow.id" class="lc-flow">
        <div class="lc-name">
          <Workflow :size="13" />
          <b :title="c.flow.label">{{ c.flow.id === node.id ? $t('lineageWhy.itself') : c.flow.label }}</b>
          <button v-if="c.flow.id !== node.id" :title="`${$t('lineage.open')}: ${c.flow.label}`" @click="emit('open', c.flow)"><ExternalLink :size="12" /> {{ $t('lineage.open') }}</button>
        </div>
        <div v-if="!drawn.has(c.flow.id)" class="lc-out">
          <span>{{ $t('lineageWhy.outside') }}</span>
          <button :title="`${$t('lineage.centerHere')}: ${c.flow.label}`" @click="emit('center', c.flow)"><Crosshair :size="12" /> {{ $t('lineage.centerHere') }}</button>
        </div>
        <template v-if="c.sources.length">
          <p>{{ c.sure ? $t('lineageWhy.changed', c.sources.length) : $t('lineageWhy.maybe', c.sources.length) }}</p>
          <ul>
            <li v-for="s in c.sources.slice(0, 4)" :key="s.id"><Database :size="11" /> <span :title="s.label">{{ s.label }}</span> <time>{{ fmtx.dateTime(s.meta?.refreshed_at) }}</time></li>
          </ul>
        </template>
      </li>
    </ol>
    <p v-if="rest > 0">{{ $t('lineageWhy.more', { n: rest }, rest) }}</p>
    <button class="lc-show" :class="{ on: pressed }" :aria-pressed="pressed" @click="emit('show')"><Route :size="13" /> {{ $t('lineageWhy.show') }}</button>
  </div>
</template>

<style scoped>
.lc { display: flex; flex-direction: column; gap: 7px; font-size: 11.5px; }
.lc p { margin: 0; color: var(--muted); line-height: 1.35; }
.lc-note { margin: 0; font-size: 11.5px; color: var(--muted); line-height: 1.35; }
.lc-h { font-size: 10.5px; color: var(--muted); text-transform: uppercase; letter-spacing: 0.03em; }
.lc-list, .lc ul { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; }
.lc-list { gap: 10px; }
.lc ul { gap: 3px; }
.lc-flow { display: flex; flex-direction: column; gap: 4px; }
.lc-name { display: flex; align-items: center; gap: 6px; min-height: 26px; }
.lc-name svg { flex-shrink: 0; }
.lc-name b { flex: 1; min-width: 0; font-size: 12.5px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.lc-out { display: flex; align-items: center; justify-content: space-between; gap: 6px; padding: 3px 3px 3px 8px; border: 1px dashed var(--border); border-radius: var(--radius-control); color: var(--muted); }
.lc :is(.lc-name, .lc-out) button { flex-shrink: 0; padding: 3px 8px; gap: 4px; font-size: 11.5px; }
.lc ul li { display: grid; grid-template-columns: auto minmax(0, 1fr) auto; align-items: center; gap: 5px; }
.lc ul svg { color: var(--muted); }
.lc ul span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.lc time { color: var(--muted); font-variant-numeric: tabular-nums; }
.lc-show { font-size: 12px; padding: 6px 8px; }
.lc-show.on { border-color: var(--warning); background: color-mix(in srgb, var(--warning) 14%, transparent); }
</style>
