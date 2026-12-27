// Which version is being compared with today's report, and its drawing: asked for with the
// «Compare» button (it is a real computation on the data), kept while the versions' drawer is
// open, called off when another one is asked for. The line over the sheet is
// components/report/ReportCompare.vue's.
import { computed, ref, shallowRef } from 'vue'
import { errMessage } from '~/composables/useApi'
import { compareParams, compareState, hasAiComment } from '~/composables/reportCompare'
import type { ReportDefinition, ReportParams, ReportScreen, ReportState } from '~/composables/useReports'

/** off; on: compared; closing: the line going back to its edge; wiping: a restore took,
 *  and the version covers the sheet until the report is drawn again. */
export type ComparePhase = 'off' | 'on' | 'closing' | 'wiping'

export interface CompareDrawing { pages: string[]; definition: ReportDefinition }

export interface CompareSources {
  definitionOf: (version: number) => Promise<ReportDefinition>
  draw: (def: ReportDefinition, params: ReportParams, state: ReportState | null, signal: AbortSignal) => Promise<ReportScreen>
  /** today's pages read just now (rendered again if they are not); false: they cannot be */
  todayIsFresh: () => Promise<boolean>
  today: () => { definition: ReportDefinition; applied: ReportParams; state: ReportState }
  /** why a comparison cannot be made, in the reader's words */
  words: { comment: () => string; today: () => string }
}

export function useReportCompare(src: CompareSources) {
  const phase = ref<ComparePhase>('off')
  const version = ref<number | null>(null)
  const drawing = shallowRef<CompareDrawing | null>(null)
  const refused = ref<Record<number, string>>({})
  const refreshing = ref(false) // today's pages rendered again for the comparison itself
  const byKeyboard = ref(false)
  const active = computed(() => phase.value === 'on')
  const kept = new Map<string, CompareDrawing>()
  let controller: AbortController | null = null
  // a restore that took: the sheet is wiped and the report drawn again, both to be waited for
  let wiped = false
  let landed = false

  function call() {
    controller?.abort()
    controller = null
  }

  async function start(n: number, keyboard: boolean) {
    call()
    const mine = new AbortController()
    controller = mine
    const gone = () => mine.signal.aborted
    byKeyboard.value = keyboard
    phase.value = 'on'
    version.value = n
    drawing.value = null
    const { [n]: _, ...others } = refused.value
    refused.value = others
    try {
      refreshing.value = true
      let fresh: boolean
      try { fresh = await src.todayIsFresh() } finally { if (controller === mine) refreshing.value = false }
      if (gone()) return
      if (!fresh) return refuse(n, src.words.today())
      const today = src.today()
      const asked = JSON.stringify([n, today.applied, today.state])
      let found = kept.get(asked)
      if (!found) {
        const definition = await src.definitionOf(n)
        if (gone()) return
        if (hasAiComment(definition)) return refuse(n, src.words.comment())
        const screen = await src.draw(definition, compareParams(definition, today.applied),
          compareState(today.definition, definition, today.state), mine.signal)
        if (gone()) return
        found = { pages: screen.pages, definition }
        kept.set(asked, found)
      }
      drawing.value = found
    } catch (e: any) {
      if (!gone()) refuse(n, errMessage(e))
    }
  }

  // the reason goes on the version's row, and no line is drawn
  function refuse(n: number, why: string) {
    refused.value = { ...refused.value, [n]: why }
    end()
  }

  /** The line goes back to its edge (a button, Esc, or today's pages becoming others). */
  function end(keyboard = false) {
    if (phase.value !== 'on') return
    call()
    refreshing.value = false
    byKeyboard.value = keyboard
    phase.value = 'closing'
  }

  /** The server restored the compared version: it takes the whole sheet. */
  function wipe() {
    if (phase.value !== 'on' || !drawing.value) return end()
    call()
    wiped = landed = false
    phase.value = 'wiping'
  }

  function off() {
    phase.value = 'off'
    version.value = null
    drawing.value = null
  }
  function lineDone() {
    if (phase.value === 'closing') off()
    else if (phase.value === 'wiping') { wiped = true; if (landed) off() }
  }
  /** Today's pages are on screen, or will not be: nothing to hide under the wipe any more. */
  function todayLanded() {
    if (phase.value !== 'wiping') return
    landed = true
    if (wiped) off()
  }

  /** The drawer is gone, or the report is: the drawings go with it. */
  function forget() {
    end()
    kept.clear()
    refused.value = {}
  }

  return { phase, version, drawing, refused, refreshing, byKeyboard, active, start, end, wipe, lineDone, todayLanded, off, forget }
}
