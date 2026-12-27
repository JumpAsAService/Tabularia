<script setup lang="ts">
// What is picked in a list, and what can be done with it: a bar that comes up at the foot of the
// page while something is. How many, then the list's own commands (the slot), then the way out.
// From the keyboard it is there at once. It steps aside while the picked rows are in the hand.
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { X } from 'lucide-vue-next'
import { byHand } from '~/composables/lastPress'

const props = defineProps<{ count: number; busy?: boolean }>()
const emit = defineEmits<{ (e: 'clear'): void }>()

const hand = ref(false)
const shown = ref(props.count) // the bar leaves with the number it had, not with 0
const num = ref<HTMLElement | null>(null)
watch(() => props.count, (now, was) => {
  hand.value = byHand()
  if (!now) return
  shown.value = now
  // the number goes the way it changes: up when one more is picked
  if (was && hand.value) num.value?.animate([{ transform: `translateY(${now > was ? 8 : -8}px)`, opacity: 0 }, { transform: 'none', opacity: 1 }], { duration: 160, easing: 'cubic-bezier(0.16, 1, 0.3, 1)' })
}, { flush: 'pre' })
// said to the page: where the window has no room for both, the notices stand above the bar (the style below)
const tell = () => { document.documentElement.toggleAttribute('data-selbar', props.count > 0) }
onMounted(tell)
watch(() => props.count > 0, tell)
onBeforeUnmount(() => document.documentElement.removeAttribute('data-selbar'))
</script>

<template>
  <Transition name="selbar" :css="hand">
    <div v-if="count" class="selbar" role="region" :aria-label="$t('rowPick.bar')" :aria-busy="busy || undefined">
      <div class="selbar-in">
        <span class="selbar-n"><b ref="num">{{ shown }}</b> {{ $t('rowPick.chosen', shown) }}</span>
        <slot />
        <button type="button" class="selbar-x" :title="`${$t('rowPick.clear')} (Esc)`" :aria-label="$t('rowPick.clear')" @click="emit('clear')"><X :size="15" /></button>
      </div>
    </div>
  </Transition>
</template>

<style scoped>
.selbar {
  position: fixed;
  left: 0;
  right: var(--peek-room, 0px); /* the quick look stands beside the list: the bar stays under the list */
  bottom: max(18px, env(safe-area-inset-bottom));
  z-index: 90;
  display: flex;
  justify-content: center;
  padding: 0 12px;
  pointer-events: none;
  transition: transform var(--dur-3) var(--ease-out), opacity var(--dur-2) ease-out;
}
.selbar-in {
  display: flex;
  align-items: center;
  gap: 8px;
  max-width: 100%;
  box-sizing: border-box;
  padding: 7px 7px 7px 16px;
  background: var(--panel);
  color: var(--text);
  border: 1px solid color-mix(in srgb, var(--accent) 40%, var(--border));
  border-radius: calc(var(--radius) + 3px);
  box-shadow: var(--shadow-2);
  font-size: 13px;
  pointer-events: auto;
}
.selbar-n { margin-right: 6px; white-space: nowrap; }
.selbar-n b { display: inline-block; min-width: 1ch; text-align: right; font-weight: 650; font-variant-numeric: tabular-nums; }
.selbar-in :deep(button:not(.selbar-x)) { display: inline-flex; align-items: center; gap: 7px; height: 32px; box-sizing: border-box; padding: 0 12px; white-space: nowrap; }
.selbar-x { display: grid; place-items: center; width: 32px; height: 32px; padding: 0; border: 0; background: transparent; color: var(--muted); }
.selbar-x:hover { color: var(--text); background: var(--panel-2); box-shadow: none; }
.selbar-enter-from { transform: translateY(calc(100% + 24px)); }
.selbar-leave-active { transition: transform 160ms var(--ease-out), opacity 160ms ease-out; }
.selbar-leave-active .selbar-in { pointer-events: none; }
.selbar-leave-to { transform: translateY(24px); opacity: 0; }
:global(html[data-rowdrag] .selbar) { transform: translateY(calc(100% + 24px)); opacity: 0; }
@media (max-width: 480px) { .selbar-in { gap: 5px; padding-left: 12px; } .selbar-n { margin-right: 0; } }
@media (prefers-reduced-motion: reduce) {
  .selbar, .selbar-leave-active { transition: opacity 120ms ease-out; }
  .selbar-enter-from { transform: none; opacity: 0; }
  .selbar-leave-to { transform: none; }
  :global(html[data-rowdrag] .selbar) { transform: none; }
}
</style>
<style>
/* the bar is 48px tall and stands in the middle, the notices take 448px at the right: they would lie on its commands */
@media (max-width: 1240px) {
  .toasts { transition: translate var(--dur-3) var(--ease-out); }
  html[data-selbar] .toasts { translate: 0 calc(-38px - max(18px, env(safe-area-inset-bottom))); }
}
@media (max-width: 1240px) and (prefers-reduced-motion: reduce) { .toasts { transition: none; } }
</style>
