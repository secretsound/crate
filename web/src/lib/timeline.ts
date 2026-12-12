import { parseDate } from './format'

/** A document reduced to the fields the timeline needs. */
export interface TimelineDoc {
  id: string
  title: string
  documentDate: string | null
  createdAt: string
}

export interface TimelineRow<T extends TimelineDoc = TimelineDoc> {
  kind: 'year' | 'month' | 'doc'
  key: string
  year?: number
  month?: number
  undated?: boolean
  doc?: T
}

export interface TimelineMark {
  key: string
  year?: number
  month?: number
  undated?: boolean
  index: number
  count: number
}

const DAY = /^(\d{4})-(\d{2})-(\d{2})/

/** Calendar day for a stored date, without shifting a date-only value across timezones. */
export function isoDay(value: unknown): string | null {
  if (typeof value !== 'string') return null
  const match = DAY.exec(value.trim())
  if (!match) return null
  const month = Number(match[2])
  const day = Number(match[3])
  if (month < 1 || month > 12 || day < 1 || day > 31) return null
  return `${match[1]}-${match[2]}-${match[3]}`
}

function localDay(value: string): string | null {
  const date = parseDate(value)
  if (!date) return null
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`
}

/**
 * Day the timeline groups on: the document date, or the day it was added
 * when the document has no date of its own.
 */
export function timelineDay(doc: Pick<TimelineDoc, 'documentDate' | 'createdAt'>): string | null {
  return isoDay(doc.documentDate) ?? localDay(doc.createdAt)
}

function yearMonth(day: string): { year: number; month: number } {
  return { year: Number(day.slice(0, 4)), month: Number(day.slice(5, 7)) - 1 }
}

/** Newest first, with year and month headers. Undated documents sit at the end. */
export function buildTimeline<T extends TimelineDoc>(docs: readonly T[]): { rows: TimelineRow<T>[]; marks: TimelineMark[] } {
  const dated: { doc: T; day: string }[] = []
  const undated: T[] = []
  for (const doc of docs) {
    const day = timelineDay(doc)
    if (day) dated.push({ doc, day })
    else undated.push(doc)
  }
  dated.sort((a, b) => b.day.localeCompare(a.day) || a.doc.title.localeCompare(b.doc.title) || a.doc.id.localeCompare(b.doc.id))
  undated.sort((a, b) => a.title.localeCompare(b.title) || a.id.localeCompare(b.id))

  const rows: TimelineRow<T>[] = []
  const marks: TimelineMark[] = []
  let year: number | null = null
  let month: number | null = null
  let mark: TimelineMark | null = null

  for (const item of dated) {
    const parts = yearMonth(item.day)
    if (parts.year !== year) {
      year = parts.year
      month = null
      rows.push({ kind: 'year', key: `y-${year}`, year })
    }
    if (parts.month !== month) {
      month = parts.month
      const key = `m-${year}-${month}`
      mark = { key, year, month, index: rows.length, count: 0 }
      marks.push(mark)
      rows.push({ kind: 'month', key, year, month })
    }
    if (mark) mark.count++
    rows.push({ kind: 'doc', key: item.doc.id, doc: item.doc })
  }

  if (undated.length) {
    const key = 'undated'
    marks.push({ key, undated: true, index: rows.length, count: undated.length })
    rows.push({ kind: 'year', key, undated: true })
    for (const doc of undated) rows.push({ kind: 'doc', key: doc.id, doc })
  }

  return { rows, marks }
}
