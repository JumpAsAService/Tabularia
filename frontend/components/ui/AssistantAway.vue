<script setup lang="ts">
// The assistant is working on something out of sight: a nod on that side of the canvas, with the way
// there. The view never goes by itself: once asked it takes the person along, until a hand is on the
// canvas (composables/useCanvasCamera.ts).
import { computed, watch } from 'vue'
import { ArrowRight, Sparkles } from 'lucide-vue-next'
import { useI18n } from 'vue-i18n'
import { useVueFlow } from '@vue-flow/core'
import { followMs, viewOn, viewsApart, wayTo } from '~/composables/canvasCamera'
import { awayAt } from '~/composables/assistantDraft'
import type { AssistantOnCanvas } from '~/composables/useAssistantSketch'
import type { CanvasCamera } from '~/composables/useCanvasCamera'

const props = defineProps<{ sketch: AssistantOnCanvas; camera: CanvasCamera; name: (id: string) => string; quiet: boolean }>()
const emit = defineEmits<{ (e: 'close'): void }>()
const { t } = useI18n()
const { viewport, dimensions, getViewport } = useVueFlow()

const at = computed(() => (props.sketch.working.value ? props.sketch.drawn.value?.at ?? null : null))
const away = computed(() => {
  const box = at.value && !props.quiet ? props.sketch.boxOf(at.value) : null
  const on = box && awayAt(box, viewport.value, dimensions.value)
  return on && { id: at.value!, turn: wayTo(box, viewport.value, dimensions.value), ...on }
})
function show() {
  const box = at.value ? props.sketch.boxOf(at.value) : null
  if (!box || props.camera.seen(box)) return
  const view = viewOn(box, dimensions.value, getViewport().zoom, { x: 0.45, y: 0.46 })
  void props.camera.goTo(view, followMs(viewsApart(getViewport(), view, dimensions.value)))
}
function go() {
  props.camera.following.value = true
  show()
}
/** Pressed, or no longer of use, it goes: the focus it has goes to the canvas, not to the top of the page. */
const leave = (el: Element) => { if (el.contains(document.activeElement)) emit('close') }
watch(at, () => { if (props.camera.following.value && !props.quiet) show() })
watch(props.sketch.working, (on) => { if (!on && !props.quiet) props.camera.following.value = false })
</script>

<template>
  <Transition name="ask-away" @before-leave="leave">
    <div v-if="away" class="ask-away" data-camera :style="{ left: `${away.x}px`, top: `${away.y}px`, '--dx': `${Math.cos(away.turn * Math.PI / 180) * -10}px`, '--dy': `${Math.sin(away.turn * Math.PI / 180) * -10}px` }">
      <button type="button" class="ask-away-btn" :class="away.side" data-testid="assistant-away" :title="t('assistantWork.awayHint')" @click="go">
        <Sparkles :size="13" aria-hidden="true" />
        <span>{{ t('assistantWork.away', { name: name(away.id) }) }}</span>
        <ArrowRight class="ask-way" :size="13" :stroke-width="2.6" :style="{ rotate: `${away.turn}deg` }" aria-hidden="true" />
      </button>
    </div>
  </Transition>
</template>

<style scoped>
.ask-away { position: absolute; z-index: 7; width: 0; height: 0; }
.ask-away-btn {
  position: absolute; translate: -50% -50%; display: inline-flex; align-items: center; gap: 7px; min-height: 30px; max-width: 260px; padding: 4px 11px;
  border: 1px solid color-mix(in srgb, var(--accent) 50%, var(--border)); border-radius: 999px; background: var(--panel); box-shadow: var(--shadow-2);
  color: var(--text); font-size: 12px; line-height: 1.3; white-space: nowrap;
}
.ask-away-btn.right { translate: -100% -50%; }
.ask-away-btn.left { translate: 0 -50%; }
.ask-away-btn > span { min-width: 0; overflow: hidden; text-overflow: ellipsis; }
.ask-away-btn > svg { flex: none; color: var(--accent-hi); }
.ask-away-btn:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
.ask-away-enter-active { transition: opacity 0.16s ease-out; }
.ask-away-leave-active { transition: opacity 0.12s ease-out; }
.ask-away-enter-from, .ask-away-leave-to { opacity: 0; }
@media (prefers-reduced-motion: no-preference) {
  .ask-away-enter-active { transition: opacity 0.16s ease-out, transform 0.26s var(--ease-out); }
  .ask-away-enter-from { transform: translate(var(--dx), var(--dy)); }
  .ask-way { transition: rotate 0.2s var(--ease-out); }
}
</style>
