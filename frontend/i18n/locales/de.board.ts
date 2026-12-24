export default {
  // a dashboard or a report opened again (composables/screenCache.ts)
  recall: {
    numbers: 'Daten von {time}, wird aktualisiert',
    tileFrom: 'Zahlen von {time}, werden neu gelesen',
    pages: 'Seiten von {time}, wird aktualisiert',
    oldPages: 'Seiten von {time}, nicht aktualisiert',
  },
  // the parameters that answer by themselves (composables/reportAutoApply.ts)
  autoApply: {
    slowDashboard: 'Hier dauert das Lesen länger: „Anwenden“ drücken',
    slowReport: 'Hier dauert das Rendern länger: „Bericht anzeigen“ drücken',
    reportUpdated: 'Bericht aktualisiert',
  },
  // what an update changed on a dashboard (composables/dashboardTiles.ts, «changedTiles»)
  tileNews: {
    mark: 'geändert {time}',
    markTitle: 'Diese Zahlen haben sich um {time} geändert',
    lit: '{n} Kachel geändert: {titles} | {n} Kacheln geändert: {titles}',
    many: 'Dashboard aktualisiert: {n} Kachel geändert | Dashboard aktualisiert: {n} Kacheln geändert',
  },
  // a tile as large as the window (components/dashboard/TileExpand.vue)
  tileZoom: {
    keysTitle: 'Dashboard',
    keyOpen: 'Kachel unter dem Zeiger oder mit Fokus vergrößern',
    keyClose: 'Vergrößerte Kachel schließen',
    open: '{title} vergrößern',
    openTitle: 'Vergrößern (E)',
    close: 'Schließen',
    closeTitle: 'Schließen (Esc)',
    dialog: '{title}, vergrößert',
  },
}
