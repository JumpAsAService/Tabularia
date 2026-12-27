// The download of a dashboard (pages/dashboard.vue): the wait is on the button that asked, the end
// is a toast, and nothing on the page moves for either.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const page = readFileSync(new URL('../pages/dashboard.vue', import.meta.url), 'utf8')

test('no line in the flow of the page: the tiles stay where they are', () => {
  assert.doesNotMatch(page, /v-if="downloading && !wall"|downloadError/)
})

test('the outcome is a toast, one for the file, the failure with its reason', () => {
  assert.match(page, /toast\.success\(t\('dashboard\.downloadReady'\), \{ key: 'dashboard-file' \}\)/)
  assert.match(page, /toast\.error\(t\(format === 'pdf' \? 'dashboard\.downloadPdfFailed' : 'dashboard\.downloadImageFailed', \{ error: errMessage\(e\) \}\), \{ key: 'dashboard-file' \}\)/)
})

test('the asking button keeps the focus while it waits: it says so, and is not disabled', () => {
  for (const format of ['pdf', 'png']) {
    assert.ok(page.includes(`:disabled="!canDownload && downloading !== '${format}'" :aria-disabled="downloading === '${format}' || undefined" :aria-busy="downloading === '${format}'"`), format)
  }
  // a second press while it waits starts nothing
  assert.match(page, /if \(dashboardId\.value == null \|\| !canDownload\.value\) return/)
})
