<script setup lang="ts">
// Control node: at the run the gateway runs ANOTHER saved flow (its Output nodes), after
// this one's outputs. A cycle guard on the gateway.
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Handle, Position } from '@vue-flow/core'
import { PlayCircle } from 'lucide-vue-next'
import ImportMissing from '~/components/nodes/ImportMissing.vue'

const props = defineProps<{ id: string; data: any }>()
const { t } = useI18n()
const summary = computed(() => props.data?.flowName?.trim() || t('runFlowNode.chooseFlow'))
</script>

<template>
  <div class="node node-ctl">
    <Handle id="seq-in" type="target" :position="Position.Left" class="handle-seq" />
    <div class="node-title">
      <PlayCircle :size="13" class="node-icon" />
      {{ t('runFlowNode.title') }}
    </div>
    <div class="node-body muted">{{ summary }}</div>
    <ImportMissing :missing="data.importMissing" compact />
    <Handle id="seq-out" type="source" :position="Position.Right" class="handle-seq" />
  </div>
</template>

<style scoped>
.node-ctl { --node-accent: #c084fc; min-width: 170px; }
.node-icon { color: var(--node-accent); }
.node-body { max-width: 220px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.handle-seq { background: var(--node-accent) !important; }
</style>
