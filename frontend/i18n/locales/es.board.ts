export default {
  // a dashboard or a report opened again (composables/screenCache.ts)
  recall: {
    numbers: 'Datos de las {time}, actualizando',
    tileFrom: 'Cifras de las {time}, leyéndose de nuevo',
    pages: 'Páginas de las {time}, actualizando',
    oldPages: 'Páginas de las {time}, sin actualizar',
  },
  // the parameters that answer by themselves (composables/reportAutoApply.ts)
  autoApply: {
    slowDashboard: 'Aquí la lectura es lenta: pulsa «Aplicar»',
    slowReport: 'Aquí la generación es lenta: pulsa «Ver informe»',
    reportUpdated: 'Informe actualizado',
  },
  // what an update changed on a dashboard (composables/dashboardTiles.ts, «changedTiles»)
  tileNews: {
    mark: 'cambió {time}',
    markTitle: 'Estas cifras cambiaron a las {time}',
    lit: 'Cambió {n} mosaico: {titles} | Cambiaron {n} mosaicos: {titles}',
    many: 'Panel actualizado: {n} mosaico modificado | Panel actualizado: {n} mosaicos modificados',
  },
  // a tile as large as the window (components/dashboard/TileExpand.vue)
  tileZoom: {
    keysTitle: 'Panel',
    keyOpen: 'Ampliar el mosaico bajo el puntero o con el foco',
    keyClose: 'Cerrar el mosaico ampliado',
    open: 'Ampliar {title}',
    openTitle: 'Ampliar (E)',
    close: 'Cerrar',
    closeTitle: 'Cerrar (Esc)',
    dialog: '{title}, ampliado',
  },
}
