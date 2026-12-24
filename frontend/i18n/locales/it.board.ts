export default {
  // a dashboard or a report opened again (composables/screenCache.ts)
  recall: {
    numbers: 'Dati delle {time}, aggiorno',
    tileFrom: 'Numeri delle {time}, in rilettura',
    pages: 'Pagine delle {time}, aggiorno',
    oldPages: 'Pagine delle {time}, non aggiornate',
  },
  // the parameters that answer by themselves (composables/reportAutoApply.ts)
  autoApply: {
    slowDashboard: 'Qui la lettura è lenta: premi «Applica»',
    slowReport: 'Qui il disegno è lento: premi «Mostra report»',
    reportUpdated: 'Report aggiornato',
  },
  // what an update changed on a dashboard (composables/dashboardTiles.ts, «changedTiles»)
  tileNews: {
    mark: 'cambiato {time}',
    markTitle: 'Questi numeri sono cambiati alle {time}',
    lit: 'È cambiato {n} riquadro: {titles} | Sono cambiati {n} riquadri: {titles}',
    many: 'Dashboard aggiornata: {n} riquadro cambiato | Dashboard aggiornata: {n} riquadri cambiati',
  },
  // a tile as large as the window (components/dashboard/TileExpand.vue)
  tileZoom: {
    keysTitle: 'Dashboard',
    keyOpen: 'Ingrandisce il riquadro sotto il puntatore o con il fuoco',
    keyClose: 'Chiude il riquadro ingrandito',
    open: 'Ingrandisci {title}',
    openTitle: 'Ingrandisci (E)',
    close: 'Chiudi',
    closeTitle: 'Chiudi (Esc)',
    dialog: '{title}, ingrandito',
  },
}
