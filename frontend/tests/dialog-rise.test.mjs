// Dialogs come from the press that asked for them (composables/dialogRise.ts, `dlg` in assets/main.css).
import { test, beforeEach } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, readdirSync } from 'node:fs'
import { register } from 'node:module'
import { nextTick, ref } from 'vue'

register('./alias-hooks.mjs', import.meta.url)
const page = new EventTarget()
let reduced = false
Object.assign(page, { innerWidth: 1360, innerHeight: 820, matchMedia: () => ({ matches: reduced }) })
globalThis.window = page
const { riseFrom, useDialogRise } = await import('../composables/dialogRise.ts')
const read = (p) => readFileSync(new URL(`../${p}`, import.meta.url), 'utf8')

const press = (clientX, clientY) => page.dispatchEvent(Object.assign(new Event('pointerdown'), { clientX, clientY }))
const key = () => page.dispatchEvent(new Event('keydown'))
/** The veil of a dialog on the page with its card, as far as this needs them. */
function veilOf(...classes) {
  const vars = {}
  const veil = { dataset: {}, vars, style: { setProperty: (k, v) => { vars[k] = v } }, classList: { contains: (c) => classes.includes(c) } }
  veil.card = { offsetWidth: 460, style: { transition: '' }, parentElement: veil }
  return veil
}
function dialog() {
  const card = ref(null), open = ref(false)
  useDialogRise(card, () => open.value)
  return { open: (veil = veilOf('dlg-enter-active')) => { open.value = true; card.value = veil.card; return veil }, close: async () => { open.value = false; await nextTick() } }
}
beforeEach(() => { reduced = false; key() })

test('it starts a quarter of the way to the press, and never far', () => {
  const at = (x, y, w = page) => riseFrom({ x, y }, w)
  assert.deepEqual(at(680, 410), { x: 0, y: 0 })
  assert.deepEqual(at(280, 210), { x: -100, y: -50 })
  assert.deepEqual(at(1080, 610), { x: 100, y: 50 })
  const wide = at(3800, 20, { innerWidth: 3840, innerHeight: 1600 })
  assert.ok(Math.hypot(wide.x, wide.y) <= 151 && wide.x > 0 && wide.y < 0)
})

test('opened by a press it has its side, and goes back to it when the pointer closes it', async () => {
  const d = dialog()
  press(280, 210)
  const veil = d.open()
  assert.deepEqual([veil.dataset.rise, veil.vars, veil.card.style.transition], ['', { '--rise-x': '-100px', '--rise-y': '-50px' }, ''])
  await nextTick()
  press(700, 500) // «Cancel»
  await d.close()
  assert.equal(veil.dataset.rise, '')
})

test('a key opens it in its place, and what a key closes does not travel', async () => {
  const byKey = dialog()
  key()
  assert.equal(byKey.open().dataset.rise, undefined)
  const d = dialog()
  press(280, 210)
  const veil = d.open()
  await nextTick()
  key() // Esc
  await d.close()
  assert.equal(veil.dataset.rise, undefined)
})

test('with reduced motion, and in what is not a dialog of these, nothing is set', () => {
  press(280, 210)
  assert.equal(dialog().open(veilOf('drawer-enter-active')).dataset.rise, undefined)
  reduced = true
  assert.equal(dialog().open().dataset.rise, undefined)
})

test('the motion lasts what its transitions say, everywhere, and only without reduced motion', () => {
  const css = read('assets/main.css')
  const from = css.indexOf('.dlg-enter-from > * {'), block = css.slice(css.lastIndexOf('@media', from), css.indexOf('\n}', from))
  assert.match(block, /^@media \(prefers-reduced-motion: no-preference\)/)
  assert.equal(css.split('[data-rise]').length, block.split('[data-rise]').length)
  for (const [, kind, ms] of block.matchAll(/\.dlg-(enter|leave)-active[^{]*\{[^}]*?(\d+)ms/g)) assert.ok(Number(ms) <= (kind === 'enter' ? 210 : 120), `${kind} ${ms}`)
  const all = readdirSync(new URL('../components', import.meta.url), { recursive: true }).filter((f) => f.endsWith('.vue')).map((f) => read(`components/${f}`)).filter((s) => s.includes('<Transition name="dlg"'))
  assert.ok(all.length >= 9)
  for (const s of all) {
    assert.match(s, /<Transition name="dlg" appear :duration="\{ enter: 210, leave: 120 \}">/)
    assert.match(s, /useDialogA11y\(|useDialogRise\(/)
  }
})
