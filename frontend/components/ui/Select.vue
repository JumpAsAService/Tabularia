<script setup lang="ts">
// Themed custom Select: the popup of native <select>s is drawn by the OS and cannot be
// styled — this component replaces it everywhere. The panel is teleported to the body
// (position: fixed) so it is never cut by the containers' overflow (node panel, toolbar,
// table cells).
import { ref, computed, nextTick, onBeforeUnmount, onMounted } from 'vue'
import { ChevronDown, Check, Search } from 'lucide-vue-next'
import { useI18n } from 'vue-i18n'
import FlagIcon from '~/components/ui/FlagIcon.vue'
import ConnIcon from '~/components/ui/ConnIcon.vue'
import { byHand } from '~/composables/lastPress'

const { t } = useI18n()

export interface SelectOption {
  value: any
  label?: string
  group?: string
  // where the option lives (a folder path): a second, quieter line under the name,
  // matched by the search too. For objects whose names repeat across folders.
  hint?: string
  // a language's flag (its locale code), drawn before the name: where a language is chosen
  flag?: string
  // a kind of connection (its db_type), drawn as its pictogram before the name: where a
  // connection or its kind is chosen
  connType?: string
}

// one root (the trigger, with the panel teleported from inside it): class, style and the
// other attributes go explicitly on the trigger
defineOptions({ inheritAttrs: false })

const props = defineProps<{
  modelValue: any
  options: Array<SelectOption | string | number>
  placeholder?: string
  disabled?: boolean
  // search box: automatic default when the options are many
  searchable?: boolean
  // opens as soon as it appears (put in place of the command that asked for it)
  autoOpen?: boolean
}>()
const emit = defineEmits<{
  (e: 'update:modelValue', value: any): void
  (e: 'close'): void
}>()

const norm = computed<SelectOption[]>(() =>
  props.options.map((o) => (typeof o === 'object' && o !== null ? (o as SelectOption) : { value: o })),
)
const labelOf = (o: SelectOption) => o.label ?? String(o.value)
const selected = computed(() => norm.value.find((o) => o.value === props.modelValue))

// ── search: on when asked or when the list is long ────────────────
// `||` and not `??`: a boolean prop NOT passed Vue turns into `false`, not into
// `undefined`, so with `??` the automatic rule never fired — the viewer's pivot with 50
// columns had no search box. The explicit prop forces it on; the long list turns it on
// by itself.
const SEARCH_THRESHOLD = 8
const query = ref('')
const searchable = computed(() => props.searchable || norm.value.length > SEARCH_THRESHOLD)
const filtered = computed<SelectOption[]>(() => {
  const q = query.value.trim().toLowerCase()
  if (!q) return norm.value
  return norm.value.filter((o) => labelOf(o).toLowerCase().includes(q) || !!o.hint?.toLowerCase().includes(q))
})

// (filtered) options grouped keeping the order (group undefined = outside any group)
const groups = computed(() => {
  const out: { group: string | null; items: SelectOption[] }[] = []
  for (const o of filtered.value) {
    const g = o.group ?? null
    const last = out[out.length - 1]
    if (last && last.group === g) last.items.push(o)
    else out.push({ group: g, items: [o] })
  }
  return out
})

const open = ref(false)
const hi = ref(-1) // highlighted index (keyboard navigation), on the filtered flat list
const triggerEl = ref<HTMLElement | null>(null)
const panelEl = ref<HTMLElement | null>(null)
const searchEl = ref<HTMLInputElement | null>(null)
const panelStyle = ref<Record<string, string>>({})
// it grows from the field it belongs to when a press opens it; a key opens it and closes it at once
const up = ref(false)
const moves = ref(false)

const PANEL_MAX_H = 280

// ids to link trigger, list and highlighted option (ARIA's combobox/listbox pattern):
// they exist only with the panel open, that is in the browser — no SSR
const uid = Math.random().toString(36).slice(2, 9)
const listId = `sel-list-${uid}`
const optId = (i: number) => `sel-${uid}-${i}`

function positionPanel() {
  const r = triggerEl.value?.getBoundingClientRect()
  if (!r) return
  const below = window.innerHeight - r.bottom
  // with paths under the names, a little more room before they are cut, but never
  // past the window's right edge: the panel opens from the trigger's left side
  const widest = norm.value.some((o) => o.hint) ? 440 : 320
  const room = window.innerWidth - r.left - 8
  const style: Record<string, string> = {
    left: `${r.left}px`,
    minWidth: `${r.width}px`,
    maxWidth: `${Math.max(r.width, Math.min(widest, room))}px`,
  }
  up.value = below < PANEL_MAX_H + 8 && r.top > below
  if (up.value) {
    style.bottom = `${window.innerHeight - r.top + 4}px` // it opens upwards
  } else {
    style.top = `${r.bottom + 4}px`
  }
  panelStyle.value = style
}

function onDocMousedown(ev: MouseEvent) {
  const t = ev.target as Node
  if (triggerEl.value?.contains(t) || panelEl.value?.contains(t)) return
  close()
}
// scrolling INSIDE the panel must not close it: only scrolling the page underneath (the
// panel is position:fixed and would not follow) closes it.
function onScroll(ev: Event) {
  const t = ev.target as Node
  if (panelEl.value && t && panelEl.value.contains(t)) return
  close()
}
const closeOnMove = () => close()

async function openPanel() {
  if (props.disabled) return
  moves.value = byHand()
  positionPanel()
  open.value = true
  query.value = ''
  hi.value = norm.value.findIndex((o) => o.value === props.modelValue)
  await nextTick()
  if (!open.value) return
  if (searchable.value) searchEl.value?.focus()
  // scroll to the selected option
  panelEl.value?.querySelector('.sel-opt.active')?.scrollIntoView({ block: 'nearest' })
  document.addEventListener('mousedown', onDocMousedown)
  window.addEventListener('scroll', onScroll, true)
  window.addEventListener('resize', closeOnMove)
}

function close() {
  if (!open.value) return
  moves.value = byHand()
  open.value = false
  document.removeEventListener('mousedown', onDocMousedown)
  window.removeEventListener('scroll', onScroll, true)
  window.removeEventListener('resize', closeOnMove)
  emit('close')
}
onBeforeUnmount(close)
onMounted(() => { if (props.autoOpen) openPanel() })

function toggle() {
  open.value ? close() : openPanel()
}

function pick(o: SelectOption) {
  emit('update:modelValue', o.value)
  close()
}

function onKeydown(ev: KeyboardEvent) {
  if (!open.value) {
    if (['Enter', ' ', 'ArrowDown'].includes(ev.key)) {
      ev.preventDefault()
      openPanel()
    }
    return
  }
  const flat = filtered.value
  if (ev.key === 'Tab') {
    // the panel is teleported to the body: without this, Tab from the search would leave the
    // dialog. It closes and starts again from the trigger (Tab goes on from there).
    close()
    triggerEl.value?.focus()
    return
  }
  if (ev.key === 'Escape') { ev.preventDefault(); close(); triggerEl.value?.focus() }
  else if (ev.key === 'ArrowDown') {
    ev.preventDefault()
    hi.value = Math.min(hi.value + 1, flat.length - 1)
    scrollHiIntoView()
  } else if (ev.key === 'ArrowUp') {
    ev.preventDefault()
    hi.value = Math.max(hi.value - 1, 0)
    scrollHiIntoView()
  } else if (ev.key === 'Enter') {
    ev.preventDefault()
    if (flat[hi.value]) {
      pick(flat[hi.value])
      // the search box that had the focus is gone with the panel: without this the focus falls to
      // the page and the next Tab starts again from the top (Escape and Tab already return it)
      triggerEl.value?.focus()
    }
  }
}

// the search text changed: brings the highlight back to the top of the results
function onQueryInput() {
  hi.value = filtered.value.length ? 0 : -1
}

async function scrollHiIntoView() {
  await nextTick()
  panelEl.value?.querySelector('.sel-opt.hi')?.scrollIntoView({ block: 'nearest' })
}

const flatIndex = (o: SelectOption) => filtered.value.indexOf(o)
</script>

<template>
  <button
    ref="triggerEl"
    type="button"
    class="sel-trigger"
    :class="{ open, disabled }"
    :title="selected?.hint ? `${labelOf(selected)} — ${selected.hint}` : undefined"
    v-bind="$attrs"
    role="combobox"
    aria-haspopup="listbox"
    :aria-expanded="open"
    :aria-controls="open ? listId : undefined"
    :aria-activedescendant="open && !searchable && hi >= 0 ? optId(hi) : undefined"
    :disabled="disabled"
    @click="toggle"
    @keydown="onKeydown"
  >
    <span class="sel-label" :class="{ ph: !selected }">
      <template v-if="selected">
        <FlagIcon v-if="selected.flag" :code="selected.flag" />
        <ConnIcon v-if="selected.connType" :type="selected.connType" />
        <span class="sel-name">{{ labelOf(selected) }}</span>
        <span v-if="selected.hint" class="sel-hint">{{ selected.hint }}</span>
      </template>
      <template v-else>{{ placeholder ?? '—' }}</template>
    </span>
    <ChevronDown :size="13" class="chev" :class="{ flip: open }" />

    <!-- inside the button, so the component has ONE root: Vue then gives the trigger the
         parent's scope, and a width a page sets on its <Select class="…"> applies. The
         panel still lives in <body>: its events never pass through the button -->
    <Teleport to="body">
      <Transition name="sel" :css="moves">
      <div v-if="open" ref="panelEl" class="sel-panel" :class="{ up }" :style="panelStyle" @mousedown.stop>
        <div v-if="searchable" class="sel-search">
          <Search :size="13" class="sel-search-icon" />
          <input
            ref="searchEl"
            v-model="query"
            type="text"
            class="sel-search-input"
            role="combobox"
            aria-autocomplete="list"
            aria-expanded="true"
            :aria-controls="listId"
            :aria-activedescendant="hi >= 0 ? optId(hi) : undefined"
            :aria-label="t('select.search')"
            :placeholder="t('select.search')"
            @input="onQueryInput"
            @keydown="onKeydown"
          />
        </div>
        <div :id="listId" class="sel-list" role="listbox">
          <div v-for="(g, gi) in groups" :key="gi" :role="g.group ? 'group' : 'presentation'" :aria-label="g.group ?? undefined">
            <div v-if="g.group" class="sel-group" aria-hidden="true">{{ g.group }}</div>
            <div
              v-for="o in g.items"
              :id="optId(flatIndex(o))"
              :key="String(o.value)"
              class="sel-opt"
              role="option"
              :aria-selected="o.value === modelValue"
              :class="{ active: o.value === modelValue, hi: flatIndex(o) === hi }"
              @click="pick(o)"
              @mousemove="hi = flatIndex(o)"
            >
              <Check v-if="o.value === modelValue" :size="13" class="check" />
              <span v-else class="check-spacer" />
              <FlagIcon v-if="o.flag" :code="o.flag" />
              <ConnIcon v-if="o.connType" :type="o.connType" />
              <span v-if="o.hint" class="sel-opt-text">
                <span class="sel-opt-label">{{ labelOf(o) }}</span>
                <span class="sel-opt-hint" :title="o.hint">{{ o.hint }}</span>
              </span>
              <span v-else class="sel-opt-label">{{ labelOf(o) }}</span>
            </div>
          </div>
          <p v-if="!norm.length" class="sel-empty">{{ $t('select.noOptions') }}</p>
          <p v-else-if="!filtered.length" class="sel-empty">{{ $t('select.noResults') }}</p>
        </div>
      </div>
      </Transition>
    </Teleport>
  </button>
</template>

<style scoped>
.sel-trigger {
  display: inline-flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  background: var(--bg-soft);
  /* the same border as the native fields: it is a control, not a decorative box */
  border: 1px solid var(--control-border);
  border-radius: var(--radius-control);
  padding: 6px 10px;
  font: inherit;
  color: var(--text);
  cursor: pointer;
  text-align: left;
  transition: border-color var(--dur-2), box-shadow var(--dur-2);
}
/* the default width with no specificity: a width the parent gives (`.vwsel { width: 200px }`)
   always wins, whatever order the stylesheets load in */
:where(.sel-trigger) { width: 100%; }
.sel-trigger:hover { border-color: var(--accent); box-shadow: none; transform: none; }
.sel-trigger.open { border-color: var(--accent); box-shadow: 0 0 0 3px color-mix(in srgb, var(--accent) 18%, transparent); }
.sel-trigger.disabled { opacity: 0.45; cursor: not-allowed; }
.sel-label { display: flex; align-items: baseline; gap: 8px; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
/* the name keeps its width; the path gives way first, and the name is cut only
   when it alone is wider than the field */
.sel-name { flex: 0 0 auto; max-width: 100%; overflow: hidden; text-overflow: ellipsis; }
.sel-hint { flex: 1 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; font-size: 12px; color: var(--muted); }
.sel-label.ph { color: var(--muted); }
.chev { color: var(--muted); flex-shrink: 0; transition: transform var(--dur-2); }
.chev.flip { transform: rotate(180deg); }
</style>

<style>
/* panel teleported to the body: NOT scoped. z-index between the dialogs (2000) and the
   toasts (3000): a Select inside a dialog (e.g. ConnectionDialog) teleports the panel to
   the body, so it must sit ABOVE the dialog's backdrop (not behind), but under the
   notifications. */
.sel-panel {
  position: fixed;
  z-index: 2500;
  max-height: 280px;
  display: flex;
  flex-direction: column;
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  box-shadow: var(--shadow-2);
  padding: 4px;
}
/* the list unrolls out of the field and its options are read from the first frame; it goes with a
   fade, quicker, and lets the pointer through at once */
.sel-panel { transform-origin: 50% 0; }
.sel-panel.up { transform-origin: 50% 100%; }
.sel-enter-active { transition: opacity var(--dur-1) ease-out, transform var(--dur-2) var(--ease-out); }
.sel-leave-active { transition: opacity var(--dur-1) ease-out; pointer-events: none; }
.sel-enter-from { opacity: 0; transform: translateY(-6px) scaleY(0.92); }
.sel-enter-from.up { transform: translateY(6px) scaleY(0.92); }
.sel-leave-to { opacity: 0; }
@media (prefers-reduced-motion: reduce) { .sel-enter-from, .sel-enter-from.up { transform: none; } }
/* the search box stays still; only the list scrolls */
.sel-search {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 4px 6px 6px;
  border-bottom: 1px solid var(--border);
  margin-bottom: 4px;
  flex-shrink: 0;
}
.sel-search-icon { color: var(--muted); flex-shrink: 0; }
.sel-search-input {
  flex: 1;
  min-width: 0;
  background: transparent;
  border: none;
  outline: none;
  font: inherit;
  font-size: 13px;
  color: var(--text);
}
.sel-search-input::placeholder { color: var(--muted); }
.sel-list {
  overflow-y: auto;
  min-height: 0;
}
.sel-group {
  font-size: 10px;
  text-transform: uppercase;
  letter-spacing: 0.1em;
  color: var(--muted);
  padding: 6px 8px 3px;
}
.sel-opt {
  display: flex;
  align-items: center;
  gap: 7px;
  padding: 5px 8px;
  border-radius: var(--radius-small);
  font-size: 13px;
  color: var(--text);
  cursor: pointer;
  white-space: nowrap;
}
.sel-opt.hi { background: var(--panel-2); }
.sel-opt.active { color: var(--accent-hi); }
.sel-opt .check { color: var(--accent); flex-shrink: 0; }
.sel-opt .check-spacer { width: 13px; flex-shrink: 0; }
.sel-opt-label { overflow: hidden; text-overflow: ellipsis; }
.sel-opt-text { display: flex; flex-direction: column; min-width: 0; gap: 1px; }
.sel-opt-hint { overflow: hidden; text-overflow: ellipsis; font-size: 11.5px; line-height: 1.3; color: var(--muted); }
.sel-empty { margin: 6px 8px; font-size: 12px; color: var(--muted); }
</style>
