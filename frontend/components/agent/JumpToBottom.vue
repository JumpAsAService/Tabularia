<script setup lang="ts">
// The way back to the end of a conversation, for who scrolled up while it was being written
// (composables/useStickToBottom.ts). A dot beats on it when more has arrived below, or when
// something there is waiting for the person. It takes no room: it floats over the end of the
// conversation, right above what comes after it.
import { ArrowDown } from 'lucide-vue-next'
import { useI18n } from 'vue-i18n'

const props = defineProps<{ show: boolean; news?: boolean; waiting?: boolean }>()
const emit = defineEmits<{ (e: 'jump'): void }>()
const { t } = useI18n()
const words = () => t(props.waiting ? 'chatLive.jumpWaiting' : props.news ? 'chatLive.jumpNews' : 'chatLive.jump')
</script>

<template>
  <div class="jump-slot">
    <Transition name="jump">
      <button
        v-if="show"
        type="button"
        class="jump"
        :title="`${words()} (${t('chatLive.endKey')})`"
        :aria-label="words()"
        aria-keyshortcuts="End Meta+ArrowDown"
        @click="emit('jump')"
      >
        <ArrowDown :size="15" aria-hidden="true" />
        <span v-if="news || waiting" class="jump-dot" :class="{ waiting }" aria-hidden="true" />
      </button>
    </Transition>
  </div>
</template>

<style scoped>
.jump-slot { position: relative; height: 0; z-index: 3; }
.jump {
  position: absolute; left: 50%; bottom: 8px; transform: translateX(-50%);
  display: grid; place-items: center; width: 32px; height: 32px; min-height: 0; padding: 0; border-radius: 999px;
  border: 1px solid var(--control-border); background: var(--panel); color: var(--text); box-shadow: 0 4px 14px rgb(0 0 0 / 0.22);
}
.jump:hover { background: var(--panel-2); }
.jump-dot {
  position: absolute; top: -1px; right: -1px; width: 9px; height: 9px; border-radius: 999px;
  background: var(--accent); border: 2px solid var(--panel); box-sizing: content-box;
}
.jump-dot.waiting { background: var(--warning); }
.jump-dot::after { content: ''; position: absolute; inset: 0; border-radius: inherit; background: inherit; animation: jump-ping 1.4s ease-out infinite; }
@keyframes jump-ping { 0% { transform: scale(1); opacity: 0.6; } 70%, 100% { transform: scale(2.4); opacity: 0; } }
.jump-enter-active { transition: opacity 0.16s var(--ease-out, ease-out), transform 0.16s var(--ease-out, ease-out); }
.jump-leave-active { transition: opacity 0.12s ease-out, transform 0.12s ease-out; }
.jump-enter-from, .jump-leave-to { opacity: 0; transform: translate(-50%, 8px); }
@media (prefers-reduced-motion: reduce) {
  .jump-dot::after { animation: none; opacity: 0; }
  .jump-enter-from, .jump-leave-to { transform: translateX(-50%); }
}
</style>
