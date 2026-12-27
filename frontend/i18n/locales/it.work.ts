// The canvas while something works on it.
export default {
  // the flow assistant's turn, drawn on the canvas as it goes
  assistantWork: {
    changed: 'Le sue impostazioni cambiano',
    gone: 'Questo passo sarà tolto',
    warned: 'Così com’è, la sua anteprima non riesce',
    away: 'L’assistente è su «{name}»',
    awayHint: 'Vai dove lavora l’assistente, e seguilo',
    show: 'Mostra «{name}» sul canvas',
  },
  // the tests of the flow, on the nodes they check
  testMarks: {
    of: '{n} di {of}',
    failed: 'Test non passati su «{name}»: {tests}. Apri il primo nell’elenco',
    moreRules: 'e un’altra regola | e altre {n} regole',
    moreTests: 'e un altro test | e altri {n} test',
    show: 'Mostra «{name}» sul canvas',
  },
}
