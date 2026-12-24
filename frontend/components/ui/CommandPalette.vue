<script setup lang="ts">
// The palette: one place to go anywhere and do things, from any page, the full-screen ones too
// (Ctrl/⌘+K; the field of the top bar and «/» open it as well). It finds what is in every folder
// (composables/usePaletteSearch.ts), the places of the app and the commands declared by who is on
// screen (composables/commands.ts); Tab on an object says what can be done with it.
//
// It is met dozens of times a day: from a key it is there and gone at once, with no motion, and so
// is everything done in it from the keyboard. Pressed in the bar, the field becomes the palette
// (composables/paletteMotion.ts). The keys act on what is lit, and what is lit is always in sight: the
// best answer, or where the person has moved the light (composables/paletteRows.ts, litAfter).
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch, type Component } from 'vue'
import { useI18n } from 'vue-i18n'
import { isNavigationFailure, NavigationFailureType } from 'vue-router'
import {
  Bookmark, Braces, Check, ChevronRight, Cuboid, Database, DatabaseSearch, ExternalLink, FileChartColumn, FileCode2, Folder,
  FolderOpen, LayoutDashboard, Link2, LoaderCircle, Lock, NotebookPen, PieChart, Play, Plug, Rows3, Search, Sigma, SquareArrowOutUpRight, Workflow, X,
} from 'lucide-vue-next'
import { keyNames, platformIsMac } from '~/composables/appKeys'
import { useAppCommands } from '~/composables/appCommands'
import { declaredCommands, type Command } from '~/composables/commands'
import type { RecentItem } from '~/composables/exploreList'
import { flowSeenInLists } from '~/composables/flowAhead'
import { intentTimer, INTENT_FOCUS_MS } from '~/composables/intent'
import { lastSeen, readSeen } from '~/composables/lastSeen'
import { motionPress } from '~/composables/lastPress'
import { openPageAgain, readsOnce, timesOpened } from '~/composables/pageAgain'
import { usePagesAhead } from '~/composables/pagesAhead'
import { goHome, growFrom, whereItIs } from '~/composables/paletteMotion'
import { PALETTE_COMMANDS, PALETTE_MIN, byKind, findCommands, litAfter, litMeant, litParts, litStep, recentHit } from '~/composables/paletteRows'
import { errMessage } from '~/composables/useApi'
import { useConfirm } from '~/composables/useConfirm'
import { useDialogA11y } from '~/composables/useDialogA11y'
import { useFormat } from '~/composables/useFormat'
import { usePalette, type PaletteAsk } from '~/composables/usePalette'
import { usePaletteSearch } from '~/composables/usePaletteSearch'
import type { Project } from '~/composables/useProjects'
import { searchHitTarget, type SearchHit, type SearchKind } from '~/composables/useSearch'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const toast = useToast()
const fmt = useFormat()
const flows = useFlows()
const projects = useProjects()
const { user } = useAuth()
const { apiFetch } = useApiClient()
const { confirmAction } = useConfirm()
const { isOpen, fieldAway, serve } = usePalette()
const app = useAppCommands()
const readPage = usePagesAhead()
const names = keyNames(platformIsMac())
const uid = 'palette'

const KIND_ICON: Record<SearchKind, Component> = {
  folder: Folder, flow: Workflow, group: Rows3, datasource: Database, view: Bookmark, script: FileCode2, sql: DatabaseSearch,
  bayes_model: Sigma, semantic_model: Cuboid, notebook: NotebookPen, report: FileChartColumn, dashboard: LayoutDashboard, dataapi: Braces, connection: Plug,
}

// ── what is written, and on what ─────────────────────────────────────────────
const q = ref('')
/** the object whose actions are listed, and what was being searched when it was entered */
const subject = ref<Row | null>(null)
const searched = ref('')
const term = computed(() => (subject.value ? searched.value : q.value).trim())

const recent = ref<RecentItem[] | null>(null)
/** the room the recent ones will take, kept while they are read: nothing under them moves */
const recentRoom = ref(5)
const others = computed(() => (recent.value ?? []).map(recentHit))
/** raised at every opening: the same words asked again are asked again */
const round = ref(0)
const search = usePaletteSearch(term, others, round)
const { searching, error, total } = search
/** The recent ones say their folder by its number only: its name is in the tree of the folders. */
const folders = shallowRef<Project[]>([])
const folderNames = computed(() => new Map(folders.value.map((f) => [f.id, f.name])))
const folderOf = (h: SearchHit) => h.project_name ?? folderNames.value.get(h.project_id ?? -1)

// ── the rows ─────────────────────────────────────────────────────────────────
interface Row {
  key: string
  title: string
  icon: Component
  /** where it leads: the row is a link */
  to?: string
  hit?: SearchHit
  /** the rest of what is said of it, at its right */
  where?: string
  detail?: string
  locked?: string
  on?: boolean
  keys?: string[]
  run?: Command['run']
  closes?: boolean
}
interface Group { id: string; title: string; n?: number; rows: Row[] }

const objectRow = (h: SearchHit, detail?: string): Row => ({
  key: `o-${h.kind}-${h.id}`, title: h.name, icon: KIND_ICON[h.kind] ?? Folder, to: searchHitTarget(h), hit: h,
  where: folderOf(h), locked: h.locked_reason ?? undefined,
  detail: detail ?? (h.rows != null ? t('globalSearch.rows', { n: fmt.count(h.rows) }, h.rows) : h.detail || undefined),
})
const commandRow = (c: Command): Row => ({
  key: `c-${c.id}`, title: c.title, icon: c.icon, to: c.to, on: c.on, keys: c.keys, run: c.run, closes: c.closes,
})
const commands = computed(() => [...app.commands.value, ...declaredCommands.value])
const GROUPS = computed(() => [['do', t('palette.do')], ['go', t('palette.go')], ['look', t('palette.look')]] as [Command['group'], string][])

/** What can be done with an object, besides opening it with Enter. */
function actionsOn(row: Row): Row[] {
  const h = row.hit!
  const to = row.to!
  const watchesOnly = !!user.value?.is_observer && !user.value.is_superuser
  // when a list has said so already: the search does not, and the gateway refuses it
  const neverOut = h.kind === 'flow' && flowSeenInLists(h.id)?.published_version === null
  return [
    { key: 'a-open', title: t('palette.actOpen'), icon: SquareArrowOutUpRight, to },
    ...(h.kind === 'flow' && !watchesOnly ? [{ key: 'a-run', title: t('palette.actRun'), icon: Play, run: () => runFlow(h), locked: neverOut ? t('palette.neverPublished') : undefined }] : []),
    ...(h.kind === 'datasource' ? [{ key: 'a-viewer', title: t('palette.actViewer'), icon: PieChart, to: `/viewer?ds=${h.id}` }] : []),
    ...(h.project_id != null ? [{ key: 'a-folder', title: t('palette.actFolder'), icon: FolderOpen, to: `/explore?folder=${h.project_id}`, where: folderOf(h) }] : []),
    { key: 'a-tab', title: t('palette.actTab'), icon: ExternalLink, run: () => newTab(to), keys: [names.chord(names.mod, names.enter)] },
    { key: 'a-copy', title: t('palette.actCopy'), icon: Link2, run: () => copyLink(to) },
  ]
}

const groups = computed<Group[]>(() => {
  if (subject.value) {
    const rows = actionsOn(subject.value)
    const kept = q.value.trim() ? findCommands(rows.map((r) => ({ ...r, id: r.key.slice(2) })), q.value) : rows
    return kept.length ? [{ id: 'actions', title: t('palette.actionsOf', { name: subject.value.title }), rows: kept }] : []
  }
  const out: Group[] = []
  if (!term.value) {
    const here = route.fullPath
    // what is open already is no place to go to
    const rows = (recent.value ?? []).map((r) => objectRow(recentHit(r), fmt.ago(r.at))).filter((r) => r.to !== here).slice(0, 5)
    if (rows.length) out.push({ id: 'recent', title: t('palette.recent'), rows })
    for (const [id, title] of GROUPS.value) {
      const listed = commands.value.filter((c) => c.group === id && c.idle).map(commandRow)
      if (listed.length) out.push({ id, title, rows: listed })
    }
    return out
  }
  for (const [id, title] of GROUPS.value) {
    const found = findCommands(commands.value.filter((c) => c.group === id), term.value).slice(0, PALETTE_COMMANDS).map(commandRow)
    if (found.length) out.push({ id, title, rows: found })
  }
  for (const [kind, hits] of byKind(search.hits.value, term.value)) {
    out.push({ id: `k-${kind}`, title: t(`globalSearch.kind_${kind}`), n: hits.length, rows: hits.map((h) => objectRow(h)) })
  }
  return out
})
const rows = computed(() => groups.value.flatMap((g) => g.rows))
const shown = computed(() => search.hits.value.length)
const waitsForRecent = computed(() => !subject.value && !term.value && recent.value === null)
const optionId = (key: string) => `${uid}-${key}`

// ── the light ────────────────────────────────────────────────────────────────
const lit = ref<string | null>(null)
const litRow = computed(() => rows.value.find((r) => r.key === lit.value) ?? null)
let theirs = false // the person has moved the light, with an arrow or the pointer: it stays where they put it
let before: { key: string; at: number } | null = null // where it was when an answer took it elsewhere
function light(asked = false) {
  const was = lit.value
  // the recent ones are first once they are here: nothing is lit before, unless an arrow asked
  lit.value = waitsForRecent.value && was === null ? null : litAfter(was, rows.value, theirs)
  if (lit.value === was) return
  theirs = false
  before = was && !asked ? { key: was, at: performance.now() } : null
}
function putIt(key: string | null) {
  theirs = true
  before = null
  lit.value = key
}
let typed = false // the rows change because of what the person just did
watch(rows, () => {
  light(typed)
  typed = false
  const key = waiting
  if (!key || !litRow.value) return
  waiting = null
  if (key === 'Tab') enter(litRow.value)
  else choose(litRow.value, {})
})
/** The person changed the question (or went in and out of an object): the best answer is lit. */
function askAgain(change: () => void) {
  typed = true
  theirs = false
  before = null
  waiting = null
  slides = false
  change()
  nextTick(() => { typed = false; if (list.value) list.value.scrollTop = 0 })
}

const list = ref<HTMLElement | null>(null)
const mark = ref<HTMLElement | null>(null)
const rowEl = (key: string | null) => (key === null ? null : list.value?.querySelector<HTMLElement>(`[data-key="${CSS.escape(key)}"]`) ?? null)
/** Enter or Tab pressed before the first answer (or the recent ones): it acts on what comes first, as
 *  if that had been there. */
let waiting: 'Enter' | 'Tab' | null = null
let slides = false // the light follows the pointer, and jumps from a key
watch([lit, rows], () => {
  const el = rowEl(lit.value)
  const m = mark.value
  if (!m) return
  if (!el) { m.style.opacity = '0'; return }
  m.style.transition = slides && m.style.opacity === '1' ? '' : 'none'
  m.style.opacity = '1'
  m.style.transform = `translateY(${el.offsetTop}px)`
  m.style.height = `${el.offsetHeight}px`
}, { flush: 'post' })
// rows that come by themselves push the others down: the one Enter would open stays in sight
watch(rows, () => showLit(), { flush: 'post' })
function showLit() {
  // at the first row its heading shows too
  if (lit.value === rows.value[0]?.key && list.value) list.value.scrollTop = 0
  else rowEl(lit.value)?.scrollIntoView({ block: 'nearest' })
}

const ahead = intentTimer()
watch(lit, () => {
  ahead.stop()
  const to = litRow.value?.to
  if (to) ahead.start(() => { readPage(to); preloadRouteComponents(to).catch(() => { /* fetched when it opens */ }) }, INTENT_FOCUS_MS)
})

// the pointer lights a row by moving over it, not by standing where a row has just come
const at = { x: -1, y: -1 }
function pointed(e: PointerEvent) {
  if (e.pointerType === 'touch' || (e.clientX === at.x && e.clientY === at.y)) return
  at.x = e.clientX
  at.y = e.clientY
  lightUnder(e.target as HTMLElement)
}
function lightUnder(el: Element | null) {
  const key = el?.closest<HTMLElement>('[data-key]')?.dataset.key
  if (!key || key === lit.value) return
  slides = true
  putIt(key)
}
let wheeled = 0
function turned() { wheeled = performance.now() }
function scrolled() { if (performance.now() - wheeled < 200) lightUnder(document.elementFromPoint(at.x, at.y)) }

function step(dir: 1 | -1) {
  slides = false
  putIt(litStep(lit.value, rows.value.map((r) => r.key), dir))
  nextTick(showLit)
}

// ── opening and closing ──────────────────────────────────────────────────────
const box = ref<HTMLElement | null>(null)
const card = ref<HTMLElement | null>(null)
const input = ref<HTMLInputElement | null>(null)
type Way = 'cut' | 'press' | 'field'
let way: Way = 'cut'
let field: HTMLElement | null = null
let going: Animation | null = null
let caught: Keyframe | null = null
let seen: HTMLElement | null = null // the card on screen, also while it goes: its ref is empty by then
let leavesPage = false // the page is changing: the focus is the new one's
let came: HTMLElement | null = null // who had the focus when it opened
const seats = (el: HTMLElement | null) => !!el?.isConnected && el.getClientRects().length > 0

useDialogA11y(card, () => isOpen.value, () => leave('cut'), { focus: () => input.value, comesBack: () => !leavesPage })

function show(ask: PaletteAsk) {
  const words = ask.q ?? ''
  if (isOpen.value) {
    if (words) askAgain(() => { subject.value = null; q.value = words })
    input.value?.focus()
    return
  }
  const byHand = !!motionPress()
  field = byHand ? ask.from ?? null : null
  // pressed again while it was going back into the bar: it turns round from where it is
  caught = field && seen && way === 'field' && going?.playState === 'running' ? whereItIs(seen) : null
  way = field ? 'field' : byHand ? 'press' : 'cut'
  leavesPage = false
  came = document.activeElement as HTMLElement | null
  subject.value = null
  waiting = null
  lit.value = null
  theirs = false
  q.value = words
  recent.value = lastSeen<RecentItem[]>('explore recent') ?? null
  if (recent.value) recentRoom.value = Math.min(5, recent.value.length)
  round.value++
  slides = false
  light()
  fieldAway.value = !!field
  isOpen.value = true
  readSeen('explore recent', () => apiFetch<{ items: RecentItem[] }>('/explore/recent?limit=10').then((r) => r.items))
    .then((items) => { recent.value = items; recentRoom.value = Math.min(5, items.length) }, () => { recent.value ??= [] }) // an extra: the rest works without
  folders.value = lastSeen<Project[]>('projects') ?? []
  if (!folders.value.length) readSeen('projects', () => projects.list()).then((all) => { folders.value = all }, () => { /* without its folder a name is still a name */ })
  app.load()
}

/** `home`: back into the field it came from; `fade`: a press inside it, its work done; `cut`: a key. */
function leave(how: 'home' | 'fade' | 'cut') {
  if (!isOpen.value) return
  const still = window.matchMedia('(prefers-reduced-motion: reduce)').matches
  way = how === 'cut' || still ? 'cut' : how === 'home' && seats(field) ? 'field' : 'press'
  if (way !== 'field') fieldAway.value = false
  ahead.stop()
  isOpen.value = false
}
function arrive(el: Element, done: () => void) {
  const veil = el.firstElementChild as HTMLElement
  seen = card.value
  if (way === 'cut' || !seen) return done()
  veil.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 160, easing: 'ease-out' })
  if (way === 'field' && field) going = growFrom(seen, field, caught)
  else going = box.value!.animate([{ opacity: 0, transform: 'scale(0.97)' }, { opacity: 1, transform: 'none' }], { duration: 180, easing: 'cubic-bezier(0.16, 1, 0.3, 1)' })
  el.classList.toggle('moving', way === 'field')
  going.finished.then(() => el.classList.remove('moving'), () => { /* it turned back */ }).finally(done)
}
function depart(el: Element, done: () => void) {
  const end = () => {
    done()
    if (isOpen.value) return // pressed again while it was going
    seen = null
    fieldAway.value = false
    q.value = ''
    subject.value = null
  }
  if (way === 'cut' || !seen) return end()
  ;(el as HTMLElement).style.pointerEvents = 'none'
  const veil = el.firstElementChild as HTMLElement
  if (way === 'field' && field) {
    el.classList.add('moving')
    going = goHome(seen, field, going)
    fieldAway.value = false // shown by the landing itself, when the card is on it
    veil.animate([{ opacity: getComputedStyle(veil).opacity }, { opacity: 0 }], { duration: 180, easing: 'ease-out', fill: 'forwards' })
  } else going = (el as HTMLElement).animate([{ opacity: 1 }, { opacity: 0 }], { duration: 120, easing: 'ease-out', fill: 'forwards' })
  going.finished.then(end, end)
}

// ── doing ────────────────────────────────────────────────────────────────────

async function choose(row: Row, by: { hand?: boolean; tab?: boolean }) {
  waiting = null
  if (row.locked) return
  if (by.tab && row.to) {
    leave('cut')
    newTab(row.to)
    return
  }
  if (row.closes && row.run) return row.run(() => leave('cut'))
  leavesPage = !!row.to
  leave(by.hand ? 'fade' : 'cut')
  if (row.to) return goTo(row.to)
  await nextTick() // the focus is back where it was, for what the command opens to give it back too
  await row.run?.(() => {})
}
async function goTo(to: string) {
  const { path, fullPath } = router.resolve(to)
  const same = path === route.path && readsOnce(path)
  const times = timesOpened(path), back = came
  const failure = await navigateTo(to)
  // the very address one is at, asked for again: it opens again all the same
  if (same && router.currentRoute.value.fullPath === fullPath && timesOpened(path) === times) openPageAgain(path)
  // nobody has gone anywhere (there was something to save first): the keyboard is back where it was
  const stopped = isNavigationFailure(failure, NavigationFailureType.aborted) || isNavigationFailure(failure, NavigationFailureType.duplicated)
  if (!stopped) return
  await nextTick() // the question that stopped it is on its way out, and the focus still in it
  const on = document.activeElement
  if ((!on || on === document.body || on.closest('.dlg-leave-active')) && back?.isConnected) back.focus({ preventScroll: true })
}
function newTab(to: string) { window.open(router.resolve(to).href, '_blank', 'noopener') }
async function copyLink(to: string) {
  try {
    await navigator.clipboard.writeText(new URL(router.resolve(to).href, location.href).href)
    toast.success(t('palette.copied'))
  } catch {
    toast.error(t('palette.copyFailed')) // a page not served over https has no clipboard
  }
}
async function runFlow(h: SearchHit) {
  if (!(await confirmAction(t('palette.runAsk', { name: h.name })))) return
  try {
    const run = await flows.runNow(h.id, 'production', false, h.name)
    toast.success(t('palette.runStarted', { name: h.name, id: run.run_id }))
  } catch (e) {
    const why = errMessage(e) // never published, not allowed: the gateway says which
    if (!/has never been published/.test(why)) return toast.error(why)
    toast.error(t('palette.neverPublished'), { action: { label: t('runs.open_flow'), run: () => { navigateTo(searchHitTarget(h)) } } })
  }
}

/** Into an object's actions, and out: pressed they come from the side they are on; from a key, at once. */
function enter(row: Row, byHand = false) {
  if (!row.hit || row.locked) return
  const words = q.value
  askAgain(() => { searched.value = words; subject.value = row; q.value = '' })
  if (byHand) slideRows(14)
  input.value?.focus()
}
function back(byHand = false) {
  const from = subject.value
  if (!from) return
  askAgain(() => { subject.value = null; q.value = searched.value })
  nextTick(() => {
    if (rows.value.some((r) => r.key === from.key)) putIt(from.key)
    rowEl(from.key)?.scrollIntoView({ block: 'nearest' })
  })
  if (byHand) slideRows(-14)
  input.value?.focus()
}
function slideRows(px: number) {
  if (!motionPress()) return
  nextTick(() => list.value?.firstElementChild?.animate(
    [{ opacity: 0, transform: `translateX(${px}px)` }, { opacity: 1, transform: 'none' }], { duration: 200, easing: 'cubic-bezier(0.16, 1, 0.3, 1)' }))
}

// ── keys and presses ─────────────────────────────────────────────────────────
function onKey(e: KeyboardEvent) {
  e.stopPropagation() // the page under it has keys of its own
  if (e.isComposing) return
  const field = e.target as HTMLInputElement
  const atEnd = field.selectionStart === field.value.length && field.selectionEnd === field.value.length
  const plain = !e.ctrlKey && !e.metaKey && !e.altKey && !e.shiftKey
  waiting = null
  if (e.key === 'Tab') {
    e.preventDefault()
    if (e.shiftKey) back()
    else if (subject.value) return
    else if (litRow.value) enter(litRow.value)
    else if (searching.value || waitsForRecent.value) waiting = 'Tab'
  } else if (e.key === 'Escape') {
    e.preventDefault()
    if (subject.value) back()
    else leave('cut')
  } else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault()
    // Ctrl/⌘ with the arrow: the first and the last, on a keyboard without Home and End
    if (e.ctrlKey || e.metaKey) lit.value = null
    step((e.key === 'ArrowDown') === (e.ctrlKey || e.metaKey) ? -1 : 1)
  } else if (e.key === 'ArrowRight' && plain && atEnd && !subject.value && litRow.value?.hit) {
    e.preventDefault()
    enter(litRow.value)
  } else if ((e.key === 'ArrowLeft' || e.key === 'Backspace') && plain && subject.value && !field.value) {
    e.preventDefault()
    back()
  } else if (e.key === 'Enter') {
    e.preventDefault()
    if (e.repeat) return
    const meant = rows.value.find((r) => r.key === litMeant(lit.value, before, performance.now())) ?? litRow.value
    if (meant) choose(meant, { tab: e.ctrlKey || e.metaKey })
    else if (searching.value || waitsForRecent.value) waiting = 'Enter'
  }
}
function pressed(e: MouseEvent, row: Row) {
  // Ctrl, ⌘, Shift: the browser's own way with a link (a new tab, a window)
  if (row.to && !row.locked && (e.ctrlKey || e.metaKey || e.shiftKey)) return
  e.preventDefault()
  choose(row, { hand: e.detail > 0 })
}

/** A dialog of the app is open: what is being done there comes first. */
const busyDialog = () => [...document.querySelectorAll('[aria-modal="true"], [role="alertdialog"]')].some((el) => el.getClientRects().length && !card.value?.contains(el))
function onWindowKey(e: KeyboardEvent) {
  if (e.key.toLowerCase() !== 'k' || e.altKey || e.shiftKey || (names.mac ? !e.metaKey || e.ctrlKey : !e.ctrlKey || e.metaKey)) return
  if (e.defaultPrevented) return
  // in the code editor it is the first half of its own chords
  if ((e.target as HTMLElement | null)?.closest?.('.monaco-editor')) return
  e.preventDefault()
  e.stopPropagation()
  if (e.repeat) return
  if (isOpen.value) leave('cut')
  else if (!busyDialog()) show({})
}
let unserve: (() => void) | undefined
onMounted(() => {
  window.addEventListener('keydown', onWindowKey, true)
  unserve = serve(show)
})
onBeforeUnmount(() => {
  window.removeEventListener('keydown', onWindowKey, true)
  unserve?.()
  ahead.stop()
  isOpen.value = fieldAway.value = false
})
// the browser's Back, a sign-out: what was open belongs to the page it was opened on
watch(() => route.fullPath, () => { if (isOpen.value) leave('cut') })

const hints = computed(() => {
  const row = litRow.value
  const out: [string, string][] = []
  if (row && !row.locked) out.push([names.enter, t(row.to ? 'palette.hintOpen' : 'palette.hintRun')])
  if (row?.hit && !row.locked && !subject.value) out.push(['Tab', t('palette.hintActions')])
  if (row?.to && !row.locked) out.push([names.chord(names.mod, names.enter), t('palette.hintTab')])
  out.push(['Esc', t(subject.value ? 'palette.hintBack' : 'palette.hintClose')])
  return out
})
const nothing = computed(() => !rows.value.length && !searching.value && !error.value && !waitsForRecent.value)
const said = computed(() => (isOpen.value && term.value && !searching.value ? t('palette.found', { n: rows.value.length }, rows.value.length) : ''))
</script>

<template>
  <Teleport to="body">
    <Transition :css="false" appear @enter="arrive" @leave="depart">
      <div v-if="isOpen" class="pal">
        <div class="pal-veil" @pointerdown.prevent="leave('home')" />
        <div ref="box" class="pal-box">
          <div
            ref="card"
            class="pal-card"
            role="dialog"
            aria-modal="true"
            :aria-label="t('palette.label')"
            tabindex="-1"
          >
            <div class="pal-search">
              <Search class="pal-lens" :size="18" aria-hidden="true" />
              <span v-if="subject" class="pal-on" @pointerdown.prevent="back(true)">
                <component :is="subject.icon" :size="13" aria-hidden="true" /><span>{{ subject.title }}</span><X :size="12" aria-hidden="true" />
              </span>
              <input
                ref="input"
                :value="q"
                class="pal-input"
                type="text"
                role="combobox"
                aria-expanded="true"
                aria-autocomplete="list"
                :aria-controls="`${uid}-list`"
                :aria-activedescendant="lit ? optionId(lit) : undefined"
                :aria-label="subject ? t('palette.actionsOf', { name: subject.title }) : t('palette.open')"
                :aria-describedby="litRow?.hit && !litRow.locked && !subject ? `${uid}-tab` : undefined"
                :placeholder="subject ? t('palette.filterActions') : t('palette.placeholder')"
                autocomplete="off"
                autocapitalize="off"
                spellcheck="false"
                enterkeyhint="go"
                @input="askAgain(() => { q = ($event.target as HTMLInputElement).value })"
                @keydown="onKey"
              />
              <!-- the wait is said beside the words, and only when one would notice it: the rows stay -->
              <LoaderCircle v-if="searching" class="spin pal-wait" :size="15" aria-hidden="true" />
            </div>

            <div
              :id="`${uid}-list`"
              ref="list"
              class="pal-list"
              role="listbox"
              :aria-label="subject ? t('palette.actionsOf', { name: subject.title }) : t('palette.label')"
              :aria-busy="searching"
              @mousedown.prevent
              @pointermove="pointed"
              @wheel.passive="turned"
              @scroll.passive="scrolled"
            >
              <div class="pal-rows">
                <div ref="mark" class="pal-mark" aria-hidden="true" />
                <div v-if="waitsForRecent" v-skeleton class="pal-soon" aria-hidden="true">
                  <div class="pal-head">{{ t('palette.recent') }}</div>
                  <div v-for="i in recentRoom" :key="i" class="pal-row"><span class="sk" :style="{ width: `${62 - i * 7}%` }" /></div>
                </div>
                <div v-for="g in groups" :key="g.id" role="group" :aria-labelledby="`${uid}-g-${g.id}`">
                  <div :id="`${uid}-g-${g.id}`" class="pal-head">{{ g.title }}<span v-if="g.n" class="pal-n">{{ g.n }}</span></div>
                  <component
                    :is="r.to && !r.locked ? 'a' : 'div'"
                    v-for="r in g.rows"
                    :id="optionId(r.key)"
                    :key="r.key"
                    :href="r.to && !r.locked ? router.resolve(r.to).href : undefined"
                    :data-key="r.key"
                    class="pal-row"
                    :class="{ lit: r.key === lit, locked: !!r.locked }"
                    role="option"
                    tabindex="-1"
                    :aria-selected="r.key === lit"
                    :aria-disabled="r.locked ? 'true' : undefined"
                    @click="pressed($event, r)"
                  >
                    <component :is="r.icon" class="pal-icon" :size="16" aria-hidden="true" />
                    <span class="pal-name"><template v-for="(p, i) in litParts(r.title, q)" :key="i"><mark v-if="p.lit">{{ p.text }}</mark><template v-else>{{ p.text }}</template></template><span v-if="g.id === 'recent' && r.hit" class="sr-only">, {{ t(`globalSearch.kind_${r.hit.kind}`) }}</span></span>
                    <Lock v-if="r.locked" :size="12" class="pal-quiet" aria-hidden="true" />
                    <!-- where it is: two results with the same name are told apart only so -->
                    <span v-if="r.locked && r.key === lit" class="pal-side why">{{ r.locked }}</span>
                    <template v-else>
                      <span v-if="r.where" class="pal-side"><Folder :size="11" aria-hidden="true" /><span>{{ r.where }}</span></span>
                      <span v-if="r.detail" class="pal-side detail" :class="{ first: !r.where }">{{ r.detail }}</span>
                      <span v-if="r.on" class="pal-side on"><Check :size="13" aria-hidden="true" /> {{ t('palette.inUse') }}</span>
                      <span v-if="r.keys" class="pal-side keys"><kbd v-for="k in r.keys" :key="k">{{ k }}</kbd></span>
                    </template>
                    <span
                      v-if="r.hit && !r.locked && !subject"
                      class="pal-more"
                      aria-hidden="true"
                      :title="t('palette.actions')"
                      @click.stop.prevent="enter(r, true)"
                    ><ChevronRight :size="14" /></span>
                  </component>
                </div>
                <p v-if="error" class="pal-note bad" role="alert">{{ t('palette.failed', { error }) }}</p>
                <p v-else-if="nothing" class="pal-note">{{ subject ? t('palette.noAction', { q: q.trim() }) : term.length >= PALETTE_MIN ? t('globalSearch.noResults', { q: q.trim() }) : t('globalSearch.keepTyping', { n: PALETTE_MIN }) }}</p>
                <p v-else-if="total > shown && !subject" class="pal-note">{{ t('globalSearch.andMore', { n: total - shown }) }}</p>
              </div>
            </div>

            <footer class="pal-foot" aria-hidden="true">
              <span v-for="[key, what] in hints" :key="what"><kbd>{{ key }}</kbd> {{ what }}</span>
            </footer>
            <p :id="`${uid}-tab`" class="sr-only">{{ t('palette.tabTells') }}</p>
            <p class="sr-only" role="status" aria-live="polite">{{ said }}</p>
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<style scoped>
/* over the Select panels (2500), under a question of the app (2600) and its notices (3000) */
.pal { position: fixed; inset: 0; z-index: 2550; }
.pal-veil { position: absolute; inset: 0; background: var(--scrim); }
.pal-box { position: relative; width: min(640px, calc(100vw - 24px)); margin: max(12px, min(13vh, 120px)) auto 0; }
.pal-card {
  display: flex; flex-direction: column; overflow: hidden; transform-origin: 0 0;
  background: var(--panel); border: 1px solid var(--border); border-radius: 14px; box-shadow: var(--shadow-2); outline: none;
}
/* on its way the card is cut to a shape its own border and shadow do not have: these follow the cut */
.moving .pal-box { filter: drop-shadow(0 0 0.6px var(--muted)) drop-shadow(0 6px 14px rgb(0 0 0 / 0.28)); }

/* «search» in its name: the finishes draw no field inside a search box, the box is the field */
.pal-search { display: flex; align-items: center; gap: 12px; height: 54px; padding: 0 16px 0 18px; border-bottom: 1px solid var(--border-soft); }
.pal-lens { flex: none; color: var(--muted); }
.pal-input {
  flex: 1; min-width: 0; height: 100%; padding: 0; border: 0; border-radius: 0; background: none; box-shadow: none; outline: none;
  color: var(--text); font-size: 16px;
}
.pal-input:focus, .pal-input:focus-visible { border: 0; box-shadow: none; outline: none; }
.pal-input::placeholder { color: var(--muted); }
.pal-wait { flex: none; color: var(--muted); animation: spin 1s linear infinite, pal-late 0.15s 0.2s ease-out backwards; }
@keyframes pal-late { from { opacity: 0; } }
/* the object whose actions are listed: pressed, it is put down */
.pal-on {
  display: inline-flex; align-items: center; gap: 6px; flex: none; max-width: 46%; padding: 4px 8px; cursor: pointer;
  border-radius: var(--radius-small); background: var(--tint-accent); color: var(--accent-hi); font-size: 12.5px; font-weight: 500;
}
.pal-on > span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.pal-on > svg { flex: none; }

/* one height, whatever is found: nothing grows, shrinks or jumps while one types */
.pal-list { height: min(416px, calc(100vh - 2 * max(12px, min(13vh, 120px)) - 90px)); overflow-y: auto; overscroll-behavior: contain; scrollbar-width: thin; }
.pal-rows { position: relative; padding: 6px 8px 8px; }
.pal-head { padding: 9px 10px 4px; font-size: 11px; font-weight: 600; letter-spacing: 0.04em; text-transform: uppercase; color: var(--muted); }
.pal-n { margin-left: 6px; font-weight: 400; font-variant-numeric: tabular-nums; opacity: 0.8; }
.pal-mark {
  position: absolute; z-index: 0; top: 0; left: 8px; right: 8px; opacity: 0; pointer-events: none;
  border-radius: var(--radius-control); background: var(--tint-accent);
  transition: transform 80ms ease-out;
}
.pal-row {
  position: relative; z-index: 1; display: flex; align-items: center; gap: 11px; height: 38px; padding: 0 10px;
  border-radius: var(--radius-control); color: var(--text); font-size: 13.5px; text-decoration: none; cursor: pointer; user-select: none;
}
.pal-icon { flex: none; color: var(--muted); transition: color var(--dur-tint, 80ms); }
.pal-row.lit .pal-icon { color: var(--accent-hi); }
.pal-name { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.pal-name mark { background: none; color: var(--accent-hi); font-weight: 600; }
.pal-side { display: inline-flex; align-items: center; gap: 4px; flex: none; font-size: 12px; color: var(--muted); }
.pal-side > span { max-width: 170px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.pal-name + :is(.pal-side, .pal-more), .pal-quiet + .pal-side { margin-left: auto; }
.pal-side.detail { font-variant-numeric: tabular-nums; }
.pal-side.on { color: var(--accent-2); }
.pal-side.why { flex: 0 1 auto; min-width: 0; }
.pal-quiet { flex: none; color: var(--muted); }
.pal-row.locked { cursor: not-allowed; }
.pal-row.locked .pal-name, .pal-row.locked .pal-icon { opacity: 0.5; }
/* what can be done with the lit one: under the pointer a press, from the keyboard Tab */
.pal-more {
  display: grid; place-items: center; flex: none; width: 24px; height: 24px; margin-right: -4px;
  border-radius: var(--radius-small); color: var(--muted); opacity: 0;
}
.pal-row.lit .pal-more { opacity: 1; }
.pal-more:hover { background: var(--panel-2); color: var(--text); }
@media (pointer: coarse) { .pal-more { opacity: 1; width: 34px; height: 34px; } .pal-row { height: 44px; } }

.pal-row kbd, .pal-foot kbd {
  min-width: 18px; padding: 0 5px; font: 500 10.5px/17px ui-monospace, SFMono-Regular, Menlo, monospace; text-align: center;
  color: var(--muted); background: var(--panel-2); border: 1px solid var(--border); border-radius: 4px;
}
.pal-foot { display: flex; align-items: center; gap: 16px; height: 34px; padding: 0 18px; border-top: 1px solid var(--border-soft); font-size: 11.5px; color: var(--muted); white-space: nowrap; overflow: hidden; }
.pal-foot > span:last-child { margin-left: auto; }
.pal-note { margin: 0; padding: 12px 10px; font-size: 13px; color: var(--muted); overflow-wrap: anywhere; }
.pal-note.bad { color: var(--danger-text); }
.pal-soon .sk { display: block; height: 12px; }

@media (max-width: 560px) {
  .pal-search { padding: 0 12px; }
  .pal-side:is(.detail, .keys), .pal-foot { display: none; }
  /* the folder stays: without it two objects with the same name are one */
  .pal-side > span { max-width: 104px; }
  .pal-name + .pal-side.detail + .pal-more { margin-left: auto; }
}
@media (prefers-reduced-motion: reduce) { .pal-mark { transition: none; } .pal-wait { animation: none; } }
</style>
