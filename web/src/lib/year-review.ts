/** Small helpers for the year in review charts. No chart library: the page draws plain SVG. */

export interface Bar {
  x: number
  y: number
  width: number
  height: number
  value: number
  index: number
}

/** The next "nice" ceiling for an axis (1, 2, 2.5, 5 times a power of ten). */
export function niceMax(value: number): number {
  if (!(value > 0)) return 1
  const pow = 10 ** Math.floor(Math.log10(value))
  for (const step of [1, 2, 2.5, 5, 10]) {
    if (value <= step * pow) return step * pow
  }
  return 10 * pow
}

/** Lays out one vertical bar per value inside width x height. Zero values keep a slot but no height. */
export function barLayout(values: number[], width: number, height: number, gap = 0.3): Bar[] {
  if (!values.length) return []
  const max = niceMax(Math.max(...values))
  const slot = width / values.length
  const barWidth = slot * (1 - gap)
  return values.map((value, index) => {
    const h = value > 0 ? Math.max(2, (value / max) * height) : 0
    return { x: index * slot + (slot - barWidth) / 2, y: height - h, width: barWidth, height: h, value, index }
  })
}

/** Share of the largest value, 0..1, for horizontal bar lists. */
export function shares(values: number[]): number[] {
  const max = Math.max(0, ...values)
  return values.map((v) => (max > 0 ? v / max : 0))
}

/** Month names for the axis, January first. */
export function monthNames(locale: string, style: 'short' | 'long' = 'short'): string[] {
  const f = new Intl.DateTimeFormat(locale, { month: style, timeZone: 'UTC' })
  return Array.from({ length: 12 }, (_, m) => f.format(new Date(Date.UTC(2021, m, 1))))
}

/** Which year the Home card points at: this year in December, last year in January, else none. */
export function reviewYear(now: Date): number | null {
  const m = now.getMonth()
  if (m === 11) return now.getFullYear()
  if (m === 0) return now.getFullYear() - 1
  return null
}
