// A dialog travels from the size it had to the one its fields ask for (composables/dialogSize.ts).
import { test, beforeEach } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, readdirSync } from 'node:fs'
import { register } from 'node:module'
import { nextTick, ref } from 'vue'

register('./alias-hooks.mjs', import.meta.url)
const page = new EventTarget()
let reduced = false, frame = null, marks = []
Object.assign(page, { matchMedia: () => ({ matches: reduced }) })
globalThis.window = page
globalThis.requestAnimationFrame = (f) => { frame = f; return 1 }
globalThis.cancelAnimationFrame = () => { frame = null }
globalThis.document = { querySelectorAll: () => marks, querySelector: () => marks[0] ?? null }
const read = (p) => readFileSync(new URL(`../${p}`, import.meta.url), 'utf8')

/** As much of an element as this needs: a place in a column, blocks inside, and what was animated on it. */
class El {
  constructor(name, height, children = [], more = {}) {
    Object.assign(this, { name, own: height, children, dataset: {}, played: [], isConnected: true, className: '', overflowY: 'visible', full: null, others: [] }, more)
    this.hang()
  }
  hang() { for (const c of this.children) c.parentElement = this }
  get childElementCount() { return this.children.length }
  get height() { return this.own ?? this.children.reduce((n, c) => n + c.height, 0) }
  get top() {
    if (this.parentElement?.veil) return (800 - this.height) / 2
    const all = this.parentElement?.children ?? [], at = all.indexOf(this)
    return (this.parentElement?.top ?? 0) + all.slice(0, Math.max(0, at)).reduce((n, c) => n + c.height, 0)
  }
  get clientHeight() { return this.height }
  get scrollHeight() { return this.full ?? this.height }
  getBoundingClientRect() { return { left: 0, top: this.top, width: 500, height: this.height } }
  querySelectorAll() { return this.children }
  getAnimations() { return this.others }
  animate(keyframes, options) { const a = { keyframes, options, cancelled: false, cancel() { this.cancelled = true } }; this.played.push(a); return a }
}
globalThis.HTMLElement = El
globalThis.getComputedStyle = (el) => ({ overflowY: el.overflowY })
const { LONGER_MS, SHORTER_MS, changedBlocks, resized, shapeOf, useDialogSize } = await import('../composables/dialogSize.ts')

function dialog() {
  const el = { name: new El('name', 50), kind: new El('kind', 50), password: new El('password', 60), origins: new El('origins', 140), expires: new El('expires', 60), foot: new El('foot', 50) }
  const form = new El('form', null, [el.name, el.kind, el.password, el.expires])
  const body = new El('body', null, [form], { overflowY: 'auto' })
  const card = new El('card', null, [new El('head', 40), body, el.foot])
  card.parentElement = { veil: true, className: 'modal-backdrop' }
  return { ...el, form, body, card, embed() { form.children = [el.name, el.kind, el.origins, el.expires]; form.hang() } }
}
const press = () => { page.dispatchEvent(Object.assign(new Event('pointerdown'), { clientX: 1, clientY: 1 })); page.dispatchEvent(new Event('click')) }
const paint = () => { const f = frame; frame = null; f?.() }
let leave = async () => {}
async function opened(d = dialog()) {
  const open = ref(false)
  useDialogSize(ref(d.card), () => open.value)
  open.value = true
  await nextTick()
  leave = async () => { open.value = false; await nextTick() }
  return d
}
beforeEach(async () => { await leave(); marks = []; reduced = false; frame = null; page.dispatchEvent(new Event('keydown')) })

test('only the blocks that changed are looked into', () => {
  const d = dialog(), from = shapeOf(d.card)
  d.embed()
  const to = shapeOf(d.card)
  assert.equal(resized(from, to), true)
  assert.deepEqual(changedBlocks(d.card, from, to).map((e) => e.name), ['card', 'body', 'form'])
  assert.equal(resized(to, to), false)
})

test('as tall as the window before and after, it scrolls inside and its edges stay', () => {
  const d = dialog()
  d.card.own = 300
  const from = shapeOf(d.card)
  d.embed()
  assert.equal(resized(from, shapeOf(d.card)), false)
})

test('one that ends taller than the window keeps its scrollbar on the way', async () => {
  const d = await opened()
  press(); d.embed(); d.card.full = 900; paint()
  assert.equal('overflow' in d.card.played[0].keyframes, false)
})

test('the mark of the choice, which lies over the dialog, goes along with it', async () => {
  const d = await opened()
  press(); marks = [new El('mark', 30)]; d.embed(); paint()
  assert.deepEqual(marks[0].played[0].keyframes.translate, ['0px 40px', '0px 0px'])
  press(); d.form.children = [d.name, d.kind, d.password, d.expires]; paint() // taken over on its way: it starts from where it is
  assert.equal(marks[0].played.length, 1)
})

test('a choice: the edges travel, what stays slides with them, the new field fades in', async () => {
  const d = await opened()
  press(); d.embed(); paint()
  assert.deepEqual(d.card.played[0].keyframes.height, ['310px', '390px'])
  for (const el of [d.expires, d.foot]) assert.equal(el.played[0].keyframes[0].transform, 'translate(0px, -80px)', el.name)
  for (const el of [d.card, d.expires, d.foot]) assert.deepEqual([el.played[0].options.duration, el.played[0].options.easing], [LONGER_MS, d.card.played[0].options.easing])
  assert.equal(d.origins.played[0].keyframes[0].opacity, 0)
  assert.deepEqual([d.name.played, d.kind.played], [[], []]) // what was pressed stays under the pointer
  // the part that scrolls has its final height from the start: the foot would move twice
  assert.deepEqual(d.body.played[0].keyframes.height, ['300px', '300px'])
  assert.deepEqual([d.card.played[0].keyframes.overflow, d.body.played[0].keyframes.overflow], [['hidden', 'hidden'], ['visible', 'visible']])
})

test('shorter, it is quicker', async () => {
  const d = await opened()
  d.embed()
  press(); d.form.children = [d.name, d.kind, d.password, d.expires]; paint()
  assert.equal(d.card.played[0].options.duration, SHORTER_MS)
  assert.ok(SHORTER_MS < LONGER_MS && LONGER_MS <= 300)
})

test('a second choice takes over from where the first one is', async () => {
  const d = await opened()
  press(); d.embed(); paint()
  const first = [...d.card.played, ...d.body.played]
  // on its way: shorter than what it holds
  d.card.own = 350
  press(); d.form.children = [d.name, d.kind, d.password, d.expires]; d.card.own = null; paint()
  assert.ok(first.every((a) => a.cancelled))
  assert.deepEqual(d.card.played[1].keyframes.height, ['350px', '310px'])
})

test('a key, reduced motion and what the server answers later change it at once', async () => {
  const d = await opened()
  page.dispatchEvent(new Event('keydown')); page.dispatchEvent(new Event('click')); d.embed()
  assert.equal(frame, null)
  reduced = true; press()
  assert.equal(frame, null)
  reduced = false; press(); paint() // nothing yet when the frame came
  d.origins.own = 300
  assert.equal(frame, null)
  assert.deepEqual(d.card.played, [])
})

test('it stands aside for an expander, and while the dialog comes or goes', async () => {
  const d = await opened()
  press(); d.embed(); d.card.others = [{ effect: { getKeyframes: () => [{ height: '0px' }] } }]; paint()
  assert.deepEqual(d.card.played, [])
  d.card.others = []
  d.card.parentElement.className = 'modal-backdrop dlg-leave-active'
  press()
  assert.equal(frame, null)
})

test('closed, it listens to nothing', async () => {
  await opened()
  await leave()
  press()
  assert.equal(frame, null)
})

test('only dialogs in the middle of the page ask for it, not the panels and the palette', () => {
  const ask = readdirSync(new URL('../components', import.meta.url), { recursive: true }).filter((f) => f.endsWith('.vue') && read(`components/${f}`).includes('resizes: true')).map((f) => f.split('/').pop()).sort()
  assert.deepEqual(ask, ['ConnectionDialog.vue', 'DbDatasourceDialog.vue', 'Modal.vue', 'ScheduleDialog.vue'])
})
