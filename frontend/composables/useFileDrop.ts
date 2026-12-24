// Files carried from the desktop onto the flow editor's canvas: the canvas says it takes them as soon
// as they come over the window, a sheet the size of the node they will be follows the pointer
// (components/ui/FileGhost.vue), and they become sources where they are let go. Over a source that is
// there already, one file takes the place of its data. Let go anywhere else they do nothing: a browser
// left to itself opens the file in the place of the editor.
import { onBeforeUnmount, onMounted, ref, shallowRef, type Ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { GraphNode } from '@vue-flow/core'
import { carriedFiles, carriesFiles, columnUnder, FILE_GRIP, FILE_NODE, holdsData, MOST_FILES, type Point } from '~/composables/fileDrop'

export interface FilesInHand {
  n: number
  /** why nothing of it can be let go here */
  why: string
  /** where they are: not on the canvas yet, over its floor, or over a source (its name; none: it has no data) */
  over: null | 'floor' | { id: string; name: string }
}
export type FileDrag = Pick<ReturnType<typeof useFileDrop>, 'hand' | 'at'>

/** A drag that has said nothing for this long is over: not every browser tells its end. */
const SILENCE_MS = 900
/** The room the words under the pointer take at most. */
const WORDS = { width: 350, height: 84 }
/** Files dropped together open from a stack: this far one from the other. */
const STACK = 6

export function useFileDrop(canvas: Ref<HTMLElement | null>, flow: {
  screenToFlowCoordinate: (p: Point) => Point
  getViewport: () => { zoom: number }
  findNode: (id: string) => GraphNode | undefined
  getNodes: Readonly<Ref<GraphNode[]>>
}, editor: {
  /** why the flow takes no file, if it does not */
  why: () => string
  say: (message: string) => void
  /** makes the source of a file, there */
  source: (at: Point, file: File) => string
  slide: (moves: ({ id: string } & Point)[]) => void
  /** these are now the sources one is looking at, the first above all */
  show: (ids: string[]) => void
  /** still to be sent (it may have been taken away while it waited) */
  waits: (id: string) => boolean
  send: (id: string, file: File, left: () => void) => Promise<unknown>
  light: (el: Element | null) => void
}) {
  const { t } = useI18n()
  const hand = shallowRef<FilesInHand | null>(null)
  /** the corner of the node they would be, on the canvas, and its scale; the words go on the side with room */
  const at = ref({ x: 0, y: 0, zoom: 1, left: false, above: false })
  let silence: ReturnType<typeof setTimeout> | undefined

  function end() {
    clearTimeout(silence)
    if (!hand.value) return
    if (hand.value.over) editor.light(null)
    hand.value = null
  }
  const nodeUnder = (ev: DragEvent) => {
    const el = (ev.target as Element | null)?.closest?.('.vue-flow__node') ?? null
    const node = el ? flow.findNode(el.getAttribute('data-id') ?? '') : undefined
    return el && node?.type === 'source' ? { el, id: node.id, name: String(node.data?.filename ?? '') } : null
  }
  function look(ev: DragEvent, over: FilesInHand['over']) {
    const { n, foreign } = carriedFiles(ev.dataTransfer?.items)
    const why = editor.why() || (foreign ? t('fileDrop.notData') : '')
    const was = hand.value
    const same = was && was.n === n && was.why === why && JSON.stringify(was.over) === JSON.stringify(over)
    if (!same) hand.value = { n, why, over }
    if (ev.dataTransfer) ev.dataTransfer.dropEffect = over && !why ? 'copy' : 'none'
    clearTimeout(silence)
    silence = setTimeout(end, SILENCE_MS)
  }

  /** On the canvas. False: it is not files, the drag is someone else's. */
  function over(ev: DragEvent): boolean {
    if (!carriesFiles(ev.dataTransfer?.types) || !canvas.value) return false
    ev.preventDefault()
    const box = canvas.value.getBoundingClientRect()
    const { zoom } = flow.getViewport()
    at.value = {
      x: ev.clientX - box.left - FILE_GRIP.x * zoom, y: ev.clientY - box.top - FILE_GRIP.y * zoom, zoom,
      left: ev.clientX > box.right - WORDS.width, above: ev.clientY > box.bottom - WORDS.height,
    }
    const node = carriedFiles(ev.dataTransfer?.items).n === 1 ? nodeUnder(ev) : null
    look(ev, node ? { id: node.id, name: node.name } : 'floor')
    editor.light(node && !hand.value?.why ? node.el : null)
    return true
  }
  function drop(ev: DragEvent): boolean {
    if (!carriesFiles(ev.dataTransfer?.types)) return false
    ev.preventDefault()
    const { files, refused } = filesOf(ev.dataTransfer!)
    const node = files.length === 1 ? nodeUnder(ev) : null
    const why = editor.why() || refused
    end()
    if (why) editor.say(why)
    if (!files.length || editor.why()) return true
    if (node) {
      editor.show([node.id])
      void editor.send(node.id, files[0]!, () => {})
      return true
    }
    const hold = flow.screenToFlowCoordinate({ x: ev.clientX, y: ev.clientY })
    const corner = { x: hold.x - FILE_GRIP.x, y: hold.y - FILE_GRIP.y }
    void take(files, [corner, ...under(corner, files.length - 1)], editor.show)
    return true
  }
  /** The files that hold data, and what to say of the others: a folder says it is one, before it is read as an empty file. */
  function filesOf(data: DataTransfer): { files: File[]; refused: string } {
    const all = Array.from(data.items).filter((i) => i.kind === 'file')
      .map((i) => ({ file: i.getAsFile(), folder: !!i.webkitGetAsEntry?.()?.isDirectory }))
    const folder = all.find((f) => f.folder)
    const files = all.flatMap((f) => (f.file && !f.folder && holdsData(f.file.name) ? [f.file] : []))
    if (files.length > MOST_FILES) return { files: [], refused: t('fileDrop.tooMany', { n: MOST_FILES }) }
    const others = all.filter((f) => !f.folder && f.file && !holdsData(f.file.name))
    if (folder) return { files, refused: t('fileDrop.folder', { name: folder.file?.name ?? '' }) }
    if (others.length) return { files, refused: t('fileDrop.refused', { names: others.map((f) => `«${f.file!.name}»`).join(', ') }, others.length) }
    return { files, refused: '' }
  }

  /** Free places for `n` sources, one under the other, under `at`. */
  const under = (at: Point, n: number) => columnUnder(at, n, flow.getNodes.value.filter((node) => !node.parentNode)
    .map((node) => ({ x: node.position.x, y: node.position.y, width: node.dimensions?.width || FILE_NODE.width, height: node.dimensions?.height || FILE_NODE.height })))

  /** New sources for these files, which open from a stack. They leave one at a time: each has the whole line for
   *  itself, and the column fills from its top. */
  async function take(files: File[], places: Point[], show: (ids: string[]) => void) {
    const { x, y } = places[0]!
    const ids = files.map((file, i) => editor.source({ x, y: y + Math.min(i, 3) * STACK }, file))
    if (ids.length > 1) editor.slide(ids.map((id, i) => ({ id, ...places[i]! })))
    show(ids)
    for (const [i, id] of ids.entries()) {
      if (!editor.waits(id)) continue
      await new Promise<void>((left) => { void editor.send(id, files[i]!, left).finally(left) })
    }
  }

  // over the rest of the window: the canvas shows itself, and nothing opens the file in the editor's place
  function overWindow(ev: DragEvent) {
    if (ev.defaultPrevented || !carriesFiles(ev.dataTransfer?.types)) return
    ev.preventDefault()
    if (hand.value?.over) editor.light(null)
    look(ev, null)
  }
  function dropOnWindow(ev: DragEvent) {
    if (carriesFiles(ev.dataTransfer?.types)) ev.preventDefault()
    end()
  }
  const leaveWindow = (ev: DragEvent) => { if (!ev.relatedTarget) end() }
  onMounted(() => {
    window.addEventListener('dragover', overWindow)
    window.addEventListener('drop', dropOnWindow)
    window.addEventListener('dragleave', leaveWindow)
  })
  onBeforeUnmount(() => {
    end()
    window.removeEventListener('dragover', overWindow)
    window.removeEventListener('drop', dropOnWindow)
    window.removeEventListener('dragleave', leaveWindow)
  })
  return { hand, at, over, drop, take, under }
}
