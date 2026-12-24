// Where the view of the canvas has to be for something to be seen, and how long going there takes.
// Pure; what moves it is useCanvasCamera.ts.
export interface CameraView { x: number; y: number; zoom: number }
export interface CameraBox { x: number; y: number; width: number; height: number }
export interface CameraPane { width: number; height: number }

/** A canvas narrower than this has no room for the strip of a run between the zoom buttons and the minimap: it lies over the minimap. */
const STRIP_NEEDS = 600
export const stripAbove = (pane: CameraPane) => pane.width > 0 && pane.width < STRIP_NEEDS
/** The foot of the pane that strip takes: nothing is «in sight» under it. */
export const stripFoot = (pane: CameraPane) => (stripAbove(pane) ? 180 : 52)

/** Whole on the pane, `margin` pixels from its sides at least; what is larger than the pane is in sight when its middle is. */
export function boxInView(box: CameraBox, view: CameraView, pane: CameraPane, margin = 8): boolean {
  const on = (from: number, size: number, room: number) => (size > room - 2 * margin
    ? from <= room / 2 && from + size >= room / 2
    : from >= margin && from + size <= room - margin)
  return on(box.x * view.zoom + view.x, box.width * view.zoom, pane.width) && on(box.y * view.zoom + view.y, box.height * view.zoom, pane.height)
}

/** The view with the middle of `box` at this share of the pane's width and height. */
export function viewOn(box: CameraBox, pane: CameraPane, zoom: number, at = { x: 0.5, y: 0.5 }): CameraView {
  return { x: pane.width * at.x - (box.x + box.width / 2) * zoom, y: pane.height * at.y - (box.y + box.height / 2) * zoom, zoom }
}

/** The zoom a node is worked on at: `near`, or the one there is when it is nearer already; a box
    that would not fit (a loop) is taken whole. */
export function nearZoom(box: CameraBox, pane: CameraPane, now: number, near: number): number {
  const whole = Math.min((pane.width - 64) / box.width, (pane.height - 64) / box.height)
  return Math.max(0.2, Math.min(whole, Math.max(now, near)))
}

/** How far a point in the middle travels over the screen, in panes. */
export function viewsApart(a: CameraView, b: CameraView, pane: CameraPane): number {
  const mid = (v: CameraView) => ({ x: (pane.width / 2 - v.x) / v.zoom, y: (pane.height / 2 - v.y) / v.zoom })
  const p = mid(a), q = mid(b), zoom = Math.min(a.zoom, b.zoom)
  return Math.hypot((p.x - q.x) * zoom / pane.width, (p.y - q.y) * zoom / pane.height)
}
/** A step beside takes `FOLLOW_MS`; the other end of a long flow a little more, never a wait. */
export const FOLLOW_MS = 450
export function followMs(apart: number): number { return Math.round(Math.min(720, FOLLOW_MS + Math.max(0, apart - 0.8) * 130)) }

/** Which side of the pane the box is beyond, for an arrow that points at it: degrees, 0 to the right. */
export function wayTo(box: CameraBox, view: CameraView, pane: CameraPane): number {
  const x = (box.x + box.width / 2) * view.zoom + view.x - pane.width / 2
  const y = (box.y + box.height / 2) * view.zoom + view.y - pane.height / 2
  return Math.round(Math.atan2(y, x) * 180 / Math.PI)
}
