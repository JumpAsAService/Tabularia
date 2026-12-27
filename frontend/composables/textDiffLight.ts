// What changes in a code, seen in the code itself: a version looked at beside one's own text (the
// SQL of a script, its files, a notebook), a proposal of the assistant applied or taken back, a
// version restored. The differences come from lineDiff.ts; here is how an editor (Monaco) shows
// them, for SqlEditor.vue and ScriptEditor.vue. The colours are in assets/diff-light.css.
//
// The version looked at is what the editor holds, in a model of its own: it can be run, selected
// and copied. The lines only one's own text has stand between its lines, where they were. So every
// line of one's own text is still on the screen, and the lines it shares with the version do not
// jump: they glide aside to make room for what the version adds.
import type * as Monaco from 'monaco-editor'
import { lineDiff, type LineDiff } from '~/composables/lineDiff'
import { byHand } from '~/composables/lastPress'

type MonacoApi = typeof Monaco

/** One difference: lines of the text before that are gone, and the ones that stand there now. */
export interface DiffBlock {
  /** the last line in common before it, in each of the two texts (0 = it opens the text) */
  before: number
  after: number
  /** the lines gone, by their number in the text before */
  gone: number[]
  /** the lines come, by their number in the text after */
  come: number[]
}

export function diffBlocks(diff: LineDiff): DiffBlock[] {
  const blocks: DiffBlock[] = []
  let before = 0
  let after = 0
  let open: DiffBlock | null = null
  for (const line of diff.lines) {
    if (line.kind === 'same') {
      before = line.before!
      after = line.after!
      open = null
      continue
    }
    if (!open) blocks.push(open = { before, after, gone: [], come: [] })
    if (line.kind === 'removed') open.gone.push(line.before!)
    else open.come.push(line.after!)
  }
  return blocks
}

/** The lines the two texts share: the number after of each number before. */
export function sharedLines(diff: LineDiff): Map<number, number> {
  return new Map(diff.lines.filter((l) => l.kind === 'same').map((l) => [l.before!, l.after!]))
}

/** The file a version opens on: the one that runs when it differs from one's own, else the first
 *  that does. Undefined: they are all the same. */
export function firstDiffering(files: { path: string; content: string }[], own: { path: string; content: string }[], entry: string): string | undefined {
  const mine = new Map(own.map((f) => [f.path, f.content]))
  const differ = files.filter((f) => mine.get(f.path) !== f.content).map((f) => f.path).sort((a, b) => a.localeCompare(b))
  return differ.includes(entry) ? entry : differ[0]
}

/** Most of a long text changed: a tint on every line would say nothing, the margin is enough. */
export function mostlyChanged(diff: LineDiff): boolean {
  const changed = diff.added + diff.removed
  return changed > 40 && changed > diff.lines.length * 0.6
}

export interface TextEdit {
  range: { startLineNumber: number; startColumn: number; endLineNumber: number; endColumn: number }
  text: string
}

/** The edits that make `after` of `before`, touching the changed lines only: the cursor, the
 *  scroll and the undo of whoever writes stay theirs. */
export function lineEdits(before: string, after: string): TextEdit[] {
  if (before === after) return []
  const a = before.split(/\r\n|\n/)
  const b = after.split(/\r\n|\n/)
  const end = (line: number) => a[line - 1]!.length + 1
  const edit = (l1: number, c1: number, l2: number, c2: number, text: string): TextEdit =>
    ({ range: { startLineNumber: l1, startColumn: c1, endLineNumber: l2, endColumn: c2 }, text })
  if (!before || !after) return [edit(1, 1, a.length, end(a.length), b.join('\n'))]
  return diffBlocks(lineDiff(before, after)).map((block) => {
    const text = block.come.map((n) => b[n - 1]!).join('\n')
    const first = block.gone[0]
    const last = block.gone.at(-1)
    if (first === undefined || last === undefined) {
      return block.before ? edit(block.before, end(block.before), block.before, end(block.before), `\n${text}`) : edit(1, 1, 1, 1, `${text}\n`)
    }
    if (block.come.length) return edit(first, 1, last, end(last), text)
    return last < a.length ? edit(first, 1, last + 1, 1, '') : edit(first - 1, end(first - 1), last, end(last), '')
  })
}

/** Writes `text` in a model as one change that Ctrl/Cmd+Z takes back, and only that. */
export function writeText(model: Monaco.editor.ITextModel, text: string) {
  const plain = (s: string) => s.replace(/\r\n?/g, '\n')
  model.pushStackElement()
  model.pushEditOperations([], lineEdits(model.getValue(), text), () => null)
  // line ends of more than one kind: whatever the edits left different is written whole
  if (plain(model.getValue()) !== plain(text)) model.pushEditOperations([], [{ range: model.getFullModelRange(), text }], () => null)
  model.pushStackElement()
}

/** What the strip over the code says of the version looked at. */
export interface DiffCount { added: number; removed: number; blocks: number; whole: boolean }

/** How long the lines just written stay lit. */
export const LIT_MS = 1600
const GLIDE_MS = 220
const FADE_MS = 150
/** --ease-out (assets/main.css) */
const EASE = 'cubic-bezier(0.16, 1, 0.3, 1)'
/** Lines measured beyond the ones in view: what comes in from the edge has a place it comes from. */
const MARGIN_LINES = 80

/** Where the lines stand on the screen, from the top of `root`: the text's, and the ones between them. */
interface Places { lines: Map<number, number>; between: Map<number, number>; scroll: number }
type From = (line: number) => number | undefined

interface Zone { id: string; zone: Monaco.editor.IViewZone; gone: number[]; tops: number[] }

/** Shows differences in one editor. `root` is the box whose top the lines are measured from: it
 *  holds the editor and what comes and goes over it. */
export function codeLight(m: MonacoApi, editor: Monaco.editor.IStandaloneCodeEditor, root: () => HTMLElement | null) {
  const host = editor.getContainerDomNode()
  let marks: Monaco.editor.IEditorDecorationsCollection | null = null
  let here: Monaco.editor.IEditorDecorationsCollection | null = null
  let lit: Monaco.editor.IEditorDecorationsCollection | null = null
  let litTimer: ReturnType<typeof setTimeout> | undefined
  let blocks: DiffBlock[] = []
  let zones: Zone[] = []
  let gliding: Animation[] = []

  const colour = (name: string) => getComputedStyle(host).getPropertyValue(name).trim()
  const whole = (line: number, options: Monaco.editor.IModelDecorationOptions): Monaco.editor.IModelDeltaDecoration =>
    ({ range: new m.Range(line, 1, line, 1), options: { isWholeLine: true, ...options } })

  // ── the lines only one's own text has, between the version's ──
  function measure(node: HTMLElement): { heights: number[]; height: number } {
    // off the screen, as wide as the code: how many rows each line takes
    const info = editor.getLayoutInfo()
    const box = document.createElement('div')
    box.className = 'dl-measure'
    box.style.width = `${info.contentWidth - info.verticalScrollbarWidth}px`
    const copy = node.cloneNode(true) as HTMLElement
    box.append(copy)
    host.append(box)
    const heights = [...copy.children].map((row) => (row as HTMLElement).offsetHeight)
    box.remove()
    return { heights, height: heights.reduce((sum, h) => sum + h, 0) }
  }
  function layRows(z: Zone) {
    const { heights, height } = measure(z.zone.domNode)
    z.zone.heightInPx = height
    let top = 0
    z.tops = heights.map((h) => { const at = top; top += h; return at })
    const margin = z.zone.marginDomNode!
    margin.style.setProperty('--dl-left', `${editor.getLayoutInfo().decorationsLeft}px`)
    ;[...margin.children].forEach((row, i) => { (row as HTMLElement).style.height = `${heights[i]}px` })
  }
  function putZones(own: Monaco.editor.ITextModel, wrap: boolean, faint: boolean) {
    const lineHeight = `${editor.getOption(m.editor.EditorOption.lineHeight)}px`
    const tab = own.getOptions().tabSize
    zones = blocks.filter((b) => b.gone.length).map((b) => {
      const domNode = document.createElement('div')
      domNode.className = 'dl-zone'
      domNode.classList.toggle('dl-wrap', wrap)
      const marginDomNode = document.createElement('div')
      marginDomNode.className = 'dl-zone-margin'
      for (const node of [domNode, marginDomNode]) { editor.applyFontInfo(node); node.style.lineHeight = lineHeight; node.style.tabSize = String(tab); node.classList.toggle('dl-faint', faint) }
      for (const n of b.gone) {
        const row = document.createElement('div')
        row.className = 'dl-row'
        // Monaco's own colouring, escaped by it; its hard spaces would not wrap at the words
        row.innerHTML = m.editor.colorizeModelLine(own, n, tab).replace(/&#160;|&nbsp;/g, ' ') || ' '
        domNode.append(row)
        const sign = document.createElement('div')
        sign.className = 'dl-minus'
        marginDomNode.append(sign)
      }
      const z: Zone = { id: '', gone: b.gone, tops: [], zone: { afterLineNumber: b.after, domNode, marginDomNode, heightInPx: 0 } }
      layRows(z)
      return z
    })
    editor.changeViewZones((to) => { for (const z of zones) z.id = to.addZone(z.zone) })
  }
  const onLayout = editor.onDidLayoutChange(() => {
    if (!zones.length) return
    editor.changeViewZones((to) => { for (const z of zones) { layRows(z); to.layoutZone(z.id) } })
  })

  const zoneTop = (z: Zone) => (z.zone.afterLineNumber ? editor.getBottomForLineNumber(z.zone.afterLineNumber) : 0)

  // ── where the lines are, and the way from there ──
  const boxTop = () => host.getBoundingClientRect().top - (root()?.getBoundingClientRect().top ?? 0)
  function span(): [number, number] {
    const ranges = editor.getVisibleRanges()
    const count = editor.getModel()?.getLineCount() ?? 1
    return [Math.max(1, (ranges[0]?.startLineNumber ?? 1) - MARGIN_LINES), Math.min(count, (ranges.at(-1)?.endLineNumber ?? 1) + MARGIN_LINES)]
  }
  /** Taken before a change: where every line near the view is now, also half way of a glide. */
  function places(): Places {
    const scroll = editor.getScrollTop()
    const base = boxTop() - scroll
    const lines = new Map<number, number>()
    const [from, to] = span()
    for (let n = from; n <= to; n++) lines.set(n, base + editor.getTopForLineNumber(n))
    const between = new Map<number, number>()
    for (const z of zones) { const top = zoneTop(z); z.gone.forEach((n, i) => between.set(n, base + top + z.tops[i]!)) }
    // turned round half way: from where a line is seen, not from where it was going
    if (gliding.length) {
      const done = new Set<string>()
      for (const [node, line, row] of drawn()) {
        const map = row ? between : lines
        if (done.has(`${row}${line}`) || !map.has(line)) continue
        done.add(`${row}${line}`)
        map.set(line, map.get(line)! + new DOMMatrix(getComputedStyle(node).transform).m42)
      }
    }
    return { lines, between, scroll }
  }

  /** What is drawn now: every node of a line (its text, its tint, its margin) and of the lines between. */
  function drawn(): [node: HTMLElement, line: number, row: boolean, text: boolean][] {
    const [from, to] = span()
    const tops: [number, number][] = []
    for (let n = from; n <= to; n++) tops.push([editor.getTopForLineNumber(n), n])
    const out: [HTMLElement, number, boolean, boolean][] = []
    for (const node of host.querySelectorAll<HTMLElement>('.view-lines > .view-line, .view-overlays > div, .margin-view-overlays > div')) {
      const top = parseFloat(node.style.top)
      let line = 0
      for (const [t, n] of tops) { if (t > top + 0.5) break; line = n }
      if (line) out.push([node, line, false, node.classList.contains('view-line')])
    }
    for (const z of zones) {
      z.gone.forEach((n, i) => {
        out.push([z.zone.domNode.children[i] as HTMLElement, n, true, true], [z.zone.marginDomNode!.children[i] as HTMLElement, n, true, false])
      })
    }
    return out
  }

  function settle() {
    for (const a of gliding) a.cancel()
    gliding = []
  }
  /** The lines go from where they were (`from`, `between`) to where they are; what was nowhere
   *  comes up in its place. `reddened`: the lines between that were already so. */
  function glide(from: From, between: From, reddened?: (line: number) => boolean, faded?: (line: number) => boolean) {
    settle()
    if (!byHand()) return
    // coloured before it is drawn: a line coloured a moment later is drawn again, and would jump
    const model = editor.getModel()
    if (model) m.editor.colorizeModelLine(model, span()[1])
    editor.render(true)
    const base = boxTop() - editor.getScrollTop()
    const height = host.clientHeight
    const seen = (top: number) => top > -height * 0.5 && top < height * 1.5
    const play = (node: HTMLElement, frames: Keyframe[], duration: number, delay = 0) =>
      gliding.push(node.animate(frames, { duration, delay, easing: EASE, fill: 'backwards' }))
    const zoneAt = new Map<number, number>()
    for (const z of zones) { const top = zoneTop(z); z.gone.forEach((n, i) => zoneAt.set(n, base + top + z.tops[i]!)) }
    for (const [node, line, row, text] of drawn()) {
      const to = row ? zoneAt.get(line)! : base + editor.getTopForLineNumber(line)
      if (!seen(to)) continue
      const was = row ? between(line) : from(line)
      if (was === undefined) {
        play(node, [{ opacity: 0 }, {}], FADE_MS, 50)
        continue
      }
      // a line that comes from another part of the text would cross the whole view: it is just there
      const way = Math.abs(was - to) < height ? was - to : 0
      if (Math.abs(way) > 0.5) play(node, [{ transform: `translateY(${way}px)` }, { transform: 'none' }], GLIDE_MS)
      if (row && !reddened?.(line)) play(node, [{ backgroundColor: 'transparent' }, {}], FADE_MS)
      if (!row && !text && faded?.(line)) play(node, [{ backgroundColor: 'var(--dl-gone)' }, { backgroundColor: 'transparent' }], GLIDE_MS)
    }
  }
  // the hand on the wheel is not followed by a glide
  const onWheel = () => { if (gliding.length) settle() }
  host.addEventListener('wheel', onWheel, { passive: true })

  /** Scrolls so that the first line both texts have in view stays where it was. */
  function hold(from: From, was: Places) {
    if (!was.scroll) { editor.setScrollTop(0, m.editor.ScrollType.Immediate); return }
    const box = boxTop()
    const count = editor.getModel()?.getLineCount() ?? 0
    let first: { line: number; top: number } | null = null
    for (let n = 1; n <= count; n++) {
      const top = from(n)
      if (top !== undefined && top >= box - 1 && (!first || top < first.top)) first = { line: n, top }
    }
    editor.setScrollTop(first ? editor.getTopForLineNumber(first.line) - (first.top - box) : was.scroll, m.editor.ScrollType.Immediate)
  }

  // ── the marks ──
  function clear() {
    settle()
    unlight()
    marks?.clear()
    here?.clear()
    if (zones.length) editor.changeViewZones((to) => { for (const z of zones) to.removeZone(z.id) })
    marks = here = null
    zones = []
    blocks = []
  }
  /** Marks the differences with the text `diff` was taken from, for as long as they are looked at.
   *  `own`: that text's model, to show its lines between the version's. */
  function mark(diff: LineDiff, own?: Monaco.editor.ITextModel, wrap = false) {
    clear()
    blocks = diff.whole ? [] : diffBlocks(diff)
    const plus = colour('--accent-2')
    const minus = colour('--danger')
    const faint = mostlyChanged(diff)
    const tint = faint ? {} : { className: 'dl-come', marginClassName: 'dl-come' }
    const ruler = (color: string) => ({ overviewRuler: { color, position: m.editor.OverviewRulerLane.Full } })
    marks = editor.createDecorationsCollection(blocks.flatMap((b) => [
      ...b.come.map((n) => whole(n, { ...tint, linesDecorationsClassName: 'dl-plus', ...ruler(plus) })),
      ...(b.come.length ? [] : [whole(Math.max(1, b.after), { ...ruler(minus), ...(own ? {} : { linesDecorationsClassName: b.after ? 'dl-cut' : 'dl-cut dl-cut-top' }) })]),
    ]))
    if (own) putZones(own, wrap, faint)
  }

  /** Lights the lines of a change just written, for a moment, and goes to the first of them. */
  function tell(diff: LineDiff, go = true) {
    unlight()
    const news = diffBlocks(diff)
    if (!news.length) return
    const tint = mostlyChanged(diff) ? {} : { className: 'dl-new', marginClassName: 'dl-new' }
    lit = editor.createDecorationsCollection(news.flatMap((b) => b.come.length
      ? b.come.map((n) => whole(n, { ...tint, linesDecorationsClassName: 'dl-new-bar' }))
      : [whole(Math.max(1, b.after), { linesDecorationsClassName: `dl-new-cut${b.after ? '' : ' dl-cut-top'}` })]))
    host.dataset.dlLit = ''
    litTimer = setTimeout(unlight, LIT_MS)
    if (go && !news.some((b) => inView(b))) reach(news[0]!)
  }
  function unlight() {
    clearTimeout(litTimer)
    lit?.clear()
    lit = null
    delete host.dataset.dlLit
  }

  // ── going to a difference ──
  function extent(b: DiffBlock): [number, number] {
    const z = zones.find((x) => x.gone === b.gone)
    const first = b.come[0] ?? Math.max(1, b.after)
    const last = b.come.at(-1) ?? first
    const top = z ? zoneTop(z) : editor.getTopForLineNumber(first)
    return [top, b.come.length || !z ? editor.getBottomForLineNumber(last) : top + (z.zone.heightInPx ?? 0)]
  }
  function inView(b: DiffBlock): boolean {
    const [top, bottom] = extent(b)
    const from = editor.getScrollTop()
    const height = editor.getLayoutInfo().height
    return top >= from && Math.min(bottom, top + height / 2) <= from + height
  }
  function reach(b: DiffBlock) {
    settle()
    const height = editor.getLayoutInfo().height
    if (!inView(b)) {
      const [top, bottom] = extent(b)
      const to = Math.max(0, top - Math.max(40, (height - (bottom - top)) / 2))
      const now = editor.getScrollTop()
      if (byHand()) {
        // from far, only the last stretch is travelled: the rest would be a blur
        if (Math.abs(to - now) > height) editor.setScrollTop(to - Math.sign(to - now) * height, m.editor.ScrollType.Immediate)
        editor.updateOptions({ smoothScrolling: true })
        editor.setScrollTop(to, m.editor.ScrollType.Smooth)
        editor.updateOptions({ smoothScrolling: false })
      } else editor.setScrollTop(to, m.editor.ScrollType.Immediate)
    }
    // whoever goes on by typing goes on from here
    editor.setPosition({ lineNumber: b.come[0] ?? Math.max(1, b.after), column: 1 })
  }
  /** Goes to the difference number `i` (from 0) of the marked ones. */
  function go(i: number) {
    const b = blocks[i]
    if (!b) return
    here?.clear()
    here = editor.createDecorationsCollection(b.come.map((n) => whole(n, { className: 'dl-here', marginClassName: 'dl-here' })))
    for (const z of zones) for (const node of [z.zone.domNode, z.zone.marginDomNode!]) node.classList.toggle('dl-here', z.gone === b.gone)
    reach(b)
  }
  /** Whether one of the marked differences is in view, or there is none to see. */
  const sees = () => !blocks.length || blocks.some(inView)
  /** The difference one would go to first from what is in view: the next one, or the one before. */
  function nearest(way: 1 | -1): number {
    const from = editor.getScrollTop()
    const next = blocks.findIndex((b) => extent(b)[0] >= from)
    if (way > 0) return Math.max(0, next)
    const before = (next < 0 ? blocks.length : next) - 1
    return before < 0 ? blocks.length - 1 : before
  }

  return {
    places, hold, glide, settle, clear, mark, tell, unlight, go, nearest, sees,
    dispose() {
      settle()
      clearTimeout(litTimer)
      onLayout.dispose()
      host.removeEventListener('wheel', onWheel)
    },
  }
}
export type CodeLight = ReturnType<typeof codeLight>
