// The styles without `scoped` reach every page: one written for a class with a common name takes the
// elements of whoever else uses that name. The layer of the flow assistant's drawing was `.ask`, no wider
// than nothing: the Assistant's card of questions and the semantic models' «Ask» went with it.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'

const ROOT = path.join(import.meta.dirname, '..')
const vueFiles = (dir) => fs.readdirSync(path.join(ROOT, dir), { withFileTypes: true, recursive: true })
  .filter((e) => e.isFile() && e.name.endsWith('.vue')).map((e) => path.relative(ROOT, path.join(e.parentPath, e.name)))
const files = ['app.vue', ...['components', 'pages', 'layouts'].flatMap(vueFiles)]

/** The classes a style block styles by themselves: `.name { … }`, a state of it included, nothing around it. */
function bareClasses(css) {
  const found = new Set()
  for (const [, selectors] of css.replace(/\/\*[\s\S]*?\*\//g, '').matchAll(/(?:^|[}{;])\s*([^{}@;]+)\{/g)) {
    for (const one of selectors.split(/,(?![^(]*\))/)) {
      const m = one.trim().match(/^\.([\w-]+)(?:\[[^\]]*\]|::?[\w-]+(?:\([^)]*\))?)*$/)
      if (m) found.add(m[1])
    }
  }
  return found
}

function styles(source) {
  const all = { scoped: new Set(), global: new Set() }
  for (const [, attrs, css] of source.matchAll(/^<style([^>]*)>([\s\S]*?)<\/style>/gm)) {
    for (const c of bareClasses(css)) all[/\bscoped\b/.test(attrs) ? 'scoped' : 'global'].add(c)
  }
  return all
}

// the same element on purpose: the rows' drag lights the crumbs of Explore, picking makes room before its names,
// the selection's bar lifts the toasts
const SHARED = new Set(['crumb', 'asname', 'toasts'])

test('a global rule does not take a class another component styles as its own', () => {
  const byFile = new Map(files.map((f) => [f, styles(fs.readFileSync(path.join(ROOT, f), 'utf8'))]))
  const taken = []
  let globals = 0
  for (const [file, { global }] of byFile) {
    for (const name of global) {
      globals++
      if (SHARED.has(name)) continue
      for (const [other, { scoped }] of byFile) if (other !== file && scoped.has(name)) taken.push(`${file}: .${name} is also ${other}'s`)
    }
  }
  assert.ok(globals > 20, 'the global rules are read')
  assert.deepEqual(taken, [])
})

test('the list of the datasources beside the Assistant scrolls inside its panel', () => {
  // what a <details> holds is laid out by its ::details-content box, not by the <details>
  const css = fs.readFileSync(path.join(ROOT, 'pages/chat.vue'), 'utf8')
  assert.match(css, /\.rail::details-content \{[^}]*display: flex;[^}]*min-height: 0;/)
  assert.match(css, /@supports not selector\(::details-content\)/)
})
