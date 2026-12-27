// «Delete» without a question, with six seconds to take it back. The object leaves the lists at
// once and the server is told when the notice goes: by its time, by being closed, or because the
// tab is hidden or closed, or one signs out. If the browser dies before, nothing is deleted.
// The queue is the app's, not a page's: it survives a change of page.
import { reactive } from 'vue'
import { useI18n } from 'vue-i18n'
import { errMessage } from '~/composables/useApi'
import { useApiClient } from '~/composables/useApiClient'
import { createDeleteQueue, lastTogether, type Deletion } from '~/composables/deleteQueue'
import { opensObject, waitingDeletes } from '~/composables/deleteRules'
import { refusedStatus } from '~/composables/optimistic'
import { byReason, takeTurns } from '~/composables/rowGroup'
import { useToast } from '~/composables/useToast'

export const UNDO_MS = 6000
/** How long a deleted key is still left out: an answer asked before the deletion may arrive after. */
const GONE_MS = 30_000
const NOTICE = 'pending-delete'

const PATHS: Record<string, string> = {
  flow: 'flows', group: 'flow-groups', view: 'saved-views', script: 'scripts', sql: 'sql-scripts',
  bayes: 'bayes-models', semantic: 'semantic-models', notebook: 'notebooks', report: 'reports',
  dashboard: 'dashboards', dataapi: 'data-apis', stream: 'stream-consumers',
}

/** The keys (`kind-id`) the lists leave out. In the browser only: the server's is always empty. */
const hidden = reactive(new Set<string>())
export const isDeleting = (key: string) => hidden.has(key)

/** The words and the hands of the queue, taken from the component that first deletes something
 *  (they need the app's context, which a timer no longer has). */
interface Kit {
  toast: ReturnType<typeof useToast>
  t: (key: string, params?: Record<string, unknown>, plural?: number) => string
  apiFetch: ReturnType<typeof useApiClient>['apiFetch']
  why: (e: unknown) => string
}
let kit: Kit
let noticeId = 0
/** the page the last deletion was made on: Ctrl/⌘+Z takes it back there, and only there */
let madeAt = ''

const queue = createDeleteQueue({
  hide: (key) => hidden.add(key),
  show: (key) => hidden.delete(key),
  settled: (key) => { setTimeout(() => hidden.delete(key), GONE_MS) },
  gone: (e) => refusedStatus(e) === 404,
  refused: (d, e) => {
    if (d.group) return refusedTogether(d.group, d.name, kit.why(e))
    kit.toast.error(kit.t('pendingDelete.failed', { name: d.name, why: kit.why(e) }))
  },
  notice: (waiting) => {
    listen(waiting.length > 0)
    if (!waiting.length) {
      if (noticeId) kit.toast.dismiss(noticeId)
      noticeId = 0
      return
    }
    const last = lastTogether(waiting)
    const many = waiting.length > last.length // more than one gesture
    const says = last.length > 1 ? 'rowPick.goingMany' : many ? 'pendingDelete.many' : 'pendingDelete.one'
    const undoes = !many ? 'pendingDelete.undo' : last.length > 1 ? 'rowPick.undoLast' : 'pendingDelete.undoLast'
    noticeId = kit.toast.show('info', kit.t(says, { n: waiting.length, name: last[0].name }, waiting.length), {
      key: NOTICE,
      ttlMs: UNDO_MS,
      action: { label: kit.t(undoes, { n: last.length }, last.length), run: undoDelete, keep: true, keys: 'mod+z' },
      also: many ? { label: kit.t('pendingDelete.undoAll'), run: undoAll, keep: true } : undefined,
      // closed by hand, or its time is over
      onClose: () => { noticeId = 0; queue.flush() },
    })
  },
})

function sayBack(back: Deletion[]) {
  if (back.length === 1) kit.toast.say(kit.t('pendingDelete.restored', { name: back[0].name }))
  else if (back.length) kit.toast.say(kit.t('pendingDelete.restoredAll', { n: back.length }, back.length))
}
const undoDelete = () => sayBack(queue.undo())
const undoAll = () => sayBack(queue.takeBack())

// a group has one «no» too: the answers come one by one, and the notice counts them
const no = new Map<string, { name: string; why: string }[]>()
let groups = 0
const turn = takeTurns()
function refusedTogether(group: string, name: string, why: string) {
  no.set(group, [...(no.get(group) ?? []), { name, why }])
  for (const r of byReason(no.get(group)!)) {
    kit.toast.error(kit.t('rowPick.notDeleted', { n: r.names.length, names: r.names.join(', '), why: r.why }, r.names.length), { key: `${group} ${r.why}` })
  }
}

/** An object opened while it waits (the palette, a link, the home page) is not deleted under
 *  the hands of who opened it. */
function opened(address: string) {
  for (const d of queue.takeBack((x) => opensObject(address, x.kind!, x.id!))) kit.toast.info(kit.t('pendingDelete.restored', { name: d.name }))
}
let watched = false

/** The page may be going: all that waits is sent now, a group's rows that wait for their turn too. */
function sendAll() {
  turn.rush()
  return queue.flush(true)
}
const onHidden = () => { if (document.visibilityState === 'hidden') sendAll() }
const onPageHide = () => { sendAll() }
function onKey(e: KeyboardEvent) {
  if (e.defaultPrevented || e.key.toLowerCase() !== 'z' || !(e.ctrlKey || e.metaKey) || e.shiftKey || e.altKey) return
  // a field's own undo, a dialog's keys, another page's editor: not ours
  if (window.location.pathname !== madeAt) return
  if ((e.target as HTMLElement | null)?.closest?.('input, textarea, select, [contenteditable="true"]')) return
  if (document.querySelector('[aria-modal="true"]')) return
  e.preventDefault()
  undoDelete()
}
let listening = false
function listen(on: boolean) {
  if (on === listening) return
  listening = on
  const to = on ? 'addEventListener' : 'removeEventListener'
  document[to]('keydown', onKey as EventListener)
}

export interface DeleteLater { kind: string; id: number; name: string; back?: (refused?: boolean) => void; done?: () => void }

export function usePendingDelete() {
  const toast = useToast()
  const { t } = useI18n()
  const { apiFetch } = useApiClient()
  const mine: Kit = { toast, t: t as Kit['t'], apiFetch, why: (e) => errMessage(e) }
  if (!watched && import.meta.client) {
    watched = true
    // for good, not only while a notice is up: a group is still being sent after its notice has gone
    document.addEventListener('visibilitychange', onHidden)
    window.addEventListener('pagehide', onPageHide)
    useRouter().afterEach((to) => { if (queue.waiting().length) opened(to.fullPath) })
  }

  /** Takes the object off the lists and deletes it once the time to take it back is over. Several
   *  given together have one notice and one «Undo». */
  function deleteLater(...some: DeleteLater[]) {
    kit = mine
    madeAt = window.location.pathname
    const group = some.length > 1 ? `group ${++groups}` : undefined
    queue.add(...some.map((d): Deletion => {
      // keepalive always: the tab may be closed while it is on its way, or right after its turn has come
      const ask = () => mine.apiFetch(`/${PATHS[d.kind]}/${d.id}`, { method: 'DELETE', keepalive: true })
      return {
        key: `${d.kind}-${d.id}`,
        kind: d.kind,
        id: d.id,
        name: d.name,
        group,
        // the page is going: there is no waiting for a turn
        send: (leaving) => (group && !leaving ? turn(ask) : ask()),
        back: d.back,
        done: d.done,
      }
    }))
  }

  return { deleteLater }
}

/** A name about to be taken again: the object that still holds it is deleted now. */
export const flushDeletesNamed = (name: string) => queue.flush(false, (d) => d.name === name.trim())
// no write takes a name, or a place, that a deletion not yet sent still holds
waitingDeletes.send = (name) => queue.flush(false, name === true ? undefined : (d) => d.name === name)

/** Something came back from the trash: what was deleted a moment ago is listed again. */
export function showDeleted() {
  for (const key of [...hidden]) if (!queue.has(key)) hidden.delete(key)
}
/** Before signing out: everything waiting is sent while the session still holds. */
export const flushPendingDeletes = () => sendAll()
/** Another person in the tab. */
export function resetPendingDeletes() {
  queue.drop()
  hidden.clear()
}
