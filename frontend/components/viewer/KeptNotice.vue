<script setup lang="ts">
// Under the Viewer's table when something went wrong and the table is still there: what was not
// done and why, that the rows are the ones of before, and what to do about it. The engine's own
// words are short here, whole in the tooltip.
import { computed } from 'vue'
import { CircleAlert, RotateCw, Undo2, X } from 'lucide-vue-next'

// `title` and `why`: said by the Viewer (none: the server's words are all there is); `first`: the
// button that mends it (try again is always there with one); `undo`: a change that can be taken
// back, which the notice stays for
const props = defineProps<{ title: string; why: string; detail: string; first?: 'undo' | 'retry'; undo?: boolean; busy?: boolean }>()
const acts = computed(() => (!props.first ? [] : !props.undo ? ['retry'] : props.first === 'undo' ? ['undo', 'retry'] : ['retry', 'undo']))
const emit = defineEmits<{ (e: 'undo' | 'retry' | 'close'): void }>()
// an engine answers with the query and a caret under it: the first line says what is wrong
const short = computed(() => props.detail.split('\n')[0].replace(/^Error while running the flow:\s*/i, ''))
</script>

<template>
  <div class="kn">
    <CircleAlert :size="16" class="kn-icon" aria-hidden="true" />
    <p class="kn-text" role="alert">
      <template v-if="title"><strong>{{ title }}</strong> {{ why }} {{ $t('viewerLive.kept') }} </template>
      <span v-if="short" class="kn-detail" :class="{ alone: !title }" :title="detail">{{ short }}</span>
    </p>
    <template v-for="(act, i) in acts" :key="act">
      <button v-if="act === 'undo'" type="button" class="kn-undo" :class="{ 'kn-quiet': i }" @click="emit('undo')"><Undo2 :size="13" aria-hidden="true" /> {{ $t('viewerLive.undo') }}</button>
      <button v-else type="button" class="kn-retry" :class="{ 'kn-quiet': i }" :aria-disabled="busy || undefined" @click="busy || emit('retry')"><RotateCw :size="12" aria-hidden="true" /> {{ $t('viewerLive.retry') }}</button>
    </template>
    <button v-if="!undo" type="button" class="kn-quiet kn-x" :aria-label="$t('viewerLive.close')" :title="$t('viewerLive.close')" @click="emit('close')"><X :size="14" aria-hidden="true" /></button>
  </div>
</template>

<style scoped>
.kn {
  position: relative; flex: none; display: flex; align-items: center; gap: 10px; padding: 9px 12px; border-top: 1px solid color-mix(in srgb, var(--danger) 45%, var(--border));
  background: color-mix(in srgb, var(--danger) 9%, var(--panel)); font-size: 12.5px; line-height: 1.4;
  animation: kn-in var(--dur-3) var(--ease-out) backwards;
}
.kn-icon { flex: none; color: var(--danger-text, var(--danger)); }
.kn-text { flex: 1; min-width: 0; margin: 0; }
.kn-text strong { font-weight: 600; }
.kn-detail { color: var(--muted); font-size: 11.5px; overflow-wrap: anywhere; display: block; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.kn-detail.alone { color: var(--danger-text, var(--danger)); font-size: 12.5px; white-space: normal; }
.kn button { flex: none; display: inline-flex; align-items: center; gap: 6px; padding: 5px 10px; font-size: 12px; white-space: nowrap; }
.kn-quiet { border-color: transparent; background: transparent; box-shadow: none; color: var(--muted); }
.kn-quiet:hover { color: var(--text); background: var(--panel-2); box-shadow: none; }
.kn .kn-x { padding: 5px; }
@keyframes kn-in { from { opacity: 0; transform: translateY(6px); } }
@media (prefers-reduced-motion: reduce) { .kn { animation-name: kn-fade; } }
@keyframes kn-fade { from { opacity: 0; } }
@media (max-width: 760px) { .kn { flex-wrap: wrap; } .kn-text { flex-basis: 80%; } }
</style>
