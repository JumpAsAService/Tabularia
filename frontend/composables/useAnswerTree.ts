// What is opened under the rows of an answer of a semantic model (composables/semanticTree.ts), and the asking of it. The gateway
// has ONE place for the questions of a person to a model: a new one stops the one that is running. So the values opened are
// asked one at a time, in line, never beside the page's own question, which goes before them all. It is state of the answer, not
// of the question: a new answer keeps open what it still has, and asks it again.
import { computed, onScopeDispose, ref, shallowRef, watch } from 'vue'
import {
  carriedOver, levelUnder, nextOpening, openAsk, openingKey, rootNodes, stoppedOpenings, totalsUnder, treeShape, withRows, withoutOpening,
  type AnswerNode, type Opening, type Openings, type TreeAsked, type TreeShape,
} from '~/composables/semanticTree'
import type { SemanticAnswer, SemanticAsk } from '~/composables/useSemanticModels'

export interface AnswerTreeWith {
  send: (body: SemanticAsk, signal: AbortSignal) => Promise<SemanticAnswer>
  /** stops on the engine the question that is let go, when none takes its place */
  halt: (version: 'draft' | 'published') => void
  /** the page's own question is running, or about to */
  held: () => boolean
  /** the chain is wanted with an answer */
  explain: () => boolean
  /** a failure in words */
  said: (e: unknown) => string
}

const NO_SHAPE: TreeShape = { rows: [], levels: {} }

export function useAnswerTree(o: AnswerTreeWith) {
  const shape = shallowRef<TreeShape>(NO_SHAPE)
  const roots = shallowRef<AnswerNode[]>([])
  const openings = shallowRef<Openings>(new Map())
  /** one more for each answer of the page's question: the rows that change with it are other rows, not rows that move */
  const turn = ref(0)
  /** the opening asked last, while it is open: the chain shown is of its rows */
  const last = ref<string | null>(null)
  // the answers of what was closed again, while the answer above is the same: opened once more, they are there at once
  let seen = new Map<string, SemanticAnswer>()
  let asked: TreeAsked | null = null
  let going: { key: string, ctl: AbortController } | null = null

  const set = (key: string, patch: Partial<Opening>) => {
    const was = openings.value.get(key)
    if (was) openings.value = new Map(openings.value).set(key, { ...was, ...patch })
  }

  function next() {
    if (going || !asked || o.held()) return
    const it = nextOpening(openings.value)
    if (it) void ask(asked, it)
  }

  async function ask(of: TreeAsked, it: Opening) {
    const mine = (going = { key: it.key, ctl: new AbortController() })
    set(it.key, { state: 'asking' })
    try {
      const a = await o.send(openAsk(of, it, it.mine && o.explain()), mine.ctl.signal)
      if (going !== mine) return
      seen.set(it.key, a)
      openings.value = withRows(shape.value, openings.value, it.key, a)
      if (it.mine) last.value = it.key
    } catch (e) {
      if (going !== mine) return
      // the table stays: what went wrong is said under the row, and under the rows it has if they are right (it was asked for its chain)
      const was = openings.value.get(it.key)
      set(it.key, { state: 'failed', error: o.said(e), ...(was?.answer && !was.old ? {} : { answer: null, nodes: [], old: false }) })
    } finally {
      if (going === mine) { going = null; next() }
    }
  }

  /** Lets go of the question running, if one is. */
  function letGo() {
    const was = going
    going = null
    was?.ctl.abort()
    return !!was
  }

  function open(node: AnswerNode, row: string) {
    const key = openingKey(node, row)
    const level = levelUnder(shape.value, node, row)
    if (!asked || !level || openings.value.has(key)) return
    openings.value = new Map(openings.value).set(key, { key, node, row, level, state: 'waiting', answer: null, nodes: [], old: false, error: '', mine: true })
    const again = seen.get(key)
    if (again) { openings.value = withRows(shape.value, openings.value, key, again); last.value = key }
    next()
  }

  /** Closes what `left` does not have, running or in line. */
  function leave(left: Openings) {
    const cut = !!going && !left.has(going.key)
    openings.value = left
    if (last.value && !left.has(last.value)) last.value = null
    if (!cut) return
    letGo()
    next()
    // the next one takes its place on the engine too: with none, it is stopped there
    if (!going && asked && !o.held()) o.halt(asked.version)
  }
  const close = (key: string) => leave(withoutOpening(openings.value, key))
  const closeAll = () => leave(new Map())

  /** Once more, with all that is stopped under it. */
  function retry(key: string) {
    set(key, { state: 'waiting', error: '', mine: true })
    const under = new Set([key])
    openings.value = new Map([...openings.value].map(([k, x]) => {
      if (x.state !== 'stopped' || !x.node.from || !under.has(x.node.from)) return [k, x]
      under.add(k)
      return [k, { ...x, state: 'waiting' as const }]
    }))
    next()
  }

  /** The page's question is about to be asked, and takes the place: what was running goes back in line. */
  function wait() {
    const key = going?.key
    if (letGo() && key) set(key, { state: 'waiting' })
  }

  /** The page's question was answered. `same`: with the rows it had already, so all that is open under them still is. */
  function answered(of: TreeAsked, a: SemanticAnswer, same = false) {
    const was = asked
    const before = shape.value
    asked = of
    shape.value = treeShape(of)
    roots.value = rootNodes(shape.value, a)
    if (same) return
    const eyes = (x: TreeAsked | null) => JSON.stringify([x?.version, x?.as?.kind, x?.as?.id])
    openings.value = carriedOver(before, shape.value, roots.value, openings.value, eyes(was) === eyes(of))
    seen = new Map()
    last.value = null
    turn.value += 1
  }

  /** The question has changed, and what it asks has not (a hierarchy in the place of its first level, or of another one that
   *  starts with the same): the answer stands, and its rows open on the levels of now. What was opened on others is closed. */
  function reshaped(of: TreeAsked) {
    if (!asked) return
    asked = of
    const before = shape.value
    const now = treeShape(of)
    if (JSON.stringify(now) === JSON.stringify(before)) return
    const fits = carriedOver(before, now, roots.value, openings.value, true)
    shape.value = now
    seen = new Map()
    leave(new Map([...openings.value].filter(([k]) => fits.has(k))))
  }

  /** The page's question failed: there is no row to open anything under, until it is answered. */
  function lost() {
    letGo()
    openings.value = new Map([...openings.value].map(([k, x]) => [k, { ...x, state: 'waiting' as const, answer: null, nodes: [], old: false, error: '', mine: false }]))
    asked = null
    roots.value = []
    seen = new Map()
    last.value = null
  }

  /** There is no question any more. */
  function clear() {
    lost()
    openings.value = new Map()
    shape.value = NO_SHAPE
  }

  /** «Stop»: nothing goes on, and what did not come says so. */
  function stop() {
    letGo()
    openings.value = stoppedOpenings(openings.value)
  }

  /** The opening shown last, asked again for its chain: its rows are right, and stay. */
  function askChain() {
    const it = last.value && openings.value.get(last.value)
    if (!it || it.state !== 'here' || it.answer?.chain) return
    set(it.key, { state: 'waiting', mine: true })
    next()
  }

  watch(o.held, (held) => { if (!held) next() })
  onScopeDispose(letGo)

  // one in line under a value that failed is asked with it, when it is asked again: nothing waits for it meanwhile
  const waits = computed(() => roots.value.length > 0 && ([...openings.value.values()].some((x) => x.state === 'asking') || !!nextOpening(openings.value)))
  const totalsOf = (x: Opening) => (asked ? totalsUnder(asked, x.node) : [])
  const lastOpening = computed(() => (last.value ? openings.value.get(last.value) ?? null : null))
  return { shape, roots, openings, turn, waits, lastOpening, totalsOf, open, close, closeAll, retry, wait, answered, reshaped, lost, clear, stop, askChain }
}
export type AnswerTree = ReturnType<typeof useAnswerTree>
