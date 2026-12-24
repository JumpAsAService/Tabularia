<script setup lang="ts">
// What follows the runs started from this tab from page to page (composables/runsInFlight.ts), and
// says how one ended when its own page is no longer there to say it. It draws nothing. Mounted once
// in app.vue: the pages without the bar (a dashboard, a report, the designers) are told too.
import { onBeforeUnmount, onMounted, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { knownError } from '~/composables/knownErrors'
import { pageKeyOf } from '~/composables/pageAgain'
import { notesText, runNotes } from '~/composables/usePlaceholders'
import { leadThere, runLeads, runsInFlight, tookText, type FlyingRun } from '~/composables/runsInFlight'

const { t, locale } = useI18n()
const fmt = useFormat()
const toast = useToast()
const { apiFetch } = useApiClient()
const { user } = useAuth()
const router = useRouter()

const short = (text: string) => (text.length > 170 ? `${text.slice(0, 169)}…` : text)

/** One notice for each run, with the way to what it leads to. */
function tell(run: FlyingRun) {
  const name = run.name || `${t(`runsLive.kind_${run.kind}`)} #${run.runId}`
  const leads = runLeads(run)
  const go = { label: t(leads.words), run: () => { leadThere(run); navigateTo(leads.to) } }
  const key = `run ${run.runId}`
  if (run.state === 'failed') {
    toast.error(short(t('runsLive.failedWhy', { name, error: knownError(run.error, t) || t('flowEditor.unknownError') })), { key, action: go })
    return
  }
  const time = run.seconds === null ? '' : tookText(run.seconds, locale.value)
  const said = run.rows !== null && time
    ? t('runsLive.doneRows', { name, time, n: fmt.count(run.rows) }, run.rows)
    : t(time ? 'runsLive.doneIn' : 'runsLive.done', { name, time })
  // values of a range without their file, keys on several rows: it went well, but it is said
  const notes = runNotes(run.notes)
  toast.show(notes ? 'warning' : 'success', notes ? `${said}. ${notesText(notes, t)}` : said, { key, ttlMs: 8000, action: go })
}

let stop: (() => void) | undefined
let unhook: (() => void) | undefined
onMounted(() => {
  watch(() => user.value?.id, (id) => {
    stop?.()
    stop = id == null ? undefined : runsInFlight.serve({ fetch: (path) => apiFetch(path), tell }, id)
  }, { immediate: true })
  // another page, or the same one opened again on something else
  unhook = watch(() => pageKeyOf(router.currentRoute.value), () => runsInFlight.pageChanged(), { flush: 'sync' })
})
onBeforeUnmount(() => { stop?.(); unhook?.() })
</script>

<template><span hidden /></template>
