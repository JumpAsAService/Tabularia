// What the palette (Ctrl/⌘+K, components/ui/CommandPalette.vue) can do besides opening objects:
// every surface DECLARES its commands while it is on screen (`useCommands`), as it does with its
// keys (composables/useKeyHelp.ts); the ones of everywhere are in composables/appCommands.ts.
// Nothing here that deletes, and nothing that would lose what is being written: a command that
// signs out belongs to the pages that already offer it.
import { computed, onBeforeUnmount, onMounted, shallowRef, type Component, type ComputedRef } from 'vue'

export type CommandGroup = 'do' | 'go' | 'look'

export interface Command {
  /** unique; also a word it answers to («flows», «runs»), the same in every language */
  id: string
  title: string
  icon: Component
  group: CommandGroup
  /** other words it answers to, in the language of the interface */
  words?: string
  /** listed before anything is typed */
  idle?: boolean
  /** in force now (the theme in use) */
  on?: boolean
  /** the keys that do the same without the palette, one by one */
  keys?: string[]
  /** a place: opens like a link, in a new tab too */
  to?: string
  /** `close` takes the palette away at that very moment (a theme opens over a picture that still has it);
   *  a command that does not ask for it runs once the palette has gone */
  run?: (close: () => void) => unknown
  /** `run` closes the palette by itself */
  closes?: boolean
}

const declared = shallowRef<ComputedRef<Command[]>[]>([])

/** Declares a surface's commands for as long as it is mounted. */
export function useCommands(source: () => Command[]) {
  const entry = computed(source)
  onMounted(() => { declared.value = [...declared.value, entry] })
  onBeforeUnmount(() => { declared.value = declared.value.filter((d) => d !== entry) })
}

/** What the surfaces on screen declare, the last mounted last. */
export const declaredCommands = computed(() => declared.value.flatMap((d) => d.value))
