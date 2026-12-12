// Explore's card view: how the rows are grouped, the choice of view kept per person (with the storage
// refused), the arrows over the grid, and what a card's detail says. Without a browser: the pure rules of
// exploreCards.ts. Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const C = await import('../composables/exploreCards.ts')
const L = await import('../composables/exploreList.ts')

const row = (kind, id, extra = {}) => ({ kind, id, name: `${kind}${id}`, meta: '', raw: {}, ...extra })

test('the cards group the objects by kind in the list’s order, the folders on their own on top', () => {
  const rows = [row('flow', 1), row('connection', 1), row('folder', 1), row('report', 1), row('flow', 2), row('datasource', 1), row('folder', 2), row('view', 1)]
  const s = C.cardSections(rows)
  assert.deepEqual(s.folders.map((r) => r.id), [1, 2])
  assert.deepEqual(s.groups.map((g) => g.kind), ['flow', 'datasource', 'view', 'report', 'connection'])
  assert.deepEqual(s.groups[0].rows.map((r) => r.id), [1, 2]) // inside a group, the order the rows came in
  assert.equal(s.groups.flatMap((g) => g.rows).length + s.folders.length, rows.length) // nothing lost
})

test('a kind the order does not know goes last; an empty folder has no groups', () => {
  const s = C.cardSections([row('flow', 1), row('mystery', 1), row('connection', 1)])
  assert.deepEqual(s.groups.map((g) => g.kind), ['flow', 'connection', 'mystery'])
  assert.deepEqual(C.cardSections([]), { folders: [], groups: [] })
})

test('the keyboard walks the rows in the order the cards show them', () => {
  const rows = [row('flow', 1), row('folder', 1), row('datasource', 1), row('flow', 2)]
  assert.deepEqual(C.cardOrder(rows).map((r) => `${r.kind}${r.id}`), ['folder1', 'flow1', 'flow2', 'datasource1'])
})

test('the kind order is the list’s: every kind the segments know is in it once', () => {
  assert.equal(new Set(C.EXPLORE_KIND_ORDER).size, C.EXPLORE_KIND_ORDER.length)
  assert.equal(C.EXPLORE_KIND_ORDER[0], 'folder')
  const src = readFileSync(new URL('../components/ProjectBrowser.vue', import.meta.url), 'utf8')
  const kinds = /type Kind = ([^\n]+)/.exec(src)[1].split('|').map((k) => k.trim().replace(/'/g, ''))
  assert.deepEqual([...kinds].sort(), [...C.EXPLORE_KIND_ORDER].sort())
})

test('the view is remembered per person, and the list is the default', () => {
  const mem = new Map()
  const store = { getItem: (k) => mem.get(k) ?? null, setItem: (k, v) => void mem.set(k, v) }
  assert.equal(C.exploreViewLoad(7, store), 'list')
  C.exploreViewSave(7, 'cards', store)
  assert.equal(C.exploreViewLoad(7, store), 'cards')
  assert.equal(C.exploreViewLoad(8, store), 'list') // another person, another choice
  assert.notEqual(C.exploreViewKey(7), C.exploreViewKey(8))
  C.exploreViewSave(7, 'list', store)
  assert.equal(C.exploreViewLoad(7, store), 'list')
})

test('what is stored but not a known view reads as the list; no person, no choice', () => {
  assert.equal(C.exploreViewDecode('grid'), 'list')
  assert.equal(C.exploreViewDecode(''), 'list')
  assert.equal(C.exploreViewDecode(null), 'list')
  assert.equal(C.exploreViewDecode(undefined), 'list')
  const mem = new Map()
  const store = { getItem: (k) => mem.get(k) ?? null, setItem: (k, v) => void mem.set(k, v) }
  C.exploreViewSave(null, 'cards', store)
  assert.equal(mem.size, 0)
  assert.equal(C.exploreViewLoad(undefined, store), 'list')
})

test('a storage that refuses (a private window, a full disk, a blocked site) does not break the page', () => {
  const denied = { getItem: () => { throw new Error('denied') }, setItem: () => { throw new Error('quota') } }
  assert.equal(C.exploreViewLoad(7, denied), 'list')
  assert.doesNotThrow(() => C.exploreViewSave(7, 'cards', denied))
  assert.equal(C.exploreViewLoad(7, null), 'list') // no storage at all (the server, an old browser)
  assert.doesNotThrow(() => C.exploreViewSave(7, 'cards', null))
})

// A grid of three columns: 2 folders (their own grid), 5 flows (3 + 2), 1 report.
const box = (key, col, rowTop, w = 100) => ({ key, left: col * (w + 8), top: rowTop, width: w, height: 40 })
const BOXES = [
  box('folder-1', 0, 0), box('folder-2', 1, 0),
  box('flow-1', 0, 100), box('flow-2', 1, 100), box('flow-3', 2, 100),
  box('flow-4', 0, 148), box('flow-5', 1, 148),
  box('report-1', 0, 250),
]

test('← and → walk the cards in order, from one group into the next, and stop at the ends', () => {
  assert.equal(C.gridMove(BOXES, 'flow-3', 'right'), 'flow-4')
  assert.equal(C.gridMove(BOXES, 'flow-4', 'left'), 'flow-3')
  assert.equal(C.gridMove(BOXES, 'folder-2', 'right'), 'flow-1')
  assert.equal(C.gridMove(BOXES, 'folder-1', 'left'), 'folder-1')
  assert.equal(C.gridMove(BOXES, 'report-1', 'right'), 'report-1')
})

test('↑ and ↓ go to the card above or below, in the same column', () => {
  assert.equal(C.gridMove(BOXES, 'flow-2', 'down'), 'flow-5')
  assert.equal(C.gridMove(BOXES, 'flow-5', 'up'), 'flow-2')
  assert.equal(C.gridMove(BOXES, 'flow-1', 'up'), 'folder-1')
  assert.equal(C.gridMove(BOXES, 'folder-2', 'down'), 'flow-2')
})

test('↑ and ↓ over a short row land on the nearest card; into another group they land on its nearest row', () => {
  assert.equal(C.gridMove(BOXES, 'flow-3', 'down'), 'flow-5') // the row below has no third column
  assert.equal(C.gridMove(BOXES, 'flow-5', 'down'), 'report-1') // the next group
  assert.equal(C.gridMove(BOXES, 'report-1', 'up'), 'flow-4') // back into the last row of the group above
})

test('↑ and ↓ are held at the first and the last row', () => {
  assert.equal(C.gridMove(BOXES, 'folder-1', 'up'), 'folder-1')
  assert.equal(C.gridMove(BOXES, 'report-1', 'down'), 'report-1')
})

test('with no active card the arrows start at the first (→ ↓) or the last (← ↑); no cards, no move', () => {
  assert.equal(C.gridMove(BOXES, null, 'down'), 'folder-1')
  assert.equal(C.gridMove(BOXES, null, 'right'), 'folder-1')
  assert.equal(C.gridMove(BOXES, null, 'up'), 'report-1')
  assert.equal(C.gridMove(BOXES, null, 'left'), 'report-1')
  assert.equal(C.gridMove(BOXES, 'gone-9', 'down'), 'folder-1') // an active card that left
  assert.equal(C.gridMove([], null, 'down'), null)
})

test('a card opened wide for its history does not break the rows around it', () => {
  const wide = [box('a', 0, 0), box('b', 1, 0), { key: 'c', left: 0, top: 48, width: 208, height: 120 }, box('d', 0, 176), box('e', 1, 176)]
  assert.equal(C.gridMove(wide, 'b', 'down'), 'c')
  assert.equal(C.gridMove(wide, 'c', 'down'), 'd')
  assert.equal(C.gridMove(wide, 'e', 'up'), 'c')
  assert.equal(C.gridMove(wide, 'c', 'up'), 'a')
})

test('the columns are counted from the grid’s computed template', () => {
  assert.equal(C.columnCount('230px 230px 230px'), 3)
  assert.equal(C.columnCount('  310px '), 1)
  assert.equal(C.columnCount('none'), 1)
  assert.equal(C.columnCount(''), 1)
  assert.equal(C.columnCount(undefined), 1)
})

test('the four arrows, bare, are the grid’s; with any modifier or in a field they are not', () => {
  const g = (key, o = {}) => C.gridKey({ key, ...o })
  assert.equal(g('ArrowLeft'), 'left')
  assert.equal(g('ArrowRight'), 'right')
  assert.equal(g('ArrowUp'), 'up')
  assert.equal(g('ArrowDown'), 'down')
  assert.equal(g('ArrowDown', { inField: true }), null)
  assert.equal(g('ArrowUp', { altKey: true }), null) // Alt+↑: the parent folder
  assert.equal(g('ArrowUp', { metaKey: true }), null) // ⌘↑: the first
  assert.equal(g('ArrowDown', { ctrlKey: true }), null) // Ctrl+↓: the last
  assert.equal(g('ArrowDown', { shiftKey: true }), null)
  assert.equal(g('Enter'), null)
})

test('every other key of the list is still the list’s in the card view, each with a way on a Mac and a laptop', () => {
  const k = (key, o = {}) => L.keyCommand({ key, ...o })
  assert.equal(k('Enter'), 'open')
  assert.equal(k('/'), 'filter')
  assert.equal(k('r'), 'rename')
  assert.equal(k('m'), 'menu')
  assert.equal(k('h'), 'history')
  assert.equal(k('n'), 'new')
  assert.equal(k('Backspace'), 'up')
  assert.equal(k('ArrowUp', { metaKey: true }), 'first')
  assert.equal(k('ArrowDown', { metaKey: true }), 'last')
  assert.equal(k('Backspace', { metaKey: true }), 'delete')
})

test('a card shows the list’s tags, in the list’s order', () => {
  const flow = (raw) => ({ kind: 'flow', meta: '', raw })
  assert.deepEqual(C.cardTags(flow({ published_version: null })), ['neverPublished'])
  assert.deepEqual(C.cardTags(flow({ published_version: 2, has_unpublished_changes: true })), ['unpublished'])
  assert.deepEqual(C.cardTags(flow({ published_version: 2, has_unpublished_changes: false })), [])
  assert.deepEqual(C.cardTags(flow({ published_version: null, git_managed: true })), ['neverPublished', 'git'])
  assert.deepEqual(C.cardTags({ kind: 'datasource', meta: '', raw: { kind: 'database' } }), ['db'])
  assert.deepEqual(C.cardTags({ kind: 'datasource', meta: '', raw: { kind: 'file' } }), [])
  assert.deepEqual(C.cardTags({ kind: 'folder', meta: '', raw: { personal_of: 3 } }), ['personal'])
  assert.deepEqual(C.cardTags({ kind: 'folder', meta: '', raw: { personal_of: null } }), [])
  assert.deepEqual(C.cardTags({ kind: 'report', meta: '', raw: { published_version: null } }), []) // only a flow has a publishing state
})

test('a card’s detail is what the list keeps in its meta column and its tooltips', () => {
  assert.deepEqual(C.detailIds({ kind: 'flow', meta: '12 Dec 2026, 10:00', raw: { published_version: null, git_managed: true } }), ['meta', 'neverPublished', 'git'])
  assert.deepEqual(C.detailIds({ kind: 'flow', meta: 'x', locked: 'no access to the registry', raw: {} }), ['locked', 'meta'])
  assert.deepEqual(C.detailIds({ kind: 'folder', meta: 'Finance team', raw: { personal_of: 4 } }), ['meta', 'personal'])
  assert.deepEqual(C.detailIds({ kind: 'datasource', meta: '1,200 rows', raw: { kind: 'database' } }), ['meta']) // «db» has no tooltip
  assert.deepEqual(C.detailIds({ kind: 'view', meta: '', raw: {} }), []) // nothing to say: no flyout
})

// The words and the wiring that cannot be seen without a browser, read from the sources.
const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8')

test('the toggle is two pressed-state buttons beside the filter, the list first and the default', () => {
  const vue = read('../components/ProjectBrowser.vue')
  assert.match(vue, /const view = ref<ExploreView>\('list'\)/)
  assert.match(vue, /:aria-pressed="!cards"/)
  assert.match(vue, /:aria-pressed="cards"/)
  assert.ok(vue.indexOf('class="viewtoggle"') > vue.indexOf('class="searchbox"'))
  assert.match(vue, /exploreViewSave\(user\.value\?\.id, v\)/)
})

test('the card view has no hover-only detail: the focus shows it, the menu has it, a screen reader reads it', () => {
  const vue = read('../components/explore/ExploreCards.vue')
  assert.match(vue, /@media \(hover: none\)/)
  assert.match(vue, /:has\(\.asname:focus-visible\)[^{]*\.cdetail \{ display: block/)
  assert.match(vue, /aria-describedby/)
  assert.match(vue, /prefers-reduced-motion/)
  const browser = read('../components/ProjectBrowser.vue')
  assert.match(browser, /id: 'details'/)
})

test('the new words are in the five languages', () => {
  for (const l of ['en', 'it', 'de', 'es', 'fr']) {
    const src = read(`../i18n/locales/${l}.gen.ts`)
    for (const k of ['viewLabel', 'viewList', 'viewCards', 'cardDetails', 'cardHideDetails']) assert.match(src, new RegExp(`\\n    "${k}": "[^"]+"`), `${l}.${k}`)
    assert.match(src, /\n    "kindFilter": "[^"]*",\n    "cards": "[^"]+"/, `${l}.exploreKeys.cards`)
  }
})
