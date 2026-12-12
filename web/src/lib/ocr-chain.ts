import type { OcrEngineId } from '@/api/smart'

export const ALL_ENGINES: OcrEngineId[] = ['ocrmypdf', 'vision', 'remote']

export interface ChainRow {
  id: OcrEngineId
  on: boolean
}

/** Rows for the editor: the chosen engines first in their order, then the rest switched off. */
export function toRows(chain: OcrEngineId[]): ChainRow[] {
  const on = chain.filter((id, i) => ALL_ENGINES.includes(id) && chain.indexOf(id) === i)
  return [...on.map((id) => ({ id, on: true })), ...ALL_ENGINES.filter((id) => !on.includes(id)).map((id) => ({ id, on: false }))]
}

/** The saved chain: the switched-on rows in order. */
export function toChain(rows: ChainRow[]): OcrEngineId[] {
  return rows.filter((r) => r.on).map((r) => r.id)
}

/** Moves a row up (-1) or down (1); out-of-range moves return the rows unchanged. */
export function moveRow(rows: ChainRow[], index: number, delta: -1 | 1): ChainRow[] {
  const to = index + delta
  if (index < 0 || index >= rows.length || to < 0 || to >= rows.length) return rows
  const next = rows.slice()
  ;[next[index], next[to]] = [next[to]!, next[index]!]
  return next
}
