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
  // a tile as large as the window (components/dashboard/TileExpand.vue)
  tileZoom: {
    open: 'Enlarge {title}',
    openTitle: 'Enlarge (E)',
    close: 'Close',
    closeTitle: 'Close (Esc)',
    dialog: '{title}, enlarged',
  },
}
