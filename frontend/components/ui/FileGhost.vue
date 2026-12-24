<script setup lang="ts">
// Files over the flow editor (composables/useFileDrop.ts): the canvas shows it takes them, and under the
// pointer there is the sheet that is about to be a node, of a node's size and where the node will be.
// Let go, it fades over the node born in its place. Over a source it gives way to that source.
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Ban, FileText, Replace } from 'lucide-vue-next'
import type { FileDrag } from '~/composables/useFileDrop'

const props = defineProps<{ drag: FileDrag }>()
const { t } = useI18n()
const hand = computed(() => props.drag.hand.value)
const at = computed(() => props.drag.at.value)
const node = computed(() => (hand.value?.over && hand.value.over !== 'floor' ? hand.value.over : null))
const said = computed(() => hand.value?.why
  || (node.value ? (node.value.name ? t('fileDrop.replaces', { name: node.value.name }) : t('fileDrop.fills')) : ''))
const sheets = computed(() => Math.min(3, hand.value?.n ?? 1))
</script>

<template>
  <div class="file-room" :class="{ near: hand && !hand.why, here: hand?.over === 'floor' && !hand.why }" aria-hidden="true">
    <Transition name="file-hand">
      <div v-if="hand?.over" class="file-hand" :style="{ translate: `${at.x}px ${at.y}px`, '--zoom': at.zoom }">
        <div class="stack" :class="{ away: node || hand.why }">
          <div v-for="i in sheets" :key="i" class="sheet" :style="{ '--i': sheets - i }">
            <div class="st"><FileText :size="13" /> {{ $t('sourceNode.title') }}</div>
            <div class="sb">{{ $t('fileDrop.files', { n: hand.n }, hand.n) }}<br><span class="muted">{{ $t('fileDrop.let', hand.n) }}</span></div>
          </div>
        </div>
        <Transition name="file-said">
          <p v-if="said" :key="said" class="said" :class="{ no: hand.why, left: at.left, above: at.above }"><Ban v-if="hand.why" :size="13" /><Replace v-else :size="13" /> {{ said }}</p>
        </Transition>
      </div>
    </Transition>
  </div>
</template>

<style scoped>
.file-room { position: absolute; inset: 0; z-index: 7; overflow: hidden; pointer-events: none; }
/* the floor that takes them: seen as soon as they come over the window, whole once they are here */
.file-room::before {
  content: ''; position: absolute; inset: 7px; border: 1.5px dashed var(--accent-2); border-radius: calc(var(--radius) + 2px);
  background: color-mix(in srgb, var(--accent-2) 5%, transparent); opacity: 0; transition: opacity 0.14s ease-out;
}
.file-room.near::before { opacity: 0.5; }
.file-room.here::before { opacity: 1; }

.file-hand { position: absolute; left: 0; top: 0; }
.stack { scale: var(--zoom); transform-origin: 0 0; transition: opacity 0.12s ease-out; }
.stack.away { opacity: 0; }
.sheet {
  position: absolute; left: 0; top: 0; min-width: 160px; font-size: 13px; white-space: nowrap;
  translate: 0 calc(var(--i) * 6px); z-index: calc(3 - var(--i));
  border: 1px dashed color-mix(in srgb, var(--accent-2) 75%, var(--border)); border-left: 3px solid var(--accent-2); border-radius: var(--radius);
  background: color-mix(in srgb, var(--accent-2) 9%, color-mix(in srgb, var(--panel) 90%, transparent)); box-shadow: var(--shadow-2);
}
.st { display: flex; align-items: center; gap: 6px; padding: 7px 10px; font-weight: 600; border-bottom: 1px solid var(--border-soft); }
.sb { padding: 8px 10px; font-variant-numeric: tabular-nums; }
.said {
  position: absolute; left: 14px; top: calc(16px * var(--zoom) + 22px); margin: 0; display: inline-flex; align-items: center; gap: 6px; width: max-content; max-width: 340px;
  padding: 5px 11px; border: 1px solid color-mix(in srgb, var(--accent-2) 55%, var(--border)); border-radius: 14px;
  background: var(--panel); box-shadow: var(--shadow-2); font-size: 12.5px; line-height: 1.35;
}
.said.left { left: auto; right: calc(-26px * var(--zoom) + 8px); }
.said.above { top: auto; bottom: calc(-16px * var(--zoom) + 14px); }
.said svg { flex: none; color: var(--accent-2); }
.said.no { border-color: color-mix(in srgb, var(--danger) 55%, var(--border)); }
.said.no svg { color: var(--danger); }

.file-hand-enter-active { transition: opacity 0.1s ease-out; }
.file-hand-leave-active { transition: opacity 0.14s ease-out; }
.file-hand-enter-from, .file-hand-leave-to { opacity: 0; }
.file-said-enter-active { transition: opacity 0.12s ease-out, transform 0.16s var(--ease-out); }
.file-said-leave-active { transition: opacity 0.08s ease-out; }
.file-said-enter-from, .file-said-leave-to { opacity: 0; }
@media (prefers-reduced-motion: no-preference) { .file-said-enter-from { transform: translateY(-4px); } }
</style>
