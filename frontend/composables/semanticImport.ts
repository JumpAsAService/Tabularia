// The matching window of a semantic model's file (docs/specs/semantic-model-git.md, step 1): what the
// person has chosen for each datasource and folder the file names, and what that allows. Pure, so that the
// rules are tested without the window: a datasource cannot be left out (the model would not stand), the
// materialized folder may be («leave it live»), a row rule's permissions are marked and never guessed.
import type { SemanticImportBody, SemanticImportCandidate, SemanticImportPlan, SemanticImportReference } from './useSemanticModels'

/** The choice «none»: only the materialized folder may keep it; for a datasource it is «not chosen yet». */
export const IMPORT_NONE = 'none'

export type Choice = Record<string, number | typeof IMPORT_NONE>

/** What each reference starts from: the object the plan found, else none. The materialized folder starts as «leave it
 *  live» when its table is one another model writes: a run of the copy would write over it (the person may choose the
 *  folder all the same, or change the name in the designer). */
export function initialChoice(plan: SemanticImportPlan): Choice {
  const out: Choice = {}
  for (const r of plan.references) {
    out[r.ref] = r.match && !(r.role === 'materialized' && plan.materialized_clash) ? r.match.id : IMPORT_NONE
  }
  return out
}

/** The clash to warn about: only while a folder is chosen for the table (a draft left live writes nothing). */
export function clashOf(plan: SemanticImportPlan, choice: Choice): SemanticImportPlan['materialized_clash'] {
  const folder = plan.references.find((r) => r.role === 'materialized')
  return folder && typeof choice[folder.ref] === 'number' ? plan.materialized_clash : null
}

/** The folder's path as a line. */
export const importPathOf = (folder?: string[]): string => (folder ?? []).join(' › ')

/** An object as the picker says it: its name, and where it is when it is anywhere. */
export const importWhere = (c: { name: string, folder?: string[] }): string => (c.folder?.length ? `${c.name} (${importPathOf(c.folder)})` : c.name)

export interface ImportOption { value: number | typeof IMPORT_NONE, label: string, hint?: string }

export interface Words {
  /** «found: orders (Sample › Tables)» */
  found: (name: string) => string
  /** «Choose a datasource…» */
  choose: string
  /** «Leave it live (no table is written)» */
  leaveLive: string
}

/** The options of one reference's picker: what was found first, then the other candidates the person may use, and
 *  last the way out: «leave it live» for the materialized folder, «choose…» for what is not chosen yet. */
export function importOptionsOf(r: SemanticImportReference, w: Words): ImportOption[] {
  const out: ImportOption[] = []
  if (r.match) out.push({ value: r.match.id, label: r.how === 'chosen' ? importWhere(r.match) : w.found(importWhere(r.match)) })
  for (const c of r.candidates as SemanticImportCandidate[]) {
    if (r.match && c.id === r.match.id) continue
    out.push({ value: c.id, label: c.name, hint: importPathOf(c.folder) || undefined })
  }
  if (r.role === 'materialized') out.push({ value: IMPORT_NONE, label: w.leaveLive })
  else if (!r.match) out.push({ value: IMPORT_NONE, label: w.choose })
  return out
}

/** The `matches` the import is sent with: a number, or null for «none». */
export function matchesOf(plan: SemanticImportPlan, choice: Choice): Record<string, number | null> {
  const out: Record<string, number | null> = {}
  for (const r of plan.references) out[r.ref] = typeof choice[r.ref] === 'number' ? (choice[r.ref] as number) : null
  return out
}

/** The references that still need a choice: every datasource (never the materialized folder, which may be left). */
export function unmatched(plan: SemanticImportPlan, choice: Choice): SemanticImportReference[] {
  return plan.references.filter((r) => r.role !== 'materialized' && choice[r.ref] === IMPORT_NONE)
}

/** The materialized folder was left out: the draft will be live, and the window says so. */
export function leftLive(plan: SemanticImportPlan, choice: Choice): boolean {
  return plan.references.some((r) => r.role === 'materialized' && choice[r.ref] === IMPORT_NONE)
}

/** A row rule's permissions: the picker for it says that it decides who sees which rows. */
export const isPermissions = (r: SemanticImportReference): boolean => r.role === 'row_rule_permissions'

/** The datasources whose matched table lacks columns the model reads: the warning is per datasource. */
export function withMissingColumns(plan: SemanticImportPlan, choice: Choice): SemanticImportReference[] {
  return plan.references.filter((r) => r.kind === 'datasource' && typeof choice[r.ref] === 'number' && r.columns_known && r.missing.length > 0)
}

/** The engine the file names is not usable here: said before, the draft is saved with it all the same. */
export function engineWarning(plan: SemanticImportPlan): { name: string, usable: string[] } | null {
  const e = plan.engine
  return e && !e.available ? { name: e.name, usable: e.usable } : null
}

export type ImportMode = 'new' | 'replace_draft'

/** What replacing the draft of the model of that name would lose: its draft has no history, only its
 *  published versions do. `same`: the draft is what is published, so nothing is lost that a version cannot bring back. */
export function replaceLoss(plan: SemanticImportPlan): 'never' | 'changes' | 'same' | null {
  const e = plan.existing
  if (!e) return null
  if (!e.published) return 'never'
  return e.draft_changed ? 'changes' : 'same'
}

/** Whether «Import» may be pressed. */
export function canImport(plan: SemanticImportPlan, choice: Choice, mode: ImportMode): boolean {
  if (unmatched(plan, choice).length > 0) return false
  return mode === 'new' || plan.existing != null
}

/** The body of the import. */
export function importBody(plan: SemanticImportPlan, choice: Choice, mode: ImportMode, file: unknown, fileName: string): SemanticImportBody {
  const base: SemanticImportBody = { file, file_name: fileName, mode: mode === 'replace_draft' && plan.existing ? 'replace_draft' : 'new', matches: matchesOf(plan, choice) }
  if (base.mode === 'replace_draft' && plan.existing) {
    base.model_id = plan.existing.id
    base.base_hash = plan.existing.draft_hash
  }
  return base
}

/** The plan asked again after a choice: its references' columns follow the datasource now chosen, while what the
 *  person chose stays. A reference the new plan does not know keeps what it had. */
export function withColumnsOf(plan: SemanticImportPlan, again: SemanticImportPlan): SemanticImportPlan {
  const byRef = new Map(again.references.map((r) => [r.ref, r]))
  return {
    ...plan,
    materialized_clash: again.materialized_clash,
    references: plan.references.map((r) => {
      const n = byRef.get(r.ref)
      return n ? { ...r, missing: n.missing, columns_known: n.columns_known } : r
    }),
  }
}
