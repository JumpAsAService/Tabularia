// The lines a node dragged on the canvas falls into: its top or its middle on those of the nodes of its
// row, its left side or its middle on those of its column, and one step of the chain (`FLOW_STEP_X`) from
// the node beside it, the place a step put in by itself would take. Pure: boxes in, the place and the
// lines to draw out. Who reads the canvas and writes the place is useFlowGuides.ts.
import { FLOW_STEP_X } from '~/composables/flowChain'

export interface GuideBox { x: number; y: number; width: number; height: number }
export interface GuideLine { x1: number; y1: number; x2: number; y2: number }
export interface GuideFit {
  /** how far the box goes to be in line: never more than the reach */
  dx: number
  dy: number
  /** along the row and along the column it has fallen in, from the nearest node on each side */
  row: GuideLine | null
  column: GuideLine | null
  /** one step of the chain, between it and the node beside it, drawn under the two */
  step: GuideLine | null
}

/** On the screen. A magnet that takes from further on is felt as a hand that slips. */
export const GUIDE_REACH = 8
/** The reach on the canvas: the same on the screen at every zoom, but from far off a node must still be able to stand near a line. */
export const guideReach = (zoom: number) => Math.min(14, GUIDE_REACH / zoom)

const BEYOND = 12 // how far a line goes past the nodes it joins
const UNDER = 10

interface Pull { by: number; far: number; draw: (dx: number, dy: number) => Partial<GuideFit> }

/** Of the lines within reach the nearest; of two as near, the one of the nearer node. */
function strongest(pulls: Pull[], reach: number): Pull | null {
  let best: Pull | null = null
  let least = Infinity
  for (const p of pulls) {
    const weight = Math.abs(p.by) + Math.min(2, p.far / 600)
    if (Math.abs(p.by) <= reach && weight < least) { best = p; least = weight }
  }
  return best
}
/** From the nearest node on one side of the box to the nearest on the other, and a little further. */
function span(from: number, to: number, on: { a: number; b: number }[]): [number, number] {
  const before = on.filter((o) => o.b <= from).sort((p, q) => q.b - p.b)[0]
  const after = on.filter((o) => o.a >= to).sort((p, q) => p.a - q.a)[0]
  return [(before?.a ?? from) - BEYOND, (after?.b ?? to) + BEYOND]
}

/** Middles are for a neighbour of another size: two of nearly the same are in line by their sides, by their middles they would be off by a pixel or two. */
const apart = (a: number, b: number) => Math.abs(a - b) >= 8

/** The box as the hand has it, among the ones that stay still. */
export function guideFit(box: GuideBox, still: GuideBox[], reach: number): GuideFit {
  const right = box.x + box.width
  const bottom = box.y + box.height
  const rows: Pull[] = []
  const columns: Pull[] = []
  for (const o of still) {
    const gapX = Math.max(o.x - right, box.x - o.x - o.width)
    const gapY = Math.max(o.y - bottom, box.y - o.y - o.height)
    // beside it: they may stand in a row
    if (gapX > 0) {
      const line = (at: (b: GuideBox) => number) => (dx: number, dy: number): Partial<GuideFit> => {
        const y = at(box) + dy
        const [x1, x2] = span(box.x + dx, right + dx, still.filter((s) => Math.abs(at(s) - y) < 0.5).map((s) => ({ a: s.x, b: s.x + s.width })))
        return { row: { x1, y1: y, x2, y2: y } }
      }
      const top = (b: GuideBox) => b.y
      const middle = (b: GuideBox) => b.y + b.height / 2
      // the tops first: a node grows by a line when its rows come, and its middle goes with it
      rows.push({ by: top(o) - top(box), far: gapX, draw: line(top) })
      if (gapX < FLOW_STEP_X && apart(o.height, box.height)) rows.push({ by: middle(o) - middle(box), far: gapX + 300, draw: line(middle) })
    }
    // above or below it: a column
    if (gapY > 0) {
      const line = (at: (b: GuideBox) => number) => (dx: number, dy: number): Partial<GuideFit> => {
        const x = at(box) + dx
        const [y1, y2] = span(box.y + dy, bottom + dy, still.filter((s) => Math.abs(at(s) - x) < 0.5).map((s) => ({ a: s.y, b: s.y + s.height })))
        return { column: { x1: x, y1, x2: x, y2 } }
      }
      const left = (b: GuideBox) => b.x
      const middle = (b: GuideBox) => b.x + b.width / 2
      columns.push({ by: left(o) - left(box), far: gapY, draw: line(left) })
      if (gapY < FLOW_STEP_X && apart(o.width, box.width)) columns.push({ by: middle(o) - middle(box), far: gapY + 300, draw: line(middle) })
    } else {
      // in the same row: one step after it, or before it
      const [first, second] = o.x < box.x ? [o, box] : [box, o]
      const step = Math.max(FLOW_STEP_X, first.width + 60)
      const by = second.x - first.x - step
      columns.push({
        by: second === box ? -by : by,
        far: 0,
        draw: (dx, dy) => {
          const [a, b] = second === box ? [o.x + o.width, box.x + dx] : [right + dx, o.x]
          const y = Math.max(bottom + dy, o.y + o.height) + UNDER
          return { step: { x1: a, y1: y, x2: b, y2: y } }
        },
      })
    }
  }
  const row = strongest(rows, reach)
  const column = strongest(columns, reach)
  const [dx, dy] = [column?.by ?? 0, row?.by ?? 0]
  return { dx, dy, row: null, column: null, step: null, ...row?.draw(dx, dy), ...column?.draw(dx, dy) }
}
/** The one box around several nodes dragged together: they fall into line as one. */
export function guideAround(boxes: GuideBox[]): GuideBox | null {
  if (!boxes.length) return null
  const x = Math.min(...boxes.map((b) => b.x))
  const y = Math.min(...boxes.map((b) => b.y))
  return { x, y, width: Math.max(...boxes.map((b) => b.x + b.width)) - x, height: Math.max(...boxes.map((b) => b.y + b.height)) - y }
}
