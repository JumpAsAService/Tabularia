// The arrivals: what counts as a list (its children come in one after another) and what arrives
// as one thing, and the places in the code that hold the rest (a moved line would bring a
// regression unseen: rows that stay invisible, a list that moves with reduced motion, a page
// whose rows arrive again at every refresh).
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { readFileSync } from 'node:fs'

register('./alias-hooks.mjs', import.meta.url)
const { arrivalList, ARRIVE_HOLD } = await import('../composables/arrive.ts')
const read = (path) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8')

/** An element as the choice sees it: `el('DIV.card open', ...children)`. */
const el = (spec, ...children) => {
  const [tagName, className = ''] = spec.split('.')
  const node = { tagName, className, children }
  if (tagName === 'TABLE') node.tBodies = children.filter((c) => c.tagName === 'TBODY')
  return node
}
const rows = (n) => Array.from({ length: n }, () => el('TR'))

test('a table arrives by the rows of its body, never by its head and body', () => {
  const body = el('TBODY', ...rows(5))
  assert.equal(arrivalList(el('TABLE', el('THEAD', el('TR')), body)), body)
  // rows are rows, whatever their classes (a detail row among them)
  const mixed = el('TBODY', el('TR'), el('TR.runsrow'), el('TR.fresh'))
  assert.equal(arrivalList(el('TABLE', mixed)), mixed)
})

test('a wrapper with one child is looked through, down to the list', () => {
  const body = el('TBODY', ...rows(3))
  assert.equal(arrivalList(el('DIV', el('DIV', el('TABLE', el('THEAD'), body)))), body)
  const cards = el('DIV.grid', el('DIV.card'), el('DIV.card'), el('DIV.card'))
  assert.equal(arrivalList(el('SECTION', cards)), cards)
})

test('children that are alike are a list, whatever state each is in', () => {
  const board = el('DIV.board', el('SECTION.hw'), el('SECTION.hw selected'), el('SECTION.hw'))
  assert.equal(arrivalList(board), board)
  const flows = el('DIV.flows', el('DIV.flow'), el('DIV.flow open'), el('DIV.flow blocked'))
  assert.equal(arrivalList(flows), flows)
  const plain = el('UL', el('LI'), el('LI'))
  assert.equal(arrivalList(plain), plain)
})

test('a work surface never comes in by pieces: panes and sections are not a list', () => {
  assert.equal(arrivalList(el('DIV.work', el('ASIDE.side'), el('DIV.main'))), null)
  assert.equal(arrivalList(el('DIV.work', el('DIV.side'), el('DIV.editor'), el('DIV.out'))), null)
  // an SVG child's class is not a string: it is of no kind but its tag
  assert.equal(arrivalList(el('DIV', el('DIV.a'), { tagName: 'svg', className: { baseVal: 'a' }, children: [] })), null)
})

test('what lists nothing arrives as one thing', () => {
  assert.equal(arrivalList(el('P.muted')), null) // an empty-state line
  assert.equal(arrivalList(el('DIV', el('P'))), null)
  assert.equal(arrivalList(el('TABLE', el('THEAD'))), null) // a table with no body
  assert.equal(arrivalList(el('TABLE', el('TBODY', el('TR')))), null) // one row is not a list
  // a table further down than we look: one fade, not its head and body one after the other
  assert.equal(arrivalList(el('DIV', el('DIV', el('DIV', el('DIV', el('TABLE', el('THEAD'), el('TBODY', ...rows(4)))))))), null)
})

test('the marks are cleared after the last row is in', () => {
  const css = read('assets/main.css')
  const step = Number(/--arrive-step:\s*(\d+)ms/.exec(css)[1])
  const travel = Number(/--dur-arrive:\s*([\d.]+)s/.exec(css)[1]) * 1000
  assert.ok(7 * step + travel < 450, 'a list is whole in under half a second')
  assert.ok(ARRIVE_HOLD > 7 * step + travel)
  assert.match(read('composables/arrive.ts'), /removeAttribute\(attr\)\), ARRIVE_HOLD\)/)
})

test('rows are hidden only until their turn, and reduced motion keeps one fade with no order', () => {
  const css = read('assets/main.css')
  const block = css.slice(css.indexOf('ARRIVALS'), css.indexOf('end ARRIVALS'))
  assert.match(block, /\[data-arrive-list\] > \* \{\s+animation: arrive var\(--dur-arrive\) var\(--ease-out\) backwards;/)
  assert.doesNotMatch(block, /forwards|both|infinite/)
  // from above: a row that came from below would lengthen its scroll box, and a scrollbar would flash
  assert.match(block, /@keyframes arrive \{ from \{ opacity: 0; transform: translateY\(-4px\); \} \}/)
  assert.match(block, /tbody\[data-arrive-list\] > tr \{ animation-name: arrive-fade; \}/)
  const reduced = block.slice(block.indexOf('prefers-reduced-motion: reduce'))
  assert.match(reduced, /\[data-arrive\], \[data-arrive-list\] \{ animation: arrive-fade/)
  assert.doesNotMatch(reduced, /animation-delay|transform/)
})

test('the skeleton says when it goes: the generic rows by themselves, a hand-made one by v-skeleton', () => {
  assert.match(read('components/ui/SkeletonRows.vue'), /onBeforeUnmount\(\(\) => markArrival\(root\.value\)\)/)
  assert.match(read('plugins/arrive.ts'), /beforeUnmount: \(el\) => markArrival\(el\)/)
  // the data grid is met hundreds of times a day: it never arrives
  assert.doesNotMatch(read('components/ui/DataGrid.vue'), /v-skeleton|markArrival/)
})
