// Where one starts writing in the panel of a node: the first field of its form. For an operation that is its first
// parameter, not the kind of operation above it, that is chosen already; with no parameters it is the kind.
const FIELD = 'input:not([type="hidden"], [type="file"]), textarea, select, [role="combobox"], [contenteditable="true"]'
const FORM = '.paramform, .statform, .modelform'

const usable = (el: HTMLElement) => !el.matches(':disabled, [aria-disabled="true"]') && !el.closest('[inert]') && el.getClientRects().length > 0

/** `coming`: a list of columns that is still on its way comes before it, and will be the first. */
export function firstField(panel: ParentNode | null | undefined): { field: HTMLElement | null; coming: boolean } {
  const within = (root: ParentNode | null | undefined) => [...(root?.querySelectorAll<HTMLElement>(FIELD) ?? [])].find(usable) ?? null
  const form = panel?.querySelector(FORM)
  const field = within(form) ?? within(panel)
  const list = form?.querySelector('.field [aria-busy="true"]')
  return { field, coming: !!list && (!field || !!(list.compareDocumentPosition(field) & 4)) } // 4: the field follows
}
