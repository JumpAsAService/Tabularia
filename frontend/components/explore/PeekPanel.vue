<script setup lang="ts">
// The quick look (composables/useListPeek.ts): a panel beside a list, with no veil, that shows
// what the row looked at holds while the list stays usable. On a narrow screen it covers the
// list and is a dialog. Opened from the keyboard it is simply there; from the pointer it slides.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { flyingRuns } from '~/composables/runsInFlight'
import { ExternalLink, Play, X } from 'lucide-vue-next'
import { useDialogA11y } from '~/composables/useDialogA11y'
import { PEEK_NARROW, PEEK_WIDTH, clampPeek } from '~/composables/peek'
import type { PeekItem } from '~/composables/useListPeek'
import PeekDatasource from '~/components/explore/PeekDatasource.vue'
import PeekFlow from '~/components/explore/PeekFlow.vue'
import PeekAbout from '~/components/explore/PeekAbout.vue'

const props = defineProps<{ item: PeekItem | null; byKey: boolean; running?: boolean }>()
const emit = defineEmits<{ (e: 'close', keyboard: boolean): void; (e: 'open', item: PeekItem): void; (e: 'run', item: PeekItem): void }>()

const KEEP = 'tabularia.peek.width'
const panel = ref<HTMLElement | null>(null)
const narrow = ref(false)
const viewport = ref(1280)
const wanted = ref(PEEK_WIDTH)
const width = computed(() => clampPeek(wanted.value, viewport.value))
// what was read for the rows looked at, while the panel is open
const cache = new Map<string, unknown>()

function measure() {
  viewport.value = window.innerWidth
  narrow.value = window.innerWidth <= PEEK_NARROW
}
onMounted(() => {
  measure()
  try { wanted.value = Number(localStorage.getItem(KEEP)) || PEEK_WIDTH } catch { /* private mode */ }
  window.addEventListener('resize', measure)
})
onBeforeUnmount(() => window.removeEventListener('resize', measure))
watch(() => !!props.item, (open) => { if (!open) cache.clear() })
// a run started or ended since: what was read of any flow's last runs is old
watch(() => flyingRuns.map((r) => `${r.key}:${r.runId}:${r.state}`).join(), () => {
  for (const k of [...cache.keys()]) if (k.startsWith('runs ')) cache.delete(k)
})

// the panel starts under the top bar, and the page beside it makes room (no animation of widths)
const top = ref(0)
watch([() => !!props.item && !narrow.value, width], ([beside, wide]) => {
  if (!import.meta.client) return
  const html = document.documentElement
  if (!beside) { delete html.dataset.peek; html.style.removeProperty('--peek-room'); return }
  top.value = Math.max(0, document.querySelector('header.topbar')?.getBoundingClientRect().bottom ?? 0)
  html.dataset.peek = ''
  html.style.setProperty('--peek-room', `${wide}px`)
})
onBeforeUnmount(() => {
  delete document.documentElement.dataset.peek
  document.documentElement.style.removeProperty('--peek-room')
})

useDialogA11y(panel, () => narrow.value && !!props.item, () => emit('close', true))

function remember(next: number) {
  wanted.value = clampPeek(next, viewport.value)
  try { localStorage.setItem(KEEP, String(wanted.value)) } catch { /* private mode */ }
}
function drag(e: PointerEvent) {
  if (e.button !== 0) return
  const handle = e.currentTarget as HTMLElement
  handle.setPointerCapture(e.pointerId)
  const move = (m: PointerEvent) => { wanted.value = clampPeek(viewport.value - m.clientX, viewport.value) }
  const up = () => {
    handle.removeEventListener('pointermove', move)
    remember(wanted.value)
  }
  handle.addEventListener('pointermove', move)
  handle.addEventListener('lostpointercapture', up, { once: true })
  e.preventDefault()
}
function nudge(e: KeyboardEvent) {
  const by = e.key === 'ArrowLeft' ? 40 : e.key === 'ArrowRight' ? -40 : 0
  if (!by) return
  e.preventDefault()
  remember(width.value + by)
}

const runnable = computed(() => props.item?.kind === 'flow' && props.item.raw.published_version !== null)
const about = computed(() => props.item?.description?.trim() ?? '')
</script>

<template>
  <ClientOnly>
    <Teleport to="body">
      <div v-if="item && narrow" class="peek-veil" @click="emit('close', false)" />
      <Transition name="peek" :css="!byKey">
        <aside v-if="item" ref="panel" class="peek" tabindex="-1" :style="narrow ? undefined : { width: `${width}px`, top: `${top}px` }"
               :role="narrow ? 'dialog' : 'complementary'" :aria-modal="narrow ? 'true' : undefined" :aria-label="$t('peek.label', { name: item.name })">
          <div v-if="!narrow" class="peek-grip" role="separator" aria-orientation="vertical" tabindex="0" :aria-label="$t('peek.resize')"
               :aria-valuenow="width" aria-valuemin="380" aria-valuemax="760" @pointerdown="drag" @keydown="nudge" />
          <header class="peek-head">
            <component :is="item.icon" :size="16" class="peek-icon" />
            <div class="peek-title">
              <h2 aria-live="polite">{{ item.name }}</h2>
              <p v-if="item.meta && item.meta !== about" class="muted">{{ item.meta }}</p>
            </div>
            <button class="peek-close" :aria-label="$t('peek.close')" :title="`${$t('peek.close')} (Esc)`" @click="emit('close', $event.detail === 0)"><X :size="16" /></button>
          </header>
          <div class="peek-actions">
            <button class="primary" @click="emit('open', item)"><ExternalLink :size="14" /> {{ $t('peek.open') }}</button>
            <button v-if="runnable" :disabled="running" @click="emit('run', item)"><Play :size="14" /> {{ $t('peek.run') }}</button>
            <span v-if="!narrow" class="peek-way muted"><kbd>{{ $t('peek.shiftSpace') }}</kbd> {{ $t('peek.into') }}</span>
          </div>
          <div class="peek-body">
            <p v-if="about" class="peek-desc">{{ about }}</p>
            <PeekDatasource v-if="item.kind === 'datasource'" :ds="item.raw" :cache="cache" />
            <PeekFlow v-else-if="item.kind === 'flow'" :flow="item.raw" :cache="cache" :by-key="byKey" />
            <PeekAbout v-else :item="item" :cache="cache" />
          </div>
        </aside>
      </Transition>
    </Teleport>
  </ClientOnly>
</template>

<style scoped>
.peek {
  position: fixed; top: 0; right: 0; bottom: 0; z-index: 110; max-width: 94vw; box-sizing: border-box;
  display: flex; flex-direction: column; background: var(--panel); border-left: 1px solid var(--border); box-shadow: var(--shadow-2); outline: none;
}
.peek[role="dialog"] { width: 560px; z-index: 121; }
.peek-veil { position: fixed; inset: 0; background: var(--scrim); z-index: 120; }
.peek-grip { position: absolute; top: 0; bottom: 0; left: -4px; width: 8px; cursor: col-resize; touch-action: none; }
.peek-grip:hover, .peek-grip:focus-visible { background: linear-gradient(90deg, transparent 3px, var(--accent) 3px, var(--accent) 5px, transparent 5px); }
.peek-head { display: flex; align-items: flex-start; gap: 10px; padding: 16px 18px 0; }
.peek-icon { color: var(--muted); margin-top: 3px; flex-shrink: 0; }
.peek-title { flex: 1; min-width: 0; }
.peek-title h2 { margin: 0; font-size: 16px; font-weight: 650; overflow-wrap: anywhere; }
.peek-title p { margin: 3px 0 0; font-size: 12px; font-variant-numeric: tabular-nums; }
.peek-close { display: grid; place-items: center; width: 28px; height: 28px; padding: 0; border: 0; border-radius: var(--radius-control); background: transparent; color: var(--muted); }
.peek-close:hover { background: var(--panel-2); color: var(--text); box-shadow: none; }
.peek-actions { display: flex; gap: 8px; padding: 12px 18px; border-bottom: 1px solid var(--border-soft); }
.peek-actions button { display: inline-flex; align-items: center; gap: 7px; height: 32px; box-sizing: border-box; padding: 0 12px; }
.peek-way { margin-left: auto; align-self: center; font-size: 11.5px; text-align: right; }
.peek-way kbd { font: inherit; border: 1px solid var(--border); border-radius: 4px; padding: 0 5px; white-space: nowrap; }
@media (hover: none) { .peek-way { display: none; } }
.peek-body { flex: 1; min-height: 0; overflow-y: auto; overscroll-behavior: contain; display: flex; flex-direction: column; gap: 16px; padding: 14px 18px 20px; }
.peek-desc { margin: 0; font-size: 13px; line-height: 1.5; max-width: 70ch; }
.peek-enter-active { transition: transform 220ms var(--ease-out); }
.peek-leave-active { transition: transform 160ms var(--ease-out); }
.peek-enter-from, .peek-leave-to { transform: translateX(100%); }
@media (prefers-reduced-motion: reduce) {
  .peek-enter-active, .peek-leave-active { transition: opacity 120ms; }
  .peek-enter-from, .peek-leave-to { transform: none; opacity: 0; }
}
</style>

<!-- shared by the bodies and by the lists that open the panel -->
<style>
/* the list is not under the panel: it ends where the panel starts */
html[data-peek] main.content { padding-right: calc(var(--peek-room) + 16px); }
.peek .peek-sec { display: flex; flex-direction: column; gap: 6px; }
.peek .peek-sec h3 { margin: 0; font-size: 12px; font-weight: 600; color: var(--muted); }
.peek .peek-fact { display: flex; flex-wrap: wrap; align-items: baseline; gap: 4px 10px; margin: 0; font-size: 12.5px; }
.peek .peek-in { animation: peek-content 120ms var(--ease-out); }
@keyframes peek-content { from { opacity: 0; } }
/* the row looked at wears a bar of the accent */
tr.peeked > td:first-child, .flow.peeked, .ds.peeked, .card.peeked { box-shadow: inset 3px 0 0 var(--accent); animation: peek-bar 150ms var(--ease-out); }
@keyframes peek-bar { from { box-shadow: inset 0 0 0 var(--accent); } }
/* the eye shows under the pointer and with the keyboard; where there is no pointer it stays */
.peek-eye { opacity: 0; }
tr:hover .peek-eye, .flow-row:hover .peek-eye, .ds-row:hover .peek-eye, .card:hover .peek-eye,
.peeked .peek-eye, .peek-eye:focus-visible { opacity: 1; }
@media (hover: none) { .peek-eye { opacity: 1; } }
</style>
