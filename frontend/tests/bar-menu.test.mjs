// The bar's menus in one panel (components/ui/BarMenu.vue, composables/menuSlide.ts) and the press on
// the button of a panel that is open (composables/usePopover.ts).
import { test, mock } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { register } from 'node:module'
import { nextTick, ref } from 'vue'

register('./alias-hooks.mjs', import.meta.url)
const { goesDown, seenAt, TRAVEL_MS, INTENT_MS } = await import('../composables/menuSlide.ts')
const read = (p) => readFileSync(new URL(`../${p}`, import.meta.url), 'utf8')

test('what the pointer crosses on its way down to the open panel is not a choice', () => {
  assert.ok(goesDown(6, 5) && goesDown(-3, 4) && goesDown(0, 1))
  assert.ok(!goesDown(10, 2) && !goesDown(4, 0) && !goesDown(3, -5) && !goesDown(0, 0))
})

test('an entry is seen once the old ones are gone and the panel has grown to it, always before the end', () => {
  const heights = [44, 82, 120, 158, 196, 230].map((bottom) => seenAt(bottom, 118, 232))
  assert.deepEqual(heights.slice(0, 3), [0.3, 0.3, 0.3]) // inside the old size
  assert.ok(heights[4] > heights[3] || heights[3] === 0.3)
  assert.ok(heights.every((h, i) => h <= 0.7 && (!i || h >= heights[i - 1])))
  assert.equal(seenAt(44, 232, 118), 0.3) // a panel that shrinks has room for all of them
})

test('the trip is short, moves only transform and opacity, and nobody waits for it', () => {
  assert.ok(TRAVEL_MS <= 120 && INTENT_MS <= 100)
  const code = read('composables/menuSlide.ts')
  assert.doesNotMatch(code, /clipPath|\bwidth: \[|height: \[|filter/)
  const menu = read('components/ui/BarMenu.vue')
  assert.match(menu, /moves\.value = byHand\(\)/) // after a key, or with reduced motion: at once
  assert.match(menu, /const from = was && moves\.value \?/)
  assert.match(menu, /<Transition name="pop" appear :css="moves">/)
  assert.match(menu, /:style="\{ top: below \}"/) // the veil lies under the bar
  assert.doesNotMatch(read('components/AppShell.vue'), /menu-backdrop/)
})

test('a press on the button of an open panel is the button’s, wherever the focus goes with it', async () => {
  mock.method(console, 'warn', () => {}) // no component here to unmount
  const page = Object.assign(new EventTarget(), { body: {}, documentElement: {}, activeElement: null })
  globalThis.document = page
  const { usePopover } = await import('../composables/usePopover.ts')
  const thing = () => { const el = { contains: (n) => n === el, focus() {}, closest: () => null }; return el }
  const button = thing(), elsewhere = thing()
  const send = (to, type, more) => { const e = new Event(type); for (const [k, v] of Object.entries(more)) Object.defineProperty(e, k, { value: v }); to.dispatchEvent(e) }
  for (const [active, opts] of [[button, {}], [page.body, { opener: () => button }]]) { // the second: a click that gives no focus
    const panel = Object.assign(new EventTarget(), { contains: () => false, querySelector: () => null }), open = ref(false)
    const press = async (el) => { send(page, 'pointerdown', { target: el }); send(panel, 'focusout', { relatedTarget: el }); await nextTick() }
    usePopover(open, ref(panel), () => { open.value = false }, opts)
    page.activeElement = active
    open.value = true
    await nextTick(); await nextTick()
    await press(button)
    assert.equal(open.value, true) // its click will close it: closed here, the click would open it again
    await press(elsewhere)
    assert.equal(open.value, false)
  }
})
