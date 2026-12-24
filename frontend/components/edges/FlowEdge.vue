<script setup lang="ts">
// A canvas edge with a removal affordance: a «×» in the middle, visible when the edge is
// selected or under the pointer. The stroke is Vue Flow's (BaseEdge), so the `animated`
// and `edge-seq` classes keep governing colour and dashes; the editor does the real
// removal (inject). Near its two ends a small grip says that each can be taken elsewhere:
// it lies under Vue Flow's own (invisible) anchor, which is what the hand takes.
import { computed, inject, ref, type Ref } from 'vue'
import { BaseEdge, EdgeLabelRenderer, getBezierPath, type Position } from '@vue-flow/core'
import { X } from 'lucide-vue-next'
import { useI18n } from 'vue-i18n'

// Vue Flow passes all the EdgeProps with v-bind; here only those used are declared,
// inline: a type imported in defineProps would need TypeScript in the development
// container, which does not have it. The others stay attributes.
const props = defineProps<{
  id: string
  sourceX: number
  sourceY: number
  targetX: number
  targetY: number
  sourcePosition: string
  targetPosition: string
  markerEnd?: string
  style?: Record<string, any>
  selected?: boolean
  updatable?: boolean | string
}>()
// two roots (stroke + label): the undeclared attributes have nowhere to fall
defineOptions({ inheritAttrs: false })
const { t } = useI18n()
const remove = inject<(id: string) => void>('flowEdgeRemove', () => {})
const hoveredEdge = inject<Ref<string | null>>('flowEdgeHovered', ref(null))
const overButton = ref(false)

const path = computed(() =>
  getBezierPath({
    sourceX: props.sourceX,
    sourceY: props.sourceY,
    sourcePosition: props.sourcePosition as Position,
    targetX: props.targetX,
    targetY: props.targetY,
    targetPosition: props.targetPosition as Position,
  }),
)
const visible = computed(() => !!props.selected || hoveredEdge.value === props.id || overButton.value)
</script>

<template>
  <BaseEdge :id="id" :path="path[0]" :marker-end="markerEnd" :style="style" />
  <template v-if="updatable">
    <circle class="edge-grip of-source" :class="{ 'is-visible': visible }" :cx="sourceX + 9" :cy="sourceY" r="4" />
    <circle class="edge-grip of-target" :class="{ 'is-visible': visible }" :cx="targetX - 9" :cy="targetY" r="4" />
  </template>
  <EdgeLabelRenderer>
    <button
      class="edge-remove nodrag nopan"
      :class="{ 'is-visible': visible, 'is-selected': selected }"
      :style="{ transform: `translate(-50%, -50%) translate(${path[1]}px, ${path[2]}px)` }"
      type="button"
      :tabindex="visible ? 0 : -1"
      :aria-label="t('flowEdge.remove')"
      :title="t('flowEdge.remove')"
      @mouseenter="overButton = true"
      @mouseleave="overButton = false"
      @click.stop="remove(id)"
    >
      <X :size="11" />
    </button>
  </EdgeLabelRenderer>
</template>

<style scoped>
.edge-remove {
  position: absolute;
  display: grid;
  place-items: center;
  width: 20px;
  height: 20px;
  padding: 0;
  border: 1px solid var(--border);
  border-radius: var(--radius-pill, 999px);
  background: var(--panel);
  color: var(--muted);
  box-shadow: var(--shadow-1);
  opacity: 0;
  pointer-events: none;
  transition: opacity var(--dur-2), color var(--dur-2), border-color var(--dur-2), background var(--dur-2);
}
.edge-remove.is-visible { opacity: 1; pointer-events: all; }
.edge-remove.is-selected { border-color: var(--accent); color: var(--text); }
.edge-remove:hover { border-color: var(--danger); color: var(--danger); background: var(--panel-2); box-shadow: var(--shadow-1); }
.edge-remove:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; opacity: 1; pointer-events: all; }
.edge-grip {
  fill: var(--panel); stroke: var(--accent); stroke-width: 1.6; opacity: 0; pointer-events: none;
  transform-box: fill-box; transform-origin: center;
  transition: opacity var(--dur-2), scale var(--dur-2) var(--ease-out), fill var(--dur-2);
}
.edge-grip.is-visible { opacity: 1; }
@media (prefers-reduced-motion: reduce) {
  .edge-remove, .edge-grip { transition: none; }
}
</style>
<style>
/* the anchor under the pointer is Vue Flow's: its grip answers */
.vue-flow__edge.updating .vue-flow__edge-path { stroke: var(--accent); }
.vue-flow__edge:has(.vue-flow__edgeupdater-source:hover) .edge-grip.of-source,
.vue-flow__edge:has(.vue-flow__edgeupdater-target:hover) .edge-grip.of-target { scale: 1.5; fill: var(--accent); }
.vue-flow__edgeupdater { cursor: grab; }
</style>
