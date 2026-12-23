// A paginated list with a SERVER-SIDE search: the `q` filter goes to the server and
// matches over the whole dataset, not only the current page. It handles q (debounced),
// window (offset/limit), total, loading state. The pages pass it their endpoint's
// /…/search fetcher.
import { onMounted, ref, watch, type Ref } from 'vue'
import { errMessage, type Page } from '~/composables/useApi'
import { motionPress } from '~/composables/lastPress'
import { skeletonPad } from '~/composables/useSkeleton'
import type { RowsWay } from '~/composables/rowsSlide'

export function usePagedList<T>(
  fetcher: (p: { q?: string; limit: number; offset: number }) => Promise<Page<T>>,
  opts: { pageSize?: number; initialQuery?: string; initialOffset?: number } = {},
) {
  const pageSize = opts.pageSize ?? 50
  const q = ref(opts.initialQuery ?? '') // e.g. coming from the global search
  const offset = ref(opts.initialOffset ?? 0)
  const total = ref(0)
  const items = ref<T[]>([]) as Ref<T[]>
  // the skeleton is for a list that is not there yet; one that is stays under the eye until the
  // answer takes its place (`busy`), and `v-rows` moves what changed
  const loading = ref(true)
  const busy = ref(false)
  const error = ref('')
  // how the rows on screen got there (composables/rowsSlide.ts), told with the rows themselves
  const way = ref<RowsWay>(0)
  let turn: RowsWay = 0

  // `quiet`: the rows update in place, with no skeleton and nothing emptied on an
  // error, for refreshes the user did not ask for (an import that just finished):
  // the list blinking out and back in reads as a crash
  // only the latest answer counts: a slow one (a search typed before, the page before) must
  // not replace what was asked after it
  let latest = 0
  let latestLoud = 0
  async function load(opts: { quiet?: boolean } = {}) {
    const quiet = opts.quiet === true
    const mine = ++latest
    if (!quiet) {
      latestLoud = mine
      busy.value = true
      loading.value = !items.value.length
    }
    const t0 = performance.now()
    try {
      const r = await fetcher({ q: q.value.trim() || undefined, limit: pageSize, offset: offset.value })
      if (mine !== latest) return
      way.value = turn
      turn = 0
      items.value = r.items
      total.value = r.total
      error.value = ''
    } catch (e) {
      if (quiet || mine !== latest) return // keep what is on screen; the next load will tell
      turn = 0
      error.value = errMessage(e)
      items.value = []
      total.value = 0
    } finally {
      if (!quiet) {
        if (loading.value) await skeletonPad(t0) // the skeleton stays visible a minimum: no flash
        if (mine === latestLoud) loading.value = busy.value = false
      }
    }
  }

  // typing: resets to the first page and reloads, with a small pause
  let deb: ReturnType<typeof setTimeout> | null = null
  watch(q, () => {
    if (deb) clearTimeout(deb)
    deb = setTimeout(() => {
      offset.value = 0
      turn = 0
      load()
    }, 350)
  })

  function next() {
    if (offset.value + pageSize < total.value) {
      offset.value += pageSize
      turn = motionPress() ? 1 : null
      load()
    }
  }
  function prev() {
    if (offset.value > 0) {
      offset.value = Math.max(0, offset.value - pageSize)
      turn = motionPress() ? -1 : null
      load()
    }
  }

  onMounted(() => load())
  return { q, items, total, offset, pageSize, loading, busy, way, error, load, next, prev }
}
