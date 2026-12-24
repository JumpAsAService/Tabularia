// Following an answer: what does not let go of it, and where the focus goes with the way back.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { onWayBack } from '../composables/useStickToBottom.ts'

const read = (p) => readFileSync(new URL(`../${p}`, import.meta.url), 'utf8')

test('a zoom lets nothing go, End on the way back goes to the field, a retry does not come in again', () => {
  assert.match(read('composables/useStickToBottom.ts'), /e\.deltaY < 0 && !e\.ctrlKey/)
  assert.equal(onWayBack({ target: { closest: (s) => (s === '.jump' ? {} : null) } }), true)
  assert.equal(onWayBack({ target: { closest: () => null } }), false)
  for (const p of ['pages/chat.vue', 'components/FlowAssistant.vue', 'components/scripting/ScriptAssistant.vue', 'components/bayes/BayesAssistant.vue']) {
    assert.match(read(p), /if \(onWayBack\(e\)\) jumpToEnd\(\)/, p)
  }
  assert.match(read('components/agent/AgentSteps.vue'), /fresh: !g\.failed\.length && justNow/)
})
