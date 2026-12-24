<script setup lang="ts">
// Pagination controls: "X–Y of Z" + previous/next. Shown only when the total exceeds a
// page.
import { computed } from 'vue'
import { ChevronLeft, ChevronRight } from 'lucide-vue-next'

const props = defineProps<{ offset: number; pageSize: number; total: number; loading?: boolean }>()
const emit = defineEmits<{ prev: []; next: []; /** the pointer is on a button: its page may be read already */ ahead: [step: 1 | -1] }>()

const from = computed(() => (props.total === 0 ? 0 : props.offset + 1))
const to = computed(() => Math.min(props.offset + props.pageSize, props.total))
const hasPrev = computed(() => props.offset > 0)
const hasNext = computed(() => props.offset + props.pageSize < props.total)
</script>

<template>
  <div v-if="total > pageSize" class="pager">
    <span class="muted">{{ $t('pager.range', { from, to, total }) }}</span>
    <button class="mini" :disabled="!hasPrev || loading" :title="$t('pager.prev')" @pointerenter="hasPrev && emit('ahead', -1)" @click="emit('prev')">
      <ChevronLeft :size="15" />
    </button>
    <button class="mini" :disabled="!hasNext || loading" :title="$t('pager.next')" @pointerenter="hasNext && emit('ahead', 1)" @click="emit('next')">
      <ChevronRight :size="15" />
    </button>
  </div>
</template>

<style scoped>
.pager { display: flex; align-items: center; justify-content: flex-end; gap: 8px; margin-top: 14px; font-size: 13px; }
.mini { padding: 5px 8px; }
.mini:disabled { opacity: 0.4; cursor: default; }
</style>
