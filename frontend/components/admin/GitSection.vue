<script setup lang="ts">
// Git (Admin panel): the installation is linked to a repository and either writes every
// publication of a flow there as a commit (docs/specs/flow-git.md) or follows a branch, whose
// files are published here and are read-only (docs/specs/flow-git-follow.md). At the top the
// state; in «Follow» also the webhook, the files, the references to match and the map; below
// the repository. The token is written and not read back. The observer sees and touches nothing.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import EngineReplacedNote from '~/components/EngineReplacedNote.vue'
import { useI18n } from 'vue-i18n'
import { CheckCircle2, Clock, Copy, GitBranch, KeyRound, LoaderCircle, RefreshCw, RotateCcw, Send, TriangleAlert, Upload, XCircle } from 'lucide-vue-next'
import { errMessage } from '~/composables/useApi'
import { copyText } from '~/composables/useCopyText'
import { useFormat } from '~/composables/useFormat'
import { useAdminGit } from '~/composables/useAdminGit'
import {
  adminGitBody, adminGitCanCheck, adminGitCanRetry, adminGitDirty, adminGitDraftFrom, adminGitFacts, adminGitFileTone,
  adminGitFolderLabel, adminGitFollowFacts, adminGitFollowing, adminGitMapBody, adminGitNeedsHttps,
  adminGitPolls, adminGitRefKey, adminGitSaveEffects, adminGitShortHash, adminGitSkipKey, adminGitStuck, adminGitStuckKindKey, adminGitWebhookUrl, type AdminGitCheck, type AdminGitFollow,
  type AdminGitMissing, type AdminGitState,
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
const follow = ref<AdminGitFollow | null>(null)
const secret = ref('') // a new webhook secret, shown once and kept only until this section is left
const secretBusy = ref(false)
const syncing = ref(false)
const mapping = ref('') // the key of the reference being saved

// A read that started before a write (save, retry, skip…) can arrive after it with the older state:
// a write bumps the generation when it starts and when its answer is taken, and a read whose
// generation is no longer the current one is dropped.
let stateGeneration = 0
function writeStarted() { stateGeneration++ }

function take(s: AdminGitState) {
  stateGeneration++
  state.value = s
  emit('state', s.enabled)
}

async function load(quiet = false) {
  const generation = stateGeneration
  try {
    const s = await api.get()
    if (generation !== stateGeneration) return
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
  if (following.value) loadFollow(true)
}
onMounted(() => {
  load()
  timer = setInterval(tick, 10_000)
})
// the checks a moment after a change of the map: kept so that leaving the section cancels them
const later = new Set<ReturnType<typeof setTimeout>>()
function afterAWhile(fn: () => void, ms: number) {
  const id = setTimeout(() => { later.delete(id); fn() }, ms)
  later.add(id)
}
onBeforeUnmount(() => {
  clearInterval(timer)
  for (const id of later) clearTimeout(id)
  later.clear()
})

const following = computed(() => adminGitFollowing(state.value))
const followFacts = computed(() => adminGitFollowFacts(state.value))
const webhookUrl = computed(() => (import.meta.client
  ? adminGitWebhookUrl(useRuntimeConfig().public.apiBase as string, window.location.origin) : ''))

async function loadFollow(quiet = false) {
  try {
    follow.value = await api.follow()
  } catch (e) {
    if (!quiet) toast.error(errMessage(e))
  }
}
watch(following, (on) => { if (on) loadFollow(); else follow.value = null }, { immediate: true })

async function copy(text: string) {
  if (await copyText(text)) toast.success(t('adminGit.copied'))
  else toast.error(t('adminGit.copyFailed'))
}

async function newSecret() {
  if (state.value?.webhook_secret_set && !(await confirmAction(t('adminGit.confirmNewSecret'), 'rotate'))) return
  secretBusy.value = true
  try {
    secret.value = (await api.webhookSecret()).secret
    await load(true)
  } catch (e) {
    toast.error(errMessage(e))
  } finally {
    secretBusy.value = false
  }
}

async function syncNow() {
  syncing.value = true
  try {
    writeStarted()
    take(await api.sync())
    await loadFollow(true)
  } catch (e) {
    toast.error(errMessage(e))
  } finally {
    syncing.value = false
  }
}

async function pick(ref_: AdminGitMissing, ev: Event) {
  const el = ev.target as HTMLSelectElement
  const id = el.value ? Number(el.value) : null
  mapping.value = adminGitRefKey(ref_)
  try {
    await api.map(adminGitMapBody(ref_, id))
    await loadFollow(true)
    // the loop tries again within seconds: the files' state is read again soon
    afterAWhile(() => { loadFollow(true); load(true) }, 6_000)
  } catch (e) {
    toast.error(errMessage(e))
    el.value = ''
  } finally {
    mapping.value = ''
  }
}

async function unmap(m: AdminGitFollow['map'][number]) {
  mapping.value = adminGitRefKey(m)
  try {
    await api.map(adminGitMapBody(m, null))
    await loadFollow(true)
    afterAWhile(() => { loadFollow(true); load(true) }, 6_000)
  } catch (e) {
    toast.error(errMessage(e))
  } finally {
    mapping.value = ''
  }
}

const editable = computed(() => props.canWrite)
const dirty = computed(() => adminGitDirty(draft.value, state.value))
const facts = computed(() => adminGitFacts(state.value))
const retryable = computed(() => adminGitCanRetry(state.value))
const stuck = computed(() => adminGitStuck(state.value))
function stuckKind(kind: string): string {
  const key = adminGitStuckKindKey(kind)
  return key ? t(key) : kind
}
const needsHttps = computed(() => !!state.value && adminGitNeedsHttps(draft.value.url, state.value.allow_http))
const canCheck = computed(() => adminGitCanCheck(draft.value, state.value))

async function save() {
  // what the change does to the flows is said before it is done
  const effects = adminGitSaveEffects(draft.value, state.value)
  if (effects.length) {
    const ask = effects.map((k) => (k === 'moveWrite' && (state.value?.waiting ?? 0) > 0
      ? `${t('adminGit.confirm.moveWrite')} ${t('adminGit.confirm.moveWriteDropped', { count: state.value!.waiting })}`
      : t(`adminGit.confirm.${k}`))).join(' ')
    const writes = effects.includes('startWrite') || effects.includes('moveWrite')
    if (!(await confirmAction(ask, effects.includes('stopWrite') && effects.length === 1 ? 'disable' : writes || effects.includes('enterFollow') ? 'replace' : 'confirm', writes ? { destructive: true } : {}))) return
  }
  saving.value = true
  writeStarted()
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
  if (!(await confirmAction(t('adminGit.confirmWriteAll'), 'replace'))) return
  working.value = true
  writeStarted()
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
  writeStarted()
  try {
    take(await api.retry())
  } catch (e) {
    toast.error(errMessage(e))
  } finally {
    working.value = false
  }
}

async function skipStuck() {
  if (!(await confirmAction(t(adminGitSkipKey(stuck.value?.kind ?? '')), 'confirm', { destructive: true }))) return
  working.value = true
  writeStarted()
  try {
    take(await api.skip())
    toast.success(t('adminGit.skipped'))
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
  if (adminGitFollowing(s)) return (s.files_waiting ?? 0) > 0 ? 'waiting' : 'ok'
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
      <p class="hint muted small">{{ following ? $t('adminGit.leadFollow') : $t('adminGit.lead') }}</p>
      <p v-if="error" class="page-error" role="alert">{{ error }}</p>

      <template v-if="state">
        <div class="state" :class="tone" role="status">
          <component :is="tone === 'ok' ? CheckCircle2 : tone === 'error' ? XCircle : TriangleAlert" :size="15" />
          <span v-if="following" v-news="tone">{{ tone === 'error' ? $t('adminGit.followStateError') : tone === 'waiting' ? $t('adminGit.followStateWaiting') : $t('adminGit.followStateOk') }}</span>
          <span v-else v-news="`${state.enabled}-${tone}`">{{ !state.enabled ? $t('adminGit.stateOff') : tone === 'error' ? $t('adminGit.stateError') : tone === 'waiting' ? $t('adminGit.stateWaiting') : $t('adminGit.stateOk') }}</span>
        </div>
        <template v-if="following">
          <dl class="numbers">
            <div>
              <dt>{{ $t('adminGit.followCommit') }}</dt>
              <dd v-if="followFacts.hash"><code v-news="followFacts.hash">{{ followFacts.hash }}</code> <small v-if="followFacts.readAt">{{ $t('adminGit.readOn', { when: fmt.dateTime(followFacts.readAt) }) }}</small></dd>
              <dd v-else>{{ $t('adminGit.none') }}</dd>
            </div>
            <div>
              <dt>{{ $t('adminGit.lastCheck') }}</dt>
              <dd v-if="followFacts.checkedAt">{{ fmt.dateTime(followFacts.checkedAt) }}</dd>
              <dd v-else>{{ $t('adminGit.none') }}</dd>
            </div>
            <div>
              <dt>{{ $t('adminGit.filesApplied') }}</dt>
              <dd><span v-news="followFacts.applied">{{ fmt.count(followFacts.applied) }}</span></dd>
            </div>
            <div>
              <dt>{{ $t('adminGit.filesWaiting') }}</dt>
              <dd><span v-news="followFacts.waiting">{{ fmt.count(followFacts.waiting) }}</span></dd>
            </div>
          </dl>
          <p v-if="followFacts.error" class="last-error">
            {{ $t('adminGit.lastError', { when: fmt.dateTime(followFacts.errorAt) }) }} <code>{{ followFacts.error }}</code>
          </p>
          <div v-if="editable" class="actions">
            <button type="button" :disabled="syncing" @click="syncNow">
              <LoaderCircle v-if="syncing" :size="13" class="spin" /><RefreshCw v-else :size="13" /> {{ $t('adminGit.checkNow') }}
            </button>
          </div>
        </template>
        <dl v-else class="numbers">
          <div>
            <dt>{{ $t('adminGit.lastCommit') }}</dt>
            <dd v-if="facts.hash"><code v-news="facts.hash">{{ facts.hash }}</code> <small>{{ fmt.dateTime(facts.commitAt) }}</small></dd>
            <dd v-else>{{ $t('adminGit.none') }}</dd>
          </div>
          <div>
            <dt>{{ $t('adminGit.waiting') }}</dt>
            <dd>
              <span v-news="facts.waiting">{{ fmt.count(facts.waiting) }}</span>
              <small v-if="facts.waitingSince">{{ $t('adminGit.since', { when: fmt.dateTime(facts.waitingSince) }) }}</small>
            </dd>
          </div>
          <div data-testid="git-model-files">
            <dt>{{ $t('adminGit.modelFiles') }}</dt>
            <dd>
              {{ $t('adminGit.modelFilesValue', { n: fmt.count(state.models_published ?? 0) }) }}
              <small v-if="state.models_waiting">{{ $t('adminGit.modelFilesWaiting', { n: fmt.count(state.models_waiting) }) }}</small>
            </dd>
          </div>
        </dl>
        <template v-if="!following">
        <p v-if="facts.error" class="last-error">
          {{ $t('adminGit.lastError', { when: fmt.dateTime(facts.errorAt) }) }} <code>{{ facts.error }}</code>
          <span v-if="facts.nextTry">{{ $t('adminGit.nextTry', { when: fmt.dateTime(facts.nextTry) }) }}</span>
        </p>
        <p v-else-if="facts.nextTry" class="last-error">{{ $t('adminGit.nextTry', { when: fmt.dateTime(facts.nextTry) }) }}</p>
        <div v-if="stuck" class="stuck" role="alert" data-testid="git-stuck">
          <p><TriangleAlert :size="14" aria-hidden="true" /> <strong>{{ $t('adminGit.stuckTitle') }}</strong></p>
          <p class="small">{{ $t('adminGit.stuckWhat', { path: stuck.path, kind: stuckKind(stuck.kind), attempts: stuck.attempts }) }}</p>
          <p v-if="stuck.last_error && stuck.last_error !== facts.error" class="last-error"><code>{{ stuck.last_error }}</code></p>
          <div v-if="editable" class="actions">
            <button type="button" :disabled="working" @click="retry"><LoaderCircle v-if="working" :size="13" class="spin" /><RotateCcw v-else :size="13" /> {{ $t('adminGit.retry') }}</button>
            <button type="button" class="danger" :disabled="working" data-testid="git-skip" @click="skipStuck"><XCircle :size="13" aria-hidden="true" /> {{ $t('adminGit.skip') }}</button>
          </div>
        </div>
        <div v-if="editable && ((retryable && !stuck) || state.enabled)" class="actions">
          <button v-if="retryable && !stuck" type="button" :disabled="working" @click="retry">
            <LoaderCircle v-if="working" :size="13" class="spin" /><RotateCcw v-else :size="13" /> {{ $t('adminGit.retry') }}
          </button>
          <button v-if="state.enabled" type="button" :disabled="working || dirty" :title="dirty ? $t('adminGit.saveFirst') : ''" @click="writeAll">
            <Upload :size="13" /> {{ $t('adminGit.writeAll') }}
          </button>
        </div>
        </template>
      </template>
    </div>

    <template v-if="state && following">
      <section class="card" aria-labelledby="git-webhook">
        <h4 id="git-webhook"><KeyRound :size="14" /> {{ $t('adminGit.webhookTitle') }}</h4>
        <p class="hint muted small">{{ $t('adminGit.webhookLead') }}</p>
        <div class="copyrow">
          <label class="field largo">
            <span>{{ $t('adminGit.webhookUrl') }}</span>
            <span class="inline">
              <input type="text" readonly :value="webhookUrl" @focus="($event.target as HTMLInputElement).select()" />
              <button type="button" @click="copy(webhookUrl)"><Copy :size="13" /> {{ $t('adminGit.copy') }}</button>
            </span>
          </label>
        </div>
        <p class="hint muted small">{{ $t('adminGit.webhookHow') }}</p>
        <p class="hint muted small">{{ state.webhook_secret_set ? $t('adminGit.secretIsSet') : $t('adminGit.secretNotSet') }}</p>
        <div v-if="secret" class="copyrow" role="status">
          <label class="field largo">
            <span>{{ $t('adminGit.secretLabel') }}</span>
            <span class="inline">
              <input type="text" readonly :value="secret" autocomplete="off" @focus="($event.target as HTMLInputElement).select()" />
              <button type="button" @click="copy(secret)"><Copy :size="13" /> {{ $t('adminGit.copy') }}</button>
            </span>
            <small>{{ $t('adminGit.secretOnce') }}</small>
          </label>
        </div>
        <div v-if="editable" class="actions">
          <button type="button" :disabled="secretBusy" @click="newSecret">
            <LoaderCircle v-if="secretBusy" :size="13" class="spin" /><KeyRound v-else :size="13" />
            {{ state.webhook_secret_set ? $t('adminGit.newSecret') : $t('adminGit.generateSecret') }}
          </button>
        </div>
      </section>

      <section v-if="follow && follow.missing.length" class="card" aria-labelledby="git-missing">
        <h4 id="git-missing"><TriangleAlert :size="14" /> {{ $t('adminGit.missingTitle') }}</h4>
        <p class="hint muted small">{{ $t('adminGit.missingLead') }}</p>
        <ul class="plain">
          <li v-for="m in follow.missing" :key="adminGitRefKey(m)" class="refrow">
            <div class="refwho">
              <span class="kind">{{ $t(`adminGit.kind.${m.kind}`, m.kind) }}</span>
              <strong>{{ m.name }}</strong>
              <small class="muted">{{ $t('adminGit.inFolder', { folder: adminGitFolderLabel(m.folder) }) }}<template v-if="m.type"> · {{ m.type }}</template></small>
              <small v-if="m.note" class="muted">{{ m.note }}</small>
              <small class="muted">{{ $t('adminGit.usedBy', { files: m.files.join(', ') }) }}</small>
            </div>
            <label class="field refpick">
              <span>{{ $t('adminGit.matchTo') }}</span>
              <select :disabled="!editable || mapping === adminGitRefKey(m)" :aria-label="$t('adminGit.matchFor', { name: m.name })" @change="pick(m, $event)">
                <option value="">{{ m.candidates.length ? $t('adminGit.chooseOne') : $t('adminGit.noCandidates') }}</option>
                <option v-for="c in m.candidates" :key="c.id" :value="c.id">{{ c.name }} ({{ adminGitFolderLabel(c.folder) }})</option>
              </select>
            </label>
          </li>
        </ul>
      </section>

      <section v-if="follow && follow.map.length" class="card" aria-labelledby="git-map">
        <h4 id="git-map">{{ $t('adminGit.mapTitle') }}</h4>
        <p class="hint muted small">{{ $t('adminGit.mapLead') }}</p>
        <ul class="plain">
          <li v-for="m in follow.map" :key="adminGitRefKey(m)" class="refrow">
            <div class="refwho">
              <span class="kind">{{ $t(`adminGit.kind.${m.kind}`, m.kind) }}</span>
              <span>
                <strong>{{ m.name }}</strong> <small class="muted">({{ adminGitFolderLabel(m.folder) }})</small>
                {{ $t('adminGit.standsFor') }}
                <strong>{{ m.target_name ?? $t('adminGit.targetGone') }}</strong> <small v-if="m.target_name" class="muted">({{ adminGitFolderLabel(m.target_folder) }})</small>
              </span>
            </div>
            <button v-if="editable" type="button" :disabled="mapping === adminGitRefKey(m)" @click="unmap(m)">{{ $t('adminGit.remove') }}</button>
          </li>
        </ul>
      </section>

      <section class="card" aria-labelledby="git-files">
        <h4 id="git-files">{{ $t('adminGit.filesTitle') }} <span v-if="follow" class="muted">({{ follow.files.length }})</span></h4>
        <p v-if="follow && !follow.files.length" class="hint muted small">{{ $t('adminGit.filesEmpty') }}</p>
        <div v-else-if="follow" class="tablewrap">
          <table class="files">
            <caption class="sr-only">{{ $t('adminGit.filesTitle') }}</caption>
            <thead>
              <tr><th scope="col">{{ $t('adminGit.colPath') }}</th><th scope="col">{{ $t('adminGit.colFlow') }}</th><th scope="col">{{ $t('adminGit.colCommit') }}</th><th scope="col">{{ $t('adminGit.colState') }}</th></tr>
            </thead>
            <tbody>
              <tr v-for="f in follow.files" :key="f.path">
                <td><code>{{ f.path }}</code></td>
                <td>
                  <NuxtLink v-if="f.flow_id !== null" :to="`/editor?flow=${f.flow_id}`">{{ f.flow_name || `#${f.flow_id}` }}</NuxtLink>
                  <span v-else class="muted">—</span>
                </td>
                <td>
                  <code v-if="f.commit">{{ adminGitShortHash(f.commit) }}</code>
                  <span v-else class="muted">—</span>
                </td>
                <td>
                  <span class="chip" :class="adminGitFileTone(f.state).tone">
                    <CheckCircle2 v-if="f.state === 'applied'" :size="12" aria-hidden="true" />
                    <XCircle v-else-if="f.state === 'error'" :size="12" aria-hidden="true" />
                    <Clock v-else :size="12" aria-hidden="true" />
                    {{ $t(`adminGit.file.${adminGitFileTone(f.state).key}`) }}
                  </span>
                  <small v-if="f.error" class="ferr">{{ f.error }}</small>
                  <EngineReplacedNote :engines="f.engines" />
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>
    </template>

    <form v-if="state" class="card" @submit.prevent="save">
      <h4>{{ $t('adminGit.repoTitle') }}</h4>
      <fieldset class="modes" :disabled="!editable || saving">
        <legend>{{ $t('adminGit.modeLabel') }}</legend>
        <label class="tick">
          <input v-model="draft.mode" type="radio" name="git-mode" value="write" />
          <span>{{ $t('adminGit.modeWrite') }}</span>
        </label>
        <label class="tick">
          <input v-model="draft.mode" type="radio" name="git-mode" value="follow" />
          <span>{{ $t('adminGit.modeFollow') }}</span>
        </label>
      </fieldset>
      <template v-if="draft.mode === 'follow'">
        <p class="hint muted small">{{ $t('adminGit.followExplain') }}</p>
      </template>
      <template v-else>
        <p class="hint muted small">{{ $t('adminGit.contents') }}</p>
        <p class="hint muted small">{{ $t('adminGit.notContents') }}</p>
        <p class="hint muted small" data-testid="git-write-note">{{ $t('adminGit.writeNote') }}</p>
      </template>

      <label class="tick">
        <input v-model="draft.enabled" type="checkbox" role="switch" :disabled="!editable || saving" />
        <span>{{ draft.mode === 'follow' ? $t('adminGit.enabledFollow') : $t('adminGit.enabled') }}</span>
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
          <small>{{ draft.mode === 'follow' ? $t('adminGit.folderHintFollow') : $t('adminGit.folderHint') }}</small>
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
          <small>{{ state.token_set ? $t('adminGit.tokenSetHint') : draft.mode === 'follow' ? $t('adminGit.tokenHintFollow') : $t('adminGit.tokenHint') }}</small>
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
.stuck { border: 1px solid var(--danger); border-radius: var(--radius); padding: 8px 12px 10px; display: flex; flex-direction: column; gap: 6px; }
.stuck p { margin: 0; display: flex; align-items: center; gap: 6px; }
.outcome { margin: 0; display: flex; gap: 8px; align-items: flex-start; font-size: 13px; overflow-wrap: anywhere; }
.outcome.ok svg { color: var(--accent-2); }
.outcome.ko svg { color: var(--danger); }

.modes { display: flex; flex-direction: column; gap: 6px; margin: 0; padding: 0; border: 0; min-width: 0; }
.modes legend { font-size: 12px; color: var(--muted); padding: 0; margin-bottom: 4px; }
.tick input:focus-visible, .inline input:focus-visible, .refpick select:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
.inline { display: flex; gap: 8px; align-items: center; }
.inline input { flex: 1; min-width: 0; font-family: var(--mono, monospace); font-size: 12.5px; }
.plain { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 8px; }
.refrow { display: flex; gap: 12px; align-items: center; justify-content: space-between; flex-wrap: wrap; padding: 8px 10px; border: 1px solid var(--border-soft); border-radius: var(--radius-control); }
.refwho { display: flex; flex-direction: column; gap: 2px; min-width: 0; font-size: 13px; overflow-wrap: anywhere; }
.kind { font-size: 11px; text-transform: uppercase; letter-spacing: 0.04em; color: var(--muted); }
.refpick { min-width: 220px; }
.tablewrap { overflow-x: auto; }
.files { width: 100%; border-collapse: collapse; font-size: 12.5px; }
.files th { text-align: left; font-size: 11px; text-transform: uppercase; letter-spacing: 0.04em; color: var(--muted); padding: 4px 8px; }
.files td { padding: 6px 8px; border-top: 1px solid var(--border-soft); vertical-align: top; overflow-wrap: anywhere; }
.chip { display: inline-flex; align-items: center; gap: 4px; padding: 1px 8px; border-radius: 999px; border: 1px solid var(--border); font-size: 11.5px; }
.chip.ok svg { color: var(--accent-2); }
.chip.bad { border-color: color-mix(in srgb, var(--danger) 50%, var(--border)); }
.chip.bad svg { color: var(--danger); }
.chip.wait svg { color: var(--warning); }
.ferr { display: block; margin-top: 4px; color: var(--muted); font-size: 11.5px; white-space: pre-wrap; }
.sr-only { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }

@media (max-width: 720px) {
  .fields, .numbers { grid-template-columns: 1fr; }
}
</style>
