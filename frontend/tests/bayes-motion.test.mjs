// What moves in the Bayesian editor, worked out on plain data: where the nodes slide from, which ones
// changed, which lines of the program are new (composables/bayesMotion.ts), and the form of a prior
// that turns into the next one (composables/priorMorph.ts). Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const { bayesSlideFrom, bayesChanged, linesAdded } = await import('~/composables/bayesMotion.ts')
const { priorForm, canMorph, blendForms, curvePaths, binBar, axisX } = await import('~/composables/priorMorph.ts')

const node = (id, x, y, parentNode) => ({ id, position: { x, y }, ...(parentNode ? { parentNode } : {}) })

test('a node that goes into a box starts from where it was, seen from the box', () => {
  const was = new Map([['mu', { x: 100, y: 50 }], ['box', { x: 300, y: 20 }]])
  assert.deepEqual(bayesSlideFrom(was, [node('box', 300, 20), node('mu', 10, 40, 'box')]), [
    { id: 'mu', from: { x: -200, y: 30 }, to: { x: 10, y: 40 } },
  ])
})

test('a node inside a box that moves goes with it, and what stays put is left out', () => {
  const was = new Map([['mu', { x: 110, y: 60 }], ['box', { x: 100, y: 20 }], ['y', { x: 0, y: 0 }]])
  assert.deepEqual(bayesSlideFrom(was, [node('box', 200, 20), node('mu', 10, 40, 'box'), node('y', 0, 0)]).map(s => s.id), ['box'])
})

test('a new node does not slide; a copy starts from its original', () => {
  const was = new Map([['mu', { x: 100, y: 50 }]])
  const next = [node('mu', 100, 50), node('mu_2', 140, 90)]
  assert.deepEqual(bayesSlideFrom(was, next), [])
  assert.deepEqual(bayesSlideFrom(was, next, { id: 'mu_2', from: 'mu' }), [{ id: 'mu_2', from: { x: 100, y: 50 }, to: { x: 140, y: 90 } }])
})

test('what changed: edited and new nodes and boxes, not the removed ones', () => {
  const was = { nodes: [{ id: 'a', v: 1 }, { id: 'b', v: 1 }, { id: 'gone' }], plates: [{ id: 'p', index: 'g' }] }
  const is = { nodes: [{ id: 'a', v: 1 }, { id: 'b', v: 2 }, { id: 'c' }], plates: [{ id: 'p', index: 'h' }] }
  assert.deepEqual(bayesChanged(was, is), ['p', 'b', 'c'])
  assert.deepEqual(bayesChanged(was, was), [])
})

test('the new lines of a program: written, changed, never the ones only pushed down', () => {
  assert.deepEqual(linesAdded('a\nb\nc', 'a\nx\nb\nc'), [2])
  assert.deepEqual(linesAdded('a\nb\nc', 'a\nB\nc'), [2])
  assert.deepEqual(linesAdded('a\nb\nc', 'a\nc'), [])
  assert.deepEqual(linesAdded('a\nb', 'a\n\nb\nnew'), [4], 'an empty line is not news')
  assert.deepEqual(linesAdded('a', 'a'), [])
  assert.deepEqual(linesAdded('a', 'x\n'.repeat(1300)), [], 'a very long program is not compared')
})

const answer = (kind, x, y, q = { q5: 0, q50: 1, q95: 2 }) => ({ kind, x: Float64Array.from(x), y: Float64Array.from(y), quantiles: q })

test('a prior\'s form: heights as shares of the highest, none where there is nothing to turn', () => {
  assert.deepEqual(priorForm(answer('curve', [0, 1, 2], [1, 4, 2])), { kind: 'curve', x: [0, 1, 2], y: [0.25, 1, 0.5], marks: [0, 1, 2] })
  assert.equal(priorForm(null), null)
  assert.equal(priorForm(answer('curve', [0, 1], [Infinity, 1])), null)
  assert.equal(priorForm(answer('curve', [0, 1], [0, 0])), null)
  assert.equal(priorForm({ kind: 'point' }), null)
})

test('only forms of the same kind and size turn into each other', () => {
  const c = priorForm(answer('curve', [0, 1, 2], [1, 2, 1]))
  assert.ok(canMorph(c, priorForm(answer('curve', [0, 10, 20], [1, 2, 1]))))
  assert.ok(!canMorph(c, priorForm(answer('curve', [0, 1], [1, 2]))))
  assert.ok(!canMorph(c, priorForm(answer('histogram', [0, 1, 2], [1, 2]))))
  assert.ok(!canMorph(c, null))
})

test('the blend is the old form at 0, the new one at 1', () => {
  const a = priorForm(answer('curve', [0, 1], [1, 2]))
  const b = priorForm(answer('curve', [0, 11], [2, 1], { q5: 1, q50: 3, q95: 10 }))
  assert.deepEqual(blendForms(a, b, 0), a)
  assert.deepEqual(blendForms(a, b, 1), b)
  assert.deepEqual(blendForms(a, b, 0.5), { kind: 'curve', x: [0, 6], y: [0.75, 0.75], marks: [0.5, 2, 6] })
})

test('the drawing: the old form on wider axes is narrower, a gap breaks the line, bars stand on the floor', () => {
  const ax = { x0: 0, x1: 10, width: 100, top: 10, floor: 60 }
  assert.equal(axisX(5, ax), 50)
  const p = curvePaths([0, 1, 2], [0, 1, 0], ax)
  assert.equal(p.d.trim(), 'M0.00 60.00 L10.00 10.00 L20.00 60.00')
  assert.ok(p.area.endsWith('L20.00 60 L0.00 60 Z'))
  assert.equal(curvePaths([0, 1, 2], [0, NaN, 1], ax).d.match(/M/g).length, 2)
  const bar = binBar([0, 1, 2], [1, 0.5], 1, ax)
  assert.equal(bar.y + bar.h, 60)
  assert.equal(bar.h, 25)
})
