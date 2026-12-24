<script setup lang="ts">
// What is told beside «Save» while the flow on the canvas is the copy this tab kept
// (composables/flowOpening.ts): that its version is being checked, when that takes a moment; that it
// could not be, with a way to ask again; that there is a newer one, with a way to open it. In the
// place of what the slot holds, so the bar does not grow a second row for a moment.
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { CloudAlert, LoaderCircle, RotateCw } from 'lucide-vue-next'
import type { FlowCheck } from '~/composables/flowOpening'

const props = defineProps<{ state: FlowCheck }>()
const emit = defineEmits<{ (e: 'again'): void }>()

/** A check over in a moment is not told: the button waits, nothing in the bar moves. */
const TOLD_AFTER_MS = 400
const long = ref(false)
let timer: ReturnType<typeof setTimeout> | undefined
watch(() => props.state, (state) => {
  clearTimeout(timer)
  long.value = false
  if (state === 'running') timer = setTimeout(() => { long.value = true }, TOLD_AFTER_MS)
}, { immediate: true })
const told = computed(() => (props.state === 'running' ? long.value : props.state !== null))
onBeforeUnmount(() => clearTimeout(timer))
</script>

<template>
  <slot v-if="!told" />
  <span class="flow-check" role="status">
    <span v-if="told && state === 'running'" key="running" class="running" :title="$t('flowOpening.checkingWhy')">
      <LoaderCircle :size="12" class="spin" aria-hidden="true" />{{ $t('flowOpening.checking') }}
    </span>
    <span v-else-if="told" :key="`${state}`" class="told" :title="$t(`flowOpening.${state}Why`)">
      <CloudAlert :size="13" aria-hidden="true" />{{ $t(`flowOpening.${state}`) }}
      <button type="button" class="mini" data-testid="flow-check-again" @click="emit('again')">
        <RotateCw :size="11" aria-hidden="true" />{{ $t(`flowOpening.${state}Again`) }}
      </button>
    </span>
  </span>
</template>

<style scoped>
.flow-check:empty { position: absolute; } /* no gap in the bar, and still there to be read out when it speaks */
.running, .told { display: inline-flex; align-items: center; gap: 6px; font-size: 11.5px; white-space: nowrap; }
.running { color: var(--muted); animation: check-in 0.16s ease-out; }
.told { color: var(--warning); animation: check-in 0.16s ease-out; }
.told .mini { display: inline-flex; align-items: center; gap: 4px; }
@keyframes check-in { from { opacity: 0; } }
</style>
