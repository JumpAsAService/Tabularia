// The canvas while something works on it.
export default {
  // the flow assistant's turn, drawn on the canvas as it goes
  assistantWork: {
    changed: 'Su configuración cambia',
    gone: 'Este paso se quitará',
    warned: 'Tal como está, su vista previa falla',
    away: 'El asistente está en «{name}»',
    awayHint: 'Ir adonde trabaja el asistente y seguirlo',
    show: 'Mostrar «{name}» en el lienzo',
  },
  // the tests of the flow, on the nodes they check
  testMarks: {
    of: '{n} de {of}',
    failed: 'Pruebas fallidas en «{name}»: {tests}. Abrir la primera en la lista',
    moreRules: 'y otra regla | y otras {n} reglas',
    moreTests: 'y otra prueba | y otras {n} pruebas',
    show: 'Mostrar «{name}» en el lienzo',
  },
}
