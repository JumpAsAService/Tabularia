<script setup lang="ts">
// The tick a node wears for a few seconds when something of its own has gone well: the run of an
// Output, the copy of a step in the cache (FlowEditor, `tick`; assets/main.css, `.node-tick`).
// Words say it elsewhere (the bar and the toast, the node's footer): hidden from screen readers.
defineProps<{ on: boolean }>()
</script>

<template>
  <Transition name="tick">
    <span v-if="on" class="node-tick" aria-hidden="true">
      <svg width="11" height="11" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="3" stroke-linecap="round" stroke-linejoin="round"><path pathLength="1" d="M4 12.5 9.5 18 20 6.5" /></svg>
    </span>
  </Transition>
</template>
