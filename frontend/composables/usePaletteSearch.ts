// The objects the palette finds (GET /search, in every folder): the first question leaves at once,
// the ones typed after it at the first pause, and none when what is already here answers it. What
// is known shows meanwhile (composables/paletteRows.ts, knownHits); an answer to a question that is
// no longer the one asked is dropped.
//
// SECURITY: the permission filter is the GATEWAY's. `/search` applies three different sets: the
// folders on the navigable set, the contents on the readable one, the connections on the CONNECT
// capability. Nothing is filtered here for that, and nothing must be.
import { computed, onBeforeUnmount, ref, shallowRef, watch, type Ref } from 'vue'
import { errMessage } from '~/composables/useApi'
import { PALETTE_MIN, PALETTE_PAUSE_MS, answersIt, knownHits, type PaletteAnswer } from '~/composables/paletteRows'
import { useSearch, type SearchHit } from '~/composables/useSearch'

const LIMIT = 40

export function usePaletteSearch(term: Ref<string>, others: Ref<SearchHit[]>, round: Ref<number>) {
  const api = useSearch()
  const answer = shallowRef<PaletteAnswer | null>(null)
  const searching = ref(false)
  const error = ref('')
  let timer: ReturnType<typeof setTimeout> | undefined
  let turn = 0
  let left = -Infinity // when the last question left

  async function ask(q: string) {
    const mine = ++turn
    left = performance.now()
    try {
      const r = await api.query(q, { limit: LIMIT })
      if (mine !== turn) return
      answer.value = { term: q, items: r.items, total: r.total, at: Date.now() }
      error.value = ''
    } catch (e) {
      if (mine !== turn) return
      answer.value = null
      error.value = errMessage(e)
    }
    searching.value = false
  }

  watch([term, round], ([now, turnOf], [, before]) => {
    clearTimeout(timer)
    const q = now.trim()
    error.value = ''
    if (turnOf !== before) answer.value = null // opened again: what was found then may have changed
    if (q.length < PALETTE_MIN || answersIt(answer.value, q, Date.now())) {
      turn++ // whatever is on its way is of another question
      searching.value = false
      return
    }
    searching.value = true
    const waited = performance.now() - left
    if (waited > PALETTE_PAUSE_MS * 2) ask(q)
    else timer = setTimeout(() => ask(q), PALETTE_PAUSE_MS)
  })

  onBeforeUnmount(() => { clearTimeout(timer); turn++ })

  const exact = computed(() => answer.value?.term.toLowerCase() === term.value.trim().toLowerCase())
  /** The gateway's rows when it has answered this very question, what is known of it until then. */
  const hits = computed<SearchHit[]>(() => {
    const q = term.value.trim()
    if (!q) return []
    if (exact.value) return answer.value!.items
    return knownHits(q, q.length < PALETTE_MIN ? null : answer.value, others.value)
  })
  const total = computed(() => (exact.value ? answer.value!.total : hits.value.length))
  return { hits, total, searching, error }
}
