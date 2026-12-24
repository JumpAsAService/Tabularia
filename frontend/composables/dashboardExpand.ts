// A tile grows to fill the window from its own place, and goes back to it (components/dashboard/
// TileExpand.vue). The panel is laid out at its final size from the start, so a chart is drawn once;
// only a transform and a clip move: one scale for both sides, so nothing is ever stretched, and what
// is beyond the tile's shape is clipped away until the panel is there. The two share their top left
// corner, so the title and the axis stay in sight while the rest opens to the right and downwards.

export interface Box { left: number; top: number; width: number; height: number }

export const GROW_MS = 220
export const SHRINK_MS = 150
/** room left to the panel's shadow once it is whole */
const SHADOW = 60

/** The two ends of the movement: `from` over the tile, `to` the panel in its place. */
export function growFrames(tile: Box, panel: Box, radius = 8) {
  const scale = Math.min(1, Math.max(tile.width / (panel.width || 1), tile.height / (panel.height || 1), 0.05))
  const px = (n: number) => `${Math.round(n * 100) / 100}px`
  // scaled about its centre, the panel's corner moves in by half of what it lost
  const dx = tile.left - (panel.left + (panel.width * (1 - scale)) / 2)
  const dy = tile.top - (panel.top + (panel.height * (1 - scale)) / 2)
  const cropX = Math.max(0, panel.width - tile.width / scale)
  const cropY = Math.max(0, panel.height - tile.height / scale)
  return {
    from: { transform: `translate(${px(dx)}, ${px(dy)}) scale(${Math.round(scale * 10000) / 10000})`, clipPath: `inset(0px ${px(cropX)} ${px(cropY)} 0px round ${px(radius / scale)})` },
    to: { transform: 'translate(0px, 0px) scale(1)', clipPath: `inset(${px(-SHADOW)} ${px(-SHADOW)} round ${px(radius)})` },
  }
}

/** The key that grows the tile under the pointer or the focus: a plain «e», and not while writing,
 *  in a list, in a dialog, or after another handler took it (as «g» then «e», to Explore). */
export function asksToGrow(e: {
  key: string; ctrlKey?: boolean; metaKey?: boolean; altKey?: boolean; repeat?: boolean; defaultPrevented?: boolean
  target?: any
}): boolean {
  if (e.key.toLowerCase() !== 'e' || e.ctrlKey || e.metaKey || e.altKey || e.repeat || e.defaultPrevented) return false
  return !e.target?.closest?.('input, textarea, select, [contenteditable="true"], [role="combobox"], [role="listbox"], [role="dialog"]')
}
