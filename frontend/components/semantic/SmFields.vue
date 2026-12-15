<script setup lang="ts">
// The list beside the question of a semantic model: the attributes (under their table, a date one with
// its levels), the hierarchies and the measures, to be dragged to «Rows», «Columns» and «Values», or added with
// their buttons or with Enter on them (a hierarchy goes to the rows at its first level, to be drilled down). What each is made of is edited in the Diagram tab.
import { useI18n } from 'vue-i18n'
import { CalendarDays, Columns3, Hash, ListTree, Ruler, Plus } from 'lucide-vue-next'
import { contextCalls } from '~/composables/reportExpressions'
import { DATE_LEVELS, allTables, attributeBeyondMany, attributesOf, beyondMany, hierarchiesOf, measuresOf, type SmModel } from '~/composables/semanticDesign'
import { endSemanticDrag, startSemanticDrag } from '~/composables/semanticDrag'

const props = defineProps<{ model: SmModel }>()
const emit = defineEmits<{ (e: 'place', area: 'rows' | 'values' | 'columns', name: string): void, (e: 'placeHierarchy', name: string): void }>()
const { t } = useI18n()

const attrsOf = (alias: string) => attributesOf(props.model).filter((a) => a.table === alias && !a.hidden)
const tables = () => allTables(props.model).filter((x) => attrsOf(x.alias).length > 0)
const measures = () => measuresOf(props.model).filter((x) => !x.hidden)
const levelLabel = (l: string) => t(`semanticDesigner.level_${l}`)
const hierarchies = () => hierarchiesOf(props.model).filter((h) => h.name && h.levels.length > 0)
/** a level of a hierarchy as it is read: `Order date · Year` for a date's level */
const levelText = (n: string) => {
  const cut = n.lastIndexOf('.')
  const lvl = cut > 0 ? n.slice(cut + 1) : ''
  return lvl && (DATE_LEVELS as readonly string[]).includes(lvl) ? `${n.slice(0, cut)} · ${levelLabel(lvl)}` : n
}

function onHierarchyKey(e: KeyboardEvent, name: string) {
  if (e.target !== e.currentTarget) return
  if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); emit('placeHierarchy', name) }
}
function onItemKey(e: KeyboardEvent, area: 'rows' | 'values' | 'columns', name: string) {
  if (e.target !== e.currentTarget) return
  if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); emit('place', area, name) }
}
</script>

<template>
  <div class="fl">
    <section class="grp" :aria-label="$t('semanticModels.measures')">
      <h2><Ruler :size="14" aria-hidden="true" /> {{ $t('semanticModels.measures') }}</h2>
      <ul class="flat">
        <li v-for="x in measures()" :key="x.name" class="row">
          <div class="item" role="button" tabindex="0" draggable="true" :aria-label="x.name" :aria-description="$t('semanticDesigner.itemKeys')"
               @dragstart="startSemanticDrag($event, { kind: 'measure', name: x.name })" @dragend="endSemanticDrag" @keydown="onItemKey($event, 'values', x.name)">
            <Ruler :size="13" class="kic" aria-hidden="true" />
            <span class="nm">{{ x.name }}</span>
            <span v-if="contextCalls(x.expression).length" class="tag" data-outside :title="$t('semanticDesigner.looksOutsideHelp')">{{ $t('semanticDesigner.looksOutsideShort') }}</span>
            <span v-if="x.certified" class="tag">{{ $t('semanticDesigner.certifiedShort') }}</span>
          </div>
          <button type="button" class="ico" :title="$t('semanticDesigner.addToValues')" :aria-label="$t('semanticDesigner.addToValues') + ': ' + x.name" @click="emit('place', 'values', x.name)"><Plus :size="13" /></button>
        </li>
      </ul>
      <p v-if="!measures().length" class="muted small">{{ $t('semanticDesigner.noMeasures') }}</p>
    </section>

    <section v-if="hierarchies().length" class="grp" :aria-label="$t('semanticDesigner.hierarchies')">
      <h2><ListTree :size="14" aria-hidden="true" /> {{ $t('semanticDesigner.hierarchies') }}</h2>
      <ul class="flat">
        <li v-for="h in hierarchies()" :key="h.name" class="row">
          <div class="item" role="button" tabindex="0" draggable="true" :aria-label="h.name" :aria-description="$t('semanticDesigner.hierarchyKeys')"
               @dragstart="startSemanticDrag($event, { kind: 'hierarchy', name: h.name })" @dragend="endSemanticDrag"
               @keydown="onHierarchyKey($event, h.name)">
            <ListTree :size="13" class="kic" aria-hidden="true" />
            <span class="nm">{{ h.name }}</span>
          </div>
          <button type="button" class="ico" :title="$t('semanticDesigner.addHierarchyToRows')" :aria-label="$t('semanticDesigner.addHierarchyToRows') + ': ' + h.name" @click="emit('placeHierarchy', h.name)"><Plus :size="13" /></button>
          <ol class="levels steps"><li v-for="l in h.levels" :key="l" class="step">{{ levelText(l) }}<span v-if="attributeBeyondMany(model, l)" class="tag many" :title="$t('semanticDesigner.manyHint')">{{ $t('semanticDesigner.manyBadge') }}</span></li></ol>
        </li>
      </ul>
    </section>

    <section v-for="tb in tables()" :key="tb.alias" class="grp" :aria-label="tb.alias">
      <h2 class="mono">{{ tb.alias }} <span v-if="beyondMany(model, tb.alias)" class="tag many" :title="$t('semanticDesigner.manyHint')">{{ $t('semanticDesigner.manyBadge') }}</span></h2>
      <p v-if="beyondMany(model, tb.alias)" class="muted small">{{ $t('semanticDesigner.manyHint') }}</p>
      <ul class="flat">
        <li v-for="a in attrsOf(tb.alias)" :key="a.name" class="row">
          <div class="item" role="button" tabindex="0" draggable="true" :aria-label="a.name" :aria-description="$t('semanticDesigner.itemKeys')"
               @dragstart="startSemanticDrag($event, { kind: 'attribute', name: a.name })" @dragend="endSemanticDrag" @keydown="onItemKey($event, 'rows', a.name)">
            <CalendarDays v-if="a.dates" :size="13" class="kic" aria-hidden="true" /><Hash v-else :size="13" class="kic" aria-hidden="true" />
            <span class="nm">{{ a.name }}</span>
            <span class="src muted">{{ a.column ?? 'ƒ' }}</span>
            <span v-if="attributeBeyondMany(model, a.name)" class="tag many" :title="$t('semanticDesigner.manyHint')">{{ $t('semanticDesigner.manyBadge') }}</span>
          </div>
          <button type="button" class="ico" :title="$t('semanticDesigner.addToRows')" :aria-label="$t('semanticDesigner.addToRows') + ': ' + a.name" @click="emit('place', 'rows', a.name)"><Plus :size="13" /></button>
          <button type="button" class="ico next" :title="$t('semanticDesigner.addToColumns')" :aria-label="$t('semanticDesigner.addToColumns') + ': ' + a.name" @click="emit('place', 'columns', a.name)"><Columns3 :size="13" /></button>
          <ul v-if="a.dates" class="levels">
            <li v-for="l in DATE_LEVELS" :key="l" class="lrow">
              <div class="item lv" role="button" tabindex="0" draggable="true" :aria-label="`${a.name} · ${levelLabel(l)}`"
                   @dragstart="startSemanticDrag($event, { kind: 'attribute', name: `${a.name}.${l}` })" @dragend="endSemanticDrag"
                   @keydown="onItemKey($event, 'rows', `${a.name}.${l}`)" @click="emit('place', 'rows', `${a.name}.${l}`)">
                <span class="nm">{{ levelLabel(l) }}</span>
                <span class="ico plus" aria-hidden="true"><Plus :size="12" /></span>
              </div>
              <button type="button" class="ico next" :title="$t('semanticDesigner.addToColumns')" :aria-label="`${$t('semanticDesigner.addToColumns')}: ${a.name} · ${levelLabel(l)}`" @click="emit('place', 'columns', `${a.name}.${l}`)"><Columns3 :size="12" /></button>
            </li>
          </ul>
        </li>
      </ul>
    </section>
    <p v-if="!tables().length" class="muted small">{{ $t('semanticDesigner.noAttributes') }}</p>
  </div>
</template>

<style scoped>
.fl { display: flex; flex-direction: column; gap: 14px; padding: 12px 10px 20px; min-width: 0; }
.grp { display: flex; flex-direction: column; gap: 4px; min-width: 0; }
.grp h2 { margin: 0; font-size: 12px; font-weight: 600; color: var(--muted); display: flex; align-items: center; gap: 6px; letter-spacing: 0.02em; }
.mono { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; }
.flat, .levels { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 1px; min-width: 0; }
.levels { padding-left: 22px; margin-top: 1px; }
/* the plus button sits beside its item, not inside it: a control holds no other control */
.row { display: flex; flex-wrap: wrap; align-items: center; gap: 0 2px; min-width: 0; }
.row > .item { flex: 1 1 0; }
.row > .levels { flex-basis: 100%; }
.item { display: flex; align-items: center; gap: 6px; padding: 4px 6px; border-radius: var(--radius-small); cursor: grab; font-size: 12.5px; min-width: 0; }
.item:hover { background: var(--row-hover); }
.item:active { cursor: grabbing; }
.item:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
.item .nm { flex: 0 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.item .src { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 11px; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; }
.item .nm + .tag { margin-left: auto; }
.tag { font-size: 10px; text-transform: uppercase; letter-spacing: 0.04em; padding: 0 6px; border-radius: var(--radius-control); background: var(--panel-2); border: 1px solid var(--border); color: var(--muted); white-space: nowrap; flex: none; }
.kic { color: var(--muted); flex: none; }
.lv { padding-top: 2px; padding-bottom: 2px; color: var(--muted); }
.ico { border: 0; background: transparent; box-shadow: none; padding: 2px; color: var(--muted); display: inline-grid; place-items: center; border-radius: var(--radius-small); flex: none; opacity: 0.55; margin-left: auto; }
.row:hover > .ico, .row:focus-within > .ico, .lrow:hover > .ico, .lrow:focus-within > .ico, .item:hover .ico, .ico:focus-visible { opacity: 1; }
.ico:hover { color: var(--text); background: var(--panel-2); box-shadow: none; }
.plus { pointer-events: none; }
.ico.next { margin-left: 0; }
.lrow { display: flex; align-items: center; gap: 2px; }
.lrow > .item { flex: 1 1 0; }
.steps { list-style: none; counter-reset: step; }
.step { font-size: 11.5px; color: var(--muted); padding: 1px 6px; counter-increment: step; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.step .tag { margin-left: 6px; }
.step::before { content: counter(step) '. '; }
.small { font-size: 12px; margin: 0; line-height: 1.45; }
</style>
