// The runs started from this tab, followed wherever one goes meanwhile: the bar keeps a ring for them
// (components/ui/RunBeacon.vue) and the end reaches the page one is on (components/ui/RunsHost.vue).
//
// The API layer tells what starts (`trackRun`, in useFlows, useRuns, useDatasources…) and what the
// pages read of it (`readRuns`). A page that follows its own run goes on doing so, and says how it
// ended as it always did: while it reads, nothing is asked twice and nothing is said twice. The runs
// nobody reads (their page was left, or a command started them) are read here, by one timer that
// stops with the last of them and in a hidden tab.
//
// The state is in the module, in the browser only: this person's, forgotten with them (useAuth's
// forgetPerUserCaches). A reload finds the ones still going in sessionStorage and asks how they are.
import { computed, reactive, shallowRef } from 'vue'
import { failedStep } from '~/composables/failedStep'
import { objectTarget } from '~/composables/exploreList'
import { FIRST_PAUSE_MS, nextPause } from '~/composables/waits'
import type { RunInfo, RunProgress } from '~/composables/useRuns'

export type RunKind = 'flow' | 'import' | 'script' | 'sql' | 'group' | 'model'

/** What the API layer knows when it asks for a run. */
export interface RunAsked {
  kind: RunKind
  /** the object that runs; null with `created` */
  id: number | null
  name?: string
  /** it runs the published version of a flow, which the canvas may have gone past */
  published?: boolean
  /** the answer is the datasource just created: its first import is found through it */
  created?: boolean
}

export interface FlyingRun {
  key: number
  kind: RunKind
  objectId: number | null
  name: string
  published: boolean
  /** null while the gateway has not said it yet */
  runId: number | null
  /** the click: what the person counts from */
  asked: number
  state: 'live' | 'done' | 'failed'
  /** the phase and what it counts; the time shown is counted from the click */
  progress: RunProgress | null
  /** the last looks had no answer: what is shown may no longer be so */
  lost: boolean
  /** how long it took, by the gateway's clock */
  seconds: number | null
  rows: number | null
  error: string
  notes: string | null
  /** the datasource it wrote, when it is one */
  result: number | null
}

type Fetch = <T>(path: string) => Promise<T>
/** A run as any of the lists gives it. */
type Row = Partial<Omit<RunInfo, 'id' | 'progress'>> & { id?: number; run_id?: number; status: string; rows?: number | null; progress?: RunProgress | null }
type Which = { run: number } | { kind: RunKind; id: number }

export interface RunsHost {
  fetch: Fetch
  /** a run nobody else told of has ended */
  tell: (run: FlyingRun) => void
}

/** A page that has read a run less than this ago is following it (its slowest pace is five seconds). */
export const CLAIM_MS = 8000
/** The page that starts a run looks at it first: what it reads, it follows. */
export const GRACE_MS = 1200
const MISSES = 3
/** The timer never spins, whatever the clock says. */
const LEAST_WAIT_MS = 50
/** How long an ended run stays in the bar: said by its page, or gone well. What failed waits to be looked at. */
export const TOLD_STAYS_MS = 4000
export const DONE_STAYS_MS = 60_000
const MOST_ENDED = 6
const STORE = 'tabularia.runs'

const over = (status: string) => status === 'SUCCESS' || status === 'FAILURE'
const time = (iso: string | null | undefined) => (iso ? Date.parse(/[zZ]|[+-]\d\d:?\d\d$/.test(iso) ? iso : `${iso}Z`) : NaN)

/** How much of it is behind, from 0 to 1, when the run counts something; null when nobody can say. */
export function partDone(p: RunProgress | null): number | null {
  if (!p) return null
  const [at, of] = p.phase === 'files' ? [p.file, p.files] : p.phase === 'calls' ? [p.call, p.calls] : []
  if (!at || !of || of < 2) return null
  return Math.min(1, Math.max(0, (at - 1) / of))
}
/** The time inside the ring: two or three characters. */
export function ringTime(ms: number): string {
  const s = Math.max(0, Math.floor(ms / 1000))
  return s < 60 ? `${s}s` : s < 3600 ? `${Math.floor(s / 60)}m` : `${Math.floor(s / 3600)}h`
}
/** «2.4 s», «48 s», «3 min 05 s». */
export function tookText(seconds: number, locale: string): string {
  if (seconds < 9.95) return `${seconds.toLocaleString(locale, { minimumFractionDigits: 1, maximumFractionDigits: 1 })} s`
  const s = Math.round(seconds)
  if (s < 60) return `${s} s`
  const two = (n: number) => String(n).padStart(2, '0')
  return s < 3600 ? `${Math.floor(s / 60)} min ${two(s % 60)} s` : `${Math.floor(s / 3600)} h ${two(Math.floor(s / 60) % 60)} min`
}
/** The engine's own words, without the orchestration's «output: run 606 FAILURE — » in front. */
export const plainError = (error: string | null | undefined) => (error ?? '').replace(/^[\w -]+: run \d+ FAILURE — /, '')

/** Where a run leads and the words that say it: what it wrote, the step it stopped at, or what ran. */
export function runLeads(run: Pick<FlyingRun, 'kind' | 'objectId' | 'name' | 'state' | 'result' | 'error'>): { to: string; words: string } {
  const id = run.objectId ?? 0
  if (run.state === 'done' && run.result !== null) return { to: objectTarget('datasource', run.result), words: 'runsLive.toResult' }
  switch (run.kind) {
    case 'flow': return { to: objectTarget('flow', id), words: run.state === 'failed' && failedStep(run.error) ? 'runsLive.toFailed' : 'runs.open_flow' }
    case 'import': return { to: `/datasources?q=${encodeURIComponent(run.name)}&ds=${id}`, words: 'runs.open_datasource' }
    case 'script': return { to: objectTarget('script', id), words: 'runs.open_script' }
    case 'sql': return { to: objectTarget('sql', id), words: 'runs.open_sqlScript' }
    case 'group': return { to: objectTarget('group', id), words: 'runs.open_group' }
    default: return { to: objectTarget('semantic', id), words: 'runsLive.toModel' }
  }
}

export function createRunsInFlight(clock: () => number = () => Date.now()) {
  const runs = reactive<FlyingRun[]>([])
  const live = computed(() => runs.filter((r) => r.state === 'live'))
  /** what the follower keeps of each: when to look, who else reads it */
  const book = new Map<number, { due: number; pause: number; misses: number; visit: number; readAt: number; readVisit: number; seenLive: number; looking: boolean; leaves: number; asks: number }>()
  let nextKey = 1
  /** one more for each page: what a page read counts while it is on screen */
  let visit = 1
  let host: RunsHost | null = null
  let owner: number | null = null
  let timer: ReturnType<typeof setTimeout> | undefined
  let listening = false
  /** the list is being read, or the keyboard is on the ring: what has ended stays */
  let held = false
  const hidden = () => typeof document !== 'undefined' && document.hidden

  // ── what is kept for a reload ──
  function save() {
    if (typeof sessionStorage === 'undefined' || owner === null) return
    const going = runs.filter((r) => r.state === 'live' && (r.runId !== null || r.objectId !== null))
      .map(({ kind, objectId, name, published, runId, asked }) => ({ kind, objectId, name, published, runId, asked }))
    try {
      if (going.length) sessionStorage.setItem(STORE, JSON.stringify({ user: owner, runs: going }))
      else sessionStorage.removeItem(STORE)
    } catch { /* no storage: a reload forgets them */ }
  }
  function restore() {
    if (typeof sessionStorage === 'undefined' || owner === null) return
    try {
      const kept = JSON.parse(sessionStorage.getItem(STORE) ?? 'null')
      if (kept?.user !== owner) return sessionStorage.removeItem(STORE)
      for (const r of kept.runs ?? []) if (!runs.some((x) => x.runId !== null && x.runId === r.runId)) add(r).due = clock()
    } catch { /* unreadable: nothing to follow */ }
  }

  // ── the list ──
  function add(r: Pick<FlyingRun, 'kind' | 'objectId' | 'name' | 'published' | 'runId' | 'asked'>) {
    const key = nextKey++
    runs.push({ ...r, key, state: 'live', progress: null, lost: false, seconds: null, rows: null, error: '', notes: null, result: null })
    const entry = { due: Infinity, pause: FIRST_PAUSE_MS, misses: 0, visit, readAt: -Infinity, readVisit: 0, seenLive: 0, looking: false, leaves: Infinity, asks: 0 }
    book.set(key, entry)
    return entry
  }
  const byKey = (key: number) => runs.find((r) => r.key === key)
  function drop(key: number) {
    book.delete(key)
    const i = runs.findIndex((r) => r.key === key)
    if (i >= 0) runs.splice(i, 1)
    save()
    plan()
  }
  /** The ended ones were looked at. */
  function clearEnded() {
    for (const r of runs.filter((x) => x.state !== 'live')) drop(r.key)
  }
  /** Only the last ones that ended. */
  function prune() {
    const ended = runs.filter((r) => r.state !== 'live')
    if (!held) for (const old of ended.slice(0, Math.max(0, ended.length - MOST_ENDED))) drop(old.key)
  }
  /** While someone is reading them nothing goes from under their eyes; let go, their time begins again. */
  function hold(on: boolean) {
    if (on === held) return
    held = on
    if (!on) {
      for (const b of book.values()) b.leaves = Math.max(b.leaves, clock() + TOLD_STAYS_MS)
      prune()
    }
    plan()
  }
  function reset() {
    clearTimeout(timer)
    held = false
    runs.splice(0)
    book.clear()
    save()
    if (typeof sessionStorage !== 'undefined') try { sessionStorage.removeItem(STORE) } catch { /* no storage */ }
    owner = null
    listen(false)
  }

  // ── from the API layer ──
  /** In the bar from the click; when it is refused it goes, and the page says why. */
  async function trackRun<T extends object>(what: RunAsked, launch: Promise<T>): Promise<T> {
    if (typeof window === 'undefined') return launch
    add({ kind: what.kind, objectId: what.id, name: what.name ?? '', published: !!what.published, runId: null, asked: clock() })
    const key = nextKey - 1
    try {
      const answer = await launch as T & { id?: number; run_id?: number; name?: string }
      const run = byKey(key), entry = book.get(key)
      if (!run || !entry) return answer
      if (what.created) {
        run.objectId = answer.id ?? null
        run.name = answer.name ?? run.name
      } else {
        run.runId = answer.run_id ?? answer.id ?? null
        for (const old of runs.filter((r) => r.key !== key && r.runId === run.runId)) drop(old.key)
      }
      entry.due = clock() + GRACE_MS
      save()
      plan()
      void nameIt(run)
      return answer
    } catch (e) {
      drop(key)
      throw e
    }
  }
  /** A page reads the runs of something: what it learns is learnt here, and it is the one following them. */
  async function readRuns<T>(which: Which, reading: Promise<T>): Promise<T> {
    const about = () => runs.filter((r) => r.state === 'live' && ('run' in which ? r.runId === which.run : r.kind === which.kind && r.objectId === which.id))
    const page = visit
    // an answer that arrives after its page was left is worth reading, but nobody is following with it
    const claim = () => { if (page === visit) for (const r of about()) { const b = book.get(r.key)!; b.readAt = clock(); b.readVisit = visit } }
    claim()
    const answer = await reading
    if (!about().length) return answer
    claim()
    const rows = (Array.isArray(answer) ? answer : [answer]) as Row[]
    for (const r of about()) {
      const row = r.runId === null ? rows[0] : rows.find((x) => (x.run_id ?? x.id) === r.runId)
      if (row) take(r, row, page === visit)
    }
    return answer
  }

  // ── what is learnt of one ──
  const followedByPage = (b: { readAt: number; readVisit: number }) => b.readVisit === visit && clock() - b.readAt < CLAIM_MS
  function take(run: FlyingRun, row: Row, byPage: boolean) {
    const b = book.get(run.key)
    if (!b || run.state !== 'live') return
    b.misses = 0
    run.lost = false
    if (run.runId === null) { run.runId = row.run_id ?? row.id ?? null; save() }
    if (!over(row.status)) {
      if (byPage) b.seenLive = visit
      run.progress = row.progress ?? run.progress
      return
    }
    // the page following it is about to find out, and to say it
    if (!byPage && followedByPage(b)) return
    const took = time(row.finished_at) - time(row.started_at)
    run.seconds = took >= 0 ? took / 1000 : null
    run.rows = row.rows_written ?? row.rows ?? null
    run.error = plainError(row.error)
    run.notes = row.notes ?? null
    run.result = row.datasource_id ?? (run.kind === 'import' ? run.objectId : null)
    run.progress = null
    // started from this page, or seen going by it: the page says how it ended
    const told = byPage && (b.visit === visit || b.seenLive === visit)
    end(run, b, row.status === 'SUCCESS', told)
    save()
    if (told) { plan(); return }
    void explain(run).then(() => { if (byKey(run.key)) host?.tell(run) })
    plan()
  }
  function end(run: FlyingRun, b: { due: number; leaves: number }, well: boolean, told: boolean) {
    run.state = well ? 'done' : 'failed'
    b.due = Infinity
    b.leaves = told ? clock() + TOLD_STAYS_MS : well ? clock() + DONE_STAYS_MS : Infinity
    prune()
  }

  /** The names are in the runs' list only, where a flow's Outputs are too, each a run of its own. */
  const lately = () => host!.fetch<{ items: RunInfo[] }>('/runs?limit=50&offset=0').then((p) => p.items)
  const nameOf = (r: RunInfo) => r.flow_name || r.group_name || r.sql_script_name || r.script_name || r.source_name || r.publish_name || ''
  async function nameIt(run: FlyingRun) {
    const b = book.get(run.key)
    if (run.name || run.runId === null || !host || !b || b.asks++ > 2) return
    try {
      const row = (await lately()).find((r) => r.id === run.runId)
      if (row && !run.name) { run.name = nameOf(row); save() }
    } catch { /* it is called by its number */ }
  }
  /** What a flow wrote, and which of its steps stopped it. */
  async function explain(run: FlyingRun) {
    if (!host || (run.name && run.kind !== 'flow')) return
    try {
      const items = await lately()
      const own = items.find((r) => r.id === run.runId)
      if (own && !run.name) run.name = nameOf(own)
      if (run.kind !== 'flow') return
      const wrote = items.filter((r) => r.parent_run_id === run.runId && r.kind === 'flow')
      if (run.rows === null && wrote.length) run.rows = wrote.reduce((n, r) => n + (r.rows_written ?? 0), 0)
      const results = new Set(wrote.map((r) => r.datasource_id).filter((id) => id !== null))
      if (results.size === 1) run.result = [...results][0]!
      const broken = wrote.find((r) => r.status === 'FAILURE' && r.error)
      if (broken) run.error = plainError(broken.error)
    } catch { /* what the run says of itself is enough */ }
  }

  // ── the one timer ──
  async function look(run: FlyingRun) {
    const b = book.get(run.key)
    if (!b || b.looking || !host) return
    b.looking = true
    try {
      const row = run.runId === null
        ? (await host.fetch<Row[]>(`/datasources/${run.objectId}/runs`))[0]
        : await host.fetch<Row>(`/runs/${run.runId}`)
      if (row) take(run, row, false)
      else if (clock() - run.asked > 30_000) return drop(run.key) // created without an import
      if (!run.name) void nameIt(run)
    } catch (e: any) {
      const code = e?.response?.status ?? e?.statusCode
      if (code === 403 || code === 404) return drop(run.key) // deleted, or no longer this person's to see
      if (++b.misses >= MISSES) run.lost = true
    } finally {
      b.looking = false
      if (run.state === 'live') {
        b.pause = nextPause(b.pause, run.asked, clock() - run.asked > 600_000 ? 10_000 : 3000)
        b.due = clock() + b.pause
      }
      plan()
    }
  }
  function tick() {
    const now = clock()
    for (const [key, b] of [...book]) {
      const run = byKey(key)
      if (!run) continue
      if (b.leaves <= now && !held) drop(key)
      else if (run.state === 'live' && b.due <= now && !b.looking) {
        if (followedByPage(b)) b.due = b.readAt + CLAIM_MS
        else void look(run)
      }
    }
    plan()
  }
  function plan() {
    clearTimeout(timer)
    listen(book.size > 0)
    if (!host || hidden()) return
    let next = Infinity
    for (const b of book.values()) next = Math.min(next, held ? Infinity : b.leaves, b.looking ? Infinity : b.due)
    if (next < Infinity) timer = setTimeout(tick, Math.max(LEAST_WAIT_MS, next - clock()))
  }
  /** Back on this tab: what a page follows it is about to look at, the rest is looked at now. */
  function shown() {
    if (hidden()) return clearTimeout(timer)
    const now = clock()
    for (const b of book.values()) {
      if (b.readVisit === visit) b.readAt = Math.max(b.readAt, now - CLAIM_MS + GRACE_MS * 2)
      b.due = Math.min(b.due, now)
      b.leaves = Math.max(b.leaves, now + TOLD_STAYS_MS)
    }
    plan()
  }
  function listen(on: boolean) {
    if (typeof document === 'undefined' || on === listening) return
    listening = on
    document[on ? 'addEventListener' : 'removeEventListener']('visibilitychange', shown)
  }

  return {
    runs,
    live,
    trackRun,
    readRuns,
    clearEnded,
    hold,
    reset,
    /** Another page is on screen: whoever followed from the old one is gone. */
    pageChanged() {
      visit++
      for (const b of book.values()) if (b.due < Infinity) b.due = clock() + GRACE_MS
      plan()
    },
    /** The app is there to ask and to tell, for this person. Gives the way to let go. */
    serve(h: RunsHost, user: number) {
      host = h
      if (owner !== null && owner !== user) reset()
      owner = user
      restore()
      save()
      plan()
      return () => { host = null; clearTimeout(timer); listen(false) }
    },
  }
}

const app = createRunsInFlight()
export const flyingRuns = app.runs
export const liveRuns = app.live
export const { trackRun, readRuns } = app
export const runsInFlight = app
export const resetRunsInFlight = app.reset

/** «Go to the failed node»: what the editor of that flow is to point at when it opens. */
export const failureLed = shallowRef<{ flow: number; error: string; published: boolean } | null>(null)
/** Called as one goes where the run leads. */
export function leadThere(run: FlyingRun) {
  failureLed.value = runLeads(run).words === 'runsLive.toFailed' ? { flow: run.objectId!, error: run.error, published: run.published } : null
}
