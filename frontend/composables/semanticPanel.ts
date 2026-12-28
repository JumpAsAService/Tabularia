// The panel beside the diagram of a semantic model (pages/semantic-models/[id].vue): the list of the
// model's parts, or the one that is open in its place, gone into and out of as a folder of Explore is.
// What tells the way of a change and the row one comes back to is pure, and tested.
import { PAGE_MS, PAGE_PX } from '~/composables/rowsSlide'
import { aggregatesOf, hierarchiesOf, measuresOf, renameOf, rowRulesOf, sameSel, type SmModel, type SmSel } from '~/composables/semanticDesign'

/** 1 into a part, -1 back to the list, 0 from a part to another, null no change to show (the same part, or its new name). */
export type PanelWay = 1 | -1 | 0 | null
export function panelWay(was: SmSel, now: SmSel, before: SmModel, after: SmModel): PanelWay {
  if (!was) return now ? 1 : null
  if (!now) return -1
  return sameSel(was, now) || renameOf(before, after, was, now) ? null : 0
}

/** One key per row that follows its part when another one goes: the name, and which of its namesakes it is. */
export function partKeys(names: string[]): string[] {
  const seen = new Map<string, number>()
  return names.map((n) => {
    const k = seen.get(n) ?? 0
    seen.set(n, k + 1)
    return `${n}#${k}`
  })
}

/** A rule has no name of its own: its attribute and the datasource it reads tell it apart. */
export const rowKeys = {
  measure: (m: SmModel) => partKeys(measuresOf(m).map((x) => x.name)).map((k) => `measure:${k}`),
  hierarchy: (m: SmModel) => partKeys(hierarchiesOf(m).map((x) => x.name)).map((k) => `hierarchy:${k}`),
  aggregate: (m: SmModel) => partKeys(aggregatesOf(m).map((x) => x.name)).map((k) => `aggregate:${k}`),
  rule: (m: SmModel) => partKeys(rowRulesOf(m).map((x) => `${x.attribute}:${x.permissions?.datasource_id ?? ''}`)).map((k) => `rule:${k}`),
}

/** The row of the list a part has (`data-key`); null for a table, a join or an attribute, which have none, and for what is not there. */
export function rowKeyOf(m: SmModel, sel: SmSel): string | null {
  if (!sel || !(sel.kind in rowKeys)) return null
  const at = sel.kind === 'measure' ? measuresOf(m).findIndex((x) => x.name === sel.key) : Number(sel.key)
  return rowKeys[sel.kind as keyof typeof rowKeys](m)[at] ?? null
}

/** --ease-out (assets/main.css) */
const EASE = 'cubic-bezier(0.16, 1, 0.3, 1)'
const SWAP_MS = 120

/** What has just taken the panel comes in from its side; between two parts there is no side, only a fade. */
export function enterPanel(el: HTMLElement, way: 1 | -1 | 0): Animation {
  if (!way) return el.animate([{ opacity: 0 }, { opacity: 1 }], { duration: SWAP_MS, easing: 'ease' })
  return el.animate([{ transform: `translateX(${way * PAGE_PX}px)`, opacity: 0 }, { transform: 'none', opacity: 1 }], { duration: PAGE_MS, easing: EASE })
}
