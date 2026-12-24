// The one Assistant conversation of this tab (composables/chatSession.ts), and the answer being
// written into it. The page only shows it: leaving the page does not stop the answer, coming back
// finds it all. It is one person's: signing out or changing user stops the stream and empties it
// (useAuth's forgetPerUserCaches).
import { freshChatSession, runTurn, type ChatSession, type TurnDeps } from './chatSession'

const KEY = 'chat_session'
let controller: AbortController | null = null
// one more each time the conversation is dropped: what belonged to the one before writes no more
let epoch = 0

// a reload would still cut the answer: the browser asks first
const keep = (e: BeforeUnloadEvent) => { e.preventDefault(); e.returnValue = '' }
const guard = (on: boolean) => {
  if (!import.meta.client) return
  if (on) window.addEventListener('beforeunload', keep)
  else window.removeEventListener('beforeunload', keep)
}

const useChatState = () => useState<ChatSession>(KEY, freshChatSession)

/** Stops the answer and empties the conversation (a new one, a sign-out, another person). */
export function resetChatSession(forget = true) {
  const state = useChatState()
  epoch++
  controller?.abort()
  controller = null
  guard(false)
  const { model, engine, status, chats, watching, focus, draft } = state.value
  // a new conversation of the same person keeps what was chosen and what was being written;
  // another person keeps nothing
  Object.assign(state.value, freshChatSession(), forget ? {} : { model, engine, status, chats, watching, focus, draft })
}

export function useChatSession() {
  const state = useChatState()

  async function ask(message: string, deps: Pick<TurnDeps, 'dsName' | 'errorText' | 'truncated'> & {
    chat: (handlers: Parameters<TurnDeps['chat']>[0], signal: AbortSignal) => Promise<void>
  }): Promise<boolean> {
    const mine = epoch
    const own = (controller = new AbortController())
    guard(true)
    try {
      await runTurn(state.value, message, { ...deps, chat: (h) => deps.chat(h, own.signal), alive: () => mine === epoch })
    } finally {
      if (mine === epoch) { controller = null; guard(false) }
    }
    return mine === epoch
  }

  /** Asked before an await, answers after it: is this still the same conversation of the same person? */
  const same = () => {
    const mine = epoch
    return () => mine === epoch
  }

  return { state, ask, same, stop: () => controller?.abort() }
}
