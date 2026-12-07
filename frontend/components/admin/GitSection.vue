<script setup lang="ts">
// Git (Admin panel): the installation is linked to a repository and every publication of a
// flow becomes a commit there (docs/specs/flow-git.md). At the top the state (last commit,
// commits waiting, last error); below the repository. The token is written and not read back.
// The observer sees the state and touches nothing.
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { CheckCircle2, GitBranch, LoaderCircle, RotateCcw, Send, TriangleAlert, Upload, XCircle } from 'lucide-vue-next'
import { errMessage } from '~/composables/useApi'
import { useFormat } from '~/composables/useFormat'
import { useAdminGit } from '~/composables/useAdminGit'
import {
  adminGitBody, adminGitCanRetry, adminGitDirty, adminGitDraftFrom, adminGitFacts, adminGitNeedsHttps,
  adminGitPolls, type AdminGitCheck, type AdminGitState,
} from '~/composables/adminGitForm'

const props = defineProps<{ canWrite: boolean }>()
const emit = defineEmits<{ (e: 'state', isOn: boolean): void }>()

const { t } = useI18n()
const { confirmAction } = useConfirm()
const fmt = useFormat()
const api = useAdminGit()
const toast = useToast()

const state = ref<AdminGitState | null>(null)
const error = ref('')
const saving = ref(false)
const checking = ref(false)
const working = ref(false)
const check = ref<AdminGitCheck | null>(null)
const draft = ref(adminGitDraftFrom(null))
const root = ref<HTMLElement | null>(null)

function take(s: AdminGitState) {
  state.value = s
  emit('state', s.enabled)
}

async function load(quiet = false) {
  try {
    const s = await api.get()
    // the form fills only the first time: the periodic update must not delete what is being written
    if (!state.value) draft.value = adminGitDraftFrom(s)
    take(s)
    error.value = ''
  } catch (e) {
    if (!quiet) error.value = errMessage(e)
  }
}

// while commits wait the state is read again every 10 s; not when the section is hidden
let timer: ReturnType<typeof setInterval> | undefined
function tick() {
  if (document.hidden || !root.value || root.value.offsetParent === null) return
  if (adminGitPolls(state.value)) load(true)
}
onMounted(() => {
  load()
  timer = setInterval(tick, 10_000)
})
onBeforeUnmount(() => clearInterval(timer))

const editable = computed(() => props.canWrite)
const dirty = computed(() => adminGitDirty(draft.value, state.value))
const facts = computed(() => adminGitFacts(state.value))
const retryable = computed(() => adminGitCanRetry(state.value))
const needsHttps = computed(() => !!state.value && adminGitNeedsHttps(draft.value.url, state.value.allow_http))
const canCheck = computed(() => !!draft.value.url.trim() && (!!state.value?.token_set || !!draft.value.token.trim()))

async function save() {
  saving.value = true
  try {
    const s = await api.save(adminGitBody(draft.value))
    draft.value = adminGitDraftFrom(s)
    take(s)
    check.value = null
    toast.success(t('adminGit.saved'))
  } catch (e) {
    toast.error(errMessage(e))
  } finally {
    saving.value = false
  }
}

async function runCheck() {
  checking.value = true
  check.value = null
  try {
    check.value = await api.check(adminGitBody(draft.value))
  } catch (e) {
    check.value = { ok: false, detail: errMessage(e) }
  } finally {
    checking.value = false
  }
}

async function writeAll() {
  if (!(await confirmAction(t('adminGit.confirmWriteAll'), 'overwrite'))) return
  working.value = true
  try {
    take(await api.writeAll())
    toast.success(t('adminGit.writeAllQueued'))
  } catch (e) {
    toast.error(errMessage(e))
  } finally {
    working.value = false
  }
}

async function retry() {
  working.value = true
  try {
    take(await api.retry())
  } catch (e) {
    toast.error(errMessage(e))
  } finally {
    working.value = false
  }
}

const tone = computed<'off' | 'ok' | 'error' | 'waiting'>(() => {
  const s = state.value
  if (!s || !s.enabled) return 'off'
  if (s.last_error) return 'error'
  return s.waiting > 0 ? 'waiting' : 'ok'
})
</script>

<template>
  <div ref="root" class="wrap">
    <div class="card">
      <h4>
        <GitBranch :size="14" /> {{ $t('adminGit.title') }}
        <HelpMark path="integrations/git" :label="$t('adminGit.helpLabel')">{{ $t('adminGit.help') }}</HelpMark>
      </h4>
      <p class="hint muted small">{{ $t('adminGit.lead') }}</p>
      <p v-if="error" class="page-error" role="alert">{{ error }}</p>

      <template v-if="state">
        <div class="state" :class="tone" role="status">
          <component :is="tone === 'ok' ? CheckCircle2 : tone === 'error' ? XCircle : TriangleAlert" :size="15" />
          <span>{{ !state.enabled ? $t('adminGit.stateOff') : tone === 'error' ? $t('adminGit.stateError') : tone === 'waiting' ? $t('adminGit.stateWaiting') : $t('adminGit.stateOk') }}</span>
        </div>
        <dl class="numbers">
          <div>
            <dt>{{ $t('adminGit.lastCommit') }}</dt>
            <dd v-if="facts.hash"><code>{{ facts.hash }}</code> <small>{{ fmt.dateTime(facts.commitAt) }}</small></dd>
            <dd v-else>{{ $t('adminGit.none') }}</dd>
          </div>
          <div>
            <dt>{{ $t('adminGit.waiting') }}</dt>
            <dd>
              {{ fmt.count(facts.waiting) }}
              <small v-if="facts.waitingSince">{{ $t('adminGit.since', { when: fmt.dateTime(facts.waitingSince) }) }}</small>
            </dd>
          </div>
        </dl>
        <p v-if="facts.error" class="last-error">
          {{ $t('adminGit.lastError', { when: fmt.dateTime(facts.errorAt) }) }} <code>{{ facts.error }}</code>
          <span v-if="facts.nextTry">{{ $t('adminGit.nextTry', { when: fmt.dateTime(facts.nextTry) }) }}</span>
        </p>
        <p v-else-if="facts.nextTry" class="last-error">{{ $t('adminGit.nextTry', { when: fmt.dateTime(facts.nextTry) }) }}</p>
        <div v-if="editable && (retryable || state.enabled)" class="actions">
          <button v-if="retryable" type="button" :disabled="working" @click="retry">
            <LoaderCircle v-if="working" :size="13" class="spin" /><RotateCcw v-else :size="13" /> {{ $t('adminGit.retry') }}
          </button>
          <button v-if="state.enabled" type="button" :disabled="working || dirty" :title="dirty ? $t('adminGit.saveFirst') : ''" @click="writeAll">
            <Upload :size="13" /> {{ $t('adminGit.writeAll') }}
          </button>
        </div>
      </template>
    </div>

    <form v-if="state" class="card" @submit.prevent="save">
      <h4>{{ $t('adminGit.repoTitle') }}</h4>
      <p class="hint muted small">{{ $t('adminGit.contents') }}</p>
      <p class="hint muted small">{{ $t('adminGit.notContents') }}</p>

      <label class="tick">
        <input v-model="draft.enabled" type="checkbox" role="switch" :disabled="!editable || saving" />
        <span>{{ $t('adminGit.enabled') }}</span>
      </label>

      <div class="fields">
        <label class="field largo">
          <span>{{ $t('adminGit.url') }}</span>
          <input v-model="draft.url" type="url" autocomplete="off" placeholder="https://git.example.com/team/flows.git" :disabled="!editable || saving" />
          <small v-if="!state.allow_http">{{ $t('adminGit.httpsOnly') }}</small>
        </label>
        <p v-if="needsHttps" class="notice largo" role="note"><TriangleAlert :size="13" /> {{ $t('adminGit.httpsOnly') }}</p>
        <label class="field">
          <span>{{ $t('adminGit.branch') }}</span>
          <input v-model="draft.branch" type="text" autocomplete="off" placeholder="main" :disabled="!editable || saving" />
        </label>
        <label class="field">
          <span>{{ $t('adminGit.folder') }}</span>
          <input v-model="draft.folder" type="text" autocomplete="off" placeholder="tabularia" :disabled="!editable || saving" />
          <small>{{ $t('adminGit.folderHint') }}</small>
        </label>
        <label class="field">
          <span>{{ $t('adminGit.username') }}</span>
          <input v-model="draft.username" type="text" autocomplete="off" placeholder="git" :disabled="!editable || saving" />
          <small>{{ $t('adminGit.usernameHint') }}</small>
        </label>
        <label class="field">
          <span>{{ $t('adminGit.token') }}</span>
          <input
            v-model="draft.token"
            type="password"
            autocomplete="new-password"
            :placeholder="state.token_set ? $t('adminGit.tokenSet') : ''"
            :disabled="!editable || saving"
          />
          <small>{{ state.token_set ? $t('adminGit.tokenSetHint') : $t('adminGit.tokenHint') }}</small>
        </label>
      </div>

      <div v-if="editable" class="actions">
        <button type="submit" class="primary" :disabled="saving || !dirty">
          <LoaderCircle v-if="saving" :size="13" class="spin" /> {{ $t('adminGit.save') }}
        </button>
        <button type="button" :disabled="checking || saving || !canCheck" @click="runCheck">
          <LoaderCircle v-if="checking" :size="13" class="spin" /><Send v-else :size="13" /> {{ $t('adminGit.check') }}
        </button>
      </div>
      <p v-if="check" class="outcome" :class="check.ok ? 'ok' : 'ko'" role="status">
        <component :is="check.ok ? CheckCircle2 : XCircle" :size="14" />
        <span>{{ check.detail }}</span>
      </p>
      <p v-if="!editable" class="note">{{ $t('adminGit.readOnly') }}</p>
    </form>
  </div>
</template>

<style scoped>
.wrap { display: flex; flex-direction: column; gap: 14px; }
.card { display: flex; flex-direction: column; gap: 10px; padding: 16px; background: var(--panel); border: 1px solid var(--border); border-radius: var(--radius); }
.card h4 { margin: 0; display: inline-flex; align-items: center; gap: 7px; }
.hint { margin: 0; line-height: 1.5; }
.small { font-size: 12px; }
.page-error { color: var(--danger); font-size: 13px; margin: 0; }
.note { margin: 0; font-size: 12.5px; padding: 8px 10px; border-radius: var(--radius-control); background: var(--bg-soft); border: 1px solid var(--border); }

.state { display: flex; align-items: center; gap: 8px; padding: 10px 12px; border-radius: var(--radius-control); border: 1px solid var(--border); background: var(--bg-soft); font-size: 13px; }
.state span { flex: 1; }
.state.ok { border-color: color-mix(in srgb, var(--accent-2) 45%, var(--border)); }
.state.ok svg { color: var(--accent-2); }
.state.error { border-color: color-mix(in srgb, var(--danger) 50%, var(--border)); }
.state.error svg { color: var(--danger); }
.state.waiting svg { color: var(--warning); }

.numbers { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; margin: 0; }
.numbers div { padding: 8px 10px; border-radius: var(--radius-control); border: 1px solid var(--border-soft); }
.numbers dt { font-size: 11px; color: var(--muted); text-transform: uppercase; letter-spacing: 0.04em; }
.numbers dd { margin: 2px 0 0; font-size: 14px; font-variant-numeric: tabular-nums; }
.numbers small { color: var(--muted); font-size: 11.5px; }
.last-error { margin: 0; font-size: 12px; color: var(--muted); }
.last-error code, .outcome code { display: block; margin-top: 4px; font-size: 11.5px; white-space: pre-wrap; overflow-wrap: anywhere; color: var(--text); }
.last-error span { display: block; margin-top: 4px; }

.fields { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px 14px; }
.field { display: flex; flex-direction: column; gap: 4px; font-size: 12px; color: var(--muted); min-width: 0; }
.largo { grid-column: 1 / -1; }
.field small { font-size: 11.5px; line-height: 1.45; }
.tick { display: inline-flex; align-items: center; gap: 8px; font-size: 13px; }
.notice { margin: 0; display: flex; gap: 6px; align-items: flex-start; font-size: 12.5px; color: var(--danger); }
.actions { display: flex; gap: 8px; flex-wrap: wrap; }
.outcome { margin: 0; display: flex; gap: 8px; align-items: flex-start; font-size: 13px; overflow-wrap: anywhere; }
.outcome.ok svg { color: var(--accent-2); }
.outcome.ko svg { color: var(--danger); }

@media (max-width: 720px) {
  .fields, .numbers { grid-template-columns: 1fr; }
}
</style>
