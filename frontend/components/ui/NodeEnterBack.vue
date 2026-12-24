<script setup lang="ts">
// Inside a node (composables/useNodeEnter.ts): the way back to the view there was, said with its key. It is
// there only while there is a view to go back to.
import { Undo2 } from 'lucide-vue-next'
import { useI18n } from 'vue-i18n'
import type { NodeEnter } from '~/composables/useNodeEnter'

defineProps<{ inside: NodeEnter }>()
const { t } = useI18n()
</script>

<template>
  <div class="enter-back" data-camera>
    <Transition name="enter-back">
      <button v-if="inside.away.value" type="button" data-testid="enter-back" aria-keyshortcuts="Escape" @click="inside.leave()">
        <Undo2 :size="13" aria-hidden="true" /> {{ t('nodeEnter.back') }} <kbd aria-hidden="true">Esc</kbd>
      </button>
    </Transition>
  </div>
</template>

<style scoped>
.enter-back { position: absolute; left: 60px; right: 60px; top: 12px; z-index: 7; display: flex; justify-content: center; pointer-events: none; }
.enter-back button {
  pointer-events: auto; display: inline-flex; align-items: center; gap: 7px; min-height: 30px; padding: 4px 8px 4px 12px;
  border: 1px solid var(--border); border-radius: 999px; background: var(--panel); box-shadow: var(--shadow-2); color: var(--text); font-size: 12.5px; white-space: nowrap;
}
.enter-back button:hover { border-color: var(--accent); }
.enter-back button:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
.enter-back kbd { padding: 2px 7px; border: 1px solid var(--border); border-radius: 999px; background: var(--panel-2); color: var(--muted); font: inherit; font-size: 11px; line-height: 1.3; }
.enter-back-enter-active { transition: opacity 0.16s ease-out 0.08s; }
.enter-back-leave-active { transition: opacity 0.1s ease-out; }
.enter-back-enter-from, .enter-back-leave-to { opacity: 0; }
@media (prefers-reduced-motion: no-preference) {
  .enter-back-enter-active { transition: opacity 0.16s ease-out 0.08s, transform 0.24s var(--ease-out) 0.08s; }
  .enter-back-enter-from { transform: translateY(-8px); }
}
</style>
<style>
/* the others stand back, and are still there to be chosen (`data-enter`, useNodeEnter.ts); how they do is in RunSteps.vue */
.canvas[data-enter] .vue-flow__node:not([data-enter-in], [data-run="wait"], .dragging, :hover) { opacity: 0.6; }
</style>
