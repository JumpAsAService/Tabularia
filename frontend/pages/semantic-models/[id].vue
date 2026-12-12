<script setup lang="ts">
// A semantic model, piece 1 (docs/specs/semantic-models.md): its name and description, whether
// the draft is unpublished, published or edited since, the versions with Restore (into the
// draft, never over what is published) and Publish. The designer comes in a later piece: here
// the draft is read as counts, not edited. Whoever has VIEW on the folder reads, whoever has
// EDIT changes; for anyone else the model does not exist.
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { CircleAlert, Copy, Cuboid, LoaderCircle, Pencil, RotateCcw, Send, Trash2 } from 'lucide-vue-next'
import { errMessage } from '~/composables/useApi'
import { useFolderPaths } from '~/composables/useFolderPaths'
import { useFormat } from '~/composables/useFormat'
import { useTrashDays } from '~/composables/useTrash'
import {
  semanticProblems, semanticStateKey, useSemanticModels,
  type SemanticModelDetail, type SemanticProblem, type SemanticVersionListed,
} from '~/composables/useSemanticModels'
import SkeletonRows from '~/components/ui/SkeletonRows.vue'

const { t } = useI18n()
const { confirmAction } = useConfirm()
const fmtx = useFormat()
const toast = useToast()
const route = useRoute()
const api = useSemanticModels()
const folderPaths = useFolderPaths()
const trashDays = useTrashDays()

const id = Number(route.params.id)
const detail = ref<SemanticModelDetail | null>(null)
const versions = ref<SemanticVersionListed[]>([])
const loading = ref(true)
const loadError = ref('')
const busy = ref(false)
const problems = ref<SemanticProblem[]>([])
const editing = ref(false)
const nameDraft = ref('')
const descriptionDraft = ref('')

const folderPath = computed(() => folderPaths.pathOf(detail.value?.project_id ?? null) ?? '')
const counts = computed(() => {
  const m = detail.value?.model ?? {}
  const n = (k: string) => (Array.isArray(m[k]) ? m[k].length : 0)
  return { tables: n('tables'), attributes: n('attributes'), measures: n('measures'), hierarchies: n('hierarchies') }
})

async function load() {
  loading.value = true
  try {
    detail.value = await api.get(id)
    versions.value = await api.versions(id)
    loadError.value = ''
  } catch (e) {
    loadError.value = errMessage(e)
  } finally {
    loading.value = false
  }
}
onMounted(load)

// a 409 is the model changed meanwhile (a draft saved by someone else, a move): what is shown
// is no longer what is there, so it is read again
function reloadOnConflict(e: any) {
  if ((e?.response?.status ?? e?.statusCode) === 409) void load()
}

function startEdit() {
  if (!detail.value) return
  nameDraft.value = detail.value.name
  descriptionDraft.value = detail.value.description
  editing.value = true
}

async function saveInfo() {
  if (!detail.value || busy.value) return
  busy.value = true
  try {
    // only what changed: a field sent as it was shown would undo a change made meanwhile
    const body: { name?: string, description?: string } = {}
    if (nameDraft.value.trim() !== detail.value.name) body.name = nameDraft.value.trim()
    if (descriptionDraft.value !== detail.value.description) body.description = descriptionDraft.value
    if (body.name !== undefined || body.description !== undefined) detail.value = await api.update(id, body)
    editing.value = false
  } catch (e) {
    toast.error(errMessage(e))
    reloadOnConflict(e)
  } finally {
    busy.value = false
  }
}

async function publish() {
  if (!detail.value || busy.value) return
  busy.value = true
  problems.value = []
  try {
    detail.value = await api.publish(id)
    versions.value = await api.versions(id)
    toast.success(t('semanticModels.published', { name: detail.value.name, version: detail.value.published_version }))
  } catch (e) {
    problems.value = semanticProblems(e)
    toast.error(errMessage(e))
    reloadOnConflict(e)
  } finally {
    busy.value = false
  }
}

async function restore(v: SemanticVersionListed) {
  if (!detail.value || busy.value) return
  if (!(await confirmAction(t('semanticModels.restoreConfirm', { version: v.version }), 'restore'))) return
  busy.value = true
  try {
    detail.value = await api.restore(id, v.version)
    toast.success(t('semanticModels.restored', { version: v.version }))
  } catch (e) {
    toast.error(errMessage(e))
    reloadOnConflict(e)
  } finally {
    busy.value = false
  }
}

async function duplicate() {
  if (!detail.value || busy.value) return
  busy.value = true
  try {
    const copy = await api.duplicate(id)
    navigateTo(`/semantic-models/${copy.id}`)
  } catch (e) {
    toast.error(errMessage(e))
  } finally {
    busy.value = false
  }
}

async function remove() {
  const m = detail.value
  if (!m || busy.value) return
  const ask = t('semanticModels.deleteConfirm', { name: m.name })
  const note = trashDays.value > 0 ? ` ${t('trash.deleteNote', { n: trashDays.value }, trashDays.value)}` : ''
  if (!(await confirmAction(ask + note, 'delete'))) return
  busy.value = true
  try {
    await api.remove(id)
    toast.success(t('semanticModels.deleted', { name: m.name }))
    navigateTo(`/explore?folder=${m.project_id}`)
  } catch (e) {
    toast.error(errMessage(e))
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <AppShell>
    <div class="sm">
      <div class="page-head">
        <h1>
          <Cuboid :size="18" class="kicon" aria-hidden="true" />
          <span class="title">{{ detail?.name ?? $t('semanticModels.title') }}</span>
        </h1>
        <span v-if="folderPath" class="where muted">{{ $t('semanticModels.inFolder', { path: folderPath }) }}</span>
        <div v-if="detail && !editing" class="head-actions">
          <span class="tag" :class="['st', detail.state]" data-state>{{ $t(semanticStateKey(detail.state)) }}</span>
          <button v-if="detail.editable" type="button" class="primary" :disabled="busy" data-publish @click="publish">
            <LoaderCircle v-if="busy" :size="14" class="spin" /><Send v-else :size="14" /> {{ $t('semanticModels.publish') }}
          </button>
          <button v-if="detail.editable" type="button" :disabled="busy" @click="startEdit"><Pencil :size="14" /> {{ $t('semanticModels.rename') }}</button>
          <button v-if="detail.editable" type="button" :disabled="busy" @click="duplicate"><Copy :size="14" /> {{ $t('semanticModels.duplicate') }}</button>
          <button v-if="detail.editable" type="button" class="danger" :disabled="busy" @click="remove"><Trash2 :size="14" /> {{ $t('semanticModels.delete') }}</button>
        </div>
      </div>

      <p v-if="loadError" class="err" role="alert">{{ loadError }}</p>
      <SkeletonRows v-else-if="loading" :rows="4" />

      <template v-else-if="detail">
        <form v-if="editing" class="card" @submit.prevent="saveInfo">
          <label>{{ $t('semanticModels.nameLabel') }}
            <input v-model="nameDraft" type="text" maxlength="120" required>
          </label>
          <label>{{ $t('semanticModels.descriptionLabel') }}
            <textarea v-model="descriptionDraft" rows="3" />
          </label>
          <div class="row">
            <button type="submit" class="primary" :disabled="busy || !nameDraft.trim()">{{ $t('semanticModels.save') }}</button>
            <button type="button" :disabled="busy" @click="editing = false">{{ $t('semanticModels.cancel') }}</button>
          </div>
        </form>

        <div v-else class="work">
          <section class="main">
            <p v-if="!detail.editable" class="note small" role="note">{{ $t('semanticModels.readOnly') }}</p>
            <p v-if="detail.description" class="desc">{{ detail.description }}</p>
            <p v-if="detail.state === 'modified'" class="note small" role="status">
              <CircleAlert :size="14" /> {{ $t('semanticModels.modifiedNote', { version: detail.published_version }) }}
            </p>
            <div v-if="problems.length" class="card" role="alert" data-problems>
              <h2>{{ $t('semanticModels.problemsTitle') }}</h2>
              <ul class="problems">
                <li v-for="(p, i) in problems" :key="i"><code class="mono">{{ p.path }}</code> {{ p.message }}</li>
              </ul>
            </div>
            <section class="card" :aria-label="$t('semanticModels.draftTitle')">
              <h2>{{ $t('semanticModels.draftTitle') }}</h2>
              <dl class="kv">
                <div><dt>{{ $t('semanticModels.tables') }}</dt><dd>{{ counts.tables }}</dd></div>
                <div><dt>{{ $t('semanticModels.attributes') }}</dt><dd>{{ counts.attributes }}</dd></div>
                <div><dt>{{ $t('semanticModels.measures') }}</dt><dd>{{ counts.measures }}</dd></div>
                <div><dt>{{ $t('semanticModels.hierarchies') }}</dt><dd>{{ counts.hierarchies }}</dd></div>
                <div v-if="detail.published_by"><dt>{{ $t('semanticModels.publishedBy') }}</dt><dd>{{ detail.published_by }}</dd></div>
              </dl>
              <p class="muted small">{{ $t('semanticModels.designerLater') }}</p>
            </section>
          </section>

          <aside class="side">
            <section class="card" :aria-label="$t('semanticModels.versionsTitle')">
              <h2>{{ $t('semanticModels.versionsTitle') }}</h2>
              <p v-if="!versions.length" class="muted small">{{ $t('semanticModels.versionsNone') }}</p>
              <ul v-else class="versions">
                <li v-for="v in versions" :key="v.version">
                  <span class="vn">v{{ v.version }}</span>
                  <span class="muted small">{{ fmtx.dateTime(v.created_at) }}<template v-if="v.created_by"> · {{ v.created_by }}</template></span>
                  <span v-if="v.published" class="tag st published">{{ $t('semanticModels.current') }}</span>
                  <button v-if="detail.editable" type="button" class="small-btn" :disabled="busy" @click="restore(v)">
                    <RotateCcw :size="12" /> {{ $t('semanticModels.restore') }}
                  </button>
                </li>
              </ul>
            </section>
          </aside>
        </div>
      </template>
    </div>
  </AppShell>
</template>

<style scoped>
.sm { display: flex; flex-direction: column; gap: 12px; min-height: 0; }
.page-head { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; }
.page-head h1 { flex: 0 1 380px; min-width: 0; display: flex; align-items: center; gap: 8px; }
.kicon { color: var(--violet); flex: none; }
.title { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; min-width: 0; }
.where { font-size: 12.5px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; min-width: 0; flex: 1; }
.head-actions { display: flex; align-items: center; gap: 8px; margin-left: auto; flex-shrink: 0; }
.head-actions button { display: inline-flex; align-items: center; gap: 6px; white-space: nowrap; flex-shrink: 0; }
.tag {
  font-size: 10px; text-transform: uppercase; letter-spacing: 0.04em; padding: 1px 7px; white-space: nowrap;
  border-radius: var(--radius-control); background: var(--panel-2); border: 1px solid var(--border); color: var(--muted);
}
.tag.st.published { color: var(--accent-2); border-color: color-mix(in srgb, var(--accent-2) 45%, var(--border)); }
.tag.st.modified { color: var(--warning); border-color: color-mix(in srgb, var(--warning) 45%, var(--border)); }
.err { color: var(--danger); }
.work { display: grid; grid-template-columns: minmax(0, 1fr) 380px; gap: 16px; align-items: start; }
.main, .side { display: flex; flex-direction: column; gap: 12px; min-width: 0; }
.card { border: 1px solid var(--border-soft); border-radius: var(--radius); padding: 12px 14px; background: var(--panel); display: flex; flex-direction: column; gap: 10px; min-width: 0; }
.card h2 { margin: 0; font-size: 13.5px; }
.card label { display: flex; flex-direction: column; gap: 4px; font-size: 12.5px; }
.row { display: flex; gap: 8px; }
.note { margin: 0; padding: 8px 10px; border-radius: var(--radius-control); background: var(--bg-soft); border: 1px solid var(--border); display: flex; gap: 8px; align-items: flex-start; }
.note svg { flex: none; margin-top: 2px; }
.desc { margin: 0; color: var(--muted); font-size: 13px; overflow-wrap: anywhere; }
.small { font-size: 12px; }
.mono { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; }
.kv { display: grid; grid-template-columns: repeat(auto-fit, minmax(120px, 1fr)); gap: 8px; margin: 0; }
.kv dt { font-size: 12px; color: var(--muted); }
.kv dd { margin: 2px 0 0; font-size: 13px; overflow-wrap: anywhere; }
.problems { margin: 0; padding-left: 18px; font-size: 12.5px; color: var(--danger); }
.versions { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 6px; }
.versions li { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.vn { font-weight: 600; font-size: 13px; }
.small-btn { margin-left: auto; display: inline-flex; align-items: center; gap: 4px; font-size: 12px; }
@media (max-width: 900px) {
  .work { grid-template-columns: minmax(0, 1fr); }
  .head-actions { flex: 1 1 100%; margin-left: 0; overflow-x: auto; }
}
</style>
