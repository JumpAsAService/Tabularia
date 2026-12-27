// The canvas while something works on it.
export default {
  // the flow assistant's turn, drawn on the canvas as it goes
  assistantWork: {
    changed: 'Ses réglages changent',
    gone: 'Cette étape sera retirée',
    warned: 'En l’état, son aperçu échoue',
    away: 'L’assistant est sur « {name} »',
    awayHint: 'Aller là où l’assistant travaille, et le suivre',
    show: 'Montrer « {name} » sur le canevas',
  },
  // the tests of the flow, on the nodes they check
  testMarks: {
    of: '{n} sur {of}',
    failed: 'Tests échoués sur « {name} » : {tests}. Ouvrir le premier dans la liste',
    moreRules: 'et une autre règle | et {n} autres règles',
    moreTests: 'et un autre test | et {n} autres tests',
    show: 'Montrer « {name} » sur le canevas',
  },
}
