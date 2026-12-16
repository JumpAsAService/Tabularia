// The semantic models are a preview, off unless the installation switches them on
// (docs/specs/semantic-models.md, «Preview switch»): what the pages read from /system/info, and the places in the code that
// hide the models when it says no (a moved line would bring them back unseen).
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { readFileSync } from 'node:fs'

register('./alias-hooks.mjs', import.meta.url)
const { semanticPreviewOn } = await import('../composables/semanticPreview.ts')
const read = (path) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8')

test('only an installation that says so has the models: not knowing counts as off', () => {
  assert.equal(semanticPreviewOn({ semantic_preview: true }), true)
  assert.equal(semanticPreviewOn({ semantic_preview: false }), false)
  assert.equal(semanticPreviewOn({}), false)
  assert.equal(semanticPreviewOn(null), false)
  assert.equal(semanticPreviewOn(undefined), false)
})

test('the navigation to the models is hidden while the preview is off', () => {
  const browser = read('components/ProjectBrowser.vue')
  // «New → Semantic model» and both ways to import a model's file
  assert.match(browser, /v-if="semanticPreview\.on\.value" class="menu-item" data-new-semantic/)
  assert.match(browser, /v-if="semanticPreview\.on\.value && currentId !== null[^"]*" class="menu-item" data-import-semantic/)
  assert.match(browser, /<button v-if="semanticPreview\.on\.value" data-import-semantic/)
})

test('the pages of the models say it is a preview switched off, and read nothing of the model', () => {
  const page = read('pages/semantic-models/[id].vue')
  assert.match(page, /<SemanticPreviewOff v-else-if="preview\.settled\.value && !preview\.on\.value" \/>/)
  // an info that could not be read is not «switched off»: it says it could not be read
  assert.match(page, /<div v-if="preview\.failed\.value" class="loaderr">/)
  assert.match(read('composables/useSemanticPreview.ts'), /failed: computed\(\(\) => settled\.value && info\.value === null\)/)
  assert.match(page, /<div v-else-if="preview\.on\.value" class="sm">/)
  assert.match(page, /preview\.load\(\)\.then\(\(i\) => \{ if \(semanticPreviewOn\(i\)\) \{ void loadCatalog\(\); void load\(\) \} \}\)/)
  const notice = read('components/semantic/SemanticPreviewOff.vue')
  assert.match(notice, /semanticModels\.previewOff/)
})

test('the designers of dashboards and reports do not offer a model as a source', () => {
  assert.match(read('pages/dashboard-design.vue'), /<template v-if="semanticPreview\.on\.value" #data-extra><DdModelFields/)
  const dialog = read('components/report/designer/RdDatasetDialog.vue')
  assert.match(dialog, /semanticPreview\.on\.value \|\| draft\.value\?\.kind === 'semantic_model'/)
})

test('every language says it, in the page, in the panel and in the group of the panel', () => {
  for (const l of ['en', 'it', 'de', 'es', 'fr']) {
    const s = read(`i18n/locales/${l}.gen.ts`)
    for (const key of ['"previewOff"', '"previewOffHint"', '"previewUnknown"', '"semantic_preview_enabled"']) {
      assert.ok(s.includes(key), `${l}: ${key}`)
    }
    assert.match(s, /"semantic": \{\n\s+"title"/, `${l}: the panel's group`)
  }
})
