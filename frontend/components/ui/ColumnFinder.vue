<script setup lang="ts">
// A column of a wide table found by its name: a small panel at the table's corner. While the name
// is written the grid behind goes to the best answer (`show`), Enter or a press stays there
// (`go`), Esc puts the table back where it was (`cancel`).
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Search } from 'lucide-vue-next'
import { usePopover } from '~/composables/usePopover'
import { columnParts, findColumns } from '~/composables/gridColumns'
import { shortDtype, type GridColumn } from '~/composables/previewGrid'

const props = defineProps<{
  columns: GridColumn[]
  // opened from the keyboard: there at once
  byKey?: boolean
  place: Record<string, string>
  opener: HTMLElement | null
}>()
const open = defineModel<boolean>('open', { default: false })
const emit = defineEmits<{
  (e: 'show', column: number): void
  (e: 'go', column: number, hand: boolean): void
  (e: 'cancel'): void
}>()
const { t, locale } = useI18n()
const uid = `cf-${Math.random().toString(36).slice(2, 8)}`
/** As many as one reads before writing one more letter. */
const SHOWN = 60

const panel = ref<HTMLElement | null>(null)
const asked = ref('')
const lit = ref(-1) // the place in the list
usePopover(open, panel, () => { open.value = false }, { opener: () => props.opener })

const found = computed(() => (open.value ? findColumns(props.columns.map((c) => c.name), asked.value) : []))
const shown = computed(() => found.value.slice(0, SHOWN))
const count = computed(() => {
  const n = found.value.length
  return asked.value.trim() ? t('gridFind.found', { n: n.toLocaleString(locale.value) }, n) : t('dataGrid.columns', { n: n.toLocaleString(locale.value) }, n)
})
watch(open, (on) => { if (on) { asked.value = ''; lit.value = -1 } })
watch(asked, () => light(asked.value.trim() && shown.value.length ? 0 : -1))
function light(at: number) {
  lit.value = at
  emit('show', shown.value[at] ?? -1)
  if (at >= 0) nextTick(() => panel.value?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: 'nearest' }))
}
function go(at: number, hand: boolean) {
  const j = shown.value[at]
  if (j !== undefined) emit('go', j, hand)
}
function onKey(e: KeyboardEvent) {
  if (e.isComposing) return
  const n = shown.value.length
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault()
    if (n) light(e.key === 'ArrowDown' ? (lit.value + 1) % n : (Math.max(lit.value, 0) - 1 + n) % n)
  } else if (e.key === 'Enter') {
    e.preventDefault()
    go(Math.max(0, lit.value), false)
  } else if (e.key === 'Escape') {
    e.preventDefault()
    e.stopPropagation()
    emit('cancel')
  }
}
</script>

<template>
  <Teleport to="body">
    <Transition name="cf" :css="!byKey">
      <div v-if="open" ref="panel" class="cf" role="dialog" :aria-label="$t('gridFind.open')" :style="place">
        <label class="cf-box">
          <Search :size="13" aria-hidden="true" />
          <input
            v-model="asked" type="text" role="combobox" autocomplete="off" spellcheck="false" autocapitalize="off"
            :placeholder="$t('gridFind.placeholder')" :aria-label="$t('gridFind.open')" aria-expanded="true" aria-autocomplete="list"
            :aria-controls="`${uid}-l`" :aria-activedescendant="lit >= 0 ? `${uid}-${lit}` : undefined" @keydown="onKey"
          />
          <span class="cf-n" role="status" aria-live="polite">{{ count }}</span>
        </label>
        <ul :id="`${uid}-l`" class="cf-list" role="listbox" :aria-label="$t('gridFind.open')">
          <li
            v-for="(j, at) in shown" :id="`${uid}-${at}`" :key="j" role="option" class="cf-row" :class="{ lit: at === lit }"
            :aria-selected="at === lit" @pointerdown.prevent @click="go(at, true)"
          >
            <span class="cf-name"><template v-for="(p, k) in columnParts(columns[j]!.name, asked)" :key="k"><b v-if="p.lit">{{ p.text }}</b><template v-else>{{ p.text }}</template></template></span>
            <span class="cf-type">{{ shortDtype(columns[j]!.dtype) }}</span>
          </li>
          <li v-if="found.length > shown.length" class="cf-more" role="presentation">{{ $t('gridFind.more', { n: (found.length - shown.length).toLocaleString(locale) }) }}</li>
        </ul>
        <p v-if="!found.length" class="cf-none">{{ $t('gridFind.none') }}</p>
      </div>
    </Transition>
  </Teleport>
</template>

<style scoped>
.cf {
  position: fixed; z-index: 2600; width: 300px; display: flex; flex-direction: column; overflow: hidden;
  background: var(--panel); border: 1px solid var(--border); border-radius: var(--radius); box-shadow: var(--shadow-2);
  font-size: 12px; color: var(--text); transform-origin: 0 0;
}
.cf-enter-active { transition: opacity var(--dur-2) var(--ease-out), transform var(--dur-2) var(--ease-out); }
.cf-leave-active { transition: opacity var(--dur-1) ease-out; pointer-events: none; }
.cf-enter-from { opacity: 0; transform: translateY(-4px) scale(0.98); }
.cf-leave-to { opacity: 0; }
@media (prefers-reduced-motion: reduce) { .cf-enter-from { transform: none; } }
.cf-box { display: flex; align-items: center; gap: 7px; flex: none; padding: 0 10px; border-bottom: 1px solid var(--border); color: var(--muted); cursor: text; }
.cf-box svg { flex: none; }
.cf-box input { flex: 1; min-width: 0; height: 34px; margin: 0; padding: 0; border: 0; background: none; box-shadow: none; outline: none; color: var(--text); font: inherit; font-size: 13px; }
.cf-box:focus-within { box-shadow: inset 0 -1px 0 var(--accent); border-bottom-color: var(--accent); }
.cf-n { flex: none; font-size: 11px; font-variant-numeric: tabular-nums; }
.cf-list { margin: 0; padding: 4px; list-style: none; overflow-y: auto; max-height: 264px; overscroll-behavior: contain; }
.cf-row {
  display: flex; align-items: baseline; justify-content: space-between; gap: 10px; min-height: 24px; padding: 4px 7px;
  border-radius: var(--radius-small); cursor: pointer; transition: background-color var(--dur-tint);
}
.cf-row.lit { background: var(--tint-accent); }
@media (hover: hover) and (pointer: fine) { .cf-row:hover:not(.lit) { background: var(--row-hover); } }
.cf-name { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.cf-name b { font-weight: 600; color: var(--accent-hi, var(--accent)); }
.cf-type { flex: none; font: 400 11px/1.3 ui-monospace, SFMono-Regular, Menlo, monospace; color: var(--muted); }
.cf-more, .cf-none { margin: 0; padding: 6px 8px; color: var(--muted); }
.cf-none { padding: 10px 12px 12px; }
</style>
