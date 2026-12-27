<script setup lang="ts">
// The flow editor's assistant. The user asks; the assistant changes the canvas with its
// tools and checks each step on a preview of the data; when the turn ends the new canvas
// comes back and the editor applies it as ONE Undo step. It never saves, runs or
// schedules the flow: that stays with the user.
//
// The canvas sent is compared with the canvas at the end of the turn: if the user
// changed it meanwhile, the assistant's version is not applied over their work without
// asking.
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { AlertTriangle, Check, CircleAlert, LoaderCircle, Plus, Send, ShieldCheck, Sparkles, Square, Trash2, Undo2 } from 'lucide-vue-next'
import { aiModelLabel, aiModelOptions, aiProviderOf, aiProviders, useAi, type AiDone, type AiStatus, type AiTable, type AiUsage, type FlowSettingChange } from '~/composables/useAi'
import { useAiDisclosure } from '~/composables/useAiDisclosure'
import { useLocale } from '~/composables/useLocale'
import AiDisclosure from '~/components/ui/AiDisclosure.vue'
import DataGrid from '~/components/ui/DataGrid.vue'
import MarkdownLite from '~/components/ui/MarkdownLite.vue'
import Select from '~/components/ui/Select.vue'
import AiSpeaker from '~/components/ui/AiSpeaker.vue'
import JumpToBottom from '~/components/agent/JumpToBottom.vue'
import { isEndKey, onWayBack, useStickToBottom } from '~/composables/useStickToBottom'
import { canvasKinds, nodeOfCall } from '~/composables/assistantDraft'
import type { AssistantTurn } from '~/composables/useAssistantSketch'

const props = defineProps<{
  /** The tab is open: the disclosure and the conversation wait for it. */
  active: boolean
  status: AiStatus
  flowId: number | null
  engine: string | null
  selectedId: string | null
  /** The canvas as the editor saves it, now. */
  snapshot: () => string
  /** The editor's id counters. */
  counters: () => Record<string, number>
  /** What this node of the canvas is (`canvasNodeKind`), or `drawn` by the turn that goes on; null: there is none. */
  nodeKind: (id: string) => string | null
}>()
const emit = defineEmits<{
  (e: 'apply', change: { definition: string; touched: string[] }): void
  /** The turn that has started, to be followed on the canvas while it changes; null when there is none to follow. */
  (e: 'working', turn: AssistantTurn | null): void
  /** The node of the line under the pointer or the focus. */
  (e: 'point', node: string | null): void
  (e: 'reveal', node: string): void
}>()

const { t } = useI18n()
const { confirmAction } = useConfirm()
const { locale } = useLocale()
const ai = useAi()
const { accepted, read, accept } = useAiDisclosure()

interface Step {
  id: string
  name: string
  args: Record<string, any>
  state: 'run' | 'ok' | 'warn' | 'error'
  node?: string
  error?: string
  table?: AiTable
  open?: boolean
}
interface Turn {
  question: string
  /** The canvas it was asked about. */
  sent?: string
  model?: string
  text: string
  steps: Step[]
  streaming: boolean
  error?: string
  usage?: AiUsage
  change?: { definition: string; touched: string[] }
  outcome?: 'applied' | 'pending' | 'discarded' | 'none'
  /** The settings of test and model steps this turn changed, as the gateway read them from the canvas. */
  settings?: FlowSettingChange[]
}

const MODEL_KEY = 'tabularia.flowAssistant.model'
const model = ref('')
const turns = ref<Turn[]>([])
const chatId = ref<number | null>(null)
const draft = ref('')
const busy = ref(false)
const scroller = ref<HTMLElement | null>(null)
const input = ref<HTMLTextAreaElement | null>(null)
let controller: AbortController | null = null

const modelOptions = computed(() => aiModelOptions(props.status))
const sentTo = computed(() => aiProviderOf(props.status, model.value))
const ready = computed(() => accepted.value === true && !!model.value)
// the third asks why a step fails: in metadata-only mode the model sees no error
const metadataOnly = computed(() => !!props.status.metadata_only)
const examples = computed(() => [t('flowAssistant.example1'), t('flowAssistant.example2'),
  ...(metadataOnly.value ? [] : [t('flowAssistant.example3')])])

function pickModel() {
  let saved = ''
  try {
    saved = localStorage.getItem(MODEL_KEY) ?? ''
  } catch {
    /* no storage: the default model */
  }
  model.value = props.status.models.includes(saved) ? saved : (props.status.default_model ?? props.status.models[0] ?? '')
}
watch(model, (m) => {
  try {
    if (m) localStorage.setItem(MODEL_KEY, m)
  } catch {
    /* remembering the choice is a convenience */
  }
})

// the view follows the answer only for who is at its end (composables/useStickToBottom.ts)
const { away, news, follow, stick } = useStickToBottom(scroller)
function jumpToEnd() {
  stick()
  input.value?.focus({ preventScroll: true })
}
function onEndKey(e: KeyboardEvent) {
  if (!away.value || !isEndKey(e)) return
  e.preventDefault()
  if (onWayBack(e)) jumpToEnd()
  else stick()
}

// tool arguments come back from the saved history as text or as an object
function args(raw: unknown): Record<string, any> {
  if (raw && typeof raw === 'object') return raw as Record<string, any>
  try {
    return JSON.parse(String(raw ?? '{}')) ?? {}
  } catch {
    return {}
  }
}

async function loadLatest() {
  turns.value = []
  emit('working', null)
  chatId.value = null
  if (props.flowId == null) return
  try {
    const d = await ai.latestFlowChat(props.flowId)
    if (!d) return
    chatId.value = d.id
    turns.value = d.messages.map((m) => ({
      question: m.question,
      model: m.model_id,
      text: m.answer,
      streaming: false,
      usage: m.usage,
      steps: m.steps.map((s, i) => ({
        id: s.id ?? `h${i}`, name: s.name, args: args(s.args), state: s.ok === false ? 'error' as const : 'ok' as const,
        error: s.error, table: s.table, node: s.node,
      })),
      error: m.unfinished ? t('aiCompliance.unfinished') : undefined,
    }))
    stick()
  } catch {
    /* no earlier conversation to show: start fresh */
  }
}

// Nothing happens until the user opens the tab: an editor never asks someone who
// does not use the assistant to read the disclosure, nor loads a conversation for them.
let started = false
function start() {
  if (started || !props.active) return
  started = true
  read(metadataOnly.value, aiProviders(props.status))
  pickModel()
  loadLatest()
}
onMounted(start)
watch(() => props.active, start)
// a different flow opened in the same editor; a new flow saved for the first time keeps its conversation
watch(() => props.flowId, (now, before) => {
  if (started && before != null && now !== before) loadLatest()
})

async function send(text?: string) {
  const message = (text ?? draft.value).trim()
  if (!message || busy.value || !ready.value) return
  const sent = props.snapshot()
  settlePending()
  const turn = reactive<Turn>({ question: message, sent, model: model.value, text: '', steps: [], streaming: true })
  let paragraphBreak = false
  turns.value.push(turn)
  emit('working', turn)
  draft.value = ''
  busy.value = true
  controller = new AbortController()
  stick()
  try {
    await ai.flowAssist(
      {
        message, model: model.value, chat_id: chatId.value, flow_id: props.flowId, definition: sent,
        engine: props.engine, locale: locale.value, selected: props.selectedId, counters: props.counters(),
      },
      {
        onText: (delta) => {
          // the model writes a little before a tool call and more after it: a paragraph each
          if (paragraphBreak && turn.text) turn.text += '\n\n'
          paragraphBreak = false
          turn.text += delta
          follow()
        },
        onToolCall: (call) => {
          paragraphBreak = true
          turn.steps.push({ id: call.id, name: call.name, args: call.args ?? {}, state: 'run' })
          follow()
        },
        onToolResult: (r) => {
          const step = turn.steps.find((s) => s.id === r.id)
          if (!step) return
          step.state = !r.ok ? 'error' : r.warning ? 'warn' : 'ok'
          step.error = r.error ?? r.warning
          step.node = r.node
          step.table = r.table
        },
        onDone: (done) => {
          if (done.truncated) turn.error = t('aiCompliance.truncated')
          finish(turn, done, sent)
        },
        onError: (msg, _code, extra) => {
          turn.error = msg
          // the model declined: what it wrote before that is not an answer
          if (extra?.discard) turn.text = ''
          // a turn stopped halfway is kept as far as it went: the next message goes on in its conversation
          if (extra?.chat_id) chatId.value = extra.chat_id
          // a turn stopped halfway still hands back what it built
          if (extra?.definition) {
            turn.settings = extra.settings_changed ?? []
            offer(turn, { definition: extra.definition, touched: extra.touched ?? [] }, sent)
          }
        },
      },
      controller.signal,
    )
  } catch (e: any) {
    turn.error = e?.name === 'AbortError' ? t('flowAssistant.stopped') : String(e?.message ?? e)
  } finally {
    turn.streaming = false
    busy.value = false
    controller = null
    for (const s of turn.steps) if (s.state === 'run') s.state = 'error' // interrupted
    follow()
    nextTick(() => input.value?.focus())
  }
}

function finish(turn: Turn, done: AiDone, sent: string) {
  chatId.value = done.chat_id ?? chatId.value
  turn.usage = done.usage
  if (!done.definition) {
    turn.outcome = 'none'
    return
  }
  turn.settings = done.settings_changed ?? []
  offer(turn, { definition: done.definition, touched: done.touched ?? [] }, sent)
}

function offer(turn: Turn, change: { definition: string; touched: string[] }, sent: string) {
  turn.change = change
  if (props.snapshot() === sent) {
    emit('apply', change)
    turn.outcome = 'applied'
  } else {
    turn.outcome = 'pending' // the user changed the canvas while the assistant worked
  }
}

// a version built on an older canvas is not offered once another turn has started
// or been applied: it would take back everything that came after it
function settlePending(except?: Turn) {
  for (const t of turns.value) if (t !== except && t.outcome === 'pending') t.outcome = 'discarded'
}

function applyAnyway(turn: Turn) {
  if (!turn.change) return
  settlePending(turn)
  emit('apply', turn.change)
  turn.outcome = 'applied'
}

async function removeConversation() {
  if (busy.value || chatId.value == null) return
  if (!(await confirmAction(t('flowAssistant.deleteConfirm'), 'delete'))) return
  try {
    await ai.removeChat(chatId.value)
  } catch {
    /* already gone: nothing to keep */
  }
  reset()
}

function stop() {
  controller?.abort()
}

function reset() {
  if (busy.value) return
  turns.value = []
  emit('working', null)
  chatId.value = null
  nextTick(() => input.value?.focus())
}

function onKey(e: KeyboardEvent) {
  if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
    e.preventDefault()
    send()
  }
}

// a setting's value in a line: JSON, cut short (a list of shares can be long); «—» where it was not given
function settingValue(v: unknown): string {
  if (v === null || v === undefined) return '—'
  const text = typeof v === 'string' ? v : JSON.stringify(v)
  return text.length > 80 ? `${text.slice(0, 79)}…` : text
}

function settingLine(c: FlowSettingChange): string {
  if (c.removed) return t('flowAssistant.settingRemoved', { node: c.node, operation: c.operation })
  return t('flowAssistant.settingLine', { node: c.node, key: c.key ?? '', before: settingValue(c.before), after: settingValue(c.after) })
}

/** Still at work, or waiting for the person to choose: what it speaks of is what is drawn. */
const undecided = (turn: Turn) => turn.outcome === 'pending' || (turn.streaming && !turn.outcome)
/** The nodes each turn left behind it: those of its version once applied, else those there were. A conversation
    read again does not know which it was, and shows none. */
const leftBy = computed(() => new Map(turns.value.flatMap((turn) => {
  const canvas = undecided(turn) ? undefined : turn.outcome === 'applied' ? turn.change?.definition : turn.sent
  return canvas ? [[turn, canvasKinds(canvas)] as const] : []
})))
/** The node a line speaks of, when it can be shown: that one, not another that has its name now. */
function shownNode(turn: Turn, s: Step): string | null {
  const id = nodeOfCall(s)
  const now = id && props.nodeKind(id)
  return now && (undecided(turn) || leftBy.value.get(turn)?.get(id) === now) ? id : null
}
// the line under the pointer or the focus. A line can stop being a button under them, and not every browser says
// that they have left it: with its node gone the line is let go, and does not light it if it comes back
const line = shallowRef<{ turn: Turn; step: Step } | null>(null)
watch(() => line.value && shownNode(line.value.turn, line.value.step), (id) => {
  emit('point', id)
  if (!id) line.value = null
})
onBeforeUnmount(() => emit('working', null))

function stepLabel(s: Step): string {
  const a = s.args
  switch (s.name) {
    case 'get_flow':
      return t('flowAssistant.stepGetFlow')
    case 'list_datasources':
      return t('flowAssistant.stepListDatasources')
    case 'describe_datasource':
      return t('flowAssistant.stepDescribe', { id: a.datasource_id ?? '…' })
    case 'add_source':
      return t('flowAssistant.stepAddSource', { node: s.node ?? '…' })
    case 'add_step':
      return t('flowAssistant.stepAddStep', { op: a.operation ?? '…', node: s.node ?? '…' })
    case 'change_step':
      return t('flowAssistant.stepChangeStep', { node: a.node ?? '…' })
    case 'connect':
      return t('flowAssistant.stepConnect', { from: a.from_node ?? '…', to: a.to_node ?? '…' })
    case 'remove_node':
      return t('flowAssistant.stepRemove', { node: a.node ?? '…' })
    case 'list_folders':
      return t('flowAssistant.stepListFolders')
    case 'add_output':
      return t('flowAssistant.stepAddOutput', { name: a.datasource_name ?? '…' })
    case 'preview':
      return t('flowAssistant.stepPreview', { node: a.node ?? '…' })
    default:
      return s.name
  }
}
</script>

<template>
  <section class="fa" :aria-label="$t('flowAssistant.title')" @keydown="onEndKey">
    <!-- the gate: the assistant is not used before the user has read who answers -->
    <AiDisclosure :open="active && accepted === false" :metadata-only="metadataOnly" :providers="aiProviders(status)" @accept="accept" />
    <header data-fin="head" class="fa-head">
      <h3><Sparkles :size="15" /> {{ $t('flowAssistant.title') }}</h3>
      <span class="fa-head-actions">
        <button
          v-if="turns.length"
          class="fa-mini"
          type="button"
          :disabled="busy"
          :title="$t('flowAssistant.newConversation')"
          :aria-label="$t('flowAssistant.newConversation')"
          @click="reset"
        ><Plus :size="13" /></button>
        <button
          v-if="chatId != null"
          class="fa-mini danger"
          type="button"
          :disabled="busy"
          :title="$t('flowAssistant.deleteConversation')"
          :aria-label="$t('flowAssistant.deleteConversation')"
          @click="removeConversation"
        ><Trash2 :size="13" /></button>
      </span>
    </header>

    <div ref="scroller" class="fa-stream" aria-live="polite">
      <div v-if="!turns.length" class="fa-empty">
        <p>{{ metadataOnly ? $t('flowAssistant.metadataEmptyBody') : $t('flowAssistant.emptyBody') }}</p>
        <button
          v-for="ex in examples"
          :key="ex"
          type="button"
          class="fa-example"
          :disabled="!ready || busy"
          @click="send(ex)"
        >{{ ex }}</button>
      </div>

      <template v-for="(turn, ti) in turns" :key="ti">
        <div class="fa-you">
          <AiSpeaker who="you" />
          <p class="fa-q">{{ turn.question }}</p>
        </div>
        <div class="fa-a" role="group" :aria-label="$t('aiCompliance.assistantLabel')">
          <AiSpeaker who="ai" :model="aiModelLabel(status, turn.model)" />
          <ol v-if="turn.steps.length" class="fa-steps">
            <li v-for="s in turn.steps" :key="s.id" class="fa-step" :class="s.state">
              <span class="fa-step-line">
                <LoaderCircle v-if="s.state === 'run'" :size="12" class="spin fa-ico" />
                <AlertTriangle v-else-if="s.state === 'warn'" :size="12" class="fa-ico" />
                <CircleAlert v-else-if="s.state === 'error'" :size="12" class="fa-ico" />
                <Check v-else :size="12" class="fa-ico" />
                <button
                  v-if="shownNode(turn, s)"
                  class="fa-where"
                  type="button"
                  :title="$t('assistantWork.show', { name: shownNode(turn, s) })"
                  @pointerenter="line = { turn, step: s }"
                  @pointerleave="line = null"
                  @focus="line = { turn, step: s }"
                  @blur="line = null"
                  @click="emit('reveal', shownNode(turn, s)!)"
                >{{ stepLabel(s) }}</button>
                <span v-else>{{ stepLabel(s) }}</span>
                <button
                  v-if="s.table"
                  class="fa-link"
                  type="button"
                  :aria-expanded="!!s.open"
                  @click="s.open = !s.open"
                >{{ s.open ? $t('flowAssistant.hideRows') : $t('flowAssistant.showRows', { n: s.table.row_count }) }}</button>
              </span>
              <span v-if="s.error" class="fa-step-err">{{ s.error }}</span>
              <ExpandBody><div v-if="s.table && s.open" class="fa-table"><DataGrid :result="s.table" /></div></ExpandBody>
            </li>
          </ol>
          <MarkdownLite v-if="turn.text" :text="turn.text" :live="turn.streaming" />
          <p v-if="turn.streaming" class="fa-activity"><LoaderCircle :size="12" class="spin" /> {{ $t('flowAssistant.working') }}</p>
          <p v-if="turn.error" class="fa-note err"><CircleAlert :size="13" /> <span>{{ turn.error }}</span></p>
          <!-- read from the canvas, not from the model's words: no threshold changes without the person seeing it -->
          <div v-if="turn.settings?.length" class="fa-note warn fa-settings" role="note">
            <AlertTriangle :size="13" />
            <span>{{ $t('flowAssistant.settingsChanged') }}</span>
            <ul>
              <li v-for="(c, ci) in turn.settings" :key="ci">{{ settingLine(c) }}</li>
            </ul>
          </div>
          <p v-if="turn.outcome === 'applied'" class="fa-note ok"><Undo2 :size="13" /> <span>{{ $t('flowAssistant.applied') }}</span></p>
          <div v-else-if="turn.outcome === 'pending'" class="fa-note warn" role="alert">
            <AlertTriangle :size="13" />
            <span>{{ $t('flowAssistant.canvasChanged') }}</span>
            <span class="fa-note-actions">
              <button class="fa-mini primary" type="button" @click="applyAnyway(turn)">{{ $t('flowAssistant.applyAnyway') }}</button>
              <button class="fa-mini" type="button" @click="turn.outcome = 'discarded'">{{ $t('flowAssistant.discard') }}</button>
            </span>
          </div>
          <p v-else-if="turn.outcome === 'discarded'" class="fa-note"><span>{{ $t('flowAssistant.discarded') }}</span></p>
        </div>
      </template>
    </div>

    <JumpToBottom :show="away" :news="news" @jump="jumpToEnd" />

    <form class="fa-composer" @submit.prevent="send()">
      <div class="fa-field">
        <textarea
          ref="input"
          v-model="draft"
          rows="2"
          :placeholder="selectedId ? $t('flowAssistant.placeholderSelected', { node: selectedId }) : $t('flowAssistant.placeholder')"
          :aria-label="$t('flowAssistant.inputLabel')"
          :disabled="!ready"
          @keydown="onKey"
        />
        <button
          v-if="busy"
          type="button"
          class="fa-send"
          :title="$t('flowAssistant.stop')"
          :aria-label="$t('flowAssistant.stop')"
          @click="stop"
        ><Square :size="13" /></button>
        <button
          v-else
          type="submit"
          class="fa-send primary"
          :disabled="!ready || !draft.trim()"
          :title="$t('flowAssistant.send')"
          :aria-label="$t('flowAssistant.send')"
        ><Send :size="13" /></button>
      </div>
      <p v-if="metadataOnly" class="fa-notice"><ShieldCheck :size="12" aria-hidden="true" /> {{ $t('flowAssistant.metadataOnly') }}</p>
      <p v-if="sentTo" class="fa-notice"><Send :size="12" aria-hidden="true" /> {{ $t('aiCompliance.sentTo', { provider: sentTo }) }}</p>
      <p class="fa-notice"><Sparkles :size="12" aria-hidden="true" /> {{ $t('aiCompliance.disclaimer') }}</p>
      <div class="fa-under">
        <Select
          v-if="modelOptions.length > 1"
          v-model="model"
          class="fa-model"
          :options="modelOptions"
          :disabled="busy"
          :aria-label="$t('flowAssistant.model')"
        />
        <span class="muted">{{ $t('flowAssistant.hint') }}</span>
      </div>
    </form>
  </section>
</template>

<style scoped>
.fa { display: flex; flex-direction: column; min-height: 0; height: 100%; }
.fa-head { display: flex; align-items: center; justify-content: space-between; gap: 8px; padding: 10px 12px 6px; }
.fa-head h3 { display: inline-flex; align-items: center; gap: 6px; min-width: 0; margin: 0; font-size: 13px; white-space: nowrap; }
.fa-head-actions { display: inline-flex; gap: 4px; }
.fa-stream { flex: 1; min-height: 0; overflow-y: auto; padding: 4px 12px 12px; }
.fa-empty p { margin: 4px 0 10px; font-size: 12.5px; line-height: 1.5; color: var(--muted); }
.fa-example {
  display: block; width: 100%; margin-bottom: 6px; padding: 7px 10px; font-size: 12.5px; text-align: left;
  line-height: 1.4; border-radius: var(--radius-control);
}
.fa-you { display: flex; flex-direction: column; align-items: flex-end; margin-top: 14px; }
.fa-a { margin-top: 8px; }
.fa-notice { display: flex; align-items: flex-start; gap: 5px; margin: 6px 0 0; font-size: 11.5px; line-height: 1.4; color: var(--muted); }
.fa-notice svg { flex: none; margin-top: 2px; color: var(--accent-hi); }
.fa-q {
  margin: 0 0 6px; width: fit-content; max-width: 92%; padding: 7px 10px;
  border-radius: 10px 10px 3px 10px; background: var(--panel-2); border: 1px solid var(--border-soft);
  font-size: 12.5px; line-height: 1.45; white-space: pre-wrap; overflow-wrap: anywhere;
}
.fa-a { font-size: 12.5px; line-height: 1.5; overflow-wrap: anywhere; }
.fa-a :deep(p) { margin: 6px 0; }
.fa-steps { margin: 0 0 6px; padding: 0; list-style: none; display: flex; flex-direction: column; gap: 4px; }
.fa-step-line { display: flex; align-items: center; flex-wrap: wrap; gap: 5px; font-size: 12px; color: var(--muted); }
.fa-ico { flex: none; }
.fa-step.ok .fa-ico { color: var(--accent-2); }
.fa-step.warn .fa-ico { color: var(--warning); }
.fa-step.error .fa-ico { color: var(--danger); }
.fa-step-err { display: block; margin: 2px 0 0 17px; font-size: 11.5px; color: var(--muted); }
.fa-link {
  padding: 0; border: 0; background: transparent; box-shadow: none; color: var(--accent-hi); font-size: 12px;
  text-decoration: underline; text-underline-offset: 2px;
}
.fa-where {
  min-width: 0; margin: -2px -5px; padding: 2px 5px; border: 0; border-radius: 5px; background: transparent; box-shadow: none;
  color: inherit; font-size: inherit; font-weight: inherit; line-height: inherit; text-align: left; overflow-wrap: anywhere;
}
.fa-where:is(:hover, :focus-visible) { background: var(--panel-2); color: var(--text); box-shadow: none; }
.fa-link:hover { color: var(--text); box-shadow: none; }
.fa-table { margin: 4px 0 2px 17px; border: 1px solid var(--border); border-radius: var(--radius-control); overflow: hidden; }
.fa-table :deep(.datagrid) { max-height: 220px; overflow: auto; }
.fa-activity { display: flex; align-items: center; gap: 6px; margin: 6px 0 0; font-size: 12px; color: var(--muted); }
.fa-note {
  display: flex; align-items: flex-start; flex-wrap: wrap; gap: 6px; margin: 8px 0 0; padding: 7px 9px;
  border: 1px solid var(--border); border-radius: var(--radius-control); font-size: 12px; color: var(--muted);
}
.fa-note svg { flex: none; margin-top: 2px; }
.fa-note.ok { border-color: color-mix(in srgb, var(--accent-2) 40%, transparent); }
.fa-note.ok svg { color: var(--accent-2); }
.fa-note.warn { border-color: color-mix(in srgb, var(--warning) 45%, transparent); color: var(--text); }
.fa-note.warn svg { color: var(--warning); }
.fa-note.err { border-color: color-mix(in srgb, var(--danger) 45%, transparent); color: var(--text); }
.fa-note.err svg { color: var(--danger); }
.fa-note-actions { display: flex; gap: 6px; width: 100%; padding-left: 19px; }
.fa-settings ul { width: 100%; margin: 0; padding-left: 37px; }
.fa-settings li { overflow-wrap: anywhere; }
.fa-mini { display: inline-flex; align-items: center; gap: 4px; padding: 3px 8px; min-height: 24px; font-size: 12px; }
.fa-mini.danger:hover:not(:disabled) { color: var(--danger-text); border-color: color-mix(in srgb, var(--danger) 45%, transparent); }
.fa-composer { padding: 8px 12px 10px; border-top: 1px solid var(--border-soft); }
.fa-field {
  display: flex; align-items: flex-end; gap: 6px; padding: 4px 4px 4px 9px;
  border: 1px solid var(--control-border); border-radius: var(--radius); background: var(--bg-soft);
}
.fa-field:focus-within { border-color: var(--accent); }
.fa-field textarea {
  flex: 1; min-width: 0; max-height: 140px; padding: 5px 0; border: 0; background: transparent; resize: none;
  font: inherit; font-size: 12.5px; line-height: 1.45; box-shadow: none; caret-color: var(--accent);
}
.fa-field textarea:focus { outline: none; box-shadow: none; }
.fa-send { display: grid; place-items: center; flex: none; width: 30px; height: 30px; padding: 0; border-radius: var(--radius-control); }
.fa-under { display: flex; align-items: center; flex-wrap: wrap; gap: 6px 10px; margin-top: 6px; font-size: 11.5px; }
.fa-model { min-width: 0; max-width: 100%; }
</style>
