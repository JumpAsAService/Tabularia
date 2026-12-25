// Copying a text: the browser's clipboard where the page has one, the older way through a field on
// a plain http address of the company's network, and false when neither did it. And no button of the
// app goes round it: one that does copies nothing over http, and says nothing.
// Run: npm test
import { test, beforeEach } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, globSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

const { copyText } = await import('../composables/useCopyText.ts')
const FRONTEND = fileURLToPath(new URL('..', import.meta.url))

let copied, inPage, focused
function browser({ clipboard, command = () => true }) {
  copied = []; inPage = 0; focused = 'field'
  Object.defineProperty(globalThis, 'navigator', { value: { clipboard }, configurable: true })
  globalThis.document = {
    activeElement: { focus: () => { focused = 'button' } },
    body: { appendChild: () => { inPage++ } },
    createElement: () => {
      const field = { style: {}, value: '', setAttribute() {}, select() { document.selected = field }, remove() { inPage-- } }
      return field
    },
    execCommand: (what) => {
      assert.equal(what, 'copy')
      const ok = command()
      if (ok) copied.push(document.selected.value)
      return ok
    },
  }
}
beforeEach(() => { delete globalThis.document })

test('over https the clipboard of the browser is enough', async () => {
  browser({ clipboard: { writeText: async (t) => { copied.push(`clipboard ${t}`) } } })
  assert.equal(await copyText('a link'), true)
  assert.deepEqual(copied, ['clipboard a link'])
})

test('on a plain http address there is no clipboard: the text goes through a field, at once', async () => {
  browser({ clipboard: undefined })
  const answer = copyText('a password\nwith two lines')
  // before any await: a browser lets it only while the click is being served
  assert.deepEqual(copied, ['a password\nwith two lines'])
  assert.equal(await answer, true)
  assert.equal(inPage, 0, 'nothing is left in the page')
  assert.equal(focused, 'button', 'the focus goes back where it was')
})

test('a browser that refuses both says so', async () => {
  browser({ clipboard: { writeText: async () => { throw new Error('denied') } }, command: () => false })
  assert.equal(await copyText('x'), false)
  browser({ clipboard: undefined, command: () => { throw new Error('gone') } })
  assert.equal(await copyText('x'), false)
  assert.equal(inPage, 0)
})

test('every button of the app copies this way', () => {
  const files = globSync('{components,pages,composables,layouts}/**/*.{vue,ts}', { cwd: FRONTEND })
  assert.ok(files.length > 200, `${files.length} files read`)
  const around = files.filter((f) => f !== 'composables/useCopyText.ts'
    && /navigator\s*\.\s*clipboard|execCommand\(\s*'copy'/.test(readFileSync(FRONTEND + f, 'utf8')))
  assert.deepEqual(around, [])
})
