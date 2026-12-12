// Explore's card view (components/explore/ExploreCards.vue): the decisions that do not need Vue, kept
// here so they are tested without a browser (tests/explore-cards.test.mjs). The list stays the default;
// the cards are the same rows, drawn another way, so the commands, the keys and the rights stay those of
// composables/exploreList.ts.

// ── Which view, remembered per person ─────────────────────────────────────────

export type ExploreView = 'list' | 'cards'
export const EXPLORE_VIEWS: readonly ExploreView[] = ['list', 'cards']

/** The browser's storage key: one per person, so two people on one browser keep each their own. */
export const exploreViewKey = (userId: number | string) => `tabularia.explore.view.v1.${userId}`

type ViewStore = Pick<Storage, 'getItem' | 'setItem'>
const exploreViewStore = (): ViewStore | null => { try { return globalThis.localStorage ?? null } catch { return null } }

/** Anything but a known view (nothing stored, an old value, storage denied) is the list. */
export function exploreViewDecode(raw: string | null | undefined): ExploreView {
  return raw === 'cards' ? 'cards' : 'list'
}

export function exploreViewLoad(userId: number | string | null | undefined, store: ViewStore | null = exploreViewStore()): ExploreView {
  if (userId == null) return 'list'
  try { return exploreViewDecode(store?.getItem(exploreViewKey(userId))) } catch { return 'list' }
}

export function exploreViewSave(userId: number | string | null | undefined, view: ExploreView, store: ViewStore | null = exploreViewStore()): void {
  if (userId == null) return
  try { store?.setItem(exploreViewKey(userId), view) } catch { /* a private window or a full disk: it starts from the list again, which is fine */ }
}

// ── Rows ──────────────────────────────────────────────────────────────────────

/** A row of the list as the cards take it (ProjectBrowser's Row, structurally). */
export interface CardRow {
  kind: string
  id: number
  name: string
  meta: string
  /** the state a card shows beside the name, where the list tells it in its meta */
  status?: { text: string; tone: 'neutral' | 'wip' | 'bad' }
  /** an import in progress: the same run the list's cell shows */
  progressRun?: any
  to?: string
  locked?: string
  raw: any
}

// ── Groups ────────────────────────────────────────────────────────────────────

/** The kinds in the order the list shows them (folders first). The kind filter and the card groups follow it. */
export const EXPLORE_KIND_ORDER = ['folder', 'flow', 'group', 'datasource', 'view', 'script', 'sql', 'bayes', 'semantic', 'notebook', 'report', 'dashboard', 'dataapi', 'stream', 'connection'] as const

export interface CardGroup<T> { kind: string; rows: T[] }
export interface CardSections<T> { folders: T[]; groups: CardGroup<T>[] }

/**
 * The folders on their own, then the other objects in one group per kind, in the list's order. Inside a
 * group the rows keep the order they came in. A kind the order does not know goes last, so nothing is lost.
 */
export function cardSections<T extends { kind: string }>(rows: readonly T[]): CardSections<T> {
  const folders: T[] = []
  const byKind = new Map<string, T[]>()
  for (const r of rows) {
    if (r.kind === 'folder') { folders.push(r); continue }
    const g = byKind.get(r.kind)
    if (g) g.push(r)
    else byKind.set(r.kind, [r])
  }
  const known = (EXPLORE_KIND_ORDER as readonly string[]).filter((k) => k !== 'folder')
  const order = [...known.filter((k) => byKind.has(k)), ...[...byKind.keys()].filter((k) => !known.includes(k))]
  return { folders, groups: order.map((kind) => ({ kind, rows: byKind.get(kind)! })) }
}

/** The rows in the order the cards show them: what the keyboard walks through. */
export function cardOrder<T extends { kind: string }>(rows: readonly T[]): T[] {
  const s = cardSections(rows)
  return [...s.folders, ...s.groups.flatMap((g) => g.rows)]
}

// ── The keyboard in the grid ──────────────────────────────────────────────────

export type GridDir = 'left' | 'right' | 'up' | 'down'

/**
 * The arrow keys of the card view, outside the text fields. With no modifier only: Ctrl or ⌘ with ↑ ↓
 * (the first and the last) and Alt+↑ (the parent folder) are the list's own (exploreList.keyCommand).
 * Arrows exist on every keyboard, a Mac's and a laptop's alike.
 */
export function gridKey(k: { key: string; altKey?: boolean; ctrlKey?: boolean; metaKey?: boolean; shiftKey?: boolean; inField?: boolean }): GridDir | null {
  if (k.inField || k.altKey || k.ctrlKey || k.metaKey || k.shiftKey) return null
  switch (k.key) {
    case 'ArrowLeft': return 'left'
    case 'ArrowRight': return 'right'
    case 'ArrowUp': return 'up'
    case 'ArrowDown': return 'down'
  }
  return null
}

/** A card's box on the screen, in the order the cards come (the DOM's). */
export interface CardBox { key: string; left: number; top: number; width: number; height: number }

/** The columns a grid draws, from the computed `grid-template-columns` («220px 220px 220px»). */
export function columnCount(template: string | null | undefined): number {
  const s = (template ?? '').trim()
  return !s || s === 'none' ? 1 : s.split(/\s+/).length
}

const SAME_ROW = 4 // px: two cards whose tops differ by less sit on one row

/**
 * The card the arrow leads to from `from` (null: none yet). ← → walk the cards in order, the end of one
 * group leading to the start of the next. ↑ ↓ go to the nearest row above or below, and in it to the card
 * whose middle is nearest to this one's: a short row, a group of another width, or a card opened wide for
 * its history are all read from where the cards really are. Held at the ends, as the list's ↑ ↓.
 */
export function gridMove(boxes: readonly CardBox[], from: string | null, dir: GridDir): string | null {
  if (!boxes.length) return null
  const at = from == null ? -1 : boxes.findIndex((b) => b.key === from)
  if (at < 0) return (dir === 'right' || dir === 'down' ? boxes[0] : boxes[boxes.length - 1]).key
  if (dir === 'left') return boxes[Math.max(0, at - 1)].key
  if (dir === 'right') return boxes[Math.min(boxes.length - 1, at + 1)].key
  const cur = boxes[at]
  const mid = (b: CardBox) => b.left + b.width / 2
  const down = dir === 'down'
  const beyond = boxes.filter((b) => (down ? b.top >= cur.top + cur.height - 1 : b.top + b.height <= cur.top + 1))
  if (!beyond.length) return cur.key
  // the nearest row: the lowest top below, the highest top above (the bottom edge is not what a row is)
  const rowTop = down ? Math.min(...beyond.map((b) => b.top)) : Math.max(...beyond.map((b) => b.top))
  const row = beyond.filter((b) => Math.abs(b.top - rowTop) < SAME_ROW)
  let best = row[0]
  for (const b of row) if (Math.abs(mid(b) - mid(cur)) < Math.abs(mid(best) - mid(cur))) best = b
  return best.key
}

// ── What the hover shows ──────────────────────────────────────────────────────

export type CardTag = 'personal' | 'db' | 'neverPublished' | 'unpublished' | 'git'
export type DetailId = 'locked' | 'meta' | CardTag

/** The facts of a row a tag or a detail is drawn from. */
export interface DetailFacts {
  kind: string
  meta: string
  /** why a flow cannot be opened */
  locked?: string
  raw?: { personal_of?: number | null; kind?: string; published_version?: number | null; has_unpublished_changes?: boolean; git_managed?: boolean } | null
}

/** The little tags the list puts beside a name, in its order: a personal folder, a database datasource, a flow's publishing state, a flow from Git. */
export function cardTags(r: DetailFacts): CardTag[] {
  const out: CardTag[] = []
  if (r.kind === 'folder' && r.raw?.personal_of != null) out.push('personal')
  if (r.kind === 'datasource' && r.raw?.kind === 'database') out.push('db')
  if (r.kind === 'flow') {
    if (r.raw?.published_version === null) out.push('neverPublished')
    else if (r.raw?.has_unpublished_changes) out.push('unpublished')
    if (r.raw?.git_managed) out.push('git')
  }
  return out
}

/**
 * What the card says about an object when the pointer rests on it or the keyboard is on it: what the list
 * keeps in its meta column and in its tooltips (the reason a flow is closed, the meta whole, whose
 * personal folder it is, the publishing state, the repository a flow comes from), in the list's own words.
 */
export function detailIds(r: DetailFacts): DetailId[] {
  const out: DetailId[] = []
  if (r.locked) out.push('locked')
  if (r.meta) out.push('meta')
  for (const t of cardTags(r)) if (t !== 'db') out.push(t) // «db» has no tooltip in the list
  return out
}
