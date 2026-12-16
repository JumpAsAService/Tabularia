// The semantic models are a preview, switched off by default on an installation
// (SEMANTIC__PREVIEW_ENABLED, or Administration → Settings, docs/specs/semantic-models.md,
// «Preview switch»). The gateway says it in /system/info (`semantic_preview`), and the pages
// that offer models read it here. Not known yet (the info is still being read, or could not be
// read) counts as off: a page never offers what the gateway may refuse.

/** Whether the installation has the semantic models switched on, from what /system/info said. */
export function semanticPreviewOn(info: { semantic_preview?: boolean } | null | undefined): boolean {
  return info?.semantic_preview === true
}
