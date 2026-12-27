// The tests of the flow, seen on the nodes they check. The Tests panel says when it asks and what comes
// back, a publication stopped by its tests says it too; here is what the canvas shows of it, drawn by
// components/ui/TestMarks.vue. The rules are in testMarks.ts.
//
// A sign lives as long as it is true: it goes at the first change of its node or of anything before it.
// Nothing is written on Vue Flow's nodes nor in the flow.
import { computed, onBeforeUnmount, ref, shallowReactive, watch, type Ref } from 'vue'
import { intentTimer } from '~/composables/intent'
import { readTested, testMarks, testedPart, type AskedTest, type CanvasRead, type ToldTest } from '~/composables/testMarks'
import type { FlowTestOut, TestOutcome } from '~/composables/useFlows'
import { reducedMotion } from '~/composables/useNodeSlide'
import { useTicks } from '~/composables/useTicks'

/** From one test to the next, as in the panel's list (`.told`). */
export const TEST_TURN_MS = 40
/** What went well has been seen by then; what did not stays. */
const PASSED_STAYS_MS = 4000
/** The last sign is in its place before the light starts. */
const LIGHT_AFTER_MS = 140
/** The pointer rests this long on a test before its node is lit; from one test to the next, at once. */
const POINT_MS = 120
const POINT_AGAIN_MS = 300

export function useTestMarks(act: {
  /** the draft as saved: what the tests run on */
  saved: () => string | null
  /** the canvas as it is */
  now: Ref<string | null>
  tests: () => Promise<FlowTestOut[]>
  /** One light along all that leads to these nodes. When it gets to each (ms); null: no light. */
  light: (nodes: string[]) => ((node: string) => number) | null
}) {
  const told = shallowReactive(new Map<number, ToldTest>())
  const asked = shallowReactive(new Map<number, AskedTest>())
  const { ticked, tick } = useTicks(PASSED_STAYS_MS)
  const marks = computed(() => testMarks(told.values(), asked.values()).filter((m) => m.state !== 'passed' || ticked.has(m.node)))
  /** the nodes the light has got to */
  const hits = shallowReactive(new Set<string>())

  let base: CanvasRead | null = null // the draft the tests of this round run on
  let round = 0
  let gone = false
  let due: string[] = [] // where the light of a stopped publication is still to go
  let queue: { timer: ReturnType<typeof setTimeout>; run: () => void; must: boolean }[] = []
  function later(run: () => void, ms: number, must = false) {
    const x = { run, must, timer: setTimeout(() => { queue = queue.filter((q) => q !== x); run() }, ms) }
    queue.push(x)
  }
  /** What is still to come of the last round is there now. */
  function settle() {
    const rest = queue
    queue = []
    for (const q of rest) { clearTimeout(q.timer); if (q.must) q.run() }
  }

  /** These tests run now, on the saved draft. Gives the round they are of, for `tell`. */
  function ask(tests: AskedTest[]): number {
    settle()
    round++
    due = []
    base = readTested(act.saved())
    asked.clear()
    for (const x of tests) asked.set(x.id, x)
    return round
  }
  function land(x: AskedTest & { outcome: TestOutcome }) {
    asked.delete(x.id)
    told.delete(x.id) // last told, last of its node
    hits.delete(x.node)
    const part = testedPart(base, x.node)
    if (part === null || part !== testedPart(readTested(act.now.value) ?? base, x.node)) return // changed meanwhile: it speaks of another node
    told.set(x.id, { id: x.id, node: x.node, outcome: x.outcome, part })
    if (testMarks(told.values(), asked.values()).find((m) => m.node === x.node)?.state === 'passed') tick([x.node])
  }
  /**
   * They have answered (`turn`: their place in the list), or could not: then nothing is said. False when the
   * tests have been asked again since, here or by a publication: this answer is of an older draft, and is let go.
   */
  function tell(of: number, answers: (AskedTest & { outcome: TestOutcome; turn: number })[]): boolean {
    if (of !== round) return false
    if (gone) return true
    const still = document.hidden || reducedMotion()
    const heard = new Set(answers.map((x) => x.id))
    for (const id of [...asked.keys()]) if (!heard.has(id)) asked.delete(id)
    for (const x of answers) if (still || !x.turn) land(x); else later(() => land(x), x.turn * TEST_TURN_MS, true)
    const failed = answers.filter((x) => !x.outcome.passed).map((x) => x.node)
    if (!still && failed.length) later(() => strike(failed), Math.max(0, ...answers.map((x) => x.turn)) * TEST_TURN_MS + LIGHT_AFTER_MS)
    return true
  }
  /** The light goes to every node that has just failed, once, all together. */
  function strike(nodes: string[]) {
    const failed = marks.value.filter((m) => m.state === 'failed' && nodes.includes(m.node)).map((m) => m.node)
    if (!failed.length || document.hidden || reducedMotion()) return
    const at = act.light(failed)
    for (const node of failed) later(() => hits.add(node), at?.(node) ?? 0)
  }

  // ── a publication its tests have stopped: the signs are there under the window, the light waits for it to go ──
  async function refused(outcomes: TestOutcome[], draft: string | null, covered: () => boolean) {
    settle()
    const mine = ++round
    asked.clear()
    let nodes: Map<number, string>
    try { nodes = new Map((await act.tests()).map((x) => [x.id, x.node_id])) } catch { return } // the window has said it
    if (gone || mine !== round) return
    base = readTested(draft)
    for (const o of outcomes) if (nodes.has(o.test_id)) land({ id: o.test_id, node: nodes.get(o.test_id)!, outcome: o })
    due = outcomes.flatMap((o) => (o.passed ? [] : nodes.get(o.test_id) ?? []))
    if (!covered()) uncovered()
  }
  function uncovered() {
    const nodes = due
    due = []
    if (nodes.length) later(() => strike(nodes), LIGHT_AFTER_MS)
  }
  /** Published: every test has passed, or it was published all the same and what failed still does. */
  function published(forced: boolean) {
    due = []
    if (!forced) told.clear()
  }

  /** The test is another one now, or is no more. */
  function forget(id: number) { told.delete(id); asked.delete(id) }
  watch(act.now, (now) => {
    if (!told.size) return
    const canvas = readTested(now)
    const parts = new Map<string, string | null>()
    for (const x of [...told.values()]) {
      if (!parts.has(x.node)) parts.set(x.node, testedPart(canvas, x.node))
      if (parts.get(x.node) !== x.part) told.delete(x.id)
    }
  })

  // ── a test of the list is pointed at: its node ──
  const pointed = ref<string | null>(null)
  const rest = intentTimer()
  let left = -Infinity
  function point(node: string | null, atOnce = false) {
    rest.stop()
    if (!node) {
      if (pointed.value) left = performance.now()
      pointed.value = null
    } else if (atOnce || performance.now() - left < POINT_AGAIN_MS) pointed.value = node
    else rest.start(() => { pointed.value = node }, POINT_MS)
  }
  /** A sign was pressed: the test the panel is to open. */
  const look = ref<{ id: number } | null>(null)

  onBeforeUnmount(() => { gone = true; rest.stop(); for (const q of queue) clearTimeout(q.timer); queue = [] })

  return { marks, hits, pointed, look, ask, tell, refused, uncovered, published, forget, point }
}
export type TestsOnCanvas = ReturnType<typeof useTestMarks>
