// A saved flow on the canvas (composables/flowOpening.ts, flowCache.ts): the copy kept from the last
// visit is a picture, and opens to changes only when the server says it is still the one; what is
// kept never outlives the person, and never stands in for data that has changed.
// Run: npm test
import { test, beforeEach } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { readFileSync } from 'node:fs'

register('./alias-hooks.mjs', import.meta.url)
const C = await import('../composables/flowCache.ts')
const O = await import('../composables/flowOpening.ts')
const { previewKey } = await import('../composables/previewGrid.ts')
const read = (path) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8')
const editor = read('components/FlowEditor.vue')
beforeEach(() => C.forgetEditorMemory())

const canvas = (nodes, edges = []) => JSON.stringify({ nodes, edges })
const OLD = canvas([{ id: 'a', position: { x: 0, y: 0 }, data: { v: 1 } }])
const NEW = canvas([{ id: 'a', position: { x: 90, y: 0 }, data: { v: 1 } }])
const flow = (definition, more = {}) => ({ id: 7, name: 'Sales', definition, ...more })
const keep = (definition) => ({ flow: flow(definition), view: { x: 0, y: 0, zoom: 1 }, selected: null, outputs: {} })
const httpError = (status) => Object.assign(new Error(String(status)), { response: { status } })

/** An opening, with what it did to the canvas written down. */
function opening(over = {}) {
  const did = []
  const answers = []
  const state = { dirty: false, gone: false }
  const o = O.createFlowOpening({
    kept: undefined,
    saved: true,
    read: () => { const a = answers.shift(); return a instanceof Error ? Promise.reject(a) : Promise.resolve(a) },
    dirty: () => state.dirty,
    gone: () => state.gone,
    draw: (f) => did.push(['draw', f.definition]),
    confirm: (f) => did.push(['confirm', f.name]),
    replace: (f, c) => did.push(['replace', f.definition, c.touched, c.moved.length]),
    refuse: (e) => did.push(['refuse', e.message]),
    ...over,
  })
  return { ...o, did, answers, state }
}

test('a flow never seen is waited for, and opens when it is drawn', async () => {
  const o = opening()
  assert.equal(o.opening.value, 'asked')
  assert.equal(o.check.value, null) // nothing on the canvas: nothing to say beside Save
  o.answers.push(flow(OLD))
  await o.ask()
  assert.deepEqual(o.did, [['draw', OLD]])
  assert.equal(o.opening.value, 'ready')
})

test('a flow never saved is open from the start, and nothing is asked', async () => {
  const o = opening({ saved: false, read: () => assert.fail('asked') })
  assert.equal(o.opening.value, 'ready')
  await o.ask()
  assert.deepEqual(o.did, [])
})

test('the copy is closed until the server says it is still the one', async () => {
  const o = opening({ kept: keep(OLD) })
  assert.equal(o.opening.value, 'kept')
  assert.equal(o.check.value, 'running')
  o.answers.push(flow(OLD, { name: 'Renamed since' }))
  const going = o.ask()
  assert.equal(o.opening.value, 'kept')
  await going
  assert.deepEqual(o.did, [['confirm', 'Renamed since']]) // the canvas is not touched
  assert.equal(o.opening.value, 'ready')
  assert.equal(o.check.value, null)
})

test('a version saved meanwhile takes the place of the copy, with what is different in it', async () => {
  const o = opening({ kept: keep(OLD) })
  o.answers.push(flow(NEW))
  await o.ask()
  assert.deepEqual(o.did, [['replace', NEW, ['a'], 1]])
  assert.equal(o.opening.value, 'ready')
})

test('it never takes the place of changes made meanwhile without being asked to', async () => {
  const o = opening({ kept: keep(OLD) })
  o.state.dirty = true
  o.answers.push(flow(NEW), flow(NEW))
  await o.ask()
  assert.deepEqual(o.did, [])
  assert.equal(o.opening.value, 'kept') // still closed: a save would undo the other person's
  assert.equal(o.check.value, 'newer')
  await o.again() // «Open it»
  assert.equal(o.did[0][0], 'replace')
  assert.equal(o.opening.value, 'ready')
})

test('no answer leaves the copy to be looked at, closed, and can be asked again', async () => {
  const o = opening({ kept: keep(OLD) })
  o.answers.push(httpError(503), flow(OLD))
  await o.ask()
  assert.deepEqual(o.did, [])
  assert.equal(o.opening.value, 'kept')
  assert.equal(o.check.value, 'failed')
  const going = o.again()
  assert.equal(o.check.value, 'running')
  await o.again() // pressed twice: one question
  await going
  assert.equal(o.opening.value, 'ready')
})

test('a flow gone, or closed to this person, does not stay on the canvas', async () => {
  for (const status of [403, 404]) {
    const o = opening({ kept: keep(OLD) })
    o.answers.push(httpError(status))
    await o.ask()
    assert.deepEqual(o.did, [['refuse', String(status)]])
    assert.equal(o.opening.value, 'kept') // never open
    assert.equal(o.check.value, null)
  }
  const o = opening() // nothing kept: whatever the error, it is said in the canvas
  o.answers.push(httpError(500))
  await o.ask()
  assert.deepEqual(o.did, [['refuse', '500']])
})

test('a definition that cannot be read is said, and never opened', async () => {
  const o = opening({ draw: () => { throw new Error('Unexpected token') } })
  o.answers.push(flow('{'))
  await o.ask()
  assert.deepEqual(o.did, [['refuse', 'Unexpected token']])
  assert.equal(o.opening.value, 'asked')
})

test('an answer that comes after the editor was left does nothing', async () => {
  const o = opening({ kept: keep(OLD) })
  o.answers.push(flow(NEW))
  const going = o.ask()
  o.state.gone = true
  await going
  assert.deepEqual(o.did, [])
  assert.equal(o.opening.value, 'kept')
})

test('which errors say nothing of the flow itself', () => {
  for (const s of [401, 408, 429, 500, 503]) assert.equal(O.passingError(httpError(s)), true, String(s))
  for (const s of [400, 403, 404]) assert.equal(O.passingError(httpError(s)), false, String(s))
  assert.equal(O.passingError(new TypeError('Failed to fetch')), true)
})

test('what is different between two versions: moved, set, linked, new', () => {
  const at = (id, x, more = {}) => ({ id, type: 'operation', position: { x, y: 0 }, data: {}, ...more })
  const link = (source, target) => ({ source, target })
  const a = canvas([at('a', 0), at('b', 10), at('c', 20), at('gone', 30)], [link('a', 'b'), link('b', 'c')])
  const b = canvas([at('a', 0), at('b', 50), at('c', 20), at('d', 40, { data: { k: 1 } })], [link('b', 'c'), link('a', 'b'), link('c', 'd')])
  assert.deepEqual(C.flowChanges(a, b), {
    touched: ['b', 'd'],
    moved: [{ id: 'b', from: { x: 10, y: 0 }, to: { x: 50, y: 0 } }],
  })
  assert.deepEqual(C.flowChanges(a, a), { touched: [], moved: [] })
  const relinked = canvas([at('a', 0), at('b', 10), at('c', 20), at('gone', 30)], [link('a', 'b'), link('a', 'c')])
  assert.deepEqual(C.flowChanges(a, relinked).touched, ['c'])
  assert.deepEqual(C.flowChanges('', 'not json'), { touched: [], moved: [] })
})

test('a flow asked at the click is taken once, and only while it is of now', async () => {
  let n = 0
  const ask = async () => flow(`v${++n}`)
  C.askFlowAhead(7, ask, 1000)
  C.askFlowAhead(7, ask, 1200) // the same click, seen twice
  assert.equal((await C.takeFlow(7, ask, 1500)).definition, 'v1')
  assert.equal((await C.takeFlow(7, ask, 1600)).definition, 'v2') // «Try again»: asked anew
  C.askFlowAhead(7, ask, 2000)
  assert.equal((await C.takeFlow(7, ask, 60_000)).definition, 'v4') // the one asked long ago is left alone
})

test('what is kept is one person’s: what an editor still open writes after them is no one’s', () => {
  const mine = C.editorMemory()
  mine.flows.set('7', keep(OLD))
  assert.ok(C.editorMemory().flows.get('7'))
  C.forgetEditorMemory()
  mine.flows.set('8', keep(OLD)) // the editor closing as the session ends
  assert.equal(C.editorMemory().flows.get('7'), undefined)
  assert.equal(C.editorMemory().flows.get('8'), undefined)
  const auth = read('composables/useAuth.ts')
  assert.match(auth.slice(auth.indexOf('function forgetPerUserCaches'), auth.indexOf('export function useAuth')), /forgetEditorMemory\(\)/)
})

test('a preview kept is of one file and one chain: other data, or an old answer, is never it', () => {
  const chain = { bucket: 'b', input_key: 'datasources/x/1.parquet', operations: [{ op: 'limit' }], limit: 200 }
  const key = previewKey({ ...chain, engine: 'duckdb' })
  assert.notEqual(key, previewKey({ ...chain, engine: 'duckdb', input_key: 'datasources/x/2.parquet' })) // refreshed
  assert.notEqual(key, previewKey({ ...chain, engine: 'polars' }))
  const now = 1_000_000_000
  assert.ok(C.previewFresh({ at: now - 60_000 }, now))
  assert.equal(C.previewFresh({ at: now - C.PREVIEW_MEMO_MS }, now), undefined)
  // and its hour is told when it was read before this visit
  assert.match(editor, /previewSeenAt\.value = hit\.at < openedAt \? hit\.at : null/)
  assert.match(editor, /flowOpening\.seenAt', \{ when: seenAtText \}/)
})

test('the editor: nothing is changed, saved, run or computed on a copy not confirmed', () => {
  assert.match(editor, /if \(opening\.value !== 'ready' && !loadBlocked\.value\) \{\n    deniedToGit\(\)\n    return false/) // save
  assert.match(editor, /if \(!canPublish\.value \|\| nothingToPublish\.value \|\| saving\.value \|\| opening\.value !== 'ready'\) return/)
  assert.match(editor, /function deniedToGit\(\): boolean \{\n  if \(opening\.value !== 'ready'\)/) // add, delete, link, paste
  assert.match(editor, /function patchSelected[^\n]+\n  if \(!selectedId\.value \|\| opening\.value !== 'ready'\) return/)
  assert.match(editor, /if \(opening\.value !== 'ready' && deniedToGit\(\)\) return \/\/ never what an old copy says/)
  assert.match(editor, /:nodes-draggable="!held"\n\s*:nodes-connectable="!held && /)
  assert.match(editor, /:inert="held"/)
  assert.match(editor, /CLICK_SETTLE_MS\)\), settledIn, versionSettled\(\)\]\)/)
})

test('the editor asks for the flow first, and never shows a source the flow does not hold', () => {
  const page = read('pages/editor.vue')
  assert.match(page, /definePageMeta\(\{ middleware: \[\(to, from\) => \{ flowAheadOf\(to, from\) \}\] \}\)/)
  assert.match(page, /<EditorStage :flow="!!route\.query\.flow" \/>/)
  assert.match(editor, /const initialNodes: Node\[\] = route\.query\.flow \? \[\] : \[/)
  assert.ok(editor.indexOf('takeFlow(flowId.value') < editor.indexOf('const catalogAsked = refreshDatasources()'))
  // the list the folder keeps (ProjectBrowser) is where its name comes from
  assert.match(read('components/ProjectBrowser.vue'), /`folder \$\{/)
})

test('what most visits never open is not fetched with the editor', () => {
  for (const file of ['ui/ChartPanel', 'FlowTestsPanel', 'ui/StatReportView', 'FlowAssistant'])
    assert.doesNotMatch(editor, new RegExp(`^import \\w+ from '~/components/${file}\\.vue'`, 'm'))
  const panel = read('components/ui/NodePanel.vue')
  for (const file of ['ScriptNodePanel', 'ContainerNodePanel', 'ModelNodePanel', 'BayesNodePanel'])
    assert.match(panel, new RegExp(`const ${file} = defineAsyncComponent`))
})

test('while a flow is asked for the editor says it is opening, not how to begin; what it refused meanwhile goes as it opens', () => {
  assert.match(editor, /const idleStatus = computed\(\(\) =>\n(\s*\/\/[^\n]*\n)?\s*opening\.value === 'asked' \|\|/)
  assert.match(editor, /opening === 'asked' && !loadBlocked \? \$t\('flowOpening\.loading'\)/)
  assert.match(editor, /toldClosed = status\.value\n\s*return true/)
  assert.match(editor, /watch\(\[opening, check\], \(\) => \{\n\s*if \(toldClosed && status\.value === toldClosed\) status\.value = null/)
})

test('what somebody else changed meanwhile is said where it can be read, not in the bar alone', () => {
  assert.match(editor, /setStatus\(t\('flowOpening\.changedMeanwhile'\), 'info'\)\n\s*toast\.info\(t\('flowOpening\.changedMeanwhile'\)/)
})

test('German and French speak to the person in one way in all of the opening', async () => {
  for (const [l, familiar] of [['de', /\b(du|dir|dich|dein\w*)\b/i], ['fr', /\b(tu|toi|ton|ta|tes)\b/i]]) {
    const words = (await import(`../i18n/locales/${l}.canvas.ts`)).default.flowOpening
    for (const [k, v] of Object.entries(words)) assert.doesNotMatch(v, familiar, `${l} ${k}`)
  }
})
