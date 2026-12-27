// The canvas while something works on it.
export default {
  // the flow assistant's turn, drawn on the canvas as it goes
  assistantWork: {
    changed: 'Seine Einstellungen ändern sich',
    gone: 'Dieser Schritt wird entfernt',
    warned: 'So, wie er ist, schlägt seine Vorschau fehl',
    away: 'Der Assistent ist bei „{name}“',
    awayHint: 'Dorthin gehen, wo der Assistent arbeitet, und ihm folgen',
    show: '„{name}“ auf der Arbeitsfläche zeigen',
  },
  // the tests of the flow, on the nodes they check
  testMarks: {
    of: '{n} von {of}',
    failed: 'Nicht bestandene Tests an „{name}“: {tests}. Den ersten in der Liste öffnen',
    moreRules: 'und eine weitere Regel | und {n} weitere Regeln',
    moreTests: 'und ein weiterer Test | und {n} weitere Tests',
    show: '„{name}“ auf der Arbeitsfläche zeigen',
  },
}
