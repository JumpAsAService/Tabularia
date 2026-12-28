<script setup lang="ts">
// The semantic model designer (docs/specs/semantic-models.md, «The designer»): two tabs under the bar on
// top (name, state, Save, Verify, Publish, mode). «Diagram» is the model drawn as a canvas: the catalog
// of datasources on the left, the tables as cards joined by arrows in the middle, and on the right the
// measures, hierarchies and row rules with the inspector of what is selected. «Question» tries the
// model: what is dragged to «Rows» and «Values», the filters, the answer.
//
// Saving is explicit, as a SQL script's: Save (Ctrl/Cmd+S) sends the draft with the hash it was opened
// from. A draft with a mistake of shape is refused whole, so the person keeps editing here and the
// gateway's problems are shown on the elements they are about. The question always asks the DRAFT as it
// was saved (an edit is tried before publishing); the page says when it holds changes the answer does
// not have yet. Whoever has only VIEW asks the published version, and a model never published is, for
// them, an empty state.
import { computed, nextTick, onBeforeUnmount, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { onBeforeRouteLeave, onBeforeRouteUpdate } from 'vue-router'
import {
  ArrowLeft, CalendarClock, CircleAlert, CircleCheck, CircleX, Copy, Cuboid, FileJson, LoaderCircle, RefreshCw, RotateCcw, Save, Send, ShieldCheck, Trash2, TriangleAlert, X,
} from 'lucide-vue-next'
import { errMessage } from '~/composables/useApi'
import { keyNames, platformIsMac } from '~/composables/appKeys'
import { useConnections, type ConnectionInfo } from '~/composables/useConnections'
import { useDatasources, type DatasourceInfo } from '~/composables/useDatasources'
import { usePreferredEngine } from '~/composables/useEngine'
import { useFolderPaths } from '~/composables/useFolderPaths'
import { useFormat } from '~/composables/useFormat'
import { useProjects, type Project } from '~/composables/useProjects'
import { useSemanticPreview } from '~/composables/useSemanticPreview'
import { semanticPreviewOn } from '~/composables/semanticPreview'
import SemanticPreviewOff from '~/components/semantic/SemanticPreviewOff.vue'
import { useTrashDays } from '~/composables/useTrash'
import { dropDatasource, freeSpot, nodeHeight, positionsFor, widthOf } from '~/composables/semanticCanvas'
import { datasourceDragOf } from '~/composables/semanticDrag'
import { useAnswerTree } from '~/composables/useAnswerTree'
import type { TreeAsked } from '~/composables/semanticTree'
import { enterPanel, panelWay, rowKeyOf } from '~/composables/semanticPanel'
import { byHand, motionPress } from '~/composables/lastPress'
import { tint } from '~/composables/tint'
import { reducedMotion } from '~/composables/useNodeSlide'
import {
  askFailureAction, hierarchyRenameOf, renameHierarchyInQuestion, attributeKind, attributesOf, askAsOffered, buildAsk, canonical, classifyFailure, lostEditing, isFinalFailure, columnTypeIn, columnsOfTable, emptyQuestion, isAskable, isLoose, looseOf, canvasTables, MAX_LOOSE,
  keyWarningsByTable, keyWarningsOf, modelForSave, placeField, placeHierarchy, positionsOf, pruneQuestion, removeTable, renameInQuestion, renameOf, selectionIn,
  engineChoices, setEngine, setMaterialized, setMode, setPosition, spotOfSelection, tablesOf, withoutDiagram, withoutProblems,
  type PanelQuestion, type SmAskAs, type SmDatasource, type SmModel, type SmPoint, type SmSel,
} from '~/composables/semanticDesign'
import {
  readableDetail, semanticRunLine, semanticStateKey, useSemanticModels,
  type SemanticAnswer, type SemanticAsk, type SemanticModelDetail, type SemanticProblem, type SemanticRun, type SemanticVersionListed, type SemanticWarning,
} from '~/composables/useSemanticModels'
import { FIRST_PAUSE_MS, nextPause } from '~/composables/waits'
import ExpandBody from '~/components/ui/ExpandBody.vue'
import DbDatasourceDialog from '~/components/ui/DbDatasourceDialog.vue'
import ScheduleDialog from '~/components/ui/ScheduleDialog.vue'
import Select from '~/components/ui/Select.vue'
import SkeletonRows from '~/components/ui/SkeletonRows.vue'
import SmCanvas from '~/components/semantic/SmCanvas.vue'
import SmCatalog from '~/components/semantic/SmCatalog.vue'
import SmFields from '~/components/semantic/SmFields.vue'
import SmInspector from '~/components/semantic/SmInspector.vue'
import SmModelParts from '~/components/semantic/SmModelParts.vue'
import SmQuestion from '~/components/semantic/SmQuestion.vue'
import CopyMark from '~/components/ui/CopyMark.vue'
import { useSaved } from '~/composables/useSaved'
import { firstProblem, runSince, sameTables } from '~/composables/semanticStory'
import { useSemanticStory } from '~/composables/useSemanticStory'

definePageMeta({ layout: 'shell', fluid: true })

const { t } = useI18n()
const { confirmAction } = useConfirm()
const fmtx = useFormat()
const toast = useToast()
const route = useRoute()
const api = useSemanticModels()
const dsApi = useDatasources()
const connApi = useConnections()
const projectsApi = useProjects()
const folderPaths = useFolderPaths()
const trashDays = useTrashDays()
const keys = keyNames(platformIsMac())

const id = Number(route.params.id)
const detail = ref<SemanticModelDetail | null>(null)
const versions = ref<SemanticVersionListed[]>([])
const datasources = ref<SmDatasource[]>([])
const projects = ref<Project[]>([])
const loading = ref(true)
// once the model, its versions and the datasources are read: before, the cards would say that theirs is not there
const ready = ref(false)
const loadError = ref('')

// what is on screen, and what was last saved (to tell what is not saved yet)
const model = ref<SmModel>({})
const savedModel = ref('')
const name = ref('')
const description = ref('')
const baseHash = ref('')
// a refusal (403) of a save, a check or a publication: this person can no longer edit the model. The page becomes
// read-only with a message; what they typed stays on screen, unsent.
const lostEdit = ref(false)
const editable = computed(() => !!detail.value?.editable && !lostEdit.value)
const noteRefusal = (f: Parameters<typeof lostEditing>[0]) => {
  if (lostEditing(f)) lostEdit.value = true
}
// the model itself differs from the saved draft, where the cards are put aside: a question would be asked
// of names it does not have yet. Moving a card is a change to save, but no new question.
const savedContent = computed(() => (savedModel.value ? canonical(withoutDiagram(JSON.parse(savedModel.value))) : ''))
const modelDirty = computed(() => editable.value && canonical(withoutDiagram(modelForSave(model.value))) !== savedContent.value)
const layoutDirty = computed(() => editable.value && canonical(modelForSave(model.value)) !== savedModel.value)
const textDirty = computed(() => {
  const d = detail.value
  return !!d && editable.value && (name.value.trim() !== readText.name || description.value !== readText.description)
})
const dirty = computed(() => !!detail.value && editable.value && (layoutDirty.value || textDirty.value))
const folderPath = computed(() => folderPaths.pathOf(detail.value?.project_id ?? null) ?? '')
const folderOf = (projectId: number) => folderPaths.pathOf(projectId) ?? ''

// bumped whenever the page takes a detail as its own (a save, a restore, a reload): a read that began before
// it is about a draft the page no longer holds, and is dropped
let epoch = 0
/** The name and the description as they were read. They are no part of the draft's hash, so a change made elsewhere is no
 * conflict: it takes the place of what is on screen unless the person has typed over it, and only what they typed is sent. */
const readText = reactive({ name: '', description: '' })
function takeText(d: SemanticModelDetail) {
  if (name.value.trim() === readText.name) name.value = d.name
  if (description.value === readText.description) description.value = d.description
  readText.name = d.name
  readText.description = d.description
}
function apply(d: SemanticModelDetail, keepLocal = false) {
  epoch++
  detail.value = d
  lostEdit.value = false
  baseHash.value = d.draft_hash
  savedModel.value = canonical(modelForSave(d.model))
  takeText(d)
  if (!keepLocal) {
    model.value = JSON.parse(JSON.stringify(d.model))
    name.value = d.name
    description.value = d.description
  }
}

const smDatasource = (x: DatasourceInfo): SmDatasource => ({
  id: x.id, name: x.name, project_id: x.project_id, columns: (x.columns ?? []).map((c) => ({ name: c.name, dtype: c.dtype })),
})

// ── loading ──────────────────────────────────────────────────────────────────
const preview = useSemanticPreview()
let loadSeq = 0
/** Reads the model into the page. False when it could not: a page that already shows a model keeps it (and
 * what was typed in it), and the failure is said; with nothing shown yet, the error is the page. */
async function load(): Promise<boolean> {
  const mineLoad = ++loadSeq
  loading.value = true
  try {
    // who may only read sees, and asks, the published version (never the draft, even when that read fails)
    const d = await readableDetail(api, id)
    if (mineLoad !== loadSeq) return true
    apply(d)
    await loadPublishedMode(d)
    const [v, ds, ps] = await Promise.all([
      api.versions(id).catch(() => [] as SemanticVersionListed[]),
      dsApi.list().catch(() => []),
      projectsApi.list().catch(() => [] as Project[]),
    ])
    if (mineLoad !== loadSeq) return true
    versions.value = v
    projects.value = ps
    datasources.value = ds.map(smDatasource)
    ready.value = true
    loadError.value = ''
    lostEdit.value = false
    checkedWarnings.value = null
    // what was selected, or asked, may not be in the draft read now
    selection.value = selectionIn(model.value, selection.value)
    question.value = pruneQuestion(question.value, askedModel.value)
    if (d.published_version != null || d.editable) void ask()
    return true
  } catch (e) {
    if (mineLoad !== loadSeq) return false
    if (detail.value) toast.error(errMessage(e))
    else loadError.value = errMessage(e)
    return false
  } finally {
    if (mineLoad === loadSeq) loading.value = false
  }
}

/** Reads the model again after a failed first read. */
async function retry() {
  loadError.value = ''
  await load()
}

// ── editing ──────────────────────────────────────────────────────────────────
const problems = ref<SemanticProblem[]>([])
const selection = ref<SmSel>(null)
const question = ref<PanelQuestion>(emptyQuestion())

// the view the diagram was left with: the other tab takes its place on the page
const canvasView = ref<{ x: number, y: number, zoom: number } | null>(null)
const tab = ref<'diagram' | 'question'>('diagram')
// what a press on a tab brings fades in; the canvas is never moved to arrive
watch(tab, (to) => { if (motionPress()) void nextTick(() => { const el = document.getElementById(`smpanel-${to}`); if (el) enterPanel(el, 0) }) })
// the tables on the canvas that are not joined to the model: said next to Save, Verify and Publish
const looseCount = computed(() => looseOf(model.value).length)
const looseText = computed(() => (editable.value && looseCount.value ? t('semanticDesigner.looseWarning', { n: looseCount.value }, looseCount.value) : ''))
// the state is cut when its room is short: whole in the tooltip, with the version it was changed after
const stateTitle = computed(() => {
  const d = detail.value
  const since = d?.state === 'modified' && d.published_version != null ? t('semanticDesigner.modifiedSince', { version: d.published_version }) : ''
  return [t(semanticStateKey(d?.state)), since].filter(Boolean).join(' · ')
})

function onEdit(next: SmModel, structural: boolean, sel?: SmSel) {
  // only a rename carries a name over (a new attribute selected while another was is no rename)
  const renamed = renameOf(model.value, next, selection.value, sel)
  const spot = spotOfSelection(model.value, selection.value)
  // a structural edit moves the places the problems were found at: they are no use any more
  problems.value = structural ? [] : spot ? withoutProblems(problems.value, spot.kind, spot.index) : problems.value
  // a question asked of the published version keeps that one's names, whatever happens to the draft
  const mine = !askingPublished.value
  if (mine && renamed && renamed.kind !== 'table') question.value = renameInQuestion(question.value, renamed.from, renamed.to)
  const hRenamed = hierarchyRenameOf(model.value, next)
  if (mine && hRenamed) question.value = renameHierarchyInQuestion(question.value, hRenamed.from, hRenamed.to)
  model.value = next
  if (sel !== undefined) selection.value = sel
  if (mine) question.value = pruneQuestion(question.value, next)
}
/** A loose table come or gone: out of the model, so the problems keep their places and the question stands. */
function onLooseEdit(next: SmModel, sel?: SmSel) {
  model.value = next
  if (sel !== undefined) selection.value = sel
}
/** Only where the cards are changed: the problems stay where they were found, and no new question is made. */
function onLayout(next: SmModel) {
  model.value = next
}
function place(area: 'rows' | 'values' | 'columns', n: string) {
  question.value = placeField(question.value, area, n)
}
function placeLevels(name: string) {
  question.value = placeHierarchy(question.value, askedModel.value, name)
}

const keyWarnings = ref<Record<string, SemanticWarning[]>>({})
const checkedWarnings = ref<SemanticWarning[] | null>(null)
const warnedNow = computed(() => {
  const d = detail.value
  if (!d) return [] as SemanticWarning[]
  return checkedWarnings.value ?? keyWarningsOf(d.last_check, d.draft_hash, d.published_version, d.state, d.editable)
})
watch(warnedNow, (ws) => { keyWarnings.value = Object.fromEntries(keyWarningsByTable(ws)) }, { immediate: true })

// ── saving ───────────────────────────────────────────────────────────────────
const busy = ref<'' | 'save' | 'check' | 'publish' | 'other'>('')
const { saved, tellSaved } = useSaved()
const { saved: justPublished, tellSaved: tellPublished } = useSaved(4000)
const stale = ref<{ hash: string } | null>(null)

/** Saves the draft. True when it is saved (or there was nothing to save). One save at a time: a
 * second one (Ctrl/Cmd+S pressed again) waits for the first, else it would be sent with the hash
 * the first one has just made old, and be taken for someone else's save. */
let saving: Promise<boolean> | null = null
async function save(over = false): Promise<boolean> {
  // the draft is being read again: what is on screen is about to go
  if (loading.value) return false
  while (saving) {
    if (!(await saving)) return false
  }
  saving = saveNow(over)
  try {
    return await saving
  } finally {
    saving = null
  }
}

async function saveNow(over: boolean): Promise<boolean> {
  const d = detail.value
  if (!d || !editable.value) return true
  // over somebody else's draft what is on screen is sent even when nothing was changed here: theirs is not what it shows
  if (!dirty.value && !over) return true
  if (!name.value.trim()) { toast.error(t('sqlScript.nameRequired')); return false }
  const sent = canonical(modelForSave(model.value))
  const was = busy.value
  busy.value = 'save'
  try {
    const kept = await api.update(id, {
      ...(name.value.trim() !== readText.name ? { name: name.value.trim() } : {}),
      ...(description.value !== readText.description ? { description: description.value } : {}),
      model: modelForSave(model.value), base_hash: baseHash.value,
    })
    // what was typed while it was going is not lost: the page keeps its model unless it is the one sent
    const same = canonical(modelForSave(model.value)) === sent
    apply(kept, !same)
    if (!same) savedModel.value = canonical(modelForSave(kept.model))
    stale.value = null
    problems.value = []
    checkedWarnings.value = null
    tellSaved()
    toast.success(t('semanticDesigner.saved'))
    return true
  } catch (e) {
    const f = classifyFailure(e, errMessage)
    noteRefusal(f)
    if (f.kind === 'refused') {
      problems.value = f.problems
      toast.error(f.problems.length ? t('semanticDesigner.refused', { n: f.problems.length }, f.problems.length) : f.message)
    } else if (f.kind === 'stale') {
      stale.value = { hash: f.hash }
    } else if (f.kind === 'conflict') {
      toast.error(f.message)
      await refreshMeta()
    } else {
      toast.error(f.message)
    }
    return false
  } finally {
    busy.value = was
    if (busy.value === 'save') busy.value = ''
  }
}

// the model moved (or was renamed) meanwhile: what the page holds of it is read again, the edits stay
async function refreshMeta() {
  const since = epoch
  try {
    const d = await api.get(id)
    // a save or a reload came in while this was read: it says nothing of the draft the page holds now
    if (since !== epoch) return
    if (!d.editable) {
      // a reader keeps the published version on screen, and has no draft to save over (no «stale» for them);
      // a version published since is read again
      if (d.published_version !== detail.value?.published_version) { void load(); return }
      takeText(d)
      detail.value = { ...d, model: detail.value?.model ?? d.model }
      return
    }
    // an editor's asks follow the draft saved now, or the version published now
    const republished = d.published_version !== detail.value?.published_version
    takeText(d)
    detail.value = d
    if (republished) await loadPublishedMode(d)
    if (d.draft_hash !== baseHash.value) stale.value = { hash: d.draft_hash }
  } catch (e) {
    toast.error(errMessage(e))
  }
}

async function reloadDraft() {
  if (!(await confirmAction(t('semanticDesigner.reloadConfirm'), 'discard'))) return
  // what is on screen is dropped only when the new draft is read; until then nothing of it is saved or published
  busy.value = 'other'
  try {
    if (await load()) {
      stale.value = null
      problems.value = []
    }
  } finally {
    busy.value = ''
  }
}

async function overwrite() {
  if (!stale.value) return
  baseHash.value = stale.value.hash
  stale.value = null
  await save(true)
}

// ── what a check, a publication and a write tell on the diagram ───────────────
const centreEl = ref<HTMLElement | null>(null)
const story = useSemanticStory(() => centreEl.value?.querySelector<HTMLElement>('.smc') ?? null)
// the model changes under it: the light goes, and with other tables the ticks go too
watch(model, (now, was) => story.stop(sameTables(now, was)), { flush: 'sync' })
watch(tab, () => story.stop())
/** Verify or Publish found problems: the first that is about an element is opened, and its card says which it is.
 * A save alone does not (Ctrl/Cmd+S is pressed while writing, and takes nobody elsewhere). */
function openProblem() {
  story.stop(false) // a tick of the check before is no longer true
  const at = firstProblem(model.value, problems.value)
  if (!at) return
  selection.value = at
  void story.drawn(() => story.wrong(at))
}
/** The save that Verify and Publish begin with. Refused for its problems, the first of them is opened. */
async function savedFirst(): Promise<boolean> {
  const had = problems.value
  if (await save()) return true
  if (problems.value !== had) openProblem()
  return false
}

// ── check and publish ────────────────────────────────────────────────────────
async function verify() {
  if (!editable.value || busy.value) return
  if (!(await savedFirst())) return
  busy.value = 'check'
  const sent = savedContent.value
  try {
    const r = await api.check(id, { version: 'draft', keys: true })
    problems.value = r.problems ?? []
    checkedWarnings.value = r.warnings ?? []
    if (r.last_check && detail.value) detail.value = { ...detail.value, last_check: r.last_check }
    if (problems.value.length) toast.error(t('semanticDesigner.checkProblems', { n: problems.value.length }, problems.value.length))
    else if ((r.warnings ?? []).length) toast.warning?.(t('semanticDesigner.checkWarnings', { n: r.warnings.length }, r.warnings.length))
    else toast.success(t('semanticDesigner.checkOk'))
    // told on the diagram only if it is the one that was checked: the draft as it was saved, wherever its cards are now
    if (modelDirty.value || savedContent.value !== sent) return
    if (problems.value.length) openProblem()
    else void story.drawn(() => story.checked(model.value, r.keys))
  } catch (e) {
    const f = classifyFailure(e, errMessage)
    noteRefusal(f)
    if (f.kind === 'refused' && f.problems.length) { problems.value = f.problems; openProblem() }
    toast.error(f.message)
  } finally {
    busy.value = ''
  }
}

async function publish() {
  if (!editable.value || busy.value) return
  // the draft was saved by someone else meanwhile: publishing would send out what this person has not seen
  if (stale.value) return
  if (!(await savedFirst())) return
  busy.value = 'publish'
  problems.value = []
  try {
    const d = await api.publish(id, baseHash.value)
    epoch++
    takeText(d)
    detail.value = d
    savedModel.value = canonical(modelForSave(d.model))
    baseHash.value = d.draft_hash
    checkedWarnings.value = null
    // published is published: the list of versions failing to read is no failure of the publishing
    versions.value = await api.versions(id).catch(() => versions.value)
    await loadPublishedMode(d)
    toast.success(t('semanticModels.published', { name: d.name, version: d.published_version }))
    tellPublished()
    // changed while it went out, the diagram is not what was published
    if (!modelDirty.value) void story.drawn(() => story.published(model.value))
    void ask()
  } catch (e) {
    const f = classifyFailure(e, errMessage)
    noteRefusal(f)
    if (f.kind === 'refused') { problems.value = f.problems; openProblem() }
    else if (f.kind === 'stale') stale.value = { hash: f.hash }
    else if (f.kind === 'conflict') await refreshMeta()
    toast.error(f.message)
  } finally {
    busy.value = ''
  }
}

async function restore(v: SemanticVersionListed) {
  if (!editable.value || busy.value) return
  if (dirty.value && !(await confirmAction(t('semanticDesigner.restoreLosesEdits', { version: v.version }), 'restore'))) return
  else if (!dirty.value && !(await confirmAction(t('semanticModels.restoreConfirm', { version: v.version }), 'restore'))) return
  busy.value = 'other'
  try {
    apply(await api.restore(id, v.version))
    checkedWarnings.value = null
    problems.value = []
    stale.value = null
    selection.value = selectionIn(model.value, selection.value)
    question.value = pruneQuestion(question.value, askedModel.value)
    toast.success(t('semanticModels.restored', { version: v.version }))
  } catch (e) {
    const f = classifyFailure(e, errMessage)
    toast.error(f.message)
    if (f.kind === 'conflict' || f.kind === 'stale') await load()
  } finally {
    busy.value = ''
  }
}

async function duplicate() {
  if (!editable.value || busy.value) return
  if (dirty.value && !(await save())) return
  busy.value = 'other'
  try {
    const copy = await api.duplicate(id)
    navigateTo(`/semantic-models/${copy.id}`)
  } catch (e) {
    toast.error(errMessage(e))
  } finally {
    busy.value = ''
  }
}

// the model as a JSON file (docs/specs/semantic-model-git.md): the draft for who edits it, the published version for
// whoever only reads (the page shows them that one); a version of the list has its own button
async function exportFile(version?: number) {
  const m = detail.value
  if (!m || busy.value) return
  busy.value = 'other'
  try {
    await api.exportFile(id, m.name, version ?? (editable.value ? undefined : m.published_version ?? undefined))
  } catch (e) {
    toast.error(errMessage(e))
  } finally {
    busy.value = ''
  }
}

async function remove() {
  const m = detail.value
  if (!m || busy.value) return
  const ask = t('semanticModels.deleteConfirm', { name: m.name })
  const note = trashDays.value > 0 ? ` ${t('trash.deleteNote', { n: trashDays.value }, trashDays.value)}` : ''
  if (!(await confirmAction(ask + note, 'delete'))) return
  busy.value = 'other'
  try {
    await api.remove(id)
    savedModel.value = canonical(modelForSave(model.value))
    name.value = m.name
    description.value = m.description
    toast.success(t('semanticModels.deleted', { name: m.name }))
    navigateTo(`/explore?folder=${m.project_id}`)
  } catch (e) {
    toast.error(errMessage(e))
  } finally {
    busy.value = ''
  }
}

// ── the table of a materialized model: written from the PUBLISHED version, now, on a schedule, by a flow group ──
// Whether that version is materialized is read from it, not from the draft on screen (which may differ).
const publishedMaterialized = ref(false)
const publishedAggregates = ref<{ name: string, grain: string[] }[]>([])
const publishedAuto = ref(false)
// the whole of it, for a question asked of it: its names are not the draft's
const publishedModel = ref<SmModel | null>(null)
async function loadPublishedMode(d: SemanticModelDetail) {
  if (d.published_version == null) {
    publishedMaterialized.value = false
    publishedAggregates.value = []
    publishedAuto.value = false
    publishedModel.value = null
    runs.value = []
    return
  }
  try {
    const v = d.editable ? await api.version(id, d.published_version) : { model: d.model }
    publishedMaterialized.value = v.model?.mode === 'materialized'
    publishedAggregates.value = Array.isArray(v.model?.aggregates) ? v.model.aggregates : []
    publishedAuto.value = v.model?.auto_aggregates === true
    publishedModel.value = v.model ?? null
  } catch { publishedMaterialized.value = false; publishedAggregates.value = []; publishedAuto.value = false; publishedModel.value = null }
  if (publishedMaterialized.value) await loadRuns()
}
const runs = ref<SemanticRun[]>([])
const lastRun = computed(() => runs.value[0] ?? null)
const running = computed(() => lastRun.value != null && ['PENDING', 'STARTED'].includes(lastRun.value.status))
// a run writes the PUBLISHED version: the joins on screen are said to be at work only when they are that version's
const drawsRun = (w?: SemanticRun | null) => !!w && (w.version == null || w.version === detail.value?.published_version) && sameTables(model.value, publishedModel.value)
// (a run still waiting for a worker writes nothing yet)
const writing = computed(() => lastRun.value?.status === 'STARTED' && drawsRun(lastRun.value))
const launching = ref(false)
let following: number | null = null
let pageGone = false
onUnmounted(() => { pageGone = true })

async function loadRuns() {
  try { runs.value = await api.runs(id, 5) } catch { /* the card keeps what it showed */ }
  if (running.value && lastRun.value) void follow(lastRun.value.run_id)
}
async function refreshNow() {
  if (launching.value || running.value) return
  launching.value = true
  try {
    const run = await api.run(id)
    runs.value = [run, ...runs.value.filter((w) => w.run_id !== run.run_id)]
    void follow(run.run_id)
  } catch (e) {
    toast.error(errMessage(e))
  } finally {
    launching.value = false
  }
}
// checks often at first, then less (composables/waits.ts)
async function follow(runId: number) {
  if (following === runId) return
  following = runId
  const begun = runs.value.find((x) => x.run_id === runId)
  const alias = String(publishedModel.value?.facts?.alias ?? '')
  story.working(alias, runSince(begun?.started_at, performance.now(), Date.now()))
  let delay = FIRST_PAUSE_MS
  const since = Date.now()
  while (!pageGone && following === runId) {
    await new Promise((r) => setTimeout(r, delay))
    delay = nextPause(delay, since, 5000)
    if (pageGone || following !== runId) return
    try { runs.value = await api.runs(id, 5) } catch (e) {
      // the model is gone, or no longer seen: asking again will not mend it
      if (isFinalFailure(e)) { following = null; story.written(alias, 'unknown', '', null); return }
      continue
    }
    if (pageGone) return // how it ends is told where one is now (RunsHost.vue)
    const w = runs.value.find((x) => x.run_id === runId)
    if (!w || w.status === 'SUCCESS' || w.status === 'FAILURE') {
      following = null
      const target = String(model.value.materialized?.name ?? '')
      const how = w?.status === 'SUCCESS' ? 'ok' : w ? 'failed' : 'unknown'
      const why = [t('semanticDesigner.runFailed', { name: target }), w?.error].filter(Boolean).join(': ')
      const onScreen = drawsRun(w) ? model.value : null
      void story.drawn(() => story.written(alias, how, why, onScreen))
      if (w?.status === 'SUCCESS') {
        toast.success(t('semanticDesigner.runSucceeded', { name: target }))
        // the first write makes the datasource: its link shows without reloading the page
        try {
          const d = await api.get(id)
          if (detail.value && !pageGone) detail.value = { ...detail.value, materialized_datasource_id: d.materialized_datasource_id }
        } catch { /* the link comes with the next load */ }
      } else if (w) toast.error(t('semanticDesigner.runFailed', { name: target }))
      return
    }
  }
}
const runLine = (w: SemanticRun): string =>
  semanticRunLine(w, (key, values, plural) => (plural == null ? t(key, values) : t(key, values, plural)), fmtx)
const repeatedKeys = (w: SemanticRun) => w.warnings.filter((x) => x.code === 'key_repeats')
const datasourceLink = computed(() => {
  const dsId = detail.value?.materialized_datasource_id
  const n = String(model.value.materialized?.name ?? '')
  return dsId != null ? `/datasources?q=${encodeURIComponent(n)}&ds=${dsId}` : ''
})
// the schedule: RUN on the folder; it writes with the rights of whoever sets it
const scheduleOpen = ref(false)
const savingSchedule = ref(false)
async function saveSchedule(cron: string) {
  if (savingSchedule.value) return
  savingSchedule.value = true
  try {
    const d = await api.setSchedule(id, cron)
    // only the schedule changed: unsaved edits stay on screen
    if (detail.value) detail.value = { ...detail.value, run_schedule: d.run_schedule, run_scheduled_by: d.run_scheduled_by, next_run_at: d.next_run_at }
    scheduleOpen.value = false
    toast.success(d.run_schedule ? t('flowGroups.scheduleSaved') : t('flowGroups.scheduleCleared'))
  } catch (e) {
    toast.error(errMessage(e))
  } finally {
    savingSchedule.value = false
  }
}

// ── mode and output ──────────────────────────────────────────────────────────
const materialized = computed(() => model.value.mode === 'materialized')
const folderOptions = computed(() => projects.value.map((p) => ({ value: p.id, label: p.name, hint: folderPaths.pathOf(p.parent_id) })))
const modeOptions = computed(() => [
  { value: 'live', label: t('semanticDesigner.modeLive') },
  { value: 'materialized', label: t('semanticDesigner.modeMaterialized') },
])
// the engine the model is asked and written on: the same for whoever asks it, so not anyone's favourite
const { engineCatalog, loadCatalog } = usePreferredEngine()
const engineOptions = computed(() => engineChoices(engineCatalog.value, model.value.engine, {
  byDefault: t('semanticDesigner.engineDefault'),
  unavailable: (label: string) => t('semanticDesigner.engineUnavailable', { engine: label }),
}))
function chooseEngine(engine: string | null) {
  if (!editable.value || (model.value.engine ?? null) === engine) return
  model.value = setEngine(model.value, engine)
}
function chooseMode(mode: 'live' | 'materialized') {
  if (!editable.value || model.value.mode === mode) return
  model.value = setMode(model.value, mode, detail.value?.project_id ?? null)
}
const outName = computed({
  get: () => String(model.value.materialized?.name ?? ''),
  set: (v: string) => { model.value = setMaterialized(model.value, { name: v }) },
})

// ── the question ─────────────────────────────────────────────────────────────
const answer = ref<SemanticAnswer | null>(null)
// the question that answer is of: the one in the wells may have gone on already
const answeredFor = ref<PanelQuestion | null>(null)
const asking = ref(false)
// a change of the question is asked after a pause: until then nothing has been answered, and nothing says it has
const due = ref(false)
// the question was stopped: what is on screen is the answer of the one before it, or nothing
const stopped = ref(false)
// what the question on its way, and the last one answered, were asked with (a change that asks for the same is not asked again)
let goingBody = ''
let goingFor: TreeAsked | null = null
let askedBody = ''
const askError = ref('')
const wantChain = ref(false)
let controller: AbortController | null = null
let askTimer: ReturnType<typeof setTimeout> | null = null
// who edits may ask the published version too: it is the one that reads the model's table and its aggregates
const askPublished = ref(false)
const canAskPublished = computed(() => editable.value && detail.value?.published_version != null && publishedModel.value != null)
const version = computed<'draft' | 'published'>(() => (editable.value && !(askPublished.value && canAskPublished.value) ? 'draft' : 'published'))
const askingPublished = computed(() => editable.value && version.value === 'published')
// what the question is made from (the names offered, their kinds, the row rules): the version asked, not always what is on screen
const askedModel = computed<SmModel>(() => (askingPublished.value && publishedModel.value) || model.value)
const askedSaved = computed<SmModel>(() => (askingPublished.value && publishedModel.value) || (detail.value?.model ?? {}) as SmModel)
watch([askingPublished, publishedModel], ([now], [was]) => {
  if (!now && !was) return
  question.value = pruneQuestion(question.value, askedModel.value)
  void ask()
})
const unpublished = computed(() => !editable.value && detail.value != null && detail.value.published_version == null)
// the answer lacks what is not saved, except where the cards are
const behind = computed(() => version.value === 'draft' && editable.value && dirty.value && (modelDirty.value || textDirty.value))
// «ask as»: offered to whoever edits a model that has row rules (the saved one: that is what is asked)
const askAs = ref<SmAskAs | null>(null)
const canAskAs = computed(() => askAsOffered(askedSaved.value, editable.value))
const findAskAs = (q: string, signal: AbortSignal) => api.askAsCandidates(id, q, signal)
watch(canAskAs, (on) => { if (!on && askAs.value) askAs.value = null })
watch(askAs, () => void ask())
const columnType = computed(() => columnTypeIn(askedModel.value, datasources.value))
const kindOf = (a: string) => attributeKind(askedModel.value, a, columnType.value)

// a question stopped on the engine is stopped before the next one goes there, which has the same place
let halting: Promise<unknown> = Promise.resolve()
const halt = (v: 'draft' | 'published') => { halting = api.cancelQuery(id, v).catch(() => {}) }
async function send(body: SemanticAsk, signal: AbortSignal) {
  await halting
  signal.throwIfAborted()
  return api.query(id, body, signal)
}
// what is open under the rows of the answer: asked in the pauses of the question itself, which goes first
const tree = useAnswerTree({
  send, halt, held: () => asking.value || due.value, explain: () => wantChain.value && editable.value,
  said: (e) => {
    const f = classifyFailure(e, errMessage)
    if (askFailureAction(f, false) === 'show-and-refresh') void refreshMeta()
    return f.message
  },
})
/** Why nothing opens: the draft saved is what is asked, and the page has changes it does not know. */
const treeBlocked = computed(() => (lostEdit.value ? t('semanticDesigner.lostEdit') : version.value === 'draft' && modelDirty.value ? t('semanticAsk.saveToOpen') : ''))

/** `ifNew`: only when it is not the question on screen, or on its way (a filter still without its value changes nothing).
 *  `forChain`: it is the question on screen, asked for its chain. */
async function ask(ifNew = false, forChain = false) {
  if (askTimer) { clearTimeout(askTimer); askTimer = null }
  due.value = false
  const q = question.value
  if (!detail.value || unpublished.value) return
  // the right to edit was lost: the question is made over the draft, and would now go to the published
  // version, which may lack its attributes. Nothing is asked until the page is read again
  if (lostEdit.value) return
  if (!isAskable(q)) {
    // the question going is no longer wanted: its answer must not land after this
    controller?.abort()
    controller = null
    asking.value = false
    stopped.value = false
    answer.value = null
    answeredFor.value = null
    tree.clear()
    askedBody = ''
    askError.value = ''
    return
  }
  // the model the question is made over is the SAVED one: its attributes' kinds are read from it
  const saved = askedSaved.value
  const asked: TreeAsked = { q, model: saved, columnType: columnTypeIn(saved, datasources.value), version: version.value, as: canAskAs.value ? askAs.value : null }
  const body = buildAsk(q, saved, asked.columnType, { version: version.value, explain: wantChain.value && editable.value, as: asked.as })
  const key = JSON.stringify({ ...body, explain: undefined })
  if (ifNew && controller && key === goingBody) { goingFor = asked; return }
  controller?.abort()
  if (ifNew && key === askedBody && (!body.explain || answer.value?.chain)) {
    controller = null
    asking.value = false
    answeredFor.value = q
    tree.reshaped(asked)
    return
  }
  const mine = (controller = new AbortController())
  tree.wait()
  goingBody = key
  goingFor = asked
  asking.value = true
  stopped.value = false
  askError.value = ''
  try {
    const a = await send(body, mine.signal)
    if (controller !== mine) return
    const same = forChain && key === askedBody && JSON.stringify(a.rows) === JSON.stringify(answer.value?.rows)
    // the question may be another by now that asks for the same (its hierarchy changed): the answer is of that one
    const of = goingFor ?? asked
    answer.value = a
    answeredFor.value = of.q
    askedBody = key
    tree.answered(of, a, same)
  } catch (e: any) {
    const f = classifyFailure(e, errMessage)
    // an aborted question is one a newer one took the place of; a 409 of one nobody replaced is the model's
    // (its version moved: it is read again, and says what it is now)
    const what = askFailureAction(f, e?.name === 'AbortError' || mine.signal.aborted)
    if (what === 'ignore') return
    answer.value = null
    answeredFor.value = null
    tree.lost()
    askedBody = ''
    askError.value = f.message
    if (what === 'show-and-refresh') await refreshMeta()
  } finally {
    if (controller === mine) {
      asking.value = false
      controller = null
    }
  }
}

/** Stop: the question running is let go here and stopped on the engine. The answer that was being read stays,
 * and is said to be the one before, also when the question was still in its pause (the rows being opened were what ran). */
function stopAsk() {
  if (askTimer) { clearTimeout(askTimer); askTimer = null }
  const paused = due.value
  due.value = false
  if (!controller && !tree.waits.value) return
  // the rows being opened stop too; the answer they are under is still the right one
  tree.stop()
  if (controller || paused) {
    controller?.abort()
    controller = null
    asking.value = false
    askedBody = ''
    stopped.value = true
  }
  halt(version.value)
}

/** Ask now: with changes not saved yet, they are saved first (when the draft is what is asked). */
async function askNow() {
  if (version.value === 'draft' && dirty.value && !(await save())) return
  await ask()
}

// a question changed by the person is asked again after a pause (the engine is asked once for a few drags)
// With the model changed and not saved, nothing is asked: the saved draft does not know the new names yet,
// and saving asks again (the draft's hash changes).
watch(question, () => {
  if (askTimer) clearTimeout(askTimer)
  due.value = false
  if (!isAskable(question.value)) { void ask(); return }
  if (version.value === 'draft' && modelDirty.value) return
  due.value = true
  askTimer = setTimeout(() => void ask(true), 450)
}, { deep: true })
watch(() => detail.value?.draft_hash, (h, was) => { if (was && h && h !== was) void ask() })
function explain(on: boolean) {
  wantChain.value = on
  askChain()
}
/** The chain shown is of the last question made. Put away, it is only not shown any more; and what came with it is not asked again. */
function askChain() {
  if (!wantChain.value) return
  if (tree.lastOpening.value) tree.askChain()
  else if (answer.value && !answer.value.chain) void ask(false, true)
}
watch(() => tree.lastOpening.value?.key, askChain)

// ── the diagram: datasources, joins, tables ──────────────────────────────────
const colNamesOf = (m: SmModel) => (alias: string) => columnsOfTable(m, datasources.value, alias).map((c) => c.name)
const heightsOf = (m: SmModel) => (alias: string) => nodeHeight(columnsOfTable(m, datasources.value, alias).length, isLoose(m, alias))
const uses = computed(() => {
  const out: Record<number, number> = {}
  for (const tb of canvasTables(model.value)) out[tb.datasource_id] = (out[tb.datasource_id] ?? 0) + 1
  return out
})
const loadingIds = ref<number[]>([])

/** A datasource of the catalog becomes a table: the facts when the model has none, else a loose table, on
 * the canvas and out of the model until the person drags a column between it and a table of the model. */
function addDatasource(dsId: number, _onto: string | null = null, at: SmPoint | null = null) {
  if (!editable.value) return
  const ds = datasources.value.find((d) => d.id === dsId)
  if (!ds) return
  // the gateway keeps at most so many loose tables: said here, not at the save
  if (model.value.facts && looseOf(model.value).length >= MAX_LOOSE) { toast.error(t('semanticDesigner.looseFull', { n: MAX_LOOSE })); return }
  let base = model.value
  // where the cards are is fixed as soon as one is: the others do not move when another comes
  const keep = !!at || Object.keys(positionsOf(base)).length > 0
  if (keep) {
    const now = positionsFor(base, heightsOf(base))
    for (const tb of canvasTables(base)) if (!positionsOf(base)[tb.alias]) base = setPosition(base, tb.alias, now[tb.alias])
  }
  const r = dropDatasource(base, ds)
  let next = r.model
  if (keep) {
    // dropped where the person let go, moved down until it covers no other card
    const h = heightsOf(next)
    const taken = Object.entries(positionsOf(base)).map(([a, p]) => ({ x: p.x, y: p.y, w: widthOf(base, a), h: h(a) }))
    next = setPosition(next, r.alias, at ? freeSpot(taken, at, widthOf(next, r.alias), h(r.alias)) : positionsFor(next, h)[r.alias])
  }
  if (isLoose(next, r.alias)) onLooseEdit(next, { kind: 'table', key: r.alias })
  else onEdit(next, true, { kind: 'table', key: r.alias })
  if (ds.columns.length === 0) void watchColumns(ds.id)
  drawer.value = null
}

/** Takes a table off: a loose one goes at once (nothing hangs from it); one of the model asks first, and goes
 * with what hangs from it. With `toLoose` (a join removed) the tables stay on the canvas, loose. */
function removeTableAsked(alias: string, toLoose = false) {
  void (async () => {
    if (!editable.value) return
    if (isLoose(model.value, alias)) {
      const sel = selection.value
      onLooseEdit(removeTable(model.value, alias).model, sel?.kind === 'table' && sel.key === alias ? null : undefined)
      return
    }
    const r = removeTable(model.value, alias, { toLoose })
    const others = r.tables.filter((x) => x !== alias)
    const what = [
      ...(others.length && !toLoose ? [t('semanticDesigner.removeTablesPart', { tables: others.join(', ') })] : []),
      ...(r.attributes.length ? [t('semanticDesigner.removeAttributesPart', { attributes: r.attributes.join(', ') })] : []),
      ...(r.rules ? [t('semanticDesigner.removeRulesPart', { n: r.rules }, r.rules)] : []),
      ...(r.semi ? [t('semanticDesigner.removeSemiPart', { n: r.semi }, r.semi)] : []),
    ]
    const message = what.length
      ? t(toLoose ? 'semanticDesigner.unjoinConfirmMore' : 'semanticDesigner.removeTableConfirmMore', { alias, what: what.join('; ') })
      : t(toLoose ? 'semanticDesigner.unjoinConfirm' : 'semanticDesigner.removeTableConfirm', { alias })
    if (!(await confirmAction(message, 'remove'))) return
    // the model may have changed while the question was open (the columns of a new datasource came)
    const now = removeTable(model.value, alias, { toLoose })
    const sel = selection.value
    // a hierarchy or a rule is selected by its place, which the removal may have given to another one
    const moved = (sel?.kind === 'hierarchy' && (now.model.hierarchies?.length ?? 0) !== (model.value.hierarchies?.length ?? 0))
      || (sel?.kind === 'rule' && (now.model.row_rules?.length ?? 0) !== (model.value.row_rules?.length ?? 0))
      || (sel?.kind === 'aggregate' && (now.model.aggregates?.length ?? 0) !== (model.value.aggregates?.length ?? 0))
    const kept = moved ? null : selectionIn(now.model, sel)
    onEdit(now.model, true, kept === sel ? undefined : kept)
  })()
}

// the datasources made here from a connection: their columns come when the first ingestion ends
let pollOn = true
const WATCH_EVERY_MS = 3000
const WATCH_FOR_MS = 5 * 60 * 1000
const watching = new Set<number>()
async function watchColumns(dsId: number) {
  // the same datasource dropped twice is watched once
  if (watching.has(dsId)) return
  watching.add(dsId)
  try {
    await watchColumnsNow(dsId)
  } finally {
    watching.delete(dsId)
  }
}
async function watchColumnsNow(dsId: number) {
  if (!loadingIds.value.includes(dsId)) loadingIds.value = [...loadingIds.value, dsId]
  const until = Date.now() + WATCH_FOR_MS
  while (pollOn && Date.now() < until) {
    await new Promise((r) => setTimeout(r, WATCH_EVERY_MS))
    if (!pollOn) return
    try {
      const fresh = (await dsApi.list()).map(smDatasource)
      datasources.value = fresh
      const mine = fresh.find((d) => d.id === dsId)
      if (!mine) break
      if (mine.columns.length) break
    } catch { /* the next turn tries again */ }
  }
  loadingIds.value = loadingIds.value.filter((x) => x !== dsId)
  if (pollOn && datasources.value.find((d) => d.id === dsId)?.columns.length === 0) toast.warning?.(t('semanticDesigner.dsNoColumns'))
}

/** «Refresh» in the catalog: the datasources (and the folders' names) read again, for one made elsewhere
 * after the page opened, or whose columns came later. */
const refreshing = ref(false)
async function refreshDatasources() {
  if (refreshing.value) return
  refreshing.value = true
  try {
    const [ds, ps] = await Promise.all([dsApi.list(), projectsApi.list().catch(() => projects.value)])
    if (pageGone) return
    datasources.value = ds.map(smDatasource)
    projects.value = ps
  } catch {
    if (!pageGone) toast.error(t('semanticDesigner.catalogRefreshFailed'))
  } finally {
    refreshing.value = false
  }
}

const showDb = ref(false)
const dbBusy = ref(false)
const dbError = ref('')
const usableConnections = ref<ConnectionInfo[]>([])
async function openDb() {
  dbError.value = ''
  try {
    usableConnections.value = (await connApi.list()).filter((c) => c.db_type !== 'smtp' && c.db_type !== 'kafka')
  } catch { usableConnections.value = [] }
  showDb.value = true
}
/** Makes the datasource in the model's folder, and puts it on the canvas. */
async function createDatasource(make: (projectId: number) => Promise<DatasourceInfo>, name: string) {
  const folder = detail.value?.project_id
  if (!folder) return
  dbBusy.value = true
  dbError.value = ''
  try {
    const made = await make(folder)
    toast.success(t('projectBrowser.datasourceCreated', { name }))
    showDb.value = false
    datasources.value = (await dsApi.list()).map(smDatasource)
    addDatasource(made.id)
  } catch (e) {
    dbError.value = errMessage(e)
  } finally {
    dbBusy.value = false
  }
}

// ── the bands: drawers on a narrow screen ────────────────────────────────────
const narrow = ref(false)
const drawer = ref<'catalog' | 'panel' | null>(null)
let narrowQuery: MediaQueryList | null = null
const onNarrow = () => { narrow.value = !!narrowQuery?.matches; if (!narrow.value) drawer.value = null }

// ── the panel: the list of the parts, or the one that is open in its place ──
// The list stays on the page, hidden: it is found again where it was left, at the row one comes back from.
const panelEl = ref<HTMLElement | null>(null)
const listEl = ref<HTMLElement | null>(null)
const inspectorEl = ref<HTMLElement | null>(null)
const backEl = ref<HTMLElement | null>(null)
let listTop = 0
let entering: Animation | null = null
// hidden, its rows are nowhere: coming back, they are where they are and do not slide there
let listBack = false
const rowsWay = () => (selection.value || listBack || runsCame || !byHand() ? null : 0)
// the end of a run may change the list of the aggregates, above its button: in sight, the button stays under the hand
let runsCame = false
watch(runs, async () => {
  const panel = panelEl.value
  const top = () => panel?.querySelector('[data-refresh]')?.getBoundingClientRect().top
  const was = selection.value ? undefined : top()
  if (!panel || was === undefined) return
  const box = panel.getBoundingClientRect()
  if (was < box.top || was > box.bottom) return
  runsCame = true
  await nextTick()
  runsCame = false
  panel.scrollTop += (top() ?? was) - was
})
watch([selection, model], async ([sel, now], [was, before]) => {
  const way = panelWay(was, sel, before, now)
  const panel = panelEl.value
  if (way === null || !panel) return
  const focus = document.activeElement
  // the focus on what goes away follows into what comes; on the canvas it stays, where the arrows move the card
  const follow = !!focus && !!(way === 1 ? listEl.value : inspectorEl.value)?.contains(focus)
  if (way === 1) listTop = panel.scrollTop
  listBack = way === -1
  await nextTick()
  listBack = false
  const shown = way === -1 ? listEl.value : inspectorEl.value
  if (!shown || !panelEl.value) return
  panelEl.value.scrollTop = way === -1 ? listTop : 0
  entering?.cancel()
  entering = motionPress() ? enterPanel(shown, way) : null
  if (way !== -1) {
    if (follow) backEl.value?.focus({ preventScroll: true })
    return
  }
  const key = rowKeyOf(before, was)
  const row = key ? shown.querySelector<HTMLElement>(`[data-key="${CSS.escape(key)}"]`) : null
  row?.scrollIntoView({ block: 'nearest' })
  const item = row?.querySelector<HTMLElement>('.item') ?? null
  // the eye finds the row again by its tint, or by the ring of its focus where nothing is to move
  const still = reducedMotion()
  if (follow) (item ?? shown).focus({ preventScroll: true, ...(still && item ? { focusVisible: true } : {}) } as FocusOptions)
  if (item && !still) tint(item)
})

// ── keys and leaving ─────────────────────────────────────────────────────────
function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape' && drawer.value) { drawer.value = null; return }
  if (!(e.ctrlKey || e.metaKey) || e.altKey) return
  if (e.key.toLowerCase() === 's') { e.preventDefault(); void save() } else if (e.key === 'Enter' && !e.shiftKey) {
    // the formula editor keeps Enter for itself; the shortcut is the page's own
    e.preventDefault()
    void askNow()
  }
}
function onBeforeUnload(e: BeforeUnloadEvent) {
  if (!dirty.value) return
  e.preventDefault()
  e.returnValue = ''
}
onMounted(() => {
  narrowQuery = window.matchMedia('(max-width: 900px)')
  onNarrow()
  narrowQuery.addEventListener('change', onNarrow)
  document.addEventListener('keydown', onKey)
  window.addEventListener('beforeunload', onBeforeUnload)
  folderPaths.load()
  void loadIfOn()
})
// a preview: nothing of the model is read while the installation has it switched off
function loadIfOn() {
  return preview.load().then((i) => { if (semanticPreviewOn(i)) { void loadCatalog(); void load() } })
}
onUnmounted(() => {
  pollOn = false
  narrowQuery?.removeEventListener('change', onNarrow)
  document.removeEventListener('keydown', onKey)
  window.removeEventListener('beforeunload', onBeforeUnload)
})
onBeforeUnmount(() => { controller?.abort(); if (askTimer) clearTimeout(askTimer) })
const mayLeave = async () => !dirty.value || await confirmAction(t('sqlScript.leaveConfirm'), 'leave')
onBeforeRouteLeave(mayLeave)
onBeforeRouteUpdate(async (to, from) => to.path === from.path || await mayLeave()) // another model, from the search or a link

const modelProblems = computed(() => problems.value.filter((p) => !p.path || /^(model|format|mode|materialized|facts)/.test(p.path) || !/\[\d+\]/.test(p.path)))
const saveHint = computed(() => `${t('semanticModels.save')} (${keys.chord(keys.mod, 'S')})`)
const askHint = computed(() => `${t('semanticDesigner.ask')} (${keys.chord(keys.mod, keys.enter)})`)
const published = computed(() => detail.value?.published_version ?? null)
</script>

<template>
  <div v-if="preview.failed.value" class="loaderr">
    <p class="err" role="alert" data-semantic-preview-unknown>{{ $t('semanticModels.previewUnknown') }}</p>
    <button type="button" data-retry-preview @click="loadIfOn"><RotateCcw :size="14" /> {{ $t('semanticDesigner.retry') }}</button>
  </div>
  <SemanticPreviewOff v-else-if="preview.settled.value && !preview.on.value" />
  <div v-else-if="preview.on.value" class="sm">
    <div v-if="loadError" class="loaderr">
      <p class="err" role="alert">{{ loadError }}</p>
      <button type="button" data-retry @click="retry"><RotateCcw :size="14" /> {{ $t('semanticDesigner.retry') }}</button>
    </div>
    <SkeletonRows v-else-if="loading && !ready" :rows="5" />

    <template v-else-if="detail">
      <header class="bar">
        <Cuboid :size="18" class="kicon" aria-hidden="true" />
        <input v-model="name" class="qname" type="text" maxlength="120" :readonly="!editable" :aria-label="$t('semanticModels.nameLabel')" :placeholder="$t('semanticModels.nameLabel')">
        <span v-if="folderPath" class="where muted" :title="$t('semanticModels.inFolder', { path: folderPath })">{{ $t('semanticModels.inFolder', { path: folderPath }) }}</span>
        <div v-roving.slide.under class="seg" role="radiogroup" :aria-label="$t('semanticDesigner.mode')">
          <button v-for="o in modeOptions" :key="o.value" type="button" role="radio" :class="{ on: model.mode === o.value || (!model.mode && o.value === 'live') }"
                  :aria-checked="model.mode === o.value || (!model.mode && o.value === 'live')" :disabled="!editable" @click="chooseMode(o.value as 'live' | 'materialized')">{{ o.label }}</button>
        </div>
        <Select class="engine" :model-value="model.engine ?? null" :options="engineOptions" :disabled="!editable"
                :aria-label="$t('semanticDesigner.engine')" :title="$t('semanticDesigner.engineHelp')" data-engine
                @update:model-value="(v: string | null) => chooseEngine(v)" />

        <!-- what the model's state says, in a room that never depends on the words: no control beside it moves -->
        <div class="status">
          <span class="tag" :class="['st', detail.state]" data-state :title="stateTitle"><CopyMark v-if="justPublished && detail.state === 'published'" done :size="12" /> {{ $t(semanticStateKey(detail.state)) }}</span>
          <span class="tag unsaved" :class="{ off: !dirty }" aria-hidden="true">{{ $t('semanticDesigner.unsaved') }}</span>
          <span class="sr-only" role="status">{{ dirty ? $t('semanticDesigner.unsaved') : '' }}</span>
          <span class="loosewarn" role="status" :title="looseText || undefined"><template v-if="looseText"><TriangleAlert :size="13" aria-hidden="true" /> {{ looseText }}</template></span>
        </div>

        <div class="acts">
          <button type="button" class="ib" :disabled="!!busy || (!editable && published == null)" data-export
                  :title="editable ? $t('semanticImport.exportDraftTitle') : $t('semanticImport.exportTitle')" :aria-label="$t('semanticImport.menuExport')" @click="exportFile()">
            <FileJson :size="14" />
          </button>
          <template v-if="editable">
            <button type="button" :disabled="!!busy || !dirty" :title="saveHint" data-save @click="save()">
              <LoaderCircle v-if="busy === 'save'" :size="14" class="spin" /><CopyMark v-else-if="saved" done :size="14" /><Save v-else :size="14" /> {{ $t('semanticModels.save') }}
            </button>
            <button type="button" :disabled="!!busy" data-check @click="verify">
              <LoaderCircle v-if="busy === 'check'" :size="14" class="spin" /><ShieldCheck v-else :size="14" /> {{ $t('semanticDesigner.verify') }}
            </button>
            <button type="button" class="primary" :disabled="!!busy || !!stale" data-publish @click="publish">
              <LoaderCircle v-if="busy === 'publish'" :size="14" class="spin" /><Send v-else :size="14" /> {{ $t('semanticModels.publish') }}
            </button>
            <button type="button" class="ib" :disabled="!!busy" :title="$t('semanticModels.duplicate')" :aria-label="$t('semanticModels.duplicate')" @click="duplicate"><Copy :size="14" /></button>
            <button type="button" class="ib danger" :disabled="!!busy" :title="$t('semanticModels.delete')" :aria-label="$t('semanticModels.delete')" @click="remove"><Trash2 :size="14" /></button>
          </template>
        </div>
      </header>

      <ExpandBody :instant="!byHand()"><div v-if="materialized" class="out">
        <label class="of"><span>{{ $t('semanticDesigner.outName') }}</span>
          <input v-model="outName" type="text" maxlength="120" :readonly="!editable" :placeholder="$t('semanticDesigner.outNamePlaceholder')">
        </label>
        <label class="of"><span>{{ $t('semanticDesigner.outFolder') }}</span>
          <Select :model-value="model.materialized?.project_id ?? null" :options="folderOptions" searchable :disabled="!editable" :aria-label="$t('semanticDesigner.outFolder')"
                  @update:model-value="(v: number) => (model = setMaterialized(model, { project_id: v }))" />
        </label>
        <p class="muted small">{{ $t(model.row_rules?.length ? 'semanticDesigner.outHelpRules' : 'semanticDesigner.outHelp') }}</p>
      </div></ExpandBody>

      <ExpandBody><div v-if="stale" class="banner warn" role="alert">
        <CircleAlert :size="15" aria-hidden="true" />
        <span>{{ $t('semanticDesigner.stale') }}</span>
        <button type="button" :disabled="!!busy" @click="reloadDraft">{{ $t('semanticDesigner.staleReload') }}</button>
        <button type="button" :disabled="!!busy" @click="overwrite">{{ $t('semanticDesigner.staleOverwrite') }}</button>
      </div></ExpandBody>
      <ExpandBody><div v-if="modelProblems.length" class="banner bad" role="alert" data-problems>
        <CircleAlert :size="15" aria-hidden="true" />
        <ul><li v-for="(p, i) in modelProblems" :key="i">{{ p.message }}</li></ul>
      </div></ExpandBody>
      <ExpandBody><p v-if="lostEdit" class="banner bad" role="alert" data-lost-edit>{{ $t('semanticDesigner.lostEdit') }}</p></ExpandBody>
      <ExpandBody><p v-if="!editable && !lostEdit" class="banner" role="note">{{ $t('semanticModels.readOnly') }}</p></ExpandBody>

      <div v-roving.slide class="tabs" role="tablist" :aria-label="$t('semanticDesigner.tabs')">
        <button v-for="o in (['diagram', 'question'] as const)" :id="`smtab-${o}`" :key="o" type="button" role="tab" :aria-selected="tab === o" :aria-controls="`smpanel-${o}`"
                :class="{ on: tab === o }" @click="tab = o">
          {{ o === 'diagram' ? $t('semanticDesigner.tabDiagram') : $t('semanticDesigner.tabQuestion') }}
        </button>
      </div>

      <div v-if="tab === 'diagram'" id="smpanel-diagram" class="work diagram" :class="{ ro: !editable }" role="tabpanel" aria-labelledby="smtab-diagram" :aria-busy="loading">
        <aside v-if="editable" v-show="!narrow || drawer === 'catalog'" class="band" :class="{ drawer: narrow, dleft: narrow }" :aria-label="$t('semanticDesigner.catalogBand')">
          <button v-if="narrow" type="button" class="dclose" :aria-label="$t('semanticDesigner.closePanel')" @click="drawer = null"><X :size="15" /></button>
          <SmCatalog :datasources="datasources" :folder-of="folderOf" :loading-ids="loadingIds" :uses="uses" @add="addDatasource($event)" @database="openDb" :refreshing="refreshing" @refresh="refreshDatasources" />
        </aside>

        <section ref="centreEl" class="band centre" :class="{ writing }" :aria-label="$t('semanticDesigner.canvasBand')" @pointerdown.capture="story.stop()">
          <SmCanvas :model="model" :datasources="datasources" :problems="problems" :key-warnings="keyWarnings" :editable="editable" :selection="selection"
                    :loading-ids="loadingIds" :narrow="narrow" :view="canvasView" @view="canvasView = $event"
                    @edit="onEdit" @layout="onLayout" @select="selection = $event" @drop-datasource="addDatasource" @remove-table="removeTableAsked"
                    @open-catalog="drawer = 'catalog'" @open-panel="drawer = 'panel'" />
        </section>

        <aside v-show="!narrow || drawer === 'panel'" ref="panelEl" class="band right" :class="{ drawer: narrow, dright: narrow }" :aria-label="$t('semanticDesigner.itemBand')">
          <button v-if="narrow" type="button" class="dclose" :aria-label="$t('semanticDesigner.closePanel')" @click="drawer = null"><X :size="15" /></button>
          <div v-show="!selection" ref="listEl" v-rows="{ items: '[data-part], .mp', way: rowsWay() }" class="plist" tabindex="-1">
            <SmModelParts :model="model" :datasources="datasources" :problems="problems" :editable="editable" :selection="selection"
                          :published-version="detail?.published_version ?? null" :published-aggregates="publishedAggregates" :published-auto="publishedAuto" :runs="runs" @edit="onEdit" @select="selection = $event" />
            <div class="mp">
              <h2>{{ $t('semanticDesigner.modelTitle') }}</h2>
              <label class="f"><span>{{ $t('semanticModels.descriptionLabel') }}</span>
                <textarea v-model="description" rows="3" maxlength="2000" :readonly="!editable" />
              </label>
              <dl class="kv">
                <div><dt>{{ $t('semanticModels.tables') }}</dt><dd>{{ (model.facts ? 1 : 0) + (model.tables?.length ?? 0) }}</dd></div>
                <div><dt>{{ $t('semanticModels.attributes') }}</dt><dd>{{ model.attributes?.length ?? 0 }}</dd></div>
                <div><dt>{{ $t('semanticModels.measures') }}</dt><dd>{{ model.measures?.length ?? 0 }}</dd></div>
                <div v-if="detail.published_by" class="wide"><dt>{{ $t('semanticModels.publishedBy') }}</dt><dd>{{ detail.published_by }}</dd></div>
              </dl>
              <p v-if="materialized && model.row_rules?.length" class="muted small">{{ $t('semanticDesigner.rulesMaterialized') }}</p>
              <template v-if="publishedMaterialized && published != null">
                <h2>{{ $t('semanticDesigner.runTableTitle') }}</h2>
                <p v-if="detail.state === 'modified' && !materialized" class="muted small">{{ $t('semanticDesigner.tableDraftLive') }}</p>
                <p v-if="datasourceLink" class="small dsline">
                  <NuxtLink :to="datasourceLink">{{ String(model.materialized?.name ?? '') }}</NuxtLink>
                </p>
                <p v-else class="muted small">{{ $t('semanticDesigner.tableNotYet') }}</p>
                <div v-if="detail.runnable" class="dest-actions">
                  <button type="button" :disabled="launching || running" :title="$t('semanticDesigner.refreshNowTitle')" data-refresh @click="refreshNow">
                    <LoaderCircle v-if="launching || running" :size="13" class="spin" /><RefreshCw v-else :size="13" />
                    {{ $t('semanticDesigner.refreshNow') }}
                  </button>
                  <button type="button" :title="detail.run_schedule ? $t('flowGroups.scheduleTitle', { cron: detail.run_schedule }) : $t('flowGroups.schedule')" data-schedule @click="scheduleOpen = true">
                    <CalendarClock :size="13" />
                    <span v-if="detail.run_schedule" class="cron">{{ detail.run_schedule }}</span>
                    <template v-else>{{ $t('flowGroups.schedule') }}</template>
                  </button>
                </div>
                <div v-if="lastRun" class="lastrun small" :class="lastRun.status.toLowerCase()" role="status">
                  <LoaderCircle v-if="running" :size="13" class="spin" />
                  <CircleCheck v-else-if="lastRun.status === 'SUCCESS'" :size="13" />
                  <CircleX v-else :size="13" />
                  <span>{{ runLine(lastRun) }}</span>
                </div>
                <p v-if="lastRun?.status === 'FAILURE' && lastRun.error" class="err small">{{ lastRun.error }}</p>
                <ul v-if="lastRun && repeatedKeys(lastRun).length" class="rwarn small" :aria-label="$t('semanticDesigner.runWarnings')">
                  <li v-for="(x, i) in repeatedKeys(lastRun)" :key="i">{{ $t('semanticDesigner.runKeyRepeats', { table: x.table ?? '', n: fmtx.count(x.repeated_keys ?? 0) }) }}</li>
                </ul>
                <p v-if="detail.next_run_at && detail.run_schedule" class="muted small">{{ $t('flowGroups.nextRun', { when: fmtx.dateTime(detail.next_run_at) }) }}</p>
                <ul v-if="runs.length > 1" class="runlist small" :aria-label="$t('semanticDesigner.runsTitle')">
                  <li v-for="w in runs.slice(1)" :key="w.run_id" :class="w.status.toLowerCase()">{{ runLine(w) }}</li>
                </ul>
              </template>
              <h2>{{ $t('semanticModels.versionsTitle') }}</h2>
              <p v-if="!versions.length" class="muted small">{{ $t('semanticModels.versionsNone') }}</p>
              <ul v-else v-rows="{ fresh: true }" class="versions">
                <li v-for="v in versions" :key="v.version" :data-key="v.version">
                  <span class="vn">v{{ v.version }}</span>
                  <span class="muted small">{{ fmtx.dateTime(v.created_at) }}<template v-if="v.created_by"> · {{ v.created_by }}</template></span>
                  <span v-if="v.published" class="tag st published">{{ $t('semanticModels.current') }}</span>
                  <button type="button" class="mini" :disabled="!!busy" :title="$t('semanticImport.exportVersionTitle', { version: v.version })" data-export-version @click="exportFile(v.version)"><FileJson :size="12" /> {{ $t('semanticImport.exportVersion') }}</button>
                  <button v-if="editable" type="button" class="mini" :disabled="!!busy" @click="restore(v)"><RotateCcw :size="12" /> {{ $t('semanticModels.restore') }}</button>
                </li>
              </ul>
            </div>
          </div>
          <div v-if="selection" ref="inspectorEl" class="insp">
            <div class="back"><button ref="backEl" type="button" class="linkb" data-back-to-model @click="selection = null"><ArrowLeft :size="13" aria-hidden="true" /> {{ $t('semanticDesigner.backToModel') }}</button></div>
            <SmInspector :model="model" :model-id="id" :datasources="datasources" :folder-of="folderOf" :selection="selection" :problems="problems" :editable="editable"
                         :key-warnings="keyWarnings" @edit="onEdit" @select="selection = $event" @remove-table="removeTableAsked" />
          </div>
        </aside>
        <div v-if="narrow && drawer" class="veil" @click="drawer = null" />
      </div>

      <div v-else id="smpanel-question" class="work question" role="tabpanel" aria-labelledby="smtab-question" :aria-busy="loading">
        <aside class="band" :aria-label="$t('semanticDesigner.fieldsBand')">
          <SmFields :model="askedModel" @place="place" @place-hierarchy="placeLevels" />
        </aside>
        <section class="band centre" :aria-label="$t('semanticDesigner.questionBand')">
          <SmQuestion v-model:question="question" :model="askedModel" :answer="answer" :answered-for="answeredFor" :tree="tree" :blocked="treeBlocked" :loading="asking" :due="due" :stopped="stopped" :error="askError" :unpublished="unpublished" :behind="behind"
                      :can-explain="editable" :version="version" :can-ask-published="canAskPublished" @update:version="askPublished = $event === 'published'" :key-hint="askHint" :kind-of="kindOf"
                      :can-ask-as="canAskAs" :ask-as="askAs" :find-ask-as="findAskAs" @update:ask-as="askAs = $event" @ask="askNow" @stop="stopAsk" @explain="explain" />
        </section>
      </div>

      <ScheduleDialog
        :open="scheduleOpen" :title="name" :subtitle="$t('semanticDesigner.scheduleSubtitle')" :current="detail?.run_schedule ?? null"
        :busy="savingSchedule" @save="saveSchedule" @cancel="scheduleOpen = false"
      />

      <DbDatasourceDialog
        :open="showDb" :connections="usableConnections" :error="dbError" :busy="dbBusy"
        @confirm="(d) => createDatasource((f) => dsApi.createDb(f, d), d.name)"
        @confirm-sharepoint="(d) => createDatasource((f) => dsApi.createSharePoint(f, d), d.name)"
        @confirm-sftp="(d) => createDatasource((f) => dsApi.createSftp(f, d), d.name)"
        @confirm-s3="(d) => createDatasource((f) => dsApi.createS3(f, d), d.name)"
        @confirm-api="(d) => createDatasource((f) => dsApi.createApi(f, d), d.name)"
        @confirm-gsheets="(d) => createDatasource((f) => dsApi.createGsheets(f, d), d.name)"
        @cancel="showDb = false"
      />
    </template>
  </div>
</template>

<style scoped>
.sm { display: flex; flex-direction: column; gap: 8px; flex: none; min-height: 460px; height: calc(100vh - 52px - 44px); height: calc(100dvh - 52px - 44px); }
.err { color: var(--danger); }
.loaderr { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; }
.bar { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; flex: none; }
.kicon { color: var(--violet); flex: none; }
.qname { font-size: 16px; font-weight: 600; padding: 4px 9px; flex: 0 1 240px; min-width: 120px; }
.qname[readonly] { border-color: transparent; background: transparent; padding-left: 0; }
.where { font-size: 12.5px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; min-width: 0; flex: 0 1 auto; max-width: 160px; }
.tag { font-size: 10px; text-transform: uppercase; letter-spacing: 0.04em; padding: 1px 7px; white-space: nowrap; border-radius: var(--radius-control); background: var(--panel-2); border: 1px solid var(--border); color: var(--muted); }
.tag.st.published { color: var(--accent-2); border-color: color-mix(in srgb, var(--accent-2) 45%, var(--border)); }
/* a basis of nothing and a floor: how the bar breaks depends on the width of the page, never on the state of the model */
.status { position: relative; flex: 1 1 0; min-width: 170px; display: flex; align-items: center; gap: 8px; overflow: hidden; white-space: nowrap; }
.status .st { flex: none; }
.status .st:is(.published, .modified) { flex: 0 1 auto; min-width: 64px; overflow: hidden; text-overflow: ellipsis; }
.unsaved { flex: none; transition: opacity 0.15s; }
.unsaved.off { opacity: 0; visibility: hidden; transition: opacity 0.1s, visibility 0s 0.1s; }
.loosewarn { flex: 1 1 0; min-width: 0; font-size: 12px; color: var(--warning); overflow: hidden; text-overflow: ellipsis; }
/* said, it keeps its sign and a few words: the state gives way first */
.loosewarn:not(:empty) { min-width: 60px; }
.loosewarn svg { vertical-align: -2px; margin-right: 4px; }
.tag.st.modified, .tag.unsaved { color: var(--warning); border-color: color-mix(in srgb, var(--warning) 45%, var(--border)); }
.seg { position: relative; isolation: isolate; display: inline-flex; border: 1px solid var(--border); border-radius: var(--radius-control); overflow: hidden; }
.seg button { border: 0; border-radius: 0; box-shadow: none; background: transparent; font-size: 12px; padding: 5px 11px; color: var(--muted); }
.seg button.on { background: var(--tint-accent); color: var(--text); }
/* as wide as its words, as low as the mode buttons: the bar keeps the actions on its line */
.bar .engine { flex: none; width: auto; font-size: 12px; padding: 4px 9px; }
.seg button:disabled { opacity: 1; cursor: default; }
.acts { display: flex; align-items: center; gap: 8px; margin-left: auto; flex-wrap: wrap; }
.acts button { display: inline-flex; align-items: center; gap: 6px; white-space: nowrap; }
.acts .ib { padding: 6px 8px; }
.out { display: flex; align-items: flex-end; gap: 12px; flex-wrap: wrap; padding: 8px 10px; border: 1px solid var(--border-soft); border-radius: var(--radius); background: var(--panel); flex: none; }
.of { display: flex; flex-direction: column; gap: 3px; font-size: 11.5px; color: var(--muted); min-width: 200px; }
.out .small { flex: 1 1 240px; margin: 0; font-size: 12px; line-height: 1.4; }
.banner { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; padding: 7px 10px; margin: 0; border: 1px solid var(--border); border-radius: var(--radius-control); background: var(--bg-soft); font-size: 12.5px; flex: none; }
.banner.warn { border-color: color-mix(in srgb, var(--warning) 55%, var(--border)); }
.banner.warn span { flex: 1 1 240px; }
.banner.bad { border-color: color-mix(in srgb, var(--danger) 55%, var(--border)); color: var(--danger-text); align-items: flex-start; }
.banner.bad ul { margin: 0; padding-left: 16px; }
.banner button { font-size: 12px; padding: 3px 9px; }
.tabs { display: flex; gap: 2px; flex: none; border-bottom: 1px solid var(--border-soft); }
.tabs button { border: 0; border-bottom: 2px solid transparent; border-radius: 0; box-shadow: none; background: transparent; padding: 6px 14px; font-size: 13px; color: var(--muted); }
.tabs button.on { color: var(--text); border-bottom-color: var(--accent); }
.tabs button:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
.work { flex: 1; min-height: 0; position: relative; display: grid; gap: 1px; background: var(--border-soft); border: 1px solid var(--border-soft); border-radius: var(--radius); overflow: hidden; }
.work.diagram { grid-template-columns: 260px minmax(0, 1fr) 320px; }
.work.diagram.ro { grid-template-columns: minmax(0, 1fr) 320px; }
.work.question { grid-template-columns: 288px minmax(0, 1fr); }
.plist:focus { outline: none; }
.drawer { position: absolute; top: 0; bottom: 0; z-index: 20; width: min(340px, 88%); box-shadow: var(--shadow-2); }
.dleft { left: 0; }
.dright { right: 0; }
.dclose { position: absolute; top: 6px; right: 6px; z-index: 2; border: 0; background: transparent; box-shadow: none; padding: 4px; color: var(--muted); }
.veil { position: absolute; inset: 0; z-index: 19; background: color-mix(in srgb, var(--bg) 55%, transparent); }
.band { min-height: 0; min-width: 0; overflow: auto; background: var(--panel); }
.centre { background: var(--bg); overflow: hidden; }
/* a part comes in from the right: no scrollbar for the way it makes */
.right { overflow-x: hidden; }
/* always at hand, however long the part is */
.back { position: sticky; top: 0; z-index: 1; padding: 9px 14px; background: var(--panel); border-bottom: 1px solid var(--border-soft); }
.linkb { display: inline-flex; align-items: center; gap: 5px; border: 0; background: transparent; box-shadow: none; padding: 0; color: var(--accent-hi); font-size: 12px; }
.linkb:hover { box-shadow: none; text-decoration: underline; text-underline-offset: 2px; }
.mp { display: flex; flex-direction: column; gap: 12px; padding: 14px; }
.mp h2 { margin: 0; font-size: 13.5px; }
.f { display: flex; flex-direction: column; gap: 4px; font-size: 12px; color: var(--muted); }
.f textarea { resize: vertical; font: inherit; font-size: 13px; color: var(--text); }
.kv { display: grid; grid-template-columns: repeat(auto-fit, minmax(90px, 1fr)); gap: 8px; margin: 0; }
.kv dt { font-size: 12px; color: var(--muted); }
.kv dd { margin: 2px 0 0; font-size: 13px; overflow-wrap: anywhere; }
.kv .wide { grid-column: 1 / -1; }
.small { font-size: 12px; margin: 0; line-height: 1.45; }
.dest-actions { display: flex; gap: 8px; flex-wrap: wrap; }
.dest-actions button { display: inline-flex; align-items: center; gap: 6px; }
/* under the button that starts it, with the room of its longest words: neither moves what is pressed */
.lastrun { display: flex; align-items: flex-start; gap: 6px; min-height: 2.9em; }
.lastrun svg { flex: none; margin-top: 2px; }
.lastrun.success { color: var(--success, inherit); }
.lastrun.failure { color: var(--danger); }
.rwarn { margin: 0; padding-left: 18px; color: var(--warning); }
.runlist { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 3px; color: var(--muted); }
.runlist .failure { color: var(--danger); }
.versions { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 6px; }
.versions li { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.vn { font-weight: 600; font-size: 13px; }
.mini { margin-left: auto; display: inline-flex; align-items: center; gap: 4px; font-size: 12px; }
.mini + .mini { margin-left: 0; }
@media (max-width: 1100px) { .work.diagram { grid-template-columns: 220px minmax(0, 1fr) 280px; } .work.diagram.ro { grid-template-columns: minmax(0, 1fr) 280px; } .work.question { grid-template-columns: 240px minmax(0, 1fr); } }
@media (max-width: 900px) {
  .work.diagram, .work.diagram.ro { grid-template-columns: minmax(0, 1fr); }
  .work.question { grid-template-columns: minmax(0, 1fr); }
  .sm:has(.work.question) { height: auto; }
  .work.question .band { max-height: none; overflow: visible; }
  .work.question .centre { overflow: visible; }
}
</style>
