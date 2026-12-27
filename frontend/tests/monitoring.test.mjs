// The Monitoring page (pages/monitoring.vue, composables/monitoringView.ts, monitoringReader.ts;
// docs/specs/monitoring.md).
// Run: npm test
import { test, mock } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const {
  afterAnswer, boardLabel, dayTicks, emptyReason, hasPoints, lastMeasured, linePoints, monitoringColours, monitoringEveryMs, monitoringFormats,
  monitoringOption, roundAxis, stackedPeak,
} = await import('../composables/monitoringView.ts')
const { monitoringReader } = await import('../composables/monitoringReader.ts')
const { PALETTE } = await import('../composables/chartKinds.ts')
const read = (path) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8')

const chart = (series, step = 30_000) => ({ start: 1000, step, series: Object.entries(series).map(([name, values]) => ({ name, values })) })
const none = () => chart({})
const NULLS = { memory_bytes: null, memory_capacity_bytes: null, cpu_cores: null, cpu_capacity_cores: null, capacity: null, running: null, waiting: null, runs: null, failed: null }
const answer = (over = {}) => ({
  status: 'ok', minutes: 60, now: '2026-12-27T21:00:00Z', stats: { ...NULLS, memory_bytes: 5e9, running: 2, runs: 38, failed: 1 },
  charts: { memory: chart({ runs: [1, 2, 3] }), cpu: chart({ cpu: [1, 2, 3] }), jobs: chart({ running: [0, 0, 0] }), runs: none(), previews: none(), storage: chart({ datasets: [9, 9, 9] }) },
  ...over,
})

// ── the answer into series ──

test('a colour belongs to the thing: a missing series moves no other', () => {
  assert.deepEqual(monitoringColours('memory', ['runs', 'previews', 'clickhouse', 'data', 'other']), PALETTE)
  assert.deepEqual(monitoringColours('memory', ['clickhouse', 'other']), [PALETTE[2], PALETTE[4]])
  // the servers somebody added: each a hue of its own, the same whoever else is there
  const [duckdb, chdb, ...added] = monitoringColours('previews', ['duckdb', 'chdb', ...'abcdefg'].map((n) => (n.length > 1 ? n : `clickhouse:${n}`)))
  assert.deepEqual([duckdb, chdb], [PALETTE[0], PALETTE[3]])
  assert.equal(new Set([...PALETTE.slice(0, 4), ...added]).size, 11)
  assert.deepEqual(monitoringColours('previews', ['clickhouse:b', 'duckdb']), [monitoringColours('previews', ['clickhouse:a', 'clickhouse:b'])[1], PALETTE[0]])
})

test('the last measured value, and none where nothing was measured', () => {
  assert.equal(lastMeasured([1, 0, null]), 0)
  assert.equal(lastMeasured([null, null]), null)
  assert.equal(hasPoints(chart({ a: [null, 0] })), true)
  assert.equal(hasPoints(chart({ a: [null, null], b: [] })), false)
  assert.equal(hasPoints(undefined), false)
})

test('points stand at start + step, and a lone one is a dot', () => {
  const points = linePoints(1000, 10, [5, null, 7, 8, null])
  assert.deepEqual(points.map((p) => p.value), [[1000, 5], [1010, null], [1020, 7], [1030, 8], [1040, null]])
  assert.deepEqual(points.map((p) => p.symbol), ['circle', undefined, undefined, undefined, undefined])
})

test('the store does not answer: what was there stays, what Postgres said is new', () => {
  const before = answer()
  const down = { status: 'unreachable', minutes: 60, now: 'later', stats: { ...NULLS, runs: 40, failed: 0 }, charts: { memory: none(), cpu: none(), jobs: none(), runs: chart({ median: [4] }), previews: none(), storage: none() } }
  const shown = afterAnswer(before, down)
  assert.equal(shown.status, 'unreachable')
  assert.deepEqual([shown.stats.memory_bytes, shown.stats.runs, shown.stats.failed], [5e9, 40, 0])
  assert.equal(shown.charts.memory, before.charts.memory)
  assert.equal(shown.charts.runs, down.charts.runs)
  // of another period, or the first: there is nothing to keep
  assert.equal(afterAnswer({ ...before, minutes: 1440 }, down), down)
  assert.equal(afterAnswer(null, down), down)
  assert.equal(afterAnswer(before, { ...before, now: 'later' }).now, 'later')
})

test('an empty chart says why', () => {
  const young = answer({ charts: { memory: none(), cpu: none(), jobs: chart({ running: [null, 0] }), runs: none(), previews: none(), storage: none() } })
  assert.equal(emptyReason('storage', young), 'collecting')
  assert.equal(emptyReason('memory', young), 'collecting')
  assert.equal(emptyReason('runs', young), 'noRuns')
  assert.equal(emptyReason('previews', answer()), 'noPreviews')
  assert.equal(emptyReason('memory', answer({ charts: { ...answer().charts, memory: none() } })), 'noPods')
  assert.equal(emptyReason('storage', answer({ status: 'unreachable' })), 'noAnswer')
  // over a month a point is six hours: one is enough to know that the measures arrive
  assert.equal(emptyReason('memory', { ...young, minutes: 43200 }), 'noPods')
  assert.equal(emptyReason('previews', { ...young, minutes: 43200 }), 'noPreviews')
  assert.equal(emptyReason('memory', { ...young, minutes: 43200, charts: { ...young.charts, jobs: none() } }), 'collecting')
})

// ── the line of what there is ──

test('the peak of the series drawn one on the other', () => {
  assert.equal(stackedPeak([{ values: [1, 5, null] }, { values: [2, null, 9] }]), 9)
  assert.equal(stackedPeak([]), 0)
})

test('an axis ends on a round figure above what it must reach', () => {
  assert.deepEqual(roundAxis(17.6e9), { max: 20e9, interval: 5e9 })
  assert.deepEqual(roundAxis(8.8e9), { max: 10e9, interval: 2e9 })
  for (const top of [1, 3.3, 7e3, 12.1e9, 99, 100, 256e9]) {
    const { max, interval } = roundAxis(top)
    assert.ok(max >= top && max / interval <= 5.0001 && max < top * 1.7, `${top}: ${max} / ${interval}`)
  }
})

test('days are marked at midnight, evenly across the end of a month', () => {
  const end = +new Date(2026, 11, 7, 21, 30)
  const month = dayTicks(end - 30 * 86_400_000, end, 43200).map((t) => new Date(t))
  assert.deepEqual(month.map((d) => d.getDate()), [12, 17, 22, 27, 2, 7])
  assert.ok(month.every((d) => d.getHours() === 0))
  assert.equal(dayTicks(end - 7 * 86_400_000, end, 10080).length, 7)
  assert.equal(dayTicks(end - 3_600_000, end, 60), undefined) // the hours are ECharts' own
})

const ui = { muted: '#888888', panel2: '#111111', border: '#222222', borderSoft: '#333333', text: '#ffffff', danger: '#ff0000' }
const format = monitoringFormats('it')
const board = (over = {}) => ({ id: 'memory', title: 'Memoria', minutes: 60, start: 1000, step: 10, stack: true, unit: format.bytes,
  series: [{ name: 'runs', label: 'Esecuzioni', colour: PALETTE[0], values: [4e9, 6e9] }, { name: 'data', label: 'Database', colour: PALETTE[3], values: [1e9, null] }], ...over })
const option = (over) => monitoringOption(board(over), ui, { animate: false, total: 'Totale', format })

test('the option of a chart: identities, the whole period, the line and its axis', () => {
  const o = option({ limit: { at: 16e9, label: 'Memoria della macchina: 16 GB' } })
  assert.deepEqual(o.series.map((s) => [s.id, s.color]), [['runs', PALETTE[0]], ['data', PALETTE[3]]])
  assert.deepEqual([o.xAxis.min, o.xAxis.max], [1000, 1010])
  assert.equal(o.yAxis.max, 20e9)
  assert.deepEqual(o.series.map((s) => s.markLine.data.length), [1, 0])
  assert.equal(o.animation, false)
  // the line is there however little is used, and never when what there is is not known
  assert.deepEqual(option({ limit: { at: 64e9, label: '' } }).series.map((s) => s.markLine.data.length), [1, 0])
  assert.deepEqual([option().yAxis.max, option().series[0].markLine.data], [null, []])
})

test('the processor is measured against all of it, and past it the axis grows', () => {
  const cpu = (values) => option({ stack: false, full: 8, series: [{ name: 'cpu', label: 'Processore', colour: PALETTE[0], values }] }).yAxis
  assert.deepEqual([cpu([1, 2]).max, cpu([1, 2]).interval], [8, 2])
  assert.equal(cpu([9]).max, 10)
})

test('the tooltip writes a hole as a dash, the total of the others, and no markup of a name', () => {
  const text = option().tooltip.formatter([{ value: [1000, 4e9], seriesName: '<b>', marker: '' }, { value: [1000, null], seriesName: 'Database', marker: '' }])
  assert.match(text, /&lt;b&gt;/)
  assert.match(text, /<b>—<\/b>/)
  assert.match(text, /Totale<\/span><b>4 GB/)
})

test('a chart is read out with its title and the last value of each series', () => {
  assert.equal(boardLabel(board()).replaceAll('\u00a0', ' '), 'Memoria: Esecuzioni 6 GB, Database 1 GB')
  assert.equal(boardLabel(board({ title: 'Processore', unit: (n) => format.percent(n), series: [{ name: 'cpu', label: 'Processore', values: [0.13] }] })), 'Processore: 13%')
})

// ── figures ──

test('the figures, in the language of the interface; a missing one is never 0', () => {
  const plain = (s) => s.replaceAll(/[\u00a0\u202f]/g, ' ')
  const f = monitoringFormats('it')
  assert.deepEqual([4831838208, 16.5e9, 16e9, 620e6, 1.25e12, 0].map((n) => plain(f.bytes(n))), ['4,8 GB', '16,5 GB', '16 GB', '620 MB', '1,3 TB', '0 byte'])
  assert.equal(plain(f.bytes(0, 6e9)), '0 GB')
  assert.equal(plain(f.bytes(500e6, 2e9)), '0,5 GB')
  assert.equal(plain(monitoringFormats('fr').bytes(4.8e9)), '4,8 Go')
  assert.deepEqual([1.5e6, 42e6, 3.4e3].map((n) => plain(f.bytes(n))), ['1,5 MB', '42 MB', '3,4 kB'])
  assert.deepEqual([0.04, 0.2, 1.42, 12.3].map((n) => f.cores(n)), ['0,04', '0,2', '1,4', '12'])
  assert.deepEqual([0.057, 0.42, 1.5, 12.4, 59.7, 80, 3599.9, 3900].map(f.seconds), ['0,057 s', '0,42 s', '1,5 s', '12 s', '1 min', '1 min 20 s', '1 h', '1 h 5 min'])
  assert.deepEqual([0.13, 0.004, 1].map(f.percent), ['13%', '0,4%', '100%'])
  assert.deepEqual([f.bytes(null), f.seconds(null), f.percent(null), f.number(null)], ['—', '—', '—', '—'])
  assert.equal(f.number(5482), '5482')
  assert.match(monitoringFormats('en').tick(Date.UTC(2026, 11, 27, 12), 10080), /Dec 27/)
})

test('the ticks of an axis are all written differently, however small it is', () => {
  const f = monitoringFormats('it')
  for (const write of [f.bytes, f.cores]) {
    for (const top of write === f.bytes ? [1.5e3, 1.25e6, 2e6, 7e8, 1.25e9, 15e9] : [0.02, 0.05, 0.2, 1, 1.5, 6, 32]) {
      for (const parts of [4, 5]) {
        const ticks = Array.from({ length: parts + 1 }, (_, i) => write((top * i) / parts, top))
        assert.equal(new Set(ticks).size, ticks.length, ticks.join(' / '))
      }
    }
  }
})

test('a series taken away that is left alone is drawn all the same', () => {
  // the rule is in the card: what is off is nothing when it would be everything
  assert.match(read('components/monitoring/MonitoringCard.vue'), /const off = computed\(\(\) => \(props\.board\?\.series\.every\(\(s\) => taken\.value\.includes\(s\.name\)\) \? \[\] : taken\.value\)\)/)
})

// ── reading again ──

const settle = async () => { for (let i = 0; i < 5; i++) await Promise.resolve() }
function bench(t, minutes = 60) {
  mock.timers.enable({ apis: ['setTimeout'] })
  t.after(() => mock.timers.reset())
  const b = { asked: [], shown: [], failed: 0, hidden: false }
  b.reader = monitoringReader({
    ask: (m, signal) => new Promise((resolve, reject) => b.asked.push({ m, signal, resolve, reject })),
    show: (a) => b.shown.push(a), fail: () => b.failed++, hidden: () => b.hidden,
  }, minutes)
  b.answer = async (i, a = i) => { b.asked[i].resolve(a); await settle() }
  return b
}

test('the last hour is read every 15 seconds, the others every minute', () => {
  assert.deepEqual([60, 1440, 10080, 43200].map(monitoringEveryMs), [15_000, 60_000, 60_000, 60_000])
})

test('one reading at a time, the next one counted from the answer', async (t) => {
  const b = bench(t)
  b.reader.read()
  mock.timers.tick(60_000)
  b.reader.read()
  assert.equal(b.asked.length, 1)
  await b.answer(0)
  mock.timers.tick(14_999)
  assert.equal(b.asked.length, 1)
  mock.timers.tick(1)
  assert.equal(b.asked.length, 2)
  b.asked[1].reject(new Error('no network'))
  await settle()
  mock.timers.tick(15_000)
  assert.deepEqual([b.failed, b.asked.length], [1, 3]) // an error is tried again
})

test('an answer of the period before is dropped, even one that comes late', async (t) => {
  const b = bench(t)
  b.reader.read()
  b.reader.period(1440)
  assert.equal(b.asked[0].signal.aborted, true)
  await b.answer(1, 'day')
  await b.answer(0, 'hour')
  assert.deepEqual(b.shown, ['day'])
  assert.equal(b.asked[1].m, 1440)
  mock.timers.tick(59_999)
  assert.equal(b.asked.length, 2)
  mock.timers.tick(1)
  assert.equal(b.asked.length, 3)
})

test('nothing is asked while the tab is hidden, and at once when it is back', async (t) => {
  const b = bench(t)
  b.reader.read()
  await b.answer(0)
  b.hidden = true
  b.reader.seen()
  mock.timers.tick(600_000)
  assert.equal(b.asked.length, 1)
  b.hidden = false
  b.reader.seen()
  assert.equal(b.asked.length, 2)
  await b.answer(1)
  mock.timers.tick(15_000)
  assert.equal(b.asked.length, 3)
})

test('paused it reads nothing by itself, but a period chosen then is read once; gone, nothing more', async (t) => {
  const b = bench(t)
  b.reader.read()
  await b.answer(0)
  b.reader.pause(true)
  b.reader.seen()
  mock.timers.tick(600_000)
  assert.equal(b.asked.length, 1)
  b.reader.period(10080)
  await b.answer(1)
  mock.timers.tick(600_000)
  assert.equal(b.asked.length, 2)
  b.reader.pause(false)
  assert.equal(b.asked.length, 3)
  b.reader.stop()
  assert.equal(b.asked[2].signal.aborted, true)
  await b.answer(2)
  b.reader.seen()
  mock.timers.tick(600_000)
  assert.deepEqual([b.shown.length, b.asked.length], [2, 3])
})

// ── the page ──

test('the charts’ library comes with the drawing, not with the page', () => {
  assert.doesNotMatch(read('pages/monitoring.vue') + read('components/monitoring/MonitoringCard.vue'), /from '(?:echarts|vue-echarts)/)
  assert.match(read('components/monitoring/MonitoringCard.vue'), /defineAsyncComponent\(\(\) => import\('~\/components\/monitoring\/MonitoringPlot\.vue'\)\)/)
})

test('every name the gateway may send has its words in every language', async () => {
  for (const lang of ['en', 'it', 'fr', 'de', 'es']) {
    const words = (await import(`../i18n/catalogs/${lang}.ts`)).default.monitoring
    for (const id of ['memory', 'cpu', 'jobs', 'runs', 'previews', 'storage']) assert.ok(words.chart[id], `${lang} ${id}`)
    for (const id of ['memory', 'cpu', 'jobs', 'failed']) assert.ok(words.tile[id], `${lang} ${id}`)
    for (const m of [60, 1440, 10080, 43200]) assert.ok(words.period[m], `${lang} ${m}`)
    const names = { memory: ['runs', 'previews', 'clickhouse', 'data', 'other'], cpu: ['cpu'], jobs: ['running', 'waiting'], runs: ['median', 'p95'], storage: ['datasets', 'cache', 'raw', 'out'] }
    for (const [id, all] of Object.entries(names)) for (const n of all) assert.ok(words.series[id][n], `${lang} ${id}.${n}`)
    for (const why of ['collecting', 'noAnswer', 'noRuns', 'noPreviews', 'noPods', 'noMeasures']) assert.ok(words.empty[why], `${lang} ${why}`)
  }
})
