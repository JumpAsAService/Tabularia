<script setup lang="ts">
// The search of the top bar: a field to press that becomes the palette (components/ui/
// CommandPalette.vue), the one place where the app is searched. Nothing is typed here: the palette
// has the focus from the first instant, and what is typed goes into it.
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Search } from 'lucide-vue-next'
import { keyNames, platformIsMac } from '~/composables/appKeys'
import { readAhead } from '~/composables/lastSeen'
import { usePalette } from '~/composables/usePalette'

const { t } = useI18n()
const { apiFetch } = useApiClient()
const { open, isOpen, fieldAway } = usePalette()
const field = ref<HTMLButtonElement | null>(null)
// the server does not know the keyboard: it writes the keys of most, a Mac's come once here
const keys = ref('Ctrl K')
onMounted(() => { const k = keyNames(platformIsMac()); if (k.mac) keys.value = k.chord(k.mod, 'K') })
/** The pointer is on its way: what the palette shows first is read before the press. */
const ahead = () => readAhead('explore recent', () => apiFetch<{ items: unknown[] }>('/explore/recent?limit=10').then((r) => r.items))
</script>

<template>
  <button
    ref="field"
    v-intent="ahead"
    type="button"
    class="gs"
    :class="{ away: fieldAway }"
    :aria-label="t('palette.open')"
    aria-haspopup="dialog"
    :aria-expanded="isOpen"
    aria-keyshortcuts="Control+K Meta+K"
    @click="open({ from: field })"
  >
    <Search :size="14" aria-hidden="true" />
    <span class="words wide">{{ t('globalSearch.placeholder') }}</span>
    <span class="words narrow">{{ t('palette.short') }}</span>
    <kbd>{{ keys }}</kbd>
  </button>
</template>

<style scoped>
.gs {
  flex: none;
  justify-content: flex-start;
  /* the palette's lens and words are these, four fifths of the size (composables/paletteMotion.ts) */
  gap: 9px;
  width: 232px;
  height: 31px;
  padding: 0 7px 0 10px;
  border: 1px solid var(--control-border);
  background: var(--panel-2);
  color: var(--muted);
  font-size: 13px;
  cursor: text;
}
.gs:hover { box-shadow: none; }
.gs:active { transform: none; }
.gs svg { flex: none; }
.words { flex: 1; min-width: 0; overflow: hidden; text-align: left; white-space: nowrap; }
.narrow { display: none; }
.gs kbd {
  flex: none; min-width: 42px; padding: 0 5px; font: 500 10.5px/16px ui-monospace, SFMono-Regular, Menlo, monospace;
  color: var(--muted); background: var(--panel); border: 1px solid var(--border); border-radius: 4px;
}
/* the brutal finish draws what is pressed in the bar without a box: this is a field and keeps its own
   (:not(#_) only weighs, against the finish's own long rule) */
:root[data-finish="brutal"] .gs:not(#_) { border-color: var(--text); background: var(--panel); color: var(--muted); }
/* its place in the bar while it is the palette */
.gs.away { opacity: 0; transition: none; }
/* The navigation takes precedence in the bar: under 1600px the field says less, on the phone the lens stays. */
@media (max-width: 1600px) {
  .gs { width: auto; }
  .wide { display: none; }
  .narrow { display: block; }
  /* a ring that comes into the bar (components/ui/RunBeacon.vue) has the place of the keys: nothing else moves */
  .topbar:has(.runbeacon.busy, .runbeacon .pill) .gs kbd { display: none; }
}
@media (max-width: 760px) {
  .gs { width: 34px; padding: 0; justify-content: center; cursor: pointer; }
  .words, .gs kbd { display: none; }
}
</style>
