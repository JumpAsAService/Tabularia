<script setup lang="ts">
// The SQL editor of a SQL script: Monaco with SQL highlighting, the completion of the
// tables the SQL can read (the datasources of the catalog, or a connection's tables: their
// names as the SQL writes them) and of their columns, and Ctrl/Cmd+Enter to run — the
// selection when there is one, else everything.
// Monaco is loaded the first time an editor opens, never with the page.
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type * as Monaco from 'monaco-editor'
import { loadMonaco, type MonacoApi } from '~/composables/useMonaco'
import { useTheme } from '~/composables/useTheme'
import type { SqlTable } from '~/composables/useSqlScripts'
import { errorLine } from '~/composables/runFeedback'
import { ghostRun, ghostSelectedText, handOverGhost, takeGhost, type GhostState } from '~/composables/codeGhost'
import CodeGhost from '~/components/ui/CodeGhost.vue'

const props = defineProps<{ modelValue: string; tables: SqlTable[]; readOnly?: boolean }>()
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

/** What «Run» runs: the selected text, or the whole SQL. */
function runText(): string {
  // no editor yet: what is selected in the code that stands for it
  if (!editor) return ghostSelectedText(props.modelValue, ghost.value?.state()?.selection) || props.modelValue
  const sel = editor.getSelection()
  const model = editor.getModel()
  if (sel && model && !sel.isEmpty()) return model.getValueInRange(sel)
  return editor.getValue()
}

/** Writes `text` where the cursor is (the catalog's clicks). */
function insert(text: string) {
  if (!editor || props.readOnly) return
  const sel = editor.getSelection()
  if (!sel) return
  editor.executeEdits('catalog', [{ range: sel, text, forceMoveMarkers: true }])
  editor.focus()
}

// ── the run, seen in the SQL ──
// the lines sent light up; the line an error names stays marked until the SQL changes
let lit: Monaco.editor.IEditorDecorationsCollection | null = null
let failed: Monaco.editor.IEditorDecorationsCollection | null = null
let sent: { text: string; line: number; version: number } | null = null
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
  sent = { text: runText(), line: from, version: model.getVersionId() }
  failed?.clear()
  lit?.clear()
  lit = editor.createDecorationsCollection(marks(from, to, 'sql-ran'))
  clearTimeout(litTimer)
  litTimer = setTimeout(() => lit?.clear(), 450)
}

/** Marks the line the error of the last run names, if the SQL is still the one sent. */
function markError(message: string) {
  const model = editor?.getModel()
  if (!editor || !model || !sent || model.getVersionId() !== sent.version) return
  const line = errorLine(message, sent.text, sent.line)
  if (line == null) return
  lit?.clear()
  failed = editor.createDecorationsCollection(marks(line, line, 'sql-wrong'))
  editor.revealLineInCenterIfOutsideViewport(line)
}

// Ctrl/Cmd+Enter runs already, before the editor is there
function onGhostKey(e: KeyboardEvent) {
  const sql = ghostRun(e, props.modelValue, ghost.value?.state()?.selection)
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
    editor = m.editor.create(host.value, {
      value: props.modelValue,
      language: 'sql',
      automaticLayout: true,
      fontSize: 13,
      minimap: { enabled: false },
      scrollBeyondLastLine: false,
      readOnly: !!props.readOnly,
      theme: theme.value === 'light' ? 'vs' : 'vs-dark',
      tabSize: 2,
      insertSpaces: true,
      wordWrap: 'on',
      quickSuggestions: { other: true, comments: false, strings: true },
      ariaLabel: t('sqlScript.editorLabel'),
    })
    disposables.push(editor.onDidChangeModelContent(() => {
      const v = editor!.getValue()
      if (v !== props.modelValue) emit('update:modelValue', v)
      failed?.clear()
    }))
    editor.addCommand(m.KeyMod.CtrlCmd | m.KeyCode.Enter, () => emit('run', runText()))
    registerCompletions(m)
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

// a version looked at, a restore, a new script: the text comes from outside
watch(() => props.modelValue, (v) => {
  if (editor && v !== editor.getValue()) editor.setValue(v)
})
watch(() => props.readOnly, (ro) => editor?.updateOptions({ readOnly: !!ro }))
watch(theme, (th) => monaco?.editor.setTheme(th === 'light' ? 'vs' : 'vs-dark'))

onBeforeUnmount(() => {
  clearTimeout(litTimer)
  for (const d of disposables) d.dispose()
  editor?.dispose()
})
</script>

<template>
  <div class="sqled">
    <p v-if="loadError" class="err" role="alert">{{ loadError }}</p>
    <div class="box">
      <div ref="host" class="host" :class="{ hidden: loading || loadError }" />
      <CodeGhost
        v-if="loading" ref="ghost" class="over" :text="modelValue" :label="$t('sqlScript.editorLabel')" wrap framed
        @keydown="onGhostKey"
      />
    </div>
  </div>
</template>

<style scoped>
.sqled { position: relative; height: 100%; min-height: 0; display: flex; flex-direction: column; }
.box { position: relative; flex: 1; min-height: 0; }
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
