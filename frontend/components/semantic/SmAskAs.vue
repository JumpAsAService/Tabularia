<script setup lang="ts">
// «Ask as» of the semantic model designer: whoever edits a model with row rules can ask the question as a person or
// a group, to try what they would see. The default is oneself. A person or a group is found by typing a part of its
// name; the choices are buttons (Tab and Enter reach them: nothing needs a mouse or a function key). Only the
// identity the row rules see changes, never what the model reads.
import { nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { Search, UserRound, Users, X } from 'lucide-vue-next'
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
}
// the search closes back onto «Change»: the button that opened it, so the focus does not fall to the page
const changeButton = ref<HTMLButtonElement | null>(null)
function close() {
  open.value = false
  void nextTick(() => changeButton.value?.focus())
}
function pick(v: SmAskAs | null) {
  emit('update:modelValue', v)
  close()
}
onBeforeUnmount(() => { if (timer) clearTimeout(timer); controller?.abort() })
</script>

<template>
  <div class="as">
    <span class="lbl">{{ $t('semanticDesigner.askAs') }}</span>
    <template v-if="!open">
      <span class="who" :class="{ other: !!modelValue }">
        <component :is="modelValue?.kind === 'group' ? Users : UserRound" :size="13" aria-hidden="true" />
        {{ modelValue ? modelValue.label : $t('semanticDesigner.askAsMe') }}
      </span>
      <button ref="changeButton" type="button" class="mini" data-ask-as :title="$t('semanticDesigner.askAsHelp')" @click="start"><Search :size="12" /> {{ $t('semanticDesigner.askAsChange') }}</button>
      <button v-if="modelValue" type="button" class="mini" :aria-label="$t('semanticDesigner.askAsReset')" :title="$t('semanticDesigner.askAsReset')" @click="pick(null)"><X :size="12" /></button>
    </template>
    <div v-else class="find" role="group" :aria-label="$t('semanticDesigner.askAs')">
      <input v-model="text" type="text" maxlength="100" class="q" autofocus :placeholder="$t('semanticDesigner.askAsSearch')" :aria-label="$t('semanticDesigner.askAsSearch')"
             :aria-controls="`${uid}-list`" @keydown.esc.prevent="close">
      <button type="button" class="mini" @click="close">{{ $t('semanticDesigner.askAsCancel') }}</button>
      <ul :id="`${uid}-list`" class="list" aria-live="polite">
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
    </div>
  </div>
</template>

<style scoped>
.as { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; font-size: 12.5px; }
.lbl { color: var(--muted); font-weight: 500; }
.who { display: inline-flex; align-items: center; gap: 5px; font-weight: 600; }
.who.other { color: var(--warning); }
.mini { display: inline-flex; align-items: center; gap: 4px; padding: 3px 8px; font-size: 12px; }
.find { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; position: relative; }
.q { width: 220px; font-size: 12.5px; padding: 5px 8px; }
.list { list-style: none; margin: 0; padding: 4px; width: 100%; display: flex; flex-direction: column; gap: 1px; border: 1px solid var(--border-soft); border-radius: var(--radius); background: var(--bg-soft); max-height: 220px; overflow: auto; }
.opt { width: 100%; text-align: left; display: flex; align-items: center; gap: 6px; border: 0; background: transparent; box-shadow: none; padding: 5px 8px; border-radius: var(--radius-small); font-size: 12.5px; overflow-wrap: anywhere; }
.opt:hover, .opt:focus-visible { background: var(--panel-2); box-shadow: none; }
.note { padding: 5px 8px; margin: 0; font-size: 12px; }
.note.bad { color: var(--danger-text); }
</style>
