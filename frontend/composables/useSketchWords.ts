// What a node of the assistant's says before it is there: the icon, the name and the line of the node
// it is about to be (components/nodes/OperationNode.vue, OutputNode.vue, SourceNode.vue, ModelNode.vue).
import type { Component } from 'vue'
import { useI18n } from 'vue-i18n'
import { HardDriveDownload, Sparkles } from 'lucide-vue-next'
import type { Sketch } from '~/composables/assistantDraft'
import { MODEL_COLOR, modelCodeTitle, modelNameKey, modelOf, modelSummary } from '~/composables/modelCatalog'
import { modelIconOf } from '~/composables/modelIcons'
import { opSummary } from '~/composables/opSummary'
import { useFormat } from '~/composables/useFormat'
import { SOURCE_META, opMeta } from '~/composables/useOpIcons'

export interface SketchWords { icon: Component; color: string; title: string; body: string; foot?: string; mono?: boolean }

export function useSketchWords(datasource: (id: number) => { name: string; rows?: number | null } | undefined) {
  const { t, te } = useI18n()
  const fmt = useFormat()
  return (s: Sketch): SketchWords => {
    if (s.kind === 'output') return { icon: HardDriveDownload, color: '#fbbf24', title: t('outputNode.titleDatasource'), body: t('outputNode.datasourceSummary', { name: s.name ?? '' }) }
    if (s.kind === 'source') {
      const ds = s.datasource === undefined ? undefined : datasource(s.datasource)
      return { icon: SOURCE_META.icon, color: 'var(--accent-2)', title: t('sourceNode.title'), body: ds?.name ?? '…', foot: ds?.rows != null ? t('sourceNode.rowsCount', { n: fmt.count(ds.rows) }, ds.rows) : undefined }
    }
    if (s.op === 'model_predict') return { icon: Sparkles, color: MODEL_COLOR, title: t('models.predict.title'), body: String(s.params.registeredModel ?? '') }
    const model = s.op.startsWith('model_') ? modelOf(s.op.slice('model_'.length)) : null
    if (model) {
      const unit = (u: string) => (te(`models.node.units.${u}`) ? t(`models.node.units.${u}`) : u)
      return { icon: modelIconOf(model.id), color: MODEL_COLOR, title: modelCodeTitle(model.id, s.params) ?? t(modelNameKey(model.id)), body: modelSummary(model.id, s.params, undefined, { unit }) || t('models.node.setIt') }
    }
    const meta = opMeta(s.op)
    const head = { icon: meta.icon, color: meta.color, title: (meta.label !== s.op ? t(meta.label) : s.op) || t('operationNode.operationFallback') }
    if (s.op === 'join') return { ...head, body: t('operationNode.joinLabel', { how: s.params.how || 'inner' }) }
    if (s.op === 'union') return { ...head, body: t(s.params.strategy === 'strict' ? 'operationNode.unionStrict' : 'operationNode.unionAlign') }
    const n = Object.keys(s.params).length
    const summary = opSummary(s.op, s.params)
    return summary ? { ...head, body: summary, mono: true } : { ...head, body: t('operationNode.paramCount', { n }, n) }
  }
}
