import { describe, expect, it } from 'vitest'
import type { Gap } from '@/api/smart'
import { gapName, gapTitle, periodLabel, periodsText } from './gap-text'

const t = (key: string, named: Record<string, unknown> = {}) => `${key}${Object.keys(named).length ? JSON.stringify(named) : ''}`

describe('periodLabel', () => {
  it('formats months and years', () => {
    expect(periodLabel('2025-03', 'monthly', 'en')).toBe('March 2025')
    expect(periodLabel('2025-03', 'yearly', 'en')).toBe('2025')
    expect(periodLabel('nope', 'monthly', 'en')).toBe('nope')
  })
})

describe('periodsText', () => {
  it('shares the year across months', () => {
    expect(periodsText(['2025-03'], 'monthly', 'en')).toBe('March 2025')
    expect(periodsText(['2025-03', '2025-07'], 'monthly', 'en')).toBe('March and July 2025')
    expect(periodsText(['2025-03', '2025-07', '2025-09'], 'quarterly', 'en')).toBe('March, July, and September 2025')
  })
  it('lists distinct years in full', () => {
    expect(periodsText(['2024-12', '2025-01'], 'monthly', 'en')).toBe('December 2024 and January 2025')
    expect(periodsText(['2024-03', '2025-03'], 'yearly', 'en')).toBe('2024 and 2025')
  })
})

describe('gapTitle', () => {
  const base = {
    kindName: 'Statement',
    correspondent: 'Chase',
    cadence: 'monthly',
    data: { periods: ['2025-03'] },
  } as unknown as Gap
  it('names the series and the missing period', () => {
    expect(gapTitle({ ...base, kind: 'period' }, t, 'en')).toBe('smart.gaps.periodTitle{"name":"smart.gaps.nameBoth{\\"kind\\":\\"Statement\\",\\"from\\":\\"Chase\\"}","periods":"March 2025"}')
  })
  it('falls back when kind or sender is unknown', () => {
    expect(gapName({ kindName: '', correspondent: 'Chase' }, t)).toContain('nameFrom')
    expect(gapName({ kindName: 'Policy', correspondent: '' }, t)).toBe('Policy')
    expect(gapName({ kindName: '', correspondent: '' }, t)).toBe('smart.gaps.nameUnknown')
  })
  it('titles renewals', () => {
    expect(gapTitle({ ...base, kind: 'renewal' }, t, 'en')).toContain('smart.gaps.renewalTitle')
  })
})
