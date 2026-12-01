<script setup lang="ts">
// Administration → Trash (docs/specs/trash-map.md): everything that was deleted and can still
// be restored, in every folder. It is where an object whose folder was itself deleted is found:
// Explore shows a folder's trash only while the folder is there.
import { ref } from 'vue'
import { Trash2 } from 'lucide-vue-next'
import TrashList from '~/components/trash/TrashList.vue'

const props = defineProps<{ canWrite: boolean }>()
const emit = defineEmits<{ (e: 'count', n: number): void }>()
const n = ref(0)
const days = ref<number | null>(null)
function counted(count: number) {
  n.value = count
  emit('count', count)
}
</script>

<template>
  <section class="trs">
    <header class="trs-head">
      <h2><Trash2 :size="16" aria-hidden="true" /> {{ $t('trash.title') }}</h2>
      <p class="muted">{{ $t('trash.lead') }}</p>
      <!-- for how long, and where an administrator changes it -->
      <p v-if="days !== null" class="muted">{{ days > 0 ? $t('trash.settingsNote', { n: days }, days) : $t('trash.off') }}</p>
    </header>
    <div class="tablecard">
      <h3>{{ $t('trash.count', { n }, n) }}</h3>
      <TrashList :can-write="props.canWrite" @count="counted" @days="days = $event" />
    </div>
  </section>
</template>

<style scoped src="~/assets/admintable.css"></style>
<style scoped>
.trs { display: flex; flex-direction: column; gap: 16px; }
.trs-head { display: flex; flex-direction: column; gap: 10px; padding: 16px; background: var(--panel); border: 1px solid var(--border); border-radius: var(--radius); }
.trs-head h2 { margin: 0; display: inline-flex; align-items: center; gap: 7px; font-size: 14px; }
.trs-head p { margin: 0; max-width: 72ch; line-height: 1.5; font-size: 12px; }
.tablecard h3 { margin: 0; font-size: 14px; }
.muted { color: var(--muted); }
</style>
