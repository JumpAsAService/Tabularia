<script setup lang="ts">
// What a source says while its file is on its way (composables/fileLoads.ts): the node fills from the
// left with what has really left; then, full, a light goes across it while the server makes the table
// of it. As the table is there the colour lifts off what the node has been given (its slot).
import { computed, inject, onBeforeUnmount, ref, watch } from 'vue'
import { RotateCw, X } from 'lucide-vue-next'
import NodeSeconds from '~/components/nodes/NodeSeconds.vue'
import { fileSize } from '~/composables/fileDrop'
import { FILE_LOADS_KEY } from '~/composables/fileLoads'
import { useFormat } from '~/composables/useFormat'

const props = defineProps<{ id: string }>()
const loads = inject(FILE_LOADS_KEY, new Map())
const load = computed(() => loads.get(props.id))
const fmt = useFormat()
const size = computed(() => fileSize(load.value?.size ?? 0, fmt.locale.value))
const share = computed(() => fmt.count(Math.floor((load.value?.sent ?? 0) * 100)))

// a small file is there before its percentage could be read, and before its seconds count
const slow = ref(false)
let timer: ReturnType<typeof setTimeout> | undefined
watch([() => load.value?.phase, () => load.value?.since], ([phase]) => {
  clearTimeout(timer)
  slow.value = false
  if (phase === 'sending') timer = setTimeout(() => { slow.value = true }, 250)
  if (phase === 'reading') timer = setTimeout(() => { slow.value = true }, 2000)
}, { immediate: true })
onBeforeUnmount(() => clearTimeout(timer))
</script>

<template>
  <span v-if="load" class="nf-fill" :class="load.phase" aria-hidden="true">
    <i :style="{ transform: `translateX(${load.phase === 'failed' ? -100 : (load.sent - 1) * 100}%)` }" />
    <b v-if="load.phase === 'reading'" />
  </span>
  <div v-if="load && load.phase !== 'done'" class="nf" :class="load.phase">
    <div class="nf-name" :title="load.name">{{ load.name }}</div>
    <p v-if="load.phase === 'failed'" class="nf-why" :title="load.why">{{ load.why }}</p>
    <div class="nf-line">
      <span v-if="load.phase === 'waiting'" class="nf-said">{{ $t('fileDrop.waiting', { size }) }}</span>
      <span v-else-if="load.phase === 'sending'" class="nf-said">{{ slow ? $t('fileDrop.sent', { share, size }) : size }}</span>
      <span v-else-if="load.phase === 'reading'" class="nf-said">{{ $t('fileDrop.reading') }} <NodeSeconds v-if="slow" :since="load.since" /></span>
      <button v-if="load.phase === 'failed' && load.again" type="button" class="nf-again nodrag nopan" @click.stop="load.again()" @dblclick.stop><RotateCw :size="11" aria-hidden="true" /> {{ $t('fileDrop.again') }}</button>
      <button
        v-if="load.stop" type="button" class="nf-stop nodrag nopan" data-testid="file-stop"
        :title="$t(load.phase === 'failed' ? 'fileDrop.away' : 'fileDrop.stop')"
        :aria-label="$t(load.phase === 'failed' ? 'fileDrop.awayOf' : 'fileDrop.stopOf', { name: load.name })"
        @click.stop="load.stop()" @dblclick.stop
      ><X :size="12" :stroke-width="2.4" aria-hidden="true" /></button>
    </div>
  </div>
  <slot v-else />
</template>

<style>
/* Not scoped: it lies on the ground of the node it is in, under all that is written there. */
.node-source { isolation: isolate; }
/* the empty source a new flow starts from makes way for the one that comes with a file */
.canvas .vue-flow__node-source[data-id="source"] > .node { transition: opacity 0.16s ease-out, box-shadow var(--dur-2), border-color var(--dur-2); }
.canvas.file-over .vue-flow__node-source[data-id="source"] > .node { opacity: 0.4; }
.canvas.file-coming .vue-flow__node-source[data-id="source"] { pointer-events: none !important; }
.canvas.file-coming .vue-flow__node-source[data-id="source"] > .node { opacity: 0; }
.nf-fill { position: absolute; inset: 0; z-index: -1; overflow: hidden; border-radius: calc(var(--radius) - 1px); pointer-events: none; }
.nf-fill > i {
  position: absolute; inset: 0; border-right: 2px solid var(--node-accent);
  background: linear-gradient(90deg, color-mix(in srgb, var(--node-accent) 15%, transparent) calc(100% - 64px), color-mix(in srgb, var(--node-accent) 34%, transparent));
}
.nf-fill > b {
  position: absolute; inset: 0 auto 0 0; width: 46%;
  background: linear-gradient(90deg, transparent, color-mix(in srgb, var(--node-accent) 30%, transparent) 60%, color-mix(in srgb, var(--node-accent) 8%, transparent) 97%, transparent);
}
.nf-fill.done { opacity: 0; }
.nf-fill.failed { box-shadow: inset 0 0 0 1.5px var(--danger); }
.nf-fill.failed > i { --node-accent: var(--danger); }

.nf-name { overflow: hidden; max-width: 260px; text-overflow: ellipsis; white-space: nowrap; }
/* the words change as it goes: the node keeps the width its name gives it */
.nf-line { contain: inline-size; display: flex; align-items: center; gap: 6px; color: var(--muted); font-variant-numeric: tabular-nums; white-space: nowrap; }
.nf-said { overflow: hidden; text-overflow: ellipsis; }
.nf-why { margin: 3px 0 5px; max-width: 230px; color: var(--danger); font-size: 12px; line-height: 1.35; display: -webkit-box; -webkit-line-clamp: 3; -webkit-box-orient: vertical; overflow: hidden; }
.nf-line button {
  display: inline-flex; align-items: center; gap: 4px; min-width: 20px; height: 20px; padding: 0 6px; justify-content: center;
  border: 0; border-radius: 999px; background: color-mix(in srgb, var(--text) 9%, transparent); box-shadow: none; color: var(--text); font-size: 11.5px; line-height: 1;
}
.nf-line button:hover { background: color-mix(in srgb, var(--text) 18%, transparent); box-shadow: none; }
.nf-line button:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }
.nf-line .nf-stop { margin: -1px -4px -1px auto; padding: 0; width: 20px; }

@keyframes nf-cross { from { transform: translateX(-100%); } to { transform: translateX(218%); } }
@keyframes nf-lift { from { opacity: 1; } 30% { opacity: 1; } to { opacity: 0; } }
@keyframes nf-given { from { opacity: 0; transform: translateY(5px); } }
@media (prefers-reduced-motion: no-preference) {
  /* the fill goes from one word of the browser to the next (50 ms and more apart) at one pace */
  .nf-fill > i { transition: transform 0.24s linear; }
  .nf-fill.failed > i { transition: transform 0.36s var(--ease-out); }
  .nf-fill > b { animation: nf-cross 1.2s linear infinite; }
  .nf-fill.done { animation: nf-lift 0.6s ease-out; }
  .nf-fill.done ~ .muted { animation: nf-given 0.26s var(--ease-out) backwards; }
}
@media (prefers-reduced-motion: reduce) {
  .nf-fill > b { display: none; }
  .nf-fill.done { animation: nf-lift 0.3s ease-out; }
}
</style>
