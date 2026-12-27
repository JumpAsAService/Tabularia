// The assistant's work drawn on the canvas while its turn goes on (composables/assistantDraft.ts,
// useAssistantSketch.ts, components/ui/AssistantSketch.vue): each step where the server will put it, and never
// in the flow. Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { register } from 'node:module'
import { readFileSync } from 'node:fs'

register('./alias-hooks.mjs', import.meta.url)
const { assistantDraft, awayAt, canvasKinds, canvasNodeKind, freePlace, nodeOfCall, readCanvas } = await import('../composables/assistantDraft.ts')
const read = (path) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8')

const source = { id: 'source', type: 'source', position: { x: 0, y: 120 }, data: { datasourceId: 7, parquetKey: 'k' } }
const step = (id, x, y) => ({ id, type: 'operation', position: { x, y }, data: { opType: 'filter', params: {} } })
const edge = (s, t, side = 'left') => ({ id: `${s}-${side}-${t}`, source: s, target: t, targetHandle: side })
const sent = { nodes: [source, step('op-1', 285, 120)], edges: [edge('source', 'op-1')] }
const call = (id, name, args, state = 'ok', node) => ({ id, name, args, state, node })

// The gateway's own tools (gateway/app/services/ai_flow_agent.py) run on these canvases by these calls: the places,
// the edges and the refusals are theirs.
for (const c of JSON.parse(read('tests/fixtures/assistant-draft.json'))) {
  test(`what is drawn is what the server builds: ${c.name}`, () => {
    const d = assistantDraft(c.sent, c.calls)
    const drawn = [...c.sent.nodes.filter((n) => !d.gone.has(n.id)).map((n) => ({ id: n.id, ...n.position })), ...d.sketches.filter((s) => !s.broken).map(({ id, x, y }) => ({ id, x, y }))]
    assert.deepEqual(drawn, c.nodes)
    const edges = [...c.sent.edges.filter((e) => !d.cut.has(e.id)).map((e) => `${e.source} ${e.targetHandle} ${e.target}`), ...d.links.filter((l) => l.state !== 'broken').map((l) => `${l.source} ${l.side} ${l.target}`)]
    assert.deepEqual(edges.sort(), c.edges)
  })
}

test('a step is there from the moment it is tried, and stays the same one when it has a name', () => {
  const trying = assistantDraft(sent, [call('c1', 'add_step', { after: 'op-1', operation: 'sort', params: { by: 'area' } }, 'run')])
  assert.deepEqual(trying.sketches.map((s) => [s.key, s.op, s.x, s.y, s.broken]), [['c1', 'sort', 515, 120, false]])
  assert.equal(trying.beats.get(trying.sketches[0].id).state, 'run')
  const made = assistantDraft(sent, [call('c1', 'add_step', { after: 'op-1', operation: 'sort', params: { by: 'area' } }, 'ok', 'op-2')])
  assert.equal(made.sketches[0].key, 'c1')
  assert.equal(made.sketches[0].id, 'op-2')
  assert.equal(made.links[0].key, trying.links[0].key, 'its thread is not drawn a second time')
  assert.deepEqual([trying.links[0].state, made.links[0].state], ['try', 'ok'])
})

test('a refused step takes no place; one whose preview fails is there, with its sign, until it works', () => {
  const refused = call('c1', 'add_step', { after: 'op-1', operation: 'sort', params: {} }, 'error')
  const warned = call('c2', 'add_step', { after: 'op-1', operation: 'sort', params: {} }, 'warn', 'op-2')
  const d = assistantDraft(sent, [refused, warned])
  assert.deepEqual(d.sketches.map((s) => [s.broken, s.x, s.y]), [[true, 515, 120], [false, 515, 120]])
  assert.deepEqual([...d.warned], ['op-2'])
  const mended = assistantDraft(sent, [warned, call('c3', 'change_step', { node: 'op-2', params: { by: 'id' } })])
  assert.equal(mended.warned.size, 0)
  assert.deepEqual(mended.sketches[0].params, { by: 'id' })
  assert.equal(mended.changed.size, 0, 'it is drawn already: only a node of the canvas is said to change')
})

test('a node of the canvas: at work, changed, to go; one that is not there is nobody', () => {
  const d = assistantDraft(sent, [call('c1', 'preview', { node: 'source' }), call('c2', 'change_step', { node: 'op-1', params: {} }, 'run')])
  assert.deepEqual([...d.beats], [['source', { call: 'c1', state: 'ok' }], ['op-1', { call: 'c2', state: 'run' }]])
  assert.deepEqual([[...d.changed], d.at], [['op-1'], 'op-1'])
  assert.equal(assistantDraft(sent, [call('c1', 'remove_node', { node: 'op-1' }, 'run')]).gone.size, 0, 'not before it is known')
  const gone = assistantDraft(sent, [call('c1', 'remove_node', { node: 'op-1' })])
  assert.deepEqual([[...gone.gone], [...gone.cut]], [['op-1'], ['source-left-op-1']])
  const lost = assistantDraft(sent, [call('c1', 'add_step', { after: 'zz', operation: 'sort' }, 'run'), call('c2', 'preview', { node: 'zz' }), call('c3', 'get_flow', {}), call('c4', 'connect', null)])
  assert.deepEqual([lost.sketches.length, lost.beats.size, lost.at], [0, 0, null])
  // a refusal of what was already there takes nothing back
  assert.equal(assistantDraft(sent, [call('c1', 'connect', { from_node: 'source', to_node: 'op-1', input: 'right' }, 'error')]).links.length, 0)
})

test('a step put where another was taken away: the old one and its edges make room; elsewhere it only stands back', () => {
  const canvas = { nodes: [...sent.nodes, step('op-2', 515, 120)], edges: [...sent.edges, edge('op-1', 'op-2')] }
  const off = call('c1', 'remove_node', { node: 'op-2' })
  assert.deepEqual([...assistantDraft(canvas, [off]).covered], [])
  const put = (state, node) => call('c2', 'add_step', { after: 'op-1', operation: 'sort', params: {} }, state, node)
  for (const c of [put('run'), put('ok', 'op-3')]) {
    const d = assistantDraft(canvas, [off, c])
    assert.deepEqual([[...d.covered], [...d.gone]], [['op-2', 'op-1-left-op-2'], ['op-2']])
  }
  assert.equal(assistantDraft(canvas, [off, put('error')]).covered.size, 0, 'refused: nothing stands there')
  assert.equal(assistantDraft(canvas, [off, call('c2', 'add_output', { after: 'source', datasource_name: 'x' })]).covered.size, 0)
})

test('a name is not enough to know a node: another may have it now', () => {
  const kinds = canvasKinds(JSON.stringify(sent))
  assert.equal(kinds.get('op-1'), canvasNodeKind(sent.nodes[1]))
  assert.notEqual(kinds.get('op-1'), canvasNodeKind({ ...sent.nodes[1], data: { opType: 'sort' } }))
  assert.equal(kinds.get('op-3'), undefined)
  // a turn that goes on speaks of what is drawn, an applied one of its version, any other of the canvas it was asked about
  const panel = read('components/FlowAssistant.vue')
  assert.match(panel, /const undecided = \(turn: Turn\) => turn\.outcome === 'pending' \|\| \(turn\.streaming && !turn\.outcome\)/)
  assert.match(panel, /undecided\(turn\) \? undefined : turn\.outcome === 'applied' \? turn\.change\?\.definition : turn\.sent/)
  // the line lights its node for as long as it speaks of it, and is let go with it
  assert.equal(panel.match(/emit\('point'/g).length, 1)
  assert.match(panel, /emit\('point', id\)\n\s+if \(!id\) line\.value = null/)
})

test('the nod at the edge does not take the focus away with it', () => {
  assert.match(read('components/ui/AssistantAway.vue'), /@before-leave="leave"/)
  assert.match(read('components/FlowEditor.vue'), /<AssistantAway [^\n]*@close="canvasEl\?\.focus\(\{ preventScroll: true \}\)"/)
})

test('the place, the line’s node, the nod at the edge', () => {
  assert.deepEqual(freePlace([{ x: 230, y: 0 }, { x: 300, y: 150 }], 230, 0), { x: 230, y: 300 })
  assert.deepEqual(readCanvas('not json'), { nodes: [], edges: [] })
  assert.equal(nodeOfCall(call('c', 'add_step', { after: 'a' }, 'run')), null)
  assert.equal(nodeOfCall(call('c', 'add_step', { after: 'a' }, 'ok', 'op-9')), 'op-9')
  assert.equal(nodeOfCall(call('c', 'connect', { from_node: 'a', to_node: 'b' })), 'b')
  const pane = { width: 900, height: 500 }, view = { x: 0, y: 0, zoom: 1 }
  assert.deepEqual(awayAt({ x: 1200, y: 100, width: 100, height: 60 }, view, pane), { x: 888, y: 186, side: 'right' })
  assert.deepEqual(awayAt({ x: 1200, y: 900, width: 100, height: 60 }, view, pane), { x: 888, y: 346, side: 'right' }, 'clear of the minimap')
  assert.equal(awayAt({ x: 840, y: 100, width: 100, height: 60 }, view, pane), null, 'half of it is there')
  assert.deepEqual(awayAt({ x: 400, y: -300, width: 100, height: 60 }, view, pane), { x: 450, y: 56, side: 'middle' })
})

// ── never in the flow ──
test('with a turn drawn, and its landing, Vue Flow has the nodes it had: what is saved and undone is the same', async () => {
  const { useVueFlow } = await import('@vue-flow/core')
  const { effectScope, nextTick, reactive, ref } = await import('vue')
  const { useAssistantSketch } = await import('../composables/useAssistantSketch.ts')
  globalThis.window ??= { matchMedia: () => ({ matches: false }) }
  globalThis.cancelAnimationFrame ??= () => {}
  const scope = effectScope()
  await scope.run(async () => {
    const flow = useVueFlow('zz-sketch')
    flow.setNodes(structuredClone(sent.nodes))
    flow.setEdges(structuredClone(sent.edges))
    const saved = () => JSON.stringify([flow.getNodes.value.map(({ id, type, position, data, class: c, parentNode }) => ({ id, type, position, data, c, parentNode })), flow.getEdges.value.map(({ id, source, target, targetHandle, class: c }) => ({ id, source, target, targetHandle, c }))])
    const before = saved()
    const sketch = useAssistantSketch(flow, ref(null), { busy: () => false, slide: () => assert.fail('nothing to slide') })
    const turn = reactive({ sent: JSON.stringify(sent), steps: [], streaming: true, outcome: undefined })
    sketch.follow(turn)
    turn.steps.push(call('c1', 'change_step', { node: 'op-1', params: { n: 1 } }), call('c2', 'add_step', { after: 'op-1', operation: 'sort', params: {} }, 'run'))
    await nextTick()
    assert.equal(sketch.drawn.value.sketches.length, 1)
    assert.ok(sketch.boxOf(sketch.drawn.value.at), 'it has a place all the same')
    Object.assign(turn.steps[1], { state: 'ok', node: 'op-2' })
    turn.steps.push(call('c3', 'remove_node', { node: 'op-1' }))
    await nextTick()
    assert.equal(sketch.drawn.value.gone.size, 1)
    assert.equal(saved(), before)
    // the person changed the canvas meanwhile: it stays until they choose, and goes with their choice
    Object.assign(turn, { streaming: false, outcome: 'pending' })
    assert.ok(sketch.drawn.value)
    turn.outcome = 'discarded'
    assert.equal(sketch.drawn.value, null)
    assert.equal(saved(), before)
    // stopped: no version came back
    const next = reactive({ sent: JSON.stringify(sent), steps: [call('c1', 'add_step', { after: 'op-1', operation: 'sort' }, 'ok', 'op-2')], streaming: true })
    sketch.follow(next)
    assert.ok(sketch.drawn.value)
    next.streaming = false
    assert.equal(sketch.drawn.value, null)
    assert.equal(saved(), before)
  })
  scope.stop()
})

test('the drawing never writes in the flow, and only a turn of this editor is drawn', () => {
  for (const file of ['composables/useAssistantSketch.ts', 'components/ui/AssistantSketch.vue', 'components/ui/AssistantAway.vue', 'composables/assistantDraft.ts'])
    assert.doesNotMatch(read(file), /\b(addNodes|addEdges|setNodes|setEdges|removeNodes|removeEdges|updateNode|updateNodeData|applyNodeChanges)\b/, file)
  const panel = read('components/FlowAssistant.vue')
  assert.equal(panel.match(/emit\('working', turn\)/g).length, 1)
  const send = panel.slice(panel.indexOf('async function send('), panel.indexOf('function finish('))
  assert.match(send, /sent, model: model\.value[^\n]*\n[^]*emit\('working', turn\)/)
  for (const f of ['async function loadLatest()', 'function reset()']) assert.match(panel.slice(panel.indexOf(f)), /^[^}]*emit\('working', null\)/, f)
  assert.match(panel, /onBeforeUnmount\(\(\) => emit\('working', null\)\)/)
})

test('applied, what was drawn is not built a second time; the rest is, as before', () => {
  const editor = read('components/FlowEditor.vue')
  const f = editor.slice(editor.indexOf('function applyAssistant('), editor.indexOf('function fitWhenMeasured('))
  assert.ok(f.indexOf('applyDefinition(def, true)') < f.indexOf('assistantSketch.land(added)'), 'it lands on nodes that are there')
  assert.match(f, /const rest = added\.filter\(\(id\) => !drawn\.ids\.has\(id\)\)/)
  assert.match(f, /nodes: rest, edges: fresh/)
  const hook = read('composables/useAssistantSketch.ts')
  assert.match(hook, /!root\.value \|\| document\.hidden \|\| reducedMotion\(\)\) return/)
  assert.match(hook, /onBeforeUnmount\(settle\)/)
})
