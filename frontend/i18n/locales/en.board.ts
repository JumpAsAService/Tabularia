export default {
  // a dashboard or a report opened again (composables/screenCache.ts)
  recall: {
    numbers: 'Data from {time}, updating',
    tileFrom: 'Numbers from {time}, being read again',
    pages: 'Pages from {time}, updating',
    oldPages: 'Pages from {time}, not updated',
  },
  // the parameters that answer by themselves (composables/reportAutoApply.ts)
  autoApply: {
    slowDashboard: 'Slow to read here: press Apply',
    slowReport: 'Slow to render here: press View report',
    reportUpdated: 'Report updated',
  },
  // what an update changed on a dashboard (composables/dashboardTiles.ts, «changedTiles»)
  tileNews: {
    mark: 'changed {time}',
    markTitle: 'These numbers changed at {time}',
    lit: '{n} tile changed: {titles} | {n} tiles changed: {titles}',
    many: 'Dashboard updated: {n} tile changed | Dashboard updated: {n} tiles changed',
  },
  // a tile as large as the window (components/dashboard/TileExpand.vue)
  tileZoom: {
    keysTitle: 'Dashboard',
    keyOpen: 'Enlarge the tile under the pointer or with the focus',
    keyClose: 'Close the enlarged tile',
    open: 'Enlarge {title}',
    openTitle: 'Enlarge (E)',
    close: 'Close',
    closeTitle: 'Close (Esc)',
    dialog: '{title}, enlarged',
  },
}
