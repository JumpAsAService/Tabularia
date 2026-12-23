<script setup lang="ts">
// The engines a flow's file asks for that this installation does not offer, and the ones it runs on instead: in the
// import's window and beside a file followed on Git.
import { AlertTriangle } from 'lucide-vue-next'
import { usePreferredEngine } from '~/composables/useEngine'
import type { EngineReplaced } from '~/composables/useFlows'

defineProps<{ engines: EngineReplaced[] }>()
const { engineCatalog, loadCatalog } = usePreferredEngine()
loadCatalog()
const label = (id: string) => engineCatalog.value.find((e) => e.id === id)?.label ?? id
const key = (e: EngineReplaced) => (!e.production ? 'development' : e.used ? 'production' : 'productionNone')
</script>

<template>
  <ul v-if="engines.length" class="er" data-testid="engines-replaced">
    <li v-for="e in engines" :key="String(e.production)">
      <AlertTriangle :size="12" aria-hidden="true" />
      <span>{{ $t(`engineReplaced.${key(e)}`, { asked: label(e.asked), used: label(e.used) }) }}</span>
    </li>
  </ul>
</template>

<style scoped>
.er { list-style: none; margin: 4px 0 0; padding: 0; display: grid; gap: 3px; font-size: 12px; }
.er li { display: flex; gap: 5px; align-items: baseline; }
.er :deep(svg) { flex: none; color: var(--warning); transform: translateY(2px); }
</style>
