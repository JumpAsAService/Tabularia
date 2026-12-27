export default {
  handSort: {
    grip: 'Arrastre para cambiar el orden',
    hint: 'Con el teclado, {keys} mueve la columna que tiene el foco.',
    place: '{name}: puesto {n} de {total}',
  },
  choiceFigure: {
    title: 'Un ejemplo',
    again: 'Volver a ver',
    left: 'Izquierda',
    right: 'Derecha',
    there: 'Ya presentes',
    coming: 'Llegan',
    rows: 'fila | filas',
    how: {
      inner: 'inner: solo las filas con coincidencia',
      left: 'left: todas las filas de la izquierda',
      right: 'right: todas las filas de la derecha',
      full: 'full: todas las filas de los dos lados',
      semi: 'semi: con coincidencia, sin la derecha',
      anti: 'anti: izquierda sin coincidencia',
      cross: 'cross: cada fila con todas las demás',
    },
    join: {
      inner: 'Quedan solo las filas cuya clave está en las dos tablas.',
      left: 'Quedan todas las filas de la izquierda. Donde la clave falta a la derecha, sus columnas están vacías.',
      right: 'Quedan todas las filas de la derecha. Donde la clave falta a la izquierda, sus columnas están vacías.',
      full: 'Quedan todas las filas de las dos tablas. Sin coincidencia, las columnas del otro lado están vacías.',
      semi: 'Quedan las filas de la izquierda cuya clave está también a la derecha, sin las columnas de la derecha.',
      anti: 'Quedan solo las filas de la izquierda cuya clave no está a la derecha.',
      cross: 'Cada fila de la izquierda va con cada una de la derecha: se multiplican y ninguna clave cuenta.',
    },
    write: {
      append: 'Las filas ya presentes quedan y las que llegan se añaden, aunque la clave se repita (aquí la 2).',
      replace: 'Se borran todas las filas ya presentes y luego entran las que llegan.',
      delete_insert: 'Se borran las filas cuya clave está entre las que llegan (aquí la 2) y luego entran todas las que llegan.',
    },
  },
}
