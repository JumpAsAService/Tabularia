<script setup lang="ts">
// How long ago the rows shown from the page's memory were read, beside the button that reads them
// again: said whole at any width. Nothing for the first seconds: they are the ones just seen.
import { computed } from 'vue'
import { useViewerClock } from '~/composables/viewerClock'
import { liveAge } from '~/composables/viewerLive'

const props = defineProps<{ at: number }>()
const now = useViewerClock(5000)
const age = computed(() => liveAge(now.value - props.at))
</script>

<template>
  <span v-if="age" class="sa muted" :title="$t('viewerLive.readTitle')">{{ $t(age.unit === 's' ? 'viewerLive.readSeconds' : 'viewerLive.readMinutes', { n: age.n }) }}</span>
</template>

<style scoped>
.sa { flex: none; font-size: 12px; white-space: nowrap; font-variant-numeric: tabular-nums; animation: sa-in var(--dur-2) ease-out; }
@keyframes sa-in { from { opacity: 0; } }
</style>
