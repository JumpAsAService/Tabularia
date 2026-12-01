// A flow group's Compact cell, without a browser (composables/useFlowGroups.ts): which
// datasources it is offered for, and which cell may not share its step.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

import { compactable, rivalKinds, rivalMessageKey, syncable } from '../composables/useFlowGroups.ts'

test('of a refresh, a sync and a compaction of the same datasource, no two share a step', () => {
  assert.deepEqual(rivalKinds('refresh').sort(), ['compact', 'sync'])
  assert.deepEqual(rivalKinds('sync').sort(), ['compact', 'refresh'])
  assert.deepEqual(rivalKinds('compact').sort(), ['refresh', 'sync'])
  for (const kind of ['flow', 'script', 'container', 'pushmail', 'sql']) assert.deepEqual(rivalKinds(kind), [])
  // the relation is symmetric
  for (const a of ['refresh', 'sync', 'compact']) for (const b of rivalKinds(a)) assert.ok(rivalKinds(b).includes(a))
})

test('each pair of rivals has its own message, whichever is placed first', () => {
  assert.equal(rivalMessageKey('refresh', 'compact'), 'flowGroups.refreshAndCompact')
  assert.equal(rivalMessageKey('compact', 'refresh'), 'flowGroups.refreshAndCompact')
  assert.equal(rivalMessageKey('refresh', 'sync'), 'flowGroups.refreshAndSync')
  assert.equal(rivalMessageKey('sync', 'refresh'), 'flowGroups.refreshAndSync')
  assert.equal(rivalMessageKey('sync', 'compact'), 'flowGroups.syncAndCompact')
  assert.equal(rivalMessageKey('compact', 'sync'), 'flowGroups.syncAndCompact')
})

test('a Sync cell is offered only for a database datasource read by append', () => {
  assert.equal(syncable({ kind: 'database', refresh_mode: 'append' }), true)
  assert.equal(syncable({ kind: 'database', refresh_mode: 'snapshot' }), false)
  assert.equal(syncable({ kind: 'database' }), false)
  assert.equal(syncable({ kind: 'flow', refresh_mode: 'append' }), false)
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
  assert.ok(kinds.includes('compact') && kinds.includes('sync'))
  for (const table of ['KIND_ICON', 'KIND_LABEL', 'SECTION_LABEL']) {
    const line = page.match(new RegExp(`const ${table} = \\{([^}]+)\\}`))[1]
    for (const kind of kinds) assert.match(line, new RegExp(`\\b${kind}:`), `${table} lacks ${kind}`)
  }
})
