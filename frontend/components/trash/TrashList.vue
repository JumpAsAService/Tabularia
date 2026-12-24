<script setup lang="ts">
// What is in the trash (docs/specs/trash-map.md), as a list of faded rows: a folder's, under
// Explore's list of that folder, or the whole trash in Administration. Only administrators and
// observers are shown it; only an administrator has the buttons («Restore», «Delete now»).
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { LoaderCircle, RotateCcw, Trash2 } from 'lucide-vue-next'
import { errMessage } from '~/composables/useApi'
import { showDeleted } from '~/composables/pendingDelete'
import { useFormat } from '~/composables/useFormat'
import { useFolderPaths } from '~/composables/useFolderPaths'
import { useSemanticPreview } from '~/composables/useSemanticPreview'
import { daysLeft, keptSize, namedIn, restoreProblem, trashOrder, trashShown, useTrash, type TrashItem, type TrashRestored } from '~/composables/useTrash'
import { TRASH_ICON } from '~/components/trash/kindIcon'

const props = withDefaults(defineProps<{
  /** a folder's trash (`null`: the top level's); left out: the whole trash, with each item's folder */
  folder?: number | null
  canWrite: boolean
  /** raised by whoever knows the trash changed (a deletion in the folder): the list is read again */
  version?: number
}>(), { folder: undefined, version: 0 })
const emit = defineEmits<{
  (e: 'count', n: number): void
  (e: 'days', n: number): void
  (e: 'restored', r: TrashRestored): void
}>()

const { t } = useI18n()
const fmt = useFormat()
const toast = useToast()
const { confirmAction } = useConfirm()
const api = useTrash()
const whole = computed(() => props.folder === undefined)
const paths = useFolderPaths()

const preview = useSemanticPreview()
const all = ref<TrashItem[]>([])
// the semantic models are not offered, deleted or not, where their preview is off
const items = computed(() => trashShown(all.value, preview.on.value))
const days = ref(0)
const loaded = ref(false)
const busy = ref<number | null>(null)
let asked = 0

async function load() {
  const mine = ++asked
  try {
    const got = await api.list(props.folder)
    if (mine !== asked) return // a folder opened since
    all.value = trashOrder(got.items)
    days.value = got.days
    loaded.value = true
    emit('days', got.days)
  } catch (e) {
    if (mine !== asked) return
    // under Explore's list the trash is an addition: a failure to read it says nothing there
    all.value = []
    loaded.value = true
    if (whole.value) toast.error(errMessage(e))
  }
}
onMounted(load)
watch(() => [loaded.value, items.value.length], () => { if (loaded.value) emit('count', items.value.length) }, { immediate: true })
watch(() => [props.folder, props.version], load)

function problemText(e: any): string {
  const detail = errMessage(e)
  const p = restoreProblem(detail)
  return p ? t(`trash.problem.${p}`, { name: namedIn(detail) }) : detail
}

// ── restore, and under another name when its own is taken ────────────────────

const renaming = ref<{ item: TrashItem; name: string; busy: boolean } | null>(null)
const renameInput = ref<HTMLInputElement | null>(null)

async function restore(item: TrashItem, name?: string): Promise<boolean> {
  busy.value = item.id
  try {
    const back = await api.restore(item.id, name)
    showDeleted() // it has the id of what may have been deleted a moment ago
    toast.success(t('trash.restored', { name: back.name }))
    if (back.missing?.length) toast.warning(t('trash.stillMissing', { name: back.name, names: back.missing.map((m) => `«${m.name}»`).join(', ') }))
    if (back.kind === 'folder') paths.load(true)
    emit('restored', back)
    await load()
    return true
  } catch (e) {
    if (!name && restoreProblem(errMessage(e)) === 'nameTaken') {
      renaming.value = { item, name: item.name, busy: false }
      await nextTick()
      renameInput.value?.focus()
      renameInput.value?.select()
    } else {
      toast.error(problemText(e))
    }
    return false
  } finally {
    busy.value = null
  }
}

async function restoreRenamed() {
  const r = renaming.value
  const name = r?.name.trim()
  if (!r || !name || r.busy) return
  r.busy = true
  if (await restore(r.item, name)) renaming.value = null
  else if (renaming.value) renaming.value.busy = false
}

async function purge(item: TrashItem) {
  if (!(await confirmAction(t('trash.confirmPurge', { name: item.name }), 'delete'))) return
  busy.value = item.id
  try {
    await api.purge(item.id)
    toast.success(t('trash.purged', { name: item.name }))
    await load()
  } catch (e) {
    toast.error(errMessage(e))
  } finally {
    busy.value = null
  }
}

const left = (i: TrashItem) => daysLeft(i.purge_at)
</script>

<template>
  <section v-if="whole || items.length" class="trash" :class="{ whole }" :aria-label="$t('trash.title')">
    <header v-if="!whole" class="trash-head">
      <h3><Trash2 :size="14" aria-hidden="true" /> {{ $t('trash.inFolder', { n: items.length }, items.length) }}</h3>
      <span class="muted">{{ $t('trash.adminsOnly') }}</span>
    </header>
    <p v-if="whole && loaded && !items.length" class="muted empty">{{ days ? $t('trash.empty') : $t('trash.off') }}</p>
    <div v-else-if="items.length" class="trash-wrap">
      <table class="trash-rows">
        <thead v-if="whole">
          <tr>
            <th>{{ $t('trash.colName') }}</th>
            <th>{{ $t('trash.colFolder') }}</th>
            <th>{{ $t('trash.colDeleted') }}</th>
            <th>{{ $t('trash.colLeft') }}</th>
            <th class="n">{{ $t('trash.colSize') }}</th>
            <th v-if="props.canWrite"><span class="sr-only">{{ $t('trash.colActions') }}</span></th>
          </tr>
        </thead>
        <tbody v-rows>
          <tr v-for="i in items" :key="i.id">
            <!-- what is deleted is faded; the buttons that act on it are not -->
            <td class="gone">
              <span class="nm">
                <component :is="TRASH_ICON[i.kind]" :size="15" class="kicon" aria-hidden="true" />
                <span class="name">{{ i.name }}</span>
                <span class="kind">{{ $t(`trash.kind.${i.kind}`) }}</span>
              </span>
            </td>
            <td v-if="whole" class="gone">{{ i.project_id === null ? $t('trash.topLevel') : paths.pathOf(i.project_id) ?? $t('trash.folderGone') }}</td>
            <td class="gone who">{{ $t('trash.deletedBy', { who: i.deleted_by || '—', when: fmt.ago(i.deleted_at) }) }}</td>
            <td class="gone left" :class="{ soon: left(i) <= 1 }">{{ $t('trash.daysLeft', { n: left(i) }, left(i)) }}</td>
            <td v-if="whole" class="gone n">{{ keptSize(i.kept_bytes) }}</td>
            <td v-if="props.canWrite" class="act">
              <button type="button" class="mini" :disabled="busy === i.id" :aria-label="$t('trash.restoreNamed', { name: i.name })" @click="restore(i)">
                <LoaderCircle v-if="busy === i.id" :size="12" class="spin" /><RotateCcw v-else :size="12" /> {{ $t('trash.restore') }}
              </button>
              <button type="button" class="mini quiet" :disabled="busy === i.id" :title="$t('trash.purgeNow')" :aria-label="$t('trash.purgeNamed', { name: i.name })" @click="purge(i)">
                <Trash2 :size="12" />
              </button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <Modal :open="!!renaming" :title="$t('trash.renameTitle')" :width="440" @close="renaming?.busy || (renaming = null)">
      <form v-if="renaming" id="trash-rename" class="rename" @submit.prevent="restoreRenamed">
        <p>{{ $t('trash.renameLead', { name: renaming.item.name, kind: $t(`trash.kind.${renaming.item.kind}`) }) }}</p>
        <label>
          <span>{{ $t('trash.renameLabel') }}</span>
          <input ref="renameInput" v-model="renaming.name" type="text" maxlength="200" required />
        </label>
      </form>
      <template #footer>
        <span class="grow" />
        <button type="button" :disabled="renaming?.busy" @click="renaming = null">{{ $t('trash.cancel') }}</button>
        <button type="submit" form="trash-rename" class="primary" :disabled="renaming?.busy || !renaming?.name.trim()">
          <LoaderCircle v-if="renaming?.busy" :size="14" class="spin" /><RotateCcw v-else :size="14" /> {{ $t('trash.restore') }}
        </button>
      </template>
    </Modal>
  </section>
</template>

<style scoped>
.trash { display: flex; flex-direction: column; gap: 6px; min-width: 0; }
/* under Explore's list: apart from it, and plainly not part of it */
.trash:not(.whole) { margin-top: 18px; padding-top: 12px; border-top: 1px dashed var(--border); }
.trash-head { display: flex; align-items: baseline; gap: 10px; flex-wrap: wrap; }
.trash-head h3 { margin: 0; display: inline-flex; align-items: center; gap: 6px; font-size: 12px; font-weight: 600; color: var(--muted); text-transform: uppercase; letter-spacing: 0.04em; }
.trash-head .muted { font-size: 12px; }
.trash-wrap { overflow-x: auto; }
.whole .trash-wrap { max-height: 520px; overflow-y: auto; }
.trash-rows { width: 100%; border-collapse: separate; border-spacing: 0; font-size: 13px; }
.trash-rows th { text-align: left; padding: 4px 8px; font-size: 11px; font-weight: 600; text-transform: uppercase; letter-spacing: 0.04em; color: var(--muted); border-bottom: 1px solid var(--border); position: sticky; top: 0; background: var(--panel); z-index: 1; }
.trash-rows td { padding: 7px 8px; vertical-align: middle; }
.whole .trash-rows td { border-bottom: 1px solid var(--border-soft); }
.whole .trash-rows tr:last-child td { border-bottom: none; }
/* half transparent, as the owner asked: deleted, and still there for a while */
.gone { opacity: 0.55; }
.nm { display: flex; align-items: center; gap: 7px; min-width: 0; }
.nm .name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; text-decoration: line-through; text-decoration-color: color-mix(in srgb, currentColor 45%, transparent); }
.nm .kind { flex: none; font-size: 11.5px; color: var(--muted); }
.kicon { flex: none; }
.who, .left { white-space: nowrap; font-size: 12px; }
/* the last day: said with the colour of a warning too, not only with the number */
.left.soon { opacity: 0.9; color: var(--danger); }
.n { text-align: right; font-variant-numeric: tabular-nums; white-space: nowrap; }
.act { white-space: nowrap; text-align: right; }
.act .mini + .mini { margin-left: 4px; }
.mini.quiet { color: var(--muted); }
.mini.quiet:hover:not(:disabled), .mini.quiet:focus-visible { color: var(--danger); border-color: var(--danger); }
.empty { margin: 0; }
.muted { color: var(--muted); }
.rename { display: flex; flex-direction: column; gap: 12px; }
.rename p { margin: 0; line-height: 1.5; }
.rename label { display: flex; flex-direction: column; gap: 4px; font-size: 12px; }
.rename input { font-size: 13px; }
.grow { flex: 1; }
.sr-only { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
.spin { animation: spin 1s linear infinite; }
@keyframes spin { to { transform: rotate(360deg); } }
@media (prefers-reduced-motion: reduce) { .spin { animation: none; } }
@media (max-width: 640px) {
  /* a phone: who and when go under the name, the buttons stay on the row */
  .trash:not(.whole) .who { display: none; }
}
</style>
