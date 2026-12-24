// Which deletions keep their question. Without it only what nothing else leans on: the answer must
// be certain, so where the app cannot know who uses an object, it asks.
export interface DeleteFacts {
  kind: string
  /** the object as listed: its schedule, its published version, its state */
  raw?: Record<string, any> | null
}

export function alwaysAsks({ kind, raw }: DeleteFacts): boolean {
  // a folder holds things; a connection feeds them; a datasource is read by reports, dashboards
  // and views that the lineage graph does not see
  if (kind === 'folder' || kind === 'connection' || kind === 'datasource') return true
  if (raw?.run_schedule || raw?.refresh_schedule) return true
  // answering other systems, or reading a topic, or used by whoever asks it questions
  if (kind === 'dataapi' || kind === 'stream') return raw?.state !== 'draft'
  if (kind === 'semantic') return raw?.published_version != null
  if (kind === 'bayes') return !!raw?.uses
  return false
}
