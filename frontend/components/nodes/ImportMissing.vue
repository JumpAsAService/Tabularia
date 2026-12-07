<script setup lang="ts">
// The warning of a node that came with an imported flow and still lacks what it refers to:
// «Fix: the datasource «orders» (Sample › Private tables) is not in this installation: choose
// one». It goes when an object is chosen in the node's panel (FlowEditor.patchSelected).
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { AlertTriangle } from 'lucide-vue-next'
import type { ImportMissing } from '~/composables/useFlows'

const props = defineProps<{ missing?: ImportMissing | null; compact?: boolean }>()
const { t } = useI18n()

const text = computed(() => {
  const m = props.missing
  if (!m) return ''
  if (m.kind === 'upload') return t('flowImport.missingUpload', { name: m.filename ?? '' })
  const label = t(`flowImport.kindThe_${m.kind}`)
  const where = m.folder?.length ? ` (${m.folder.join(' › ')})` : ''
  return t('flowImport.missingRef', { kind: label, name: `«${m.name ?? ''}»${where}` }) + (m.note ? ` ${m.note}` : '')
})
</script>

<template>
  <div v-if="missing" class="import-missing" :class="{ compact }" role="status">
    <AlertTriangle :size="compact ? 11 : 13" aria-hidden="true" />
    <span>{{ text }}</span>
  </div>
</template>

<style scoped>
.import-missing {
  display: flex; align-items: flex-start; gap: 6px; margin-top: 4px; padding: 5px 7px;
  border-radius: 6px; font-size: 12px; line-height: 1.35; white-space: normal;
  color: var(--warning); background: color-mix(in srgb, var(--warning) 12%, transparent);
  border: 1px solid color-mix(in srgb, var(--warning) 35%, transparent);
}
.import-missing svg { flex: none; margin-top: 1px; }
/* on a node's card: the sentence wraps instead of widening the card over its neighbours */
.import-missing.compact { font-size: 11px; padding: 3px 6px; max-width: 15rem; }
</style>
