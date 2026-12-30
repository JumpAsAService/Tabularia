// The memory of the workers' pods, as Administration → Workers shows and takes it: GiB with at
// most two decimals, typed with a dot or a comma. The gateway counts in bytes.
import type { WorkerGroup } from './useWorkers'

const GIB = 1024 ** 3

/** What is typed, in bytes; null when it is not a number above zero. */
export function gibToBytes(text: string): number | null {
  const s = text.trim().replace(',', '.')
  if (!/^\d+(\.\d+)?$/.test(s)) return null
  const n = Math.round(Number(s) * GIB)
  return n > 0 ? n : null
}

/** The bounds in GiB as they can be typed: rounded inwards, so that what is shown is accepted. */
export const boundsInGib = (floor: number, ceiling: number) => ({
  floor: Math.ceil((floor / GIB) * 100) / 100,
  ceiling: Math.floor((ceiling / GIB) * 100) / 100,
})

/** The memory each pod of a kind is meant to have: the panel's or the chart's; null without a limit. */
export const memoryTarget = (g: WorkerGroup) => g.memory?.value ?? g.memory?.chart ?? null

/** The most pods of a kind there can be at once. */
function mostPods(g: WorkerGroup): number | null {
  return g.scaling.autoscaler ? g.scaling.max : g.scaling.replicas
}

/**
 * The memory all the workers may take together, with what is typed and not yet saved; null when
 * a kind does not say its own. `ours`: some of it comes from the panel, not from the chart.
 */
export function memoryTogether(
  groups: WorkerGroup[],
  typed: Record<string, { pods?: number | null, bytes?: number | null }> = {},
): { total: number, ours: boolean } | null {
  let total = 0
  let ours = false
  for (const g of groups) {
    const draft = typed[g.kind] ?? {}
    const limits = g.workers.map((w) => w.memory_limit ?? 0)
    // the maintenance worker has no field: what it runs with counts
    const each = draft.bytes ?? memoryTarget(g) ?? (limits.length ? Math.max(...limits) : 0)
    const pods = draft.pods ?? mostPods(g)
    if (!each || pods == null) {
      if (g.kind === 'maintenance') continue
      return null
    }
    total += each * pods
    ours ||= draft.bytes != null || draft.pods != null || g.memory?.value != null || g.scaling.saved
  }
  return { total, ours }
}

/** A live worker has not the memory it is meant to have yet (a MiB of tolerance: the kernel rounds). */
export function memoryAdjusting(g: WorkerGroup): boolean {
  const target = g.memory?.resizable ? memoryTarget(g) : null
  return target != null && g.workers.some((w) => w.memory_limit != null && Math.abs(w.memory_limit - target) > 1024 ** 2)
}
