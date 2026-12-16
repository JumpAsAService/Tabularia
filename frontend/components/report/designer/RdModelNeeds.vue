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
import { addTotals, askAtThisGrain, tileNeeds, type Problem } from '~/composables/semanticAdditive'

const props = defineProps<{ item: Record<string, any> }>()
const store = useDesign()
const { t } = useI18n()
const toast = useToast()

const needs = computed(() => tileNeeds(store.doc.value, props.item))
const shown = computed(() => !!needs.value && !!(needs.value.grain.length || needs.value.total.length || needs.value.why.grain || needs.value.why.total))
const names = (list: string[]) => list.map((n) => `«${n}»`).join(', ')
const reason = (why: { code: string; names: string[] }) => t(`dashboardDesigner.model.why_${why.code}`, { names: names(why.names) })
const problemText = (p: Problem) => (p.problem === 'datasets' ? t('dashboardDesigner.model.cannotMake', { n: 10 })
  : t(`dashboardDesigner.model.why_${p.problem}`, { names: names(p.names ?? []) }))
function askAtGrain() {
  store.record()
  const made = askAtThisGrain(store.doc.value, props.item)
  if ('problem' in made) toast.error(problemText(made))
  else toast.success(t(made.created ? 'dashboardDesigner.model.grainMade' : 'dashboardDesigner.model.grainReused', { name: made.dataset }))
}
function addTheTotal() {
  store.record()
  const made = addTotals(store.doc.value, props.item)
  if ('problem' in made) toast.error(problemText(made))
  else if (!made.changed) toast.error(t('dashboardDesigner.model.why_nothing'))
  else toast.success(t(made.created ? 'dashboardDesigner.model.totalMade' : 'dashboardDesigner.model.totalReused', { name: made.dataset }))
}
</script>

<template>
  <RdSection v-if="needs && shown" :title="$t('dashboardDesigner.model.title')" skey="tile-model" :bad="true">
    <div v-if="needs.grain.length" class="rdm" data-section="model-grain">
      <p class="rp-help">{{ $t('dashboardDesigner.model.grainWhy', { names: names(needs.grain) }, needs.grain.length) }}</p>
      <button type="button" class="mini" data-action="ask-at-grain" @click="askAtGrain"><Boxes :size="12" aria-hidden="true" /> {{ $t('dashboardDesigner.model.askAtGrain') }}</button>
    </div>
    <div v-if="needs.total.length" class="rdm" data-section="model-total">
      <p class="rp-help">{{ $t('dashboardDesigner.model.totalWhy', { names: names(needs.total) }, needs.total.length) }}</p>
      <button type="button" class="mini" data-action="add-total" @click="addTheTotal"><Boxes :size="12" aria-hidden="true" /> {{ $t('dashboardDesigner.model.addTotal') }}</button>
    </div>
    <p v-if="needs.why.grain" class="rp-help" data-why="grain">{{ reason(needs.why.grain) }}</p>
    <p v-if="needs.why.total" class="rp-help" data-why="total">{{ reason(needs.why.total) }}</p>
  </RdSection>
</template>

<style scoped src="~/assets/reportprops.css" />
<style scoped>
.rdm { display: flex; flex-direction: column; gap: 6px; align-items: flex-start; }
</style>
