// Small pure rules of the flow editor and the flows page, apart from the components so that tests
// can load them.

/** The node settings that point to another object of the installation. */
export const IMPORT_REF_KEYS = [
  'datasourceId', 'connectionId', 'mirrorConnectionId', 'flowId', 'environmentId', 'registryId',
  'scriptId', 'bayesModelId', 'projectId',
]

/** Which settings an imported node's missing reference of a given kind left empty. */
const KEYS_OF_KIND: Record<string, string[]> = {
  datasource: ['datasourceId'],
  flow: ['flowId'],
  connection: ['connectionId', 'mirrorConnectionId'],
  folder: ['projectId'],
  environment: ['environmentId'],
  registry: ['registryId'],
  saved_script: ['scriptId'],
  bayes_model: ['bayesModelId'],
}

/**
 * Whether the patch settles what an imported node was missing (its «to fix» warning goes away).
 * A node can lack several references (an Output: its connection and its mirror's): the warning
 * stays until every setting that was empty is filled. Without a way to tell which ones were empty,
 * any filled reference clears it, as it always did.
 */
export function importMissingResolved(
  data: Record<string, any>,
  patch: Record<string, any>,
): boolean {
  const kind = String(data?.importMissing?.kind ?? '')
  const group = KEYS_OF_KIND[kind] ?? IMPORT_REF_KEYS
  const empty = group.filter((k) => k in data && data[k] == null)
  if (!empty.length) return IMPORT_REF_KEYS.some((k) => patch[k] != null)
  const merged = { ...data, ...patch }
  return empty.every((k) => merged[k] != null)
}

/**
 * A failed download arrives as a Blob (the request asks for one): the server's reason is inside.
 * Puts it where `errMessage` looks (`e.data`) and returns the same error.
 */
export async function unwrapBlobError<E>(e: E): Promise<E> {
  const err = e as any
  const d = err?.data
  if (typeof Blob !== 'undefined' && d instanceof Blob) {
    try {
      err.data = JSON.parse(await d.text())
    } catch {
      /* it was not JSON: the error stays as it was */
    }
  }
  return e
}

/**
 * The key and values of the note of a flow version, for the notes the gateway writes itself
 * («imported from <file>»); null when it is free text or one the page translates already.
 */
export function versionNoteParts(note: string): { key: string; params: Record<string, string> } | null {
  const imported = /^imported from (.+)$/s.exec(note ?? '')
  if (!imported) return null
  // «imported from file» is what the gateway writes when the file had no name
  if (imported[1] === 'file') return { key: 'flows.versionImportedNoName', params: {} }
  return { key: 'flows.versionImported', params: { file: imported[1]! } }
}

/** The message of a publication the migration wrote itself; null for what a person typed. */
export function publishMessageKey(message: string): string | null {
  if (message === 'published at the upgrade') return 'flows.versionPublishedAtUpgrade'
  if (message === 'created by the assistant') return 'flows.versionCreatedByAssistant'
  return null
}

/**
 * Whether the editor's Run asks for the DRAFT (?draft=1): only for who may edit the flow and only when
 * the draft differs from the published version. Otherwise the server runs the published version
 * (RUN right is enough). A flow from Git is read-only here yet still runs as it is, so the right to edit is not asked of it.
 */
export function runsDraft(canEdit: boolean, hasUnpublishedChanges: boolean, gitManaged: boolean): boolean {
  return (canEdit || gitManaged) && hasUnpublishedChanges
}
