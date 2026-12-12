import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

// A semantic model in the lineage page (docs/specs/semantic-models.md, «Around it»): drawn as a node of its
// own with Explore's cube, opened in its designer, found by the picker and told in the five languages.

const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8')
const page = read('../pages/lineage.vue')
const catalogs = {
  en: (await import('../i18n/locales/en.gen.ts')).default, it: (await import('../i18n/locales/it.gen.ts')).default,
  fr: (await import('../i18n/locales/fr.gen.ts')).default, de: (await import('../i18n/locales/de.gen.ts')).default,
  es: (await import('../i18n/locales/es.gen.ts')).default,
}

test('the page draws a model with the cube, opens it in its designer and picks it as a centre', () => {
  assert.match(page, /semantic_model: \{ label: t\('lineage\.nodeSemanticModel'\), icon: Cuboid/)
  assert.match(page, /navigateTo\(`\/semantic-models\/\$\{id\}`\)/)
  assert.match(page, /semantic_model: 'semantic'/) // the search's kind → the centre's type
  assert.match(page, /semantic: 'semantic'/) // the centre's type → the node's prefix: «semantic:12»
  assert.match(page, /'stream_consumer', 'semantic_model', 'container'/) // the kind filter
})

test('what the page says of a model is said in every language', () => {
  for (const [lang, c] of Object.entries(catalogs)) {
    for (const k of ['nodeSemanticModel', 'semanticNotPublished', 'semanticMode_live', 'semanticMode_materialized', 'semanticTables']) {
      assert.ok(c.lineage?.[k], `${lang}: lineage.${k}`)
    }
    assert.ok(c.projectBrowser?.depKind_semantic_model?.includes('|'), `${lang}: projectBrowser.depKind_semantic_model`)
  }
})
