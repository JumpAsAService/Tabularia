// Plays on the diagram of a semantic model what composables/semanticStory.ts works out: the light of a
// check that went well, of a publication, of a write that has ended, the ticks and the cross on the cards.
// Nothing here is a guess: a tick is put only where the engine said so, and while it works nothing is
// said of how far it is. With reduced motion, or a hidden page, the ticks and the crosses are there and
// nothing moves; with the diagram not on the page, there is nothing to tell it on.
import { nextTick, onBeforeUnmount, provide, reactive, type InjectionKey } from 'vue'
import { playWave, stepMs, takeLight, type Wave } from '~/composables/flowWave'
import { createNodeWork, NODE_WORK_KEY } from '~/composables/nodeWork'
import { checkedOf, storyWave } from '~/composables/semanticStory'
import type { SmModel, SmSel } from '~/composables/semanticDesign'
import { reducedMotion } from '~/composables/useNodeSlide'
import { useTicks } from '~/composables/useTicks'

/** What the cards wear (components/semantic/SmNodeStory.vue): a tick for a few seconds, a cross until the next write. */
export interface SmStoryMarks { ticked: ReadonlySet<string>, crossed: ReadonlyMap<string, string> }
export const SM_STORY_KEY = 'smStory' as unknown as InjectionKey<SmStoryMarks>

const WARN_IN_MS = 220
/** --ease-out (assets/main.css) */
const EASE = 'cubic-bezier(0.16, 1, 0.3, 1)'
const alone = (nodes: [string, number][], last: number): Wave => ({ nodes: new Map(nodes), edges: new Map(), last })

/** `diagram`: the canvas as it is on the page now, or null. */
export function useSemanticStory(diagram: () => HTMLElement | null) {
  const { ticked, tick } = useTicks()
  const crossed = reactive(new Map<string, string>())
  const work = createNodeWork()
  provide(NODE_WORK_KEY, work.at)
  provide(SM_STORY_KEY, { ticked, crossed })

  let lights: { stop: () => void }[] = []
  const waiting = new Map<string, ReturnType<typeof setTimeout>>()

  /** The light goes at once. `same`: the diagram is still the one it was about, so its ticks are put now; else they go. */
  function stop(same = true) {
    for (const l of lights) l.stop()
    lights = []
    const late = [...waiting.keys()]
    for (const timer of waiting.values()) clearTimeout(timer)
    waiting.clear()
    if (same) tick(late)
    else ticked.clear()
  }
  onBeforeUnmount(() => stop(false))
  const giveWay = () => stop()
  /** Whether something is to be seen moving there: not over a thread that is in the hand, which has the eye. */
  const still = (root: HTMLElement) => document.hidden || reducedMotion() || 'linking' in root.dataset

  /** One story at a time, and nothing left of the one before. The ticks come as the light gets there, or at once when there is none. */
  function play(way: Wave, color: string, ticks: string[], quiet: string[] = []): HTMLElement | null {
    stop(false)
    const root = diagram()
    if (!root) return null
    if (still(root)) { tick(ticks); return null }
    takeLight(root, giveWay)
    lights.push(playWave(root, way, color, new Set(quiet)))
    const step = stepMs(way.last)
    for (const id of ticks) waiting.set(id, setTimeout(() => { waiting.delete(id); tick([id]) }, (way.nodes.get(id) ?? 0) * step))
    return root
  }

  /** The check found no problem: `keys` says which keys it counted, and which repeat. */
  function checked(model: SmModel, keys: unknown) {
    const found = [...checkedOf(keys)]
    const repeats = found.filter(([, how]) => how === 'repeats').map(([id]) => id)
    const way = storyWave(model)
    const root = play(way, 'var(--accent-2)', found.filter(([, how]) => how === 'ok').map(([id]) => id), repeats)
    if (!root || !repeats.length) return
    lights.push(playWave(root, alone(repeats.map((id) => [id, way.nodes.get(id) ?? 0]), way.last), 'var(--warning)', new Set(), 2))
    // the triangle, which the page has just put there, comes in with that light
    for (const id of repeats) {
      root.querySelector(`.vue-flow__node[data-id="${CSS.escape(id)}"] .wb`)?.animate([{ opacity: 0, transform: 'scale(0.6)' }, {}], { duration: WARN_IN_MS, delay: (way.nodes.get(id) ?? 0) * stepMs(way.last), easing: EASE, fill: 'backwards' })
    }
  }
  /** The element a problem is on has been opened: its card says which one it is. */
  function wrong(sel: SmSel) {
    if (sel?.kind !== 'table' && sel?.kind !== 'join') return
    const root = diagram()
    if (!root || still(root)) return
    takeLight(root, giveWay)
    lights.push(playWave(root, alone([[sel.key, 0]], 0), 'var(--danger)', new Set(), 2))
  }
  const published = (model: SmModel) => { play(storyWave(model), 'var(--accent)', []) }

  /** The table of the model is being written: its facts are at work since `since`. */
  function working(alias: string, since: number) {
    crossed.clear()
    work.start(alias, since)
  }
  /** It has ended. `model`: the diagram on screen, when it is the one written; the light then goes the way the tables were joined. */
  function written(alias: string, how: 'ok' | 'failed' | 'unknown', why: string, model: SmModel | null) {
    work.end(alias, how === 'ok')
    if (how === 'failed') crossed.set(alias, why)
    if (how !== 'ok') return
    if (model) play(storyWave(model, true), 'var(--accent-2)', [alias])
    else if (diagram()) tick([alias])
  }

  /** `tell` once what the page has just been given is drawn. */
  const drawn = async (tell: () => void) => { await nextTick(); tell() }
  return { checked, wrong, published, working, written, stop, drawn }
}
