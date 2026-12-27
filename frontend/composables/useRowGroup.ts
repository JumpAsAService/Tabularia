// Several rows of Explore in one gesture: picking them, moving them, deleting them. What a group
// does it does once: one motion of the list, one notice, one «Undo», one read again at the end, and at
// most four requests together (composables/rowGroup.ts). The list stays ProjectBrowser's: it lends its rows,
// its stores and its hands (RowGroupHost), and says nothing here is allowed that it does not allow one by one.
import { computed, nextTick, ref, shallowRef, watch, type Ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { errMessage } from '~/composables/useApi'
import { ASK_AFTER_MS, alwaysAsks, mayBeUsed, type Deps } from '~/composables/deleteRules'
import { byHand } from '~/composables/lastPress'
import { optimistic, shakeNo } from '~/composables/optimistic'
import { flushDeletesNamed, flushPendingDeletes, usePendingDelete } from '~/composables/pendingDelete'
import { byReason, createMoveLog, deleteWaves, rowAfter, takeTurns, together } from '~/composables/rowGroup'
import { tint } from '~/composables/tint'
import { useSelection } from '~/composables/useSelection'
import { useToast } from '~/composables/useToast'

export interface GroupRow { kind: string; id: number; name: string; raw: any }
export interface MoveTarget { value: number; label: string; hint?: string }
export interface GroupAsk<R> { rows: { row: R; deps: Deps }[]; left: number; busy: boolean }

export interface RowGroupHost<R extends GroupRow> {
  /** the rows on the page, as the eye reads them; `ready`: they are the open folder's */
  rows: () => R[]
  ready: () => boolean
  here: Ref<number | null>
  can: (r: R, what: 'move' | 'delete') => boolean
  targets: (r: R) => MoveTarget[]
  stores: Record<string, { api: { update: (id: number, body: any) => Promise<unknown>; remove: (id: number) => Promise<unknown> }; list: Ref<any[]> }>
  folderName: (id: number) => string
  rowEl: (key: string) => HTMLElement | null
  /** the row the keyboard was on last, if it is still there; or the first one */
  lastRow: () => string | null
  /** puts the keyboard on a row */
  activate: (key: string) => void
  /** right before the list changes */
  rowMotion: () => void
  /** these rows are about to leave the page */
  leaving: (rows: R[]) => void
  /** the open folder read again, quietly */
  reload: () => void
  /** folders moved or deleted */
  treeChanged: () => void
  depsOf: (r: R) => Promise<Deps>
  doomed: Ref<Set<string>>
  /** something went to the trash */
  trashed: () => void
}

const WAVE_MS = 16
const EASE = 'cubic-bezier(0.16, 1, 0.3, 1)' // --ease-out
const calm = () => window.matchMedia('(prefers-reduced-motion: reduce)').matches

// the app's, as the notices are: they stay while one goes to another page and back
let dropNotice: (id: number) => void = () => {}
export const moveLog = createMoveLog((id) => dropNotice(id))

export function useRowGroup<R extends GroupRow>(host: RowGroupHost<R>) {
  const { t } = useI18n()
  const toast = useToast()
  dropNotice = toast.dismiss
  const { deleteLater } = usePendingDelete()
  const keyOf = (r: R) => `${r.kind}-${r.id}`
  const homeOf = (r: R): number | null => (r.kind === 'folder' ? r.raw.parent_id : r.raw.project_id)

  // ── Picking ──
  const pickable = (r: R) => host.can(r, 'move') || host.can(r, 'delete')
  const sel = useSelection(() => host.rows().filter(pickable).map(keyOf))
  const rows = computed(() => host.rows().filter((r) => sel.has(keyOf(r))))
  /** the folder they were picked in: carried through another one, they are still picked there */
  let home: number | null = null
  const carrying = ref(false)
  /** the boxes come in with a fade only when it is the pointer that picks */
  const soft = ref(false)
  const choosing = ref(false) // the list of folders is open in the bar

  function pick(row: R, range = false) {
    if (!pickable(row)) return
    const key = keyOf(row)
    soft.value = byHand()
    home = host.here.value
    const changed = sel.pick(key, range)
    toast.say(t(sel.has(key) ? 'rowPick.saidOn' : 'rowPick.saidOff', { name: row.name, n: sel.size.value }, sel.size.value))
    if (changed.length < 2 || !soft.value || calm()) return
    // a stretch of rows: the ticks run along it, from where it began
    nextTick(() => changed.forEach((k, i) => host.rowEl(k)?.querySelector('.pickbox')?.animate(
      [{ transform: 'scale(0.6)', opacity: 0.2 }, { transform: 'none', opacity: 1 }],
      { duration: 160, delay: Math.min(i, 12) * WAVE_MS, easing: EASE, fill: 'backwards' },
    )))
  }
  function clear(tell = true) {
    choosing.value = false
    if (!sel.size.value) return
    soft.value = byHand()
    sel.clear()
    if (tell) toast.say(t('rowPick.cleared'))
  }
  /** «Esc», or the bar's x: the picked ones are let go, and what was about to happen to them does not. */
  function letGo() {
    const held = !!document.activeElement?.closest('.selbar')
    for (const r of rows.value) host.doomed.value.delete(keyOf(r)) // one alone is the list's own check
    if (checking.value) stopChecking()
    clear()
    // the bar goes with the keyboard on it: it carries on from a row
    if (held) nextTick(() => { const key = host.lastRow(); if (key) host.activate(key) })
  }
  /** What a gesture on a row is about: the row, or all the picked ones when it is one of them. */
  const groupOf = (row: R): R[] => (sel.has(keyOf(row)) ? rows.value : [row])

  watch(() => [host.rows(), host.ready()] as const, ([, ready]) => {
    if (!sel.size.value || carrying.value || !ready || host.here.value !== home) return
    sel.keep(new Set(host.rows().filter(pickable).map(keyOf)))
    if (!sel.size.value) choosing.value = false
  }, { flush: 'post' })
  watch(host.here, (now) => { if (!carrying.value && now !== home) clear() })
  /** The hand took them, or let go: only then does another folder on the page forget what was picked. */
  function carry(on: boolean) {
    carrying.value = on
    if (!on) nextTick(() => { if (host.here.value !== home) clear(false) })
  }

  const blocker = (what: 'move' | 'delete') => rows.value.find((r) => !host.can(r, what)) ?? null
  /** Why the group cannot be moved, or deleted; empty when it can. */
  const blocked = computed(() => ({
    move: blocker('move') ? t('rowPick.cannotMove', { name: blocker('move')!.name }) : '',
    delete: blocker('delete') ? t('rowPick.cannotDelete', { name: blocker('delete')!.name }) : '',
  }))
  /** The folders that can take every one of them. */
  const targets = computed<MoveTarget[]>(() => {
    if (!choosing.value || !rows.value.length || blocked.value.move) return []
    const [first, ...others] = rows.value.map((r) => host.targets(r))
    const sets = others.map((o) => new Set(o.map((x) => x.value)))
    return first.filter((x) => sets.every((s) => s.has(x.value)))
  })

  // ── What moving and deleting share ──
  /** Asked before the rows leave; the answer puts the keyboard where they were, if it was on them or on the bar. */
  function keyboardAfter(going: ReadonlySet<string>, always = false) {
    const next = rowAfter(host.rows().map(keyOf), going)
    const on = document.activeElement
    const held = always || !on || on === document.body || !!on.closest('.selbar, .sel-panel') || [...going].some((k) => host.rowEl(k)?.contains(on))
    return () => { if (held && next) nextTick(() => host.activate(next)) }
  }
  /** Rows that arrive together are lit one after the other, in the order they stand. */
  function light(keys: readonly string[]) {
    nextTick(() => {
      const els = keys.map((k) => host.rowEl(k)).filter((el): el is HTMLElement => !!el).sort((a, b) => a.getBoundingClientRect().top - b.getBoundingClientRect().top)
      els.forEach((el, i) => { tint(el, 1200).effect?.updateTiming({ delay: calm() ? 0 : Math.min(i, 12) * 30, fill: 'backwards' }) })
    })
  }
  type Refused = { row: R; why: string }
  /** `stayed`: the folder they are still in, when it is not the one on the page. */
  function tellRefused(refused: Refused[], message: 'rowPick.notMoved' | 'rowPick.notMovedIn' | 'rowPick.notDeleted', stayed = '') {
    if (!refused.length) return
    for (const r of byReason(refused.map((x) => ({ name: x.row.name, why: x.why })))) {
      toast.error(t(message, { n: r.names.length, names: r.names.join(', '), why: r.why, folder: stayed }, r.names.length))
    }
    nextTick(() => { for (const x of refused) shakeNo(host.rowEl(keyOf(x.row))) })
  }

  // ── Moving ──
  /** Moves them all, shown at once; whoever the server refuses comes back, and the others stay moved. */
  async function move(which: R[], target: number, back = false) {
    choosing.value = false
    const going = which.filter((r) => homeOf(r) !== target)
    if (!going.length) return
    const from = homeOf(going[0])
    const here = host.here.value
    const arriving = target === here // the folder on the page is the one they go to: opened on the way, or an «Undo»
    const keys = new Set(going.map(keyOf))
    const focus = arriving ? null : keyboardAfter(keys)
    const place = (some: R[], folder: number | null, shown: boolean) => {
      host.rowMotion()
      for (const kind of new Set(some.map((r) => r.kind))) {
        const of = some.filter((r) => r.kind === kind)
        const { list } = host.stores[kind]
        if (kind === 'folder') list.value = list.value.map((p) => (of.some((r) => r.id === p.id) ? { ...p, parent_id: folder } : p))
        else {
          const others = list.value.filter((x) => !of.some((r) => r.id === x.id))
          list.value = shown ? [...others, ...of.map((r) => ({ ...r.raw, project_id: folder }))].sort((a, b) => a.name.localeCompare(b.name)) : others
        }
      }
    }
    if (arriving) { place(going, target, true); light([...keys]) }
    else { host.rowMotion(); host.leaving(going) }
    const turn = takeTurns()
    const land = together(going.length)
    const jobs = going.map((row) => optimistic(keyOf(row), arriving ? {} : { leftFolder: here }, {
      send: () => land(() => turn(async () => {
        await flushDeletesNamed(row.name) // one of that name may be waiting to go from where this one goes
        await host.stores[row.kind].api.update(row.id, row.kind === 'folder' ? { parent_id: target } : { project_id: target })
      })),
      done: () => {
        // the folder they go to is on the page, or was opened meanwhile: it is read again below, and its rows stay
        if (arriving || (row.kind !== 'folder' && host.here.value === target)) return
        const { list } = host.stores[row.kind]
        list.value = row.kind === 'folder'
          ? list.value.map((p) => (p.id === row.id ? { ...p, parent_id: target } : p))
          : list.value.filter((x) => x.id !== row.id)
      },
      refusing: arriving ? undefined : host.rowMotion,
    }))
    if (!arriving) {
      focus?.()
      nextTick(() => { const into = host.rowEl(`folder-${target}`); if (into) tint(into, 600) })
    }
    const sent = await Promise.all(jobs)
    const moved = going.filter((_, i) => sent[i].ok)
    const refused = going.flatMap((row, i): Refused[] => { const s = sent[i]; return s.ok ? [] : [{ row, why: errMessage(s.error) }] })
    if (arriving && refused.length && host.here.value === target) place(refused.map((x) => x.row), from, false)
    else if (arriving && refused.some((x) => x.row.kind === 'folder')) place(refused.map((x) => x.row).filter((r) => r.kind === 'folder'), from, false)
    if (moved.some((r) => r.kind === 'folder')) host.treeChanged()
    if (moved.length && host.here.value === target) host.reload()
    if (host.here.value === from) tellRefused(refused, 'rowPick.notMoved')
    else tellRefused(refused, 'rowPick.notMovedIn', from == null ? t('projectBrowser.rootCrumb') : host.folderName(from))
    if (!moved.length) return
    const folder = host.folderName(target)
    const says = moved.length === 1 ? t('projectBrowser.movedTo', { name: moved[0].name, folder }) : t('rowPick.moved', { n: moved.length, folder }, moved.length)
    // taken back into the folder one is looking at: they are there, lit
    if (back && host.here.value === target) { moveLog.moved(moved.map(keyOf), () => { toast.say(says); return 0 }); return }
    const now = moved.map((r) => ({ ...r, raw: { ...r.raw, ...(r.kind === 'folder' ? { parent_id: target } : { project_id: target }) } }))
    moveLog.moved(now.map(keyOf), (own) => {
      const notice: number = toast.success(says, {
        onClose: () => moveLog.forget(notice),
        // folders that were at the top level cannot be put back there (the gateway reads «no parent» as «not given»)
        action: !back && from != null
          ? { label: t('pendingDelete.undo'), run: () => { move(now.filter((r) => own.has(keyOf(r))), from, true) } }
          : { label: t('toastLive.openFolder'), run: () => { navigateTo(`/explore?folder=${target}`) } },
      })
      return notice
    })
  }

  // ── Deleting ──
  const ask = shallowRef<GroupAsk<R> | null>(null)
  const checking = ref(false)
  let round = 0 // the check on its way: one that was called off answers to nobody
  let asked: R[] = []
  function stopChecking() {
    round++
    checking.value = false
    for (const r of asked) host.doomed.value.delete(keyOf(r))
  }

  /** What nothing leans on leaves at once, as one; for the others there is one question that names them. */
  async function remove(which: R[]) {
    if (checking.value || ask.value || !which.length) return
    choosing.value = false
    checking.value = true
    const turn = takeTurns()
    const quick = which.filter((r) => !alwaysAsks(r))
    const mineToDo = ++round
    asked = quick
    for (const r of quick) host.doomed.value.add(keyOf(r))
    const known = new Map<R, Deps | null>()
    await Promise.all(quick.map((r) => turn(async () => {
      known.set(r, await Promise.race([host.depsOf(r), new Promise<null>((done) => setTimeout(done, ASK_AFTER_MS, null))]))
    })))
    if (mineToDo !== round) return
    stopChecking()
    const free = quick.filter((r) => !mayBeUsed(known.get(r)!))
    const kept = which.filter((r) => !free.includes(r))
    if (free.length) leaveTogether(free, !kept.length)
    if (!kept.length) return
    const mine: GroupAsk<R> = { rows: kept.map((row) => ({ row, deps: known.get(row) ?? 'loading' })), left: free.length, busy: false }
    ask.value = mine
    for (const a of mine.rows.filter((x) => x.deps === 'loading')) {
      turn(() => host.depsOf(a.row)).then((deps) => {
        a.deps = deps
        if (ask.value?.rows === mine.rows) ask.value = { ...ask.value }
      })
    }
  }

  function leaveTogether(some: R[], keyboard: boolean) {
    const folder = host.here.value
    const focus = keyboard ? keyboardAfter(new Set(some.map(keyOf))) : null
    let open = some.length
    let gone = false
    const settled = (deleted: boolean) => { gone ||= deleted; if (!--open && gone) host.trashed() }
    let returned: string[] = []
    host.rowMotion()
    host.leaving(some)
    deleteLater(...some.map((r) => ({
      kind: r.kind,
      id: r.id,
      name: r.name,
      done: () => settled(true),
      back: (refused?: boolean) => {
        settled(false)
        if (host.here.value !== folder) return
        host.rowMotion()
        if (refused) { nextTick(() => shakeNo(host.rowEl(keyOf(r)))); return }
        returned.push(keyOf(r))
        if (returned.length > 1) return
        nextTick(() => {
          const keys = some.map(keyOf).filter((k) => returned.includes(k))
          returned = []
          light(keys)
          host.activate(keys[0])
        })
      },
    })))
    focus?.()
  }

  async function confirm() {
    const a = ask.value
    if (!a || a.busy) return
    ask.value = { ...a, busy: true }
    const all = a.rows.map((x) => x.row)
    const refused: Refused[] = []
    const turn = takeTurns()
    // the server still sees inside them what is waiting to be deleted, and would refuse
    if (all.some((r) => r.kind === 'folder' || r.kind === 'connection' || r.kind === 'datasource')) await flushPendingDeletes()
    for (const wave of deleteWaves(all)) {
      await Promise.all(wave.map((row) => turn(() => host.stores[row.kind].api.remove(row.id)).catch((e) => { refused.push({ row, why: errMessage(e) }) })))
    }
    const deleted = all.filter((r) => !refused.some((x) => x.row === r))
    if (deleted.length) {
      const focus = keyboardAfter(new Set(deleted.map(keyOf)), true)
      host.rowMotion()
      host.leaving(deleted)
      for (const r of deleted) { const { list } = host.stores[r.kind]; list.value = list.value.filter((x) => x.id !== r.id) }
      if (deleted.some((r) => r.kind === 'folder')) host.treeChanged()
      host.trashed()
      toast.success(t('rowPick.deleted', { n: deleted.length }, deleted.length))
      setTimeout(focus, 0) // after the dialog has given the focus back to a bar that is no longer there
    }
    ask.value = null
    tellRefused(refused, 'rowPick.notDeleted')
  }

  return {
    keys: sel.keys, size: sel.size, has: sel.has, rows, pickable, pick, clear, letGo, groupOf, soft,
    carrying, carry, choosing, targets, blocked, move,
    ask, checking, remove, confirm, cancel: () => { ask.value = null },
  }
}
