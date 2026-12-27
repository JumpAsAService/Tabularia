// The week of a cron expression (composables/cronWeek.ts) and the strip that draws it. The server
// decides when a schedule fires: its own cases (gateway-go/internal/cron/testdata) hold this
// reading to it, and what is not a plain form must have no week at all.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const {
  changedHours, clockTime, cronWeek, dailyCron, EVERY_DAY, hourCompany, loadShade, nudgeTime, onlyTime, quarterAt, toggleCronDay, weekFirings, weekLoad,
} = await import('../composables/cronWeek.ts')
const read = (p) => readFileSync(new URL(`../${p}`, import.meta.url), 'utf8')
const CASES = JSON.parse(readFileSync(new URL('../../gateway-go/internal/cron/testdata/croniter.json', import.meta.url), 'utf8'))

/** The next `n` launches after `start` (UTC, ISO), read off the week by the clock of a zone `offset` minutes away. */
function nextOf(week, start, offset, n) {
  const out = []
  const t = new Date(Math.floor((Date.parse(start) + offset * 60000) / 60000) * 60000)
  while (out.length < n) {
    t.setUTCMinutes(t.getUTCMinutes() + 1)
    if (week.days.includes((t.getUTCDay() + 6) % 7) && week.hours.includes(t.getUTCHours()) && week.minutes.includes(t.getUTCMinutes())) out.push(t.toISOString().slice(0, 16))
  }
  return out
}

test('it fires when the server says, on every case of the server that has a week', () => {
  const seen = new Set()
  for (const c of CASES) {
    const week = cronWeek(c.expr)
    if (!c.valid) { assert.equal(week, null, c.expr); continue }
    // the zones without a change of the clocks: a week is the same all year there
    if (!week || !['UTC', 'Asia/Kolkata'].includes(c.zone)) continue
    seen.add(c.expr)
    assert.deepEqual(nextOf(week, c.start, c.zone === 'UTC' ? 0 : 330, c.next.length), c.next.map((s) => s.slice(0, 16)), `${c.expr} ${c.zone} ${c.start}`)
  }
  assert.deepEqual([...seen].sort(), [
    '* * * * *', '*/15 * * * *', '*/20 1-3 * * *', '*/5 * * * *', '*/7 */5 * * *', '0 * * * *', '0 0 * * 0', '0 0 * * 0-7', '0 0 * * 7',
    '0 1 * * *', '0 2 * * *', '0 3 * * *', '0,30 * * * *', '1-5/2 * * * *', '10-50/20 3 * * *', '15 1-3 * * *', '30 1 * * *', '30 2 * * *',
  ])
})

test('no week where the week is not the whole story, or the form is not a plain one', () => {
  for (const e of ['', '0 3 1 * *', '0 3 * 1 *', '0 3 L * *', '0 3 1W * *', '0 3 * * 1#2', '0 3 * * l5', '@daily', '0 3 ? * *', '0 3 * * mon', '0 3 * *', '0 3 * * * 0',
    '5/15 * * * *', '5-1 * * * *', '5-5 * * * *', '0 3 * * 1-7/2', '0 3 * * 8', '60 3 * * *', '0 24 * * *', '*/0 * * * *', '1,,2 * * * *', '-1 3 * * *']) assert.equal(cronWeek(e), null, e)
  assert.deepEqual(cronWeek('  5   4  *  * 5-7 '), { minutes: [5], hours: [4], days: [4, 5, 6] })
})

test('only once a day at one time can be moved, and it is written back as it was', () => {
  assert.equal(onlyTime(cronWeek('15 4 * * 1')), 255)
  for (const e of ['0 4,5 * * *', '0,30 4 * * *', '0 * * * *', '0 3 1 * *']) assert.equal(onlyTime(cronWeek(e)), null, e)
  for (const e of ['0 3 * * *', '45 23 * * 0', '7 6 * * 1-5', '0 6 * * 0,6', '30 12 * * 1,3,5', '0 0 * * 0-2,5']) {
    const week = cronWeek(e)
    assert.equal(dailyCron(onlyTime(week), week.days), e)
  }
  assert.equal(dailyCron(615, EVERY_DAY), '15 10 * * *')
})

test('a day goes in and out, the rest of the expression stays as it was typed, and one day always stays', () => {
  assert.equal(toggleCronDay('0 3 * * *', 6), '0 3 * * 1-6')
  assert.equal(toggleCronDay('*/20 08-18 * * 1-5', 5), '*/20 08-18 * * 1-6')
  assert.equal(toggleCronDay('0 3 * * 1-6', 6), '0 3 * * *')
  assert.equal(toggleCronDay('0 6 * * 1', 0), '0 6 * * 1')
  assert.equal(toggleCronDay('0 3 1 * *', 0), '0 3 1 * *')
})

test('the hand and the arrows go by quarters of an hour, inside the day', () => {
  assert.deepEqual([-1, 0, 0.1771, 0.5, 0.999, 3].map(quarterAt), [0, 0, 255, 720, 1425, 1425])
  assert.deepEqual([nudgeTime(307, 15), nudgeTime(307, -15), nudgeTime(180, 15), nudgeTime(180, -60), nudgeTime(30, -60), nudgeTime(1425, 15)], [315, 300, 195, 120, 0, 1425])
  assert.equal(clockTime(255), '04:15')
})

const LOAD = (cells, cap = 2) => ({ days: 7, timezone: 'UTC', worker_capacity: cap, total_schedules: 1, total_firings: 1, collisions: [], cells: cells.map(([weekday, hour, count, peak_concurrent, critical = false]) => ({ weekday, hour, count, peak_concurrent, critical })) })

test('the schedule being changed is not company for itself', () => {
  const load = LOAD([[0, 3, 1, 1], [1, 3, 4, 3, true], [2, 3, 2, 2]])
  const all = weekLoad(load), less = weekLoad(load, cronWeek('0 3 * * *'))
  assert.deepEqual([all[3].count, all[27].count, all[51].count], [1, 4, 2])
  assert.deepEqual([less[3].count, less[27].count, less[51].count], [0, 3, 1])
  assert.equal(all[27].critical, true)
  assert.deepEqual([less[3].crowded, less[27].crowded, less[51].crowded], [false, true, false])
  assert.equal(weekLoad(load, cronWeek('0 4 * * *'))[3].count, 1)
  assert.equal(weekLoad(null).length, 168)
})

test('the others are not blamed for a full minute this schedule is part of', () => {
  const own = cronWeek('0 7 * * 1'), at = (cells, collisions = []) => weekLoad({ ...LOAD(cells), collisions }, own)[7]
  const over = (minute, count) => ({ weekday: 0, hour: 7, minute, count, queued: count - 2, schedules: [] })
  // it and two more at 07:00, one at 07:40: moved away, nobody waits; back there, it would
  for (const known of [[over(0, 3)], []]) assert.deepEqual(at([[0, 7, 4, 3, true]], known), { count: 3, peak: 2, critical: false, crowded: true })
  // it and one more at 07:00, one at 07:40: there is room for it
  assert.deepEqual(at([[0, 7, 3, 2]]), { count: 2, peak: 1, critical: false, crowded: false })
  // three others at 07:40 wait without it as well, and the minute of the server says it
  assert.deepEqual(at([[0, 7, 4, 3, true]], [over(40, 3)]), { count: 3, peak: 3, critical: true, crowded: true })
  // it is alone, or beside one that is never in its minute
  assert.deepEqual(at([[0, 7, 1, 1]]), { count: 0, peak: 0, critical: false, crowded: false })
  assert.deepEqual(at([[0, 7, 2, 1]]), { count: 1, peak: 1, critical: false, crowded: false })
})

test('the strip is there for every expression: the field one writes in never moves', () => {
  const dialog = read('components/ui/ScheduleDialog.vue'), strip = read('components/ui/WeekStrip.vue')
  assert.match(dialog, /<div class="sd-week">\s+<WeekStrip /)
  assert.match(strip, /weekless \? \$t\('weekStrip\.noWeek'\)/)
})

test('a press on the week leaves the focus on the column, for the arrows, and its sentence is no hour', () => {
  const strip = read('components/ui/WeekStrip.vue')
  assert.match(strip, /@mousedown="placeable && \$event\.preventDefault\(\)"/)
  assert.match(strip, /nextTick\(\(\) => column\.value\?\.focus\(/)
  assert.match(strip, /\.ws-note \{[^}]*pointer-events: none/)
})

test('an hour is busy when the workers are all taken in one of its minutes', () => {
  const hours = weekLoad(LOAD([[0, 6, 5, 3, true], [1, 6, 2, 2], [2, 6, 2, 1]]))
  assert.deepEqual([hours[6].critical, hours[30].critical, hours[54].critical], [true, false, false])
  assert.deepEqual([hours[6].crowded, hours[30].crowded, hours[54].crowded], [true, true, false])
  assert.deepEqual(hourCompany(hours, 6 * 60 + 45, [0, 1]), { most: 5, every: false, crowded: true })
  assert.deepEqual(hourCompany(hours, 6 * 60, [2]), { most: 2, every: true, crowded: false })
  assert.deepEqual(hourCompany(hours, 7 * 60, EVERY_DAY), { most: 0, every: true, crowded: false })
})

test('one launch alone is seen beside a full hour, and only the hours that changed are told', () => {
  assert.equal(loadShade(0, 9), 0)
  assert.ok(loadShade(1, 100) > 0.2 && loadShade(1, 100) < loadShade(50, 100))
  assert.equal(loadShade(4, 4), 1)
  assert.deepEqual(changedHours(weekLoad(LOAD([[0, 3, 1, 1], [0, 4, 1, 1]])), weekLoad(LOAD([[0, 4, 1, 1], [6, 23, 1, 1]]))), [3, 167])
  assert.equal(weekFirings(cronWeek('*/15 * * * *')), 672)
})

test('the strip travels for the pointer alone, and only by transform and opacity', () => {
  const strip = read('components/ui/WeekStrip.vue'), css = strip.slice(strip.indexOf('<style'))
  assert.match(strip, /still\.value = !byHand\(\)/)
  assert.match(css, /\.ws\.still :is\([^)]*\.ws-col, \.ws-say[^{]*\{ transition: none; \}/)
  for (const [, list] of css.matchAll(/transition: ([^;]+);/g)) assert.doesNotMatch(list, /\b(all|left|top|right|width|height)\b/, list)
  assert.match(css, /prefers-reduced-motion: reduce/)
})

test('the page draws the load without leaving the drawing, and reads it again once a schedule is saved', () => {
  const page = read('pages/flows.vue'), box = read('components/ui/ScheduleLoad.vue')
  assert.match(page, /scheduleFor\.value = null\s+plannedLoad\.value\?\.reload\(\)/)
  assert.doesNotMatch(box, /echarts/)
  assert.match(box, /if \(mine !== asked\) return false/)
  // the two kinds the server counts say so; the others do not
  for (const p of ['pages/flows.vue', 'pages/datasources.vue']) assert.match(read(p), /<ScheduleDialog[^>]*\scounted\s/)
  for (const p of ['pages/flow-group.vue', 'pages/script.vue', 'pages/sql-script.vue', 'pages/semantic-models/[id].vue']) assert.doesNotMatch(read(p), /<ScheduleDialog[^>]*\scounted\s/)
})
