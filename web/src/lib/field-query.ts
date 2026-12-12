export const FIELD_OPS = ['eq', 'ne', 'gt', 'gte', 'lt', 'lte', 'contains', 'within', 'empty', 'set'] as const
export type FieldOp = (typeof FIELD_OPS)[number]

export interface FieldCondition {
  field: string
  op: FieldOp
  value?: string
}

const OPS = new Set<string>(FIELD_OPS)

export function encodeField(c: FieldCondition): string {
  if (c.op === 'empty' || c.op === 'set' || c.value === undefined || c.value === '') return `${c.field}:${c.op}`
  return `${c.field}:${c.op}:${c.value}`
}

export function decodeField(raw: string): FieldCondition | null {
  const parts = raw.split(':')
  const field = parts[0]?.trim() ?? ''
  const op = parts[1] ?? ''
  if (!field || !OPS.has(op) || parts.length < 2) return null
  const value = parts.slice(2).join(':')
  const typed = op as FieldOp
  if (typed === 'empty' || typed === 'set') return { field, op: typed }
  return { field, op: typed, value }
}

/** A day offset the API understands: today, +30d, -2w. */
export function relativeDate(days: number): string {
  if (days === 0) return 'today'
  return `${days > 0 ? '+' : '-'}${Math.abs(days)}d`
}

export function fieldQuery(conditions: FieldCondition[]): string[] {
  return conditions.filter((c) => c.field && OPS.has(c.op)).map(encodeField)
}

function startOfDay(d: Date): Date {
  return new Date(d.getFullYear(), d.getMonth(), d.getDate())
}

function addDays(d: Date, n: number): Date {
  const x = new Date(d)
  x.setDate(x.getDate() + n)
  return x
}

export function parseRelativeDate(value: string, today: Date): Date | null {
  const base = startOfDay(today)
  if (value === 'today') return base
  if (value === 'tomorrow') return addDays(base, 1)
  if (value === 'yesterday') return addDays(base, -1)
  const rel = /^([+-]?\d+)([dwmy])$/.exec(value)
  if (rel) {
    const n = Number(rel[1])
    if (rel[2] === 'd') return addDays(base, n)
    if (rel[2] === 'w') return addDays(base, n * 7)
    if (rel[2] === 'm') return new Date(base.getFullYear(), base.getMonth() + n, base.getDate())
    return new Date(base.getFullYear() + n, base.getMonth(), base.getDate())
  }
  const iso = /^(\d{4})-(\d{2})-(\d{2})/.exec(value)
  if (!iso) return null
  return new Date(Number(iso[1]), Number(iso[2]) - 1, Number(iso[3]))
}

function asDate(value: unknown): Date | null {
  if (typeof value !== 'string') return null
  return parseRelativeDate(value.slice(0, 10), new Date(value.slice(0, 10)))
}

function asNumber(value: unknown): number | null {
  if (typeof value === 'number' && Number.isFinite(value)) return value
  if (value && typeof value === 'object' && 'amount' in value) {
    const amount = (value as { amount: unknown }).amount
    if (typeof amount === 'number') return amount
  }
  if (typeof value === 'string' && value.trim() !== '' && Number.isFinite(Number(value))) return Number(value)
  return null
}

function compare(op: FieldOp, c: number): boolean {
  if (op === 'eq') return c === 0
  if (op === 'ne') return c !== 0
  if (op === 'gt') return c > 0
  if (op === 'gte') return c >= 0
  if (op === 'lt') return c < 0
  if (op === 'lte') return c <= 0
  return false
}

/** Whether a stored field value matches one filter. Dates are compared as calendar days. */
export function matchField(value: unknown, cond: FieldCondition, today = new Date()): boolean {
  const empty = value === null || value === undefined || value === '' || (Array.isArray(value) && value.length === 0)
  if (cond.op === 'empty') return empty
  if (cond.op === 'set') return !empty
  if (empty) return false
  const target = cond.value ?? ''
  if (cond.op === 'contains') return String(value).toLowerCase().includes(target.toLowerCase())
  if (cond.op === 'within') {
    const date = asDate(value)
    const days = Number(target)
    if (!date || !Number.isFinite(days)) return false
    const start = days >= 0 ? startOfDay(today) : addDays(startOfDay(today), days)
    const end = days >= 0 ? addDays(startOfDay(today), days) : startOfDay(today)
    return date >= start && date <= end
  }
  const leftDate = asDate(value)
  const rightDate = parseRelativeDate(target, today)
  if (leftDate && rightDate) {
    const c = leftDate.getTime() - rightDate.getTime()
    return compare(cond.op, c === 0 ? 0 : c < 0 ? -1 : 1)
  }
  const leftNum = asNumber(value)
  const rightNum = Number(target)
  if (leftNum !== null && target !== '' && Number.isFinite(rightNum)) {
    const c = leftNum - rightNum
    return compare(cond.op, c === 0 ? 0 : c < 0 ? -1 : 1)
  }
  if (cond.op === 'eq') return String(value) === target
  if (cond.op === 'ne') return String(value) !== target
  return false
}

export function formatFieldValue(value: unknown, locale: string): string {
  if (value === null || value === undefined || value === '') return ''
  if (typeof value === 'boolean') return value ? 'true' : 'false'
  if (Array.isArray(value)) return value.map((v) => formatFieldValue(v, locale)).filter(Boolean).join(', ')
  if (value && typeof value === 'object' && 'amount' in value) {
    const money = value as { amount: number; currency?: string }
    try {
      return new Intl.NumberFormat(locale, { style: 'currency', currency: money.currency || 'USD' }).format(money.amount)
    } catch {
      return String(money.amount)
    }
  }
  return String(value)
}
