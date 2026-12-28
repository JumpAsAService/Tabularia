// The kind of a join as two circles (components/ui/JoinCircles.vue): which of the three areas each
// kind keeps, and which kind a click on an area gives. The engine has no join that keeps only the
// right side's own rows, or both sides' without the shared ones: a click that would ask for one
// goes to the nearest there is, or does nothing. `semi` and `cross` are not a set of areas: they
// have a button each.

export type JoinHow = 'inner' | 'left' | 'right' | 'full' | 'semi' | 'anti' | 'cross'
export type JoinArea = 'left' | 'both' | 'right'
export const JOIN_AREAS: JoinArea[] = ['left', 'both', 'right']

const KEEPS: Record<JoinHow, JoinArea[]> = {
  inner: ['both'],
  left: ['left', 'both'],
  right: ['both', 'right'],
  full: ['left', 'both', 'right'],
  anti: ['left'],
  semi: ['both'],
  cross: [],
}

/** The kind the node runs with: a choice nobody made is an inner join, as in the engine. */
export const joinHow = (choice: unknown): JoinHow => (Object.hasOwn(KEEPS, String(choice)) ? (choice as JoinHow) : 'inner')

export const joinKeeps = (how: JoinHow, area: JoinArea): boolean => KEEPS[how].includes(area)

/** What a click on `area` makes of `how`; the same kind when there is nothing it could give. */
export function joinAfter(how: JoinHow, area: JoinArea): JoinHow {
  if (how === 'cross' || (how === 'semi' && area === 'both')) return area === 'both' ? 'inner' : area
  const on = new Set(KEEPS[how])
  if (!on.delete(area)) on.add(area)
  // the right side's own rows come only with the shared ones
  if (area === 'right' && on.has('right')) on.add('both')
  const wanted = JOIN_AREAS.filter((a) => on.has(a)).join()
  const found = (['inner', 'left', 'right', 'full', 'anti'] as JoinHow[]).find((h) => KEEPS[h].join() === wanted)
  return found ?? how
}

/** The words everybody looks for: the same in every language. */
export const JOIN_NAMES: Record<JoinHow, string> = {
  inner: 'Inner join', left: 'Left join', right: 'Right join', full: 'Full join', semi: 'Semi join', anti: 'Anti join', cross: 'Cross join',
}
