// Run: npm test
// The hunt for bugs in the draft / published version, the flows' tests, the JSON export and import and the
// flows from Git: the pure rules, and the places in the editor, Explore and Administration that apply them.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { register } from 'node:module'

register('./alias-hooks.mjs', import.meta.url)
const rules = await import('../composables/flowEditorRules.ts')
const git = await import('../composables/adminGitForm.ts')
const list = await import('../composables/exploreList.ts')

const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8')
const editor = read('../components/FlowEditor.vue')
const toolbar = read('../components/ui/Toolbar.vue')
const panel = read('../components/FlowTestsPanel.vue')
const flowsPage = read('../pages/flows.vue')
const browser = read('../components/ProjectBrowser.vue')
const section = read('../components/admin/GitSection.vue')
const flowsApi = read('../composables/useFlows.ts')

test('an imported node keeps its warning until everything that was empty is filled', () => {
  const output = { connectionId: null, mirrorConnectionId: null, importMissing: { kind: 'connection' } }
  assert.equal(rules.importMissingResolved(output, { connectionId: 3 }), false)
  assert.equal(rules.importMissingResolved(output, { connectionId: 3, mirrorConnectionId: 4 }), true)
  // a setting that was never there is not «empty»
  assert.equal(rules.importMissingResolved({ connectionId: null, importMissing: { kind: 'connection' } }, { connectionId: 3 }), true)
  assert.equal(rules.importMissingResolved({ datasourceId: null, importMissing: { kind: 'datasource' } }, { datasourceId: 9 }), true)
  assert.equal(rules.importMissingResolved({ datasourceId: null, importMissing: { kind: 'datasource' } }, { name: 'x' }), false)
  // the folder reference is among the keys
  assert.ok(rules.IMPORT_REF_KEYS.includes('projectId'))
  assert.equal(rules.importMissingResolved({ projectId: null, importMissing: { kind: 'folder' } }, { projectId: 2 }), true)
  // without the empty ones to look at, any reference filled clears it (as before)
  assert.equal(rules.importMissingResolved({ importMissing: { kind: 'upload' } }, { datasourceId: 5 }), true)
})

test('the reason of a failed download is read from the Blob', async () => {
  const e = { data: new Blob([JSON.stringify({ detail: 'the flow has no nodes' })]), message: 'x' }
  assert.equal(await rules.unwrapBlobError(e), e)
  assert.equal(e.data.detail, 'the flow has no nodes')
  const plain = { data: new Blob(['not json']) }
  await rules.unwrapBlobError(plain)
  assert.ok(plain.data instanceof Blob)
  const none = { message: 'm' }
  assert.equal(await rules.unwrapBlobError(none), none)
  assert.match(flowsApi, /unwrapBlobError\(e\)/)
})

test('the notes the gateway writes itself are translated', () => {
  assert.deepEqual(rules.versionNoteParts('imported from flow.tabularia-flow.json'), { key: 'flows.versionImported', params: { file: 'flow.tabularia-flow.json' } })
  assert.deepEqual(rules.versionNoteParts('imported from file'), { key: 'flows.versionImportedNoName', params: {} })
  assert.equal(rules.versionNoteParts('edited'), null)
  assert.equal(rules.publishMessageKey('published at the upgrade'), 'flows.versionPublishedAtUpgrade')
  assert.equal(rules.publishMessageKey('created by the assistant'), 'flows.versionCreatedByAssistant')
  assert.equal(rules.publishMessageKey('fixed the join'), null)
})

test('the editor runs the draft only for who may edit and only when it differs from the published version', () => {
  assert.equal(rules.runsDraft(true, true, false), true)
  assert.equal(rules.runsDraft(true, false, false), false) // nothing unpublished: the published version is the same
  assert.equal(rules.runsDraft(false, true, false), false) // no right to edit: the published version, RUN is enough
  assert.equal(rules.runsDraft(false, false, false), false)
  assert.equal(rules.runsDraft(false, true, true), true) // a flow from Git is read-only yet runs as its draft
  assert.equal(rules.runsDraft(false, false, true), false)
  assert.match(editor, /runsDraft\(!observerOnly\.value, hasUnpublished\.value, gitManaged\.value\)/)
})

test('Git administration: what a save changes is said first, the stuck commit is shown, the status is polled', () => {
  const s = (o = {}) => ({ enabled: true, mode: 'write', waiting: 0, ...o })
  const d = (o = {}) => ({ mode: 'write', enabled: true, ...o })
  assert.deepEqual(git.adminGitSaveEffects(d({ mode: 'follow' }), s()), ['enterFollow', 'stopWrite']) // writing stops too
  assert.deepEqual(git.adminGitSaveEffects(d({ mode: 'write' }), s({ mode: 'follow' })), ['leaveFollow'])
  assert.deepEqual(git.adminGitSaveEffects(d({ enabled: false }), s()), ['stopWrite'])
  assert.deepEqual(git.adminGitSaveEffects(d({ enabled: false }), s({ mode: 'follow' })), ['leaveFollow'])
  assert.deepEqual(git.adminGitSaveEffects(d({ mode: 'follow' }), s({ enabled: false })), ['enterFollow'])
  assert.deepEqual(git.adminGitSaveEffects(d({ enabled: true }), s()), [])
  assert.deepEqual(git.adminGitSaveEffects(d({ enabled: true }), s({ enabled: false })), ['startWrite'])
  assert.deepEqual(git.adminGitSaveEffects(d(), null), [])
  const w = { id: 1, kind: 'flow', path: 'a.json', message: 'm', last_error: 'boom', attempts: 2 }
  assert.equal(git.adminGitStuck(s({ first_waiting: w })), w)
  assert.equal(git.adminGitStuck(s({ first_waiting: { ...w, attempts: 0 } })), null)
  assert.equal(git.adminGitStuck(s({ mode: 'follow', first_waiting: w })), null)
  assert.equal(git.adminGitStuck(s({ enabled: false, first_waiting: w })), null)
  assert.equal(git.adminGitPolls(s({ mode: 'follow' })), true)
  assert.equal(git.adminGitPolls(s({ waiting: 1 })), true)
  assert.equal(git.adminGitPolls(s({ enabled: false, waiting: 1 })), false)
})

test('Git administration: the section confirms, polls, skips, shows the commit and cleans its timers', () => {
  assert.match(section, /adminGitSaveEffects\(draft\.value, state\.value\)/)
  assert.match(section, /api\.skip\(\)/)
  assert.match(section, /data-testid="git-skip"/)
  assert.match(section, /adminGit\.colCommit/)
  assert.match(section, /for \(const id of later\) clearTimeout\(id\)/)
  assert.equal((section.match(/setTimeout\(/g) ?? []).length, 1) // only inside afterAWhile
  assert.match(read('../composables/useAdminGit.ts'), /'\/admin\/git\/skip'/)
})

test('a flow from Git has no Rename, Move nor Delete in Explore, but keeps Duplicate and Export', () => {
  const ids = (f) => list.rowActions({ kind: 'flow', ...f }).map((a) => a.id)
  assert.ok(ids({}).includes('rename') && ids({}).includes('move') && ids({}).includes('delete'))
  const g = ids({ gitManaged: true })
  for (const gone of ['rename', 'move', 'delete']) assert.ok(!g.includes(gone), gone)
  for (const kept of ['duplicate', 'exportJson', 'history']) assert.ok(g.includes(kept), kept)
  assert.match(browser, /gitManaged: r\.kind === 'flow' && !!r\.raw\.git_managed/)
  assert.match(browser, /data-testid="git-tag"/)
  // the F2 / r key follows the same list
  assert.match(browser, /a\.id === 'rename'/)
  // «Import a flow…» in the New menu under the empty state's condition
  assert.match(browser, /v-if="currentId !== null && target !== null && !\(user\?\.is_observer && !user\?\.is_superuser\)" class="menu-item" @click="pickFlowFile"/)
})

test('the tests run on a saved draft: saved first, nothing goes on when that fails', () => {
  assert.match(editor, /async function saveBeforeTests\(\)/)
  assert.match(editor, /:before-run="saveBeforeTests"/)
  assert.match(panel, /props\.beforeRun && !\(await props\.beforeRun\(\)\)/)
  assert.equal((panel.match(/props\.beforeRun && !\(await props\.beforeRun\(\)\)/g) ?? []).length, 2) // Run tests, Save test (and so «take as expected»)
  assert.match(panel, /expectedMode: x\.expected \? 'keep' : 'clear'/)
})

test('a save under way is not started twice, and the buttons wait for it', () => {
  assert.match(editor, /if \(savingNow\) return savingNow/)
  assert.match(editor, /:saving="saving \|\| opening !== 'ready'"/) // nor before the flow is open to changes (flow-opening.test.mjs)
  assert.match(toolbar, /:disabled="busy \|\| saving"/)
  assert.match(toolbar, /busy \|\| saving \|\| publishing/)
})

test('the editor runs the draft for the flows with control nodes', () => {
  assert.match(editor, /flowsApi\.runNow\(flowId\.value!, 'development', runsDraft\(/)
  assert.match(flowsApi, /draft \? '&draft=1' : ''/)
  assert.doesNotMatch(flowsPage, /runNow\([^)]*true/)
})

test('a flow from Git is read-only in the editor', () => {
  assert.match(editor, /function deniedToGit\(\)/)
  for (const fn of ['async function onUpload', 'function addSource', 'function deleteNodes', 'function removeEdgeById', 'function pasteClip']) {
    const at = editor.indexOf(fn)
    assert.ok(at > 0, fn)
    assert.match(editor.slice(at, at + 400), /deniedToGit\(\)/, fn)
  }
  assert.match(editor, /function linkNodes\([^\n]*LinkMade\) \{\n  if \(deniedToGit\(\)\) return/)
  assert.match(editor, /:read-only="observerOnly \|\| gitManaged"/)
  assert.match(editor, /flowEditor\.gitSaveHint/)
  assert.match(editor, /flowEditor\.gitManagedBranch/)
  assert.match(toolbar, /:readonly="gitManaged"/)
  assert.match(toolbar, /v-if="!gitManaged" @click="emit\('add-op'\)"/)
})

test('Publish says why it is off, and the dialog says the tests are running', () => {
  assert.match(toolbar, /flowPublish\.nothingToPublish/)
  assert.match(toolbar, /aria-describedby="publishWhy \? 'publish-why' : undefined"|:aria-describedby="publishWhy \? 'publish-why' : undefined"/)
  assert.match(editor, /const nothingToPublish = computed/)
  assert.match(editor, /data-testid="publish-running"/)
})

test('the Save tooltip names the key of this keyboard', () => {
  assert.match(toolbar, /keys\.chord\(keys\.mod, 'S'\)/)
  assert.doesNotMatch(toolbar, /\(Ctrl\+S\)/)
})

test('the flows page: promote refreshes the row, the engine is kept for Git flows, forced versions are marked', () => {
  assert.match(flowsPage, /const updated = await flowsApi\.promote\(id, version\)/)
  assert.match(flowsPage, /:disabled="f\.git_managed"/)
  assert.match(flowsPage, /select\.value = f\.production_engine \?\? ''/)
  assert.match(flowsPage, /v\.publish_forced_reason/)
  assert.match(flowsPage, /versionNoteParts\(note\)/)
  assert.match(flowsPage, /aria-describedby="neverPublished\(f\) \? `why-\$\{f\.id\}` : undefined"|:aria-describedby="neverPublished\(f\) \? `why-\$\{f\.id\}` : undefined"/)
})

test('the import window offers no new version for a flow from Git', () => {
  const dialog = read('../components/FlowImportDialog.vue')
  assert.match(dialog, /:disabled="plan\.existing_flow_git_managed"/)
  assert.match(dialog, /flowImport\.versionFromGit/)
  assert.doesNotMatch(dialog, /nameShown \+ ' \(2\)'/)
})

for (const lang of ['en', 'it', 'de', 'es', 'fr']) {
  test(`the ${lang} messages carry the keys of the production-ready pass`, () => {
    const src = read(`../i18n/locales/${lang}.gen.ts`)
    for (const k of ['gitReadOnly', 'gitSaveHint', 'gitManagedBranch', 'nothingToPublish', 'runningTests', 'forcedTag', 'forcedTitle', 'forcedReason',
      'saveDraftFailed', 'versionImported', 'versionImportedNoName', 'versionPublishedAtUpgrade', 'versionFromGit', 'fromGit', 'fromGitTitle',
      'enterFollow', 'leaveFollow', 'stopWrite', 'confirmSkip', 'skipped', 'stuckTitle', 'stuckWhat', 'colCommit', 'startWrite', 'moveWrite', 'moveWriteDropped', 'writeNote', 'confirmSkipRemove', 'confirmSkipAll', 'stuckKind', 'versionCreatedByAssistant']) {
      assert.match(src, new RegExp(`"${k}": `), `${lang} ${k}`)
    }
    assert.doesNotMatch(src, /"asNew": "[^"]*\{name\}/)
  })
}
