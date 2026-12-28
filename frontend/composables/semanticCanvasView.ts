// What the canvas of a semantic model tells its cards (components/semantic/SmCanvas.vue provides it,
// components/semantic/SmCanvasNode.vue injects it): a card holds only its alias, and what it shows
// and what its buttons do come from here, as the Bayesian canvas's nodes do.
import type { InjectionKey } from 'vue'
import type { QuickAggregate } from '~/composables/semanticCanvas'

export interface SmColumnView {
  name: string
  dtype: string
  /** the attributes made of this column */
  used: string[]
  isDate: boolean
}

export interface SmNodeView {
  alias: string
  datasourceName: string
  /** the datasource is not in the list: gone, or not readable by this person */
  gone: boolean
  /** its first ingestion is not over: the columns come later */
  loading: boolean
  isFacts: boolean
  /** on the canvas, not in the model: joined to nothing yet */
  loose: boolean
  columns: SmColumnView[]
}

export interface SmCanvasView {
  node: (alias: string) => SmNodeView | undefined
  selected: (alias: string) => boolean
  /** the columns the element chosen reads, each with its place in the order they are named in */
  turns: (alias: string) => ReadonlyMap<string, number> | undefined
  problems: (alias: string) => number
  warning: (alias: string) => string
  editable: () => boolean
  /** a column becomes an attribute (a date one with its levels) */
  addAttribute: (alias: string, column: string) => void
  /** the quick measure menu of a column, opened at the button */
  measureMenu: (alias: string, column: string, at: HTMLElement) => void
  /** a loose table leaves the canvas */
  removeLoose: (alias: string) => void
  /** the card was widened to this many pixels (the edge pulled, a drag ended) */
  resized: (alias: string, width: number) => void
  /** the card's columns were scrolled this far (0: the card goes) */
  scrolled: (alias: string, top: number) => void
  /** the «Join to…» menu of a column, opened at the button */
  joinMenu: (alias: string, column: string, at: HTMLElement) => void
}

export const SM_CANVAS_VIEW: InjectionKey<SmCanvasView> = Symbol('semantic-canvas-view')
export type { QuickAggregate }
