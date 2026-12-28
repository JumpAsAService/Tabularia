export default {
  // the question of a semantic model and its answer (components/semantic/SmQuestion.vue)
  semanticAsk: {
    saveToAsk: 'Enregistrez vos modifications pour interroger',
    notAsked: 'Cette question n’a pas encore été posée.',
    stillBefore: 'Question arrêtée : c’est encore la réponse à la précédente.',
    // where an answer was read (components/semantic/SmAnswerPath.vue)
    pathAnswer: 'Réponse',
    pathScale: 'échelle logarithmique',
    steps: 'Étapes exécutées',
    version: 'Version à interroger',
    version_draft: 'Brouillon',
    version_published: 'Publiée',
    path_instead: 'Lu une table de 1 ligne au lieu d’une de {all}. | Lu une table de {n} lignes au lieu d’une de {all}.',
    path_insteadAbout: 'Environ 1 ligne lue au lieu de {all}. | Environ {n} lignes lues au lieu de {all}.',
    path_lighter: 'La table matérialisée a été lue : pour cette question, elle pèse moins que « {name} ».',
    path_chosen: 'La table matérialisée a été lue.',
    path_alone: 'La table matérialisée a été lue : aucun agrégat ne couvre cette question.',
    // the values of a hierarchy, opened in the answer (components/semantic/SmAnswerTable.vue)
    openRow: 'Ouvrir {value}',
    closeRow: 'Fermer {value}',
    closeAll: 'Tout fermer',
    rowsUnder: '1 ligne sous {value} | {n} lignes sous {value}',
    rowFailed: '{value} ne s’est pas ouvert.',
    rowStopped: 'Arrêté avant l’arrivée des lignes.',
    rowEmpty: 'Aucune ligne sous {value}.',
    rowCut: 'Il y en a d’autres : seules les {n} premières sont affichées.',
    totalUnder: '{names} : sous une valeur ouverte, le total est celui de ses lignes, pas de toute la question.',
    retry: 'Réessayer',
    saveToOpen: 'Enregistrez vos modifications pour ouvrir les lignes.',
    chainOf: 'Pour les lignes sous {value}',
  },
}
