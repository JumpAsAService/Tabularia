// Files carried from the desktop onto the canvas: what can be known of them while they are still in
// the hand (how many, and only sometimes what), which ones hold a table, and where their nodes stand.
// Nothing of the page here: tests/file-drop.test.mjs runs it as it is.

/** The files the engine reads into a table (backend/app/ingest/formats.py). */
export const DATA_FILE_ENDS = ['.csv', '.tsv', '.txt', '.json', '.ndjson', '.jsonl', '.xlsx', '.xls', '.parquet', '.pq']
export const DATA_FILE_ACCEPT = DATA_FILE_ENDS.join()
/** More than these at one time is a folder's worth: said, and none is taken. */
export const MOST_FILES = 20

/** A drag that brings files in: not one of ours, nor a picture taken from a page. */
export const carriesFiles = (types: ArrayLike<string> | undefined) => {
  const all = Array.from(types ?? [])
  return all.includes('Files') && !all.some((t) => t === 'text/html' || t.startsWith('application/tabularia'))
}

const HOLDS_NO_TABLE = /^(image|audio|video|font)\/|^application\/(pdf|zip|gzip|msword|vnd\.openxmlformats-officedocument\.(wordprocessingml|presentationml))/

export interface Carried { kind: string; type: string }
/**
 * What is in the hand. A browser does not tell the names before the drop: only how many, and of some
 * their type. `foreign`: every one of them is surely something else than data.
 */
export function carriedFiles(items: ArrayLike<Carried> | undefined) {
  const files = Array.from(items ?? []).filter((i) => i.kind === 'file')
  return { n: Math.max(1, files.length), foreign: files.length > 0 && files.every((f) => HOLDS_NO_TABLE.test(f.type)) }
}

export const holdsData = (name: string) => DATA_FILE_ENDS.some((end) => name.toLowerCase().endsWith(end))

export interface Point { x: number; y: number }
export interface Box extends Point { width: number; height: number }

/** How far apart the nodes of files dropped together stand, one under the other. */
export const FILE_STEP_Y = 120
/** Where a node is held while its file is carried: near its top left corner, as one holds a sheet. */
export const FILE_GRIP: Point = { x: 26, y: 16 }
/** A source as it is born, before it is measured. */
export const FILE_NODE = { width: 184, height: 84 }

const AIR = 12
const meets = (a: Box, b: Box) =>
  a.x < b.x + b.width + AIR && b.x < a.x + a.width + AIR && a.y < b.y + b.height + AIR && b.y < a.y + a.height + AIR

/** The places of `n` new sources one under the other, under the one at `at`: each past what stands there already. */
export function columnUnder(at: Point, n: number, taken: Box[]): Point[] {
  const places: Point[] = []
  let y = at.y
  while (places.length < n) {
    y += FILE_STEP_Y
    for (let hit; (hit = taken.find((b) => meets({ x: at.x, y, ...FILE_NODE }, b)));) y = hit.y + hit.height + AIR * 2
    places.push({ x: at.x, y })
  }
  return places
}

/** «7.4 MB»: a size as a file manager says it. */
export function fileSize(bytes: number, locale?: string): string {
  const units = ['byte', 'kilobyte', 'megabyte', 'gigabyte']
  let k = 0
  let n = bytes
  while (n >= 1000 && k < units.length - 1) { n /= 1000; k++ }
  return new Intl.NumberFormat(locale, { style: 'unit', unit: units[k], unitDisplay: k ? 'short' : 'long', maximumFractionDigits: n < 10 && k > 1 ? 1 : 0 }).format(n)
}
