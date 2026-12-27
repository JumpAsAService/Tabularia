// What a join and a write mode do to the rows, as small tables: the figure under the choice
// (components/ui/ChoiceFigure.vue) draws these and decides nothing. They say what the engine does,
// over rows that tell every choice from the others (tests/choice-figure.test.mjs).

export type FigureJoin = 'inner' | 'left' | 'right' | 'full' | 'semi' | 'anti' | 'cross'
export type FigureWrite = 'append' | 'replace' | 'delete_insert'
export interface FigureRow { key: number; text: string }

/** Two keys in common, one of its own on each side. */
export const FIGURE_LEFT: FigureRow[] = [{ key: 1, text: 'Ada' }, { key: 2, text: 'Bea' }, { key: 3, text: 'Ugo' }]
export const FIGURE_RIGHT: FigureRow[] = [{ key: 2, text: 'Roma' }, { key: 3, text: 'Bari' }, { key: 4, text: 'Pisa' }]

/** What stays: the pairs (whole, their left half, not at all), and the rows with no match. */
const JOINS: Record<Exclude<FigureJoin, 'cross'>, { pair: 'whole' | 'left' | 'none'; left: boolean; right: boolean }> = {
  inner: { pair: 'whole', left: false, right: false },
  left: { pair: 'whole', left: true, right: false },
  right: { pair: 'whole', left: false, right: true },
  full: { pair: 'whole', left: true, right: true },
  semi: { pair: 'left', left: false, right: false },
  anti: { pair: 'none', left: true, right: false },
}

/** One key, on a line of its own. `left` and `right`: that side's half, kept or not; undefined if
    that side has no such key, and then `empty` says whether an empty cell stands in its place. */
export interface JoinLine { key: number; left?: { text: string; kept: boolean }; right?: { text: string; kept: boolean }; empty: boolean }

export const figureJoin = (choice: unknown): FigureJoin =>
  choice === 'cross' || Object.hasOwn(JOINS, String(choice)) ? (choice as FigureJoin) : 'inner'

/** The lines of every join but the cross one, which has no key to put them side by side. */
export function joinLines(how: Exclude<FigureJoin, 'cross'>): JoinLine[] {
  const what = JOINS[how]
  const keys = [...new Set([...FIGURE_LEFT, ...FIGURE_RIGHT].map((r) => r.key))]
  return keys.map((key) => {
    const l = FIGURE_LEFT.find((r) => r.key === key)
    const r = FIGURE_RIGHT.find((x) => x.key === key)
    const pair = !!l && !!r
    const left = l && { text: l.text, kept: pair ? what.pair !== 'none' : what.left }
    const right = r && { text: r.text, kept: pair ? what.pair === 'whole' : what.right }
    // semi and anti have no columns of the right side at all: nothing to leave empty
    return { key, left, right, empty: !pair && !!(left ?? right)!.kept && what.pair === 'whole' }
  })
}
export const joinCount = (how: FigureJoin) =>
  how === 'cross' ? FIGURE_LEFT.length * FIGURE_RIGHT.length : joinLines(how).filter((l) => l.left?.kept || l.right?.kept).length

/** A table with three rows, and two that arrive: one with a key that is there already, one new. */
export const FIGURE_TABLE: (FigureRow & { n: number })[] = [{ key: 1, text: 'Ada', n: 40 }, { key: 2, text: 'Bea', n: 25 }, { key: 3, text: 'Ugo', n: 60 }]
export const FIGURE_COMING: (FigureRow & { n: number })[] = [{ key: 2, text: 'Bea', n: 90 }, { key: 4, text: 'Leo', n: 15 }]

export const figureWrite = (choice: unknown): FigureWrite => (choice === 'append' || choice === 'delete_insert' ? choice : 'replace')

/** The rows of the table the write takes out; then all the ones that arrive go in, in every mode. */
export function writeRemoves(mode: FigureWrite): number[] {
  if (mode === 'append') return []
  if (mode === 'replace') return FIGURE_TABLE.map((r) => r.key)
  return FIGURE_TABLE.filter((r) => FIGURE_COMING.some((c) => c.key === r.key)).map((r) => r.key)
}
export const writeCount = (mode: FigureWrite) => FIGURE_TABLE.length - writeRemoves(mode).length + FIGURE_COMING.length

/** How the count is made, where there is something to count: «3 − 1 + 2». */
export function figureSum(kind: 'join' | 'write', choice: unknown): string {
  if (kind === 'join') return figureJoin(choice) === 'cross' ? `${FIGURE_LEFT.length} × ${FIGURE_RIGHT.length}` : ''
  const out = writeRemoves(figureWrite(choice)).length
  return `${FIGURE_TABLE.length}${out ? ` − ${out}` : ''} + ${FIGURE_COMING.length}`
}
