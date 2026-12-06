<script setup lang="ts">
// Rendering the toasts' queue (see composables/useToast.ts).
// Mounted once only in app.vue: it covers every page, the editor included.
import { CheckCircle2, XCircle, TriangleAlert, Info, X } from 'lucide-vue-next'
import { useToast } from '~/composables/useToast'

const { toasts, dismiss } = useToast()

const icons = { success: CheckCircle2, error: XCircle, warning: TriangleAlert, info: Info }

/**
 * A toast that leaves is taken out of the column where it stands (pinned by its distance from
 * the column's bottom edge, which is the one that stays still), so the toasts around it slide
 * into its place (.toast-move) while it goes out through the right edge.
 */
function pinLeaving(el: Element) {
  const box = el as HTMLElement
  const column = box.parentElement
  if (!column) return
  box.style.width = `${box.offsetWidth}px`
  box.style.bottom = `${column.clientHeight - box.offsetTop - box.offsetHeight}px`
  box.style.right = '0px'
}
</script>

<template>
  <Teleport to="body">
    <div class="toasts" aria-live="polite">
      <TransitionGroup name="toast" @before-leave="pinLeaving">
        <div v-for="t in toasts" :key="t.id" class="toast" :class="t.kind" @click="dismiss(t.id)">
          <component :is="icons[t.kind]" :size="16" class="ticon" />
          <span class="tmsg">{{ t.message }}</span>
          <button class="tx" :title="$t('toastHost.dismiss')" :aria-label="$t('toastHost.dismiss')" @click.stop="dismiss(t.id)"><X :size="13" /></button>
        </div>
      </TransitionGroup>
    </div>
  </Teleport>
</template>

<style scoped>
.toasts {
  position: fixed;
  bottom: 18px;
  right: 18px;
  z-index: 3000;
  display: flex;
  flex-direction: column;
  gap: 8px;
  max-width: 380px;
}
.toast {
  display: flex;
  align-items: flex-start;
  gap: 9px;
  padding: 10px 12px;
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  box-shadow: var(--shadow-2);
  cursor: pointer;
  font-size: 13px;
}
.toast.success { border-color: rgba(110, 231, 183, 0.45); }
.toast.success .ticon { color: var(--accent-2); }
.toast.error { border-color: rgba(255, 107, 107, 0.5); }
.toast.error .ticon { color: var(--danger); }
.toast.warning { border-color: color-mix(in srgb, var(--op-rows, #f59e0b) 45%, transparent); }
.toast.warning .ticon { color: var(--op-rows, #f59e0b); }
.toast.info .ticon { color: var(--accent); }
.ticon { flex: none; margin-top: 1px; }
.tmsg { flex: 1; line-height: 1.35; overflow-wrap: anywhere; }
.tx {
  flex: none;
  padding: 1px 5px;
  background: transparent;
  border: none;
  color: var(--muted);
}
.tx:hover { color: var(--text); box-shadow: none; }

/* in from the right edge the stack hugs, and out through the same edge, faster; the toast that
   leaves is out of the column (pinLeaving), and the others slide into its place */
.toast-enter-active { transition: transform var(--dur-3) var(--ease-out), opacity var(--dur-3) var(--ease-out); }
.toast-leave-active { position: absolute; transition: transform var(--dur-2) ease-out, opacity var(--dur-2) ease-out; pointer-events: none; }
.toast-enter-from, .toast-leave-to { opacity: 0; transform: translateX(100%); }
.toast-move { transition: transform var(--dur-3) var(--ease-out); }
@media (prefers-reduced-motion: reduce) {
  .toast-enter-active, .toast-leave-active { transition: opacity 120ms ease-out; }
  .toast-enter-from, .toast-leave-to { transform: none; }
  .toast-move { transition: none; }
}
</style>
