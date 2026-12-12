<script setup lang="ts">
// The sections of the semantic model that are not tables, beside the canvas: the measures, the hierarchies
// and the row rules, each with its problems, a button to add one and one to remove it. An item is
// opened in the inspector below by clicking it.
import { useI18n } from 'vue-i18n'
import { CircleAlert, ListTree, Plus, Ruler, ShieldCheck, X } from 'lucide-vue-next'
import {
  addHierarchy, addMeasure, addRowRule, hierarchiesOf, isSemiAdditive, measuresOf, problemsAt, removeHierarchy, removeMeasure, removeRowRule, rowRulesOf, sameSel,
  type SmDatasource, type SmModel, type SmSel,
} from '~/composables/semanticDesign'
import type { SemanticProblem } from '~/composables/useSemanticModels'

const props = defineProps<{
  model: SmModel
  datasources: SmDatasource[]
  problems: SemanticProblem[]
  editable: boolean
  selection: SmSel
}>()
const emit = defineEmits<{
  (e: 'edit', model: SmModel, structural: boolean): void
  (e: 'select', sel: SmSel): void
}>()
const { t } = useI18n()

const dsName = (id: number | null | undefined) => props.datasources.find((d) => d.id === id)?.name ?? ''
const edit = (m: SmModel, structural = false) => emit('edit', m, structural)
const select = (sel: SmSel) => emit('select', sel)
const open = (sel: NonNullable<SmSel>) => props.selection != null && sameSel(props.selection, sel)

// ── the measures, the hierarchies, the rules ──
function newMeasure() {
  const next = addMeasure(props.model, t('semanticDesigner.newMeasure'))
  edit(next, true)
  select({ kind: 'measure', key: measuresOf(next)[measuresOf(next).length - 1].name })
}
function dropMeasure(name: string) {
  edit(removeMeasure(props.model, name), true)
  if (props.selection?.kind === 'measure' && props.selection.key === name) select(null)
}
function newHierarchy() {
  const next = addHierarchy(props.model, t('semanticDesigner.newHierarchy'))
  edit(next, true)
  select({ kind: 'hierarchy', key: hierarchiesOf(next).length - 1 })
}
function dropHierarchy(i: number) {
  edit(removeHierarchy(props.model, i), true)
  if (props.selection?.kind === 'hierarchy') select(null)
}
function newRule() {
  const next = addRowRule(props.model)
  edit(next, true)
  select({ kind: 'rule', key: rowRulesOf(next).length - 1 })
}
function dropRule(i: number) {
  edit(removeRowRule(props.model, i), true)
  if (props.selection?.kind === 'rule') select(null)
}

// a problem or a warning on an element, in words
const badge = (kind: 'measures' | 'hierarchies' | 'row_rules', index: number) => problemsAt(props.problems, kind, index)
const semiTitle = (x: { semi_additive?: { attribute: string, take: string }[] }) =>
  t('semanticDesigner.semiBadgeTitle', { list: (x.semi_additive ?? []).map((i) => `${i.attribute}: ${t(`semanticDesigner.semiTake_${i.take}`)}`).join(' → ') })
const measureIndex = (name: string) => measuresOf(props.model).findIndex((x) => x.name === name)

</script>

<template>
  <div class="parts">
    <section class="grp" :aria-label="$t('semanticModels.measures')">
      <h2><Ruler :size="14" aria-hidden="true" /> {{ $t('semanticModels.measures') }}</h2>
      <ul class="flat">
        <li v-for="x in measuresOf(model)" :key="x.name" class="row">
          <div class="item" :class="{ on: open({ kind: 'measure', key: x.name }) }" role="button" tabindex="0" :aria-label="x.name"
               @click="select({ kind: 'measure', key: x.name })" @keydown.enter.self.prevent="select({ kind: 'measure', key: x.name })" @keydown.space.self.prevent="select({ kind: 'measure', key: x.name })">
            <Ruler :size="13" class="kic" aria-hidden="true" />
            <span class="nm">{{ x.name }}</span>
            <span v-if="isSemiAdditive(x)" class="tag" :title="semiTitle(x)">{{ $t('semanticDesigner.semiShort') }}</span>
            <span v-if="x.certified" class="tag ok">{{ $t('semanticDesigner.certifiedShort') }}</span>
            <span v-if="x.hidden" class="tag">{{ $t('semanticDesigner.hiddenShort') }}</span>
            <CircleAlert v-if="badge('measures', measureIndex(x.name)).length" :size="13" class="badge" />
          </div>
          <button v-if="editable" type="button" class="ico" :aria-label="$t('semanticDesigner.removeMeasure') + ': ' + x.name" @click="dropMeasure(x.name)"><X :size="13" /></button>
          <p v-for="(p, i) in badge('measures', measureIndex(x.name))" :key="i" class="bad" role="alert">{{ p.message }}</p>
        </li>
      </ul>
      <p v-if="!measuresOf(model).length" class="muted small">{{ $t('semanticDesigner.noMeasures') }}</p>
      <button v-if="editable" type="button" class="link" @click="newMeasure"><Plus :size="12" /> {{ $t('semanticDesigner.addMeasure') }}</button>
    </section>

    <section class="grp" :aria-label="$t('semanticModels.hierarchies')">
      <h2><ListTree :size="14" aria-hidden="true" /> {{ $t('semanticModels.hierarchies') }}</h2>
      <ul class="flat">
        <li v-for="(h, i) in hierarchiesOf(model)" :key="i" class="row">
          <div class="item" :class="{ on: open({ kind: 'hierarchy', key: i }) }" role="button" tabindex="0" @click="select({ kind: 'hierarchy', key: i })"
               @keydown.enter.self.prevent="select({ kind: 'hierarchy', key: i })" @keydown.space.self.prevent="select({ kind: 'hierarchy', key: i })">
            <span class="nm">{{ h.name }}</span>
            <span class="src muted">{{ h.levels.join(' › ') }}</span>
            <CircleAlert v-if="badge('hierarchies', i).length" :size="13" class="badge" />
          </div>
          <button v-if="editable" type="button" class="ico" :aria-label="$t('semanticDesigner.removeHierarchy') + ': ' + h.name" @click="dropHierarchy(i)"><X :size="13" /></button>
          <p v-for="(p, j) in badge('hierarchies', i)" :key="j" class="bad" role="alert">{{ p.message }}</p>
        </li>
      </ul>
      <button v-if="editable" type="button" class="link" @click="newHierarchy"><Plus :size="12" /> {{ $t('semanticDesigner.addHierarchy') }}</button>
    </section>

    <section class="grp" :aria-label="$t('semanticDesigner.rowRules')">
      <h2><ShieldCheck :size="14" aria-hidden="true" /> {{ $t('semanticDesigner.rowRules') }}</h2>
      <ul class="flat">
        <li v-for="(r, i) in rowRulesOf(model)" :key="i" class="row">
          <div class="item" :class="{ on: open({ kind: 'rule', key: i }) }" role="button" tabindex="0" @click="select({ kind: 'rule', key: i })"
               @keydown.enter.self.prevent="select({ kind: 'rule', key: i })" @keydown.space.self.prevent="select({ kind: 'rule', key: i })">
            <span class="nm">{{ r.attribute || $t('semanticDesigner.ruleNoAttribute') }}</span>
            <span class="src muted">{{ dsName(r.permissions?.datasource_id) }}</span>
            <CircleAlert v-if="badge('row_rules', i).length" :size="13" class="badge" />
          </div>
          <button v-if="editable" type="button" class="ico" :aria-label="$t('semanticDesigner.removeRule')" @click="dropRule(i)"><X :size="13" /></button>
          <p v-for="(p, j) in badge('row_rules', i)" :key="j" class="bad" role="alert">{{ p.message }}</p>
        </li>
      </ul>
      <button v-if="editable" type="button" class="link" @click="newRule"><Plus :size="12" /> {{ $t('semanticDesigner.addRule') }}</button>
    </section>
  </div>
</template>

<style scoped>
.parts { display: flex; flex-direction: column; gap: 14px; padding: 12px 10px 14px; min-width: 0; }
.grp { display: flex; flex-direction: column; gap: 6px; min-width: 0; }
.grp h2 { margin: 0; font-size: 12px; font-weight: 600; color: var(--muted); display: flex; align-items: center; gap: 6px; letter-spacing: 0.02em; }
.tree, .attrs, .levels, .flat { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 1px; min-width: 0; }
.tag { font-size: 10px; text-transform: uppercase; letter-spacing: 0.04em; padding: 0 6px; border-radius: var(--radius-control); background: var(--panel-2); border: 1px solid var(--border); color: var(--muted); white-space: nowrap; flex: none; }
.tag.ok { color: var(--accent-2); border-color: color-mix(in srgb, var(--accent-2) 45%, var(--border)); }
/* the button that removes an item sits beside it, not inside it: a control holds no other control */
.row { display: flex; flex-wrap: wrap; align-items: center; gap: 0 2px; min-width: 0; }
.row > .item { flex: 1 1 0; }
.row > .bad { flex-basis: 100%; }
.item {
  display: flex; align-items: center; gap: 6px; padding: 4px 6px; border-radius: var(--radius-small); cursor: pointer; font-size: 12.5px; min-width: 0;
}
.item:hover { background: var(--row-hover); }
.item.on { background: var(--tint-accent); }
.item .nm { flex: 0 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.item .src { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 11px; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; }
.item .nm + .tag, .item .nm + .badge { margin-left: auto; }
.kic { color: var(--muted); flex: none; }
.ico { border: 0; background: transparent; box-shadow: none; padding: 2px; color: var(--muted); display: inline-grid; place-items: center; border-radius: var(--radius-small); flex: none; opacity: 0.55; }
.row:hover .ico, .row:focus-within .ico, .ico:focus-visible { opacity: 1; }
.item:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
.ico:hover { color: var(--text); background: var(--panel-2); box-shadow: none; }
.badge { color: var(--danger); flex: none; }
.bad { margin: 2px 0 2px 24px; font-size: 11.5px; color: var(--danger); line-height: 1.35; overflow-wrap: anywhere; }
.link { border: 0; background: transparent; box-shadow: none; color: var(--accent-hi); font-size: 12px; padding: 2px 0; display: inline-flex; align-items: center; gap: 4px; align-self: flex-start; }
.link:hover { box-shadow: none; text-decoration: underline; text-underline-offset: 2px; }
.small { font-size: 12px; margin: 0; line-height: 1.45; }
</style>
