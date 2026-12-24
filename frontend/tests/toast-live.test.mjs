import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { countdown, MOST_TOASTS, overflowing, pause, remaining, resume, toastSpots } from '../composables/toastClock.ts'

const read = (p) => readFileSync(new URL(`../${p}`, import.meta.url), 'utf8')

test('a toast that is held keeps the time it had left', () => {
  let c = resume(countdown(6000), 1000)
  assert.equal(remaining(c, 3000), 4000)
  c = pause(c, 3000)
  assert.equal(remaining(c, 60_000), 4000) // held for a minute: nothing is spent
  c = resume(c, 60_000)
  assert.equal(remaining(c, 61_000), 3000)
  assert.equal(remaining(c, 90_000), 0)
  assert.equal(resume(c, 70_000).since, 60_000) // resumed twice: it does not start again
})

test('one or two toasts stand in a column, the newest at the bottom', () => {
  const { spots, height } = toastSpots([40, 60], false)
  assert.deepEqual(spots.map((s) => s.y), [-68, -0])
  assert.equal(height, 108)
  assert.ok(spots.every((s) => !s.behind && s.scale === 1))
})

test('three are a pile, which opens into the same column', () => {
  const piled = toastSpots([40, 40, 40, 40], false)
  assert.deepEqual(piled.spots.map((s) => s.scale), [0.92, 0.92, 0.96, 1])
  assert.deepEqual(piled.spots.map((s) => s.behind), [true, true, true, false])
  assert.deepEqual(piled.spots.map((s) => s.gone), [true, false, false, false])
  assert.equal(piled.height, 58)
  const open = toastSpots([40, 40, 40, 40], true)
  assert.deepEqual(open.spots.map((s) => s.y), [-144, -96, -48, -0])
  assert.equal(open.height, 184)
})

test('a taller card behind shows only its edge: its foot is cut', () => {
  const { spots } = toastSpots([40, 90, 40], false)
  const s = spots[1]
  assert.ok(s.y > 0 && s.clip > 0)
  assert.equal(spots[2].clip, 0)
})

test('past the most, the oldest with nothing to do leaves first', () => {
  const list = Array.from({ length: MOST_TOASTS + 1 }, (_, id) => ({ id, actionLabel: id < 2 ? 'Undo' : undefined }))
  assert.equal(overflowing(list).id, 2)
  assert.equal(overflowing(list.slice(1)), null)
  assert.equal(overflowing(list.map((t) => ({ ...t, actionLabel: 'x' }))).id, 0)
})

test('the action is its own button, the error stays, and the thread stops when held', () => {
  const host = read('components/ui/ToastHost.vue')
  assert.match(host, /class="tact"[^>]*@click\.stop="doIt\(toast, \$event\.detail === 0\)"/)
  assert.match(host, /\.held \.tbar \{ animation-play-state: paused; \}/)
  assert.match(host, /e\.code === 'F8' \|\| \(e\.code === 'KeyN' && e\.altKey/)
  assert.match(host, /aria-live="polite"/)
  const use = read('composables/useToast.ts')
  assert.match(use, /kind === 'error' \? 0/)
  // functions stay out of the serialized state
  assert.doesNotMatch(use, /interface Toast \{[^}]*=>/)
})
