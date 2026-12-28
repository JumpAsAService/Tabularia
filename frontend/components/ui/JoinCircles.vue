<script setup lang="ts">
// The kind of a join, chosen on the two circles: a click on an area keeps its rows or leaves them
// out (composables/joinCircles.ts says which kind that is). Semi and cross, which are not a set of
// areas, have a button each: pressed again, they go back to the inner join.
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { JOIN_AREAS, JOIN_NAMES, joinAfter, joinHow, joinKeeps, type JoinArea, type JoinHow } from '~/composables/joinCircles'

const props = defineProps<{ modelValue: unknown }>()
const emit = defineEmits<{ (e: 'update:modelValue', how: JoinHow): void }>()
const { t } = useI18n()

const how = computed(() => joinHow(props.modelValue))
function choose(next: JoinHow) { if (next !== how.value) emit('update:modelValue', next) }

// two circles of radius 36 at (62,42) and (106,42): they meet at x = 84
const SHAPES: Record<JoinArea, string> = {
  left: 'M84 13.5A36 36 0 1 0 84 70.5A36 36 0 0 1 84 13.5Z',
  both: 'M84 13.5A36 36 0 0 1 84 70.5A36 36 0 0 1 84 13.5Z',
  right: 'M84 13.5A36 36 0 1 1 84 70.5A36 36 0 0 0 84 13.5Z',
}
const areas = computed(() => JOIN_AREAS.map((area) => ({
  area, shape: SHAPES[area], label: t(`joinCircles.${area}`),
  on: joinKeeps(how.value, area), still: joinAfter(how.value, area) === how.value,
})))
</script>

<template>
  <div class="jc">
    <div class="jc-draw" role="group" :aria-label="$t('params.join_how')">
      <span class="jc-side" aria-hidden="true">{{ $t('joinCircles.leftSide') }}</span>
      <svg viewBox="22 2 124 80">
        <path
          v-for="a in areas" :key="a.area" :d="a.shape" class="jc-area" :class="[a.area, { on: a.on, still: a.still, semi: how === 'semi' }]"
          role="checkbox" tabindex="0" :aria-checked="a.on" :aria-disabled="a.still || undefined" :aria-label="a.label"
          @click="choose(joinAfter(how, a.area))"
          @keydown.enter.prevent="choose(joinAfter(how, a.area))"
          @keydown.space.prevent="choose(joinAfter(how, a.area))"
        ><title>{{ a.label }}</title></path>
      </svg>
      <span class="jc-side" aria-hidden="true">{{ $t('joinCircles.rightSide') }}</span>
    </div>
    <div class="jc-foot">
      <strong aria-live="polite">{{ JOIN_NAMES[how] }}</strong>
      <button
        v-for="h in (['semi', 'cross'] as JoinHow[])" :key="h" type="button" class="jc-other" :aria-pressed="how === h"
        :title="$t(`joinCircles.${h}`)" @click="choose(how === h ? 'inner' : h)"
      >{{ JOIN_NAMES[h] }}</button>
    </div>
  </div>
</template>

<style scoped>
.jc { display: flex; flex-direction: column; gap: 6px; padding: 10px 12px; border: 1px solid var(--border-soft); border-radius: var(--radius-control); background: var(--bg-soft); }
.jc-draw { display: grid; grid-template-columns: 1fr minmax(0, 170px) 1fr; align-items: center; gap: 6px; }
.jc-side { font-size: 12px; color: var(--muted); }
.jc-side:first-child { text-align: right; }
.jc-draw svg { display: block; width: 100%; height: auto; overflow: visible; }
.jc-area { fill: var(--panel-2); stroke: var(--control-border); stroke-width: 1.5; stroke-linejoin: round; cursor: pointer; outline: none; transition: fill 0.16s ease-out; }
.jc-area.left.on { fill: color-mix(in srgb, var(--accent) 55%, var(--bg-soft)); }
.jc-area.right.on { fill: color-mix(in srgb, var(--accent-2) 55%, var(--bg-soft)); }
.jc-area.both.on { fill: color-mix(in srgb, color-mix(in srgb, var(--accent), var(--accent-2)) 80%, var(--bg-soft)); }
/* the semi join takes nothing of the right side: the shared area has the left's colour alone */
.jc-area.both.on.semi { fill: color-mix(in srgb, var(--accent) 55%, var(--bg-soft)); }
.jc-area.still { cursor: default; }
@media (hover: hover) and (pointer: fine) {
  .jc-area:not(.still):hover { stroke: var(--text); }
}
.jc-area:focus-visible { stroke: var(--accent); stroke-width: 3; }
.jc-foot { display: flex; align-items: center; gap: 6px; }
.jc-foot strong { flex: 1; font-size: 13px; font-weight: 600; color: var(--text); }
.jc-other { padding: 4px 8px; font-size: 12px; white-space: nowrap; }
.jc-other[aria-pressed="true"] { color: var(--accent-hi, var(--accent)); background: var(--tint-accent); border-color: var(--accent); }
@media (forced-colors: active) {
  .jc-area { fill: Canvas; stroke: CanvasText; }
  .jc-area.on, .jc-area.both.on.semi { fill: Highlight; }
}
</style>
