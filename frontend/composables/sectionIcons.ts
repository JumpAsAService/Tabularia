// The icon of each place of the app (composables/appKeys.ts, NAV_SECTIONS), for the bar and the palette.
import type { Component } from 'vue'
import {
  Activity, Cpu, Database, Dices, FileChartColumn, FolderTree, Gauge, History, House, LayoutDashboard, PieChart, Plug,
  ScrollText, Server, Share2, Shield, Sparkles, Terminal, Workflow,
} from 'lucide-vue-next'

export const SECTION_ICONS: Record<string, Component> = {
  home: House, explore: FolderTree, flows: Workflow, datasources: Database, lineage: Share2,
  viewer: PieChart, reports: FileChartColumn, dashboards: LayoutDashboard,
  assistant: Sparkles, connections: Plug, scripting: Terminal, bayes: Dices, runs: History,
  admin: Shield, queue: Cpu, monitoring: Activity, performance: Gauge, cluster: Server, audit: ScrollText,
}
