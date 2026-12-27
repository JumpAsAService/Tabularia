<script setup lang="ts">
// Why the object open in the lineage's panel is stale: all there is to run again for it to be up to
// date, in order, and what changed under the first ones. The button shows on the map the way the old
// data came down.
import { computed, nextTick, ref, watch } from 'vue'
import { Crosshair, Database, ExternalLink, Route } from 'lucide-vue-next'
import type { LineageNode } from '~/composables/useApi'
import type { LineageCause } from '~/composables/lineageFocus'
import { useFormat } from '~/composables/useFormat'

const props = defineProps<{
  node: LineageNode
  cause: LineageCause | null
  tooBig: boolean
  /** what the map draws */
  drawn: ReadonlySet<string>
  nodeMeta: Record<string, { label: string; icon: any }>
  pressed: boolean
}>()
const emit = defineEmits<{ show: []; open: [node: LineageNode]; center: [node: LineageNode] }>()
const fmtx = useFormat()
/** More than these wait behind a button: the panel stays beside the map, not over it. */
const MOST = 6
const all = ref(false)
watch(() => props.node.id, () => { all.value = false })
const rest = computed(() => (all.value ? 0 : Math.max(0, (props.cause?.runs.length ?? 0) - MOST)))
const list = ref<HTMLElement | null>(null)
async function showAll() {
  all.value = true
  await nextTick() // the button has gone: the focus goes on from the first of those that came
  list.value?.children[MOST]?.querySelector('button')?.focus({ preventScroll: true })
}
const runs = computed(() => props.cause?.runs.slice(0, rest.value ? MOST : undefined) ?? [])
</script>

<template>
  <p v-if="tooBig" class="lc-note">{{ $t('lineageWhy.tooBig') }}</p>
  <div v-else-if="cause" class="lc">
    <span class="lc-h">{{ $t('lineageWhy.first', cause.runs.length) }}</span>
    <ol ref="list" class="lc-list">
      <li v-for="(r, i) in runs" :key="r.node.id" class="lc-run" :class="r.why">
        <div class="lc-name">
          <span v-if="cause.runs.length > 1" class="lc-n" aria-hidden="true">{{ i + 1 }}</span>
          <component :is="nodeMeta[r.node.type]?.icon" v-else :size="13" />
          <b :title="r.node.label">{{ r.node.id === node.id && r.node.type === 'flow' ? $t('lineageWhy.itself') : r.node.label }}</b>
          <button v-if="!drawn.has(r.node.id) && r.why === 'after'" class="lc-icon" :title="`${$t('lineageWhy.outside')}. ${$t('lineage.centerHere')}: ${r.node.label}`" :aria-label="`${$t('lineageWhy.outside')}. ${$t('lineage.centerHere')}: ${r.node.label}`" @click="emit('center', r.node)"><Crosshair :size="12" /></button>
          <button v-if="r.node.id !== node.id" :title="`${$t('lineage.open')}: ${r.node.label}`" @click="emit('open', r.node)"><ExternalLink :size="12" /> {{ $t('lineage.open') }}</button>
        </div>
        <div v-if="!drawn.has(r.node.id) && r.why !== 'after'" class="lc-out">
          <span>{{ $t('lineageWhy.outside') }}</span>
          <button :title="`${$t('lineage.centerHere')}: ${r.node.label}`" @click="emit('center', r.node)"><Crosshair :size="12" /> {{ $t('lineage.centerHere') }}</button>
        </div>
        <p v-if="r.why === 'running'">{{ $t('lineageWhy.running') }}</p>
        <template v-else-if="r.sources.length">
          <p>{{ $t(r.why === 'changed' ? 'lineageWhy.changed' : 'lineageWhy.maybe', r.sources.length) }}</p>
          <ul>
            <li v-for="s in r.sources.slice(0, 4)" :key="s.id"><Database :size="11" /> <span :title="s.label">{{ s.label }}</span> <time>{{ fmtx.dateTime(s.meta?.refreshed_at) }}</time></li>
            <li v-if="r.sources.length > 4" class="lc-also" :title="r.sources.slice(4).map((s) => s.label).join(', ')">+{{ r.sources.length - 4 }}</li>
          </ul>
        </template>
      </li>
    </ol>
    <button v-if="rest" class="lc-more" @click="showAll">{{ $t('lineageWhy.more', { n: rest }, rest) }}</button>
    <button class="lc-show" :class="{ on: pressed }" :aria-pressed="pressed" @click="emit('show')"><Route :size="13" /> {{ $t('lineageWhy.show') }}</button>
  </div>
</template>

<style scoped>
.lc { display: flex; flex-direction: column; gap: 7px; font-size: 11.5px; }
.lc p { margin: 0; color: var(--muted); line-height: 1.35; }
.lc-note { margin: 0; font-size: 11.5px; color: var(--muted); line-height: 1.35; }
.lc-h { font-size: 10.5px; color: var(--muted); text-transform: uppercase; letter-spacing: 0.03em; }
.lc-list, .lc ul { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; }
.lc-list { gap: 5px; }
.lc ul { gap: 3px; }
.lc-run { display: flex; flex-direction: column; gap: 4px; }
/* what is said of one stays with it, and apart from the next */
.lc-run:not(.after):not(:last-child) { padding-bottom: 5px; }
.lc-name { display: flex; align-items: center; gap: 6px; min-height: 26px; }
.lc-name svg { flex-shrink: 0; }
.lc-n {
  flex: none; min-width: 17px; height: 17px; padding: 0 3px; box-sizing: border-box; border-radius: 9px; display: inline-grid; place-items: center;
  font-size: 10.5px; font-weight: 700; font-variant-numeric: tabular-nums; background: color-mix(in srgb, var(--warning) 20%, transparent);
}
.lc-name b { flex: 1; min-width: 0; font-size: 12.5px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.lc-out { display: flex; align-items: center; justify-content: space-between; gap: 6px; padding: 3px 3px 3px 8px; border: 1px dashed var(--border); border-radius: var(--radius-control); color: var(--muted); }
.lc :is(.lc-name, .lc-out) button { flex-shrink: 0; padding: 3px 8px; gap: 4px; font-size: 11.5px; }
.lc .lc-name .lc-icon { padding: 3px 6px; }
.lc ul li { display: grid; grid-template-columns: auto minmax(0, 1fr) auto; align-items: center; gap: 5px; }
.lc ul svg { color: var(--muted); }
.lc ul span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.lc ul .lc-also { display: block; padding-left: 16px; color: var(--muted); }
.lc time { color: var(--muted); font-variant-numeric: tabular-nums; }
.lc-more { font-size: 11.5px; padding: 4px 8px; }
.lc-show { font-size: 12px; padding: 6px 8px; }
.lc-show.on { border-color: var(--warning); background: color-mix(in srgb, var(--warning) 14%, transparent); }
</style>
