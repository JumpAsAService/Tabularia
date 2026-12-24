<script setup lang="ts">
// The shell of a widget that lists things read from the gateway: loading, failed (with «Try
// again»), empty, or the rows. Read again at the Home's beat (composables/homeBeat.ts): a row that
// was not there is tinted for a moment, told by its `data-key`, which also holds what makes it news
// again (a datasource's last refresh). One widget's failure stays in that widget.
import { nextTick, ref, watch } from 'vue'
import { useHomeBeat } from '~/composables/homeBeat'
import { seenRef } from '~/composables/lastSeen'
import type { RowsWay } from '~/composables/rowsSlide'

const props = defineProps<{ load: () => Promise<unknown[]>; /** the widget's name: what it last showed is there at once */ seen: string; watchKey?: string; emptyText: string; failedText: string }>()
const rows = seenRef<unknown[] | null>(() => `home ${props.seen} ${props.watchKey ?? ''}`, null)
const failed = ref(false)
/** other rows because the person asked for others are not news */
const way = ref<RowsWay>(0)

async function read() {
  try {
    rows.value = await props.load()
    failed.value = false
  } catch {
    failed.value = true
    if (rows.value === null) rows.value = []
  }
}
useHomeBeat(read)
watch(() => props.watchKey, async () => {
  way.value = null
  await read()
  await nextTick()
  way.value = 0
})
</script>

<template>
  <div class="hl" :aria-busy="rows === null">
    <p v-if="rows === null" v-skeleton class="msg"><span class="sk" style="width: 55%" /></p>
    <p v-else-if="failed && !rows.length" class="msg" role="alert">
      {{ failedText }} <button type="button" class="retry" @click="read">{{ $t('home.retry') }}</button>
    </p>
    <p v-else-if="!rows.length" class="msg">{{ emptyText }}</p>
    <!-- there from the first answer, so that the first row of an empty list is news too -->
    <ul v-if="rows !== null" v-show="rows.length" v-rows="{ way, fresh: true, first: true }" class="rows"><slot :rows="rows" /></ul>
  </div>
</template>

<style scoped>
.hl { height: 100%; margin: 0 -6px; padding: 0 6px; overflow: auto; } /* room for a row's tint, wider than its words */
.msg { margin: 2px 0; color: var(--muted); font-size: 13px; }
.msg .sk { display: inline-block; height: 12px; }
.retry { min-height: 0; padding: 0 2px; border: none; background: none; color: var(--accent); font-size: 13px; text-decoration: underline; }
.rows { list-style: none; margin: 0; padding: 0; }
.rows :deep(.row) {
  display: flex; align-items: center; gap: 8px; min-height: 30px; padding: 3px 6px; margin: 0 -6px;
  border-radius: 7px; color: var(--text); text-decoration: none; font-size: 13px;
}
.rows :deep(.row:hover), .rows :deep(.row:focus-visible) { background: var(--tint-accent); }
.rows :deep(.row.all) { color: var(--accent); font-size: 12.5px; }
.rows :deep(.ic) { color: var(--muted); flex-shrink: 0; }
.rows :deep(.ic.ko) { color: var(--danger); }
.rows :deep(.name) { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; min-width: 0; flex: 0 1 auto; }
.rows :deep(.sub) { color: var(--muted); font-size: 12px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; min-width: 0; flex: 1 1 0; }
.rows :deep(.sub.err) { color: var(--danger-text, var(--danger)); }
.rows :deep(.when) { margin-left: auto; color: var(--muted); font-size: 12px; white-space: nowrap; font-variant-numeric: tabular-nums; flex-shrink: 0; }
</style>
