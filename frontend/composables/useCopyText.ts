// Copying a text, wherever Tabularia is open. A browser gives the async clipboard only to a page
// served over https (or on localhost): on a plain http address of the company's network there is
// none, and the older way, through a field out of sight, still works. False when neither did:
// whoever calls then leaves the text selected, or says so.
export async function copyText(text: string): Promise<boolean> {
  try {
    // with no clipboard at all this throws at once, and the older way still runs inside the
    // click: a browser refuses it later on
    await navigator.clipboard.writeText(text)
    return true
  } catch {
    return copyThroughField(text)
  }
}

function copyThroughField(text: string): boolean {
  const back = document.activeElement as HTMLElement | null
  const field = document.createElement('textarea')
  field.value = text
  field.setAttribute('readonly', '')
  field.style.cssText = 'position:fixed;left:-9999px;top:0;opacity:0'
  document.body.appendChild(field)
  field.select()
  let ok = false
  try { ok = document.execCommand('copy') } catch { /* nothing to copy with */ }
  field.remove()
  back?.focus?.({ preventScroll: true })
  return ok
}
