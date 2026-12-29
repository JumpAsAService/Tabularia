<script setup lang="ts">
// The flow's options: a button in the editor's bar that opens a small box. An option that is on is
// said by the button itself, without opening it. The box closes as HelpMark's does: Esc (the focus
// goes back to the button), a click outside, the focus leaving it.
import { computed, nextTick, onBeforeUnmount, ref, useId, watch } from 'vue'
import { MemoryStick } from 'lucide-vue-next'
import { engineFamily } from '~/composables/useClickhouseServers'
import { ignoresSaveMemory } from '~/composables/flowOptions'

const props = defineProps<{
  saveMemory: boolean
  /** the flow's engines, development and production, each with its readable label */
  engines: { id: string; label: string }[]
  /** whoever may not change the flow reads the option and cannot switch it */
  readOnly?: boolean
}>()
const emit = defineEmits<{ (e: 'update:saveMemory', on: boolean): void }>()

const without = computed(() => [...new Set(props.engines.filter((e) => ignoresSaveMemory(e.id)).map((e) => e.label))].join(', '))
// an external ClickHouse that is sent the data ignores it too; which way it works is not known here
const onClickhouse = computed(() => props.engines.some((e) => engineFamily(e.id) === 'clickhouse'))

const open = ref(false)
const root = ref<HTMLElement | null>(null)
const button = ref<HTMLButtonElement | null>(null)
const box = ref<HTMLElement | null>(null)
const boxId = useId()
const helpId = useId()
const shift = ref(0) // px the box is moved left of the button to stay inside the window

async function place() {
  shift.value = 0
  await nextTick()
  if (!box.value || !root.value) return
  const from = root.value.getBoundingClientRect().left
  const width = box.value.getBoundingClientRect().width
  shift.value = Math.max(0, Math.min(from + width - (window.innerWidth - 8), from - 8))
}

function onDocPointer(e: Event) {
  if (root.value && !root.value.contains(e.target as Node)) open.value = false
}
function onKey(e: KeyboardEvent) {
  if (e.key !== 'Escape') return
  e.stopPropagation() // the Esc that closes the box does nothing else
  open.value = false
  button.value?.focus()
}
function onFocusOut(e: FocusEvent) {
  const to = e.relatedTarget as Node | null
  if (to && root.value && !root.value.contains(to)) open.value = false
}

function listen(on: boolean) {
  if (on) {
    document.addEventListener('pointerdown', onDocPointer, true)
    document.addEventListener('keydown', onKey, true)
    window.addEventListener('resize', place)
  } else {
    document.removeEventListener('pointerdown', onDocPointer, true)
    document.removeEventListener('keydown', onKey, true)
    window.removeEventListener('resize', place)
  }
}
watch(open, (on) => {
  listen(on)
  if (on) void place()
})
onBeforeUnmount(() => listen(false))
</script>

<template>
  <span ref="root" class="flowopts" @focusout="onFocusOut">
    <button
      ref="button"
      type="button"
      class="opts-btn"
      :class="{ on: saveMemory }"
      data-testid="flow-options"
      :title="$t('flowOptions.title')"
      :aria-label="saveMemory ? $t('flowOptions.titleOn') : $t('flowOptions.title')"
      :aria-expanded="open"
      :aria-controls="boxId"
      @click="open = !open"
    ><MemoryStick :size="15" aria-hidden="true" /><span v-if="saveMemory">{{ $t('flowOptions.saveMemory') }}</span></button>
    <div
      v-show="open"
      :id="boxId"
      ref="box"
      class="opts-box"
      role="group"
      :aria-label="$t('flowOptions.title')"
      :style="{ left: `${-shift}px` }"
    >
      <label class="opts-switch">
        <input
          type="checkbox"
          role="switch"
          :checked="saveMemory"
          :disabled="readOnly"
          :aria-describedby="helpId"
          @change="emit('update:saveMemory', ($event.target as HTMLInputElement).checked)"
        />
        {{ $t('flowOptions.saveMemory') }}
      </label>
      <div :id="helpId" class="opts-help">
        <p>{{ $t('flowOptions.saveMemoryHelp') }}</p>
        <p v-if="without" class="opts-none">{{ $t('flowOptions.noEffect', { engine: without }) }}</p>
        <p v-if="onClickhouse">{{ $t('flowOptions.pushNoEffect') }}</p>
      </div>
    </div>
  </span>
</template>

<style scoped>
.flowopts { position: relative; display: inline-flex; flex: none; }
.opts-btn { display: inline-flex; align-items: center; gap: 5px; white-space: nowrap; }
.opts-btn.on { color: var(--accent-hi); border-color: var(--accent); }
.opts-box {
  position: absolute; z-index: 20; top: calc(100% + 6px); left: 0;
  width: 300px; max-width: calc(100vw - 16px);
  display: flex; flex-direction: column; gap: 8px; padding: 10px 12px;
  background: var(--panel); color: var(--text); border: 1px solid var(--border);
  border-radius: var(--radius); box-shadow: var(--shadow-2);
  font-size: 12.5px; line-height: 1.45; text-align: left; white-space: normal;
  animation: opts-in var(--dur-2) var(--ease-out);
}
.opts-switch { display: flex; align-items: center; gap: 8px; margin: 0; color: var(--text); font-size: 13px; font-weight: 550; }
.opts-switch input { flex: none; }
.opts-help { color: var(--muted); }
.opts-help p { margin: 0; }
.opts-help p + p { margin-top: 6px; }
.opts-help .opts-none { color: var(--warning); }
@keyframes opts-in { from { opacity: 0; transform: translateY(-2px); } }
@media (prefers-reduced-motion: reduce) { .opts-box { animation: none; } }
</style>
