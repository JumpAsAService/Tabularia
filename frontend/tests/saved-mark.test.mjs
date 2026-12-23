// «Save» wears a tick once what was on the page is saved (composables/useSaved.ts), and only then.
// Run: npm test
import { test, mock } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { readFileSync } from 'node:fs'

register('./alias-hooks.mjs', import.meta.url)
const { effectScope } = await import('vue')
const { SAVED_MS, useSaved } = await import('../composables/useSaved.ts')
const read = (path) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8')

test('the tick stays a moment, a second save starts it again, and it goes with the page', () => {
  mock.timers.enable({ apis: ['setTimeout'] })
  const scope = effectScope()
  const { saved, tellSaved } = scope.run(() => useSaved())
  assert.equal(saved.value, null)
  tellSaved(7)
  assert.equal(saved.value, 7)
  mock.timers.tick(SAVED_MS - 1)
  tellSaved(8)
  mock.timers.tick(SAVED_MS - 1)
  assert.equal(saved.value, 8)
  mock.timers.tick(1)
  assert.equal(saved.value, null)
  tellSaved()
  scope.stop()
  mock.timers.tick(SAVED_MS)
  assert.equal(saved.value, true) // nobody is there to see it change
  mock.timers.reset()
})

const PAGES = ['components/FlowEditor.vue', 'components/admin/ShareLinksSection.vue', 'pages/bayes-model.vue', 'pages/data-api.vue', 'pages/datasources.vue', 'pages/flow-group.vue',
  'pages/notebook-edit.vue', 'pages/notebook.vue', 'pages/report-design.vue', 'pages/script.vue', 'pages/semantic-models/[id].vue', 'pages/sql-script.vue']
test('every page that saves says so beside its message of success, never in a catch', () => {
  for (const page of PAGES) {
    const told = [...read(page).matchAll(/^ *tellSaved\(.*\)\n(.*)$/gm)]
    assert.ok(told.length, page)
    for (const [, next] of told) assert.match(next, /toast\.success|setStatus\(.*'ok'\)/, page)
  }
})
