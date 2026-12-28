export default {
  // the question of a semantic model and its answer (components/semantic/SmQuestion.vue)
  semanticAsk: {
    saveToAsk: 'Save your changes to ask',
    notAsked: 'This question has not been asked yet.',
    stillBefore: 'Question stopped: this is still the answer to the one before.',
    // where an answer was read (components/semantic/SmAnswerPath.vue)
    pathAnswer: 'Answer',
    pathScale: 'logarithmic scale',
    steps: 'Steps that ran',
    version: 'Version to ask',
    version_draft: 'Draft',
    version_published: 'Published',
    path_instead: 'Read a table of 1 row instead of one of {all}. | Read a table of {n} rows instead of one of {all}.',
    path_insteadAbout: 'Read about 1 row instead of {all}. | Read about {n} rows instead of {all}.',
    path_lighter: 'Read the materialized table: for this question it weighs less than “{name}”.',
    path_chosen: 'Read the materialized table.',
    path_alone: 'Read the materialized table: no aggregate covers this question.',
    // the values of a hierarchy, opened in the answer (components/semantic/SmAnswerTable.vue)
    openRow: 'Open {value}',
    closeRow: 'Close {value}',
    closeAll: 'Close all',
    rowsUnder: '1 row under {value} | {n} rows under {value}',
    rowFailed: '{value} did not open.',
    rowStopped: 'Stopped before its rows came.',
    rowEmpty: 'No rows under {value}.',
    rowCut: 'There are more: the first {n} are shown.',
    totalUnder: '{names}: under an opened value the total is of its own rows, not of the whole question.',
    retry: 'Try again',
    saveToOpen: 'Save your changes to open the rows.',
    chainOf: 'Of the rows under {value}',
  },
}
