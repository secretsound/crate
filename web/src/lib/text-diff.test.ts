import { describe, expect, it } from 'vitest'
import { diffStats, diffTokens, diffWords, tokenize } from './text-diff'

/** Rebuilds each side from the chunks, which must reproduce the inputs. */
function sides(chunks: ReturnType<typeof diffWords>) {
  const words = (type: string) =>
    chunks
      .filter((c) => c.type === 'equal' || c.type === type)
      .flatMap((c) => c.text.split(/\s+/))
      .filter(Boolean)
  return { before: words('del'), after: words('add') }
}

describe('tokenize', () => {
  it('splits words and keeps one token per line break run', () => {
    expect(tokenize('  one  two\n\n\nthree\tfour ')).toEqual(['one', 'two', '\n', 'three', 'four'])
    expect(tokenize('')).toEqual([])
  })
})

describe('diffWords', () => {
  it('reports identical texts as unchanged', () => {
    const c = diffWords('Rent is 1000 euros.', 'Rent is 1000 euros.')
    expect(c).toEqual([{ type: 'equal', text: 'Rent is 1000 euros.' }])
    expect(diffStats(c)).toEqual({ added: 0, removed: 0, unchanged: 4 })
  })

  it('finds a replaced word', () => {
    const c = diffWords('Rent is 1000 euros per month', 'Rent is 1200 euros per month')
    expect(c).toEqual([
      { type: 'equal', text: 'Rent is' },
      { type: 'del', text: '1000' },
      { type: 'add', text: '1200' },
      { type: 'equal', text: 'euros per month' },
    ])
  })

  it('finds insertions and deletions', () => {
    const c = diffWords('a b c d e', 'a c d x y e')
    expect(diffStats(c)).toEqual({ added: 2, removed: 1, unchanged: 4 })
    expect(c.find((x) => x.type === 'del')?.text).toBe('b')
    expect(c.find((x) => x.type === 'add')?.text).toBe('x y')
  })

  it('handles an empty side', () => {
    expect(diffWords('', 'new text')).toEqual([{ type: 'add', text: 'new text' }])
    expect(diffWords('old text', '')).toEqual([{ type: 'del', text: 'old text' }])
    expect(diffWords('', '')).toEqual([])
  })

  it('keeps line breaks', () => {
    const c = diffWords('Dear Sir\n\nPay now', 'Dear Sir\nPay later')
    expect(c[0]).toEqual({ type: 'equal', text: 'Dear Sir\nPay' })
    expect(diffStats(c)).toEqual({ added: 1, removed: 1, unchanged: 3 })
  })

  it('reproduces both inputs for random edits', () => {
    let seed = 7
    const rnd = (n: number) => {
      seed = (seed * 1103515245 + 12345) & 0x7fffffff
      return seed % n
    }
    for (let round = 0; round < 40; round++) {
      const a = Array.from({ length: rnd(40) }, () => `w${rnd(8)}`)
      const b = Array.from({ length: rnd(40) }, () => `w${rnd(8)}`)
      const ops = diffTokens(a, b)
      expect(ops.filter((o) => o.type !== 'add').map((o) => o.token)).toEqual(a)
      expect(ops.filter((o) => o.type !== 'del').map((o) => o.token)).toEqual(b)
      const lcs = ops.filter((o) => o.type === 'equal').length
      expect(lcs).toBeLessThanOrEqual(Math.min(a.length, b.length))
    }
    const c = diffWords('x y z', 'x q z')
    expect(sides(c)).toEqual({ before: ['x', 'y', 'z'], after: ['x', 'q', 'z'] })
  })

  it('finds a longest common subsequence', () => {
    const ops = diffTokens('a b c a b b a'.split(' '), 'c b a b a c'.split(' '))
    // The LCS of these classic Myers inputs has length 4.
    expect(ops.filter((o) => o.type === 'equal').length).toBe(4)
  })

  it('falls back to replacing the middle when the texts are too different', () => {
    const a = Array.from({ length: 300 }, (_, i) => `a${i}`).join(' ')
    const b = Array.from({ length: 300 }, (_, i) => `b${i}`).join(' ')
    const c = diffWords(`start ${a} end`, `start ${b} end`, 50)
    expect(c.map((x) => x.type)).toEqual(['equal', 'del', 'add', 'equal'])
  })

  it('is fast on large, mostly equal texts', () => {
    const base = Array.from({ length: 30000 }, (_, i) => `word${i}`)
    const changed = [...base]
    changed[15000] = 'changed'
    const t0 = performance.now()
    const c = diffWords(base.join(' '), changed.join(' '))
    expect(performance.now() - t0).toBeLessThan(1500)
    expect(diffStats(c)).toEqual({ added: 1, removed: 1, unchanged: 29999 })
  })
})
