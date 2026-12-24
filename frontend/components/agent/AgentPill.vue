<script setup lang="ts">
// The Assistant at work while one is on another page (composables/useChatSession.ts): a ring in
// the bar while it answers; a tick, a question mark or a warning when it has ended, until the
// conversation is opened. Its words are in the bubble below it, at the pointer, at the focus, and
// by itself for a moment when the answer ends. It is not there on the Assistant page, nor when
// there is nothing to say.
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Sparkles } from 'lucide-vue-next'
import { answerStart, chatWork, lastBotTurn, phaseWords } from '~/composables/chatSession'
import { useChatSession } from '~/composables/useChatSession'
import { pageGoing } from '~/composables/pageGoing'

const SHOWN_MS = 3500
const { t } = useI18n()
const route = useRoute()
const session = useChatSession()

const away = computed(() => (pageGoing.value ?? route.path) !== '/chat')
const work = computed(() => (away.value ? chatWork(session.state.value) : null))
const kind = computed(() => work.value?.kind)

const sentence = computed(() => {
  if (kind.value === 'working') {
    const turn = lastBotTurn(session.state.value.turns)
    return turn ? t(...phaseWords(turn)) : t('chatLive.working')
  }
  return kind.value ? t(`chatLive.${kind.value}`) : ''
})
// once it has ended, the bubble says how the answer begins
const begins = computed(() => (kind.value === 'ready' || kind.value === 'partial' ? answerStart(session.state.value.turns) : ''))
const name = computed(() => `${t('chatLive.assistant')}: ${kind.value === 'working' ? t('chatLive.working') : sentence.value}. ${t('chatLive.open')}`)

// the bubble: by the pointer or the focus, and on its own when the answer ends
const near = ref(false)
const told = ref(false)
const said = ref('')
let timer: ReturnType<typeof setTimeout> | undefined
watch(kind, (now, before) => {
  clearTimeout(timer)
  told.value = false
  said.value = ''
  if (!now || now === 'working' || before !== 'working') return
  told.value = true
  said.value = `${t('chatLive.assistant')}: ${sentence.value}`
  timer = setTimeout(() => { told.value = false }, SHOWN_MS)
})
onBeforeUnmount(() => clearTimeout(timer))
const bubble = computed(() => !!kind.value && (near.value || told.value))
function open() {
  near.value = told.value = false
  navigateTo('/chat')
}
</script>

<template>
  <div class="agentpill" :class="{ off: !kind }" @pointerenter="near = true" @pointerleave="near = false" @keydown.esc="near = told = false">
    <span class="sr-only" role="status">{{ said }}</span>
    <Transition name="born" :duration="{ enter: 220, leave: 0 }">
      <button
        v-if="kind"
        type="button"
        class="pill"
        :class="kind"
        :aria-label="name"
        @click="open"
        @focus="near = ($event.target as HTMLElement).matches(':focus-visible')"
        @blur="near = false"
      >
        <svg class="ring" viewBox="0 0 30 30" aria-hidden="true">
          <circle class="track" cx="15" cy="15" r="12" />
          <circle class="arc" cx="15" cy="15" r="12" />
        </svg>
        <Sparkles v-if="kind === 'working'" :size="13" aria-hidden="true" />
        <svg v-else class="sign" viewBox="0 0 16 16" aria-hidden="true">
          <path v-if="kind === 'ready'" d="M3.5 8.5l3 3 6-7" />
          <path v-else-if="kind === 'waiting'" d="M5.6 5.6a2.5 2.5 0 1 1 3.4 2.6c-.7.4-1 .8-1 1.7M8 12.6v.1" />
          <path v-else d="M8 3.5v5.5M8 12.4v.1" />
        </svg>
      </button>
    </Transition>
    <Transition name="bubble">
      <!-- for the eye: the button's name says the same -->
      <!-- on its own it takes no click: it would steal the one aimed at the page under it -->
      <div v-if="bubble" class="bubble" :class="{ near }" aria-hidden="true" @click="open">
        <span class="who">{{ t('chatLive.assistant') }}</span>
        <span v-if="work?.question" class="asked">{{ work.question }}</span>
        <span class="now">
          <Transition name="phase" mode="out-in"><span :key="sentence">{{ sentence }}</span></Transition>
        </span>
        <span v-if="begins" class="begins">{{ begins }}</span>
      </div>
    </Transition>
  </div>
</template>

<style scoped>
.agentpill { position: relative; display: flex; flex: none; }
/* nothing to say: only the announcer is there, and it takes no place in the bar */
.agentpill.off { position: absolute; }
.pill {
  position: relative; display: grid; place-items: center; width: 30px; height: 30px; min-height: 0; padding: 0;
  border: 0; border-radius: 999px; background: var(--panel-2); color: var(--accent-hi); box-shadow: none;
}
.pill:hover { background: var(--bg-soft); box-shadow: none; }
.pill.ready { color: var(--accent-2); }
.pill.waiting, .pill.partial { color: var(--warning); }
.pill.failed { color: var(--danger); }
.ring { position: absolute; inset: 0; width: 30px; height: 30px; transform: rotate(-90deg); fill: none; }
.ring circle { stroke-width: 2; }
.track { stroke: var(--border); }
/* 2π·12 ≈ 75.4: a quarter turning while it works, the whole circle closing when it has ended */
.arc { stroke: currentColor; stroke-linecap: round; stroke-dasharray: 75.4; stroke-dashoffset: 0; transition: stroke-dashoffset 0.3s var(--ease-out); }
.working .arc { stroke-dashoffset: 54; }
.working .ring { animation: pill-turn 1s linear infinite; }
@keyframes pill-turn { from { transform: rotate(-90deg); } to { transform: rotate(270deg); } }
.sign { width: 14px; height: 14px; fill: none; stroke: currentColor; stroke-width: 2; stroke-linecap: round; stroke-linejoin: round; }
.sign path { stroke-dasharray: 20; }
.bubble {
  position: absolute; top: calc(100% + 8px); right: -4px; z-index: 40; display: flex; flex-direction: column; gap: 2px;
  width: max-content; max-width: min(300px, 80vw); padding: 8px 12px; border: 1px solid var(--border); border-radius: var(--radius);
  background: var(--panel); color: var(--text); box-shadow: 0 8px 24px rgb(0 0 0 / 0.25); cursor: pointer; transform-origin: top right;
  pointer-events: none;
}
.bubble.near { pointer-events: auto; }
/* the gap under the pill is part of it, or the pointer on its way down would close it */
.bubble::before { content: ''; position: absolute; right: 0; left: 0; bottom: 100%; height: 9px; }
.begins { display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; line-clamp: 2; overflow: hidden; max-width: 274px; font-size: 12px; color: var(--muted); }
.who { font-size: 11px; font-weight: 600; color: var(--muted); }
.asked { overflow: hidden; font-size: 12px; color: var(--muted); white-space: nowrap; text-overflow: ellipsis; max-width: 274px; }
.now { display: block; overflow: hidden; font-size: 12.5px; font-weight: 500; }
.now > span { display: block; }
.born-enter-active { transition: opacity 0.22s var(--ease-out), transform 0.22s var(--ease-out); }
.born-enter-from { opacity: 0; transform: scale(0.9); }
.bubble-enter-active { transition: opacity 0.16s var(--ease-out), transform 0.16s var(--ease-out); }
.bubble-leave-active, .bubble-leave-active.near { transition: opacity 0.12s ease-out; pointer-events: none; }
.bubble-enter-from { opacity: 0; transform: scale(0.96); }
.bubble-leave-to { opacity: 0; }
.phase-enter-active, .phase-leave-active { transition: opacity 0.16s ease, transform 0.16s ease; }
.phase-enter-from { opacity: 0; transform: translateY(6px); }
.phase-leave-to { opacity: 0; transform: translateY(-6px); }
.ready .sign path { animation: pill-draw 0.3s var(--ease-out) 0.12s backwards; }
@keyframes pill-draw { from { stroke-dashoffset: 20; } }
@media (prefers-reduced-motion: reduce) {
  .working .ring, .ready .sign path { animation: none; }
  .arc { transition: none; }
  .born-enter-from, .bubble-enter-from { transform: none; }
  .phase-enter-active, .phase-leave-active { transition: none; }
}
</style>
