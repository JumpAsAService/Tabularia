export default {
  // the question of a semantic model and its answer (components/semantic/SmQuestion.vue)
  semanticAsk: {
    saveToAsk: 'Änderungen speichern, um zu fragen',
    notAsked: 'Diese Frage wurde noch nicht gestellt.',
    stillBefore: 'Frage angehalten: Das ist noch die Antwort auf die vorherige.',
    // where an answer was read (components/semantic/SmAnswerPath.vue)
    pathAnswer: 'Antwort',
    pathScale: 'logarithmische Skala',
    steps: 'Ausgeführte Schritte',
    version: 'Abzufragende Version',
    version_draft: 'Entwurf',
    version_published: 'Veröffentlicht',
    path_instead: 'Gelesen wurde eine Tabelle mit 1 Zeile statt einer mit {all}. | Gelesen wurde eine Tabelle mit {n} Zeilen statt einer mit {all}.',
    path_insteadAbout: 'Etwa 1 Zeile gelesen statt {all}. | Etwa {n} Zeilen gelesen statt {all}.',
    path_lighter: 'Die materialisierte Tabelle wurde gelesen: Für diese Frage wiegt sie weniger als „{name}“.',
    path_chosen: 'Die materialisierte Tabelle wurde gelesen.',
    path_alone: 'Die materialisierte Tabelle wurde gelesen: Kein Aggregat deckt diese Frage ab.',
    // the values of a hierarchy, opened in the answer (components/semantic/SmAnswerTable.vue)
    openRow: '{value} öffnen',
    closeRow: '{value} schließen',
    closeAll: 'Alle schließen',
    rowsUnder: '1 Zeile unter {value} | {n} Zeilen unter {value}',
    rowFailed: '{value} ließ sich nicht öffnen.',
    rowStopped: 'Angehalten, bevor die Zeilen da waren.',
    rowEmpty: 'Keine Zeilen unter {value}.',
    rowCut: 'Es gibt weitere: Die ersten {n} werden angezeigt.',
    totalUnder: '{names}: Unter einem geöffneten Wert gilt die Summe für dessen Zeilen, nicht für die ganze Frage.',
    retry: 'Erneut versuchen',
    saveToOpen: 'Speichern Sie Ihre Änderungen, um die Zeilen zu öffnen.',
    chainOf: 'Zu den Zeilen unter {value}',
  },
}
