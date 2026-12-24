<script setup lang="ts">
// Beside the Viewer's button while the engine answers: what it is doing, for how long, and the way
// to stop it. A quick answer (two tenths of a second) shows nothing of this.
import { computed } from 'vue'
import { useViewerClock } from '~/composables/viewerClock'

// `since`: when the request left (performance.now())
const props = defineProps<{ text: string; since: number }>()
const emit = defineEmits<{ (e: 'cancel'): void }>()
const now = useViewerClock(500, () => performance.now())
const seconds = computed(() => Math.floor((now.value - props.since) / 1000))
</script>

<template>
  <span class="as muted">
    <span class="as-text">{{ text }}{{ seconds >= 1 ? ` ${$t('dataGrid.seconds', { s: seconds })}` : '' }}</span>
    <button type="button" class="mini" @click="emit('cancel')">{{ $t('dataGrid.cancel') }}</button>
  </span>
</template>

<style scoped>
.as { display: inline-flex; align-items: center; gap: 8px; min-width: 0; white-space: nowrap; animation: as-in var(--dur-2) ease-out 0.2s backwards; }
.as-text { min-width: 0; overflow: hidden; text-overflow: ellipsis; font-variant-numeric: tabular-nums; }
.as .mini { flex: none; padding: 3px 8px; font-size: 11.5px; }
@keyframes as-in { from { opacity: 0; visibility: hidden; } }
</style>
