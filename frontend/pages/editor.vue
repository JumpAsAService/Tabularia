<script setup lang="ts">
// The node editor (Vue Flow) is client-only: rendered only in the browser. Navigation
// (Projects/Sign out): inside the Toolbar, not in an overlay — so it never covers the
// flow's run state.
import { ref, watch } from 'vue'
import { editorKeyOf, opensAnotherFlow } from '~/composables/editorAddress'
import { flowAheadOf } from '~/composables/flowAhead'
import EditorStage from '~/components/ui/EditorStage.vue'

// the flow is asked at the click, while this page is still being put up
definePageMeta({ middleware: [(to, from) => { flowAheadOf(to, from) }] })

// one editor per flow: another flow opened from here gets a new one (FlowEditor asks first
// about unsaved changes, as when leaving), a new flow saved for the first time keeps its own
const route = useRoute()
const shownFlow = useState<number | null>('editor.shownFlow', () => null)
const editorKey = ref(editorKeyOf(route.query))
watch(() => route.query, (to, from) => {
  if (route.path === '/editor' && opensAnotherFlow(to, from ?? {}, shownFlow.value)) editorKey.value = editorKeyOf(to)
})
</script>

<template>
  <div class="editor-page">
    <ClientOnly>
      <FlowEditor :key="editorKey" />
      <!-- the editor's own shape, drawn by the server: what is there before its code -->
      <template #fallback>
        <EditorStage :flow="!!route.query.flow" />
      </template>
    </ClientOnly>
  </div>
</template>

<style scoped>
.editor-page {
  position: relative;
}
</style>
