// What an element of a semantic model reads: the columns its formula names, however deep, and the joins
// from their tables up to the facts. The canvas lights them when the element is chosen
// (components/semantic/SmCanvas.vue). No screen in here, and nothing said about a formula that is wrong:
// what a name does not lead to is left out.
import { fieldsRead } from '~/composables/semanticAdditive'
import {
  aggregatesOf, allTables, attributesOf, DATE_LEVELS, hierarchiesOf, measuresOf, rowRulesOf, selectionIn, tablesOf, type SmModel, type SmSel,
} from '~/composables/semanticDesign'
import type { Wave, WaveEdge } from '~/composables/flowWave'

export interface SmReads {
  /** table → its columns that are read, each with its turn: the order the formula names them in */
  columns: Map<string, Map<string, number>>
  /** the joins on the way to the facts, by the alias of their dimension */
  joins: string[]
  /** the tables the ways start from */
  start: string[]
}

const LEVEL = new RegExp(`\\.(${DATE_LEVELS.join('|')})$`)

/** Null when there is nothing to show: a join (it is lit itself), nothing chosen, a table joined to nothing. */
export function readsOf(m: SmModel, sel: SmSel): SmReads | null {
  if (!sel || sel.kind === 'join' || !selectionIn(m, sel)) return null
  // the longest alias first: one may be the start of another, and a column's name may have dots of its own
  const aliases = allTables(m).map((t) => t.alias).sort((a, b) => b.length - a.length)
  const attributes = new Map(attributesOf(m).map((a) => [a.name, a]))
  const measures = new Map(measuresOf(m).map((x) => [x.name, x]))
  const columns: SmReads['columns'] = new Map()
  const start = new Set<string>()
  const seen = new Set<string>()
  let turn = 0
  const take = (table: string, column: string) => {
    start.add(table)
    const has = columns.get(table) ?? new Map<string, number>()
    if (!has.has(column)) has.set(column, turn++)
    columns.set(table, has)
  }
  const attribute = (name: string) => {
    const a = attributes.get(name) ?? attributes.get(name.replace(LEVEL, ''))
    if (!a || seen.has(`a ${a.name}`)) return
    seen.add(`a ${a.name}`)
    if (a.column) { if (aliases.includes(a.table)) take(a.table, a.column) }
    else for (const f of fieldsRead(a.expression ?? '')) field(f)
  }
  const measure = (name: string) => {
    if (seen.has(`m ${name}`)) return
    seen.add(`m ${name}`)
    const x = measures.get(name)!
    for (const f of fieldsRead(x.expression ?? '')) field(f)
    for (const i of x.semi_additive ?? []) attribute(i.attribute)
  }
  function field(name: string) {
    const table = aliases.find((a) => name.startsWith(`${a}.`))
    if (table) take(table, name.slice(table.length + 1))
    else if (measures.has(name)) measure(name)
    else attribute(name)
  }

  if (sel.kind === 'table') start.add(sel.key)
  else if (sel.kind === 'measure') measure(sel.key)
  else if (sel.kind === 'attribute') attribute(sel.key)
  else if (sel.kind === 'hierarchy') hierarchiesOf(m)[sel.key]!.levels.forEach(attribute)
  else if (sel.kind === 'aggregate') aggregatesOf(m)[sel.key]!.grain.forEach(attribute)
  else attribute(rowRulesOf(m)[sel.key]!.attribute)

  const from = new Map(tablesOf(m).map((t) => [t.alias, t.join?.from]))
  const joins = new Set<string>()
  for (const alias of start) {
    let at = alias
    // as many steps as there are tables: a model half done may turn in a circle
    for (let left = from.size; left > 0 && from.get(at) && !joins.has(at); left--) {
      joins.add(at)
      at = from.get(at)!
    }
  }
  return columns.size || joins.size ? { columns, joins: [...joins], start: [...start] } : null
}

/** The light from the tables read up to the facts: a join is drawn from the facts' side, so it goes along it
 * backwards. A table on two ways is reached by the nearer. */
export function readsWave(reads: SmReads, edges: (WaveEdge & { table: string })[]): Wave {
  const nodes = new Map<string, number>(reads.start.map((a) => [a, 0]))
  const way = edges.filter((e) => reads.joins.includes(e.table))
  const queue = [...reads.start]
  for (let i = 0; i < queue.length; i++) {
    for (const e of way) {
      if (e.target !== queue[i] || nodes.has(e.source)) continue
      nodes.set(e.source, nodes.get(e.target)! + 1)
      queue.push(e.source)
    }
  }
  return { nodes, edges: new Map(way.map((e) => [e.id, { at: nodes.get(e.target) ?? 0, back: true }])), last: Math.max(0, ...way.map((e) => (nodes.get(e.target) ?? 0) + 1)) }
}
