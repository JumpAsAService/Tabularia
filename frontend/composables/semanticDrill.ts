// The rows of an answer when a value opens or closes (components/semantic/SmAnswerTable.vue): its rows come out from under it as
// one sheet, joined to the ones below, which it pushes to their place; closing, the other way and quicker. Pure: where each row
// goes from and to, and how far the table is scrolled for the row under the hand to stay there. The table reads the page and
// plays it.

export const OPEN_MS = 200
export const CLOSE_MS = 150

export interface RowsView { top: number, bottom: number }
/** A row where it is seen; `under` is the row it was opened under. One still on its way has how far it is `off` its
 *  place, and how much of its top is `cut`. */
export interface RowSpot { key: string, y: number, high: number, under: string | null, off?: number, cut?: number }
/** Where a row starts and ends, seen from the place it has now (for one that goes, the place it had); `fade` 1 comes, -1 goes,
 *  0 was there and stays. `cut`: how much of its top is hidden, from and to, while it is still behind the row it comes from. */
export interface RowMove { y0: number, y1: number, fade: 1 | -1 | 0, cut?: [number, number] }

export const rowSeen = (r: Pick<RowSpot, 'y' | 'high'>, view: RowsView) => r.y + r.high > view.top && r.y < view.bottom

/** The rows of `list` that `other` does not have, by the row they follow that it has. */
function groupsOf(list: RowSpot[], other: Map<string, RowSpot>) {
  const out = new Map<string, RowSpot[]>()
  let after = ''
  for (const r of list) {
    if (other.has(r.key)) after = r.key
    else out.set(after, [...(out.get(after) ?? []), r])
  }
  return out
}

/** The move of every row that has one, from the places `was` to the places `is`. Only what is seen moves, and never further than
 *  the table shows: under a value with a thousand rows the ones below leave by the bottom edge, they do not fly. `going` is where
 *  the rows that were on their way out are: opened again, they turn back from there. */
export function rowMoves(was: RowSpot[], is: RowSpot[], view: RowsView, going = new Map<string, number>()): Map<string, RowMove> {
  const out = new Map<string, RowMove>()
  const before = new Map(was.map((r) => [r.key, r]))
  const goes = groupsOf(was, new Map(is.map((r) => [r.key, r])))
  const comes = groupsOf(is, before)
  const within = (by: number) => Math.max(view.top - view.bottom, Math.min(view.bottom - view.top, by))
  /** how far a group under `line` slides: the height of its rows, up to the last one the table shows. More rows of the answer
   *  itself come from under none. */
  const reach = (g: RowSpot[], line: number) => {
    let far = 0
    for (const r of g) if (r.under !== null && line + far < view.bottom) far += r.high
    return far
  }
  let by: number | null = null
  for (const r of is) {
    const old = before.get(r.key)
    if (!old) continue
    const real = old.y - r.y
    // how far its place has gone, whatever it had left to go
    const shift = real - (old.off ?? 0)
    const there = rowSeen(r, view)
    const wasThere = rowSeen(old, view)
    // a row that comes in or goes out of sight keeps to the ones above it, that are seen
    if (by === null || (there && wasThere)) by = shift
    if (there || wasThere) {
      const move: RowMove = there ? { y0: wasThere ? real : within(by), y1: 0, fade: 0 } : { y0: real, y1: shift - within(by), fade: 0 }
      // still behind the row it comes from, which may move too
      const from = out.get(r.under ?? '')
      if ((old.cut ?? 0) > 0) move.cut = [old.cut!, old.cut! + move.y0 - move.y1 - (from ? from.y0 - from.y1 : 0)]
      if (Math.abs(move.y0 - move.y1) >= 1) out.set(r.key, move)
    }
    const gone = goes.get(r.key)
    const come = comes.get(r.key)
    const seenBy = by + (old.off ?? 0)
    if (gone) {
      const line = old.y + old.high
      // all that is seen of them goes: less, of those that were still on their way in
      const far = gone[0]!.under === null ? 0 : Math.max(0, ...gone.filter((g) => rowSeen(g, view)).map((g) => g.y + g.high - line))
      for (const g of gone) if (rowSeen(g, view)) out.set(g.key, { y0: 0, y1: within(-by) - far, fade: -1, cut: [line - g.y, line - g.y + far] })
      by += far
    }
    if (come) {
      const line = r.y + r.high
      const far = reach(come, line)
      const from = going.has(come[0]!.key) ? going.get(come[0]!.key)! - come[0]!.y : within(seenBy) - far
      for (const c of come) if (rowSeen(c, view)) out.set(c.key, { y0: from, y1: 0, fade: 1, cut: [line + within(seenBy) - c.y - from, line - c.y] })
      by -= far
    }
  }
  return out
}

/** What lacks under the `content` for a table with `room` for so much of it to be scrolled down to `to`: rows closed at its end
 *  would else drag the one just pressed from under the pointer. */
export const roomLent = (to: number, room: number, content: number): number => (to > 0 ? Math.max(0, to + room - content) : 0)
