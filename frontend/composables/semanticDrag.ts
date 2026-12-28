// An item of the semantic model designer being dragged from the model (left) to «Righe», «Colonne» or «Valori»
// (centre). An HTML5 drag, as the Viewer's fields (fieldDrag.ts): its data cannot be read until the
// drop, so what is dragged is kept here for the areas to say whether they take it. Clicking an item's
// «add» button, or Enter on it, does the same without a pointer.
import { ref } from 'vue'
import type { PanelArea } from '~/composables/semanticDesign'

export const SEMANTIC_DRAG_TYPE = 'application/x-tabularia-semantic'

/** `from`: the well it is taken from, when it is a chip of the question and not an item of the list. */
export interface SemanticDragged { kind: 'attribute' | 'measure' | 'hierarchy', name: string, from?: PanelArea }

export const draggedSemantic = ref<SemanticDragged | null>(null)

export function startSemanticDrag(e: DragEvent, item: SemanticDragged) {
  draggedSemantic.value = item
  // no plain text: let go a little too low, on the value of a filter, the name would be written into it
  e.dataTransfer?.setData(SEMANTIC_DRAG_TYPE, item.name)
  if (e.dataTransfer) e.dataTransfer.effectAllowed = item.from ? 'copyMove' : 'copy'
}

export function endSemanticDrag() {
  draggedSemantic.value = null
}

/** The model an item is dragged from, when the list is not the model's own page but a dashboard's designer, where the canvas takes
 *  it (docs/specs/semantic-model-consumers.md, «The designer», «A new tile from the model's fields»). */
export const draggedFromModel = ref<{ id: number, model: Record<string, any> } | null>(null)

/** The item a drag event carries, when it is one of ours. */
export function semanticDragOf(e: DragEvent): SemanticDragged | null {
  return e.dataTransfer?.types.includes(SEMANTIC_DRAG_TYPE) ? draggedSemantic.value : null
}

// ── a datasource dragged from the catalog to the canvas ──────────────────────

export const SEMANTIC_DS_DRAG_TYPE = 'application/x-tabularia-semantic-datasource'

/** The datasource being dragged from the catalog (as above: its data is unreadable until the drop). */
export const draggedDatasource = ref<number | null>(null)

export function startDatasourceDrag(e: DragEvent, id: number) {
  draggedDatasource.value = id
  e.dataTransfer?.setData(SEMANTIC_DS_DRAG_TYPE, String(id))
  e.dataTransfer?.setData('text/plain', String(id))
  if (e.dataTransfer) e.dataTransfer.effectAllowed = 'copy'
}

export function endDatasourceDrag() {
  draggedDatasource.value = null
}

/** The datasource a drag event carries, when it is one of ours. */
export function datasourceDragOf(e: DragEvent): number | null {
  return e.dataTransfer?.types.includes(SEMANTIC_DS_DRAG_TYPE) ? draggedDatasource.value : null
}
