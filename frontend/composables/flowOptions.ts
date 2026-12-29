// The flow's own options, kept in its definition («options»). Absent when there is nothing to say:
// a flow without any is written exactly as before them.
import { engineFamily } from '~/composables/useClickhouseServers'

export interface FlowOptions {
  saveMemory: boolean
  /** keys this version does not know: written back as they were read */
  others: Record<string, unknown>
}

export function readFlowOptions(definition: { options?: unknown } | null | undefined): FlowOptions {
  const options = definition?.options
  if (!options || typeof options !== 'object' || Array.isArray(options)) return { saveMemory: false, others: {} }
  const { save_memory, ...others } = options as Record<string, unknown>
  return { saveMemory: save_memory === true, others }
}

export function writeFlowOptions({ saveMemory, others }: FlowOptions): Record<string, unknown> | undefined {
  const options = { ...others, ...(saveMemory ? { save_memory: true } : {}) }
  return Object.keys(options).length ? options : undefined
}

const WITHOUT_SAVE_MEMORY = ['chdb', 'bigquery']
/** Whether a run on this engine is the same with «save memory» as without. */
export const ignoresSaveMemory = (engine: string) => WITHOUT_SAVE_MEMORY.includes(engineFamily(engine))
