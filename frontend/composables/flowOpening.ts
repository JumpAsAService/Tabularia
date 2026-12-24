// How a saved flow comes onto the canvas. Never seen in this tab: it is waited for, and drawn as it
// arrives. Seen before: what was kept of it (composables/flowCache.ts) is there at the first frame,
// to look at, move about and choose nodes in, while the server is asked again; only its answer opens
// it to changes. Whoever saved over an old copy would undo another person's work, so:
//   - the same definition: the copy was right, and it opens;
//   - another one: it takes the place of the copy, unless something was changed on the canvas
//     meanwhile, and then the person is told and decides;
//   - no answer: the copy stays to be looked at, closed, with a way to ask again;
//   - a refusal (gone, or not theirs any more): the copy goes, and all that was kept with it.
import { ref } from 'vue'
import type { FlowDetail } from '~/composables/useFlows'
import { flowChanges, type FlowChanges, type FlowKept } from '~/composables/flowCache'

/** `asked`: nothing of it to show yet; `kept`: the copy is on the canvas, closed; `ready`: open. */
export type FlowOpening = 'asked' | 'kept' | 'ready'
/** What is told beside «Save» while a copy is on the canvas. */
export type FlowCheck = 'running' | 'failed' | 'newer' | null

export interface FlowOpeningHost {
  kept: FlowKept | undefined
  /** false for a flow that has never been saved: there is nothing to ask */
  saved: boolean
  read: () => Promise<FlowDetail>
  /** the canvas has changes of the person's */
  dirty: () => boolean
  /** the editor was left */
  gone: () => boolean
  draw: (flow: FlowDetail) => void
  /** the copy was right: its name, engine and state are taken from the answer all the same */
  confirm: (flow: FlowDetail) => void
  replace: (flow: FlowDetail, changes: FlowChanges) => void
  refuse: (error: unknown) => void
}

/** Whether an error says nothing of the flow itself: no answer, a server that could not, too many requests. */
export function passingError(e: any): boolean {
  const status = e?.response?.status ?? e?.statusCode
  return !status || status >= 500 || status === 401 || status === 408 || status === 429
}

export function createFlowOpening(host: FlowOpeningHost) {
  const opening = ref<FlowOpening>(!host.saved ? 'ready' : host.kept ? 'kept' : 'asked')
  const check = ref<FlowCheck>(opening.value === 'kept' ? 'running' : null)
  let taking = false // the person asked for the newer one, over what they had changed

  async function ask(): Promise<void> {
    if (opening.value === 'ready') return
    const copy = opening.value === 'kept'
    let flow: FlowDetail
    try {
      flow = await host.read()
    } catch (e) {
      if (host.gone()) return
      if (copy && passingError(e)) check.value = 'failed'
      else {
        check.value = null
        host.refuse(e)
      }
      return
    }
    if (host.gone()) return
    try {
      if (!copy) host.draw(flow)
      else if (flow.definition === host.kept!.flow.definition && !taking) host.confirm(flow)
      else if (host.dirty() && !taking) {
        check.value = 'newer'
        return
      } else host.replace(flow, flowChanges(host.kept!.flow.definition, flow.definition))
    } catch (e) { // a definition that cannot be read
      check.value = null
      host.refuse(e)
      return
    }
    check.value = null
    opening.value = 'ready'
  }

  /** «Try again», and «Open the newer one». */
  function again(): Promise<void> {
    if (check.value === 'running') return Promise.resolve()
    taking = check.value === 'newer'
    if (opening.value === 'kept') check.value = 'running'
    return ask()
  }

  return { opening, check, ask, again }
}
