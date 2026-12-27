<script lang="ts">
// One crosshair over all the charts on the page. By the instant and not with ECharts' own `connect`, which
// carries a point's place in the list: the runs have fewer points than the others.
const plots = new Set<any>()
</script>

<script setup lang="ts">
// The drawing of a chart of the Monitoring page. A file of its own because it brings the charts' library with
// it: the page shows its figures without waiting for it.
import { markRaw, onBeforeUnmount, onMounted, shallowRef, useTemplateRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { use } from 'echarts/core'
import { CanvasRenderer } from 'echarts/renderers'
import { LineChart } from 'echarts/charts'
import { GridComponent, TooltipComponent, MarkLineComponent } from 'echarts/components'
import VChart from 'vue-echarts'
import { useChartTheme } from '~/composables/useChartTheme'
import { reducedMotion } from '~/composables/useNodeSlide'
import { monitoringOption, type MonitoringBoard, type MonitoringFormats } from '~/composables/monitoringView'

use([CanvasRenderer, LineChart, GridComponent, TooltipComponent, MarkLineComponent])

const props = defineProps<{ board: MonitoringBoard; format: MonitoringFormats }>()
const { t } = useI18n()
const { ui } = useChartTheme()

// it moves when it appears and when the period changes: a figure read again every 15 seconds is only there
const draw = (animate: boolean): Record<string, any> => markRaw(monitoringOption(props.board, ui.value, { animate: animate && !reducedMotion(), total: t('monitoring.total'), format: props.format }))
const option = shallowRef(draw(true))
watch(() => props.board, (now, before) => { option.value = draw(now.minutes !== before.minutes) })
watch(ui, () => { option.value = draw(false) })

const plot = useTemplateRef<any>('plot')
onMounted(() => plots.add(plot.value))
onBeforeUnmount(() => plots.delete(plot.value))
const AXIS = { xAxisIndex: 0 }
/** The pointer over this chart, or gone from it: the others show the same instant, or nothing. */
function follow(e?: { offsetX: number; offsetY: number }) {
  const at = e && plot.value.containPixel('grid', [e.offsetX, e.offsetY]) ? plot.value.convertFromPixel(AXIS, e.offsetX) : null
  for (const other of plots) {
    if (other === plot.value) continue
    if (at === null) other.dispatchAction({ type: 'updateAxisPointer', currTrigger: 'leave' })
    else other.dispatchAction({ type: 'showTip', x: other.convertToPixel(AXIS, at), y: other.getHeight() / 2 })
  }
}
</script>

<template>
  <VChart ref="plot" :option="option" autoresize @zr:mousemove="follow" @zr:globalout="follow()" />
</template>
