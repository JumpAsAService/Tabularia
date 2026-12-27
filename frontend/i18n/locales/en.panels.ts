export default {
  handSort: {
    grip: 'Drag to change the order',
    hint: 'By keyboard, {keys} moves the column in focus.',
    place: '{name}: place {n} of {total}',
  },
  choiceFigure: {
    title: 'An example',
    again: 'Show it again',
    left: 'Left',
    right: 'Right',
    there: 'Already there',
    coming: 'Arriving',
    rows: 'row | rows',
    how: {
      inner: 'inner: only the rows with a match',
      left: 'left: all the rows of the left',
      right: 'right: all the rows of the right',
      full: 'full: all the rows of both sides',
      semi: 'semi: with a match, left columns only',
      anti: 'anti: left rows without a match',
      cross: 'cross: every row with every other',
    },
    join: {
      inner: 'Only the rows whose key is in both tables stay.',
      left: 'All the rows of the left stay. Where the right has no such key, its columns are empty.',
      right: 'All the rows of the right stay. Where the left has no such key, its columns are empty.',
      full: 'All the rows of both tables stay. Where there is no match, the other side’s columns are empty.',
      semi: 'The rows of the left whose key is also on the right stay. No column of the right comes in.',
      anti: 'Only the rows of the left whose key is not on the right stay.',
      cross: 'Every row of the left goes with every row of the right: the rows multiply, and no key counts.',
    },
    write: {
      append: 'The rows already there stay and the arriving ones are added, even with the same key (here 2).',
      replace: 'All the rows already there are deleted, then the arriving ones come in.',
      delete_insert: 'The rows whose key is among the arriving ones are deleted (here 2), then all that arrive come in.',
    },
  },
}
