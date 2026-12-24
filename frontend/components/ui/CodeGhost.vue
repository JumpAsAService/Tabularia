<script setup lang="ts">
// The code, readable at once, where Monaco will be: the same font, line height and gutter, so
// that nothing moves when the editor takes its place and colours it. It can be scrolled, selected
// and focused; the editor goes on from there (composables/codeGhost.ts).
import { computed, ref } from 'vue'
import { useTheme } from '~/composables/useTheme'
import { ghostFont, ghostHang, ghostLines, ghostParts, type GhostSpot, type GhostState } from '~/composables/codeGhost'

const props = withDefaults(defineProps<{
  text: string
  label: string
  wrap?: boolean
  tabSize?: number
  /** the border an editor's box has, when the ghost stands alone */
  framed?: boolean
}>(), { wrap: false, tabSize: 2, framed: false })

const { theme } = useTheme()
const font = ghostFont(import.meta.client ? navigator.userAgent : '')
const root = ref<HTMLElement | null>(null)
const lines = computed(() => ghostLines(props.text))

/** The line and column of a selection's end, if it is in the code. An end on the gutter or
 *  between two lines (a triple click) is the start of that line, or the end of the one before. */
function spot(node: Node | null, offset: number): GhostSpot | null {
  const box = root.value
  if (!node || !box?.contains(node)) return null
  if (node === box) return offset < box.children.length ? { lineNumber: offset + 1, column: 1 } : end()
  const line = (node instanceof Element ? node : node.parentElement)?.closest('.ln')
  const tx = line?.querySelector<HTMLElement>('.tx')
  if (!tx) return null
  const lineNumber = Number(tx.dataset.n)
  if (!tx.contains(node)) return { lineNumber, column: node === line && offset > 1 ? (tx.textContent?.length ?? 0) + 1 : 1 }
  const before = document.createRange() // the line may be in several pieces
  before.setStart(tx, 0)
  before.setEnd(node, offset)
  return { lineNumber, column: before.toString().length + 1 }
}
/** The end of the last line drawn. */
function end(): GhostSpot {
  return { lineNumber: lines.value.length, column: (lines.value.at(-1)?.length ?? 0) + 1 }
}

/** A selection of everything drawn is one of the whole text: a very long one is drawn in part. */
function whole(from: GhostSpot, to: GhostSpot) {
  const last = end()
  const [a, b] = from.lineNumber < to.lineNumber || (from.lineNumber === to.lineNumber && from.column <= to.column) ? [from, to] : [to, from]
  if (a.lineNumber !== 1 || a.column !== 1 || b.lineNumber !== last.lineNumber || b.column < last.column) return { from, to }
  const all = props.text.split(/\r\n|\r|\n/)
  return { from: a, to: { lineNumber: all.length, column: all.at(-1)!.length + 1 } }
}

function state(): GhostState | undefined {
  const el = root.value
  if (!el) return undefined
  const sel = window.getSelection()
  const from = sel && !sel.isCollapsed ? spot(sel.anchorNode, sel.anchorOffset) : null
  const to = from ? spot(sel!.focusNode, sel!.focusOffset) : null
  return { top: el.scrollTop, left: el.scrollLeft, focused: el.contains(document.activeElement), selection: from && to ? whole(from, to) : null }
}

/** Ctrl/Cmd+A selects the code, not the page around it. */
function selectAll(e: KeyboardEvent) {
  if (!(e.ctrlKey || e.metaKey) || e.altKey || e.shiftKey || e.key.toLowerCase() !== 'a') return
  const all = root.value?.querySelectorAll('.tx')
  if (!all?.length) return
  e.preventDefault()
  const last = all[all.length - 1]!
  window.getSelection()?.setBaseAndExtent(all[0]!, 0, last, last.childNodes.length)
}

/** Where the text node of a line's column is. */
function place(s: GhostSpot): [Node, number] | null {
  const tx = root.value?.querySelector(`[data-n="${s.lineNumber}"]`)
  if (!tx) return null
  const walker = document.createTreeWalker(tx, NodeFilter.SHOW_TEXT)
  let left = s.column - 1
  for (let node = walker.nextNode(); node; node = walker.nextNode()) {
    const length = node.textContent!.length
    if (left <= length) return [node, left]
    left -= length
  }
  return [tx, tx.childNodes.length]
}

/** Goes on from another ghost of the same code: its scroll, its focus, its selection. */
function restore(was: GhostState | undefined) {
  const el = root.value
  if (!el || !was) return
  el.scrollTop = was.top
  el.scrollLeft = was.left
  if (was.focused) el.focus({ preventScroll: true })
  const from = was.selection && place(was.selection.from)
  const to = was.selection && place(was.selection.to)
  if (from && to) window.getSelection()?.setBaseAndExtent(...from, ...to)
}
defineExpose({ state, restore })
</script>

<template>
  <div
    ref="root" class="code-ghost" :class="{ dark: theme !== 'light', wrap, framed }" :style="[font, { tabSize }]"
    tabindex="0" role="textbox" aria-readonly="true" aria-multiline="true" :aria-label="label" aria-busy="true"
    @keydown="selectAll"
  >
    <div v-for="(line, i) in lines" :key="i" class="ln">
      <span class="no" aria-hidden="true">{{ i + 1 }}</span>
      <span class="tx" :data-n="i + 1" :style="wrap ? { paddingLeft: `${ghostHang(line, tabSize)}ch`, textIndent: `-${ghostHang(line, tabSize)}ch` } : undefined"><template v-if="wrap"><template v-for="(part, k) in ghostParts(line)" :key="k">{{ part }}<wbr></template></template><template v-else>{{ line }}</template></span>
    </div>
  </div>
</template>

<style scoped>
.code-ghost {
  height: 100%; box-sizing: border-box; overflow: auto; scrollbar-width: none; text-align: left; cursor: text;
  font-size: 13px; font-variant-ligatures: none; font-feature-settings: "liga" 0, "calt" 0;
}
.code-ghost.framed { border: 1px solid var(--border-soft); border-radius: var(--radius-control); }
/* Monaco's two looks, «vs» and «vs-dark», whatever the app's theme */
.code-ghost { background: #fffffe; color: #000000; --no: #237893; --no-on: #0b216f; --here: #eeeeee; }
.code-ghost.dark { background: #1e1e1e; color: #d4d4d4; --no: #858585; --no-on: #c6c6c6; --here: #282828; }
.ln { display: flex; align-items: flex-start; min-height: 1lh; }
/* the gutter of the editor: five digits, then its decorations and folding */
.no { flex: none; width: 5ch; margin-right: 26px; text-align: right; color: var(--no); user-select: none; }
.ln:first-child .no { color: var(--no-on); }
/* the current line, as the editor frames it */
.ln:first-child .tx { box-shadow: inset 0 2px var(--here), inset 0 -2px var(--here); flex-grow: 1; }
.tx { min-width: 0; min-height: 1lh; white-space: pre; }
/* wraps where the editor does: whole characters, its scrollbar's room kept aside */
.wrap .tx { flex: none; width: calc(round(down, calc(100% - 5ch - 42px), 1ch) - 1ch); white-space: pre-wrap; overflow-wrap: anywhere; }
</style>
