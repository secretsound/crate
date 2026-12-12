import { describe, expect, it } from 'vitest'
import { fileExtension, formatBytes, isImage, isPdf, parseDate, toDateInput } from './format'

describe('format', () => {
  it('formats byte sizes', () => {
    expect(formatBytes(0, 'en')).toBe('0 B')
    expect(formatBytes(512, 'en')).toBe('512 B')
    expect(formatBytes(1536, 'en')).toBe('1.5 KB')
    expect(formatBytes(5 * 1024 * 1024, 'en')).toBe('5 MB')
  })

  it('parses date-only strings as local dates', () => {
    const d = parseDate('2025-03-09')!
    expect([d.getFullYear(), d.getMonth(), d.getDate()]).toEqual([2025, 2, 9])
    expect(toDateInput('2025-03-09')).toBe('2025-03-09')
    expect(parseDate('nope')).toBeNull()
    expect(parseDate(null)).toBeNull()
  })

  it('classifies files', () => {
    expect(fileExtension('scan.final.PDF')).toBe('PDF')
    expect(isPdf('application/pdf')).toBe(true)
    expect(isImage('image/jpeg')).toBe(true)
    expect(isImage('application/pdf')).toBe(false)
  })
})
