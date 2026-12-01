<script setup lang="ts">
// A small «?» that opens a box with a sentence or two and a link to the guide's page.
//
//   <HelpMark path="capabilities/incremental-datasources" :label="label">Two sentences.</HelpMark>
//
// `path` is read against the guide's address (the public `docsUrl`, so a copy kept inside a network
// can point it at its own guide). The box closes with Esc (the focus goes back to the mark), with a
// click outside, and when the focus leaves it; the link inside is an ordinary one, so the keyboard
// reaches it with Tab. It opens under the mark and is moved sideways to stay inside whatever would
// cut it: the page, or a card around it that hides what overflows.
import { computed, nextTick, onBeforeUnmount, ref, useId, watch } from 'vue'
import { CircleHelp } from 'lucide-vue-next'

const props = defineProps<{
  /** the guide's page, without the address: `capabilities/incremental-datasources` */
  path: string
  /** what the button says to a screen reader: «Help: refresh mode» */
  label: string
}>()

const config = useRuntimeConfig()
// an address set empty is no address: the project's public guide, as when it is not set at all
const GUIDE = 'https://tabularia.org/docs'
const href = computed(() => `${String(config.public.docsUrl || GUIDE).replace(/\/+$/, '')}/${props.path.replace(/^\/+/, '')}`)

const open = ref(false)
const root = ref<HTMLElement | null>(null)
const button = ref<HTMLButtonElement | null>(null)
const box = ref<HTMLElement | null>(null)
const boxId = useId()
const shift = ref(0) // px the box is moved left of the mark so that nothing cuts it
const widest = ref(320)

/** The left and right edges the box must stay within: the nearest ancestor that hides what
 *  overflows it, or the page. */
function bounds(): { left: number; right: number } {
  for (let el = root.value?.parentElement; el; el = el.parentElement) {
    const o = getComputedStyle(el).overflowX
    if (o !== 'visible') {
      const r = el.getBoundingClientRect()
      return { left: Math.max(r.left, 0), right: Math.min(r.right, window.innerWidth) }
    }
  }
  return { left: 0, right: window.innerWidth }
}
async function place() {
  if (!root.value) return
  const within = bounds()
  widest.value = Math.max(160, Math.min(320, within.right - within.left - 16))
  shift.value = 0
  await nextTick()
  if (!box.value || !root.value) return
  const from = root.value.getBoundingClientRect().left
  const width = box.value.getBoundingClientRect().width
  // as far left as it takes for the right edge to fit, never past the left edge
  shift.value = Math.max(0, Math.min(from + width - (within.right - 8), from - (within.left + 8)))
}

function onDocPointer(e: Event) {
  if (root.value && !root.value.contains(e.target as Node)) open.value = false
}
// on the document, while it is open: a browser that does not focus a button clicked with the
// mouse would leave the box with no key to close it
function onKey(e: KeyboardEvent) {
  if (e.key !== 'Escape') return
  e.stopPropagation() // the Esc that closes the box does not also close a dialog around it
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
  <span ref="root" class="help" @focusout="onFocusOut">
    <button
      ref="button"
      type="button"
      class="help-btn"
      :aria-label="label"
      :aria-expanded="open"
      :aria-controls="boxId"
      @click="open = !open"
    ><CircleHelp :size="14" aria-hidden="true" /></button>
    <span
      v-show="open"
      :id="boxId"
      ref="box"
      class="help-box"
      role="group"
      :aria-label="label"
      :style="{ left: `${-shift}px`, maxWidth: `${widest}px` }"
    >
      <span class="help-text"><slot /></span>
      <a class="help-link" :href="href" target="_blank" rel="noopener">{{ $t('help.readGuide') }}</a>
    </span>
  </span>
</template>

<style scoped>
.help { position: relative; display: inline-flex; vertical-align: middle; text-transform: none; letter-spacing: normal; }
.help-btn {
  display: inline-flex; align-items: center; justify-content: center;
  min-width: 22px; min-height: 22px; padding: 2px; border: 0; background: transparent;
  color: var(--muted); border-radius: 50%; cursor: pointer;
}
.help-btn:hover, .help-btn[aria-expanded='true'] { color: var(--text); background: var(--panel); }
.help-btn:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }
.help-box {
  position: absolute; z-index: 20; top: calc(100% + 4px); left: 0;
  width: max-content; max-width: 320px;
  display: flex; flex-direction: column; gap: 6px; padding: 10px 12px;
  background: var(--panel); color: var(--text); border: 1px solid var(--border);
  border-radius: var(--radius); box-shadow: var(--shadow-2);
  font-size: 12.5px; line-height: 1.45; font-weight: 400; text-align: left; white-space: normal;
  animation: help-in var(--dur-2) var(--ease-out);
}
.help-link { color: var(--accent-hi); font-weight: 550; width: fit-content; }
.help-link:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; border-radius: 2px; }
@keyframes help-in { from { opacity: 0; transform: translateY(-2px); } }
@media (prefers-reduced-motion: reduce) { .help-box { animation: none; } }
</style>
