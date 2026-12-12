import { describe, expect, it } from 'vitest'
import {
  applyBlankSuggestion,
  deletePage,
  hasBlankSeparators,
  isDirty,
  mergeWithNext,
  movePage,
  planFromPages,
  rotatePage,
  splitStarts,
  toggleSplit,
  toEdits,
} from './page-edit'

function sample() {
  return planFromPages([
    { number: 1, blank: false },
    { number: 2, blank: true },
    { number: 3, blank: false },
    { number: 4, blank: false },
    { number: 5, blank: true },
    { number: 6, blank: false },
  ])
}

describe('page edits', () => {
  it('drops blank separators and splits after the page they followed', () => {
    const next = applyBlankSuggestion(sample())
    expect(next.pages.map((p) => p.source)).toEqual([1, 3, 4, 6])
    expect(next.splitAfter).toEqual([1, 4])
    expect(splitStarts(next)).toEqual([1, 2, 4])
    expect(hasBlankSeparators(sample())).toBe(true)
    expect(hasBlankSeparators(next)).toBe(false)
  })

  it('keeps a split attached to the source page when that page moves', () => {
    let plan = toggleSplit(sample(), 0)
    expect(plan.splitAfter).toEqual([1])
    plan = movePage(plan, 0, 2)
    expect(plan.pages.map((p) => p.source)).toEqual([2, 3, 1, 4, 5, 6])
    expect(splitStarts(plan)).toEqual([1, 4])
    plan = movePage(plan, 2, 5)
    expect(plan.pages.at(-1)?.source).toBe(1)
    expect(plan.splitAfter).toEqual([])
  })

  it('rotates, deletes, and merges with the next page', () => {
    let plan = rotatePage(sample(), 0)
    expect(plan.pages[0]?.rotate).toBe(90)
    expect(toEdits(plan)[0]).toEqual({ source: 1, rotate: 90 })
    plan = toggleSplit(plan, 2)
    plan = deletePage(plan, 2)
    expect(plan.pages.map((p) => p.source)).toEqual([1, 2, 4, 5, 6])
    expect(plan.splitAfter).toEqual([])
    plan = toggleSplit(plan, 0)
    plan = mergeWithNext(plan, 0)
    expect(plan.splitAfter).toEqual([])
    expect(isDirty(plan, sample())).toBe(true)
  })

  it('ignores a split after the last page', () => {
    expect(toggleSplit(sample(), 5).splitAfter).toEqual([])
    expect(splitStarts(sample())).toEqual([])
  })
})
