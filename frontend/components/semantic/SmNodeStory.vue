<script setup lang="ts">
// What a card of the semantic model's diagram wears while something is done to the model, and after
// (composables/useSemanticStory.ts): the arc of a table being written, the tick of a key found in order
// or of a write that has ended, the cross of one that failed. The page says all of it in words too.
import { computed, inject } from 'vue'
import { useVueFlow } from '@vue-flow/core'
import { X } from 'lucide-vue-next'
import NodeTick from '~/components/nodes/NodeTick.vue'
import NodeWork from '~/components/nodes/NodeWork.vue'
import { SM_STORY_KEY } from '~/composables/useSemanticStory'

const props = defineProps<{ id: string }>()
const story = inject(SM_STORY_KEY, null)
const why = computed(() => story?.crossed.get(props.id))
// a mark that keeps its size when the diagram is seen from afar, as the arc's seconds do
const { viewport } = useVueFlow()
const near = computed(() => Math.min(2.2, Math.max(1, 0.95 / viewport.value.zoom)))
</script>

<template>
  <div class="sm-story">
    <NodeWork :id="id" />
    <NodeTick :on="!!story?.ticked.has(id)" :style="{ '--near': near }" />
    <span v-if="why !== undefined" class="node-tick node-cross" :style="{ '--near': near }" role="img" :title="why" :aria-label="why"><X :size="11" :stroke-width="3" aria-hidden="true" /></span>
  </div>
</template>

<style>
/* Not scoped: the marks are the nodes' own (assets/main.css, `.node-tick`), here on a card of this diagram. */
.sm-story { display: contents; --tick: var(--accent-2); --node-accent: var(--accent); }
.sm-story > .node-work { border-radius: calc(var(--radius-control) + 1px); }
/* on the card's edge, over its corner: neither «Facts» nor the X of a table not joined is under it */
.sm-story > .node-tick { top: -13px; right: 14px; z-index: 2; scale: var(--near, 1); transform-origin: bottom right; }
.sm-story > .node-cross { --tick: var(--danger); }
/* the table is being written: the engine is at work along the joins (Vue Flow's own dashes) */
@media (prefers-reduced-motion: no-preference) {
  .writing .vue-flow__edge .vue-flow__edge-path { stroke-dasharray: 5; animation: dashdraw 0.5s linear infinite; }
}
</style>
