export default {
  // a dashboard or a report opened again (composables/screenCache.ts)
  recall: {
    numbers: 'Données de {time}, mise à jour',
    tileFrom: 'Chiffres de {time}, en cours de relecture',
    pages: 'Pages de {time}, mise à jour',
    oldPages: 'Pages de {time}, non actualisées',
  },
  // the parameters that answer by themselves (composables/reportAutoApply.ts)
  autoApply: {
    slowDashboard: 'Lecture lente ici : appuyez sur « Appliquer »',
    slowReport: 'Rendu lent ici : appuyez sur « Afficher le rapport »',
    reportUpdated: 'Rapport mis à jour',
  },
  // a tile as large as the window (components/dashboard/TileExpand.vue)
  tileZoom: {
    open: 'Agrandir {title}',
    openTitle: 'Agrandir (E)',
    close: 'Fermer',
    closeTitle: 'Fermer (Échap)',
    dialog: '{title}, en grand',
  },
}
