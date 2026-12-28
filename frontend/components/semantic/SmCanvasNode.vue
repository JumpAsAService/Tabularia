<script setup lang="ts">
// A table of the semantic model on its canvas (docs/specs/semantic-models.md, «The designer»): a card
// with its alias, its datasource and its columns. Each column has a handle on each side (a join is
// drawn by dragging from the column of the table it starts at to the key column of the dimension)
// and, on hover or focus, three buttons: make it an attribute, make a measure of it, join it to… A table
// that is not joined yet (loose) has the last one only, a dashed border and a line that says how to join it.
// The card is widened from its left and right edges.
// What it shows comes from the canvas (SmCanvas.vue provides it): the node itself holds only an alias.
import { computed, inject, onBeforeUnmount } from 'vue'
import { useI18n } from 'vue-i18n'
import { Handle, Position } from '@vue-flow/core'
import { NodeResizer } from '@vue-flow/node-resizer'
import { CalendarDays, Check, CircleAlert, Columns3, Hash, Link2, LoaderCircle, Plus, Sigma, Table2, TriangleAlert, Type, X } from 'lucide-vue-next'
import SmNodeStory from '~/components/semantic/SmNodeStory.vue'
import { fieldKind } from '~/composables/reportDesignModel'
import { SM_CANVAS_VIEW, type SmCanvasView } from '~/composables/semanticCanvasView'
import { handleId } from '~/composables/semanticCanvas'
import { MAX_CARD_W, MIN_CARD_W } from '~/composables/semanticDesign'

const props = defineProps<{ id: string }>()
const { t } = useI18n()
const canvas = inject(SM_CANVAS_VIEW) as SmCanvasView
const v = computed(() => canvas.node(props.id))
// one by one: a choice, or a check, draws again only the cards it says something new of
const selected = computed(() => canvas.selected(props.id))
const turns = computed(() => canvas.turns(props.id))
const problems = computed(() => canvas.problems(props.id))
const warning = computed(() => canvas.warning(props.id))
const editable = computed(() => canvas.editable())
const kindIcon = (dtype: string) => {
  // a column of a datasource the person does not read has no known type
  if (!dtype) return Columns3
  const k = fieldKind(dtype)
  return k === 'date' ? CalendarDays : k === 'number' ? Hash : Type
}
// only the left and right edges move: the height is the columns'
const horizontalOnly = (_e: unknown, p: { direction: number[] }) => p.direction[1] === 0
// the browser says it once a frame, before it is drawn: the joins go with their rows
const onScroll = (e: Event) => canvas.scrolled(props.id, (e.currentTarget as HTMLElement).scrollTop)
onBeforeUnmount(() => canvas.scrolled(props.id, 0))
const usedText = (names: string[]) => t('semanticDesigner.colUsed', { name: names.join(', ') })
</script>

<template>
  <div
    v-if="v"
    class="smn"
    :class="{ selected, facts: v.isFacts, bad: problems > 0, loose: v.loose }"
    :aria-label="t('semanticDesigner.nodeLabel', { alias: v.alias, datasource: v.datasourceName || '…' })"
  >
    <NodeResizer
      :node-id="id" :is-visible="editable" :min-width="MIN_CARD_W" :max-width="MAX_CARD_W" :should-resize="horizontalOnly"
      line-class-name="smr-line" handle-class-name="smr-handle" @resize-end="(e: any) => canvas.resized(v!.alias, e.params.width)"
    />
    <!-- the card's own handles: where an arc ends when its column is not on the card -->
    <Handle :id="handleId('l')" type="source" :position="Position.Left" class="own" :connectable="false" />
    <Handle :id="handleId('r')" type="source" :position="Position.Right" class="own" :connectable="false" />
    <SmNodeStory :id="id" />

    <div class="smn-head">
      <Table2 :size="14" class="ic" aria-hidden="true" />
      <span class="alias">{{ v.alias }}</span>
      <span class="grow" />
      <span v-if="v.isFacts" class="tag">{{ t('semanticDesigner.facts') }}</span>
      <span
        v-if="problems > 0" class="pb" role="img" :title="t('semanticDesigner.nodeProblems', { n: problems }, problems)"
        :aria-label="t('semanticDesigner.nodeProblems', { n: problems }, problems)"
      ><CircleAlert :size="13" /></span>
      <span v-if="warning" class="wb" role="img" :title="warning" :aria-label="warning"><TriangleAlert :size="13" /></span>
      <button
        v-if="v.loose && editable" type="button" class="rm nodrag nokey" :title="t('semanticDesigner.looseRemove')"
        :aria-label="`${t('semanticDesigner.looseRemove')}: ${v.alias}`" @click.stop="canvas.removeLoose(v.alias)"
      ><X :size="13" /></button>
    </div>
    <div class="smn-ds" :title="v.datasourceName">{{ v.datasourceName || t('semanticDesigner.datasourceGone') }}</div>

    <p v-if="v.loose && editable" class="smn-loose">{{ t('semanticDesigner.looseNote') }}</p>

    <div class="smn-body nowheel" @scroll.passive="onScroll">
      <p v-if="v.loading" class="note"><LoaderCircle :size="12" class="spin" aria-hidden="true" /> {{ t('semanticDesigner.loadingColumns') }}</p>
      <p v-else-if="!v.columns.length" class="note">{{ v.gone ? t('semanticDesigner.datasourceGone') : t('semanticDesigner.noColumnsYet') }}</p>
      <div v-for="c in v.columns" :key="c.name" :data-column="c.name" class="col" :class="{ used: c.used.length > 0, ed: editable, read: turns?.has(c.name) }" :style="turns?.has(c.name) ? { '--turn': turns.get(c.name) } : undefined">
        <Handle :id="handleId('l', c.name)" type="source" :position="Position.Left" :connectable="editable" />
        <component :is="kindIcon(c.dtype)" :size="12" class="kic" aria-hidden="true" />
        <span class="nm" :title="c.dtype ? `${c.name} · ${c.dtype}` : c.name">{{ c.name }}</span>
        <span class="ty">{{ c.dtype }}</span>
        <span v-if="c.used.length" class="mark" role="img" :title="usedText(c.used)" :aria-label="usedText(c.used)"><Check :size="12" /></span>
        <!-- nokey: Enter or Space on a button is the button's, not Vue Flow's (which would select the card) -->
        <span v-if="editable" class="acts nodrag nokey">
          <button v-if="!v.loose" type="button" :title="t('semanticDesigner.colAttribute')" :aria-label="`${t('semanticDesigner.colAttribute')}: ${c.name}`" @click.stop="canvas.addAttribute(v.alias, c.name)"><Plus :size="12" /></button>
          <button v-if="!v.loose" type="button" :title="t('semanticDesigner.colMeasure')" :aria-label="`${t('semanticDesigner.colMeasure')}: ${c.name}`" aria-haspopup="menu" @click.stop="canvas.measureMenu(v.alias, c.name, $event.currentTarget as HTMLElement)"><Sigma :size="12" /></button>
          <button type="button" :title="t('semanticDesigner.colJoin')" :aria-label="`${t('semanticDesigner.colJoin')}: ${c.name}`" aria-haspopup="menu" @click.stop="canvas.joinMenu(v.alias, c.name, $event.currentTarget as HTMLElement)"><Link2 :size="12" /></button>
        </span>
        <Handle :id="handleId('r', c.name)" type="source" :position="Position.Right" :connectable="editable" />
      </div>
    </div>
  </div>
</template>

<style scoped>
.smn {
  position: relative; width: 100%; box-sizing: border-box; display: flex; flex-direction: column;
  background: var(--panel); color: var(--text); font-size: 12px; border: 1px solid var(--edge); border-radius: var(--radius-control);
  box-shadow: var(--shadow-1); transition: box-shadow var(--dur-2), border-color var(--dur-2);
}
@media (hover: hover) and (pointer: fine) { .smn:hover { box-shadow: var(--shadow-2); } }
.smn.selected { border-color: var(--accent); box-shadow: 0 0 0 1px var(--accent), var(--shadow-2); }
.smn.bad { border-color: var(--danger); }
/* not in the model yet: drawn apart, with a dashed edge */
.smn.loose { border-style: dashed; background: color-mix(in srgb, var(--panel) 70%, var(--bg)); }
.smn-loose { margin: 0; padding: 4px 10px; font-size: 11px; line-height: 1.35; color: var(--muted); border-bottom: 1px solid var(--border-soft); }
.rm { flex: none; border: 0; background: transparent; box-shadow: none; padding: 2px; color: var(--muted); display: inline-grid; place-items: center; border-radius: var(--radius-small); }
.rm:hover { color: var(--text); background: var(--panel-2); box-shadow: none; }
.rm:focus-visible { outline: 2px solid var(--accent); outline-offset: -1px; }
.smn-head { display: flex; align-items: center; gap: 6px; padding: 7px 10px 2px; cursor: grab; min-width: 0; }
.smn-head:active { cursor: grabbing; }
.ic { color: var(--muted); flex: none; }
.alias { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 13px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; min-width: 0; }
.grow { flex: 1; }
.tag { font-size: 9.5px; text-transform: uppercase; letter-spacing: 0.05em; padding: 0 6px; line-height: 15px; border-radius: var(--radius-control); background: var(--tint-accent); border: 1px solid var(--border); color: var(--text); flex: none; }
.pb, .wb { display: inline-grid; place-items: center; flex: none; }
.pb { color: var(--danger); }
.wb { color: var(--warning); }
.smn-ds { padding: 0 10px 6px; font-size: 11px; color: var(--muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; border-bottom: 1px solid var(--border-soft); }
/* a body of at most eight rows; past them it scrolls (the wheel scrolls it, it does not zoom the canvas) */
.smn-body { max-height: 224px; min-height: 28px; overflow-y: auto; overflow-x: hidden; padding: 2px 0; }
.note { margin: 0; padding: 5px 10px; color: var(--muted); font-size: 11.5px; display: flex; gap: 6px; align-items: center; }
/* one row: icon, name (it takes what is left and is cut with an ellipsis), type, mark, buttons. Nothing is
   drawn over anything else, whatever the width: the type, the mark and the buttons keep their size. */
.col { position: relative; display: flex; align-items: center; gap: 6px; height: 28px; padding: 0 16px; box-sizing: border-box; min-width: 0; }
.col:hover, .col:focus-within { background: var(--row-hover); }
/* a column the element chosen reads: behind its words, from their side, one after the other */
.col { isolation: isolate; }
.col::before { content: ''; position: absolute; inset: 0; z-index: -1; pointer-events: none; background: color-mix(in srgb, var(--accent) 17%, transparent); box-shadow: inset 2px 0 0 var(--accent); opacity: 0; transition: opacity var(--dur-hover) ease-out; }
.col.read::before { opacity: 1; transition: none; }
@media (prefers-reduced-motion: no-preference) {
  [data-hand] .col.read::before { animation: sm-read 180ms var(--ease-out) calc(min(var(--turn), 5) * 40ms) backwards; }
}
@keyframes sm-read { from { clip-path: inset(0 100% 0 0); } }
.kic { color: var(--muted); flex: none; }
.nm { flex: 1 1 0; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 11.5px; }
.ty { flex: none; font-size: 10.5px; color: var(--muted); max-width: 84px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.mark { color: var(--accent-2); display: inline-grid; place-items: center; flex: none; }
/* the buttons take no room until their row is pointed at or has the focus: then they take the type's
   place (the type is in the name's tooltip). Zero wide, not gone: Tab still reaches them, and a button
   that gets the focus opens its row. */
.acts { flex: none; display: inline-flex; align-items: center; gap: 1px; width: 0; overflow: hidden; opacity: 0; pointer-events: none; }
.col.ed:hover .acts, .col.ed:focus-within .acts { width: auto; overflow: visible; opacity: 1; pointer-events: auto; }
.col.ed:hover .ty, .col.ed:focus-within .ty { display: none; }
/* with no pointer that hovers (touch), they are always there, and the type gives them its place */
@media (hover: none) { .col.ed .acts { width: auto; overflow: visible; opacity: 1; pointer-events: auto; } .col.ed .ty { display: none; } }
.acts button { border: 0; background: transparent; box-shadow: none; padding: 3px; color: var(--muted); display: inline-grid; place-items: center; border-radius: var(--radius-small); }
.acts button:hover { color: var(--text); background: var(--panel-2); box-shadow: none; }
.acts button:focus-visible { outline: 2px solid var(--accent); outline-offset: -1px; }
/* the handles sit inside the card: its body scrolls, and a scrolling body clips what sticks out of it */
.smn :deep(.vue-flow__handle) { min-width: 0; min-height: 0; }
.smn :deep(.vue-flow__handle-left) { left: 3px; transform: translate(0, -50%); }
.smn :deep(.vue-flow__handle-right) { right: 3px; left: auto; transform: translate(0, -50%); }
.smn :deep(.vue-flow__handle.own) { opacity: 0; pointer-events: none; top: 20px; }
.smn :deep(.vue-flow__handle-left.own) { left: -4px; transform: translate(0, -50%); }
.smn :deep(.vue-flow__handle-right.own) { right: -4px; transform: translate(0, -50%); }
/* A row's dot is drawn, and grows, in a copy of itself: the handle's own size and place are what Vue Flow
   reads. How faint it is is in its colours: there are two to a row, and an opacity each is a picture apart
   each, put together again whenever something moves on the canvas. */
.col :deep(.vue-flow__handle) { --dot: 55%; background: none !important; border-color: transparent !important; }
.col :deep(.vue-flow__handle)::after {
  content: ''; position: absolute; inset: -2px; border: 2px solid color-mix(in srgb, var(--bg) var(--dot), transparent); border-radius: inherit;
  background: color-mix(in srgb, var(--accent) var(--dot), transparent) padding-box; transition: scale 0.12s var(--ease-out);
}
@media (prefers-reduced-motion: reduce) { .col :deep(.vue-flow__handle)::after { transition: none; } }
.col:hover :deep(.vue-flow__handle), .col:focus-within :deep(.vue-flow__handle), .smn.selected .col :deep(.vue-flow__handle) { --dot: 100%; }
.smn.selected :deep(.vue-flow__handle.own) { opacity: 1; }
.col :deep(.vue-flow__handle-right) { cursor: crosshair; }
.col.used .nm { color: var(--text); }
/* the resizer: only the two side edges, as thin lines that show when pointed at; they sit on the card's edge, outside its handles */
.smn :deep(.smr-handle), .smn :deep(.smr-line.top), .smn :deep(.smr-line.bottom) { display: none; }
.smn :deep(.smr-line) { border-color: transparent; }
.smn :deep(.smr-line.left), .smn :deep(.smr-line.right) { width: 6px; }
@media (hover: hover) and (pointer: fine) { .smn :deep(.smr-line:hover) { border-color: color-mix(in srgb, var(--accent) 55%, transparent); } }
</style>
