export default {
  handSort: {
    grip: 'Ziehen, um die Reihenfolge zu ändern',
    hint: 'Mit der Tastatur verschiebt {keys} die fokussierte Spalte.',
    place: '{name}: Platz {n} von {total}',
  },
  choiceFigure: {
    title: 'Ein Beispiel',
    again: 'Noch einmal zeigen',
    left: 'Links',
    right: 'Rechts',
    there: 'Schon da',
    coming: 'Neu',
    rows: 'Zeile | Zeilen',
    how: {
      inner: 'inner: nur Zeilen mit Treffer',
      left: 'left: alle Zeilen von links',
      right: 'right: alle Zeilen von rechts',
      full: 'full: alle Zeilen beider Seiten',
      semi: 'semi: mit Treffer, ohne rechte Spalten',
      anti: 'anti: linke Zeilen ohne Treffer',
      cross: 'cross: jede Zeile mit jeder anderen',
    },
    join: {
      inner: 'Es bleiben nur die Zeilen, deren Schlüssel in beiden Tabellen steht.',
      left: 'Alle linken Zeilen bleiben. Wo der Schlüssel rechts fehlt, sind die rechten Spalten leer.',
      right: 'Alle rechten Zeilen bleiben. Wo der Schlüssel links fehlt, sind die linken Spalten leer.',
      full: 'Alle Zeilen beider Tabellen bleiben. Ohne Treffer sind die Spalten der anderen Seite leer.',
      semi: 'Es bleiben die linken Zeilen, deren Schlüssel auch rechts steht. Keine rechte Spalte kommt dazu.',
      anti: 'Es bleiben nur die linken Zeilen, deren Schlüssel rechts fehlt.',
      cross: 'Jede linke Zeile steht neben jeder rechten: Die Zeilen vervielfachen sich, kein Schlüssel zählt.',
    },
    write: {
      append: 'Die vorhandenen Zeilen bleiben, die neuen kommen dazu, auch bei gleichem Schlüssel (hier 2).',
      replace: 'Alle vorhandenen Zeilen werden gelöscht, dann kommen die neuen hinein.',
      delete_insert: 'Zeilen, deren Schlüssel unter den neuen ist, werden gelöscht (hier 2), dann kommen alle neuen hinein.',
    },
  },
}
