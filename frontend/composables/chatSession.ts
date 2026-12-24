// The Assistant page's conversation, apart from the page that shows it: what it holds, how a turn
// is written into it from the stream, what is to be said of it from elsewhere. Pure (no Nuxt, no
// Vue): composables/useChatSession.ts keeps one for the tab, so an answer goes on being written
// while another page is on screen.
import type { AiChatDetail, AiChatHandlers, AiChatSummary, AiChatTotal, AiStatus, AiToolCall, AiToolResult, AiUsage, AgentQuestion } from './useAi'
import type { AgentStep } from './useAgentSteps'
import type { AgentPlan } from './useAgentPlans'

// What the assistant is doing at this instant. It is NOT decoration: every phase matches
// a real event of the stream, so the indicator tells the truth as the rest of the page
// does («every step can be inspected»).
export type ChatPhase = 'thinking' | 'catalog' | 'fields' | 'query' | 'building' | 'planning' | 'writing'

export type ChatTurn =
  // (a question just asked carries `fresh`: it comes in as a bubble, once)
  | { role: 'user'; text: string; fresh?: boolean }
  | {
      role: 'assistant'; text: string; steps: AgentStep[]; streaming: boolean; error?: string; usage?: AiUsage; phase?: ChatPhase
      phaseOn?: string; seq?: number; model?: string
      // the questions that ended the turn, and the answers given (null: none — see AgentQuestionCard)
      questions?: AgentQuestion[]; answers?: (string | null)[] | null
      // the plan the turn proposed or changed, as it is now
      plan?: AgentPlan
    }
export type BotTurn = Extract<ChatTurn, { role: 'assistant' }>

/** How an answer that ended while its page was not on screen left things. */
export type ChatOutcome = '' | 'ready' | 'partial' | 'waiting' | 'failed'

export interface ChatSession {
  turns: ChatTurn[]
  chatId: number | null
  chatTotal: AiChatTotal | null
  draft: string
  focus: number[]
  busy: boolean
  // «Change» on a plan: the field says what to write
  changeHint: boolean
  // a conversation opened whose model can no longer be chosen: the next question goes to another one
  goneModel: string
  model: string
  engine: string
  status: AiStatus | null
  chats: AiChatSummary[]
  // the saved conversation being fetched, and one more at each that has arrived
  opening: number | null
  loads: number
  // one more at every piece of the answer
  tick: number
  // one more when the metadata-only mode came on during a turn: the status is read again
  recheck: number
  // the Assistant page is on screen
  watching: boolean
  outcome: ChatOutcome
  // where the reader was, to put them back there
  place: { top: number; stuck: boolean } | null
}

export const freshChatSession = (): ChatSession => ({
  turns: [], chatId: null, chatTotal: null, draft: '', focus: [], busy: false, changeHint: false, goneModel: '',
  model: '', engine: '', status: null, chats: [], opening: null, loads: 0, tick: 0, recheck: 0, watching: false, outcome: '', place: null,
})

export function phaseOf(tool: string): ChatPhase {
  if (tool === 'describe_datasource') return 'fields'
  if (tool === 'query_datasource') return 'query'
  if (tool.startsWith('flow_')) return 'building'
  if (tool.startsWith('plan_') || tool === 'cancel_plan') return 'planning'
  return 'catalog'
}

/** The phase's label (a key and its words): a true sentence, not background noise. */
export function phaseWords(turn: Pick<BotTurn, 'phase' | 'phaseOn'>): [string, Record<string, string>] {
  const name = turn.phaseOn
  switch (turn.phase) {
    case 'catalog': return ['chat.actCatalog', {}]
    case 'fields': return name ? ['chat.actFieldsOn', { name }] : ['chat.actFields', {}]
    case 'query': return name ? ['chat.actQueryOn', { name }] : ['chat.actQuery', {}]
    case 'building': return ['chat.actBuilding', {}]
    case 'planning': return ['chat.actPlanning', {}]
    case 'writing': return ['chat.actWriting', {}]
    default: return ['chat.actThinking', {}]
  }
}

export const lastBotTurn = (turns: ChatTurn[]) => turns.findLast((t): t is BotTurn => t.role === 'assistant')

/** Something of this turn waits for the person: a question not answered, a plan to confirm. */
export function awaitsPerson(turn: BotTurn | undefined): boolean {
  if (!turn || turn.streaming) return false
  return !!(turn.questions?.length && !turn.answers?.some((a) => a != null)) || turn.plan?.status === 'pending'
}

export interface TurnDeps {
  /** The stream of one turn, as `useAi().chat` with its body already made. */
  chat: (handlers: AiChatHandlers) => Promise<void>
  /** False once the conversation this turn belongs to was dropped: nothing more is written. */
  alive: () => boolean
  dsName: (id: unknown) => string
  errorText: (e: unknown) => string
  truncated: () => string
}

/** Asks `message`: the question and the answer join the conversation, and the answer is written
 *  into it as it arrives, whoever is looking. */
export async function runTurn(s: ChatSession, message: string, deps: TurnDeps): Promise<void> {
  s.changeHint = false
  s.goneModel = ''
  s.outcome = ''
  s.turns.push({ role: 'user', text: message, fresh: true })
  s.turns.push({ role: 'assistant', text: '', steps: [], streaming: true, phase: 'thinking', model: s.model })
  const live = s.turns[s.turns.length - 1] as BotTurn
  s.busy = true
  const piece = <T>(write: (x: T) => void) => (x: T) => {
    if (!deps.alive()) return
    write(x)
    s.tick++
  }
  try {
    await deps.chat({
      onText: piece((delta: string) => { live.text += delta; live.phase = 'writing' }),
      onToolCall: piece((call: AiToolCall) => {
        // a sentence, then a tool, then more text: what follows is a new paragraph
        if (live.text && !live.text.endsWith('\n\n')) live.text += '\n\n'
        live.steps.push({ id: call.id, name: call.name, title: call.title, args: call.args ?? {}, state: 'running', startedAt: Date.now() })
        live.phase = phaseOf(call.name)
        const parentId = deps.dsName(call.args?.datasource_id)
        live.phaseOn = parentId.startsWith('#') ? undefined : parentId
      }),
      onToolResult: piece((res: AiToolResult) => {
        const step = live.steps.find((x) => x.id === res.id) ?? live.steps[live.steps.length - 1]
        if (!step) return
        step.state = res.ok ? 'ok' : 'error'
        step.error = res.error ?? res.warning
        step.count = res.count
        step.table = res.table
        step.chart = res.chart
        step.node = res.node
        step.subject = res.subject
        step.planId = res.plan_id
        step.durationMs = res.duration_ms
        live.phase = 'thinking'  // tool finished: back to reasoning
      }),
      onDone: piece((done) => {
        s.chatId = done.chat_id
        s.chatTotal = done.chat_total
        live.usage = done.usage
        if (done.seq !== null) live.seq = done.seq
        if (done.questions?.length) live.questions = done.questions
        if (done.plan) live.plan = done.plan
        if (done.truncated) live.error = deps.truncated()
      }),
      onError: (msg, code, extra) => {
        if (!deps.alive()) return
        live.error = msg
        // the model declined: what it wrote before that is not an answer
        if (extra?.discard) live.text = ''
        // the mode came on during this turn: the page says so from now on, and its dialog asks again
        if (code === 'metadata_only') s.recheck++
        // a turn stopped halfway may have opened the conversation and proposed a plan already
        if (extra?.chat_id) s.chatId = extra.chat_id
        if (extra?.plan) live.plan = extra.plan
        s.tick++
      },
    })
  } catch (e: any) {
    if (e?.name !== 'AbortError' && deps.alive()) live.error = deps.errorText(e)
  } finally {
    if (deps.alive()) {
      live.streaming = false
      live.steps.forEach((x) => { if (x.state === 'running') x.state = 'error' })
      s.busy = false
      // an answer cut short is still there to read: only one with nothing in it did not arrive
      const answered = !!live.text.trim() || live.steps.some((x) => x.table)
      if (!s.watching) s.outcome = live.error ? (answered ? 'partial' : 'failed') : awaitsPerson(live) ? 'waiting' : 'ready'
      s.tick++
    }
  }
}

/** Fetches a saved conversation and lets `apply` write it. It may arrive late, to another page:
 *  it is written only if the conversation is still the one it was asked from, with nothing new in it. */
export async function openSaved<T>(
  s: ChatSession, id: number,
  deps: { fetch: () => Promise<T>; alive: () => boolean; apply: (saved: T) => void },
): Promise<void> {
  if (s.busy || s.opening !== null) return
  s.opening = id
  const turns = s.turns
  const asked = turns.length
  try {
    const saved = await deps.fetch()
    if (!deps.alive() || s.busy || s.turns !== turns || s.turns.length !== asked) return
    deps.apply(saved)
    s.outcome = ''
    s.place = null // the new one is read from its end
    s.loads++
  } catch (e) {
    if (deps.alive()) throw e
  } finally {
    if (deps.alive() && s.opening === id) s.opening = null
  }
}

/** The plans still shown as waiting: whoever confirmed them elsewhere, they are read again. */
export const pendingPlans = (turns: ChatTurn[]) => [...new Set(turns.flatMap((t) =>
  (t.role === 'assistant' && (t.plan?.status === 'pending' || t.plan?.status === 'applying') ? [t.plan.id] : [])))]

/** A plan as it is now, wherever it was seen (its card, its own page). */
export function planSeen(s: ChatSession, plan: AgentPlan) {
  for (const turn of s.turns) if (turn.role === 'assistant' && turn.plan?.id === plan.id) turn.plan = plan
  // dealt with: nothing waits, and the bar has nothing left to say
  if (s.outcome === 'waiting' && !awaitsPerson(lastBotTurn(s.turns))) s.outcome = ''
}

/** The first words of the last answer, as plain text. */
export function answerStart(turns: ChatTurn[], max = 90): string {
  const plain = (lastBotTurn(turns)?.text ?? '')
    .replace(/```[\s\S]*?(```|$)/g, ' ')
    .replace(/^\s*\|.*$/gm, ' ')
    .replace(/^\s*(#{1,6}|>|[-*+]|\d+\.)\s+/gm, '')
    .replace(/\*+|`/g, '')
    .replace(/\s+/g, ' ')
    .trim()
  return plain.length > max ? `${plain.slice(0, max).replace(/\s+\S*$/, '')}…` : plain
}

/** A saved conversation as the turns the page shows. */
export function savedTurns(d: Pick<AiChatDetail, 'messages'>, argsOf: (raw: unknown) => Record<string, any>, unfinished: string): ChatTurn[] {
  return d.messages.flatMap((saved): ChatTurn[] => ([
    { role: 'user', text: saved.question },
    {
      role: 'assistant', text: saved.answer, streaming: false, usage: saved.usage, seq: saved.seq, model: saved.model_id,
      steps: saved.steps.map((p, i): AgentStep => ({
        id: p.id ?? `${saved.seq}-${i}`, name: p.name, title: p.title, args: argsOf(p.args),
        state: p.ok === false ? 'error' : 'ok', error: p.error, table: p.table, chart: p.chart, node: p.node, count: p.count,
        subject: p.subject, planId: p.plan_id, durationMs: p.duration_ms,
      })),
      questions: saved.questions, answers: saved.answers, plan: saved.plan,
      error: saved.unfinished ? unfinished : undefined,
    },
  ]))
}

/** What the bar says of the conversation while its page is elsewhere; null: nothing to say. */
export function chatWork(s: ChatSession): { kind: 'working' | Exclude<ChatOutcome, ''>; question: string } | null {
  const kind = s.busy ? 'working' : s.outcome
  if (!kind) return null
  const asked = s.turns.findLast((t) => t.role === 'user')
  return { kind, question: asked?.text ?? '' }
}
