<script setup lang="ts">
// What a page of the semantic models says when the installation has them switched off (they are a preview,
// docs/specs/semantic-models.md, «Preview switch»): said in words, with the way to switch them on.
import { Cuboid } from 'lucide-vue-next'
</script>

<template>
  <div class="spo" role="status" data-semantic-preview-off>
    <Cuboid :size="22" aria-hidden="true" />
    <p class="spo-t">{{ $t('semanticModels.previewOff') }}</p>
    <p class="spo-h">{{ $t('semanticModels.previewOffHint') }}</p>
  </div>
</template>

<style scoped>
.spo { display: flex; flex-direction: column; align-items: center; gap: 6px; padding: 64px 16px; text-align: center; color: var(--muted); }
.spo-t { margin: 0; font-size: 15px; font-weight: 600; color: var(--text); }
.spo-h { margin: 0; font-size: 13px; }
</style>
