// The first reading of each place of the bar, asked before the click: the pointer (or the focus)
// resting on a link says where one is about to go. The keys are the pages' own
// (composables/lastSeen.ts), so the page finds its answer there, or joins the one on its way.
import { readAhead } from '~/composables/lastSeen'
import { seenKey } from '~/composables/usePagedList'

const FIRST = { limit: 50, offset: 0 }

export function usePagesAhead() {
  const { apiFetch } = useApiClient()
  const flows = useFlows()
  const datasources = useDatasources()
  const connections = useConnections()
  const runs = useRuns()
  const reports = useReports()
  const dashboards = useDashboards()
  const projects = useProjects()
  const list = (name: string, read: () => Promise<unknown>) => () => readAhead(seenKey(name), read)
  const PAGES: Record<string, () => void> = {
    '/': () => readAhead('home', () => apiFetch('/home')),
    '/explore': () => readAhead('projects', () => projects.list()),
    '/flows': list('flows', () => flows.listPaged(FIRST)),
    '/datasources': list('datasources', () => datasources.listPaged(FIRST)),
    '/connections': list('connections', () => connections.listPaged(FIRST)),
    '/runs': list('runs', () => runs.search(FIRST)),
    '/reports': list('reports trending', () => reports.listPaged({ ...FIRST, sort: 'trending' })),
    '/dashboards': list('dashboards trending', () => dashboards.listPaged({ ...FIRST, sort: 'trending' })),
  }
  return (path: string) => PAGES[path]?.()
}
