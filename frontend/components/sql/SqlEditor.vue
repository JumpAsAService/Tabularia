<script setup lang="ts">
// The SQL editor of a SQL script: Monaco with SQL highlighting, the completion of the
// tables the SQL can read (the datasources of the catalog, or a connection's tables: their
// names as the SQL writes them) and of their columns, and Ctrl/Cmd+Enter to run — the
// selection when there is one, else everything.
// Monaco is loaded the first time an editor opens, never with the page.
//
// A version of the script can be looked at in it (`version`): the editor then holds the version,
// read-only and still to be run or copied, with what it changes marked line by line
// (composables/textDiffLight.ts). One's own SQL waits beside it as it was, scroll and undo too.
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type * as Monaco from 'monaco-editor'
import { loadMonaco, type MonacoApi } from '~/composables/useMonaco'
import { useTheme } from '~/composables/useTheme'
import type { SqlTable } from '~/composables/useSqlScripts'
import { errorLine } from '~/composables/runFeedback'
import { ghostRun, ghostSelectedText, handOverGhost, takeGhost, type GhostState } from '~/composables/codeGhost'
import CodeGhost from '~/components/ui/CodeGhost.vue'
import DiffStrip from '~/components/scripting/DiffStrip.vue'
import { lineDiff } from '~/composables/lineDiff'
import { codeLight, diffBlocks, sharedLines, writeText, type CodeLight, type DiffCount } from '~/composables/textDiffLight'

const props = defineProps<{
  modelValue: string; tables: SqlTable[]; readOnly?: boolean
  version?: { version: number; sql: string } | null
}>()
const emit = defineEmits<{ (e: 'update:modelValue', v: string): void; (e: 'run', sql: string): void }>()

const { t } = useI18n()
const { theme } = useTheme()
const host = ref<HTMLElement | null>(null)
const loading = ref(true)
const loadError = ref('')
const ghost = ref<{ state: () => GhostState | undefined; restore: (was?: GhostState) => void } | null>(null)
let monaco: MonacoApi | null = null
let editor: Monaco.editor.IStandaloneCodeEditor | null = null
const disposables: Monaco.IDisposable[] = []
const root = ref<HTMLElement | null>(null)
const shownText = computed(() => props.version?.sql ?? props.modelValue)

/** What «Run» runs: the selected text, or the whole SQL. */
function runText(): string {
  // no editor yet: what is selected in the code that stands for it
  if (!editor) return ghostSelectedText(shownText.value, ghost.value?.state()?.selection) || shownText.value
  const sel = editor.getSelection()
  const model = editor.getModel()
  if (sel && model && !sel.isEmpty()) return model.getValueInRange(sel)
  return editor.getValue()
}

/** Writes `text` where the cursor is (the catalog's clicks). */
function insert(text: string) {
  if (!editor || props.readOnly || props.version) return
  const sel = editor.getSelection()
  if (!sel) return
  editor.executeEdits('catalog', [{ range: sel, text, forceMoveMarkers: true }])
  editor.focus()
}

// ── the run, seen in the SQL ──
// the lines sent light up; the line an error names stays marked until the SQL changes
let lit: Monaco.editor.IEditorDecorationsCollection | null = null
let failed: Monaco.editor.IEditorDecorationsCollection | null = null
let sent: { text: string; line: number; model: Monaco.editor.ITextModel; version: number } | null = null
let litTimer: ReturnType<typeof setTimeout> | undefined

function marks(from: number, to: number, kind: string): Monaco.editor.IModelDeltaDecoration[] {
  return [{ range: new monaco!.Range(from, 1, to, 1), options: { isWholeLine: true, className: kind, linesDecorationsClassName: `${kind}-bar` } }]
}

/** Lights the lines «Run» sends (the selection, or everything). */
function flash() {
  const model = editor?.getModel()
  const sel = editor?.getSelection()
  if (!editor || !model || !sel) return
  const some = !sel.isEmpty()
  const from = some ? sel.startLineNumber : 1
  const to = !some ? model.getLineCount()
    : sel.endColumn === 1 && sel.endLineNumber > from ? sel.endLineNumber - 1 : sel.endLineNumber
  sent = { text: runText(), line: from, model, version: model.getVersionId() }
  failed?.clear()
  lit?.clear()
  lit = editor.createDecorationsCollection(marks(from, to, 'sql-ran'))
  clearTimeout(litTimer)
  litTimer = setTimeout(() => lit?.clear(), 450)
}

/** Marks the line the error of the last run names, if the SQL is still the one sent: not one's own
 *  text for the error of a version, nor the other way round. */
function markError(message: string) {
  const model = editor?.getModel()
  if (!editor || !model || !sent || model !== sent.model || model.getVersionId() !== sent.version) return
  const line = errorLine(message, sent.text, sent.line)
  if (line == null) return
  lit?.clear()
  failed = editor.createDecorationsCollection(marks(line, line, 'sql-wrong'))
  editor.revealLineInCenterIfOutsideViewport(line)
}

// Ctrl/Cmd+Enter runs already, before the editor is there
function onGhostKey(e: KeyboardEvent) {
  const sql = ghostRun(e, shownText.value, ghost.value?.state()?.selection)
  if (sql !== null) emit('run', sql)
}

defineExpose({ runText, insert, flash, markError, focus: () => editor?.focus() })

// the qualified name being typed at the cursor: parts bare or quoted, joined by dots, the
// last one possibly open
const QUALIFIED = /(?:(?:[\w$#]+|"[^"]*"|`[^`]*`|\[[^\]]*\])\.)*(?:[\w$#]*|"[^"]*|`[^`]*|\[[^\]]*)$/

/** Whether the end of `before` is inside a `--` comment or a '…' text of its line. */
function inCommentOrText(before: string): boolean {
  let quote = ''
  for (let i = 0; i < before.length; i++) {
    const c = before[i]
    if (quote) {
      if (c === quote) quote = ''
    } else if (c === "'" || c === '"' || c === '`') {
      quote = c
    } else if (c === '-' && before[i + 1] === '-') {
      return true
    }
  }
  return quote === "'"
}

function registerCompletions(m: MonacoApi) {
  disposables.push(m.languages.registerCompletionItemProvider('sql', {
    triggerCharacters: ['"', '`', '[', '.', ' '],
    provideCompletionItems(model, position) {
      const word = model.getWordUntilPosition(position)
      const line = model.getLineContent(position.lineNumber)
      // in a comment or a text nothing is proposed: Enter would put a name in place of a word
      if (inCommentOrText(line.slice(0, position.column - 1))) return { suggestions: [] }
      // an opening quote typed already is replaced too: the name brings its own quotes
      const startCol = '"`['.includes(line[word.startColumn - 2] ?? 'x') ? word.startColumn - 1 : word.startColumn
      const range = new m.Range(position.lineNumber, startCol, position.lineNumber, word.endColumn)
      // a table's name replaces the whole qualified name typed so far (`catalogo.list`,
      // `"Vendite"."Cl`), not only its last word
      const typed = QUALIFIED.exec(line.slice(0, position.column - 1))?.[0] ?? ''
      const tableRange = new m.Range(position.lineNumber, Math.min(startCol, position.column - typed.length),
                                     position.lineNumber, word.endColumn)
      const all = props.tables
      const tables = all.map((d) => ({
        label: d.insert, kind: m.languages.CompletionItemKind.Struct,
        detail: d.detail, insertText: d.insert, range: tableRange, sortText: `0${d.name.toLowerCase()}`,
      }))
      // the columns of the tables the SQL already names, then of all the others
      const text = model.getValue().toLowerCase()
      const seen = new Map<string, { insert: string; names: string[]; near: boolean }>()
      for (const d of all) {
        const near = text.includes(d.name.toLowerCase())
        for (const c of d.columns) {
          const item = seen.get(c.name) ?? { insert: c.insert, names: [], near: false }
          item.names.push(d.name)
          item.near ||= near
          seen.set(c.name, item)
        }
      }
      const columns = [...seen.entries()].map(([name, v]) => ({
        label: v.insert, kind: m.languages.CompletionItemKind.Field, detail: v.names.slice(0, 3).join(', '),
        insertText: v.insert, range, sortText: `${v.near ? 1 : 2}${name.toLowerCase()}`,
      }))
      return { suggestions: [...tables, ...columns].slice(0, 3000) }
    },
  }))
}

onMounted(async () => {
  // from the code shown while this component travelled
  ghost.value?.restore(takeGhost())
  try {
    const m = await loadMonaco()
    monaco = m
    if (!host.value) return
    // read before the editor is made: it takes the page's selection for itself
    const picked = ghost.value?.state()?.selection
    // a model made here: one the editor makes for itself goes when another takes its place
    own = m.editor.createModel(props.modelValue, 'sql')
    editor = m.editor.create(host.value, {
      model: own,
      automaticLayout: true,
      fontSize: 13,
      minimap: { enabled: false },
      scrollBeyondLastLine: false,
      readOnly: !!props.readOnly || !!props.version,
      theme: theme.value === 'light' ? 'vs' : 'vs-dark',
      tabSize: 2,
      insertSpaces: true,
      wordWrap: 'on',
      quickSuggestions: { other: true, comments: false, strings: true },
      ariaLabel: t('sqlScript.editorLabel'),
    })
    disposables.push(editor.onDidChangeModelContent(() => {
      failed?.clear()
      light?.unlight()
      if (editor!.getModel() !== own) return // a version looked at
      const v = editor!.getValue()
      if (v !== props.modelValue) emit('update:modelValue', v)
    }))
    editor.addCommand(m.KeyMod.CtrlCmd | m.KeyCode.Enter, () => emit('run', runText()))
    registerCompletions(m)
    light = codeLight(m, editor, () => root.value)
    if (props.version) look(props.version)
    // the editor draws itself on the next frame: the ghost stays until then
    await new Promise<void>((done) => requestAnimationFrame(() => requestAnimationFrame(() => done())))
    const was = ghost.value?.state()
    loading.value = false
    await nextTick()
    if (editor && was) handOverGhost(editor, { ...was, selection: was.selection ?? picked ?? null })
  } catch {
    loading.value = false
    loadError.value = t('sqlScript.editorFailed')
  }
})

// ── a version looked at, and what a restore has written ──
let own: Monaco.editor.ITextModel | null = null
let light: CodeLight | null = null
// the version in the editor: its model, its text, and one's own lines it shares (own → its line)
let seen: { model: Monaco.editor.ITextModel; shared: Map<number, number> } | null = null
let ownView: Monaco.editor.ICodeEditorViewState | null = null
const count = ref<DiffCount | null>(null)
const at = ref(-1)
const atLine = ref<number>()

type Was = ReturnType<CodeLight['places']>
/** Where a line of one's own text was seen: in it, in the version, or between the version's lines. */
const ownPlace = (was: Was, shared: Map<number, number> | undefined, line: number) =>
  shared ? (shared.has(line) ? was.lines.get(shared.get(line)!) : was.between.get(line)) : was.lines.get(line)
const turned = (map: Map<number, number>) => new Map([...map].map(([a, b]) => [b, a]))

function look(version: { sql: string }, was?: Was) {
  if (!editor || !own || !monaco || !light) return
  const before = seen
  if (!before) ownView = editor.saveViewState()
  const model = monaco.editor.createModel(version.sql, 'sql')
  const diff = lineDiff(own.getValue(), version.sql)
  const shared = sharedLines(diff)
  // from a version to another: a line both have stays, and stays marked
  const kept = before ? turned(sharedLines(lineDiff(before.model.getValue(), version.sql))) : null
  light.clear()
  editor.setModel(model)
  editor.updateOptions({ readOnly: true })
  before?.model.dispose()
  seen = { model, shared }
  light.mark(diff, own, true)
  count.value = { added: diff.added, removed: diff.removed, blocks: diff.whole ? 0 : diffBlocks(diff).length, whole: !!diff.whole }
  at.value = -1
  if (!was) return
  const mine = turned(shared)
  const from = (line: number) => (mine.has(line) ? ownPlace(was, before?.shared, mine.get(line)!)
    : kept?.has(line) ? was.lines.get(kept.get(line)!) : undefined)
  light.hold(from, was)
  light.glide(from, (line) => ownPlace(was, before?.shared, line), (line) => was.between.has(line))
  // nothing of what it changes is in view: it would look the same as before
  if (!light.sees()) go(1)
}

/** Back to one's own SQL, as it was left. */
function leave(was?: Was) {
  if (!editor || !own || !light || !seen) return
  const { model, shared } = seen
  seen = null
  light.clear()
  editor.setModel(own)
  editor.updateOptions({ readOnly: !!props.readOnly })
  if (ownView) editor.restoreViewState(ownView)
  ownView = null
  model.dispose()
  count.value = null
  if (was) light.glide((line) => ownPlace(was, shared, line), () => undefined, undefined, (line) => was.between.has(line))
}

function go(way: 1 | -1) {
  if (!light || !count.value?.blocks) return
  const n = count.value.blocks
  at.value = at.value < 0 ? light.nearest(way) : (at.value + way + n) % n
  light.go(at.value)
  atLine.value = editor?.getPosition()?.lineNumber
}

// The text changes from outside when a version is restored: written as one more change of whoever
// writes, so Ctrl/Cmd+Z takes them back to what they had. The places are read before the strip
// comes or goes over the code.
let was: Was | undefined
watch([() => props.version, () => props.modelValue] as const, ([version, text], [versionBefore]) => {
  // not for what is typed: that is in the editor already
  was = version !== versionBefore || text !== own?.getValue() ? light?.places() : undefined
}, { flush: 'pre' })
watch([() => props.version, () => props.modelValue] as const, ([version, text], [versionBefore]) => {
  if (!editor || !own || !light) return
  const from = was
  was = undefined
  const old = own.getValue()
  const written = text !== old
  if (version !== versionBefore || written) editor.layout() // the strip has come or gone
  if (written) writeText(own, text)
  if (version) {
    if (version !== versionBefore || written) look(version, from)
    return
  }
  if (!written) {
    if (seen) leave(from)
    return
  }
  const diff = lineDiff(old, text)
  const wasVersion = seen
  if (wasVersion) leave()
  if (from) {
    // restored from the version looked at: the same lines, where they are
    const same = wasVersion ? null : turned(sharedLines(diff))
    const place = (line: number) => (same ? (same.has(line) ? from.lines.get(same.get(line)!) : undefined) : from.lines.get(line))
    light.hold(place, from)
    light.glide(place, () => undefined)
  }
  light.tell(diff)
}, { flush: 'post' })
watch(() => props.readOnly, (ro) => { if (!props.version) editor?.updateOptions({ readOnly: !!ro }) })
watch(theme, (th) => monaco?.editor.setTheme(th === 'light' ? 'vs' : 'vs-dark'))

onBeforeUnmount(() => {
  clearTimeout(litTimer)
  for (const d of disposables) d.dispose()
  light?.dispose()
  editor?.dispose()
  seen?.model.dispose()
  own?.dispose()
})
</script>

<template>
  <div ref="root" class="sqled">
    <Transition name="strip">
      <DiffStrip v-if="version" class="strip" :version="version.version" :count="count" :at="at" :line="atLine" @go="go"><slot name="version" /></DiffStrip>
    </Transition>
    <p v-if="loadError" class="err" role="alert">{{ loadError }}</p>
    <div class="box">
      <div ref="host" class="host" :class="{ hidden: loading || loadError }" />
      <CodeGhost
        v-if="loading" ref="ghost" class="over" :text="shownText" :label="$t('sqlScript.editorLabel')" wrap framed
        @keydown="onGhostKey"
      />
    </div>
  </div>
</template>

<style src="~/assets/diff-light.css"></style>
<style scoped>
.sqled { position: relative; height: 100%; min-height: 0; display: flex; flex-direction: column; }
.box { position: relative; flex: 1; min-height: 0; }
/* the strip comes down over the code, which has made room for it already; it goes over it too */
.strip { flex: none; }
.strip-leave-active { position: absolute; inset: 0 0 auto; z-index: 2; }
@media (prefers-reduced-motion: no-preference) {
  .strip-enter-active { animation: strip 0.18s var(--ease-out); }
  .strip-leave-active { animation: strip 0.15s ease-out reverse; }
}
@keyframes strip { from { transform: translateY(-100%); opacity: 0; } }
.over { position: absolute; inset: 0; }
.host { height: 100%; box-sizing: border-box; border: 1px solid var(--border-soft); border-radius: var(--radius-control); overflow: hidden; }
.host.hidden { visibility: hidden; }
.host :deep(.sql-ran) { background: color-mix(in srgb, var(--accent) 26%, transparent); animation: sql-ran 0.45s ease-out forwards; }
.host :deep(.sql-ran-bar) { width: 3px !important; margin-left: 3px; background: var(--accent); animation: sql-ran 0.45s ease-out forwards; }
.host :deep(.sql-wrong) { background: color-mix(in srgb, var(--danger) 17%, transparent); }
.host :deep(.sql-wrong-bar) { width: 3px !important; margin-left: 3px; background: var(--danger); }
@keyframes sql-ran { 35% { opacity: 1; } to { opacity: 0; } }
.err { color: var(--danger); margin: 0; }
</style>
