// Where a navigation is heading, from the click to the moment its page is on screen. The route
// itself changes only then, so without this the bar would answer a click as late as the page
// does. plugins/page-going.client.ts keeps it; nothing here holds a navigation back.
import { shallowRef } from 'vue'

/** The path on its way, or null when no page is awaited. In the browser only. */
export const pageGoing = shallowRef<string | null>(null)
