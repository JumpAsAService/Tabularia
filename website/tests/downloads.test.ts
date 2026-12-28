// The download links of the landing page and of the guide name the same files, those the
// installer's releases carry. Run: npm test
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { INSTALLER_CHECKSUMS, INSTALLER_FILES, latestFile, systemsFor } from '../app/utils/downloads.ts'
import { site } from '../site.config.mjs'

const guide = readFileSync(new URL('../../docs/deploy/your-computer.md', import.meta.url), 'utf8')

test('the guide links every file of the latest release, with its size, and no other', () => {
  const linked = [...guide.matchAll(/https:\/\/github\.com\/[^)\s]+\/releases\/latest\/download\/[^)\s]+/g)].map(m => m[0])
  const files = Object.values(INSTALLER_FILES)
  const expected = [...files.map(f => f.name), INSTALLER_CHECKSUMS].map(n => latestFile(site.installerRepo, n))
  assert.deepEqual([...new Set(linked)].sort(), expected.sort())
  for (const f of files) assert.ok(guide.includes(`${f.name}\`](${latestFile(site.installerRepo, f.name)}), ${f.mb} MB`), f.name)
})

test('the visitor’s system comes first, and all three are always there', () => {
  assert.deepEqual(systemsFor(null), ['windows', 'macos', 'linux'])
  assert.deepEqual(systemsFor('linux'), ['linux', 'windows', 'macos'])
  assert.deepEqual(systemsFor('macos'), ['macos', 'windows', 'linux'])
})
