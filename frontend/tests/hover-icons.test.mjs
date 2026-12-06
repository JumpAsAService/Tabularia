// The hover language: an icon moves by its meaning in a control, never in a menu entry or an
// option, which are met hundreds of times a day and only tint (DESIGN.md, «Hover language»).
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const css = readFileSync(new URL('../assets/main.css', import.meta.url), 'utf8')
const EXCLUDED = ['[role="menuitem"]', '[role="menuitemradio"]', '[role="menuitemcheckbox"]', '[role="option"]', '.menu-item', '.rm-item']

test('the icon rules exclude every menu entry and option', () => {
  const rules = css.split('\n').filter((l) => l.includes(':where(svg.lucide) {'))
  assert.equal(rules.length, 2, 'the transition rule and the hover rule')
  for (const rule of rules) {
    const [, exclusion = ''] = rule.split(':where(:not(')
    for (const sel of EXCLUDED) assert.ok(exclusion.includes(sel), `${sel} excluded in: ${rule.trim()}`)
  }
})
