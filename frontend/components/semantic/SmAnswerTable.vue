<script setup lang="ts">
// The answer of a question when it needs more than the data grid: the values of a hierarchy's level that
// go down when clicked (real buttons, so the keyboard does it too), and a header of two lines when the
// columns hold measures for several combinations. The rows come in chunks, so a wide answer of many
// rows costs what the rows on screen cost.
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { readableNumber } from '~/composables/readableNumber'
import { answerHeader, type DrillValue } from '~/composables/semanticDesign'
import type { SemanticAnswerColumn } from '~/composables/useSemanticModels'

const CHUNK = 200
const { t } = useI18n()
const props = defineProps<{
  columns: SemanticAnswerColumn[]
  rows: Record<string, any>[]
  /** the columns whose values go down a level when clicked */
  drillable: string[]
  busy?: boolean
}>()
const emit = defineEmits<{ (e: 'drill', column: string, value: DrillValue): void }>()

const header = computed(() => answerHeader(props.columns))
const drill = computed(() => new Set(props.drillable))
const shown = ref(CHUNK)
watch(() => props.rows, () => { shown.value = CHUNK })
const visible = computed(() => props.rows.slice(0, shown.value))
const isNum = (c: SemanticAnswerColumn) => /^(int|float|number|decimal)/i.test(c.kind)

const numCols = computed(() => new Set(props.columns.filter(isNum).map((c) => c.name)))

function text(v: unknown, c: SemanticAnswerColumn): string {
  if (v === null || v === undefined) return '∅'
  if (typeof v === 'number') return readableNumber(v, c.kind)
  return String(v)
}
/** What a screen reader says for a value: a NULL by its name, not by its sign. */
const spoken = (v: unknown, c: SemanticAnswerColumn) => (v === null || v === undefined ? t('semanticDesigner.emptyValue') : text(v, c))
</script>

<template>
  <div class="at" :class="{ busy }" tabindex="0" role="region" :aria-label="$t('semanticDesigner.answerTable')" :aria-busy="busy">
    <table>
      <thead>
        <tr v-for="(line, li) in header" :key="li" :class="`h${li}`">
          <th v-for="(h, i) in line" :key="i" :scope="h.colspan > 1 ? 'colgroup' : 'col'" :colspan="h.colspan" :rowspan="h.rowspan" :class="{ num: !!h.column && numCols.has(h.column), grp: h.colspan > 1 }">{{ h.text }}</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="(r, i) in visible" :key="i">
          <td v-for="c in columns" :key="c.name" :class="{ num: isNum(c), nul: r[c.name] === null || r[c.name] === undefined }">
            <button v-if="drill.has(c.name)" type="button" class="dv" :aria-label="$t('semanticDesigner.drillInto', { value: spoken(r[c.name], c) })"
                    :title="$t('semanticDesigner.drillInto', { value: spoken(r[c.name], c) })" @click="emit('drill', c.name, r[c.name] ?? null)">{{ text(r[c.name], c) }}</button>
            <template v-else>{{ text(r[c.name], c) }}</template>
          </td>
        </tr>
        <tr v-if="!rows.length"><td :colspan="columns.length || 1" class="none">{{ $t('semanticDesigner.noGroups') }}</td></tr>
      </tbody>
    </table>
    <p v-if="rows.length > shown" class="more">
      <button type="button" @click="shown += CHUNK">{{ $t('semanticDesigner.showMoreRows', { n: Math.min(CHUNK, rows.length - shown) }) }}</button>
      <span class="muted">{{ $t('semanticDesigner.rowsShown', { shown, total: rows.length }) }}</span>
    </p>
  </div>
</template>

<style scoped>
.at { overflow: auto; border: 1px solid var(--border-soft); border-radius: var(--radius-control); min-height: 120px; max-height: 100%; background: var(--bg); }
/* as the data grid: an answer that comes at once dims nothing, and the header stays (what is read has not changed yet) */
tbody { transition: opacity var(--dur-2); }
.at.busy tbody { opacity: 0.65; transition-delay: 0.2s; }
.at:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
table { border-collapse: separate; border-spacing: 0; font-size: 12.5px; min-width: 100%; }
th, td { padding: 4px 10px; text-align: left; white-space: nowrap; border-bottom: 1px solid var(--border-soft); }
th { position: sticky; top: 0; z-index: 1; background: var(--panel-2); font-weight: 600; height: 28px; box-sizing: border-box; }
tr.h1 th { top: 28px; font-weight: 500; color: var(--muted); }
th.grp { text-align: center; border-left: 1px solid var(--border-soft); border-right: 1px solid var(--border-soft); }
.num { text-align: right; font-variant-numeric: tabular-nums; }
.nul { color: var(--muted); }
tbody tr:hover td { background: var(--row-hover); }
.dv { border: 0; background: transparent; box-shadow: none; padding: 1px 4px; margin: -1px -4px; font: inherit; color: var(--accent-hi); border-radius: var(--radius-small); cursor: pointer; text-align: inherit; }
.dv:hover { background: var(--panel-2); text-decoration: underline; text-underline-offset: 2px; box-shadow: none; }
.dv:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }
.none { color: var(--muted); padding: 16px 10px; }
.more { display: flex; align-items: center; gap: 10px; margin: 0; padding: 8px 10px; font-size: 12px; position: sticky; left: 0; }
</style>
