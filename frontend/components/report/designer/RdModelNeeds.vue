<script setup lang="ts">
// What an element of a report or a tile of a dashboard adds up that the model cannot give by adding its rows up (docs/specs/
// semantic-model-consumers.md, «Where it is enforced»): the engine's check refuses it at its field; here the way out, which is
// to ask the model again, at the grain of the element («Ask the model at this grain») or at none («Add the total»), or the reason
// why that cannot be offered. Nothing when the element reads no dataset from a model or adds nothing up wrongly.
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Boxes } from 'lucide-vue-next'
import RdSection from '~/components/report/designer/RdSection.vue'
import { useDesign } from '~/composables/reportDesignStore'
import { addTotals, askAtThisGrain, tileNeeds, totalsInFooters, type Problem } from '~/composables/semanticAdditive'

const props = defineProps<{ item: Record<string, any> }>()
const store = useDesign()
const { t } = useI18n()
const toast = useToast()

const needs = computed(() => tileNeeds(store.doc.value, props.item))
const footerTotals = computed(() => totalsInFooters(store.doc.value, props.item))
const shown = computed(() => footerTotals.value.length > 0 || (!!needs.value && !!(needs.value.grain.length || needs.value.total.length || needs.value.why.grain || needs.value.why.total)))
const names = (list: string[]) => list.map((n) => `«${n}»`).join(', ')
const reason = (why: { code: string; names: string[] }) => t(`dashboardDesigner.model.why_${why.code}`, { names: names(why.names) })
const problemText = (p: Problem) => (p.problem === 'datasets' ? t('dashboardDesigner.model.cannotMake', { n: 10 })
  : t(`dashboardDesigner.model.why_${p.problem}`, { names: names(p.names ?? []) }))
// what is done is tried on a copy of the definition first: a step to undo is recorded only for a change that is made
function itemIn(doc: { sections: Record<string, { items: Record<string, any>[] }> }): Record<string, any> | null {
  for (const band of ['page_header', 'body', 'page_footer']) {
    const hit = doc.sections[band]?.items.find((i) => i.id === props.item.id)
    if (hit) return hit
  }
  return null
}
type Doing = (doc: any, item: Record<string, any>) => ReturnType<typeof askAtThisGrain>
function tried(doing: Doing): ReturnType<typeof askAtThisGrain> {
  const copy = JSON.parse(JSON.stringify(store.doc.value))
  const there = itemIn(copy)
  const first = there ? doing(copy, there) : ({ problem: 'nothing' } as Problem)
  if ('problem' in first || first.changed === 0) return 'problem' in first ? first : { problem: 'nothing' }
  store.record()
  return doing(store.doc.value, props.item)
}
function askAtGrain() {
  const made = tried((doc, item) => askAtThisGrain(doc, item))
  if ('problem' in made) toast.error(problemText(made))
  else toast.success(t(made.created ? 'dashboardDesigner.model.grainMade' : 'dashboardDesigner.model.grainReused', { name: made.dataset }))
}
function addTheTotal() {
  const made = tried((doc, item) => addTotals(doc, item))
  if ('problem' in made) toast.error(problemText(made))
  else toast.success(t(made.created ? 'dashboardDesigner.model.totalMade' : 'dashboardDesigner.model.totalReused', { name: made.dataset }))
}
</script>

<template>
  <RdSection v-if="shown" :title="$t('dashboardDesigner.model.title')" skey="tile-model" :bad="true">
    <div v-if="needs && needs.grain.length" class="rdm" data-section="model-grain">
      <p class="rp-help">{{ $t('dashboardDesigner.model.grainWhy', { names: names(needs.grain) }, needs.grain.length) }}</p>
      <button type="button" class="mini" data-action="ask-at-grain" @click="askAtGrain"><Boxes :size="12" aria-hidden="true" /> {{ $t('dashboardDesigner.model.askAtGrain') }}</button>
    </div>
    <div v-if="needs && needs.total.length" class="rdm" data-section="model-total">
      <p class="rp-help">{{ $t('dashboardDesigner.model.totalWhy', { names: names(needs.total) }, needs.total.length) }}</p>
      <button type="button" class="mini" data-action="add-total" @click="addTheTotal"><Boxes :size="12" aria-hidden="true" /> {{ $t('dashboardDesigner.model.addTotal') }}</button>
    </div>
    <p v-if="needs?.why.grain" class="rp-help" data-why="grain">{{ reason(needs.why.grain) }}</p>
    <p v-if="needs?.why.total" class="rp-help" data-why="total">{{ reason(needs.why.total) }}</p>
    <p v-if="footerTotals.length" class="rp-help" data-why="footer-totals">{{ $t('dashboardDesigner.model.why_footertotals', { names: names(footerTotals) }) }}</p>
  </RdSection>
</template>

<style scoped src="~/assets/reportprops.css" />
<style scoped>
.rdm { display: flex; flex-direction: column; gap: 6px; align-items: flex-start; }
</style>
