export default {
  // the question of a semantic model and its answer (components/semantic/SmQuestion.vue)
  semanticAsk: {
    saveToAsk: 'Guarda los cambios para preguntar',
    notAsked: 'Esta pregunta aún no se ha hecho.',
    stillBefore: 'Pregunta detenida: esta sigue siendo la respuesta a la anterior.',
    // where an answer was read (components/semantic/SmAnswerPath.vue)
    pathAnswer: 'Respuesta',
    pathScale: 'escala logarítmica',
    steps: 'Pasos ejecutados',
    version: 'Versión que se consulta',
    version_draft: 'Borrador',
    version_published: 'Publicada',
    path_instead: 'Se leyó una tabla de 1 fila en lugar de una de {all}. | Se leyó una tabla de {n} filas en lugar de una de {all}.',
    path_insteadAbout: 'Se leyó 1 fila aproximadamente en lugar de {all}. | Se leyeron unas {n} filas en lugar de {all}.',
    path_lighter: 'Se leyó la tabla materializada: para esta pregunta pesa menos que «{name}».',
    path_chosen: 'Se leyó la tabla materializada.',
    path_alone: 'Se leyó la tabla materializada: ningún agregado cubre esta pregunta.',
    // the values of a hierarchy, opened in the answer (components/semantic/SmAnswerTable.vue)
    openRow: 'Abrir {value}',
    closeRow: 'Cerrar {value}',
    closeAll: 'Cerrar todo',
    rowsUnder: '1 fila bajo {value} | {n} filas bajo {value}',
    rowFailed: '{value} no se ha abierto.',
    rowStopped: 'Detenido antes de que llegaran las filas.',
    rowEmpty: 'Ninguna fila bajo {value}.',
    rowCut: 'Hay más: se muestran las {n} primeras.',
    totalUnder: '{names}: bajo un valor abierto, el total es el de sus filas, no el de toda la pregunta.',
    retry: 'Reintentar',
    saveToOpen: 'Guarda los cambios para abrir las filas.',
    chainOf: 'De las filas bajo {value}',
  },
}
