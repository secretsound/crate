import { describe, expect, it } from 'vitest'
import { calendarEvents, dateKind, documentOnDay, monthCells, parseMonth, type DateField } from './calendar'

const due: DateField = { id: 'fld_due', key: 'due_date', name: 'Due date' }
const expiry: DateField = { id: 'fld_exp', key: 'expiry', name: 'Expires' }
const note: DateField = { id: 'fld_note', key: 'signed', name: 'Signed' }

describe('dateKind', () => {
  it('classifies due and expiry fields and leaves other dates plain', () => {
    expect(dateKind(due)).toBe('due')
    expect(dateKind(expiry)).toBe('expiry')
    expect(dateKind({ key: 'renewal_date', name: 'Renewal' })).toBe('expiry')
    expect(dateKind(note)).toBe('date')
  })
})

describe('calendarEvents', () => {
  it('includes the document date and date-field values, not the day it was added', () => {
    const events = calendarEvents(
      [
        { id: 'a', title: 'Invoice', documentDate: '2026-12-01', fields: { fld_due: '2026-12-20', fld_exp: '2027-01-02' } },
        { id: 'b', title: 'Scan', documentDate: null, fields: {} },
      ],
      [due, expiry],
    )
    expect(events).toEqual([
      { docId: 'a', title: 'Invoice', date: '2026-12-01', kind: 'document' },
      { docId: 'a', title: 'Invoice', date: '2026-12-20', kind: 'due', fieldName: 'Due date' },
      { docId: 'a', title: 'Invoice', date: '2027-01-02', kind: 'expiry', fieldName: 'Expires' },
    ])
  })
})

describe('documentOnDay', () => {
  const doc = { id: 'a', title: 'Invoice', documentDate: '2026-12-01', fields: { fld_due: '2026-12-20' } }

  it('matches the document date or a date field', () => {
    expect(documentOnDay(doc, '2026-12-01', [due])).toBe(true)
    expect(documentOnDay(doc, '2026-12-20', [due])).toBe(true)
    expect(documentOnDay(doc, '2026-12-11', [due])).toBe(false)
  })
})

describe('monthCells', () => {
  it('starts the week on the requested weekday', () => {
    // 1 Dec 2026 is a Tuesday.
    expect(monthCells(2026, 11, 0)[0]?.date).toBe('2026-11-29')
    expect(monthCells(2026, 11, 0)[2]?.date).toBe('2026-12-01')
    expect(monthCells(2026, 11, 0).filter((cell) => cell.inMonth)).toHaveLength(31)
    expect(monthCells(2026, 11, 1)[0]?.date).toBe('2026-11-30')
    expect(monthCells(2026, 11, 0)).toHaveLength(42)
  })

  it('parses a month param and falls back to today', () => {
    expect(parseMonth('2026-12')).toEqual({ year: 2026, month: 11 })
    expect(parseMonth('nope', new Date(2026, 4, 2))).toEqual({ year: 2026, month: 4 })
  })
})
