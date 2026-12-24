<script setup lang="ts">
// The ring of a run (components/ui/RunBeacon.vue, in the bar and in its list): an arc that turns
// while nobody can say how much is left, or fills with what is done; then it closes, and a tick or a
// cross is drawn in it. It stands still when what is known of the run is old. Its words are beside it.
defineProps<{
  state: 'live' | 'done' | 'failed' | 'lost'
  /** how much of it is behind, 0 to 1 */
  part?: number | null
  size?: number
}>()
const ROUND = 75.4 // 2π·12
</script>

<template>
  <span class="rr" :class="[state, { counted: part != null }]" :style="{ width: `${size ?? 30}px`, height: `${size ?? 30}px` }" aria-hidden="true">
    <svg class="rr-ring" viewBox="0 0 30 30">
      <circle class="rr-track" cx="15" cy="15" r="12" />
      <circle class="rr-arc" cx="15" cy="15" r="12" :style="state === 'live' && part != null ? { strokeDashoffset: ROUND * (1 - Math.max(0.04, part)) } : undefined" />
    </svg>
    <svg v-if="state === 'done' || state === 'failed'" :key="state" class="rr-sign" viewBox="0 0 30 30">
      <path v-if="state === 'done'" pathLength="1" d="M9.8 15.6l3.6 3.6 7-8" />
      <template v-else><path pathLength="1" d="M10.8 10.8l8.4 8.4" /><path pathLength="1" class="second" d="M19.2 10.8l-8.4 8.4" /></template>
    </svg>
    <span v-else class="rr-in"><slot /></span>
  </span>
</template>

<style scoped>
.rr { position: relative; display: inline-grid; place-items: center; flex: none; color: var(--accent-hi); }
.rr.done { color: var(--accent-2); }
.rr.failed { color: var(--danger); }
.rr.lost { color: var(--muted); }
.rr svg { position: absolute; inset: 0; width: 100%; height: 100%; fill: none; stroke: currentColor; stroke-width: 2; stroke-linecap: round; stroke-linejoin: round; }
.rr-ring { transform: rotate(-90deg); }
.rr .rr-track { stroke: var(--border); }
.rr-arc { stroke-dasharray: 75.4; stroke-dashoffset: 0; transition: stroke-dashoffset 220ms var(--ease-out); }
.live .rr-arc { stroke-dashoffset: 54; }
.live:not(.counted) .rr-ring { animation: rr-turn 1.1s linear infinite; }
.lost .rr-arc { stroke-dasharray: 2 6; stroke-linecap: butt; }
.rr .rr-sign { stroke-width: 2.4; }
.rr-sign path { stroke-dasharray: 1; animation: tick-draw 220ms var(--ease-out) 90ms backwards; }
.rr-sign .second { animation-delay: 170ms; }
.failed { animation: rr-no 300ms ease-out 120ms; }
.rr-in { position: relative; font-size: 10px; font-weight: 600; line-height: 1; letter-spacing: -0.02em; font-variant-numeric: tabular-nums; color: var(--text); }
@keyframes rr-turn { from { transform: rotate(-90deg); } to { transform: rotate(270deg); } }
@keyframes rr-no { 20% { transform: translateX(-3px); } 45% { transform: translateX(3px); } 70% { transform: translateX(-1.5px); } }
@media (prefers-reduced-motion: reduce) {
  .live .rr-ring, .rr-sign path, .failed { animation: none; }
  .rr-arc { transition: none; }
}
</style>
