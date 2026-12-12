<script setup lang="ts">
// A table of the semantic model on its canvas (docs/specs/semantic-models.md, «The designer»): a card
// with its alias, its datasource and its columns. Each column has a handle on each side (a join is
// drawn by dragging from the column of the table it starts at to the key column of the dimension)
// and, on hover or focus, three buttons: make it an attribute, make a measure of it, join it to…
// What it shows comes from the canvas (SmCanvas.vue provides it): the node itself holds only an alias.
import { computed, inject } from 'vue'
import { useI18n } from 'vue-i18n'
import { Handle, Position } from '@vue-flow/core'
import { CalendarDays, Check, CircleAlert, Columns3, Hash, Link2, LoaderCircle, Plus, Sigma, Table2, TriangleAlert, Type } from 'lucide-vue-next'
import { fieldKind } from '~/composables/reportDesignModel'
import { SM_CANVAS_VIEW, type SmCanvasView } from '~/composables/semanticCanvasView'
import { handleId } from '~/composables/semanticCanvas'

const props = defineProps<{ id: string }>()
const { t } = useI18n()
const canvas = inject(SM_CANVAS_VIEW) as SmCanvasView
const v = computed(() => canvas.node(props.id))
const editable = computed(() => canvas.editable())
const kindIcon = (dtype: string) => {
  // a column of a datasource the person does not read has no known type
  if (!dtype) return Columns3
  const k = fieldKind(dtype)
  return k === 'date' ? CalendarDays : k === 'number' ? Hash : Type
}
const usedText = (names: string[]) => t('semanticDesigner.colUsed', { name: names.join(', ') })
</script>

<template>
  <div
    v-if="v"
    class="smn"
    :class="{ selected: v.selected, facts: v.isFacts, bad: v.problems > 0 }"
    :aria-label="t('semanticDesigner.nodeLabel', { alias: v.alias, datasource: v.datasourceName || '…' })"
  >
    <!-- the card's own handles: where an arc ends when its column is not on the card -->
    <Handle :id="handleId('l')" type="source" :position="Position.Left" class="own" :connectable="false" />
    <Handle :id="handleId('r')" type="source" :position="Position.Right" class="own" :connectable="false" />

    <div class="smn-head">
      <Table2 :size="14" class="ic" aria-hidden="true" />
      <span class="alias">{{ v.alias }}</span>
      <span class="grow" />
      <span v-if="v.isFacts" class="tag">{{ t('semanticDesigner.facts') }}</span>
      <span
        v-if="v.problems > 0" class="pb" role="img" :title="t('semanticDesigner.nodeProblems', { n: v.problems }, v.problems)"
        :aria-label="t('semanticDesigner.nodeProblems', { n: v.problems }, v.problems)"
      ><CircleAlert :size="13" /></span>
      <span v-if="v.warning" class="wb" role="img" :title="v.warning" :aria-label="v.warning"><TriangleAlert :size="13" /></span>
    </div>
    <div class="smn-ds" :title="v.datasourceName">{{ v.datasourceName || t('semanticDesigner.datasourceGone') }}</div>

    <div class="smn-body nowheel">
      <p v-if="v.loading" class="note"><LoaderCircle :size="12" class="spin" aria-hidden="true" /> {{ t('semanticDesigner.loadingColumns') }}</p>
      <p v-else-if="!v.columns.length" class="note">{{ v.gone ? t('semanticDesigner.datasourceGone') : t('semanticDesigner.noColumnsYet') }}</p>
      <div v-for="c in v.columns" :key="c.name" class="col" :class="{ used: c.used.length > 0 }">
        <Handle :id="handleId('l', c.name)" type="source" :position="Position.Left" :connectable="editable" />
        <component :is="kindIcon(c.dtype)" :size="12" class="kic" aria-hidden="true" />
        <span class="nm" :title="c.dtype ? `${c.name} · ${c.dtype}` : c.name">{{ c.name }}</span>
        <span class="ty">{{ c.dtype }}</span>
        <span v-if="c.used.length" class="mark" role="img" :title="usedText(c.used)" :aria-label="usedText(c.used)"><Check :size="12" /></span>
        <!-- nokey: Enter or Space on a button is the button's, not Vue Flow's (which would select the card) -->
        <span v-if="editable" class="acts nodrag nokey">
          <button type="button" :title="t('semanticDesigner.colAttribute')" :aria-label="`${t('semanticDesigner.colAttribute')}: ${c.name}`" @click.stop="canvas.addAttribute(v.alias, c.name)"><Plus :size="12" /></button>
          <button type="button" :title="t('semanticDesigner.colMeasure')" :aria-label="`${t('semanticDesigner.colMeasure')}: ${c.name}`" aria-haspopup="menu" @click.stop="canvas.measureMenu(v.alias, c.name, $event.currentTarget as HTMLElement)"><Sigma :size="12" /></button>
          <button type="button" :title="t('semanticDesigner.colJoin')" :aria-label="`${t('semanticDesigner.colJoin')}: ${c.name}`" aria-haspopup="menu" @click.stop="canvas.joinMenu(v.alias, c.name, $event.currentTarget as HTMLElement)"><Link2 :size="12" /></button>
        </span>
        <Handle :id="handleId('r', c.name)" type="source" :position="Position.Right" :connectable="editable" />
      </div>
    </div>
  </div>
</template>

<style scoped>
.smn {
  position: relative; width: 260px; box-sizing: border-box; display: flex; flex-direction: column;
  background: var(--panel); color: var(--text); font-size: 12px; border: 1px solid var(--edge); border-radius: var(--radius-control);
  box-shadow: var(--shadow-1); transition: box-shadow var(--dur-2), border-color var(--dur-2);
}
@media (hover: hover) and (pointer: fine) { .smn:hover { box-shadow: var(--shadow-2); } }
.smn.selected { border-color: var(--accent); box-shadow: 0 0 0 1px var(--accent), var(--shadow-2); }
.smn.bad { border-color: var(--danger); }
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
.col { position: relative; display: flex; align-items: center; gap: 6px; height: 28px; padding: 0 16px; box-sizing: border-box; }
.col:hover, .col:focus-within { background: var(--row-hover); }
.kic { color: var(--muted); flex: none; }
.nm { flex: 1 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 11.5px; }
.ty { flex: none; font-size: 10.5px; color: var(--muted); max-width: 70px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.mark { color: var(--accent-2); display: inline-grid; place-items: center; flex: none; }
/* see-through, not gone: Tab still reaches them, and they show when their row has the focus */
.acts { position: absolute; right: 14px; top: 2px; bottom: 2px; display: inline-flex; align-items: center; gap: 1px; padding-left: 14px; background: linear-gradient(to right, transparent, var(--row-hover) 12px); opacity: 0; pointer-events: none; }
.col:hover .acts, .col:focus-within .acts { opacity: 1; pointer-events: auto; }
/* with no pointer that hovers (touch), they are always there */
@media (hover: none) { .acts { opacity: 1; pointer-events: auto; } }
.acts button { border: 0; background: transparent; box-shadow: none; padding: 3px; color: var(--muted); display: inline-grid; place-items: center; border-radius: var(--radius-small); }
.acts button:hover { color: var(--text); background: var(--panel-2); box-shadow: none; }
.acts button:focus-visible { outline: 2px solid var(--accent); outline-offset: -1px; }
/* the handles sit inside the card: its body scrolls, and a scrolling body clips what sticks out of it */
.smn :deep(.vue-flow__handle) { width: 9px; height: 9px; min-width: 0; min-height: 0; border: 1px solid var(--edge); background: var(--panel-2); opacity: 0.55; }
.smn :deep(.vue-flow__handle-left) { left: 3px; transform: translate(0, -50%); }
.smn :deep(.vue-flow__handle-right) { right: 3px; left: auto; transform: translate(0, -50%); }
.smn :deep(.vue-flow__handle.own) { opacity: 0; pointer-events: none; top: 20px; }
.smn :deep(.vue-flow__handle-left.own) { left: -4px; transform: translate(0, -50%); }
.smn :deep(.vue-flow__handle-right.own) { right: -4px; transform: translate(0, -50%); }
.col:hover :deep(.vue-flow__handle), .col:focus-within :deep(.vue-flow__handle), .smn.selected :deep(.vue-flow__handle) { opacity: 1; }
.col :deep(.vue-flow__handle-right) { cursor: crosshair; }
.col :deep(.vue-flow__handle.connectingto), .col :deep(.vue-flow__handle.valid) { background: var(--accent); opacity: 1; }
.col.used .nm { color: var(--text); }
</style>
