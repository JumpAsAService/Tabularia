<script setup lang="ts">
// The health of what the lineage map shows. A count says how many; resting on it lights them on the
// map, pressing it brings the camera there, and the arrows go from one to the next.
import { computed, nextTick, ref, watch } from 'vue'
import { AlertTriangle, ChevronLeft, ChevronRight, CircleDashed, CircleX, Clock, Unlink } from 'lucide-vue-next'
import { useI18n } from 'vue-i18n'
import type { LineageHealthKind, LineageItem } from '~/composables/lineageFocus'

const props = defineProps<{
  health: Record<LineageHealthKind, string[]>
  pressed: LineageItem | null
  /** which of the pressed ones one is at: 0, all of them */
  place: { at: number; of: number }
}>()
const emit = defineEmits<{ point: [item: LineageItem | null, e: PointerEvent]; press: [item: LineageItem]; step: [by: 1 | -1] }>()
const { t } = useI18n()

const LOOK: Record<LineageHealthKind, { icon: any; words: string; full: string }> = {
  failed: { icon: CircleX, words: 'lineageWhy.failed', full: 'lineageMap.failedRuns' },
  stale: { icon: Clock, words: 'lineageWhy.stale', full: 'lineageWhy.staleFull' },
  neverRun: { icon: CircleDashed, words: 'lineageWhy.neverRun', full: 'lineageWhy.neverRunFull' },
  restricted: { icon: Unlink, words: 'lineageWhy.restricted', full: 'lineageWhy.restrictedFull' },
}
const rows = computed(() => (Object.keys(LOOK) as LineageHealthKind[])
  .map((of) => ({ of, n: props.health[of].length, ...LOOK[of], on: props.pressed?.kind === 'health' && props.pressed.of === of }))
  .filter((r) => r.n))

// the arrows leave with what was pressed: the focus stays on its count
const root = ref<HTMLElement | null>(null)
watch(() => props.pressed, (is, was) => {
  if (is || was?.kind !== 'health') return
  const count = (document.activeElement as HTMLElement | null)?.closest('.lh-steps')?.parentElement?.querySelector<HTMLElement>('.lh-count')
  if (count && root.value?.contains(count)) nextTick(() => count.focus())
})
</script>

<template>
  <div v-if="rows.length" ref="root" class="ln-block lh" role="group" :aria-label="$t('lineage.health')">
    <span class="lh-title"><AlertTriangle :size="12" /> {{ $t('lineage.health') }}</span>
    <div v-for="r in rows" :key="r.of" class="lh-row" :class="[r.of, { on: r.on }]">
      <button
        class="lh-count"
        :aria-pressed="r.on"
        :title="t(r.full, { n: r.n }, r.n)"
        @pointerenter="emit('point', { kind: 'health', of: r.of }, $event)"
        @pointerleave="emit('point', null, $event)"
        @click="emit('press', { kind: 'health', of: r.of })"
      >
        <component :is="r.icon" :size="13" /> <span>{{ t(r.words, { n: r.n }, r.n) }}</span>
      </button>
      <Transition name="lh-steps">
        <span v-if="r.on && r.n > 1" class="lh-steps">
          <button :aria-label="$t('lineageWhy.prev')" :title="$t('lineageWhy.prev')" class="lh-step" @click="emit('step', -1)"><ChevronLeft :size="14" /></button>
          <span class="lh-place">{{ place.at ? $t('lineageWhy.place', { i: place.at, n: place.of }) : $t('lineageWhy.all') }}</span>
          <button :aria-label="$t('lineageWhy.next')" :title="$t('lineageWhy.next')" class="lh-step" @click="emit('step', 1)"><ChevronRight :size="14" /></button>
        </span>
      </Transition>
    </div>
  </div>
</template>

<style scoped>
/* the block's box is the page's (.ln-block) */
.ln-block.lh { gap: 2px; }
.lh-title { display: inline-flex; align-items: center; gap: 5px; margin-bottom: 4px; font-size: 11px; color: var(--muted); text-transform: uppercase; letter-spacing: 0.03em; }
.lh-row { --tone: var(--danger-text); display: flex; align-items: center; margin: 0 -6px; border-radius: var(--radius-control); transition: background-color var(--dur-2) ease-out; }
.lh-row.stale { --tone: color-mix(in srgb, #d97706 var(--enc-text-mix), var(--text)); }
.lh-row.neverRun { --tone: var(--muted); }
.lh-row.on { background: color-mix(in srgb, var(--tone) 13%, transparent); }
.lh-count {
  flex: 1; min-width: 0; justify-content: flex-start; text-align: left; gap: 7px; min-height: 28px; padding: 4px 6px;
  font-size: 12px; color: var(--tone); background: transparent; border-color: transparent; font-variant-numeric: tabular-nums;
}
.lh-count svg { flex-shrink: 0; }
.lh-count:hover { background: color-mix(in srgb, var(--tone) 9%, transparent); border-color: transparent; box-shadow: none; }
.lh-row.on .lh-count { font-weight: 600; }
.lh-row.on .lh-count:hover { background: transparent; }
.lh-count:active { transform: none; }
.lh-steps { display: inline-flex; align-items: center; flex-shrink: 0; padding-right: 2px; }
.lh-steps button { width: 24px; height: 24px; padding: 0; background: transparent; border-color: transparent; color: var(--tone); }
.lh-steps button:hover { background: color-mix(in srgb, var(--tone) 16%, transparent); box-shadow: none; }
/* as wide as its longest words: the arrows stay under the pointer while one steps */
.lh-place { min-width: 44px; text-align: center; font-size: 11.5px; color: var(--text); white-space: nowrap; font-variant-numeric: tabular-nums; }
.lh-steps-enter-active { transition: opacity var(--dur-2) ease-out, transform var(--dur-2) var(--ease-out); }
.lh-steps-enter-from { opacity: 0; transform: translateX(6px); }
.lh-steps-leave-active { display: none; }
/* brutal frames every button: here one frame holds a count with its arrows */
:root[data-finish="brutal"] .ln-block.lh { gap: 6px; }
:root[data-finish="brutal"] .lh-row { margin: 0; border-radius: 0; box-shadow: inset 0 0 0 1px var(--text); }
:root[data-finish="brutal"] .lh-row.on { box-shadow: inset 0 0 0 2px var(--text); }
:root[data-finish="brutal"] .lh-row :is(.lh-count, .lh-step) { border-color: transparent; }
@media (prefers-reduced-motion: reduce) { .lh-steps-enter-from { transform: none; } }
</style>
