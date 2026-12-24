// Keeps composables/pageGoing.ts. The guard runs after the pages' own leave questions («leave
// without saving?»), so a click that is then cancelled never lights anything; it returns nothing,
// so it neither delays nor changes a navigation.
import { pageGoing } from '~/composables/pageGoing'

export default defineNuxtPlugin((nuxtApp) => {
  const router = useRouter()
  const page = (r: { matched: ReadonlyArray<{ path: string }> }) => r.matched[r.matched.length - 1]?.path
  router.beforeEach((to, from) => { pageGoing.value = page(to) === page(from) ? null : to.path })
  // cancelled, replaced by another, or the same page with another query: no page is awaited
  router.afterEach((to, from, failure) => { if (failure || page(to) === page(from)) pageGoing.value = null })
  router.onError(() => { pageGoing.value = null })
  nuxtApp.hook('page:finish', () => { pageGoing.value = null })
  nuxtApp.hook('app:error', () => { pageGoing.value = null })
})
