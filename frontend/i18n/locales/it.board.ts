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
  // a tile as large as the window (components/dashboard/TileExpand.vue)
  tileZoom: {
    open: 'Ingrandisci {title}',
    openTitle: 'Ingrandisci (E)',
    close: 'Chiudi',
    closeTitle: 'Chiudi (Esc)',
    dialog: '{title}, ingrandito',
  },
}
