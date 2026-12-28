// The wells of a semantic question under the hand (components/semantic/SemanticQuestionPicker.vue): where a chip in the air would
// land, the question once it is let go, and which filter is which. Pure: the page only draws it.
import { insertionSlot } from '~/composables/viewerColumns'
import { placeField, type PanelArea, type PanelFilter, type PanelQuestion } from '~/composables/semanticDesign'

export interface ChipRect { left: number, right: number, top: number, bottom: number }
/** `at`: the place among the chips. `after`: the pointer is past the last chip of a line, so the mark goes after the chip
 *  before the place and not at the start of the next line. */
export interface ChipSlot { at: number, after: boolean }

/** The place the pointer is over. The chips go on more lines: the line is found first, then the place on it. */
export function chipSlot(rects: ChipRect[], x: number, y: number): ChipSlot {
  if (!rects.length) return { at: 0, after: false }
  const lines: { from: number, to: number, bottom: number }[] = []
  rects.forEach((r, i) => {
    const line = lines[lines.length - 1]
    // a new line starts below the middle of the one before (chips of different heights share a line)
    if (!line || r.top >= (rects[line.from].top + rects[line.from].bottom) / 2) lines.push({ from: i, to: i + 1, bottom: r.bottom })
    else { line.to = i + 1; line.bottom = Math.max(line.bottom, r.bottom) }
  })
  // between two lines the nearer one
  const n = lines.findIndex((l, i) => i === lines.length - 1 || y < (l.bottom + rects[lines[i + 1].from].top) / 2)
  const line = lines[n]
  const at = line.from + insertionSlot(rects.slice(line.from, line.to), x)
  return { at, after: at === line.to }
}

/** Whether letting `name` go at `at` changes nothing: it is there already. */
export function sameSlot(q: PanelQuestion, area: PanelArea, name: string, at: number): boolean {
  const is = q[area].indexOf(name)
  return is >= 0 && (at === is || at === is + 1)
}

/** The question with `name` let go on a well, before the chip that is at `at` now; the same one when nothing changes. */
export function wellDrop(q: PanelQuestion, area: PanelArea, name: string, at: number): PanelQuestion {
  if (sameSlot(q, area, name, at)) return q
  const is = q[area].indexOf(name)
  // placeField takes the name away first: what comes after it is one place back
  return placeField(q, area, name, is >= 0 && is < at ? at - 1 : at)
}

const alike = (a: PanelFilter, b: PanelFilter) => a.attribute === b.attribute && a.op === b.op && a.text === b.text && (a.to ?? '') === (b.to ?? '')

/** The keys of the filters after a change. A filter has no name of its own, and the question is kept elsewhere (a report's
 *  dataset), so its key stays out of it. As many as before: one was written in, each keeps its own. More or fewer: the same
 *  filters keep theirs, by identity and then by what they say, and the others take a new one. */
export function filterKeys(was: PanelFilter[], keys: number[], now: PanelFilter[], fresh: () => number): number[] {
  if (now.length === was.length) return keys
  const left = was.map((f, i) => ({ f, key: keys[i] }))
  const out: (number | undefined)[] = now.map(() => undefined)
  for (const same of [(a: PanelFilter, b: PanelFilter) => a === b, alike]) {
    now.forEach((f, i) => {
      if (out[i] !== undefined) return
      const j = left.findIndex((l) => same(l.f, f))
      if (j >= 0) out[i] = left.splice(j, 1)[0].key
    })
  }
  return out.map((k) => k ?? fresh())
}
