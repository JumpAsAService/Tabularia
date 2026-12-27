<script setup lang="ts">
// A chart of the Monitoring page on its sheet: the title, the names of the series (a press takes one away and
// back), the drawing. Without a board it is the chart being waited for; with `empty`, the reason there is none.
import { computed, defineAsyncComponent, ref } from 'vue'
import { boardLabel, type MonitoringBoard, type MonitoringFormats } from '~/composables/monitoringView'

const MonitoringPlot = defineAsyncComponent(() => import('~/components/monitoring/MonitoringPlot.vue'))

const props = defineProps<{ title: string; height: number; board: MonitoringBoard | null; empty: string; format: MonitoringFormats }>()
const taken = ref<string[]>([])
// a series taken away that is now the only one is drawn all the same: an empty chart says nothing
const off = computed(() => (props.board?.series.every((s) => taken.value.includes(s.name)) ? [] : taken.value))
function toggle(name: string) {
  // the last one taken away brings all of them back
  taken.value = off.value.includes(name) ? off.value.filter((n) => n !== name) : [...off.value, name]
}
const shown = computed(() => props.board && { ...props.board, series: props.board.series.filter((s) => !off.value.includes(s.name)) })
</script>

<template>
  <section class="card">
    <h2>{{ title }}</h2>
    <!-- the names of the series take their room from the drawing: a card is as high as it was while waited for -->
    <div class="in" :style="{ height: `${height}px` }">
      <span v-if="!board" class="sk" />
      <p v-else-if="empty" class="empty muted">{{ empty }}</p>
      <template v-else>
        <div v-if="board.series.length > 1" class="names">
          <button v-for="s in board.series" :key="s.name" type="button" class="name" :aria-pressed="!off.includes(s.name)" @click="toggle(s.name)">
            <span class="key" :style="{ background: s.colour }" />{{ s.label }}
          </button>
        </div>
        <div class="plot" role="img" :aria-label="boardLabel(board)"><MonitoringPlot :board="shown!" :format="format" /></div>
      </template>
    </div>
  </section>
</template>

<style scoped>
.card { padding: 12px 14px 6px; min-width: 0; background: var(--panel); border: 1px solid var(--border); border-radius: var(--radius); box-shadow: var(--shadow-1); }
.card h2 { margin: 0 0 8px; font-size: 14px; font-weight: 600; }
.in { display: flex; flex-direction: column; }
.in .sk { width: 100%; height: calc(100% - 10px); }
.plot { flex: 1; min-height: 0; }
.names { display: flex; flex-wrap: wrap; gap: 2px 16px; margin: 0 0 2px 5px; }
.name { display: inline-flex; align-items: center; gap: 6px; padding: 2px 0; border: 0; background: none; box-shadow: none; color: var(--muted); font-size: 11.5px; font-weight: 400; }
.name:hover { color: var(--text); background: none; }
.name[aria-pressed="false"] { opacity: .5; text-decoration: line-through; }
.key { width: 10px; height: 10px; border-radius: 3px; flex: none; }
.empty { display: grid; flex: 1; place-items: center; margin: 0; padding: 0 16px; text-align: center; font-size: 12.5px; }
@media (pointer: coarse) { .name { min-height: 28px; } }
</style>
