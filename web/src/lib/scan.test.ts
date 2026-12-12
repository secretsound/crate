import { describe, expect, it } from 'vitest'
import type { ScannerCapabilities } from '@/api'
import { isScanActive, nearestResolution, normalizeProfile, profileChoices, scannerHost, suggestScannerAddress } from './scan'

const input = (extra: object = {}) => ({
  minWidth: 0,
  maxWidth: 2550,
  minHeight: 0,
  maxHeight: 3507,
  colorModes: ['Grayscale8', 'RGB24'],
  resolutions: [300, 150, 600],
  formats: ['application/pdf'],
  ...extra,
})

const caps = (over: Partial<ScannerCapabilities> = {}): ScannerCapabilities => ({
  version: '2.6',
  makeAndModel: 'Acme',
  platen: input({ colorModes: ['BlackAndWhite1', 'Grayscale8', 'RGB24'], formats: ['image/jpeg'] }),
  feeder: input(),
  feederDuplex: null,
  ...over,
})

describe('profileChoices', () => {
  it('maps eSCL names to profile settings', () => {
    const c = profileChoices(caps(), 'flatbed')
    expect(c.colors).toEqual(['color', 'gray', 'bw'])
    expect(c.resolutions).toEqual([150, 300, 600])
    expect(c.hasFlatbed && c.hasFeeder).toBe(true)
    expect(c.nativeDuplex).toBe(false)
  })

  it('offers PDF when the device only makes JPEG (the server wraps it)', () => {
    expect(profileChoices(caps(), 'flatbed').formats).toEqual(['pdf', 'jpeg'])
    expect(profileChoices(caps(), 'adf').formats).toEqual(['pdf'])
  })

  it('falls back to common defaults without capabilities', () => {
    const c = profileChoices(null, 'flatbed')
    expect(c.resolutions).toEqual([150, 200, 300, 600])
    expect(c.colors).toEqual(['color', 'gray', 'bw'])
    expect(c.formats).toEqual(['pdf', 'jpeg'])
    expect(c.hasFlatbed).toBe(false)
  })

  it('reports native duplex', () => {
    expect(profileChoices(caps({ feederDuplex: input() }), 'adf').nativeDuplex).toBe(true)
  })
})

describe('normalizeProfile', () => {
  const base = { source: 'adf' as const, duplex: true, dpi: 300, colorMode: 'bw' as const, format: 'jpeg' as const }

  it('clamps unsupported settings to what the source offers', () => {
    const out = normalizeProfile(base, caps())
    expect(out).toMatchObject({ source: 'adf', duplex: true, dpi: 300, colorMode: 'color', format: 'pdf' })
  })

  it('turns duplex off for the flatbed', () => {
    expect(normalizeProfile({ ...base, source: 'flatbed' }, caps()).duplex).toBe(false)
  })

  it('moves the resolution to the nearest one', () => {
    expect(normalizeProfile({ ...base, dpi: 400 }, caps()).dpi).toBe(300)
    expect(nearestResolution([150, 300, 600], 450)).toBe(300)
    expect(nearestResolution([], 200)).toBe(200)
  })
})

describe('helpers', () => {
  it('knows when a job is still running', () => {
    expect(isScanActive('scanning')).toBe(true)
    expect(isScanActive('flip')).toBe(true)
    expect(isScanActive('done')).toBe(false)
    expect(isScanActive(undefined)).toBe(false)
  })

  it('completes typed scanner addresses', () => {
    expect(suggestScannerAddress('192.168.1.20')).toBe('http://192.168.1.20/eSCL')
    expect(suggestScannerAddress(' printer.local:8080 ')).toBe('http://printer.local:8080/eSCL')
    expect(suggestScannerAddress('https://scan.lan/eSCL')).toBe('https://scan.lan/eSCL')
    expect(suggestScannerAddress('https://scan.lan/custom/eSCL/')).toBe('https://scan.lan/custom/eSCL')
    expect(suggestScannerAddress('')).toBe('')
  })

  it('shows just the host', () => {
    expect(scannerHost('http://10.0.0.5:8080/eSCL')).toBe('10.0.0.5:8080')
    expect(scannerHost('nonsense')).toBe('nonsense')
  })
})
