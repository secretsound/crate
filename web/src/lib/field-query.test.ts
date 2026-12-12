import { describe, expect, it } from 'vitest'
import { decodeField, encodeField, fieldQuery, matchField, parseRelativeDate, relativeDate } from './field-query'

const today = new Date(2026, 11, 11)

describe('field query building', () => {
  it('round-trips operators, including values that contain colons', () => {
    const samples = [
      { field: 'due_date', op: 'lte' as const, value: '+30d' },
      { field: 'amount', op: 'gte' as const, value: '100' },
      { field: 'note', op: 'contains' as const, value: 'a:b' },
      { field: 'policy_number', op: 'empty' as const },
    ]
    expect(fieldQuery(samples)).toEqual(['due_date:lte:+30d', 'amount:gte:100', 'note:contains:a:b', 'policy_number:empty'])
    for (const raw of fieldQuery(samples)) expect(decodeField(raw)).toEqual(samples[fieldQuery(samples).indexOf(raw)])
    expect(encodeField({ field: 'due_date', op: 'within', value: '30' })).toBe('due_date:within:30')
    expect(decodeField('nope')).toBeNull()
    expect(relativeDate(0)).toBe('today')
    expect(relativeDate(-14)).toBe('-14d')
    expect(relativeDate(30)).toBe('+30d')
  })

  it('matches relative dates, ranges, and money', () => {
    expect(parseRelativeDate('+30d', today)?.getDate()).toBe(10)
    expect(parseRelativeDate('+30d', today)?.getMonth()).toBe(0)
    expect(matchField('2026-12-20', { field: 'due_date', op: 'lte', value: '+30d' }, today)).toBe(true)
    expect(matchField('2027-03-01', { field: 'due_date', op: 'lte', value: '+30d' }, today)).toBe(false)
    expect(matchField('2026-12-20', { field: 'due_date', op: 'within', value: '30' }, today)).toBe(true)
    expect(matchField('2026-12-01', { field: 'due_date', op: 'within', value: '-20' }, today)).toBe(true)
    expect(matchField('2026-12-20', { field: 'due_date', op: 'within', value: '-20' }, today)).toBe(false)
    expect(matchField(null, { field: 'due_date', op: 'empty' }, today)).toBe(true)
    expect(matchField({ amount: 200, currency: 'USD' }, { field: 'amount', op: 'gte', value: '100' }, today)).toBe(true)
    expect(matchField({ amount: 10, currency: 'USD' }, { field: 'amount', op: 'gte', value: '100' }, today)).toBe(false)
    expect(matchField('paid', { field: 'note', op: 'contains', value: 'PAI' }, today)).toBe(true)
  })
})
