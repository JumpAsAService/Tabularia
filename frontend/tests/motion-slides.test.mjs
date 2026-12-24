// The three slides that show where something went: the mark of a chosen tab
// (composables/slideMark.ts, plugins/roving.ts), the Home's widgets (composables/boardSlide.ts),
// and the mark an Output node wears when its run has gone well.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { readFileSync, readdirSync } from 'node:fs'

register('./alias-hooks.mjs', import.meta.url)
const M = await import('../composables/slideMark.ts')
const B = await import('../composables/boardSlide.ts')
const read = (path) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8')

test('the copy starts exactly over the old item', () => {
  assert.equal(M.slideFrom({ left: 10, top: 5, width: 50, height: 20 }, { left: 110, top: 5, width: 100, height: 20 }), 'translate(-100px, 0px) scale(0.5, 1)')
})

test('only a press of the pointer slides: not the keyboard, a change made by the page, or reduced motion', () => {
  assert.equal(M.slides(M.pressed(1, 1000), 1010, false), true)
  assert.equal(M.slides(M.pressed(0, 1000), 1010, false), false) // Enter, Space, .click()
  assert.equal(M.slides(-Infinity, 1010, false), false) // nobody pressed
  assert.equal(M.slides(M.pressed(1, 1000), 5000, false), false) // an old press
  assert.equal(M.slides(M.pressed(1, 1000), 1010, true), false)
})

test('a colour that would hide the words is told from a tint, as each browser writes it', () => {
  for (const c of ['transparent', 'rgba(0, 0, 0, 0)', 'rgba(79, 140, 255, 0.1)', 'color(srgb 0.1 0.2 0.3 / 0.12)']) assert.equal(M.seeThrough(c), true, c)
  for (const c of ['rgb(20, 25, 38)', 'rgba(20, 25, 38, 1)', 'color(srgb 0.1 0.2 0.3)']) assert.equal(M.seeThrough(c), false, c)
})

test('the top bar: a press of the pointer slides the mark, once; a key or reduced motion does not', () => {
  let reduced = false, asked = 0
  globalThis.window = { matchMedia: () => ({ matches: reduced }) }
  const bar = { querySelector: () => { asked++; return null } }
  const slid = (press = true) => { asked = 0; if (press) M.pointBar(); M.slideBar(bar, { left: 1, top: 2, width: 3, height: 4 }, {}); return asked > 0 }
  assert.equal(slid(), true)
  assert.equal(slid(false), false) // the press has been used: «g» and a letter, or the browser's Back
  reduced = true
  assert.equal(slid(), false)
  delete globalThis.window
})

test('one bar for every page: a page asks for the shell, and none wraps itself in it', () => {
  const walk = (dir) => readdirSync(new URL(`../${dir}`, import.meta.url), { withFileTypes: true })
    .flatMap((f) => (f.isDirectory() ? walk(`${dir}/${f.name}`) : [`${dir}/${f.name}`]))
  const pages = walk('pages')
  for (const p of pages) assert.doesNotMatch(read(p), /<AppShell/, p)
  assert.equal(pages.filter((p) => /definePageMeta\(\{ layout: 'shell'/.test(read(p))).length, 27)
  assert.match(read('app.vue'), /<NuxtLayout><NuxtPage :page-key="pageKeyOf" \/><\/NuxtLayout>/)
  // the bar answers the click: the place one is going to, not only the one on screen
  assert.match(read('components/AppShell.vue'), /const here = computed\(\(\) => pageGoing\.value \?\? route\.path\)/)
  // and what keeps it holds no navigation back
  assert.match(read('plugins/page-going.client.ts'), /router\.beforeEach\(\(to, from\) => \{ pageGoing\.value = [^}]*\}\)/)
})

test('the board: who moved slides from where it was, not who stands still, has just come, or is under the hand', () => {
  const before = new Map([['a', { left: 0, top: 0 }], ['b', { left: 100, top: 0 }], ['c', { left: 0, top: 50 }], ['gone', { left: 9, top: 9 }]])
  const after = new Map([['a', { left: 0, top: 80 }], ['b', { left: 100, top: 0.4 }], ['c', { left: 200, top: 50 }], ['new', { left: 5, top: 5 }]])
  assert.deepEqual([...B.shifts(before, after)], [['a', { x: 0, y: -80 }], ['c', { x: -200, y: 0 }]])
  assert.deepEqual([...B.shifts(before, after, 'c').keys()], ['a'])
})

test('the Home slides only while it is being arranged, by the pointer, and with motion allowed', () => {
  const home = read('pages/index.vue')
  assert.match(home, /@keydown\.capture="lastInput\(true\)" @pointerdown\.capture="lastInput\(false\)"/)
  assert.match(home, /if \(!el \|\| !editing\.value \|\| byKeyboard \|\| window\.matchMedia\('\(prefers-reduced-motion: reduce\)'\)\.matches\) return/)
})

test('the durations are the tokens the comments name', () => {
  const css = read('assets/main.css')
  assert.equal(M.SLIDE_MS, Number(css.match(/--dur-2: ([\d.]+)s/)[1]) * 1000)
  assert.ok(B.BOARD_MS <= 220)
  const ease = css.match(/--ease-out: (cubic-bezier\([^)]*\))/)[1]
  for (const f of ['slideMark', 'boardSlide']) assert.ok(read(`composables/${f}.ts`).includes(`'${ease}'`), f)
})

test('an Output node is marked when its own run succeeds, and an e-mail that may fail in silence is not', () => {
  const editor = read('components/FlowEditor.vue')
  const poll = editor.slice(editor.indexOf('async function pollRun('))
  assert.match(poll.slice(poll.indexOf("'SUCCESS'"), poll.indexOf("'FAILURE'")), /if \(nodeId\) succeed\(\[nodeId\]\)/)
  assert.match(editor, /pollRun\(launched\.id, label, node\.id\)/)
  assert.match(editor, /pollRun\(launched\.id, t\('flowEditor\.emailTestLabel'\)\)/) // a trial writes nothing
  assert.match(editor, /succeed\(outputNodes\(\)\.filter\(\(n\) => n\.data\?\.stopOnFailure !== false\)/)
  // the wave and the drawing are motion; the mark itself is there without them
  const css = read('assets/main.css')
  const still = css.slice(css.indexOf('.node-tick {'), css.indexOf('@media', css.indexOf('.node-tick {')))
  assert.doesNotMatch(still, /animation/)
})

test('a step is ticked when a preview has just put it in the cache, not for how a flow is found', () => {
  const editor = read('components/FlowEditor.vue')
  assert.match(editor, /if \(afterPreview && \(cacheKnown \|\| flowId\.value === null\)\) tick\(res\.cached\.filter\(\(id\) => cachedAs\.get\(id\) !== chainOf\.get\(id\)\)\)/)
  const after = editor.slice(editor.indexOf('function cacheCheckAfterPreview'), editor.indexOf('function cacheCheckAfterPreview') + 300)
  assert.match(after, /scheduleCacheStatus\(1500, true, true\)/)
  assert.match(after, /refreshCacheStatus\(true, true\)/)
  assert.match(editor, /watch\(\[currentSnap, flowEngine\], \(\) => scheduleCacheStatus\(\)\)/)
})

test('«Tidy the flow»: the nodes slide to their places, and the view goes where they are going', () => {
  const editor = read('components/FlowEditor.vue')
  const tidy = editor.slice(editor.indexOf('function autoLayout()'), editor.indexOf('// ── Drag & drop from the components'))
  assert.match(tidy, /slideNodes\(\[\.\.\.positions, \.\.\.childPositions\]/)
  assert.match(tidy, /\.\.\.settledPosition\(n\)/)
  assert.match(tidy, /fitBounds\(\{ x, y, width, height \}/)
  assert.doesNotMatch(tidy, /fitView\(/) // it would frame the places they are leaving
})

test('a flow group: a step wears the tick when it succeeds under the eyes, not for a run already over', () => {
  const page = read('pages/flow-group.vue')
  assert.match(page, /const before = shownRun\.value\s+runs\.value = answer\s+tickSucceeded\(before\)/)
  const fn = page.slice(page.indexOf('function tickSucceeded'), page.indexOf('async function loadRuns'))
  assert.match(fn, /if \(!before \|\| shownRun\.value\?\.id !== before\.id\) return/)
  assert.match(fn, /now = .*stateOf\(r, c\)\?\.state === 'succeeded'/)
  assert.match(fn, /then = .*before\.cells\?\.\[r\]\?\.\[c\]\?\.state === 'succeeded'/)
  assert.match(fn, /now\(r, c\) && !then\(r, c\)/)
})

test('every panel that hangs from a button opens with `pop`, and at once from the keyboard', () => {
  const pops = (path, cls) => {
    const src = read(path)
    for (const m of src.matchAll(new RegExp(`class="${cls}[" ]`, 'g'))) {
      const from = src.lastIndexOf('<Transition', m.index)
      assert.match(src.slice(from, m.index), /^<Transition name="pop" :css="!\w+ByKey">\s*<div[^<]*$/, `${path} .${cls}`)
    }
  }
  pops('components/FlowEditor.vue', 'pv-pop')
  pops('pages/viewer.vue', 'fld-menu')
  pops('pages/viewer.vue', 'savepop')
  pops('pages/notebook-edit.vue', 'savepop')
})

test('every «Copy» button that says it is done draws its tick (CopyMark)', () => {
  for (const f of ['ui/SecretOnce', 'ui/DataGrid', 'report/ReportApiDialog', 'bayes/BayesCodePanel', 'share/ShareDialog', 'dataapi/DataApiDocs']) {
    const src = read(`components/${f}.vue`)
    assert.match(src, /<CopyMark :done="/, f)
    assert.doesNotMatch(src, /<Copy\b(?!Mark)/, f)
  }
  const css = read('assets/main.css')
  assert.match(css.slice(css.indexOf('no-preference', css.indexOf('.node-tick {'))), /^[^@]*\.copy-tick path \{ animation: tick-draw/)
})
