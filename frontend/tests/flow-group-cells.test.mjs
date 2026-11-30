// A flow group's Compact cell, without a browser (composables/useFlowGroups.ts): which
// datasources it is offered for, and which cell may not share its step.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

import { compactable, rivalKind } from '../composables/useFlowGroups.ts'

test('a refresh and a compaction of the same datasource may not share a step', () => {
  assert.equal(rivalKind('refresh'), 'compact')
  assert.equal(rivalKind('compact'), 'refresh')
  for (const kind of ['flow', 'script', 'container', 'pushmail', 'sql']) assert.equal(rivalKind(kind), null)
})

test('a Compact cell is offered for what a refresh or a flow writes, never for an uploaded file', () => {
  assert.equal(compactable('database'), true)
  assert.equal(compactable('flow'), true)
  for (const kind of ['file', 'upload', '', null, undefined]) assert.equal(compactable(kind), false)
})

test('every kind of cell has its icon, its label and its catalog section on the page', () => {
  const page = readFileSync(new URL('../pages/flow-group.vue', import.meta.url), 'utf8')
  const kinds = readFileSync(new URL('../composables/useFlowGroups.ts', import.meta.url), 'utf8')
    .match(/export type FlowGroupCellKind = ([^\n]+)/)[1].match(/'(\w+)'/g).map((k) => k.slice(1, -1))
  assert.ok(kinds.includes('compact'))
  for (const table of ['KIND_ICON', 'KIND_LABEL', 'SECTION_LABEL']) {
    const line = page.match(new RegExp(`const ${table} = \\{([^}]+)\\}`))[1]
    for (const kind of kinds) assert.match(line, new RegExp(`\\b${kind}:`), `${table} lacks ${kind}`)
  }
})
