// Which columns of a datasource may be the cursor of an incremental refresh
// (composables/cursorColumns.ts): a number, a date or a timestamp, never text.
// Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'

import { cursorEligible, cursorColumns } from '../composables/cursorColumns.ts'

test('numbers, dates and timestamps may be a cursor', () => {
  for (const dtype of ['Int64', 'Int32', 'UInt8', 'Float64', 'Decimal(18, 2)', 'Date', 'Datetime(time_unit=\'us\', time_zone=None)']) {
    assert.equal(cursorEligible(dtype), true, dtype)
  }
})

test('text, booleans and the rest may not', () => {
  for (const dtype of ['String', 'Utf8', 'Boolean', 'Binary', 'List(Int64)', 'Struct', 'Time', '', null, undefined]) {
    assert.equal(cursorEligible(dtype), false, String(dtype))
  }
})

test('the columns offered keep the datasource\'s order', () => {
  const columns = [{ name: 'id', dtype: 'Int64' }, { name: 'name', dtype: 'String' }, { name: 'created', dtype: 'Datetime(time_unit=\'us\')' }]
  assert.deepEqual(cursorColumns(columns), ['id', 'created'])
  assert.deepEqual(cursorColumns([{ name: 'name', dtype: 'String' }]), [])
})
