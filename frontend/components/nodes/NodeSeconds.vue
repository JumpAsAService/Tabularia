<script setup lang="ts">
// The seconds a node has been at work. A component of its own: each second redraws this text and
// nothing around it. Still while the page is hidden, and right again as it comes back.
import { createTextVNode, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { secondsSince } from '~/composables/nodeWork'

const props = defineProps<{ since: number }>()
const { t } = useI18n()
const seconds = ref(secondsSince(props.since, performance.now()).seconds)
let timer: ReturnType<typeof setTimeout> | undefined
function tick() {
  clearTimeout(timer)
  const { seconds: n, next } = secondsSince(props.since, performance.now())
  seconds.value = n
  if (!document.hidden) timer = setTimeout(tick, next + 4)
}
watch(() => props.since, tick)
onMounted(() => { tick(); document.addEventListener('visibilitychange', tick) })
onBeforeUnmount(() => { clearTimeout(timer); document.removeEventListener('visibilitychange', tick) })
// a text of its own is changed where it is. As the only child of its element it would be put in anew, and the browser works
// out the style of the whole page again for that (a rule of the page asks what is in it): a tenth of a second, every second
const Said = () => createTextVNode(t('dataGrid.seconds', { s: seconds.value }))
</script>

<template><span class="node-seconds"><Said /></span></template>
