<script setup lang="ts">
// Over a code that shows a version: which one, how much it differs from one's own text, and the
// arrows from a difference to the next. What can be done with the version goes in the slot.
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ChevronDown, ChevronUp, History } from 'lucide-vue-next'
import type { DiffCount } from '~/composables/textDiffLight'

const props = defineProps<{
  version: number
  count: DiffCount | null
  /** the difference gone to, from 0; -1 = none yet */
  at: number
  /** the line it is at, read out */
  line?: number
  /** files of one's own text the version does not have */
  missing?: string[]
  /** the version has more than one file: what is said is of the one open */
  file?: boolean
  /** how many of the others differ too */
  elsewhere?: number
}>()
const emit = defineEmits<{ (e: 'go', way: 1 | -1): void }>()
const { t } = useI18n()

// read out only when an arrow has taken there, not at every look
const said = ref('')
watch(() => [props.at, props.line], () => {
  said.value = props.at < 0 ? '' : t('codeDiff.reached', { i: props.at + 1, n: props.count?.blocks ?? 0, line: props.line ?? '' })
})
const none = computed(() => props.count && !props.count.whole && !props.count.blocks)
</script>

<template>
  <div class="dstrip">
    <History :size="14" class="dico" aria-hidden="true" />
    <p class="dsay" role="status">
      <span>{{ none ? `v${version}` : $t('codeDiff.against', { n: version }) }}</span>
      <template v-if="count">
        <span v-if="count.whole" class="muted">{{ $t('codeDiff.whole') }}</span>
        <span v-else-if="none" class="muted">{{ $t(file ? 'codeDiff.sameFile' : 'codeDiff.same') }}</span>
        <template v-else>
          <b v-if="count.added" class="more"><span aria-hidden="true">+</span>{{ $t('codeDiff.added', { n: count.added }, count.added) }}</b>
          <b v-if="count.removed" class="less"><span aria-hidden="true">−</span>{{ $t('codeDiff.removed', { n: count.removed }) }}</b>
        </template>
      </template>
      <span v-if="elsewhere" class="also">{{ $t('codeDiff.elsewhere', { n: elsewhere }, elsewhere) }}</span>
      <span v-if="missing?.length" class="muted">{{ $t('codeDiff.missing', { files: missing.join(', ') }) }}</span>
    </p>
    <span class="sr-only" aria-live="polite">{{ said }}</span>
    <span v-if="count?.blocks" class="dgo">
      <button type="button" class="mini" :title="$t('codeDiff.prev')" :aria-label="$t('codeDiff.prev')" @click="emit('go', -1)"><ChevronUp :size="13" /></button>
      <span class="dplace muted">{{ at < 0 ? $t('codeDiff.count', { n: count.blocks }, count.blocks) : $t('codeDiff.place', { i: at + 1, n: count.blocks }) }}</span>
      <button type="button" class="mini" :title="$t('codeDiff.next')" :aria-label="$t('codeDiff.next')" @click="emit('go', 1)"><ChevronDown :size="13" /></button>
    </span>
    <slot />
  </div>
</template>

<style scoped>
.dstrip { display: flex; align-items: center; gap: 6px 8px; flex-wrap: wrap; padding: 6px 10px; font-size: 12.5px; background: var(--bg-soft);
  border-bottom: 1px solid color-mix(in srgb, var(--accent) 45%, var(--border)); }
.dico { flex: none; color: var(--muted); }
.dsay { flex: 1; min-width: 180px; margin: 0; display: flex; align-items: baseline; gap: 2px 10px; flex-wrap: wrap; }
.dsay b { font-weight: 600; font-variant-numeric: tabular-nums; }
.dsay b > span { margin-right: 2px; }
.more { color: var(--accent-2); }
.less { color: var(--danger-text); }
.also::before { content: "·"; margin-right: 10px; color: var(--muted); }
.dgo { display: inline-flex; align-items: center; gap: 4px; }
.dplace { min-width: 84px; text-align: center; font-size: 12px; font-variant-numeric: tabular-nums; white-space: nowrap; }
.dstrip :deep(.mini) { display: inline-flex; align-items: center; gap: 4px; }
</style>
