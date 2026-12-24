// A run of the flow, seen on its nodes while it goes: the step at work turns, what it has not reached
// yet stands back, what is done says how many rows it wrote, and the step that breaks says so there
// and then. The rules are in flowRunSteps.ts; what is drawn over the nodes is components/ui/RunSteps.vue.
//
// It asks for no run of its own. An Output launched by the editor is told by the look the editor
// takes at it (`saw`). For a run of the server's, each of the editor's looks also reads the latest
// runs, as the Runs page does, and the one at work by itself (`look`): two light questions, only while
// the run goes and somebody is looking.
//
// Nothing is written on Vue Flow's nodes nor in the flow: what stands back is said on the elements, in
// `data-run` (as `data-link` in useFlowLink.ts).
import { computed, nextTick, onBeforeUnmount, ref, shallowReactive, watch, type Ref } from 'vue'
import type { VueFlowStore } from '@vue-flow/core'
import { failedNodeId } from '~/composables/failedStep'
import { stepOf, stepPart, stepsOf, type RunStep } from '~/composables/flowRunSteps'
import { playWave, runWave } from '~/composables/flowWave'
import { reducedMotion } from '~/composables/useNodeSlide'
import type { RunInfo } from '~/composables/useRuns'

/** A run over before this is over: it lights nothing on its way, its end is all there is to see. */
export const RUN_SHOWS_AFTER_MS = 600
/** Nothing that says where it is for this long, while it goes: then that is said. */
const LOST_AFTER_MS = 4000
/** What a step has written stays read after the run, as long as the bar says it went well. */
const DONE_STAYS_MS = 4000

/** What has not been reached yet (also in components/ui/RunSteps.vue). */
export const RUN_WAIT_OPACITY = 0.5

type Told = Pick<RunInfo, 'id' | 'status' | 'rows_written' | 'error' | 'progress'>

export function useRunSteps(flow: VueFlowStore, root: Ref<HTMLElement | null>, act: {
  flowId: () => number | null
  runs: { search: (p: { limit: number }) => Promise<{ items: RunInfo[] }>; get: (id: number) => Promise<RunInfo> }
  /** A step of a run of the server's broke: the light goes to where, and it is marked. */
  broke: (id: string, error: string) => void
}) {
  const steps = shallowReactive(new Map<string, RunStep>())
  /** how long the light takes to get to a step: its sign starts there */
  const late = new Map<string, number>()
  /** and to the nodes on its way, that come forward as it passes */
  const passing = new Map<string, number>()
  const lights = new Set<ReturnType<typeof playWave>>()
  const live = ref(false)
  /** it goes on, and no node answers for it */
  const lost = ref(false)
  /** the run of the server's is in the queue: nothing of it has started */
  const queued = ref(false)
  /** some step has broken in this run, and it has been said */
  const broken = ref(false)
  let cycle = -1
  let there = new Set<string>() // the nodes there were when it began
  let began = 0
  let lastSeen = 0 // when a step was last at work
  let looking = 0
  const said = new Set<number>() // the runs whose failure has been told
  let bye: ReturnType<typeof setTimeout> | undefined

  const working = computed(() => [...steps].filter(([, s]) => s.state === 'work').map(([id]) => id))
  /** the step to look at: the last one that started */
  const current = computed(() => working.value.at(-1) ?? null)
  /** where it broke */
  const failed = computed(() => { const f = [...steps].find(([, s]) => s.state === 'failed'); return f ? f[1].at ?? f[0] : null })
  const nodes = () => flow.getNodes.value
  const edges = () => flow.getEdges.value as unknown as Parameters<typeof stepPart>[1]
  /** The edges something is coming along now. Null: nobody knows. */
  const along = computed<Set<string> | null>(() => {
    if (!live.value || lost.value) return null
    return new Set(working.value.flatMap((id) => [...stepPart(nodes(), edges(), id).edges]))
  })

  /** A run starts: `turn` is the editor's cycle, the same for the Outputs launched together. */
  function begin(turn: number) {
    if (turn === cycle) return
    clear()
    cycle = turn
    there = new Set(nodes().map((n) => n.id))
    began = lastSeen = performance.now()
    live.value = true
  }
  function clear() {
    clearTimeout(bye)
    dark()
    steps.clear()
    late.clear()
    said.clear()
    live.value = lost.value = queued.value = broken.value = false
  }
  /** It is over: what was not reached comes back, what was written is read for a while, what broke stays. */
  function end() {
    if (!live.value) return
    live.value = lost.value = queued.value = false
    if (!looking) settle() // else the last look is on its way, with what the last steps wrote
    clearTimeout(bye)
    bye = setTimeout(() => { for (const [id, s] of steps) if (s.state === 'done') steps.delete(id) }, DONE_STAYS_MS)
  }
  /** The step is not what it was when it broke. */
  function forget(id: string) { for (const [step, s] of steps) if (s.state === 'failed' && (step === id || s.at === id)) steps.delete(step) }
  function settle() { for (const [id, s] of steps) if (s.state === 'work' || s.state === 'queued') steps.delete(id) }

  /** `tell`: the editor does not know yet that it broke. */
  function put(id: string, step: RunStep, tell = false) {
    const was = steps.get(id)
    if (was && was.run === step.run && was.state === step.state && (was.state === 'failed' || (was.rows === step.rows && was.since === step.since))) return
    const over = (s: RunStep) => s.state === 'done' || s.state === 'failed'
    if (was && was.run === step.run && over(was) && !over(step)) return // an answer that comes after a newer one
    if (step.state === 'work') {
      lastSeen = performance.now()
      if (was?.state !== 'work') late.set(id, arrive(id))
    } else if (was?.state !== 'work') late.delete(id)
    if (step.state === 'failed' && !said.has(step.run)) {
      said.add(step.run)
      broken.value = true
      if (tell) act.broke(id, step.error ?? '')
    }
    // when the engine names a step before it, that one is marked and not this
    const at = step.state === 'failed' ? failedNodeId(nodes(), flow.getEdges.value, [id], step.error) : null
    steps.set(id, at && at !== id ? { ...step, at } : step)
  }
  /** The light comes to a step that starts, along what it reads and from the step before it. In ms, how long it takes. */
  function arrive(id: string): number {
    const part = stepPart(nodes(), edges(), id)
    const way = edges().filter((e) => part.edges.has(e.id) || (e.targetHandle === 'seq-in' && part.nodes.has(e.target) && steps.get(e.source)?.state === 'done'))
    if (!way.length || !root.value || document.hidden || reducedMotion()) return 0
    const wave = runWave(way)
    const light = playWave(root.value, wave, 'var(--accent-2)', new Set([id]))
    lights.add(light)
    setTimeout(() => lights.delete(light), (wave.last + 1) * light.step + 500)
    for (const [n, at] of wave.nodes) passing.set(n, at * light.step)
    return (wave.nodes.get(id) ?? 0) * light.step
  }
  function dark() { for (const l of lights) l.stop(); lights.clear(); passing.clear() }
  // a light is drawn on the edges as they were
  flow.onNodeDragStart(dark)
  /** The light of the end takes this long to get to a step that was never seen at work: so does its sign. */
  function reach(id: string, ms: number) { if (steps.has(id) && !late.has(id)) late.set(id, ms) }

  /** The editor has looked at the run of this step. */
  function saw(id: string, run: Told) {
    if (!live.value || !id || !flow.findNode(id)) return
    const now = performance.now()
    if (now - began < RUN_SHOWS_AFTER_MS && run.status !== 'FAILURE' && run.status !== 'SUCCESS') return
    put(id, stepOf(run, now, steps.get(id)))
  }
  /** The editor has looked at a run of the server's: what of its steps? */
  async function look(run: Told) {
    const over = run.status === 'SUCCESS' || run.status === 'FAILURE'
    if ((looking && !over) || cycle < 0) return
    const turn = cycle
    queued.value = live.value && run.status === 'PENDING' && performance.now() - began > RUN_SHOWS_AFTER_MS
    if (run.status === 'PENDING' || (document.hidden && !over)) return
    looking++
    try {
      const { items } = await act.runs.search({ limit: 50 })
      const mine = items.filter((r) => r.parent_run_id === run.id)
      // the search does not say how far it is: the one at work does
      const going = mine.find((r) => r.status === 'STARTED' || r.status === 'PENDING')
      if (going && !over) mine[mine.indexOf(going)] = await act.runs.get(going.id)
      if (turn !== cycle || (over ? !steps.size && !mine.length : !live.value)) return
      const now = performance.now()
      const told = stepsOf(mine, nodes(), act.flowId(), now, new Map(steps))
      for (const [id, step] of told.steps) {
        // «Run flow» is over when the whole run is
        // the end of the whole is told by the editor, unless a step had broken before
        put(id, run.status === 'SUCCESS' && step.state === 'work' ? { ...step, state: 'done' } : step, !over || broken.value)
      }
      if (over) return
      lost.value = told.lost ? !working.value.length : !working.value.length && now - lastSeen > LOST_AFTER_MS
    } catch { /* what is known already stays: the next look asks again */ } finally {
      looking--
      if (!live.value && turn === cycle && !looking) settle()
    }
  }

  // ── what stands back ──
  const reached = computed(() => {
    const all = new Set<string>()
    const now = new Set<string>()
    const past = new Set<string>()
    for (const [id, s] of steps) {
      if (s.state === 'queued') continue
      // a step no node answered for is behind the ones that came after it: it was reached
      for (const n of stepPart(nodes(), edges(), id, true).nodes) all.add(n)
      for (const e of stepPart(nodes(), edges(), id).edges) (s.state === 'work' ? now : past).add(e)
    }
    return { nodes: all, now, past }
  })
  function paint() {
    const el = root.value
    if (!el) return
    const on = live.value
    for (const n of el.querySelectorAll<HTMLElement>('[data-run-label]')) if (!steps.has(n.dataset.id ?? '')) delete n.dataset.runLabel
    for (const [id, s] of steps) {
      const n = s.at ? null : el.querySelector<HTMLElement>(`.vue-flow__node[data-id="${CSS.escape(id)}"]`)
      if (n && n.dataset.runLabel === undefined) n.dataset.runLabel = ''
    }
    if (!on && !el.dataset.run) return
    // written only when it changes: every edge takes its colour from here
    const how = on ? (lost.value ? 'lost' : 'on') : undefined
    if (how !== el.dataset.run) { if (how) el.dataset.run = how; else delete el.dataset.run }
    const at = reached.value
    for (const n of el.querySelectorAll<HTMLElement>('.vue-flow__node')) {
      const id = n.dataset.id ?? ''
      // a node put there since is no step of this run: it does not wait for it
      if (on && !lost.value && !at.nodes.has(id) && there.has(id)) { if (n.dataset.run !== 'wait') n.dataset.run = 'wait'; continue }
      if (!n.dataset.run) continue
      delete n.dataset.run
      const ms = passing.get(id)
      if (ms) n.animate([{ opacity: RUN_WAIT_OPACITY }, { opacity: 1 }], { duration: 260, delay: ms, fill: 'backwards', easing: 'ease-out' })
    }
    passing.clear()
    for (const e of el.querySelectorAll<HTMLElement>('.vue-flow__edge')) {
      const id = e.dataset.id ?? ''
      const as = !on ? '' : at.now.has(id) ? 'now' : at.past.has(id) ? 'past' : ''
      if (as) { if (e.dataset.run !== as) e.dataset.run = as } else if (e.dataset.run) delete e.dataset.run
    }
  }
  // a node added or drawn again (an undo) is found by its number: the attribute went with its element
  watch([live, lost, reached, () => nodes().length], () => { void nextTick(paint) })
  onBeforeUnmount(() => { clearTimeout(bye); cycle = -1; live.value = false })

  return { steps, late, live, lost, queued, broken, working, current, failed, along, begin, end, clear, forget, saw, look, reach }
}
export type RunOnCanvas = ReturnType<typeof useRunSteps>
