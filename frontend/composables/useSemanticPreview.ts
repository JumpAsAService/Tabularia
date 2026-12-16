import { computed, onMounted, ref } from 'vue'
import { useAppInfo } from '~/composables/useAppInfo'
import { semanticPreviewOn } from '~/composables/semanticPreview'

/** The preview switch of the semantic models, as the pages read it: `on` is true only once the
 * installation has said so; `settled` is true once it has said anything (or could not). */
export function useSemanticPreview() {
  const { info, load } = useAppInfo()
  const settled = ref(false)
  onMounted(() => { void load().finally(() => { settled.value = true }) })
  return {
    on: computed(() => semanticPreviewOn(info.value)),
    settled,
    /** the installation could not say (the info failed to load): not the same as «switched off» */
    failed: computed(() => settled.value && info.value === null),
    load: async () => { const i = await load(); settled.value = true; return i },
  }
}
