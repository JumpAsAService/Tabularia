<script setup lang="ts">
// The answer of a question when it needs more than the data grid: a hierarchy in the rows, whose values open on the rows of the
// next level (composables/semanticTree.ts), and a header of two lines when the columns hold measures for several combinations.
// Each group of rows comes in chunks, so a wide answer of many rows costs what the rows on screen cost.
//
// The row pressed says so at once and never moves under the pointer: its rows come out from under it, and the ones below slide to
// their place (composables/semanticDrill.ts). From the keyboard, and under reduced motion, nothing moves.
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ChevronRight, CircleAlert } from 'lucide-vue-next'
import { readableNumber } from '~/composables/readableNumber'
import { byHand } from '~/composables/lastPress'
import { CLOSE_MS, OPEN_MS, roomLent, rowMoves, rowSeen, type RowMove, type RowSpot } from '~/composables/semanticDrill'
import {
  answerLines, levelUnder, levelsOpen, openingKey, treeColumns, measureCellAt,
  type AnswerLine, type AnswerNode, type Opening, type TreeColumn, type TreeStep,
} from '~/composables/semanticTree'
import type { AnswerTree } from '~/composables/useAnswerTree'
import { reducedMotion } from '~/composables/useNodeSlide'
import { answerHeader } from '~/composables/semanticDesign'
import type { SemanticAnswerColumn } from '~/composables/useSemanticModels'

const CHUNK = 200
const CHUNK_UNDER = 100
const { t, locale } = useI18n()
const props = defineProps<{
  columns: SemanticAnswerColumn[]
  tree: AnswerTree
  /** another answer is on its way: all of this one is the one before */
  busy?: boolean
  /** why no value can be opened now, in words */
  blocked?: string
  /** the warnings said above the table */
  told?: string[]
}>()

const shape = computed(() => props.tree.shape.value)
const openings = computed(() => props.tree.openings.value)

// ── the lines ──
const limits = reactive(new Map<string, number>())
const chunkOf = (group: string) => (group ? CHUNK_UNDER : CHUNK)
const limitOf = (group: string) => limits.get(group) ?? chunkOf(group)
const showMore = (group: string) => limits.set(group, limitOf(group) + chunkOf(group))
watch(() => JSON.stringify(shape.value.rows), () => limits.clear())
/** the value pressed that cannot be opened now: it says why, under it */
const refused = ref('')
watch(() => props.blocked, () => { refused.value = '' })
const beyond = (o: Opening) => { const names = props.tree.totalsOf(o); return names.length ? t('semanticAsk.totalUnder', { names: names.join(', ') }) : '' }
const lines = computed(() => answerLines(shape.value, props.tree.roots.value, openings.value, limitOf, { refused: refused.value, told: props.told, beyond }))
const rootsShown = computed(() => Math.min(limitOf(''), props.tree.roots.value.length))

// ── the columns ──
// the same ones while nothing is added to them: the rows are drawn again only for what changes in them (`v-memo`)
const cols = computed<TreeColumn[]>((was) => {
  const now = treeColumns(shape.value, props.columns, openings.value.values())
  return was && now.length === was.length && now.every((c, i) => c.id === was[i]!.id && c.name === was[i]!.name && c.kind === was[i]!.kind) ? was : now
})
const isNum = (c: SemanticAnswerColumn) => /^(int|float|number|decimal)/i.test(c.kind)
const header = computed(() => answerHeader(cols.value))
const numCols = computed(() => new Set(cols.value.filter(isNum).map((c) => c.name)))
/** Whether the values of a column go down a hierarchy. */
const isTree = (name: string) => (shape.value.levels[name]?.length ?? 0) > 1
const DATE_LEVEL = /^(.+)\.(year|quarter|month|week|day)$/
/** A level in words: `Sold on · Year`, and below the first of its hierarchy `Month` alone. */
function levelSaid(level: string, alone = false) {
  const [, name, part] = DATE_LEVEL.exec(level) ?? []
  return !part ? level : alone ? t(`semanticDesigner.level_${part}`) : `${name} · ${t(`semanticDesigner.level_${part}`)}`
}
const open = computed(() => levelsOpen(shape.value, openings.value.values()))
// the levels still closed keep their room in the header (a few of them): opening one does not push the numbers aside
const ROOM = 3
const headLevels = (name: string) => shape.value.levels[name]!.slice(0, Math.max(ROOM, open.value[name]!))

function text(v: unknown, kind: string): string {
  if (v === null || v === undefined) return '∅'
  if (typeof v === 'number') return readableNumber(v, kind)
  return String(v)
}
/** What a screen reader says for a value: a NULL by its name, not by its sign. */
const spoken = (s: TreeStep) => (s.value === null ? t('semanticDesigner.emptyValue') : text(s.value, s.kind))
const stepOf = (node: AnswerNode, row: string) => node.at[row]!.at(-1)!
const isRow = (c: TreeColumn) => shape.value.rows.includes(c.id)
const numText = (node: AnswerNode, c: TreeColumn) => text(measureCellAt(node, c.id), c.kind)
const isOpen = (line: AnswerLine, row: string) => line.what === 'row' && !!line.open[row]
const waits = (line: AnswerLine, row: string) => line.what === 'row' && (line.open[row] === 'waiting' || line.open[row] === 'asking')
const sayOf = (line: AnswerLine & { what: 'row' }, row: string) =>
  `${t(isOpen(line, row) ? 'semanticAsk.closeRow' : 'semanticAsk.openRow', { value: spoken(stepOf(line.node, row)) })}, ${levelSaid(stepOf(line.node, row).level)}`

// ── opening and closing ──
const DOUBLE_MS = 350
let pressedAt = 0
function press(e: MouseEvent, node: AnswerNode, row: string) {
  // the second press of a double click would close what the first has opened
  if (e.detail > 1 && e.timeStamp - pressedAt < DOUBLE_MS) return
  pressedAt = e.timeStamp
  turnOver(node, row)
}
function turnOver(node: AnswerNode, row: string) {
  const key = openingKey(node, row)
  const was = refused.value
  refused.value = ''
  if (openings.value.has(key)) return props.tree.close(key)
  if (props.blocked) { refused.value = was === key ? '' : key; return }
  props.tree.open(node, row)
}
const rowOf = (key: string) => body.value?.querySelector<HTMLTableRowElement>(`tr[data-key="${CSS.escape(key)}"]`)
const buttonOf = (key: string, row: string) => rowOf(key)?.querySelector<HTMLElement>(`.dv[data-row="${CSS.escape(row)}"]`)
/** On a value, right opens it and then goes to its first row, left closes it or goes to the row it is under. */
function onKey(e: KeyboardEvent) {
  if ((e.key !== 'ArrowRight' && e.key !== 'ArrowLeft') || e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return
  const row = (e.target as HTMLElement).closest<HTMLElement>('.dv')?.dataset.row
  const at = lines.value.find((l) => l.key === (e.target as HTMLElement).closest('tr')?.dataset.key)
  if (!row || at?.what !== 'row') return
  const right = e.key === 'ArrowRight'
  const key = openingKey(at.node, row)
  if (openings.value.has(key) !== right) { e.preventDefault(); turnOver(at.node, row); return }
  const above = at.node.from ? openings.value.get(at.node.from) : undefined
  const to = right ? buttonOf(openings.value.get(key)!.nodes[0]?.key ?? '', row) : above && buttonOf(above.node.key, above.row)
  if (!to) return
  e.preventDefault()
  to.focus()
}
/** Everything closed at once, by a button that goes with the last of them: the focus comes here. */
function closeAll() {
  props.tree.closeAll()
  box.value?.focus({ preventScroll: true })
}
defineExpose({ closeAll })

// what came is said in a word: the rows are there to be read, not read out one by one
const came = ref('')
watch(() => props.tree.lastOpening.value, (o) => {
  came.value = o?.state === 'here' ? t('semanticAsk.rowsUnder', { n: o.nodes.length, value: spoken(stepOf(o.node, o.row)) }, o.nodes.length) : ''
})

// ── the motion ──
const EASE = 'cubic-bezier(0.16, 1, 0.3, 1)' // --ease-out (assets/main.css)
const FADE_MS = 150
const box = ref<HTMLElement | null>(null)
const table = ref<HTMLTableElement | null>(null)
const body = ref<HTMLTableSectionElement | null>(null)
const filler = ref<HTMLElement | null>(null)
const ghosts = ref<HTMLElement | null>(null)
let going: Animation[] = []
function halt() {
  for (const a of going) a.cancel()
  going = []
  ghosts.value?.replaceChildren()
}
onBeforeUnmount(() => { halt(); clearTimeout(scrolled) })
const view = () => ({ top: table.value!.tHead!.offsetHeight, bottom: box.value!.clientHeight })
const boxTop = () => box.value!.getBoundingClientRect().top + box.value!.clientTop
const topOf = (el: Element, from = boxTop()) => el.getBoundingClientRect().top - from

interface Shot { at: Map<string, RowSpot>, flying: Map<string, { y: number, off: number, cut: number, clear: number }>, gone: Map<string, HTMLTableRowElement>, widths: number[], held: string | null, focus: string | null }
let shot: Shot | null = null
const undersOf = (all: AnswerLine[]) => new Map(all.map((l) => [l.key, l.under]))
// what is drawn: which row each is under, and of which answer they are
let drawn = undersOf(lines.value)
let drawnTurn = props.tree.turn.value
/** Where every row is seen just before the change, and a copy of the ones in sight that will not be there after it. */
function shoot(now: AnswerLine[]): Shot | null {
  if (!box.value || !body.value) return null
  const stay = new Set(now.map((l) => l.key))
  const v = view()
  const out: Shot = { at: new Map(), flying: new Map(), gone: new Map(), widths: [], held: null, focus: null }
  const moves = byHand() && !document.hidden
  const from = boxTop()
  // rows still on their way: what comes next starts from where, and as, they are seen
  for (const a of going) {
    const el = (a.effect as KeyframeEffect | null)?.target as HTMLElement | null
    if (!el?.dataset.key || a.playState !== 'running') continue
    const s = getComputedStyle(el)
    out.flying.set(el.dataset.key, { y: topOf(el, from), off: new DOMMatrix(s.transform).m42, cut: parseFloat(/^inset\(([-\d.]+)px/.exec(s.clipPath)?.[1] ?? '0'), clear: Number(s.opacity) })
  }
  for (const el of body.value.rows) {
    const key = el.dataset.key
    if (!key) continue
    const spot = { key, y: topOf(el, from), high: el.offsetHeight, under: drawn.get(key) ?? null, off: out.flying.get(key)?.off, cut: out.flying.get(key)?.cut }
    out.at.set(key, spot)
    if (moves && !stay.has(key) && rowSeen(spot, v)) out.gone.set(key, el.cloneNode(true) as HTMLTableRowElement)
  }
  const whole = out.gone.size && [...body.value.rows].find((el) => el.cells.length === cols.value.length)
  if (whole) out.widths = [...whole.cells].map((c) => c.getBoundingClientRect().width)
  // the row under the pointer, else the one with the focus: it stays where it is, whatever comes or goes above it
  const focus = document.activeElement?.closest('tr')
  if (focus && body.value.contains(focus)) out.focus = focus.dataset.key ?? null
  // what is said under a value goes or moves with what is pressed in it («Show 100 more»): the row above it stays
  let held = (byHand() && body.value.querySelector('tr:hover')) || (body.value.contains(focus ?? null) ? focus : null)
  while (held?.classList.contains('note')) held = held.previousElementSibling as HTMLTableRowElement | null
  out.held = (held as HTMLElement | null)?.dataset.key ?? null
  return out
}
function hold(was: Shot) {
  const el = was.held ? rowOf(was.held) : null
  if (!el) return takeBack()
  const b = box.value!
  const fill = filler.value!
  const by = topOf(el) - was.at.get(was.held!)!.y
  if (Math.abs(by) < 1) return takeBack()
  const to = Math.max(0, b.scrollTop + by)
  // the box is as high as what is in it, up to its room: how much lacks is known when it has all of it
  fill.style.height = `${to + window.innerHeight}px`
  fill.style.height = `${roomLent(to, b.clientHeight, fill.offsetTop)}px`
  b.scrollTop = to
}
/** The room lent at the bottom goes as one scrolls away from it. */
function takeBack() {
  const b = box.value
  const high = filler.value?.offsetHeight
  if (b && high) filler.value!.style.height = `${Math.max(0, high - Math.max(0, b.scrollHeight - b.clientHeight - b.scrollTop))}px`
}
let scrolled: ReturnType<typeof setTimeout> | undefined
const onScroll = () => { clearTimeout(scrolled); scrolled = setTimeout(takeBack, 120) }
/** The row that had the focus is gone: it goes to the one it was under, or to the table. */
function refocus(was: Shot, above: Map<string, string | null>) {
  if (!was.focus || (document.activeElement && document.activeElement !== document.body)) return
  let up: string | null | undefined = was.focus
  while (up && !rowOf(up)?.querySelector('.dv')) up = above.get(up)
  ;((up && rowOf(up)?.querySelector<HTMLElement>('.dv')) || box.value!).focus({ preventScroll: true })
}

function play(was: Shot | null) {
  const above = drawn
  const others = drawnTurn !== props.tree.turn.value
  drawn = undersOf(lines.value)
  drawnTurn = props.tree.turn.value
  halt()
  if (!was || !box.value || !body.value) return
  refocus(was, above)
  // rows of another answer: they are others, and none of them moved
  if (others) { filler.value!.style.height = '0'; return }
  hold(was)
  if (!byHand() && !reducedMotion()) return
  const still = reducedMotion()
  const v = view()
  const rows = [...body.value.rows].filter((el) => el.dataset.key)
  // all is read before anything is moved: to read between two moves would have the page work out its layout for each row
  const from = boxTop()
  const moves = rowMoves([...was.at.values()], rows.map((el) => ({ key: el.dataset.key!, y: topOf(el, from), high: el.offsetHeight, under: drawn.get(el.dataset.key!) ?? null })), v, new Map([...was.flying].filter(([k]) => !was.at.has(k)).map(([k, f]) => [k, f.y])))
  // a group closes when rows go and none comes
  const ms = was.gone.size && !rows.some((el) => !was.at.has(el.dataset.key!)) ? CLOSE_MS : OPEN_MS
  const run = (el: HTMLElement, m: RowMove) => {
    if (still) { if (m.fade === 1) going.push(el.animate([{ opacity: 0 }, {}], { duration: FADE_MS, easing: 'ease-out' })); return }
    const at = (y: number, cut: number | undefined, clear: number) => ({ transform: `translateY(${y}px)`, ...(cut === undefined ? {} : { clipPath: `inset(${cut}px 0 -1px 0)` }), ...(clear === 1 ? {} : { opacity: clear }) })
    going.push(el.animate([at(m.y0, m.cut?.[0], was.flying.get(el.dataset.key!)?.clear ?? (m.fade === 1 ? 0 : 1)), at(m.y1, m.cut?.[1], m.fade === -1 ? 0 : 1)], { duration: ms, easing: EASE, fill: m.fade === -1 ? 'forwards' : 'none' }))
  }
  for (const el of rows) {
    const m = moves.get(el.dataset.key!)
    if (m) run(el, m)
  }
  if (still || !was.gone.size) return
  // the rows that went are seen going, as a picture: the table is without them already
  const paper = table.value!.cloneNode(false) as HTMLTableElement
  paper.style.cssText = `position:absolute;top:0;left:${-box.value.scrollLeft}px;width:${was.widths.reduce((a, b) => a + b, 0)}px;min-width:0`
  const sheet = document.createElement('tbody')
  paper.append(sheet)
  ghosts.value!.style.cssText = `top:${box.value.scrollTop}px;left:${box.value.scrollLeft}px;width:${box.value.clientWidth}px;height:${box.value.clientHeight}px`
  ghosts.value!.append(paper)
  for (const [key, el] of was.gone) {
    const { y, high } = was.at.get(key)!
    const m = moves.get(key)
    if (!m) continue
    el.style.cssText = `position:absolute;top:${y}px;left:0;display:flex;width:100%`
    ;[...el.cells].forEach((c, i) => { c.style.cssText += `;box-sizing:border-box;flex:none;width:${c.colSpan > 1 ? was.widths.slice(i).reduce((a, b) => a + b, 0) : was.widths[i]}px;height:${high}px` })
    sheet.append(el)
    run(el, m)
  }
  const last = going.at(-1)
  last?.finished.then(() => { if (going.includes(last)) ghosts.value?.replaceChildren() }, () => {})
}
watch(lines, (now) => { shot = shoot(now) })
watch(lines, () => { const was = shot; shot = null; play(was) }, { flush: 'post' })
</script>

<template>
  <div ref="box" class="at" :class="{ busy }" tabindex="0" role="region" :aria-label="$t('semanticDesigner.answerTable')" :aria-busy="busy || tree.waits.value" aria-live="off" @scroll.passive="onScroll">
    <span class="sr-only" role="status">{{ came }}</span>
    <div ref="ghosts" class="ghosts" aria-hidden="true" inert />
    <table ref="table">
      <thead>
        <tr v-for="(row, li) in header" :key="li" :class="`h${li}`">
          <th v-for="(h, i) in row" :key="i" :scope="h.colspan > 1 ? 'colgroup' : 'col'" :colspan="h.colspan" :rowspan="h.rowspan" :class="{ num: !!h.column && numCols.has(h.column) && !isTree(h.column), grp: h.colspan > 1 }">
            <template v-if="h.column && isTree(h.column)">
              <span class="room"><span v-for="(l, n) in headLevels(h.column)" :key="l" class="lv" :class="{ off: n >= open[h.column]! }" :aria-hidden="n >= open[h.column]! || undefined"><ChevronRight v-if="n" :size="11" aria-hidden="true" />{{ levelSaid(l, n > 0) }}</span></span>
            </template>
            <template v-else>{{ h.text }}</template>
          </th>
        </tr>
      </thead>
      <tbody ref="body" @keydown="onKey">
        <tr
          v-for="line in lines" :key="line.key" v-memo="[line.node, line.sig, shape, cols, blocked, locale]" :data-key="line.key"
          :class="line.what === 'note' ? ['note', line.note] : { kid: !!line.under, old: line.old, opened: Object.values(line.open).some(Boolean) }"
        >
          <template v-if="line.what === 'row'">
            <td v-for="c in cols" :key="c.id" :class="isRow(c) ? { tree: isTree(c.id), rep: !!line.node.via && line.node.via !== c.id, nul: stepOf(line.node, c.id).value === null, num: isNum(c) && !isTree(c.id) } : { num: isNum(c), nul: measureCellAt(line.node, c.id) === null }"
                :style="isRow(c) && line.node.at[c.id]!.length > 1 ? { '--d': line.node.at[c.id]!.length - 1 } : undefined">
              <span v-if="isRow(c)" class="nm">
                <button
                  v-if="levelUnder(shape, line.node, c.id)" type="button" class="dv" :class="{ on: isOpen(line, c.id), wait: waits(line, c.id) }" :data-row="c.id" :aria-expanded="isOpen(line, c.id)"
                  :aria-label="sayOf(line, c.id)" :title="blocked && !isOpen(line, c.id) ? blocked : undefined" :aria-disabled="(!!blocked && !isOpen(line, c.id)) || undefined" @click="press($event, line.node, c.id)"
                ><span class="tw" aria-hidden="true"><ChevronRight :size="14" /></span><span class="tx" :data-text="text(stepOf(line.node, c.id).value, stepOf(line.node, c.id).kind)">{{ text(stepOf(line.node, c.id).value, stepOf(line.node, c.id).kind) }}</span></button>
                <span v-else :class="{ leaf: isTree(c.id) }"><span v-if="line.node.via === c.id" class="sr-only">{{ levelSaid(stepOf(line.node, c.id).level) }}: </span>{{ text(stepOf(line.node, c.id).value, stepOf(line.node, c.id).kind) }}</span>
              </span>
              <template v-else>{{ numText(line.node, c) }}</template>
            </td>
          </template>
          <template v-else>
            <td v-for="c in cols.slice(0, shape.rows.indexOf(line.row))" :key="c.id" />
            <td class="tree" :colspan="cols.length - shape.rows.indexOf(line.row)" :style="{ '--d': line.node.at[line.row]!.length }">
              <span class="nm"><span class="leaf say" :role="line.note === 'failed' ? 'alert' : undefined">
                <template v-if="line.note === 'more'">
                  <button type="button" class="act" @click="showMore(line.opening)">{{ $t('semanticDesigner.showMoreRows', { n: Math.min(CHUNK_UNDER, line.total - line.shown) }) }}</button>
                  <span>{{ $t('semanticDesigner.rowsShown', { shown: line.shown, total: `${line.total}${line.text}` }) }}</span>
                </template>
                <template v-else>
                  <CircleAlert v-if="line.note !== 'empty' && line.note !== 'stopped'" :size="12" aria-hidden="true" />
                  <span v-if="line.note === 'refused'">{{ blocked }}</span>
                  <span v-else-if="line.note === 'failed'">{{ line.shown ? '' : $t('semanticAsk.rowFailed', { value: spoken(stepOf(line.node, line.row)) }) }} {{ line.text }}</span>
                  <span v-else-if="line.note === 'stopped'">{{ $t('semanticAsk.rowStopped') }}</span>
                  <span v-else-if="line.note === 'empty'">{{ $t('semanticAsk.rowEmpty', { value: spoken(stepOf(line.node, line.row)) }) }}</span>
                  <span v-else-if="line.note === 'cut'">{{ $t('semanticAsk.rowCut', { n: line.shown }) }}</span>
                  <span v-else>{{ line.text }}</span>
                  <button v-if="line.note === 'failed' || line.note === 'stopped'" type="button" class="act" :disabled="!!blocked" :title="blocked || undefined" @click="tree.retry(line.opening)">{{ $t('semanticAsk.retry') }}</button>
                </template>
              </span></span>
            </td>
          </template>
        </tr>
        <tr v-if="!lines.length"><td :colspan="cols.length || 1" class="none">{{ $t('semanticDesigner.noGroups') }}</td></tr>
      </tbody>
    </table>
    <p v-if="tree.roots.value.length > rootsShown" class="more">
      <button type="button" @click="showMore('')">{{ $t('semanticDesigner.showMoreRows', { n: Math.min(CHUNK, tree.roots.value.length - rootsShown) }) }}</button>
      <span class="muted">{{ $t('semanticDesigner.rowsShown', { shown: rootsShown, total: tree.roots.value.length }) }}</span>
    </p>
    <div ref="filler" aria-hidden="true" />
  </div>
</template>

<style scoped>
/* `overflow-anchor`: which row stays where it is, is said by the table */
.at { position: relative; isolation: isolate; container-type: inline-size; display: block; padding: 0; overflow: auto; overflow-anchor: none; border: 1px solid var(--border-soft); border-radius: var(--radius-control); min-height: 120px; max-height: 100%; background: var(--bg); }
/* as the data grid: an answer that comes at once dims nothing, and the header stays (what is read has not changed yet) */
tbody { transition: opacity var(--dur-2); }
.at.busy tbody { opacity: 0.65; transition-delay: 0.2s; }
.at:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
.ghosts { position: absolute; z-index: 1; overflow: hidden; pointer-events: none; }
.ghosts:empty { display: none; }
table { border-collapse: separate; border-spacing: 0; font-size: 12.5px; min-width: 100%; }
th, td { padding: 4px 10px; text-align: left; white-space: nowrap; border-bottom: 1px solid var(--border-soft); }
/* the sign of an empty value is of another font, taller: the rows are all as high all the same */
td { line-height: 16px; vertical-align: baseline; }
th { position: sticky; top: 0; z-index: 2; background: var(--panel-2); font-weight: 600; height: 28px; box-sizing: border-box; }
tr.h1 th { top: 28px; font-weight: 500; color: var(--muted); }
th.grp { text-align: center; border-left: 1px solid var(--border-soft); border-right: 1px solid var(--border-soft); }
/* What is opened never moves the columns: that of a hierarchy has some room from the start, the rows under a value and what is
   said there count for nothing in its width, and a long name goes on the next line (not cut: two may differ at their end). */
.room { display: block; min-width: clamp(170px, 26cqw, 320px); }
.kid .nm, .note .nm { display: block; width: 0; min-width: 100%; white-space: normal; overflow-wrap: anywhere; }
/* the levels of a hierarchy, one after the other: the ones still closed hold their place */
.lv { transition: opacity var(--dur-2) ease-out; }
.lv.off { opacity: 0; }
.lv + .lv { font-weight: 500; color: var(--muted); }
.lv svg { vertical-align: -1px; margin: 0 3px; }
.num { text-align: right; font-variant-numeric: tabular-nums; }
.nul { color: var(--muted); }
td { transition: background-color var(--dur-tint), opacity var(--dur-2); }

/* the rows under a value: a step in, held to it by a thread, on a ground of their own; what they repeat of it is quiet */
td.tree { --in: 18px; position: relative; padding-left: calc(10px + var(--d, 0) * var(--in)); }
td.tree::before {
  content: ''; position: absolute; top: 0; bottom: -1px; left: 15px; width: calc(var(--d, 0) * var(--in)); pointer-events: none;
  background: repeating-linear-gradient(to right, var(--control-border) 0 1px, transparent 1px var(--in)); opacity: 0.7;
}
tr.kid td, tr.note td { background-color: color-mix(in srgb, var(--panel-2) 38%, transparent); }
tr.opened td { background-color: color-mix(in srgb, var(--panel-2) 80%, transparent); }
.rep, .rep .dv { color: var(--muted); }
/* rows of the question before, under a row of this one: they are not to be read as its own */
tr.old td { opacity: 0.4; }
tbody tr:not(.note):hover td { background-color: var(--row-hover); }

/* the whole height of the row can be pressed, and the side of the arrow */
.dv { position: relative; display: inline-flex; align-items: flex-start; vertical-align: top; gap: 4px; border: 0; background: transparent; box-shadow: none; padding: 1px 6px 1px 0; margin: -1px 0 -1px -2px; font: inherit; color: inherit; border-radius: var(--radius-small); cursor: pointer; text-align: inherit; }
.dv::before { content: ''; position: absolute; inset: -4px -2px -5px -7px; }
.dv:hover { box-shadow: none; background: transparent; }
.dv:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }
.dv[aria-disabled='true'] { cursor: default; }
/* the bold text of an open value has its room from the start */
.tx { display: inline-grid; }
.tx::after { content: attr(data-text); height: 0; overflow: hidden; visibility: hidden; font-weight: 600; }
.on .tx { font-weight: 600; }
.tw { position: relative; flex: none; display: inline-grid; margin-top: 1px; width: 14px; height: 14px; color: var(--muted); }
.tw svg { display: block; transition: transform var(--dur-3) var(--ease-out), color var(--dur-hover); }
.on .tw svg { transform: rotate(90deg); }
.dv:not([aria-disabled='true']):hover .tw, .on .tw { color: var(--accent-hi); }
.dv[aria-disabled='true'] .tw { opacity: 0.45; }
/* what comes at once shows no wait; the ring takes the arrow's place, and nothing moves */
.wait .tw svg { animation: sm-off 0.12s 0.15s forwards; }
.wait .tw::after { content: ''; position: absolute; inset: 1px; border-radius: 50%; border: 1.5px solid var(--control-border); border-top-color: var(--accent); opacity: 0; animation: sm-on 0.12s 0.15s forwards, sm-turn 0.8s linear infinite; }
@keyframes sm-off { to { opacity: 0; } }
@keyframes sm-on { to { opacity: 1; } }
@keyframes sm-turn { to { transform: rotate(1turn); } }
.leaf { display: inline-block; padding-left: 16px; }
.say { display: inline-flex; align-items: center; gap: 8px; max-width: calc(94cqw - 40px); color: var(--muted); font-size: 12px; }
.say svg { flex: none; }
.refused .say, .warning .say, .cut .say { color: var(--warning); }
.failed .say { color: var(--danger-text); overflow-wrap: anywhere; }
.act { padding: 1px 8px; font-size: 12px; flex: none; }
.none { color: var(--muted); padding: 16px 10px; }
.more { display: flex; align-items: center; gap: 10px; margin: 0; padding: 8px 10px; font-size: 12px; position: sticky; left: 0; }
@media (prefers-reduced-motion: reduce) {
  tbody, td, .lv, .tw svg { transition: none; }
  .wait .tw::after { animation: sm-on 0.12s 0.15s forwards; }
}
</style>
