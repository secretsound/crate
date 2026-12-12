import { describe, expect, it } from 'vitest'
import { buildTimeline, timelineDay, type TimelineDoc } from './timeline'

function doc(partial: Partial<TimelineDoc> & Pick<TimelineDoc, 'id'>): TimelineDoc {
  return {
    title: partial.id,
    documentDate: null,
    createdAt: '2026-01-01T12:00:00.000Z',
    ...partial,
  }
}

describe('timelineDay', () => {
  it('uses the document date and ignores when it was added', () => {
    expect(timelineDay(doc({ id: 'a', documentDate: '2024-03-02', createdAt: '2026-12-01T12:00:00.000Z' }))).toBe('2024-03-02')
  })

  it('falls back to the day it was added', () => {
    expect(timelineDay(doc({ id: 'a', documentDate: null, createdAt: '2024-06-15T12:00:00.000Z' }))).toBe('2024-06-15')
  })

  it('returns null when neither date parses', () => {
    expect(timelineDay(doc({ id: 'a', documentDate: null, createdAt: 'not-a-date' }))).toBeNull()
  })
})

describe('buildTimeline', () => {
  const docs = [
    doc({ id: 'new', title: 'Newer', documentDate: '2026-12-02' }),
    doc({ id: 'old', title: 'Older', documentDate: '2025-08-01' }),
    doc({ id: 'same', title: 'Also December', documentDate: '2026-12-11' }),
    doc({ id: 'added', title: 'From created', documentDate: null, createdAt: '2026-12-03T12:00:00.000Z' }),
    doc({ id: 'none', title: 'No date', documentDate: null, createdAt: '' }),
  ]

  const { rows, marks } = buildTimeline(docs)

  it('groups newest first under year and month headers', () => {
    expect(rows.map((row) => row.key)).toEqual([
      'y-2026',
      'm-2026-11',
      'same',
      'added',
      'new',
      'y-2025',
      'm-2025-7',
      'old',
      'undated',
      'none',
    ])
  })

  it('points the scrubber at each month header and counts the documents', () => {
    expect(marks.map((mark) => ({ key: mark.key, index: mark.index, count: mark.count }))).toEqual([
      { key: 'm-2026-11', index: 1, count: 3 },
      { key: 'm-2025-7', index: 6, count: 1 },
      { key: 'undated', index: 8, count: 1 },
    ])
  })

  it('puts the document on the doc row', () => {
    const hit = rows.find((row) => row.key === 'old')
    expect(hit?.doc?.title).toBe('Older')
    expect(hit?.kind).toBe('doc')
  })
})
