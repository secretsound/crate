import { describe, expect, it } from 'vitest'
import { savedViewMatches } from './nav'

describe('savedViewMatches', () => {
  it('matches the same query regardless of order', () => {
    expect(savedViewMatches('tag=a&from=b', '/documents', { from: 'b', tag: 'a' })).toBe(true)
    expect(savedViewMatches('?field=x&field=y', '/documents', { field: ['y', 'x'] })).toBe(true)
  })

  it('rejects other paths, extra or missing params', () => {
    expect(savedViewMatches('tag=a', '/folders', { tag: 'a' })).toBe(false)
    expect(savedViewMatches('tag=a', '/documents', {})).toBe(false)
    expect(savedViewMatches('tag=a', '/documents', { tag: 'a', status: 'ready' })).toBe(false)
  })
})
