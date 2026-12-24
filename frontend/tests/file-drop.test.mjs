// Files carried from the desktop onto the flow editor's canvas: what is known of them in the hand, where
// their nodes stand, how they are sent, and what a source being filled is to the flow.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { register } from 'node:module'
import { join } from 'node:path'

const root = join(import.meta.dirname, '..')
register('./alias-hooks.mjs', import.meta.url)
const { carriesFiles, carriedFiles, columnUnder, DATA_FILE_ENDS, FILE_NODE, FILE_STEP_Y, fileSize, holdsData } = await import('../composables/fileDrop.ts')
const { createFileLoads, FILE_DONE_MS } = await import('../composables/fileLoads.ts')
const { sendForm } = await import('../composables/sendForm.ts')
const { columnDelay } = await import('../composables/columnsCome.ts')
const read = (p) => readFileSync(join(root, p), 'utf8')

test('only a drag that brings files in is taken: not the palette, not a picture of a page', () => {
  assert.equal(carriesFiles(['Files']), true)
  assert.equal(carriesFiles(['application/x-moz-file', 'Files']), true)
  assert.equal(carriesFiles(['application/tabularia']), false)
  assert.equal(carriesFiles(['text/uri-list', 'text/html', 'Files']), false)
  assert.equal(carriesFiles(undefined), false)
})

test('in the hand: how many, and whether they are surely not data', () => {
  const file = (type) => ({ kind: 'file', type })
  assert.deepEqual(carriedFiles([file('text/csv'), file('')]), { n: 2, foreign: false })
  assert.deepEqual(carriedFiles([file('image/png')]), { n: 1, foreign: true })
  assert.deepEqual(carriedFiles([file('image/png'), file('text/csv')]), { n: 2, foreign: false })
  assert.deepEqual(carriedFiles([file('application/vnd.openxmlformats-officedocument.spreadsheetml.sheet')]), { n: 1, foreign: false })
  assert.deepEqual(carriedFiles([]), { n: 1, foreign: false }) // a browser that says nothing before the drop
})

test('the files taken are the ones the engine reads', () => {
  const engine = readFileSync(join(root, '../backend/app/ingest/formats.py'), 'utf8')
  const known = [...engine.matchAll(/^ {4}"(\.\w+)": FileFormat/gm)].map((m) => m[1])
  assert.ok(known.length > 5)
  assert.deepEqual([...DATA_FILE_ENDS].sort(), known.sort())
  assert.equal(holdsData('Ordini 2026.CSV'), true)
  assert.equal(holdsData('foto.png'), false)
  assert.equal(holdsData('csv'), false)
})

test('files dropped together stand in a column, each past what is there', () => {
  const at = { x: 100, y: 50 }
  assert.deepEqual(columnUnder(at, 2, []), [{ x: 100, y: 50 + FILE_STEP_Y }, { x: 100, y: 50 + 2 * FILE_STEP_Y }])
  assert.deepEqual(columnUnder(at, 0, []), [])
  const wall = { x: 180, y: 160, width: 170, height: 200 }
  const places = columnUnder(at, 3, [wall])
  const boxes = places.map((p) => ({ ...p, ...FILE_NODE }))
  for (const b of boxes) assert.ok(b.y >= wall.y + wall.height || b.y + b.height <= wall.y, 'clear of the node there')
  for (let i = 1; i < boxes.length; i++) assert.ok(boxes[i].y >= boxes[i - 1].y + boxes[i - 1].height)
  // a node well to the side is not in the way
  assert.deepEqual(columnUnder(at, 1, [{ x: 600, y: 150, width: 170, height: 70 }]), [{ x: 100, y: 50 + FILE_STEP_Y }])
})

test('a size reads as a file manager writes it', () => {
  assert.equal(fileSize(820, 'en'), '820 bytes')
  assert.equal(fileSize(24_300, 'en'), '24 kB')
  assert.equal(fileSize(7_420_000, 'en'), '7.4 MB')
  assert.equal(fileSize(7_420_000, 'it'), '7,4 MB')
  assert.equal(fileSize(31_000_000, 'en'), '31 MB')
})

function loads() {
  const removed = []
  const later = []
  const l = createFileLoads({ remove: (id) => removed.push(id), now: () => 0, after: (fn, ms) => later.push([fn, ms]) })
  return { l, removed, later }
}
const FILE = { name: 'a.csv', size: 10 }

test('a source made for a file is part of the flow from when the file is there', () => {
  const { l, removed, later } = loads()
  l.wait('src-1', FILE)
  assert.ok(l.unborn.has('src-1'))
  assert.equal(l.at.get('src-1').phase, 'waiting')
  const { sent } = l.send('src-1', FILE, () => {})
  sent(0.4)
  assert.deepEqual([l.at.get('src-1').phase, l.at.get('src-1').sent], ['sending', 0.4])
  sent(1)
  assert.equal(l.at.get('src-1').phase, 'reading')
  assert.ok(l.unborn.has('src-1'), 'all of it has left: the server has not answered yet')
  assert.ok(l.busy())
  l.taken('src-1')
  assert.ok(!l.unborn.has('src-1'))
  assert.equal(l.at.get('src-1').stop, undefined)
  l.done('src-1')
  assert.ok(!l.busy())
  assert.equal(later[0][1], FILE_DONE_MS)
  later[0][0]()
  assert.equal(l.at.size, 0)
  assert.deepEqual(removed, [])
})

test('stopped or refused, it leaves nothing behind; a source that was there stays', () => {
  const { l, removed } = loads()
  l.wait('src-1', FILE)
  const going = l.send('src-1', FILE, () => {})
  l.at.get('src-1').stop()
  assert.equal(going.signal.aborted, true)
  assert.deepEqual(removed, ['src-1'])
  going.sent(0.9) // what the browser still says of it
  assert.equal(l.at.size, 0)

  let again = 0
  l.send('source', FILE, () => { again++ })
  l.fail('source', 'too large')
  assert.deepEqual([l.at.get('source').phase, l.at.get('source').why], ['failed', 'too large'])
  assert.ok(!l.busy())
  l.at.get('source').again()
  assert.equal(again, 1)
  l.at.get('source').stop()
  assert.equal(l.at.size, 0)
  assert.deepEqual(removed, ['src-1'], 'the source had its data before: it is not taken away')
})

test('undone while they go, the files let go together are all called off, the ones that are there stay', () => {
  const { l, removed } = loads()
  for (const id of ['src-1', 'src-2', 'src-3']) l.wait(id, FILE)
  l.send('src-1', FILE, () => {})
  l.taken('src-1')
  const going = l.send('src-2', FILE, () => {})
  l.forgetUnborn()
  assert.equal(going.signal.aborted, true)
  assert.deepEqual([removed, [...l.at.keys()]], [['src-2', 'src-3'], ['src-1']])
})

test('a file for a node that is gone stops, and another file for the same node takes the place of the first', () => {
  const { l, removed } = loads()
  l.wait('src-1', FILE)
  const going = l.send('src-1', FILE, () => {})
  l.keep((id) => id !== 'src-1')
  assert.equal(going.signal.aborted, true)
  assert.deepEqual([removed, l.at.size, l.unborn.size], [[], 0, 0])

  const first = l.send('source', FILE, () => {})
  const second = l.send('source', { name: 'b.csv', size: 20 }, () => {})
  assert.equal(first.signal.aborted, true)
  first.sent(0.8)
  assert.deepEqual([l.at.get('source').name, l.at.get('source').sent], ['b.csv', 0])
  second.sent(0.2)
  assert.equal(l.at.get('source').sent, 0.2)
  l.dispose()
  assert.equal(second.signal.aborted, true)
})

function fakeXhr() {
  const x = { headers: {}, upload: {}, status: 0, statusText: '', responseText: '', open: (m, u) => { x.to = [m, u] }, setRequestHeader: (k, v) => { x.headers[k] = v }, send: (b) => { x.body = b }, abort: () => { x.aborted = true; x.onabort() } }
  return x
}
test('what is sent says how much has left, and answers and refuses as the other calls do', async () => {
  const x = fakeXhr()
  const said = []
  const body = {}
  const asked = sendForm('/api/files', { method: 'POST', body, headers: { 'X-Tabularia-Csrf': '1' }, sent: (s) => said.push(s) }, x)
  assert.deepEqual([x.to, x.withCredentials, x.headers['X-Tabularia-Csrf'], x.body === body], [['POST', '/api/files'], true, '1', true])
  x.upload.onprogress({ lengthComputable: true, loaded: 25, total: 100 })
  x.upload.onprogress({ lengthComputable: true, loaded: 100, total: 100 })
  x.upload.onload()
  assert.deepEqual(said, [0.25, 1])
  Object.assign(x, { status: 200, responseText: '{"dataset_id":"d"}' }).onload()
  assert.deepEqual(await asked, { dataset_id: 'd' })

  const y = fakeXhr()
  const refused = sendForm('/api/files', {}, y)
  Object.assign(y, { status: 422, statusText: 'Unprocessable', responseText: '{"detail":"empty file"}' }).onload()
  await assert.rejects(refused, (e) => e.response.status === 422 && e.statusCode === 422 && e.data.detail === 'empty file')

  const z = fakeXhr()
  const cut = sendForm('/api/files', {}, z)
  z.onerror()
  await assert.rejects(cut, (e) => e.cut === true)

  const w = fakeXhr()
  const ctl = new AbortController()
  const stopped = sendForm('/api/files', { signal: ctl.signal }, w)
  ctl.abort()
  assert.equal(w.aborted, true)
  await assert.rejects(stopped, (e) => e.name === 'AbortError')
})

test('the columns of a first table come in within half a second, however many', () => {
  assert.deepEqual([0, 1, 7, 8, 60].map(columnDelay), [0, 25, 175, 175, 175])
})

test('the editor: a drop of files is taken before the palette’s, and one being filled is not saved', () => {
  const editor = read('components/FlowEditor.vue')
  assert.match(editor, /function onCanvasDragOver\(ev: DragEvent\) \{\n {2}if \(fileDrag\.over\(ev\)\) return/)
  assert.match(editor, /function onCanvasDrop\(ev: DragEvent\) \{\n {2}if \(fileDrag\.drop\(ev\)\) return/)
  assert.match(editor, /nodes: getNodes\.value\.filter\(\(n\) => !fileLoads\.unborn\.has\(n\.id\)\)/)
  assert.match(editor, /const dirty = computed\(\(\) => edited\.value \|\| fileLoads\.unborn\.size > 0 \|\| filesOut\.value\.coming\.length > 0\)/) // leaving while it is on its way asks first
  // the same errors, the same way to the sign-in and the same forgetting as every call
  assert.match(read('composables/useApiClient.ts'), /if \(opts\.sent\) return await sendForm<T>/)
})

test('what a save leaves out: the files on their way, and the refused ones whose source was made for them', () => {
  const { l } = loads()
  assert.deepEqual(l.missing(), { coming: [], refused: [] })
  l.wait('src-1', { name: 'new.csv', size: 10 })
  l.wait('src-2', { name: 'next.csv', size: 10 })
  l.send('src-1', { name: 'new.csv', size: 10 }, () => {})
  l.send('source', { name: 'over.csv', size: 10 }, () => {}) // over a source that has its data
  assert.deepEqual(l.missing(), { coming: ['new.csv', 'next.csv', 'over.csv'], refused: [] })
  l.fail('src-1', 'no table in it')
  l.fail('source', 'no table in it')
  assert.deepEqual(l.missing(), { coming: ['next.csv'], refused: ['new.csv'] }, 'the source that was there is saved with the data it had')
  l.send('src-2', { name: 'next.csv', size: 10 }, () => {})
  l.taken('src-2')
  assert.deepEqual(l.missing(), { coming: [], refused: ['new.csv'] }, 'the server has it: it is part of the flow')
})

test('the server has the file and is making its table: only then there is nothing to read under its name', () => {
  const { l } = loads()
  assert.equal(l.converting('source'), false)
  const { sent } = l.send('source', FILE, () => {})
  sent(1)
  assert.equal(l.converting('source'), false, 'the rows of before are still those of the source')
  l.taken('source')
  assert.equal(l.converting('source'), true)
  l.done('source')
  assert.equal(l.converting('source'), false)
})

test('the editor: a save says what it left out, and «Save and leave» waits for what is coming', () => {
  const editor = read('components/FlowEditor.vue')
  const body = (name) => { const from = editor.indexOf(`function ${name}(`); return editor.slice(from, editor.indexOf('\n}\n', from)) }
  const save = body('saveFlowNow')
  assert.match(save, /const without = leftOut\(\)\n\s*if \(without\) \{[^}]*toast\.warning\(without, 'flow-files'\)\n\s*\} else \{\n\s*tellSaved\(\)/)
  const leave = body('saveAndLeave')
  assert.ok(leave.indexOf('filesOut.value.coming.length') < leave.indexOf('await saveFlow()'))
  assert.match(leave, /if \(filesOut\.value\.refused\.length\) return/, 'refused while it waited: asked again, with the reason')
  // what is refused is in no save: it does not keep the person here for ever
  assert.match(leave, /answerLeaving\(!edited\.value\)/)
  assert.match(body('answerLeaving'), /leaveOpen\.value = leaveWaits\.value = false/)
})

test('the editor: a step linked while the file was on its way has its table when it is there; the old rows do not stand under the new name', () => {
  const editor = read('components/FlowEditor.vue')
  const body = (name) => { const from = editor.indexOf(`function ${name}(`); return editor.slice(from, editor.indexOf('\n}\n', from)) }
  assert.match(body('lookedAt'), /readsFrom\(chainNodes\(\), chainEdges\(\), at, sid\)/)
  assert.match(body('openFile'), /const at = lookedAt\(sid\)\n\s*if \(!at\) return\n\s*const opened = refreshForNode\(at\)/)
  assert.match(body('previewBody'), /fileLoads\.converting\(chain\.sourceNode\.id\)\) return \{ chain, body: null \}/)
  const load = body('loadFile')
  assert.ok(load.indexOf('clearPreview()') > 0 && load.indexOf('clearPreview()') < load.indexOf('await pollConversion('))
  // nobody waits for ever: past its hour the file has failed, and the saves are open again
  const poll = body('pollConversion')
  assert.ok(poll.lastIndexOf("fileFailed(sid, t('flowFiles.tooLong'))") > poll.lastIndexOf('while') && poll.includes("t('flowFiles.tooLong')"))
})

test('the words for the files left out are in every language, with their plurals', async () => {
  const all = {}
  for (const l of ['it', 'en', 'fr', 'de', 'es']) all[l] = (await import(`../i18n/locales/${l}.canvas.ts`)).default.flowFiles
  for (const [l, words] of Object.entries(all)) {
    assert.deepEqual(Object.keys(words).sort(), Object.keys(all.it).sort(), l)
    for (const k of ['savedWithout', 'savedBefore', 'leaveRefused', 'leaveComing']) {
      assert.equal(words[k].split('|').length, 2, `${l} ${k}`)
      assert.equal(words[k].match(/\{names\}/g)?.length, 2, `${l} ${k}`)
    }
  }
})
