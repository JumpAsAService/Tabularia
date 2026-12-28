// The path of an answer of a materialized semantic model (docs/specs/semantic-model-paths.md): the aggregate that could answer
// and the materialized table, and the one that was read. Pure: components/semantic/SmAnswerPath.vue draws it.
import type { SemanticAnswer } from '~/composables/useSemanticModels'

export type PathTable = NonNullable<SemanticAnswer['path']>[number]

/** What the tables are compared by: what each was weighed, when all were (that is why one was chosen), else their rows. */
export function sizesOf(path: PathTable[]): (number | null)[] {
  return path.every((p) => p.weight != null) ? path.map((p) => p.weight) : path.map((p) => p.rows)
}

const MIN_BAR = 0.02
/** How long the bar of `n` is beside the longest one, from 0 to 1, on a logarithmic scale: a dozen rows beside a million
 *  would not be seen on any other. Null for a number nobody knows. */
export function barOf(n: number | null, max: number | null): number | null {
  if (n == null || max == null) return null
  return Math.max(MIN_BAR, Math.log10(n + 1) / Math.log10(Math.max(1, max) + 1))
}

export interface PathSaid { key: 'instead' | 'insteadAbout' | 'lighter' | 'chosen' | 'alone', n?: number, all?: number, name?: string }

/** The point of it in one sentence, or null when it cannot be said truly. The tables' own rows are told; what is read of
 *  them only when the server estimated it for both (a file's weight is a cost, not a number of rows). */
export function pathSaid(path: PathTable[]): PathSaid | null {
  const read = path.find((p) => p.chosen)
  const other = path.find((p) => !p.chosen)
  if (!read) return null
  const weighed = path.every((p) => p.weight != null)
  if (read.aggregate === null) {
    if (read.rows == null) return null
    if (!other) return { key: 'alone' }
    return weighed && other.aggregate ? { key: 'lighter', name: other.aggregate } : { key: 'chosen' }
  }
  if (!other) return null
  if (weighed && path.every((p) => p.on_server) && read.weight! < other.weight!) return { key: 'insteadAbout', n: read.weight!, all: other.weight! }
  if (read.rows == null || other.rows == null || read.rows >= other.rows) return null
  return { key: 'instead', n: read.rows, all: other.rows }
}

/** The name of the table read: the light goes again when it is another one. */
export const readTable = (path: PathTable[] | undefined): string | undefined => {
  const read = path?.find((p) => p.chosen)
  return read && (read.aggregate ?? '')
}
