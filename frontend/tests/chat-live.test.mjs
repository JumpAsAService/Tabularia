// The assistants' live conversation: following the answer only for who is at its end, and the
// seconds of a running step.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { distanceFromBottom, isEndKey, stillStuck, STICK_PX } from '../composables/useStickToBottom.ts'

const read = (p) => readFileSync(new URL(`../${p}`, import.meta.url), 'utf8')
const box = (scrollTop) => ({ scrollTop, scrollHeight: 1000, clientHeight: 400 })

test('the view follows at the end, and lets go as soon as the reader goes up', () => {
  assert.equal(distanceFromBottom(box(600)), 0)
  assert.equal(stillStuck(box(600), 600, true), true)
  // a few pixels up, inside the «near the end» band: already let go, or a slow trackpad is pulled back
  assert.equal(stillStuck(box(590), 600, true), false)
  assert.equal(stillStuck(box(200), 600, true), false)
})

test('coming down near the end takes hold again, further up does not', () => {
  assert.equal(stillStuck(box(600 - STICK_PX + 1), 300, false), true)
  assert.equal(stillStuck(box(600 - STICK_PX), 300, false), false)
  // still following while the answer grows below: the reader has not moved
  assert.equal(stillStuck({ scrollTop: 600, scrollHeight: 1400, clientHeight: 400 }, 600, true), true)
})

test('a content that shrinks moves the view up by itself and it stays at the end', () => {
  assert.equal(stillStuck({ scrollTop: 500, scrollHeight: 900, clientHeight: 400 }, 600, true), true)
})

test('End and ⌘↓ go back to the end, never while typing', () => {
  const at = (tagName, value, inside = false) => ({ tagName, value, closest: () => (inside ? {} : null) })
  const key = (over) => ({ key: 'End', metaKey: false, ctrlKey: false, altKey: false, shiftKey: false, target: at('DIV'), ...over })
  assert.equal(isEndKey(key()), true)
  assert.equal(isEndKey(key({ key: 'ArrowDown', metaKey: true })), true)
  assert.equal(isEndKey(key({ key: 'ArrowDown' })), false)
  assert.equal(isEndKey(key({ ctrlKey: true })), false)
  assert.equal(isEndKey(key({ shiftKey: true })), false)
  assert.equal(isEndKey(key({ target: at('TEXTAREA', 'half a question') })), false)
  assert.equal(isEndKey(key({ target: at('TEXTAREA', '') })), true)
  assert.equal(isEndKey(key({ target: at('INPUT', '', true) })), false)
})

test('every assistant follows through the shared composable, and none pulls down on its own', () => {
  for (const p of ['pages/chat.vue', 'components/FlowAssistant.vue', 'components/scripting/ScriptAssistant.vue', 'components/bayes/BayesAssistant.vue']) {
    const vue = read(p)
    assert.match(vue, /useStickToBottom\(scroller\)/, p)
    assert.match(vue, /<JumpToBottom :show="away"/, p)
    assert.doesNotMatch(vue, /scrollTop = [a-zA-Z.]*scrollHeight/, p)
  }
  assert.doesNotMatch(read('pages/chat.vue'), /scroll-behavior: smooth/)
})

// ── the conversation that goes on while another page is on screen ────────────
import { chatWork, freshChatSession, lastBotTurn, phaseWords, runTurn, savedTurns } from '../composables/chatSession.ts'

const deps = (chat, over = {}) => ({ chat, alive: () => true, dsName: (id) => `#${id}`, errorText: (e) => e.message, truncated: () => 'cut', ...over })
const done = { chat_id: 5, seq: 1, usage: { requests: 1, input_tokens: 1, output_tokens: 1, cost_usd: null }, chat_total: null }

test('a turn is written into the conversation, and says so to who is elsewhere', async () => {
  const s = freshChatSession()
  await runTurn(s, 'how many?', deps(async (h) => {
    assert.equal(chatWork(s).kind, 'working')
    h.onToolCall({ id: 'a', name: 'query_datasource', args: { datasource_id: 2 } })
    assert.deepEqual(phaseWords(lastBotTurn(s.turns)), ['chat.actQuery', {}])
    h.onToolResult({ id: 'a', name: 'query_datasource', ok: true })
    h.onText('Twelve.')
    h.onDone(done)
  }))
  assert.equal(s.busy, false)
  assert.equal(s.chatId, 5)
  assert.equal(lastBotTurn(s.turns).text, 'Twelve.')
  assert.equal(lastBotTurn(s.turns).streaming, false)
  assert.deepEqual(chatWork(s), { kind: 'ready', question: 'how many?' })
})

test('a question or a plan waits for the person, an error says it failed, nothing is said on screen', async () => {
  const asks = freshChatSession()
  await runTurn(asks, 'build it', deps(async (h) => h.onDone({ ...done, questions: [{ question: 'which?', options: [] }] })))
  assert.equal(chatWork(asks).kind, 'waiting')

  const plan = freshChatSession()
  await runTurn(plan, 'schedule it', deps(async (h) => h.onDone({ ...done, plan: { id: 1, status: 'pending' } })))
  assert.equal(chatWork(plan).kind, 'waiting')

  const broken = freshChatSession()
  await runTurn(broken, 'q', deps(async (h) => { h.onToolCall({ id: 'a', name: 'search', args: {} }); h.onError('refused') }))
  assert.equal(chatWork(broken).kind, 'failed')
  assert.equal(lastBotTurn(broken.turns).steps[0].state, 'error')

  const watched = { ...freshChatSession(), watching: true }
  await runTurn(watched, 'q', deps(async (h) => h.onDone(done)))
  assert.equal(chatWork(watched), null)
})

test('Stop is not a failure', async () => {
  const s = { ...freshChatSession(), watching: true }
  await runTurn(s, 'q', deps(async () => { throw Object.assign(new Error('stopped'), { name: 'AbortError' }) }))
  assert.equal(lastBotTurn(s.turns).error, undefined)
  assert.equal(s.busy, false)
})

test('once the conversation is dropped, nothing of its answer is written any more', async () => {
  const s = freshChatSession()
  let alive = true
  await runTurn(s, 'secret', deps(async (h) => {
    alive = false
    Object.assign(s, freshChatSession())  // what a sign-out does
    h.onText('late')
    h.onToolCall({ id: 'a', name: 'search', args: {} })
    h.onToolResult({ id: 'a', name: 'search', ok: true })
    h.onDone(done)
    h.onError('late error', 'metadata_only', { chat_id: 9 })
    throw new Error('late failure')
  }, { alive: () => alive }))
  assert.deepEqual(s, freshChatSession())
})

test('a saved conversation is turns again, an unfinished one says so', () => {
  const turns = savedTurns({ messages: [{ seq: 1, question: 'q', answer: 'a', model_id: 'm', unfinished: true, usage: done.usage, steps: [{ name: 'search', args: '{}', ok: false }] }] }, () => ({}), 'cut short')
  assert.equal(turns.length, 2)
  assert.equal(turns[1].error, 'cut short')
  assert.equal(turns[1].steps[0].state, 'error')
})

test('a sign-out or another person stops the answer and empties the conversation', () => {
  const auth = read('composables/useAuth.ts')
  const forget = auth.slice(auth.indexOf('function forgetPerUserCaches'), auth.indexOf('export function useAuth'))
  assert.match(forget, /resetChatSession\(\)/)
  const session = read('composables/useChatSession.ts')
  assert.match(session, /epoch\+\+\n {2}controller\?\.abort\(\)/)
  assert.match(session, /beforeunload/)
  // leaving the page no longer cuts the answer
  assert.doesNotMatch(read('pages/chat.vue'), /abort\?\.abort\(\)/)
})

// ── what came after the review ───────────────────────────────────────────────
import { answerStart, openSaved, pendingPlans, planSeen } from '../composables/chatSession.ts'

const later = () => { let done; const promise = new Promise((ok) => { done = ok }); return { promise, done } }

test('a saved conversation that arrives late covers nothing asked meanwhile', async () => {
  const s = freshChatSession()
  const wire = later()
  let written = 0
  const opening = openSaved(s, 7, { fetch: () => wire.promise, alive: () => true, apply: () => { written++ } })
  assert.equal(s.opening, 7)
  await runTurn(s, 'a new question', deps(async (h) => h.onDone(done)))
  wire.done({ id: 7 })
  await opening
  assert.equal(written, 0)
  assert.equal(s.chatId, 5)
  assert.equal(s.opening, null)
  assert.equal(s.loads, 0)

  await openSaved(s, 8, { fetch: async () => ({ id: 8 }), alive: () => true, apply: () => { written++ } })
  assert.equal(written, 1)
  assert.equal(s.loads, 1)

  // dropped meanwhile: neither written nor told
  await openSaved(s, 9, { fetch: async () => { throw new Error('late') }, alive: () => false, apply: () => { written++ } })
  assert.equal(written, 1)
  // «opening» is the session's: a page that comes back cannot forget it
  assert.doesNotMatch(read('pages/chat.vue'), /const opening = ref/)
  assert.match(read('pages/chat.vue'), /openSaved\(s, id,/)
})

test('a plan seen elsewhere is the one of the card, and nothing waits any more', async () => {
  const s = freshChatSession()
  await runTurn(s, 'schedule it', deps(async (h) => h.onDone({ ...done, plan: { id: 31, status: 'pending' } })))
  assert.deepEqual(pendingPlans(s.turns), [31])
  planSeen(s, { id: 31, status: 'applied' })
  assert.equal(lastBotTurn(s.turns).plan.status, 'applied')
  assert.deepEqual(pendingPlans(s.turns), [])
  assert.equal(chatWork(s), null)
  assert.match(read('pages/agent-plan.vue'), /planSeen\(chat\.state\.value, p\)/)
  assert.match(read('pages/chat.vue'), /pendingPlans\(turns\.value\)/)
})

test('an answer cut short did arrive: it is not announced as lost', async () => {
  const cut = freshChatSession()
  await runTurn(cut, 'q', deps(async (h) => { h.onText('Twelve rows'); h.onDone({ ...done, truncated: true }) }))
  assert.equal(chatWork(cut).kind, 'partial')
  for (const lang of ['en', 'it', 'fr', 'de', 'es']) assert.match(read(`i18n/locales/${lang}.assist.ts`), / partial: '/, lang)
})

test('the bubble says how the answer begins, in plain words', () => {
  const said = (text) => answerStart([{ role: 'assistant', text, steps: [], streaming: false }])
  assert.equal(said('## **Ricavi** di `cost_to_serve`\n\n- primo\n| a | b |\n|---|---|'), 'Ricavi di cost_to_serve primo')
  assert.ok(said('parola '.repeat(40)).length <= 91)
  assert.match(said('parola '.repeat(40)), /parola…$/)
})

test('on its own the bubble takes no click, and the draft survives a new conversation', () => {
  const pill = read('components/agent/AgentPill.vue')
  assert.match(pill, /\.bubble\.near \{ pointer-events: auto; \}/)
  assert.match(pill, /transform-origin: top right;\n {2}pointer-events: none;/)
  assert.match(read('composables/useChatSession.ts'), /forget \? \{\} : \{[^}]*draft[^}]*\}/)
})
