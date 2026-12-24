// A few pages read their address once, when they open (the Viewer its saved view, Datasources and
// Connections the row to show). Asked for something else while one is already there, by the palette,
// a link or the browser's Back, they must open again, or the address says one thing and the page
// shows another. The page's key (app.vue) holds how many times that was asked.
import { reactive } from 'vue'
import type { Router } from 'vue-router'

/** The pages that do not follow their own address, and what they read of it. None of them writes it. */
export const READ_ONCE: Record<string, string[]> = {
  '/viewer': ['view', 'ds', 'project'],
  '/datasources': ['q', 'ds'],
  '/connections': ['q', 'conn'],
}
const again = reactive<Record<string, number>>({})

export const readsOnce = (path: string) => path in READ_ONCE
export const timesOpened = (path: string) => again[path] ?? 0
export function openPageAgain(path: string) { again[path] = timesOpened(path) + 1 }

interface Address { path: string; query: Record<string, unknown> }
/** Whether going from one address to the other leaves such a page with something else to show. Its own
 *  link in the bar, which names nothing, does not: what one is doing there stays. Back does, whatever it names. */
export function asksElse(to: Address, from: Address, back: boolean): boolean {
  const reads = to.path === from.path ? READ_ONCE[to.path] : undefined
  const says = (a: Address, k: string) => String(a.query[k] ?? '')
  return !!reads?.some((k) => says(to, k) !== says(from, k)) && (back || reads.some((k) => says(to, k)))
}
/** Follows the addresses for the whole life of the app (plugins/page-again.client.ts). */
export function followAddresses(router: Router) {
  let back = false
  router.options.history.listen((_to, _from, how) => { back = how.type === 'pop' })
  router.afterEach((to, from, failure) => {
    const popped = back
    back = false
    if (!failure && asksElse(to, from, popped)) openPageAgain(to.path)
  })
}

interface Keyed { path: string; meta: Record<string, unknown> }
/** The key NuxtPage gives a page by itself (its own, or its path), and the times it was opened again. */
export function pageKeyOf(route: Keyed): string {
  const own = route.meta.key
  const key = typeof own === 'function' ? own(route) as string : typeof own === 'string' ? own : route.path
  return again[route.path] ? `${key}#${again[route.path]}` : key
}
