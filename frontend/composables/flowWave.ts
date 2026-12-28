// Something that goes along a flow, one step at a time: the wave a run leaves behind when it has
// gone well, or a publication, the light along a connection just made, a flow the assistant builds, the path of what is chosen in the lineage.
//
// The order is worked out here on ids alone (`runWave`, `spreadFrom`); the motion is played on what
// Vue Flow has drawn (`playWave`, `buildFlow`), with animations that end by themselves: nothing of
// it is written on the nodes, on their positions or in the saved flow. Who calls asks about reduced
// motion first: here nothing does.

import { byHand } from '~/composables/lastPress'

export interface WaveEdge { id: string; source: string; target: string }
export interface Wave {
  /** node → the step at which it is reached */
  nodes: Map<string, number>
  /** edge → the step at which something leaves along it; `back`: from its target to its source */
  edges: Map<string, { at: number; back: boolean }>
  /** the last step */
  last: number
}

/** One step (alone, it takes longer: it is all there is to see), and the most a whole wave takes: a
    long flow goes faster, not on for longer. */
const STEP_MS = 130
const ALONE_MS = 220
const WAVE_MS = 780
/** --ease-out (assets/main.css) */
const EASE = 'cubic-bezier(0.16, 1, 0.3, 1)'
/** The part of an edge that is lit at one time. */
const LIT = 0.4

export function stepMs(last: number) { return last <= 1 ? ALONE_MS : Math.min(STEP_MS, WAVE_MS / last) }

/**
 * From where nothing comes in, onwards: a node is reached once everything that enters it has
 * arrived. An edge that skips steps leaves late, to arrive with the others. What turns in a circle
 * comes last, all together.
 */
export function runWave(edges: WaveEdge[]): Wave {
  const nodes = new Map<string, number>()
  const missing = new Map<string, number>()
  const out = new Map<string, WaveEdge[]>()
  for (const e of edges) {
    missing.set(e.source, missing.get(e.source) ?? 0)
    missing.set(e.target, (missing.get(e.target) ?? 0) + 1)
    out.set(e.source, [...(out.get(e.source) ?? []), e])
  }
  const queue = [...missing].filter(([, n]) => n === 0).map(([id]) => id)
  for (const id of queue) nodes.set(id, 0)
  const reached = new Map<string, number>()
  for (let i = 0; i < queue.length; i++) {
    const from = queue[i]!
    for (const e of out.get(from) ?? []) {
      reached.set(e.target, Math.max(reached.get(e.target) ?? 0, nodes.get(from)! + 1))
      missing.set(e.target, missing.get(e.target)! - 1)
      if (missing.get(e.target) === 0) {
        nodes.set(e.target, reached.get(e.target)!)
        queue.push(e.target)
      }
    }
  }
  let last = Math.max(0, ...nodes.values())
  if (nodes.size < missing.size) {
    last++
    for (const id of missing.keys()) if (!nodes.has(id)) nodes.set(id, last)
  }
  return { nodes, last, edges: new Map(edges.map((e) => [e.id, { at: Math.max(0, nodes.get(e.target)! - 1), back: false }])) }
}

/** From one node both ways: down what follows from it, up what it comes from. Never sideways. */
export function spreadFrom(edges: WaveEdge[], start: string): Wave {
  const nodes = new Map([[start, 0]])
  const lit: Wave['edges'] = new Map()
  for (const back of [false, true]) {
    const by = new Map<string, WaveEdge[]>()
    for (const e of edges) {
      const near = back ? e.target : e.source
      by.set(near, [...(by.get(near) ?? []), e])
    }
    const seen = new Map([[start, 0]])
    const queue = [start]
    for (let i = 0; i < queue.length; i++) {
      const at = seen.get(queue[i]!)!
      for (const e of by.get(queue[i]!) ?? []) {
        if (!lit.has(e.id)) lit.set(e.id, { at, back })
        const far = back ? e.source : e.target
        if (seen.has(far)) continue
        seen.set(far, at + 1)
        nodes.set(far, Math.min(nodes.get(far) ?? Infinity, at + 1))
        queue.push(far)
      }
    }
  }
  return { nodes, edges: lit, last: Math.max(...nodes.values()) }
}

const nodeOf = (root: Element, id: string) => root.querySelector<HTMLElement>(`.vue-flow__node[data-id="${CSS.escape(id)}"]`)
/** What is seen of a node: a flow's card, a table of the semantic model, a node of the Bayesian one. */
const cardOf = (node: HTMLElement | null) => node?.querySelector<HTMLElement>('.node, .smn, .bn')
const pathOf = (root: Element, id: string) =>
  root.querySelector<SVGPathElement>(`.vue-flow__edge[data-id="${CSS.escape(id)}"] .vue-flow__edge-path`)

const alight = new WeakMap<Element, () => void>()
/** One light at a time on a diagram: who is about to light it puts out the one another has lit there, or is about to
 * (`stop` is how one's own is put out, the same each time). */
export function takeLight(root: Element, stop: () => void) {
  const was = alight.get(root)
  alight.set(root, stop)
  if (was && was !== stop) was()
}

/** Lights the edges and the nodes in their order, in `color`. `stop` takes it all away at once (a drag starts). */
export function playWave(root: Element, wave: Wave, color: string, quiet: ReadonlySet<string> = new Set(), times = 1): { step: number; stop: () => void } {
  const step = stepMs(wave.last)
  const going: { animation: Animation; copy?: Element }[] = []
  // an edge whose nodes are moved, or on their way, takes its light with it
  const copies = new Map<Node, Element>()
  const moved = new MutationObserver((all) => { for (const { target } of all) copies.get(target)?.setAttribute('d', (target as Element).getAttribute('d') ?? '') })
  for (const [id, { at, back }] of wave.edges) {
    const path = pathOf(root, id)
    if (!path) continue
    // a copy over the edge: the edge's own dashes, colour and state stay what they are
    const copy = document.createElementNS('http://www.w3.org/2000/svg', 'path')
    copy.setAttribute('d', path.getAttribute('d') ?? '')
    copy.setAttribute('pathLength', '1')
    copy.setAttribute('class', 'wave-path')
    copy.style.stroke = color
    copy.style.strokeDasharray = `${LIT} ${1 + LIT}`
    path.parentElement!.append(copy)
    const way = [{ strokeDashoffset: LIT }, { strokeDashoffset: -1 }]
    // its head reaches the other end as the node there lights up; its tail follows
    const animation = copy.animate(back ? way.reverse() : way, { duration: step * (1 + LIT), delay: at * step, fill: 'both' })
    copies.set(path, copy)
    moved.observe(path, { attributeFilter: ['d'] })
    animation.onfinish = () => { copy.remove(); copies.delete(path); if (!copies.size) moved.disconnect() }
    going.push({ animation, copy })
  }
  for (const [id, at] of wave.nodes) {
    if (quiet.has(id)) continue
    const lit = `0 0 0 3px color-mix(in srgb, ${color} 60%, transparent), 0 0 20px color-mix(in srgb, ${color} 35%, transparent)`
    const node = nodeOf(root, id)
    const animation = (cardOf(node) ?? node)?.animate([{ offset: 0.25, boxShadow: lit }], { duration: 480, delay: at * step, easing: 'ease-out', iterations: times })
    if (animation) going.push({ animation })
  }
  return { step, stop: () => { moved.disconnect(); for (const { animation, copy } of going) { animation.cancel(); copy?.remove() } } }
}

/**
 * New nodes and edges come in in the order of the flow: an edge is drawn from its source, then the
 * node it leads to appears. Called right after they are put on the canvas: each is taken as it is
 * drawn, before it has been seen (an edge comes only once its nodes are measured). Returns how long
 * it all takes, in ms.
 */
export function buildFlow(root: Element, wave: Wave, fresh: { nodes: string[]; edges: string[] }): number {
  const step = stepMs(wave.last)
  const start = performance.now() + 120 // the frame that draws the new nodes is a long one
  const waiting = { nodes: new Set(fresh.nodes), edges: new Set(fresh.edges) }
  const delay = (at: number) => start + at * step - performance.now()
  const take = () => {
    for (const id of waiting.nodes) {
      const node = nodeOf(root, id)
      // what is inside, never Vue Flow's own element: its transform is the node's position
      const card = cardOf(node) ?? node?.firstElementChild
      if (!card) continue
      waiting.nodes.delete(id)
      card.animate([{ opacity: 0, transform: 'scale(0.9)' }, {}], { duration: 260, delay: delay(wave.nodes.get(id) ?? 0), easing: EASE, fill: 'backwards' })
    }
    for (const id of waiting.edges) {
      const path = pathOf(root, id)
      if (!path) continue
      waiting.edges.delete(id)
      const length = path.getTotalLength()
      path.animate([{ strokeDasharray: `0 ${length}` }, { strokeDasharray: `${length} 0` }], { duration: step * 1.2, delay: delay(wave.edges.get(id)?.at ?? 0), fill: 'backwards' })
    }
    if (!waiting.nodes.size && !waiting.edges.size) seen.disconnect()
  }
  const seen = new MutationObserver(take)
  seen.observe(root, { childList: true, subtree: true })
  setTimeout(() => seen.disconnect(), 2000) // something was never drawn
  take()
  return 120 + wave.last * step + 260
}

/** A connection just made by hand: a light goes along it from what it starts at, once it is drawn. */
export function lightEdge(root: Element | null, edge: WaveEdge, color = 'var(--accent)') {
  if (!root || document.hidden || !byHand()) return
  let light: ReturnType<typeof playWave> | null = null
  let out = false
  takeLight(root, () => { out = true; light?.stop() })
  requestAnimationFrame(() => requestAnimationFrame(() => { if (!out) light = playWave(root, runWave([edge]), color, new Set([edge.source])) }))
}
