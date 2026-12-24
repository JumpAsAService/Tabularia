<script setup lang="ts">
// Linking two steps from the keyboard («c» on the selected node, FlowEditor.vue): every place its
// output may go, in a list one can write in. The one the list is on is lit on the canvas with its
// thread drawn, still: what Enter does is seen before. The same rules as the hand's
// (composables/flowLinks.ts), so nothing here can be refused afterwards.
import { computed, nextTick, onBeforeUnmount, ref } from 'vue'
import type { VueFlowStore } from '@vue-flow/core'
import { useI18n } from 'vue-i18n'
import { linkEnds, linkPlan, placeBeside, type LinkFrom, type LinkSpot } from '~/composables/flowLinks'
import { linkEdgesOf, linkNodesOf, type FlowLink, type LinkMade } from '~/composables/useFlowLink'

const props = defineProps<{ link: FlowLink; flow: VueFlowStore; name: (id: string) => string; kind: (id: string) => string }>()
const emit = defineEmits<{ (e: 'pick', made: LinkMade): void; (e: 'reveal', id: string): void; (e: 'close', from: string): void }>()
const { t } = useI18n()

interface Choice { key: string; from: LinkFrom; spot: LinkSpot; name: string; input: string; gone: string; seq: boolean }
const node = ref<string | null>(null)
const all = ref<Choice[]>([])
const words = ref('')
const on = ref(0)
const at = ref({ left: '0px', top: '0px' })
const field = ref<HTMLInputElement | null>(null)
const list = ref<HTMLElement | null>(null)

/** The most it takes (its style, below). */
const SIZE = { width: 300, height: 280 }

const plain = (s: string) => s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()
const shown = computed(() => {
  const asked = plain(words.value).split(/\s+/).filter(Boolean)
  return all.value.filter((c) => { const said = plain(`${c.name} ${c.input}`); return asked.every((w) => said.includes(w)) })
})
const groups = computed(() => [false, true].map((seq) => ({ seq, rows: shown.value.map((c, i) => ({ ...c, i })).filter((c) => c.seq === seq) })).filter((g) => g.rows.length))

/** Opens beside `id`; false when it can be linked to nothing. */
function show(id: string): boolean {
  const nodes = linkNodesOf(props.flow)
  const edges = linkEdgesOf(props.flow)
  const me = nodes.find((n) => n.id === id)
  if (!me) return false
  all.value = me.handles.filter((h) => h.type === 'source').flatMap((h) => {
    const from: LinkFrom = { node: id, handle: h.id, type: 'source' }
    const plan = linkPlan(nodes, edges, from)
    const away = (s: LinkSpot) => Math.hypot(s.x - h.x, s.y - h.y) + (s.replaces ? 10_000 : 0) // the free ones first, then the nearest
    return [...plan.spots].sort((a, b) => away(a) - away(b)).map((spot) => {
      const gone = spot.replaces ? edges.find((e) => e.id === spot.replaces) : null
      const two = !plan.seq && (nodes.find((n) => n.id === spot.node)?.handles.filter((x) => x.type === 'target' && x.id !== 'seq-in').length ?? 0) > 1
      return {
        key: `${h.id}:${spot.node}:${spot.handle}`, from, spot, seq: plan.seq, name: props.name(spot.node),
        input: two ? t(`flowLink.input.${props.kind(spot.node)}.${spot.handle === 'right' ? 'right' : 'left'}`) : '',
        gone: gone ? t('flowLink.replaces', { name: props.name(gone.source) }) : '',
      }
    })
  })
  if (!all.value.length) return false
  words.value = ''
  on.value = 0
  node.value = id
  look() // the view may move to show the first choice: the list opens where the node is then
  const { x, y, zoom } = props.flow.viewport.value
  const place = placeBeside({ x: me.x * zoom + x, y: me.y * zoom + y, width: me.width * zoom, height: me.height * zoom }, props.flow.dimensions.value, SIZE)
  at.value = { left: `${place.x}px`, top: `${place.y}px` }
  nextTick(() => field.value?.focus({ preventScroll: true }))
  return true
}
/** The canvas shows the choice the list is on. */
function look() {
  const c = shown.value[on.value]
  if (!c) return props.link.done()
  props.link.peek(c.from, c.spot)
  emit('reveal', c.spot.node)
  nextTick(() => list.value?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: 'nearest' }))
}
function go(i: number) {
  if (!shown.value.length) return
  on.value = (i + shown.value.length) % shown.value.length
  look()
}
function close() {
  const from = node.value
  if (!from) return
  node.value = null
  props.link.done()
  emit('close', from)
}
function pick(c: Choice | undefined) {
  if (!c) return
  close()
  emit('pick', linkEnds(c.from, c.spot))
}
function onKey(e: KeyboardEvent) {
  e.stopPropagation() // the editor's own keys do not act under the list
  if (e.key === 'ArrowDown') go(on.value + 1)
  else if (e.key === 'ArrowUp') go(on.value - 1)
  else if (e.key === 'Enter') pick(shown.value[on.value])
  else if (e.key === 'Escape' || e.key === 'Tab') close()
  else return
  e.preventDefault()
}
const outside = (e: PointerEvent) => { if (node.value && !(e.target as HTMLElement).closest('.link-picker')) close() }
document.addEventListener('pointerdown', outside, true)
onBeforeUnmount(() => document.removeEventListener('pointerdown', outside, true))
defineExpose({ show })
</script>

<template>
  <div v-if="node" class="link-picker" role="dialog" :aria-label="t('flowLink.pick', { name: name(node) })" :style="at" data-testid="link-picker" @keydown="onKey">
    <p class="lp-title">{{ t('flowLink.pick', { name: name(node) }) }}</p>
    <input
      ref="field" v-model="words" type="text" role="combobox" autocomplete="off" spellcheck="false"
      aria-expanded="true" aria-controls="link-picker-list" aria-autocomplete="list" :aria-activedescendant="shown[on] ? `lp-${on}` : undefined"
      :aria-label="t('flowLink.search')" :placeholder="t('flowLink.search')" @input="on = 0; look()"
    >
    <div id="link-picker-list" ref="list" class="lp-list" role="listbox" :aria-label="t('flowLink.pick', { name: name(node) })">
      <div v-for="g in groups" :key="String(g.seq)" role="group" :aria-label="t(g.seq ? 'flowLink.sequence' : 'flowLink.data')">
        <p v-if="groups.length > 1 || g.seq" class="lp-group" aria-hidden="true">{{ t(g.seq ? 'flowLink.sequence' : 'flowLink.data') }}</p>
        <div
          v-for="c in g.rows" :id="`lp-${c.i}`" :key="c.key" class="lp-row" :class="{ on: c.i === on }" role="option" :aria-selected="c.i === on"
          @pointermove="c.i !== on && go(c.i)" @click="pick(c)"
        >
          <span class="lp-name">{{ c.name }}<em v-if="c.input">{{ c.input }}</em></span>
          <span v-if="c.gone" class="lp-gone">{{ c.gone }}</span>
        </div>
      </div>
      <p v-if="!shown.length" class="lp-none">{{ t('flowLink.noMatch') }}</p>
    </div>
  </div>
</template>

<style scoped>
/* From the keyboard: there at once, no motion. */
.link-picker {
  position: absolute; z-index: 30; width: 300px; max-height: 280px; display: flex; flex-direction: column; gap: 6px; padding: 10px;
  border: 1px solid var(--border); border-radius: var(--radius); background: var(--panel); box-shadow: var(--shadow-2);
}
.lp-title { margin: 0; font-size: 12.5px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.link-picker input { width: 100%; }
.lp-list { min-height: 0; max-height: 200px; overflow: auto; margin: 0 -4px -4px; }
.lp-group { margin: 6px 8px 2px; font-size: 11px; color: var(--muted); }
.lp-row { display: flex; flex-direction: column; gap: 1px; padding: 6px 8px; border-radius: var(--radius-small); font-size: 13px; line-height: 1.35; cursor: pointer; }
.lp-row.on { background: var(--row-hover); box-shadow: inset 2px 0 0 var(--accent); }
.lp-name { display: flex; align-items: baseline; gap: 6px; }
.lp-name em { font-style: normal; font-size: 11.5px; color: var(--muted); }
.lp-gone { font-size: 11.5px; color: var(--warning); }
.lp-none { margin: 6px 8px; font-size: 12.5px; color: var(--muted); }
</style>
