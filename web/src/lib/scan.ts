import type { ScanProfile, ScanState, ScannerCapabilities, ScannerInputCaps } from '@/api'

export type ScanSource = ScanProfile['source']
export type ScanColor = ScanProfile['colorMode']
export type ScanFormat = ScanProfile['format']

/** States in which a scan job still needs the scanner or the user. */
export function isScanActive(state: ScanState | undefined): boolean {
  return state === 'starting' || state === 'scanning' || state === 'flip' || state === 'processing'
}

export interface ProfileChoices {
  hasFlatbed: boolean
  hasFeeder: boolean
  /** The feeder can scan both sides in one pass. */
  nativeDuplex: boolean
  resolutions: number[]
  colors: ScanColor[]
  formats: ScanFormat[]
}

const COLOR_ORDER: ScanColor[] = ['color', 'gray', 'bw']
const DEFAULT_DPI = [150, 200, 300, 600]

function colorOf(mode: string): ScanColor | null {
  const m = mode.toLowerCase()
  if (m.startsWith('rgb')) return 'color'
  if (m.startsWith('grayscale')) return 'gray'
  if (m.startsWith('blackandwhite')) return 'bw'
  return null
}

function formatOf(mime: string): ScanFormat | null {
  const m = mime.toLowerCase()
  if (m === 'application/pdf') return 'pdf'
  if (m === 'image/jpeg') return 'jpeg'
  return null
}

function inputFor(caps: ScannerCapabilities | null | undefined, source: ScanSource): ScannerInputCaps | null {
  if (!caps) return null
  return source === 'adf' ? (caps.feeder ?? null) : (caps.platen ?? null)
}

/**
 * What a scanner offers for a source, so the profile form only lists settings
 * the device accepts. Unknown capabilities fall back to common defaults.
 */
export function profileChoices(caps: ScannerCapabilities | null | undefined, source: ScanSource): ProfileChoices {
  const input = inputFor(caps, source)
  const colors = new Set<ScanColor>()
  for (const m of input?.colorModes ?? []) {
    const c = colorOf(m)
    if (c) colors.add(c)
  }
  const formats = new Set<ScanFormat>()
  for (const f of input?.formats ?? []) {
    const k = formatOf(f)
    if (k) formats.add(k)
  }
  // The server wraps JPEG pages into a PDF when the device cannot produce one.
  if (formats.size === 0) {
    formats.add('pdf')
    formats.add('jpeg')
  } else if (formats.has('jpeg')) {
    formats.add('pdf')
  }
  const resolutions = [...new Set(input?.resolutions ?? [])].filter((n) => n >= 75 && n <= 1200).sort((a, b) => a - b)
  return {
    hasFlatbed: !!caps?.platen,
    hasFeeder: !!caps?.feeder,
    nativeDuplex: !!caps?.feederDuplex,
    resolutions: resolutions.length ? resolutions : DEFAULT_DPI,
    colors: colors.size ? COLOR_ORDER.filter((c) => colors.has(c)) : COLOR_ORDER,
    formats: (['pdf', 'jpeg'] as ScanFormat[]).filter((f) => formats.has(f)),
  }
}

/** Closest resolution the device offers (ties go to the lower one). */
export function nearestResolution(options: readonly number[], wanted: number): number {
  if (options.length === 0) return wanted
  return options.reduce((best, n) => (Math.abs(n - wanted) < Math.abs(best - wanted) ? n : best))
}

/** Keeps a profile's settings valid after the source or scanner changed. */
export function normalizeProfile<T extends Pick<ScanProfile, 'source' | 'duplex' | 'dpi' | 'colorMode' | 'format'>>(
  profile: T,
  caps: ScannerCapabilities | null | undefined,
): T {
  const choices = profileChoices(caps, profile.source)
  return {
    ...profile,
    duplex: profile.source === 'adf' ? profile.duplex : false,
    dpi: choices.resolutions.includes(profile.dpi) ? profile.dpi : nearestResolution(choices.resolutions, profile.dpi || 300),
    colorMode: choices.colors.includes(profile.colorMode) ? profile.colorMode : (choices.colors[0] ?? 'color'),
    format: choices.formats.includes(profile.format) ? profile.format : (choices.formats[0] ?? 'pdf'),
  }
}

/** The scheme and host:port of an eSCL address, for display. */
export function scannerHost(address: string): string {
  try {
    return new URL(address).host
  } catch {
    return address
  }
}

/** Adds http:// and /eSCL when someone types just "192.168.1.20" or "printer.local:8080". */
export function suggestScannerAddress(input: string): string {
  const raw = input.trim()
  if (!raw) return ''
  const withScheme = /^[a-z][a-z0-9+.-]*:\/\//i.test(raw) ? raw : `http://${raw}`
  try {
    const url = new URL(withScheme)
    if (url.pathname === '/' || url.pathname === '') url.pathname = '/eSCL'
    return url.toString().replace(/\/$/, '')
  } catch {
    return raw
  }
}
