// The icon of each kind the trash keeps: the ones Explore's rows have (components/ProjectBrowser.vue).
import { Bookmark, Braces, Cuboid, Database, DatabaseSearch, Dices, FileChartColumn, FileCode2, Folder, LayoutDashboard, NotebookPen, Plug, RadioReceiver, Rows3, Workflow } from 'lucide-vue-next'
import type { TrashKind } from '~/composables/useTrash'

export const TRASH_ICON: Record<TrashKind, any> = {
  folder: Folder,
  flow: Workflow,
  flow_group: Rows3,
  datasource: Database,
  saved_view: Bookmark,
  saved_script: FileCode2,
  sql_script: DatabaseSearch,
  bayes_model: Dices,
  semantic_model: Cuboid,
  notebook: NotebookPen,
  report: FileChartColumn,
  dashboard: LayoutDashboard,
  data_api: Braces,
  connection: Plug,
  // a consumer of a stream: not yet a row of Explore (docs/specs/stream-consumers.md, piece 6)
  stream_consumer: RadioReceiver,
}
