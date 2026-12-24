<script setup lang="ts">
// The flow editor before its code is there (the first page of a visit: the server's own drawing).
// The same places as the editor's, by the same grid (`.app`, assets/main.css), so when it comes in
// nothing moves: the bar, the palette, the canvas with where a flow is about to be, the node's
// panel, the preview. A drawing alone: no script, nothing that answers.
import BrandMark from '~/components/ui/BrandMark.vue'
import CanvasGhost from '~/components/ui/CanvasGhost.vue'

defineProps<{ flow?: boolean }>()
</script>

<template>
  <div class="app stage" role="status" aria-busy="true">
    <span class="sr-only">{{ $t('editor.loadingEditor') }}</span>
    <div class="toolbar" aria-hidden="true">
      <strong class="brand"><BrandMark :size="20" /> Tabularia</strong>
      <span class="sk pill" /><span class="sk name" />
      <span class="sk btn" /><span class="sk btn" />
      <span class="gap" />
      <span class="sk btn" />
    </div>
    <div class="sidebar" aria-hidden="true">
      <div class="search"><span class="sk" /></div>
      <div v-for="i in 14" :key="i" class="item"><span class="sk dot" /><span class="sk" :style="{ width: `${64 + ((i * 37) % 58)}px` }" /></div>
    </div>
    <div class="canvas" aria-hidden="true"><CanvasGhost v-if="flow" now /></div>
    <div class="panel" aria-hidden="true" />
    <div class="grid" aria-hidden="true"><div class="tabs"><span class="sk tab" /><span class="sk tab" /><span class="sk tab" /></div></div>
  </div>
</template>

<style scoped>
/* the panel's and the preview's sizes are FlowEditor's own until someone drags them */
.stage { grid-template-columns: 200px minmax(0, 1fr) 340px; }
.toolbar { display: flex; align-items: center; gap: 10px; height: 49px; padding: 0 12px; }
.brand { display: inline-flex; align-items: center; gap: 6px; }
.sk { height: 10px; }
.pill { width: 84px; height: 22px; border-radius: 999px; }
.name { width: 170px; height: 32px; border-radius: var(--radius-control); }
.btn { width: 88px; height: 30px; border-radius: var(--radius-control); }
.gap { flex: 1; }
.search { padding: 10px; border-bottom: 1px solid var(--border-soft); }
.search .sk { width: 100%; height: 31px; border-radius: var(--radius-control); }
.item { display: flex; align-items: center; gap: 9px; height: 36px; padding: 0 17px; }
.dot { width: 15px; height: 15px; }
.sidebar { overflow: hidden; }
.canvas {
  overflow: hidden;
  background-image: radial-gradient(circle at 1px 1px, var(--border) 1px, transparent 1.4px);
  background-size: 16px 16px;
}
.tabs { display: flex; gap: 4px; }
.tab { width: 82px; height: 26px; border-radius: 6px 6px 0 0; }
</style>
