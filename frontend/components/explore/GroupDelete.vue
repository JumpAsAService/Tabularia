<script setup lang="ts" generic="R extends GroupRow">
// The one question about several objects: the picked ones that keep their question when they are
// deleted (composables/deleteRules.ts), each with who uses it. The others have already left the list and
// wait in their notice, whose time stands still while this is being read.
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { LoaderCircle, Trash2 } from 'lucide-vue-next'
import Modal from '~/components/ui/Modal.vue'
import { isUsed, type Deps } from '~/composables/deleteRules'
import type { GroupAsk, GroupRow } from '~/composables/useRowGroup'
import { useToast } from '~/composables/useToast'

const props = defineProps<{
  ask: GroupAsk<R> | null
  icons: Record<string, any>
  /** who uses an object, in words */
  depsSay: (kind: string, deps: Deps) => string
  /** for how many days the trash keeps what is deleted (0: it does not) */
  trashDays: number
}>()
const emit = defineEmits<{ (e: 'cancel'): void; (e: 'confirm'): void }>()

const { hold } = useToast()
const safe = ref<HTMLButtonElement | null>(null)
watch(() => !!props.ask, (open) => {
  hold('group-delete', open)
  // after the dialog's own focus on its card (useDialogA11y): the safe choice is the default
  if (open) setTimeout(() => safe.value?.focus(), 0)
})
onBeforeUnmount(() => hold('group-delete', false))

const n = computed(() => props.ask?.rows.length ?? 0)
const has = (kind: string) => !!props.ask?.rows.some((a) => a.row.kind === kind)
const scheduled = (r: R) => !!(r.raw?.run_schedule || r.raw?.refresh_schedule)
</script>

<template>
  <Modal :open="!!ask" :title="$t('rowPick.askTitle', { n }, n)" :width="500" @close="ask?.busy || emit('cancel')">
    <template v-if="ask">
      <p v-if="ask.left" class="gd-left">{{ $t('rowPick.askLeft', { n: ask.left }, ask.left) }}</p>
      <ul class="gd-list" tabindex="0" :aria-label="$t('rowPick.askTitle', { n }, n)">
        <li v-for="a in ask.rows" :key="`${a.row.kind}-${a.row.id}`">
          <component :is="icons[a.row.kind]" :size="15" class="gd-icon" aria-hidden="true" />
          <span class="gd-name">{{ a.row.name }}</span>
          <span class="gd-deps" :class="{ used: isUsed(a.deps) }">
            <LoaderCircle v-if="a.deps === 'loading'" :size="12" class="spin" />
            <template v-if="scheduled(a.row)">{{ $t('rowPick.scheduled') }} </template>
            <template v-if="a.row.kind !== 'folder'">{{ depsSay(a.row.kind, a.deps) }}</template>
          </span>
        </li>
      </ul>
      <p v-if="has('folder')" class="muted gd-note">{{ depsSay('folder', 'untracked') }}</p>
      <!-- the graph does not see the reports, dashboards and views reading a datasource -->
      <p v-if="has('datasource')" class="muted gd-note">{{ $t('projectBrowser.depsNotCounted') }}</p>
      <p class="muted gd-note">{{ trashDays > 0 ? $t(n > 1 ? 'rowPick.trash' : 'trash.deleteNote', { n: trashDays }, trashDays) : $t('projectBrowser.deleteCannotUndo') }}</p>
    </template>
    <template #footer>
      <span class="gd-grow" />
      <button ref="safe" :disabled="ask?.busy" @click="emit('cancel')">{{ $t('projectBrowser.cancelButton') }}</button>
      <button class="gd-go" :disabled="ask?.busy" :aria-busy="ask?.busy" @click="emit('confirm')">
        <LoaderCircle v-if="ask?.busy" :size="13" class="spin" /><Trash2 v-else :size="13" /> {{ $t('rowPick.deleteN', { n }) }}
      </button>
    </template>
  </Modal>
</template>

<style scoped>
.gd-left { margin: 0 0 12px; line-height: 1.45; }
.gd-list { list-style: none; margin: 0 0 12px; padding: 0; max-height: min(320px, 40vh); overflow-y: auto; border: 1px solid var(--border-soft); border-radius: var(--radius-control); }
.gd-list:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }
.gd-list li { display: grid; grid-template-columns: auto 1fr; gap: 1px 8px; padding: 8px 10px; }
.gd-list li + li { border-top: 1px solid var(--border-soft); }
.gd-icon { color: var(--muted); margin-top: 2px; }
.gd-name { font-weight: 600; overflow-wrap: anywhere; }
.gd-deps { grid-column: 2; font-size: 12.5px; color: var(--muted); }
.gd-deps:empty { display: none; }
.gd-deps.used { color: var(--text); }
.gd-deps .spin { vertical-align: -2px; margin-right: 4px; }
.gd-note { margin: 0 0 6px; font-size: 12.5px; line-height: 1.45; }
.gd-grow { flex: 1; }
.gd-go { display: inline-flex; align-items: center; gap: 6px; background: var(--danger-fill); border-color: var(--danger-fill); color: var(--on-danger); }
.gd-go:hover:not(:disabled) { background: var(--danger-fill); filter: brightness(1.08); }
</style>
