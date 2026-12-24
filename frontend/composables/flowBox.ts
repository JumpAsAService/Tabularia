// The size of a box whose size is the person's own (a loop, a note), as it is saved with the flow.
//
// What the canvas has measured, once it has: a box being resized is written there first. Before that,
// the size the flow came with: a flow just opened was read as if its boxes had the size of a new one,
// and a moment later, measured, as changed («not saved», with nobody having touched it).
const NEW_BOX: Record<string, readonly [number, number]> = { foreach: [460, 280], comment: [220, 120] }

export interface SizedNode { type?: string; dimensions?: { width: number; height: number }; style?: unknown }

/** Whole pixels, as the browser measures them; null for a node that takes the size of what it says. */
export function boxStyle(n: SizedNode): { width: string; height: string } | null {
  const first = NEW_BOX[n.type ?? '']
  if (!first) return null
  const came = (n.style && typeof n.style === 'object' ? n.style : {}) as { width?: unknown; height?: unknown }
  const px = (seen: number | undefined, written: unknown, start: number) => `${Math.round(seen || parseFloat(String(written ?? '')) || start)}px`
  return { width: px(n.dimensions?.width, came.width, first[0]), height: px(n.dimensions?.height, came.height, first[1]) }
}
