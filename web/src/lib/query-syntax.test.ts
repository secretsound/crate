import { describe, expect, it } from 'vitest'
import {
  activeFilterPrefix,
  addFilter,
  freeText,
  hasFilter,
  parseQuery,
  removeFilter,
  serializeQuery,
  toggleFilter,
} from './query-syntax'

describe('parseQuery', () => {
  it('splits filters from free text', () => {
    expect(parseQuery('tag:tax from:"Northwind Bank" invoice "policy number"')).toEqual({
      terms: ['invoice', '"policy number"'],
      filters: [
        { key: 'tag', value: 'tax', negated: false },
        { key: 'from', value: 'Northwind Bank', negated: false },
      ],
    })
  })

  it('normalises aliases and negation', () => {
    expect(parseQuery('-kind:receipt correspondent:Acme in:Taxes').filters).toEqual([
      { key: 'type', value: 'receipt', negated: true },
      { key: 'from', value: 'Acme', negated: false },
      { key: 'folder', value: 'Taxes', negated: false },
    ])
  })

  it('treats unknown keys as plain text', () => {
    expect(parseQuery('https://example.com note:x')).toEqual({ terms: ['https://example.com', 'note:x'], filters: [] })
  })

  it('ignores empty filter values and tolerates an unclosed quote', () => {
    expect(parseQuery('tag: from:"Acme Co')).toEqual({ terms: [], filters: [{ key: 'from', value: 'Acme Co', negated: false }] })
  })
})

describe('filter helpers', () => {
  it('adds filters once, quoting values with spaces', () => {
    const q = addFilter('invoice', 'from', 'Northwind Bank')
    expect(q).toBe('from:"Northwind Bank" invoice')
    expect(addFilter(q, 'from', 'northwind bank')).toBe(q)
  })

  it('replaces date bounds instead of stacking them', () => {
    expect(addFilter('after:2024 x', 'after', '2025-01')).toBe('after:2025-01 x')
  })

  it('removes and toggles filters', () => {
    const q = 'tag:tax tag:home bills'
    expect(removeFilter(q, 'tag', 'tax')).toBe('tag:home bills')
    expect(removeFilter(q, 'tag')).toBe('bills')
    expect(toggleFilter(q, 'tag', 'home')).toBe('tag:tax bills')
    expect(toggleFilter('bills', 'type', 'invoice')).toBe('type:invoice bills')
    expect(hasFilter(q, 'tag', 'TAX')).toBe(true)
    expect(hasFilter(q, 'from')).toBe(false)
  })

  it('round-trips through serializeQuery', () => {
    const input = '-tag:old type:invoice "exact phrase" rent'
    expect(serializeQuery(parseQuery(input))).toBe(input)
    expect(freeText(input)).toBe('"exact phrase" rent')
  })
})

describe('activeFilterPrefix', () => {
  it('detects a filter being typed at the cursor', () => {
    expect(activeFilterPrefix('invoice tag:ta')).toEqual({ key: 'tag', partial: 'ta' })
    expect(activeFilterPrefix('from:"North')).toEqual({ key: 'from', partial: 'North' })
    expect(activeFilterPrefix('tag:tax done')).toBeNull()
    expect(activeFilterPrefix('foo:bar')).toBeNull()
  })

  it('respects the cursor position', () => {
    expect(activeFilterPrefix('type:inv rest', 8)).toEqual({ key: 'type', partial: 'inv' })
  })
})
