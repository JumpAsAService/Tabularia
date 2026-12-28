// The threads of the semantic model's canvas (composables/semanticThread.ts): where a join ends when its
// column has been scrolled out of sight.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { readFileSync } from 'node:fs'

register('./alias-hooks.mjs', import.meta.url)
const T = await import('../composables/semanticThread.ts')
const C = await import('../composables/semanticCanvas.ts')
const D = await import('../composables/semanticDesign.ts')
const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8')

const rows = (count, top) => Array.from({ length: count }, (_, i) => i).filter((i) => T.rowInView(i, count, top))

test('a card shows eight rows, and which ones changes as the middle of a row goes by', () => {
  assert.deepEqual(rows(13, 0), [0, 1, 2, 3, 4, 5, 6, 7]) // the eighth is in sight, the ninth is not
  assert.deepEqual(rows(13, 12)[0], 0) // more than half of the first is still there
  assert.deepEqual(rows(13, 20), [1, 2, 3, 4, 5, 6, 7, 8])
  assert.deepEqual(rows(13, 13 * 28 + 4 - 224), [5, 6, 7, 8, 9, 10, 11, 12]) // to the end
  assert.deepEqual(rows(8, 0).length, 8)
  assert.deepEqual(rows(5, 40), [0, 1, 2, 3, 4]) // fewer than a card holds: nothing to scroll
  // a row asked for is in sight once the card is there
  for (const i of [0, 4, 8, 12]) assert.ok(T.rowInView(i, 13, Math.min(T.scrollToRow(i), 13 * 28 + 4 - 224)), `row ${i}`)
})

test('a join whose column is scrolled out of sight ends at the head of the card, and is back on its row after', () => {
  const wide = Array.from({ length: 13 }, (_, i) => `c${i}`)
  const m = D.addTable(D.setFacts(D.emptyModel(), 1, 'sales'), { alias: 'wide', datasource_id: 2, from: 'sales', on: [['id', 'c12']] })
  const at = { sales: { x: 0, y: 0 }, wide: { x: 500, y: 0 } }
  const ends = (top) => C.joinEdges(m, at, (a) => (a === 'wide' ? wide.filter((_, i) => T.rowInView(i, 13, top)) : ['id'])).map((e) => [e.sourceHandle, e.targetHandle])
  assert.deepEqual(ends(0), [['r:id', 'l']])
  assert.deepEqual(ends(144), [['r:id', 'l:c12']])
})

test('Vue Flow reads the handles again when a card scrolls, and a row out of sight takes no thread', () => {
  const canvas = read('../components/semantic/SmCanvas.vue')
  assert.match(canvas, /updateNodeInternals\(\[alias\]\)/)
  assert.match(canvas, /:is-valid-connection="inSight"/)
  assert.match(read('../components/semantic/SmCanvasNode.vue'), /@scroll\.passive="onScroll"/)
})

const model = () => {
  let m = D.setFacts(D.emptyModel(), 1, 'sales')
  m = D.addTable(m, { alias: 'customers', datasource_id: 2, from: 'sales', on: [['customer_id', 'id']] })
  m = D.addTable(m, { alias: 'regions', datasource_id: 3, from: 'customers', on: [['region', 'code']] })
  return D.addLoose(D.addLoose(m, { alias: 'wide', datasource_id: 4 }), { alias: 'other', datasource_id: 5 })
}

test('who can take a thread is known as it starts', () => {
  const m = model()
  const plan = (from) => Object.fromEntries(T.threadPlan(m, from))
  // from the facts, every table; a join drawn the other way round turns by itself, so the facts can take one too
  assert.deepEqual(plan('sales'), { customers: null, regions: null, wide: null, other: null })
  assert.deepEqual(plan('customers'), { sales: null, regions: null, wide: null, other: null })
  assert.deepEqual(plan('regions'), { sales: null, customers: null, wide: null, other: null })
  // two loose ones do not join each other
  assert.deepEqual(plan('wide'), { sales: null, customers: null, regions: null, other: 'loose' })
  // a model that is full takes no more
  let full = m
  for (let i = D.allTables(full).length; i < D.MAX_TABLES; i++) full = D.addTable(full, { alias: `t${i}`, datasource_id: 2, from: 'sales', on: [['customer_id', 'id']] })
  assert.equal(T.threadPlan(full, 'sales').get('wide'), 'full')
  assert.equal(T.threadPlan(full, 'sales').get('customers'), null)
})

test('what letting go on a row does is said before it is done', () => {
  const m = model()
  const at = (table, column) => ({ table, column })
  assert.equal(T.dropSays(m, at('sales', 'customer_id'), at('wide', 'id')), null)
  assert.deepEqual(T.dropSays(m, at('sales', 'customer_id'), at('customers', 'id')), { key: 'semanticDesigner.connect_duplicate', params: { table: 'customers', from: 'sales', n: D.MAX_TABLES }, no: true })
  assert.equal(T.dropSays(m, at('sales', 'day'), at('customers', 'id')), null) // one more pair of the same join
  // the join of the table that would hang from elsewhere gives way
  assert.deepEqual(T.dropSays(m, at('sales', 'region'), at('regions', 'code')), { key: 'smCanvas.replaces', params: { from: 'customers' }, no: false, gives: 'regions' })
  // drawn from the dimension to the facts: the join turns, and it is the dimension's that gives way
  assert.deepEqual(T.dropSays(m, at('regions', 'code'), at('sales', 'region')), { key: 'smCanvas.replaces', params: { from: 'customers' }, no: false, gives: 'regions' })
})

test('the thread aims at a row, and its words are in the five languages', async () => {
  const thread = read('../composables/useJoinThread.ts')
  assert.match(thread, /elementFromPoint/)
  assert.match(read('../components/semantic/SmCanvasNode.vue'), /:data-column="c\.name"/)
  const canvas = read('../components/semantic/SmCanvas.vue')
  assert.match(canvas, /:connection-radius="0"/)
  // Vue Flow joins what is under the pointer too, before it says that the drag is over: not twice
  assert.match(canvas, /if \(!props\.editable \|\| thread\.pressed\(\)\) return/)
  assert.match(canvas, /confirmAction\(t\('semanticDesigner\.replaceJoin'/)
  for (const l of ['it', 'en', 'fr', 'de', 'es']) {
    const words = (await import(`../i18n/locales/${l}.smcanvas.ts`)).default.smCanvas
    assert.match(words.replaces, /\{from\}/, l)
    assert.match(read(`../i18n/catalogs/${l}.ts`), /\.\.\.smcanvas/)
  }
})

test('the row under the pointer takes the thread, and a drag given up with Esc is no click', async () => {
  const J = await import('../composables/useJoinThread.ts')
  const { ref, nextTick } = await import('vue')
  const win = new EventTarget()
  const was = { window: globalThis.window, document: globalThis.document, CSS: globalThis.CSS }
  win.matchMedia = () => ({ matches: false })
  let under = null
  Object.assign(globalThis, { window: win, CSS: { escape: (s) => s }, document: { hidden: false, elementFromPoint: (x, y) => under(x, y) } })
  const quiet = console.warn
  console.warn = () => {} // no component is mounted here
  try {
    const hooks = {}
    const flow = {
      onConnectStart: (f) => { hooks.start = f }, onConnectEnd: (f) => { hooks.end = f },
      connectionPosition: ref({ x: NaN, y: NaN }), viewport: ref({ x: 0, y: 0, zoom: 1 }), getEdges: ref([]),
      findNode: (id) => ({ dimensions: { width: 240 }, computedPosition: { x: id === 'sales' ? 0 : 400, y: 0 }, handleBounds: { source: ['r:customer_id', 'l:id', 'l:day'].map((h, i) => ({ id: h, x: 0, y: i * 28, width: 8, height: 8 })) } }),
    }
    const cols = new Map()
    const row = (column) => { const col = cols.get(column) ?? { dataset: { column } }; cols.set(column, col); const node = { dataset: { id: 'wide' } }; return { closest: (s) => (s.startsWith('.col') ? col : node) } }
    const pane = { getBoundingClientRect: () => ({ left: 100, top: 50 }) }
    const root = ref({ querySelector: (s) => (s === '.vue-flow' ? pane : null), querySelectorAll: () => [], dataset: {}, contains: () => true })
    under = (x, y) => row(y < 150 ? 'id' : 'day')
    const linked = []
    const thread = J.useJoinThread(flow, root, { model, begin: () => {}, link: (a, b) => linked.push([a, b]) })
    const move = (clientX, clientY) => win.dispatchEvent(Object.assign(new Event('pointermove'), { clientX, clientY }))
    const click = () => { const e = new Event('click', { cancelable: true }); win.dispatchEvent(e); return e.defaultPrevented }
    // on a handle Vue Flow says where it believes the handle is (here, a row below): the hand is on `id`
    hooks.start({ nodeId: 'sales', handleId: 'r:customer_id' })
    move(500, 140)
    flow.connectionPosition.value = { x: 400, y: 120 }
    await nextTick()
    assert.equal(thread.aim.value.column, 'id')
    // the cursor is said on the row under the pointer alone, and goes with it
    const pointed = () => [...cols.values()].filter((c) => 'under' in c.dataset).map((c) => c.dataset.column)
    assert.deepEqual(pointed(), ['id'])
    move(500, 220)
    flow.connectionPosition.value = { x: 400, y: 170 }
    await nextTick()
    assert.deepEqual(pointed(), ['day'])
    move(500, 140)
    flow.connectionPosition.value = { x: 400, y: 121 }
    await nextTick()
    hooks.end()
    assert.deepEqual(pointed(), [])
    assert.deepEqual(linked, [[{ table: 'sales', column: 'customer_id' }, { table: 'wide', column: 'id' }]])
    assert.equal(click(), true)
    assert.equal(click(), false) // that one alone
    // given up on the way: letting go joins nothing, and leaves what is chosen as it was
    hooks.start({ nodeId: 'sales', handleId: 'r:customer_id' })
    move(500, 140)
    flow.connectionPosition.value = { x: 400, y: 90 }
    await nextTick()
    win.dispatchEvent(Object.assign(new Event('keydown', { cancelable: true }), { key: 'Escape' }))
    assert.equal(thread.phase.value, 'back')
    thread.done() // it is home
    hooks.end()
    assert.equal(linked.length, 1)
    assert.equal(click(), true)
    await new Promise((r) => setTimeout(r)) // no click came: the next one is the person's
    hooks.start({ nodeId: 'sales', handleId: 'r:customer_id' })
    thread.done()
    hooks.end()
    await new Promise((r) => setTimeout(r))
    assert.equal(click(), false)
  } finally {
    console.warn = quiet
    Object.assign(globalThis, was)
  }
})

test('a model that changes under a thread has who can take it worked out again', async () => {
  const J = await import('../composables/useJoinThread.ts')
  const { nextTick, ref, shallowRef } = await import('vue')
  const win = new EventTarget()
  const was = { window: globalThis.window, document: globalThis.document, CSS: globalThis.CSS }
  win.matchMedia = () => ({ matches: false })
  const cards = Object.fromEntries(['sales', 'customers', 'regions', 'wide', 'other'].map((id) => [id, { dataset: { id }, querySelectorAll: () => [] }]))
  const row = { dataset: { column: 'id' } }
  Object.assign(globalThis, { window: win, CSS: { escape: (s) => s }, document: { hidden: false, elementFromPoint: () => ({ closest: (s) => (s.startsWith('.col') ? row : cards.customers) }) } })
  const quiet = console.warn
  console.warn = () => {}
  try {
    const hooks = {}
    const flow = {
      onConnectStart: (f) => { hooks.start = f }, onConnectEnd: (f) => { hooks.end = f },
      connectionPosition: ref({ x: NaN, y: NaN }), viewport: ref({ x: 0, y: 0, zoom: 1 }), getEdges: ref([]),
      findNode: (id) => ({ dimensions: { width: 240 }, computedPosition: { x: id === 'wide' ? 0 : 400, y: 0 }, handleBounds: { source: ['r:id', 'l:id'].map((h) => ({ id: h, x: 0, y: 0, width: 8, height: 8 })) } }),
    }
    const root = ref({ querySelector: (s) => (s === '.vue-flow' ? { getBoundingClientRect: () => ({ left: 0, top: 0 }) } : null), querySelectorAll: (s) => (s.startsWith('.vue-flow__node') ? Object.values(cards) : []), dataset: {}, contains: () => true })
    const now = shallowRef(model())
    const linked = []
    const thread = J.useJoinThread(flow, root, { model: () => now.value, begin: () => {}, link: (a, b) => linked.push([a, b]) })
    const said = () => Object.fromEntries(Object.values(cards).map((c) => [c.dataset.id, c.dataset.thread]))
    hooks.start({ nodeId: 'wide', handleId: 'r:id' })
    flow.connectionPosition.value = { x: 300, y: 90 }
    await nextTick()
    assert.deepEqual(said(), { sales: 'ok', customers: 'ok', regions: 'ok', wide: undefined, other: 'no' })
    assert.equal(thread.aim.value.takes, true)
    // the join of the table it is on is taken off: two loose tables do not join each other
    now.value = D.removeTable(now.value, 'customers', { toLoose: true }).model
    await nextTick()
    assert.equal(said().customers, 'no')
    assert.deepEqual([thread.aim.value.takes, thread.aim.value.says?.no, thread.spot.value, row.dataset.under], [false, true, null, 'no'])
    // the table it comes from is gone: nothing is left lit, and letting go joins nothing
    now.value = D.removeTable(now.value, 'wide').model
    await nextTick()
    assert.equal(thread.phase.value, '')
    assert.deepEqual([...Object.values(said()), row.dataset.under, root.value.dataset.linking].filter((x) => x !== undefined), [])
    hooks.end()
    await new Promise((r) => setTimeout(r)) // the click it waits for
    assert.deepEqual(linked, [])
  } finally {
    console.warn = quiet
    Object.assign(globalThis, was)
  }
})

test('what a thread or the zoom changes is not a class or a style of the whole canvas', () => {
  // either has the style of every card and column worked out again: a frame of 70 ms with twenty tables, at each step of the zoom
  const canvas = read('../components/semantic/SmCanvas.vue')
  assert.doesNotMatch(canvas, /:style="\{ '--near'/)
  assert.match(canvas, /closest<HTMLElement>\('\.col\.ed'\)\?\.style\.setProperty\('--near'/)
  assert.doesNotMatch(read('../composables/useJoinThread.ts'), /root\.value\?\.classList/)
  assert.doesNotMatch(read('../components/semantic/SmJoinThread.vue'), /\.linking|\.vue-flow__node \*|"no"\] \*/)
})

test('a thread changes the style of what it is about, not of all that is on the canvas', () => {
  const css = read('../components/semantic/SmJoinThread.vue')
  const thread = read('../composables/useJoinThread.ts')
  // a rule of the flow editor's for [data-link] ends in `> :not(circle)`: a card marked with it had every row in it worked out again
  assert.doesNotMatch(css + thread, /\[data-link[\]=]|dataset\.link\b/)
  // a cursor goes down to all that is inside: on the pane, which holds the cards but does not give them theirs, and on the part under the pointer
  for (const [, rule] of css.matchAll(/^(.*)\{ cursor:/gm)) assert.doesNotMatch(rule, /linking[^,]*(vue-flow__node|smn-head|button|handle)/, rule)
  // a row's buttons step back on the row pointed at, the only one that shows them; where nothing hovers all rows do, and all step back
  for (const line of css.split('\n').filter((l) => /linking.*\.(acts|ty)\b/.test(l))) assert.match(line, /^@media \(hover: none\)/)
  assert.match(css, /@media \(hover: none\) \{ \.smc\[data-linking\] [^\n]*\.acts \{ width: 0/)
  // two dots to a row: how faint they are is in their colours, an opacity each was a layer each
  const card = read('../components/semantic/SmCanvasNode.vue')
  assert.match(card, /\.col :deep\(\.vue-flow__handle\) \{ --dot: 55%/)
  assert.doesNotMatch(css + card, /\.col[^\n{]*handle[^\n{]*\{ opacity/)
  // `[class*=…] *` in a rule of the whole app: whatever has a class changed has all that is inside it worked out again
  assert.doesNotMatch(read('../assets/finishes.css') + read('../assets/main.css'), /\[class[^\]]*\] \*[):, ]/)
})

test('the dots of a chosen card go faint with the others, and with reduced motion none grows little by little', () => {
  const css = read('../components/semantic/SmJoinThread.vue')
  const card = read('../components/semantic/SmCanvasNode.vue')
  // as heavy as the rule of the chosen card, it would be the order of the two style sheets that decides
  const weight = (s) => (s.match(/\.[\w-]+|\[[^\]]*\]/g) ?? []).length
  const faint = /^(.*) \{ --dot: 25%/m.exec(css)[1]
  const chosen = /(\.smn\.selected \.col) :deep\((\.vue-flow__handle)\) \{ --dot: 100%/.exec(card)
  assert.ok(weight(faint) > weight(chosen[1] + chosen[2]) + 1) // and the `data-v-…` that a scoped rule has
  const still = [...css.matchAll(/^@media \(prefers-reduced-motion: reduce\) \{ (.*) \}$/gm)].map((m) => m[1])
  for (const [, rule] of css.matchAll(/^(\.[^{]*handle::after) \{ transition: scale/gm)) {
    const own = still.find((s) => s.startsWith(rule + ' {'))
    assert.ok(own, rule)
    assert.doesNotMatch(own, /scale/)
  }
})

test('a choice or a check draws again the cards it says something new of, not all of them', () => {
  const canvas = read('../components/semantic/SmCanvas.vue')
  const views = canvas.slice(canvas.indexOf('const views = computed('), canvas.indexOf('const problemsOf'))
  assert.ok(views.length > 100)
  assert.doesNotMatch(views, /props\.selection|reads\.value|keyWarnings|counts\.value/)
  const card = read('../components/semantic/SmCanvasNode.vue')
  for (const x of ['selected', 'turns', 'problems', 'warning']) assert.match(card, new RegExp(`const ${x} = computed\\(\\(\\) => canvas\\.${x}\\(props\\.id\\)\\)`))
})
