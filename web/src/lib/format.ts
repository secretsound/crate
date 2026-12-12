const UNITS = ['B', 'KB', 'MB', 'GB', 'TB']

export function formatBytes(bytes: number, locale?: string): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B'
  const exp = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), UNITS.length - 1)
  const value = bytes / 1024 ** exp
  const digits = exp === 0 || value >= 100 ? 0 : value >= 10 ? 1 : 1
  return `${new Intl.NumberFormat(locale, { maximumFractionDigits: digits }).format(value)} ${UNITS[exp]}`
}

/** Parses either a date-only string (YYYY-MM-DD, treated as local) or an ISO timestamp. */
export function parseDate(value: string | null | undefined): Date | null {
  if (!value) return null
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value)
  if (m) return new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]))
  const d = new Date(value)
  return Number.isNaN(d.getTime()) ? null : d
}

export function formatDate(value: string | null | undefined, locale?: string, style: 'medium' | 'short' = 'medium') {
  const d = parseDate(value)
  if (!d) return ''
  return new Intl.DateTimeFormat(locale, { dateStyle: style }).format(d)
}

export function formatDateTime(value: string | null | undefined, locale?: string) {
  const d = parseDate(value)
  if (!d) return ''
  return new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'short' }).format(d)
}

export function formatRelative(value: string | null | undefined, locale?: string, now = Date.now()): string {
  const d = parseDate(value)
  if (!d) return ''
  const diff = (d.getTime() - now) / 1000
  const rtf = new Intl.RelativeTimeFormat(locale, { numeric: 'auto' })
  const abs = Math.abs(diff)
  if (abs < 45) return rtf.format(Math.round(diff), 'second')
  if (abs < 2700) return rtf.format(Math.round(diff / 60), 'minute')
  if (abs < 64800) return rtf.format(Math.round(diff / 3600), 'hour')
  if (abs < 6 * 86400) return rtf.format(Math.round(diff / 86400), 'day')
  return formatDate(value, locale)
}

export function formatNumber(n: number, locale?: string) {
  return new Intl.NumberFormat(locale).format(n)
}

/** YYYY-MM-DD for <input type=date>. */
export function toDateInput(value: string | null | undefined): string {
  if (!value) return ''
  const d = parseDate(value)
  if (!d) return ''
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

export function fileExtension(name: string): string {
  const i = name.lastIndexOf('.')
  return i > 0 ? name.slice(i + 1).toUpperCase() : ''
}

export function mimeLabel(mime: string, filename = ''): string {
  if (mime === 'application/pdf') return 'PDF'
  if (mime.startsWith('image/')) return mime.slice(6).toUpperCase().replace('JPEG', 'JPG').replace('SVG+XML', 'SVG')
  return fileExtension(filename) || mime.split('/').pop()?.toUpperCase() || ''
}

export function isPdf(mime: string) {
  return mime === 'application/pdf'
}

export function isImage(mime: string) {
  return mime.startsWith('image/')
}
