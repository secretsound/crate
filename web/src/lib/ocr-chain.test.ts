import { describe, expect, it } from 'vitest'
import { moveRow, toChain, toRows } from './ocr-chain'

describe('ocr chain editor model', () => {
  it('lists chosen engines first, the rest switched off', () => {
    expect(toRows(['vision', 'ocrmypdf'])).toEqual([
      { id: 'vision', on: true },
      { id: 'ocrmypdf', on: true },
      { id: 'remote', on: false },
    ])
  })

  it('ignores duplicates and unknown ids', () => {
    expect(toChain(toRows(['ocrmypdf', 'ocrmypdf', 'abbyy' as never]))).toEqual(['ocrmypdf'])
  })

  it('round-trips the chain', () => {
    const chain = ['remote', 'ocrmypdf', 'vision'] as const
    expect(toChain(toRows([...chain]))).toEqual([...chain])
  })

  it('moves rows and keeps the order of switched-off rows', () => {
    const rows = toRows(['ocrmypdf'])
    const moved = moveRow(rows, 0, 1)
    expect(moved.map((r) => r.id)).toEqual(['vision', 'ocrmypdf', 'remote'])
    expect(toChain(moved)).toEqual(['ocrmypdf'])
    expect(moveRow(rows, 0, -1)).toBe(rows)
    expect(moveRow(rows, 2, 1)).toBe(rows)
  })
})
