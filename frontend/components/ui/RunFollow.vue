<script setup lang="ts">
// What a run says when the nodes cannot: the step at work is out of sight, it is not known which one
// it is, or it waits in the queue. One strip at the foot of the canvas, there only then, with the one
// thing to do about it: be taken along. The view never goes by itself before that is asked
// (composables/useCanvasCamera.ts), and stops at the first touch of the canvas.
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { ArrowRight, Check, CircleDashed, Navigation, X } from 'lucide-vue-next'
import { useI18n } from 'vue-i18n'
import { useVueFlow } from '@vue-flow/core'
import NodeSeconds from '~/components/nodes/NodeSeconds.vue'
import { stripAbove, wayTo } from '~/composables/canvasCamera'
import type { CanvasCamera } from '~/composables/useCanvasCamera'
import type { RunOnCanvas } from '~/composables/useRunSteps'

const props = defineProps<{ run: RunOnCanvas; camera: CanvasCamera; name: (id: string) => string }>()
const { t } = useI18n()
const { viewport, dimensions } = useVueFlow()
const { following } = props.camera
const above = computed(() => stripAbove(dimensions.value))

/** A step that broke out of sight is offered for a while after the run. */
const BROKEN_STAYS_MS = 12_000
const late = ref(false)
let bye: ReturnType<typeof setTimeout> | undefined
watch([props.run.failed, props.run.live], ([id]) => {
  clearTimeout(bye)
  late.value = false
  if (id) bye = setTimeout(() => { late.value = true }, BROKEN_STAYS_MS)
})
onBeforeUnmount(() => clearTimeout(bye))

const away = (id: string | null) => {
  const box = id ? props.camera.boxOf(id) : null
  return box && !props.camera.seen(box) ? box : null
}
type Strip = { kind: 'step' | 'broken' | 'lost' | 'queued'; id?: string; turn?: number }
const strip = computed<Strip | null>(() => {
  const { live, failed, current, lost, queued } = props.run
  const turned = (id: string) => { const box = away(id); return box ? wayTo(box, viewport.value, dimensions.value) : undefined }
  if (failed.value && !late.value && (!live.value || !current.value)) return away(failed.value) ? { kind: 'broken', id: failed.value, turn: turned(failed.value) } : null
  if (!live.value) return null
  if (current.value) return following.value || away(current.value) ? { kind: 'step', id: current.value, turn: turned(current.value) } : null
  return lost.value ? { kind: 'lost' } : queued.value ? { kind: 'queued' } : null
})

function press() {
  const now = strip.value
  if (!now?.id) return
  if (now.kind === 'broken') { props.camera.show(now.id); return }
  if (following.value) following.value = false
  else props.camera.follow(now.id)
}
// taken along: from step to step, and to the one that breaks
watch([props.run.current, props.run.failed], ([id, broke]) => { if (following.value && (broke ?? id)) props.camera.show((broke ?? id)!) })
watch(props.run.live, (on) => { if (!on) following.value = false })

// for a screen reader, the steps as they go: the labels on the nodes are drawings
const spoken = ref('')
watch([props.run.current, props.run.failed], ([id, broke], [was]) => {
  if (broke) spoken.value = t('flowRun.stopped', { name: props.name(broke) })
  else if (id && id !== was) spoken.value = t('flowRun.now', { name: props.name(id) })
})
</script>

<template>
  <div class="run-follow" :class="{ above }" data-camera>
    <p class="sr-only" role="status">{{ spoken }}</p>
    <Transition name="run-strip">
      <div v-if="strip" class="run-strip" :class="strip.kind" data-testid="run-strip">
        <span v-if="strip.kind === 'step'" class="rs-ring" aria-hidden="true"><i /></span>
        <X v-else-if="strip.kind === 'broken'" class="rs-cross" :size="13" :stroke-width="3" aria-hidden="true" />
        <CircleDashed v-else :size="13" aria-hidden="true" />
        <span class="rs-words">
          <!-- where there is little room the sign before it says the rest -->
          <template v-if="strip.id">{{ above ? name(strip.id) : t(strip.kind === 'step' ? 'flowRun.now' : 'flowRun.stopped', { name: name(strip.id) }) }}</template>
          <template v-else>{{ t(strip.kind === 'lost' ? 'flowRun.unknown' : 'flowRun.waiting') }}</template>
        </span>
        <span v-if="strip.kind === 'step'" class="rs-time" aria-hidden="true"><NodeSeconds :since="run.steps.get(strip.id!)?.since ?? 0" /></span>
        <button v-if="strip.id" type="button" :aria-pressed="strip.kind === 'step' ? following : undefined" data-testid="run-follow" @click="press">
          <Check v-if="strip.kind === 'step' && following" :size="13" :stroke-width="2.6" aria-hidden="true" />
          <ArrowRight v-else-if="strip.turn !== undefined" class="rs-way" :size="13" :stroke-width="2.6" :style="{ rotate: `${strip.turn}deg` }" aria-hidden="true" />
          <Navigation v-else :size="12" aria-hidden="true" />
          {{ t(strip.kind === 'broken' ? 'flowRun.goThere' : following ? 'flowRun.following' : 'flowRun.follow') }}
        </button>
      </div>
    </Transition>
  </div>
</template>

<style scoped>
/* between the zoom buttons and the minimap; on a narrow canvas over the minimap (canvasCamera.ts, `stripFoot`) */
.run-follow { position: absolute; left: 52px; right: 204px; bottom: 14px; z-index: 7; display: flex; justify-content: center; pointer-events: none; }
.run-follow.above { right: 14px; bottom: 134px; }
.run-strip {
  pointer-events: auto; display: flex; align-items: center; gap: 8px; min-width: 0; max-width: 100%; padding: 5px 5px 5px 12px;
  border: 1px solid color-mix(in srgb, var(--accent-2) 45%, var(--border)); border-radius: 999px; background: var(--panel); box-shadow: var(--shadow-2);
  color: var(--text); font-size: 12.5px; line-height: 1.3; white-space: nowrap;
}
.run-strip:is(.lost, .queued) { padding-right: 14px; border-color: var(--border); color: var(--muted); }
.run-strip.broken { border-color: color-mix(in srgb, var(--danger) 55%, var(--border)); }
.run-strip > svg { flex: none; }
.rs-cross { color: var(--danger); }
.rs-words { min-width: 0; overflow: hidden; text-overflow: ellipsis; }
.rs-time { flex: none; color: var(--muted); font-variant-numeric: tabular-nums; }
.rs-ring { flex: none; position: relative; width: 13px; height: 13px; border-radius: 50%; overflow: hidden; background: color-mix(in srgb, var(--accent-2) 28%, transparent); mask: radial-gradient(closest-side, transparent 68%, #000 72%); }
.rs-ring > i { position: absolute; inset: 0; background: conic-gradient(transparent 0 40%, var(--accent-2) 95%, transparent); }
.run-strip button {
  flex: none; display: inline-flex; align-items: center; gap: 6px; min-height: 26px; padding: 3px 12px; border: 0; border-radius: 999px;
  background: color-mix(in srgb, var(--accent-2) 20%, var(--panel-2)); box-shadow: none; color: var(--text); font-size: 12px; font-weight: 600;
}
.run-strip button:hover { background: color-mix(in srgb, var(--accent-2) 32%, var(--panel-2)); }
.run-strip button:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
.run-strip.broken button { background: color-mix(in srgb, var(--danger) 16%, var(--panel-2)); }
.run-strip.broken button:hover { background: color-mix(in srgb, var(--danger) 26%, var(--panel-2)); }
.run-strip-enter-active { transition: opacity 0.16s ease-out; }
.run-strip-leave-active { transition: opacity 0.12s ease-out; }
.run-strip-enter-from, .run-strip-leave-to { opacity: 0; }
@media (prefers-reduced-motion: no-preference) {
  .run-strip-enter-active { transition: opacity 0.16s ease-out, transform 0.26s var(--ease-out); }
  .run-strip-enter-from { transform: translateY(10px); }
  .rs-ring > i { animation: rs-turn 1.1s linear infinite; }
  .rs-way { transition: rotate 0.2s var(--ease-out); }
}
@keyframes rs-turn { to { rotate: 1turn; } }
</style>
