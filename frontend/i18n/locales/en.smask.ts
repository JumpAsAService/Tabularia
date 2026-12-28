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
  },
}
