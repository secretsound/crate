import { isoDay } from './timeline'

export interface CalendarDoc {
  id: string
  title: string
  documentDate: string | null
  fields?: Record<string, unknown>
}

export interface DateField {
  id: string
  key: string
  name: string
}

export type CalendarKind = 'document' | 'due' | 'expiry' | 'date'

export interface CalendarEvent {
  docId: string
  title: string
  date: string
  kind: CalendarKind
  fieldName?: string
}

export interface CalendarCell {
  date: string
  inMonth: boolean
}

/** Due, expiry, or a plain custom date, based on the field's name and key. */
export function dateKind(field: Pick<DateField, 'key' | 'name'>): Exclude<CalendarKind, 'document'> {
  const text = `${field.key} ${field.name}`.toLowerCase()
  if (/expir|renew|valid[\s_-]?until|\bend\b|ends/.test(text)) return 'expiry'
  if (/\bdue\b|deadline|pay[\s_-]?by/.test(text)) return 'due'
  return 'date'
}

/** Document dates plus every custom field of type date. */
export function calendarEvents(docs: readonly CalendarDoc[], fields: readonly DateField[]): CalendarEvent[] {
  const events: CalendarEvent[] = []
  for (const doc of docs) {
    const day = isoDay(doc.documentDate)
    if (day) events.push({ docId: doc.id, title: doc.title, date: day, kind: 'document' })
    for (const field of fields) {
      const date = isoDay(doc.fields?.[field.id])
      if (!date) continue
      events.push({ docId: doc.id, title: doc.title, date, kind: dateKind(field), fieldName: field.name })
    }
  }
  return events
}

/** Whether a day filter should keep this document. */
export function documentOnDay(doc: CalendarDoc, day: string, fields: readonly DateField[]): boolean {
  if (isoDay(doc.documentDate) === day) return true
  return fields.some((field) => isoDay(doc.fields?.[field.id]) === day)
}

export function parseMonth(raw: string | undefined, today = new Date()): { year: number; month: number } {
  const match = /^(\d{4})-(\d{2})$/.exec(raw ?? '')
  if (match) {
    const month = Number(match[2]) - 1
    if (month >= 0 && month <= 11) return { year: Number(match[1]), month }
  }
  return { year: today.getFullYear(), month: today.getMonth() }
}

export function formatMonthParam(year: number, month: number): string {
  return `${year}-${String(month + 1).padStart(2, '0')}`
}

/** Six weeks, `weekStartsOn` 0 = Sunday … 6 = Saturday. */
export function monthCells(year: number, month: number, weekStartsOn = 0): CalendarCell[] {
  const first = new Date(year, month, 1)
  const startOffset = (first.getDay() - weekStartsOn + 7) % 7
  const start = new Date(year, month, 1 - startOffset)
  const cells: CalendarCell[] = []
  for (let i = 0; i < 42; i++) {
    const date = new Date(start.getFullYear(), start.getMonth(), start.getDate() + i)
    const pad = (n: number) => String(n).padStart(2, '0')
    cells.push({
      date: `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`,
      inMonth: date.getMonth() === month && date.getFullYear() === year,
    })
  }
  return cells
}

/** 0 = Sunday. Uses `Intl.Locale` week info when the runtime has it. */
export function weekStartsOn(locale: string): number {
  try {
    const info = (new Intl.Locale(locale) as Intl.Locale & { weekInfo?: { firstDay?: number } }).weekInfo
    const first = info?.firstDay
    if (first === 7) return 0
    if (typeof first === 'number' && first >= 1 && first <= 6) return first
  } catch {
    // Locale tags the runtime doesn't recognise fall through.
  }
  return locale.toLowerCase().startsWith('en') ? 0 : 1
}
