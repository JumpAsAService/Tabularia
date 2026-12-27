export default {
  handSort: {
    grip: 'Trascina per cambiare l’ordine',
    hint: 'Da tastiera, {keys} sposta la colonna a fuoco.',
    place: '{name}: posto {n} di {total}',
  },
  choiceFigure: {
    title: 'Un esempio',
    again: 'Rivedi',
    left: 'Sinistra',
    right: 'Destra',
    there: 'Già presenti',
    coming: 'In arrivo',
    rows: 'riga | righe',
    how: {
      inner: 'inner: solo le righe con un riscontro',
      left: 'left: tutte le righe di sinistra',
      right: 'right: tutte le righe di destra',
      full: 'full: tutte le righe delle due parti',
      semi: 'semi: con riscontro, senza la destra',
      anti: 'anti: righe di sinistra senza riscontro',
      cross: 'cross: ogni riga con tutte le altre',
    },
    join: {
      inner: 'Restano solo le righe la cui chiave è in tutte e due le tabelle.',
      left: 'Restano tutte le righe di sinistra. Dove a destra la chiave non c’è, le sue colonne sono vuote.',
      right: 'Restano tutte le righe di destra. Dove a sinistra la chiave non c’è, le sue colonne sono vuote.',
      full: 'Restano tutte le righe delle due tabelle. Dove non c’è riscontro, le colonne dell’altra parte sono vuote.',
      semi: 'Restano le righe di sinistra la cui chiave è anche a destra. Nessuna colonna di destra entra.',
      anti: 'Restano solo le righe di sinistra la cui chiave a destra non c’è.',
      cross: 'Ogni riga di sinistra va accanto a ognuna di destra: le righe si moltiplicano, nessuna chiave conta.',
    },
    write: {
      append: 'Le righe già presenti restano e quelle in arrivo si aggiungono, anche a parità di chiave (qui la 2).',
      replace: 'Tutte le righe già presenti vengono cancellate, poi entrano quelle in arrivo.',
      delete_insert: 'Si cancellano le righe con una chiave fra quelle in arrivo (qui la 2), poi entrano tutte quelle in arrivo.',
    },
  },
}
