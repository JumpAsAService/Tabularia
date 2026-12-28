export default {
  // the question of a semantic model and its answer (components/semantic/SmQuestion.vue)
  semanticAsk: {
    saveToAsk: 'Salva le modifiche per chiedere',
    notAsked: 'Questa domanda non è ancora stata fatta.',
    stillBefore: 'Domanda fermata: questa è ancora la risposta di prima.',
    // where an answer was read (components/semantic/SmAnswerPath.vue)
    pathAnswer: 'Risposta',
    pathScale: 'scala logaritmica',
    steps: 'Passi eseguiti',
    version: 'Versione da interrogare',
    version_draft: 'Bozza',
    version_published: 'Pubblicata',
    path_instead: 'Letta una tabella di 1 riga invece di una di {all}. | Letta una tabella di {n} righe invece di una di {all}.',
    path_insteadAbout: 'Letta circa 1 riga invece di {all}. | Lette circa {n} righe invece di {all}.',
    path_lighter: 'Letta la tabella materializzata: per questa domanda pesa meno di «{name}».',
    path_chosen: 'Letta la tabella materializzata.',
    path_alone: 'Letta la tabella materializzata: nessun aggregato copre questa domanda.',
    // the values of a hierarchy, opened in the answer (components/semantic/SmAnswerTable.vue)
    openRow: 'Apri {value}',
    closeRow: 'Chiudi {value}',
    closeAll: 'Chiudi tutto',
    rowsUnder: '1 riga sotto {value} | {n} righe sotto {value}',
    rowFailed: '{value} non si è aperto.',
    rowStopped: 'Fermato prima che arrivassero le righe.',
    rowEmpty: 'Nessuna riga sotto {value}.',
    rowCut: 'Ce ne sono altre: si mostrano le prime {n}.',
    totalUnder: '{names}: sotto un valore aperto il totale è quello delle sue righe, non di tutta la domanda.',
    retry: 'Riprova',
    saveToOpen: 'Salva le modifiche per aprire le righe.',
    chainOf: 'Delle righe sotto {value}',
  },
}
