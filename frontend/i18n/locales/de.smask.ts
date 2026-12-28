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
  },
}
