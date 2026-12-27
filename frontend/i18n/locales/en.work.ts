// The canvas while something works on it.
export default {
  // the flow assistant's turn, drawn on the canvas as it goes
  assistantWork: {
    changed: 'Its settings change',
    gone: 'This step will be removed',
    warned: 'As it is, its preview fails',
    away: 'The assistant is on “{name}”',
    awayHint: 'Go where the assistant is working, and follow it',
    show: 'Show “{name}” on the canvas',
  },
  // the tests of the flow, on the nodes they check
  testMarks: {
    of: '{n} of {of}',
    failed: 'Tests failed on “{name}”: {tests}. Open the first one in the list',
    moreRules: 'and one more rule | and {n} more rules',
    moreTests: 'and one more test | and {n} more tests',
    show: 'Show “{name}” on the canvas',
  },
}
