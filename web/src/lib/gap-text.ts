import type { Gap } from '@/api/smart'

type Translate = (key: string, named?: Record<string, unknown>) => string

function parseMonth(id: string): { year: number; month: number } | null {
  const m = /^(\d{4})-(\d{2})$/.exec(id)
  return m ? { year: Number(m[1]), month: Number(m[2]) } : null
}

/** "March 2025" for monthly and quarterly slots, "2025" for yearly ones. */
export function periodLabel(id: string, cadence: Gap['cadence'], locale: string): string {
  const p = parseMonth(id)
  if (!p) return id
  if (cadence === 'yearly') return String(p.year)
  return new Date(Date.UTC(p.year, p.month - 1, 1)).toLocaleDateString(locale, { month: 'long', year: 'numeric', timeZone: 'UTC' })
}

/**
 * Joins the missing slots of one gap: "March 2025", "March and July 2025"
 * (when they share a year) or a full list otherwise.
 */
export function periodsText(periods: string[], cadence: Gap['cadence'], locale: string): string {
  const list = new Intl.ListFormat(locale, { style: 'long', type: 'conjunction' })
  const parsed = periods.map(parseMonth)
  const sameYear = parsed.length > 1 && parsed.every((p) => p && p.year === parsed[0]?.year)
  if (cadence !== 'yearly' && sameYear) {
    const months = parsed.map((p) => new Date(Date.UTC(p!.year, p!.month - 1, 1)).toLocaleDateString(locale, { month: 'long', timeZone: 'UTC' }))
    return `${list.format(months)} ${parsed[0]!.year}`
  }
  return list.format(periods.map((p) => periodLabel(p, cadence, locale)))
}

/** "Statements from Chase": the kind and sender of the series. */
export function gapName(gap: Pick<Gap, 'kindName' | 'correspondent'>, t: Translate): string {
  if (gap.kindName && gap.correspondent) return t('smart.gaps.nameBoth', { kind: gap.kindName, from: gap.correspondent })
  if (gap.correspondent) return t('smart.gaps.nameFrom', { from: gap.correspondent })
  return gap.kindName || t('smart.gaps.nameUnknown')
}

/** Localized one-line title, built from the structured fields. */
export function gapTitle(gap: Gap, t: Translate, locale: string): string {
  const name = gapName(gap, t)
  if (gap.kind === 'renewal') return t('smart.gaps.renewalTitle', { name })
  const periods = periodsText(gap.data.periods ?? [], gap.cadence, locale)
  return t('smart.gaps.periodTitle', { name, periods })
}
