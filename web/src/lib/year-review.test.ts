import { describe, expect, it } from 'vitest'
import { barLayout, monthNames, niceMax, reviewYear, shares } from './year-review'

describe('niceMax', () => {
  it('rounds up to a friendly ceiling', () => {
    expect(niceMax(0)).toBe(1)
    expect(niceMax(7)).toBe(10)
    expect(niceMax(11)).toBe(20)
    expect(niceMax(23)).toBe(25)
    expect(niceMax(41)).toBe(50)
    expect(niceMax(100)).toBe(100)
  })
})

describe('barLayout', () => {
  it('scales bars to the ceiling and keeps empty slots', () => {
    const bars = barLayout([0, 5, 10], 90, 100)
    expect(bars).toHaveLength(3)
    expect(bars[0]!.height).toBe(0)
    expect(bars[2]!.height).toBeCloseTo(100)
    expect(bars[1]!.height).toBeCloseTo(50)
    expect(bars[1]!.y + bars[1]!.height).toBeCloseTo(100)
    expect(bars[1]!.x).toBeGreaterThan(bars[0]!.x)
  })
  it('gives tiny values a visible sliver', () => {
    expect(barLayout([1, 1000], 20, 100)[0]!.height).toBeGreaterThanOrEqual(2)
  })
  it('handles no data', () => {
    expect(barLayout([], 10, 10)).toEqual([])
  })
})

describe('shares', () => {
  it('is relative to the largest', () => {
    expect(shares([2, 4, 1])).toEqual([0.5, 1, 0.25])
    expect(shares([0, 0])).toEqual([0, 0])
  })
})

describe('monthNames', () => {
  it('lists twelve months', () => {
    const names = monthNames('en')
    expect(names).toHaveLength(12)
    expect(names[0]).toBe('Jan')
    expect(monthNames('en', 'long')[11]).toBe('December')
  })
})

describe('reviewYear', () => {
  it('only points at a year in December and January', () => {
    expect(reviewYear(new Date(2026, 11, 11))).toBe(2026)
    expect(reviewYear(new Date(2027, 0, 3))).toBe(2026)
    expect(reviewYear(new Date(2026, 5, 1))).toBeNull()
  })
})
