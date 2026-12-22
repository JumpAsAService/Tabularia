<script setup lang="ts">
// The icon of a «Copy» button: two sheets, and once the text is in the clipboard a tick that is
// drawn (assets/main.css, `.copy-tick`). The button's words, or its label, say the same.
import { Copy } from 'lucide-vue-next'

withDefaults(defineProps<{ done: boolean; size?: number }>(), { size: 13 })
</script>

<template>
  <svg
    v-if="done"
    class="copy-tick" :width="size" :height="size" viewBox="0 0 24 24" fill="none" stroke="currentColor"
    stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"
  ><path pathLength="1" d="M4 12 9 17 20 6" /></svg>
  <Copy v-else :size="size" aria-hidden="true" />
</template>
