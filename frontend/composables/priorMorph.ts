// The form of a prior that changes under the numbers (components/bayes/BayesPriorChart.vue): the one
// before turns into the new one. The chart always fills its box, so a prior ten times as wide was
// drawn exactly as before over other numbers. Here the axes are the new ones from the first frame and
// the OLD form is drawn on them, narrow or cut by the edges as it truly is there, then it becomes the
// new one: what is seen is the change, and it is true at both ends.
//
// A form is its points in the quantity's own units, each height a share of the highest. The page holds
// the new form from the start; only the animation says where it comes from. A change that comes on the
// way (someone typing) starts from what is on screen.
import type { BayesPriorAnswer } from '~/composables/bayesPriorCore'

export const MORPH_MS = 260
/** --ease-out (assets/main.css) */
const EASE = 'cubic-bezier(0.16, 1, 0.3, 1)'

export interface PriorForm {
  kind: 'curve' | 'histogram'
  /** a curve's points, or the edges of the bins (one more than `y`) */
  x: number[]
  /** 0 to 1 */
  y: number[]
  /** 5, 50 and 95 % */
  marks: number[]
}

/** Null where there is nothing to turn into something else: no drawing, or a density that goes to infinity. */
export function priorForm (a: BayesPriorAnswer | null | undefined): PriorForm | null {
  if (!a?.x || !a.y || (a.kind !== 'curve' && a.kind !== 'histogram')) return null
  const x = Array.from(a.x)
  const y = Array.from(a.y)
  const max = Math.max(...y)
  if (!(max > 0) || ![...x, ...y].every(Number.isFinite)) return null
  const q = a.quantiles
  return { kind: a.kind, x, y: y.map(v => v / max), marks: q ? [q.q5, q.q50, q.q95] : [] }
}

export const canMorph = (a: PriorForm | null, b: PriorForm | null): boolean =>
  !!a && !!b && a.kind === b.kind && a.x.length === b.x.length && a.y.length === b.y.length && a.marks.length === b.marks.length

/** The form `k` of the way from one to the other. */
export function blendForms (a: PriorForm, b: PriorForm, k: number): PriorForm {
  const mix = (p: number[], q: number[]) => q.map((v, i) => p[i]! + (v - p[i]!) * k)
  return { kind: b.kind, x: mix(a.x, b.x), y: mix(a.y, b.y), marks: mix(a.marks, b.marks) }
}

export interface PriorAxes { x0: number, x1: number, width: number, top: number, floor: number }
export const axisX = (v: number, ax: PriorAxes): number => ((v - ax.x0) / (ax.x1 - ax.x0 || 1)) * ax.width
const axisY = (v: number, ax: PriorAxes): number => ax.floor - Math.min(v, 1) * (ax.floor - ax.top)

/** The line of a curve and the area under it; a point with no finite height breaks the line. */
export function curvePaths (x: ArrayLike<number>, y: ArrayLike<number>, ax: PriorAxes): { d: string, area: string } {
  let d = ''
  let open = false
  for (let i = 0; i < x.length; i++) {
    const v = y[i]!
    if (!Number.isFinite(v)) { open = false; continue }
    d += `${open ? 'L' : 'M'}${axisX(x[i]!, ax).toFixed(2)} ${axisY(v, ax).toFixed(2)} `
    open = true
  }
  const end = axisX(x[x.length - 1]!, ax).toFixed(2)
  const start = axisX(x[0]!, ax).toFixed(2)
  return { d, area: d ? `${d}L${end} ${ax.floor} L${start} ${ax.floor} Z` : '' }
}

/** The bar of one bin. */
export function binBar (x: ArrayLike<number>, y: ArrayLike<number>, i: number, ax: PriorAxes): { x: number, w: number, y: number, h: number } {
  const left = axisX(x[i]!, ax)
  const right = axisX(x[i + 1]!, ax)
  const top = axisY(y[i]!, ax)
  return { x: left + 0.4, w: Math.max(right - left - 0.8, 0.6), y: top, h: ax.floor - top }
}

/** One chart's morphs: `to(...)` right after the new form is on the page, `forget()` when it draws another quantity. */
export function createPriorMorph () {
  let going: { from: PriorForm, to: PriorForm, clock: Animation } | null = null
  let shown: PriorForm | null = null
  /** What is on screen now: on the way, a form between the two. */
  const now = (): PriorForm | null => {
    const k = going?.clock.playState === 'running' ? going.clock.effect?.getComputedTiming().progress : null
    return going && k != null ? blendForms(going.from, going.to, k) : shown
  }
  function to (svg: SVGSVGElement | null, form: PriorForm | null, ax: PriorAxes): void {
    const from = now()
    shown = form
    going = null
    if (!svg || !from || !form || !canMorph(from, form) || document.hidden || window.matchMedia('(prefers-reduced-motion: reduce)').matches) return
    for (const a of svg.getAnimations({ subtree: true })) a.cancel()
    const timing = { duration: MORPH_MS, easing: EASE }
    let clock: Animation | undefined
    const play = (el: Element | null, first: Keyframe) => { const a = el?.animate([first, {}], timing); clock ??= a }
    if (form.kind === 'curve') {
      const was = curvePaths(from.x, from.y, ax)
      play(svg.querySelector('.curve'), { d: `path("${was.d}")` } as Keyframe)
      play(svg.querySelector('.area'), { d: `path("${was.area}")` } as Keyframe)
    } else {
      for (const el of svg.querySelectorAll<SVGRectElement>('.bar')) {
        const b = binBar(from.x, from.y, Number(el.dataset.bin), ax)
        play(el, { x: `${b.x}px`, width: `${b.w}px`, y: `${b.y}px`, height: `${b.h}px` } as Keyframe)
      }
    }
    svg.querySelectorAll('.qm').forEach((el, i) => {
      const at = (v: number) => Math.min(Math.max(axisX(v, ax), 0), ax.width)
      play(el, { transform: `translateX(${at(from.marks[i]!) - at(form.marks[i]!)}px)` })
    })
    if (clock) going = { from, to: form, clock }
  }
  return { to, forget: () => { going = null; shown = null } }
}
