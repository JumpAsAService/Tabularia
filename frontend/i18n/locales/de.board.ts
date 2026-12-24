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
  // a tile as large as the window (components/dashboard/TileExpand.vue)
  tileZoom: {
    open: '{title} vergrößern',
    openTitle: 'Vergrößern (E)',
    close: 'Schließen',
    closeTitle: 'Schließen (Esc)',
    dialog: '{title}, vergrößert',
  },
}
