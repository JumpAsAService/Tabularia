<script setup lang="ts">
// «Ask as» of the semantic model designer: whoever edits a model with row rules can ask the question as a person or
// a group, to try what they would see. The default is oneself. A person or a group is found by typing a part of its
// name; the choices are buttons (Tab and Enter reach them: nothing needs a mouse or a function key). Only the
// identity the row rules see changes, never what the model reads.
import { nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { Search, UserRound, Users, X } from 'lucide-vue-next'
import { byHand } from '~/composables/lastPress'
import type { SmAskAs } from '~/composables/semanticDesign'
import type { SemanticAskAsFound } from '~/composables/useSemanticModels'

const props = defineProps<{
  modelValue: SmAskAs | null
  find: (q: string, signal: AbortSignal) => Promise<SemanticAskAsFound>
}>()
const emit = defineEmits<{ (e: 'update:modelValue', v: SmAskAs | null): void }>()

const open = ref(false)
const text = ref('')
const found = ref<SemanticAskAsFound>({ people: [], groups: [] })
const failed = ref(false)
const searching = ref(false)
const uid = `smas-${Math.random().toString(36).slice(2, 8)}`
let timer: ReturnType<typeof setTimeout> | null = null
let controller: AbortController | null = null

async function search() {
  controller?.abort()
  const mine = (controller = new AbortController())
  searching.value = true
  failed.value = false
  try {
    const r = await props.find(text.value.trim(), mine.signal)
    if (controller === mine) found.value = r
  } catch (e: any) {
    if (controller === mine && !mine.signal.aborted) { failed.value = true; found.value = { people: [], groups: [] } }
  } finally {
    if (controller === mine) searching.value = false
  }
}
watch(text, () => {
  if (timer) clearTimeout(timer)
  timer = setTimeout(() => void search(), 250)
})
function start() {
  open.value = true
  text.value = ''
  found.value = { people: [], groups: [] }
  void search()
  // `autofocus` works once a page: asked for here, or the second time the focus falls to the page
  void nextTick(() => field.value?.focus({ preventScroll: true }))
}
const field = ref<HTMLInputElement | null>(null)
// the search closes back onto «Change»: the button that opened it, so the focus does not fall to the page
const changeButton = ref<HTMLButtonElement | null>(null)
function close(back = true) {
  open.value = false
  if (back) void nextTick(() => changeButton.value?.focus())
}
// a press or a Tab outside closes it too: the focus is where that went
const box = ref<HTMLElement | null>(null)
const outside = (to: EventTarget | null) => to instanceof Node && !box.value?.contains(to)
const onPress = (e: PointerEvent) => { if (outside(e.target)) close(false) }
watch(open, (on) => { if (on) document.addEventListener('pointerdown', onPress, true); else document.removeEventListener('pointerdown', onPress, true) })
function pick(v: SmAskAs | null) {
  emit('update:modelValue', v)
  close()
}
onBeforeUnmount(() => { document.removeEventListener('pointerdown', onPress, true); if (timer) clearTimeout(timer); controller?.abort() })
</script>

<template>
  <div class="as">
    <span class="lbl">{{ $t('semanticDesigner.askAs') }}</span>
    <div ref="box" class="find" :role="open ? 'group' : undefined" :aria-label="open ? $t('semanticDesigner.askAs') : undefined" @keydown.esc.prevent="open && close()" @focusout="open && outside($event.relatedTarget) && close(false)">
      <template v-if="open">
        <input ref="field" v-model="text" type="text" maxlength="100" class="q" :placeholder="$t('semanticDesigner.askAsSearch')" :aria-label="$t('semanticDesigner.askAsSearch')"
             :aria-controls="`${uid}-list`">
        <button type="button" class="mini" @click="close()">{{ $t('semanticDesigner.askAsCancel') }}</button>
      </template>
      <template v-else>
        <span class="who" :class="{ other: !!modelValue }">
          <component :is="modelValue?.kind === 'group' ? Users : UserRound" :size="13" aria-hidden="true" />
          {{ modelValue ? modelValue.label : $t('semanticDesigner.askAsMe') }}
        </span>
        <button ref="changeButton" type="button" class="mini" data-ask-as :title="$t('semanticDesigner.askAsHelp')" @click="start"><Search :size="12" /> {{ $t('semanticDesigner.askAsChange') }}</button>
        <button v-if="modelValue" type="button" class="mini" :aria-label="$t('semanticDesigner.askAsReset')" :title="$t('semanticDesigner.askAsReset')" @click="pick(null)"><X :size="12" /></button>
      </template>
      <!-- over the answer, which stays where it is -->
      <Transition name="pop" :css="byHand()">
        <ul v-if="open" :id="`${uid}-list`" class="list panel" aria-live="polite">
          <li><button type="button" class="opt" @click="pick(null)"><UserRound :size="13" aria-hidden="true" /> {{ $t('semanticDesigner.askAsMe') }}</button></li>
          <li v-for="g in found.groups" :key="`g${g.id}`">
            <button type="button" class="opt" @click="pick({ kind: 'group', id: g.id, label: g.name })"><Users :size="13" aria-hidden="true" /> {{ g.name }} <span class="muted">{{ $t('semanticDesigner.askAsGroup') }}</span></button>
          </li>
          <li v-for="p in found.people" :key="`u${p.id}`">
            <button type="button" class="opt" @click="pick({ kind: 'user', id: p.id, label: p.email })"><UserRound :size="13" aria-hidden="true" /> {{ p.email }} <span v-if="p.full_name" class="muted">{{ p.full_name }}</span></button>
          </li>
          <li v-if="failed" class="note bad" role="alert">{{ $t('semanticDesigner.askAsFailed') }}</li>
          <li v-else-if="!searching && text.trim().length < 2 && !found.people.length" class="note muted">{{ $t('semanticDesigner.askAsTypeMore') }}</li>
          <li v-else-if="!searching && !found.people.length && !found.groups.length" class="note muted">{{ $t('semanticDesigner.askAsNone') }}</li>
        </ul>
      </Transition>
    </div>
  </div>
</template>

<style scoped>
.as { min-height: 32px; display: flex; align-items: center; gap: 8px; flex-wrap: wrap; font-size: 12.5px; }
.lbl { color: var(--muted); font-weight: 500; }
.who { display: inline-flex; align-items: center; gap: 5px; font-weight: 600; }
.who.other { color: var(--warning); }
.mini { display: inline-flex; align-items: center; gap: 4px; padding: 3px 8px; font-size: 12px; }
.find { min-height: 32px; display: flex; align-items: center; gap: 8px; flex-wrap: wrap; position: relative; }
.q { width: 220px; font-size: 12.5px; padding: 5px 8px; }
.list { list-style: none; margin: 0; padding: 4px; position: absolute; top: calc(100% + 4px); left: 0; z-index: 20; width: max(100%, 340px); display: flex; flex-direction: column; gap: 1px; border: 1px solid var(--border); border-radius: var(--radius); box-shadow: var(--shadow-2); max-height: 220px; overflow: auto; }
.list.pop-enter-active { transform-origin: top left; }
.opt { width: 100%; text-align: left; display: flex; align-items: center; justify-content: flex-start; gap: 6px; border: 0; background: transparent; box-shadow: none; padding: 5px 8px; border-radius: var(--radius-small); font-size: 12.5px; overflow-wrap: anywhere; }
.opt:hover, .opt:focus-visible { background: var(--panel-2); box-shadow: none; }
.note { padding: 5px 8px; margin: 0; font-size: 12px; }
.note.bad { color: var(--danger-text); }
</style>
