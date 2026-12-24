// The code shown while Monaco loads (components/ui/CodeGhost.vue) and what is done with it
// before the editor takes its place: where it was scrolled, what was selected, whether it had
// the focus. All of that goes on in the editor.

export interface GhostSpot { lineNumber: number; column: number }

export interface GhostState {
  top: number
  left: number
  focused: boolean
  /** null = nothing selected */
  selection: { from: GhostSpot; to: GhostSpot } | null
}

/** The part of an editor this needs (monaco.editor.IStandaloneCodeEditor). */
export interface GhostTarget {
  setSelection: (s: { selectionStartLineNumber: number; selectionStartColumn: number; positionLineNumber: number; positionColumn: number }) => void
  setScrollPosition: (p: { scrollTop: number; scrollLeft: number }) => void
  focus: () => void
}

export function handOverGhost(editor: GhostTarget, was: GhostState | undefined) {
  if (!was) return
  const s = was.selection
  if (s) {
    editor.setSelection({
      selectionStartLineNumber: s.from.lineNumber, selectionStartColumn: s.from.column,
      positionLineNumber: s.to.lineNumber, positionColumn: s.to.column,
    })
  }
  if (was.top || was.left) editor.setScrollPosition({ scrollTop: was.top, scrollLeft: was.left })
  if (was.focused) editor.focus()
}

/** The text a selection covers, of the code it was made in; '' when nothing is selected. */
export function ghostSelectedText(text: string, selection: GhostState['selection'] | undefined): string {
  if (!selection) return ''
  const starts = [0]
  for (const m of text.matchAll(/\r\n|\r|\n/g)) starts.push(m.index + m[0].length)
  const at = (s: GhostSpot) => (starts[s.lineNumber - 1] ?? text.length) + s.column - 1
  const [from, to] = [at(selection.from), at(selection.to)].sort((a, b) => a - b)
  return text.slice(from, to)
}

/** Ctrl/Cmd+Enter on the code, before there is an editor: what it runs, the selection or all
 *  of it. null for any other key. */
export function ghostRun(
  e: Pick<KeyboardEvent, 'key' | 'ctrlKey' | 'metaKey' | 'preventDefault'>,
  text: string, selection: GhostState['selection'] | undefined,
): string | null {
  if (e.key !== 'Enter' || !(e.ctrlKey || e.metaKey)) return null
  e.preventDefault()
  return ghostSelectedText(text, selection) || text
}

// from the code shown while the editor's component travels to the one shown inside it
let carried: GhostState | undefined
export const carryGhost = (was: GhostState | undefined) => { carried = was }
export const takeGhost = () => { const was = carried; carried = undefined; return was }

/** The columns a wrapped line's next rows start at: as Monaco, under its own indent. */
export function ghostHang(line: string, tabSize: number): number {
  let columns = 0
  for (const c of line) {
    if (c === ' ') columns++
    else if (c === '\t') columns += tabSize - (columns % tabSize)
    else break
  }
  return columns
}

/** A line cut where the editor may wrap it: after a space, a closing bracket or a sign of
 * punctuation, before an opening bracket. */
export function ghostParts(line: string): string[] {
  return line.split(/(?<=[ \t})\]?|/&.,;])|(?=[([{+])/)
}

/** The font and line height Monaco takes by itself on this system (our editors set 13px only). */
export function ghostFont(userAgent: string): { fontFamily: string; lineHeight: string } {
  if (userAgent.includes('Macintosh')) return { fontFamily: 'Menlo, Monaco, "Courier New", monospace', lineHeight: '20px' }
  const fontFamily = userAgent.includes('Windows') ? 'Consolas, "Courier New", monospace' : '"Droid Sans Mono", "monospace", monospace'
  return { fontFamily, lineHeight: '18px' }
}

/** Lines drawn at most: a longer file shows its head until the editor is there. */
export const GHOST_LINES = 1500

export function ghostLines(text: string): string[] {
  return text.split(/\r\n|\r|\n/, GHOST_LINES)
}
