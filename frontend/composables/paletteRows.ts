// The palette's rules (components/ui/CommandPalette.vue), without a browser: which commands a few
// letters find, which objects can be shown before the gateway answers, and where the highlight
// goes when it does. Pure functions: tests/command-palette.test.mjs runs them as they are.
import type { SearchHit, SearchKind } from '~/composables/useSearch'
import type { Command } from '~/composables/commands'

/** Under this many characters a search returns half the catalog. */
export const PALETTE_MIN = 2
/** The pause in the typing before the gateway is asked again (ms). */
export const PALETTE_PAUSE_MS = 120
/** Commands shown per group once something is typed. */
export const PALETTE_COMMANDS = 6

/** The words of a text, without accents and capitals: «Finestra più ampia» → finestra, piu, ampia. */
export function plainWords(text: string): string[] {
  return text.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase().split(/[^\p{L}\p{N}]+/u).filter(Boolean)
}

/** The words a command does not show answer only from here on: «ma» is the beginning of too many things. */
const WORDS_MIN = 3

/** How well a command answers: 3 its title begins so, 2 its title's words do, 1 its other words help, 0 not at all. */
export function commandScore(c: Pick<Command, 'id' | 'title' | 'words'>, asked: string[]): number {
  if (!asked.length) return 0
  const title = plainWords(c.title)
  const others = [...plainWords(c.words ?? ''), ...plainWords(c.id)]
  const begins = (words: string[], a: string) => words.some((w) => w.startsWith(a))
  if (!asked.every((a) => begins(title, a) || (a.length >= WORDS_MIN && begins(others, a)))) return 0
  if (!asked.every((a) => begins(title, a))) return 1
  return title[0]!.startsWith(asked[0]!) ? 3 : 2
}

/** The commands `q` finds, the best first; those as good as each other stay in their order. */
export function findCommands<T extends Pick<Command, 'id' | 'title' | 'words'>>(commands: T[], q: string): T[] {
  const asked = plainWords(q)
  return commands
    .map((c, i) => ({ c, i, score: commandScore(c, asked) }))
    .filter((x) => x.score > 0)
    .sort((a, b) => b.score - a.score || a.i - b.i)
    .map((x) => x.c)
}

// ── the objects ──────────────────────────────────────────────────────────────

/** The gateway's own rule (GET /search): the name holds the text, capitals aside. */
export const nameHolds = (name: string, term: string) => name.toLowerCase().includes(term.trim().toLowerCase())

export interface PaletteAnswer { term: string; items: SearchHit[]; total: number; at: number }
/** An answer older than this (ms) is asked again even when it holds everything. */
export const PALETTE_FRESH_MS = 10_000

/** `term` asks for a part of what `answer` has in full: its rows, narrowed, ARE the gateway's answer. */
export function answersIt(answer: PaletteAnswer | null, term: string, now: number): boolean {
  if (!answer) return false
  const asked = term.trim().toLowerCase()
  if (answer.term.toLowerCase() === asked) return true
  return answer.total <= answer.items.length && asked.includes(answer.term.toLowerCase()) && now - answer.at < PALETTE_FRESH_MS
}

const hitKey = (h: { kind: string; id: number }) => `${h.kind}-${h.id}`

/** The objects already known that `term` asks for, in the gateway's order (a name that begins so
 *  first), each once: what is on screen while its answer is on the way. */
export function knownHits(term: string, answer: PaletteAnswer | null, others: SearchHit[]): SearchHit[] {
  const found = new Map<string, SearchHit>()
  for (const h of [...(answer?.items ?? []), ...others]) if (!found.has(hitKey(h)) && nameHolds(h.name, term)) found.set(hitKey(h), h)
  const asked = term.trim().toLowerCase()
  const last = (h: SearchHit) => (h.name.toLowerCase().startsWith(asked) ? 0 : 1)
  return [...found.values()].sort((a, b) => last(a) - last(b) || a.name.toLowerCase().localeCompare(b.name.toLowerCase()))
}

const KINDS: SearchKind[] = ['folder', 'flow', 'group', 'datasource', 'view', 'script', 'sql', 'bayes_model', 'semantic_model', 'notebook', 'report', 'dashboard', 'dataapi', 'connection']

/** The hits by kind, always in the same order, but for this: where a name begins with what is typed
 *  comes before where it is only somewhere in the names. */
export function byKind(hits: SearchHit[], term: string): [SearchKind, SearchHit[]][] {
  const asked = term.trim().toLowerCase()
  const met = new Map<SearchKind, SearchHit[]>()
  for (const h of hits) met.set(h.kind, [...(met.get(h.kind) ?? []), h])
  const rank = ([kind, own]: [SearchKind, SearchHit[]]) => (own.some((h) => h.name.toLowerCase().startsWith(asked)) ? 0 : KINDS.length) + KINDS.indexOf(kind)
  return [...met].sort((a, b) => rank(a) - rank(b))
}

/** Explore's names for the kinds, where the search has its own. */
const KIND_OF_RECENT: Record<string, SearchKind> = { bayes: 'bayes_model', semantic: 'semantic_model' }

/** What one changed last (GET /explore/recent) as the search writes it. */
export function recentHit(r: { kind: string; id: number; name: string; project_id: number }): SearchHit {
  return { kind: KIND_OF_RECENT[r.kind] ?? r.kind as SearchKind, id: r.id, name: r.name, project_id: r.project_id, project_name: null, detail: '' }
}

// ── the highlight ────────────────────────────────────────────────────────────

/**
 * Where the highlight goes when the rows change, because the person typed or an answer came. Put
 * somewhere by the person (`theirs`), it stays on that row, wherever it is now. Else it is on the best
 * answer, which is the first: not on what was first a moment ago and may now be out of sight. What is
 * in use already (the theme) is no answer: Enter would do nothing.
 */
export function litAfter(lit: string | null, rows: { key: string; on?: boolean }[], theirs: boolean): string | null {
  if (theirs && lit !== null && rows.some((r) => r.key === lit)) return lit
  return (rows.find((r) => !r.on) ?? rows[0])?.key ?? null
}

/** Nobody reads a row in less than this (ms). */
export const LIT_READ_MS = 250
/** The row Enter means: the lit one, unless an answer has just moved the light there from the one being read. */
export function litMeant(lit: string | null, before: { key: string; at: number } | null, now: number): string | null {
  return before && now - before.at < LIT_READ_MS ? before.key : lit
}

/** The row an arrow leads to, going round. */
export function litStep(lit: string | null, keys: string[], dir: 1 | -1): string | null {
  if (!keys.length) return null
  const at = lit === null ? -1 : keys.indexOf(lit)
  if (at < 0) return keys[dir > 0 ? 0 : keys.length - 1]!
  return keys[(at + dir + keys.length) % keys.length]!
}

/** A name in pieces, those that match lit: the text as typed, or where its words begin. */
export function litParts(name: string, q: string): { text: string; lit: boolean }[] {
  const asked = q.trim().toLowerCase()
  if (!asked) return [{ text: name, lit: false }]
  const low = name.toLowerCase()
  // a character whose lower case is longer would shift every place after it
  if (low.length !== name.length) return [{ text: name, lit: false }]
  const at = low.indexOf(asked)
  if (at < 0) return [{ text: name, lit: false }]
  return [
    { text: name.slice(0, at), lit: false },
    { text: name.slice(at, at + asked.length), lit: true },
    { text: name.slice(at + asked.length), lit: false },
  ].filter((p) => p.text)
}
