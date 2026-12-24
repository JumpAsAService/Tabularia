// The looks at something running (composables/waits.ts): what is short shows as it ends, what is long
// is asked as rarely as before, and a page one comes back to does not wait its turn.
// Run: npm test
import { test, beforeEach, afterEach, mock } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { readFileSync } from 'node:fs'

register('./alias-hooks.mjs', import.meta.url)
const { createLooks, lookAfter, nextPause, FIRST_PAUSE_MS } = await import('../composables/waits.ts')
const read = (path) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8')

let page
beforeEach(() => {
  mock.timers.enable({ apis: ['setTimeout', 'Date'], now: 1_000_000 })
  page = Object.assign(new EventTarget(), { hidden: false, listening: 0 })
  const [add, remove] = [page.addEventListener.bind(page), page.removeEventListener.bind(page)]
  page.addEventListener = (...a) => { page.listening++; add(...a) }
  page.removeEventListener = (...a) => { page.listening--; remove(...a) }
  globalThis.document = page
})
afterEach(() => { mock.timers.reset(); delete globalThis.document })
const turn = (hidden) => { page.hidden = hidden; page.dispatchEvent(new Event('visibilitychange')) }
/** Lets the promises under way settle. */
const settle = async () => { for (let i = 0; i < 5; i++) await Promise.resolve() }

/** The times of the looks at something that lasts `ms`, from its start. */
async function looksAt(ms, opts) {
  const looks = createLooks(opts)
  const at = []
  let over = false
  const t0 = Date.now()
  const going = (async () => {
    while (await looks.next()) { at.push(Date.now() - t0); if (Date.now() - t0 >= ms) { over = true; return } }
  })()
  for (let i = 0; i < 40_000 && !over; i++) {
    mock.timers.tick(100)
    await settle()
    if (opts.limit && Date.now() - t0 > opts.limit + opts.cap * 2) break
  }
  await going
  return at
}

test('a run of two tenths of a second is seen to end at three, not at one and a half', async () => {
  assert.deepEqual(await looksAt(200, { cap: 1500 }), [FIRST_PAUSE_MS])
  const second = await looksAt(1000, { cap: 2000 })
  assert.equal(second.at(-1), 1900) // 0.3, 0.9, 1.9
})

test('what goes on is asked no more often than it was: `cap`, past the first half minute', async () => {
  const at = await looksAt(60_000, { cap: 2000 })
  const gaps = at.slice(1).map((t, i) => t - at[i])
  assert.ok(gaps.every((g) => g <= 2000))
  assert.ok(gaps.slice(-10).every((g) => g === 2000))
  assert.ok(at.length < 50)
  assert.equal(nextPause(1000, Date.now(), 800), 800) // never past the cap
})

test('it gives up after a time, not after a number of looks', async () => {
  const at = await looksAt(Infinity, { cap: 1000, limit: 120_000 })
  assert.ok(at.at(-1) > 119_000 && at.at(-1) <= 122_000, String(at.at(-1)))
})

test('coming back to the page looks at once; leaving it does not', async () => {
  let looked = 0
  lookAfter(2000, () => looked++)
  turn(true)
  assert.equal(looked, 0)
  turn(false)
  assert.equal(looked, 1)
  mock.timers.tick(5000) // and not a second time when its turn comes
  assert.equal(looked, 1)
  assert.equal(page.listening, 0)
})

test('a look called off is not taken, and nothing stays listening', () => {
  let looked = 0
  const off = lookAfter(2000, () => looked++)
  off()
  turn(false)
  mock.timers.tick(5000)
  assert.equal(looked, 0)
  assert.equal(page.listening, 0)
  lookAfter(100, () => looked++)
  mock.timers.tick(100)
  assert.equal(page.listening, 0)
})

test('the editor and the flow group wait this way everywhere', () => {
  const editor = read('components/FlowEditor.vue')
  assert.doesNotMatch(editor, /setTimeout\(r, (1000|1500|2000|pause)\)/)
  for (const [fn, limit] of [['pollConversion', 'AN_HOUR'], ['pollRun', 'AN_HOUR'], ['pollTask', '120_000'], ['pollOrchestration', '300_000']]) {
    const body = editor.slice(editor.indexOf(`async function ${fn}(`)).slice(0, 700)
    assert.match(body, new RegExp(`createLooks\\(\\{ cap: \\d+, limit: ${limit} \\}\\)`), fn)
    assert.match(body, /while \(await looks\.next\(\)\)/, fn)
  }
  assert.match(read('pages/flow-group.vue'), /lookAfter\(/)
})
