// A run told on the nodes of the canvas (composables/flowRunSteps.ts, useRunSteps.ts, components/ui/RunSteps.vue):
// which node each run of the server's is the step of, what its state says, which part of the canvas works for it,
// and what is not told because nobody knows it.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { readFileSync } from 'node:fs'

register('./alias-hooks.mjs', import.meta.url)
const { nodeOfRun, stepOf, stepsOf, stepPart } = await import('../composables/flowRunSteps.ts')
const read = (path) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8')

const FLOW = 7
const run = (more) => ({ id: 1, kind: 'flow', flow_id: FLOW, status: 'STARTED', rows_written: null, error: null, publish_name: null, datasource_id: null, destination: null, email: null, script: null, parent_run_id: 100, ...more })
const out = (id, data) => ({ id, type: 'output', data: { destType: 'datasource', ...data } })
const ask = (r, nodes) => nodeOfRun(run(r), nodes, FLOW)

test('a script and a model write their node in the run: it is that one, or none', () => {
  const nodes = [{ id: 'scr', type: 'script' }, { id: 'mod', type: 'model' }]
  assert.equal(ask({ kind: 'script', script: '{"node_id":"scr"}' }, nodes), 'scr')
  assert.equal(ask({ kind: 'model', script: '{"node_id":"mod"}' }, nodes), 'mod')
  assert.equal(ask({ kind: 'script', script: '{"node_id":"gone"}' }, nodes), null, 'a node taken away since')
  assert.equal(ask({ kind: 'script', script: 'not json' }, nodes), null)
})

test('an Output is told by the name it publishes under, when one alone has it', () => {
  const two = [out('a', { name: 'Agents' }), out('b', { name: ' Areas ' })]
  assert.equal(ask({ publish_name: 'Agents' }, two), 'a')
  assert.equal(ask({ publish_name: 'Areas' }, two), 'b')
  assert.equal(ask({ publish_name: 'Agents' }, [out('a', { name: 'Agents' }), out('b', { name: 'Agents' })]), null, 'two of the same name: no sign')
  assert.equal(ask({ publish_name: 'Agents 2026' }, [out('a', { name: 'Agents {year}' })]), 'a', 'the only one there is')
  assert.equal(ask({}, two), null, 'a run that names nothing')
})

test('the other destinations are told by the table, the key, the file, the subject', () => {
  const db = [out('a', { destType: 'database', table: 'sales', connectionId: 1 }), out('b', { destType: 'database', table: 'sales', connectionId: 2 })]
  assert.equal(ask({ destination: '{"type":"database","table":"sales","connection_id":2}' }, db), 'b')
  assert.equal(ask({ destination: '{"type":"database","table":"sales"}' }, db), null)
  const mixed = [out('d', { name: 'x' }), out('s', { destType: 's3', s3Key: 'a.csv' }), out('t', { destType: 's3', s3Key: 'b.csv' }), out('m', { destType: 'email', emailSubject: 'Hello' })]
  assert.equal(ask({ destination: '{"type":"s3","key":"b.csv","bucket":"k"}' }, mixed), 't')
  assert.equal(ask({ email: '{"subject":"another day"}' }, mixed), 'm')
})

test('a refresh by its datasource, another flow’s runs by the node that runs it', () => {
  const nodes = [{ id: 'r', type: 'refresh', data: { datasourceId: 3 } }, { id: 'f', type: 'runflow', data: { flowId: 9 } }, out('o', { name: 'Agents' })]
  assert.equal(ask({ kind: 'ingest', flow_id: null, datasource_id: 3 }, nodes), 'r')
  assert.equal(ask({ kind: 'ingest', flow_id: null, datasource_id: 4 }, nodes), null)
  assert.equal(ask({ flow_id: 9, publish_name: 'Agents' }, nodes), 'f', 'the same name in the other flow is not this Output')
  assert.equal(ask({ flow_id: 11, publish_name: 'Agents' }, nodes), null)
})

test('a state is what the run says, and its clock does not jump with the server’s whole seconds', () => {
  const at = (status, more, now, was) => stepOf(run({ status, ...more }), now, was)
  const queued = at('PENDING', {}, 1000)
  assert.deepEqual([queued.state, queued.rows], ['queued', null])
  const work = at('STARTED', {}, 4000, queued)
  assert.deepEqual([work.state, work.since], ['work', 4000], 'the time in the queue is not time at work')
  const on = at('STARTED', { progress: { phase: 'reading', seconds: 2, rows: 500 } }, 6900, work)
  assert.deepEqual([on.since, on.rows], [4000, 500], 'within a second and a half it is the same clock')
  assert.equal(at('STARTED', { progress: { phase: 'reading', seconds: 60 } }, 6900, work).since, -53100, 'a page opened late takes the server’s')
  assert.equal(at('STARTED', { progress: { phase: 'saving', seconds: 3 } }, 7000, on).rows, 500, 'a look without a count does not take it back')
  const done = at('SUCCESS', { rows_written: 40 }, 8000, on)
  assert.deepEqual([done.state, done.rows], ['done', 40])
  assert.deepEqual([at('FAILURE', { error: 'no' }, 8000, on)].map((s) => [s.state, s.rows, s.error]), [['failed', null, 'no']])
})

test('an orchestration: its runs in their order, whatever order they come in', () => {
  const nodes = [{ id: 'scr', type: 'script' }, out('a', { name: 'A' }), out('b', { name: 'B' })]
  const runs = [run({ id: 12, publish_name: 'A' }), run({ id: 11, kind: 'script', script: '{"node_id":"scr"}', status: 'SUCCESS', rows_written: 5 })]
  const { steps, lost } = stepsOf(runs, nodes, FLOW, 1000)
  assert.deepEqual([...steps].map(([id, s]) => [id, s.state]), [['scr', 'done'], ['a', 'work']])
  assert.equal(lost, false)
  // a later page of the history without the first ones keeps what was known
  const next = stepsOf([run({ id: 13, publish_name: 'B' })], nodes, FLOW, 2000, steps)
  assert.deepEqual([...next.steps.keys()], ['scr', 'a', 'b'])
})

test('what no node answers for is said to be unknown while it works, and only then', () => {
  const nodes = [out('a', { name: 'A' }), out('b', { name: 'A' })]
  assert.equal(stepsOf([run({ publish_name: 'A' })], nodes, FLOW, 0).lost, true)
  assert.equal(stepsOf([run({ publish_name: 'A', status: 'SUCCESS' })], nodes, FLOW, 0).lost, false)
  assert.equal(stepsOf([run({ publish_name: 'A' })], nodes, FLOW, 0).steps.size, 0)
})

test('«Run flow» is over when another node’s step follows, not when one of its runs is', () => {
  const nodes = [{ id: 'f', type: 'runflow', data: { flowId: 9 } }, out('o', { name: 'A' })]
  const first = run({ id: 11, flow_id: 9, status: 'SUCCESS', rows_written: 3 })
  const state = (...runs) => stepsOf(runs, nodes, FLOW, 0).steps.get('f').state
  assert.equal(state(first), 'work')
  assert.equal(state(first, run({ id: 12, flow_id: 9 })), 'work')
  assert.equal(state(first, run({ id: 12, publish_name: 'A' })), 'done')
  assert.equal(state(first, run({ id: 12, flow_id: 9, status: 'FAILURE', error: 'x' })), 'failed')
  assert.equal(stepsOf([first], nodes, FLOW, 0).steps.get('f').rows, null, 'how many rows of which of its Outputs: not said')
})

test('the part of a step stops at the ones that hand on a table of their own, and takes a loop whole', () => {
  const nodes = [{ id: 's', type: 'source' }, { id: 'x', type: 'operation' }, { id: 'scr', type: 'script' }, { id: 'loop', type: 'foreach' }, { id: 'in', type: 'operation', parentNode: 'loop' }, { id: 'o', type: 'output' }, { id: 'r', type: 'refresh' }]
  const e = (source, target, targetHandle = 'left') => ({ id: `${source}>${target}`, source, target, targetHandle })
  const edges = [e('s', 'x'), e('x', 'scr'), e('scr', 'loop'), e('loop', 'o'), e('r', 'o', 'seq-in')]
  const part = (id) => { const p = stepPart(nodes, edges, id); return [[...p.nodes].sort(), [...p.edges].sort()] }
  assert.deepEqual(part('o'), [['in', 'loop', 'o'], ['loop>o', 'scr>loop']])
  assert.deepEqual(part('scr'), [['s', 'scr', 'x'], ['s>x', 'x>scr']])
  assert.deepEqual(part('r'), [['r'], []])
  // to start it needed all of them: nothing behind it is still to be reached
  assert.deepEqual([...stepPart(nodes, edges, 'o', true).nodes].sort(), ['in', 'loop', 'o', 'r', 's', 'scr', 'x'])
})

test('the run asks nothing of its own clock: the editor’s looks carry it, and a hidden page asks nothing', () => {
  const steps = read('composables/useRunSteps.ts')
  assert.doesNotMatch(steps, /setInterval/)
  assert.match(steps, /document\.hidden && !over/)
  assert.match(steps, /search\(\{ limit: 50 \}\)/)
  const editor = read('components/FlowEditor.vue')
  assert.match(editor, /void runSteps\.look\(run\)/)
  assert.match(editor, /runSteps\.saw\(runEnd\(nodeId\), run\)/)
  // a step that broke is marked as it breaks: the end of the run does not mark another
  assert.match(editor, /if \(!runSteps\.broken\.value\) fail\(/)
})

test('one light per step at work, drawn by transform and opacity alone; without motion it is a still border', () => {
  const css = read('components/ui/RunSteps.vue').split('<style>')[1]
  const frames = [...css.matchAll(/@keyframes [\w-]+ \{(.*)\}/g)].map((m) => m[1])
  assert.ok(frames.length >= 4)
  for (const f of frames) for (const [, prop] of f.matchAll(/([\w-]+):/g)) assert.ok(['opacity', 'transform', 'rotate'].includes(prop), prop)
  const still = css.slice(css.indexOf('(prefers-reduced-motion: reduce)'))
  assert.match(still, /\.run-arc > i \{ display: none; \}/)
  // the turning, the beat and the pop of the mark are only said where motion is wanted
  const moving = css.indexOf('(prefers-reduced-motion: no-preference)')
  for (const name of ['run-turn 1.1s', 'run-beat 0.46s', 'run-mark-in 0.3s']) assert.ok(css.indexOf(name) > moving, name)
})

test('the words of a run are in every language, with their plurals', async () => {
  const all = {}
  for (const l of ['it', 'en', 'fr', 'de', 'es']) all[l] = (await import(`../i18n/locales/${l}.camera.ts`)).default.flowRun
  for (const [l, words] of Object.entries(all)) {
    assert.deepEqual(Object.keys(words).sort(), Object.keys(all.en).sort(), l)
    for (const k of ['rows', 'wrote', 'read']) assert.equal(words[k].split('|').length, 2, `${l} ${k}`)
    for (const k of ['now', 'stopped']) assert.match(words[k], /\{name\}/, `${l} ${k}`)
  }
})

test('a flow opened while it runs is followed from there: once, and not a published version the canvas has gone past', async () => {
  const editor = read('components/FlowEditor.vue')
  const body = (name) => { const from = editor.indexOf(`function ${name}(`); return editor.slice(from, editor.indexOf('\n}\n', from)) }
  assert.match(editor, /void openFlow\(\)\.then\(\(\) => \{[^}]*void takeUpRuns\(\) \}\)/)
  assert.match(editor, /const goingHere = computed\([^\n]*r\.objectId === flowId\.value[^\n]*!\(r\.published && hasUnpublished\.value\)/)
  const take = body('takeUpRuns')
  // one started here is followed by who started it, and what was followed once is not taken up again
  assert.match(take, /turn !== pollToken \|\| followedRuns\.value\) return/)
  assert.match(take, /!polled\.has\(r\.id\) && \(r\.status === 'PENDING' \|\| r\.status === 'STARTED'\)/)
  for (const f of ['pollOrchestration', 'pollRun']) assert.match(body(f), /\n {2}polled\.add\(runId\)\n/, f)
  for (const l of ['it', 'en', 'fr', 'de', 'es']) assert.ok((await import(`../i18n/locales/${l}.canvas.ts`)).default.flowFollow.going, l)
})
